package policy

import (
	"context"
	"crypto/rand"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"homelab-agent/internal/sysx"
)

// New roots have a distinct handle, a dedicated default leaf and a boot-local
// ownership record. A service restart can recognise its queue without adopting
// another administrator's HTB tree. The old 1: root has no ownership file.
const QueueStamp = "/var/run/homelab-device-htb.owner"

// ReserveDeviceQueue reserves a fresh default class id before adding the root.
// The stamped id appears in the kernel as part of the very first add, even if
// we are killed before creating any children. A failed competing add never owns its root.
func ReserveDeviceQueue(installedRouter bool) (string, error) {
	if !installedRouter {
		return "999", nil
	}
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	id := fmt.Sprintf("%x", 0x8000|int(b[0]&0x3f)<<8|int(b[1]))
	return id, sysx.Replace(QueueStamp, []byte(id), 0o600, false)
}

// ForgetDeviceQueue removes the boot-local HTB ownership stamp.
func ForgetDeviceQueue(installedRouter bool) error {
	if !installedRouter {
		return nil
	}
	if err := os.Remove(QueueStamp); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// DeviceQueueID reads the currently reserved HTB default class id.
func DeviceQueueID(installedRouter bool) string {
	if !installedRouter {
		return "999"
	}
	b, err := os.ReadFile(QueueStamp)
	if err != nil {
		return ""
	}
	n, err := strconv.ParseUint(string(b), 16, 16)
	if err != nil || n < 0x8000 || n > 0xbfff || len(b) != 4 {
		return ""
	}
	return string(b)
}

// MatchesDeviceRoot reports whether tc qdisc output matches our uniquely
// reserved 6a10: HTB root (either complete or interrupted before adding leaves).
func MatchesDeviceRoot(out, line, id string) bool {
	if id == "" || !strings.HasPrefix(line, "qdisc htb 6a10: ") || !strings.Contains(line, "r2q 100 default 0x"+id+" ") {
		return false
	}
	if strings.Contains(out, "qdisc fq_codel 6a11: parent 6a10:"+id+" ") {
		return true
	}
	for _, q := range strings.Split(out, "\n") {
		if !strings.Contains(q, " parent 6a10:") {
			continue
		}
		if !strings.Contains(q, " 0: parent 6a10:1 ") && !strings.Contains(q, " 0: parent 6a10:"+id+" ") {
			return false
		}
	}
	return true
}

// LegacyQueue verifies whether br-lan carries the exact legacy 1: u32 HTB tree,
// including every u32 destination, rate, class, and leaf, with no foreign sub-filters.
func (run DeviceCommand) LegacyQueue(ctx context.Context, root string, devices map[string]DevicePolicyRecord) bool {
	if !strings.Contains(root, "qdisc htb 1: root ") || !strings.Contains(root, "r2q 100 default 0x999 ") {
		return false
	}
	rates := map[string]int{}
	for mac, d := range devices {
		if d.PolicyVersion != 0 || !d.Enabled || d.MAC != mac || d.DownMbps <= 0 {
			continue
		}
		if ip := net.ParseIP(d.IP).To4(); ip != nil {
			rates[fmt.Sprintf("%x", []byte(ip))] = d.DownMbps
		}
	}
	if len(rates) == 0 {
		return false
	}
	filters, err := run(ctx, "", "tc", "filter", "show", "dev", "br-lan", "parent", "1:")
	if err != nil {
		return false
	}
	// Listing all classes includes ephemeral fq_codel flows on a busy LAN.
	// Query the HTB tree only. Its leaves and child filters are checked separately.
	classes, err := run(ctx, "", "tc", "class", "show", "dev", "br-lan", "parent", "1:")
	if err != nil {
		return false
	}
	if !strings.Contains(classes, "class htb 1:1 root rate 2500Mbit ceil 2500Mbit ") || !strings.Contains(classes, "class htb 1:999 parent 1:1 leaf 999: prio 0 rate 2500Mbit ceil 2500Mbit ") {
		return false
	}
	if !strings.Contains(root, "qdisc fq_codel 999: parent 1:999 ") {
		return false
	}
	lines := strings.Split(strings.TrimSpace(filters), "\n")
	var inspect strings.Builder
	inspect.WriteString("filter show dev br-lan parent 1:1\nfilter show dev br-lan parent 1:999\n")
	seen := 0
	for i, line := range lines {
		if i < 2 {
			if !strings.HasPrefix(line, "filter protocol ip pref 1 u32 chain 0 ") {
				return false
			}
			continue
		}
		if i%2 != 0 {
			continue
		}
		if i+1 >= len(lines) || !strings.HasPrefix(line, "filter protocol ip pref 1 u32 chain 0 fh 800::") {
			return false
		}
		fields := strings.Fields(lines[i+1])
		if len(fields) != 4 || fields[0] != "match" || fields[2] != "at" || fields[3] != "16" || !strings.HasSuffix(fields[1], "/ffffffff") {
			return false
		}
		key := strings.TrimSuffix(fields[1], "/ffffffff")
		rate, ok := rates[key]
		if !ok {
			return false
		}
		delete(rates, key)
		id := strings.Fields(strings.TrimPrefix(line, "filter protocol ip pref 1 u32 chain 0 fh 800::"))
		if len(id) == 0 || !strings.Contains(line, " flowid 1:"+id[0]+" ") || !strings.Contains(root, "qdisc fq_codel "+id[0]+": parent 1:"+id[0]+" ") {
			return false
		}
		if !strings.Contains(classes, fmt.Sprintf("class htb 1:%s parent 1:1 leaf %s: prio 0 rate %dMbit ceil %dMbit ", id[0], id[0], rate, rate)) {
			return false
		}
		if id[0] != fmt.Sprint(10+seen) {
			return false
		}
		fmt.Fprintf(&inspect, "filter show dev br-lan parent 1:%s\n", id[0])
		seen++
	}
	if seen == 0 || len(lines) != 2+2*seen || strings.Count(root, " parent 1:") != seen+1 || strings.Count(classes, "class ") != seen+2 {
		return false
	}
	// A separate administrator may have installed filters below the root.
	extra, err := run(ctx, inspect.String(), "tc", "-batch", "-")
	return err == nil && strings.TrimSpace(extra) == ""
}
