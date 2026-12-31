package policy

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"homelab-agent/internal/sysx"
)

const PolicyTable = "homelab_devices"

// DeviceCommand executes a tc or nft command with optional stdin.
type DeviceCommand func(ctx context.Context, input, bin string, args ...string) (string, error)

// RunDeviceCommand runs bin with a bounded 3s timeout via sysx.Command.
func RunDeviceCommand(ctx context.Context, input, bin string, args ...string) (string, error) {
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	cmd := sysx.Command(c, bin, args...)
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	raw, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %w %s", bin, err, strings.TrimSpace(string(raw)))
	}
	return string(raw), nil
}

// DeviceTCBatch builds the tc batch script for br-lan downstream HTB shaping.
// LAN egress is Ethernet. Match destination MAC for both IP families, never a
// cached DHCP address. This leaves WAN CAKE, the WAN default class and IFBs alone.
func DeviceTCBatch(down map[string]int, defaultID string) string {
	var b strings.Builder
	b.WriteString("class add dev br-lan parent 6a10: classid 6a10:1 htb rate 2500mbit ceil 2500mbit quantum 60000\n")
	b.WriteString("class add dev br-lan parent 6a10:1 classid 6a10:" + defaultID + " htb rate 2500mbit ceil 2500mbit quantum 60000\n")
	b.WriteString("qdisc add dev br-lan parent 6a10:" + defaultID + " handle 6a11: fq_codel\n")
	idx := 0
	for _, mac := range slices.Sorted(maps.Keys(down)) {
		rate := down[mac]
		if NormalizeMAC(mac) == "" || rate <= 0 || rate > 2500 {
			continue
		}
		id := idx + 10
		idx++
		fmt.Fprintf(&b, "class add dev br-lan parent 6a10:1 classid 6a10:%d htb rate %dmbit ceil %dmbit\n", id, rate, rate)
		fmt.Fprintf(&b, "qdisc add dev br-lan parent 6a10:%d handle %d: fq_codel\n", id, id)
		fmt.Fprintf(&b, "filter add dev br-lan protocol all parent 6a10: prio 1 flower dst_mac %s classid 6a10:%d\n", mac, id)
	}
	return b.String()
}

// DeviceRoot inspects `tc qdisc show dev br-lan` output and reports whether
// the root qdisc belongs to this service.
func DeviceRoot(out string, installedRouter bool) (bool, error) {
	for _, line := range strings.Split(out, "\n") {
		if !strings.Contains(line, " root ") {
			continue
		}
		if strings.HasPrefix(line, "qdisc noqueue ") {
			return false, nil
		}
		if MatchesDeviceRoot(out, line, DeviceQueueID(installedRouter)) {
			return true, nil
		}
		return false, fmt.Errorf("br-lan 已有其他队列，保留原设置")
	}
	return false, fmt.Errorf("无法确认 br-lan 队列")
}

// Download reconciles the br-lan downstream HTB tree.
func (run DeviceCommand) Download(ctx context.Context, down map[string]int, existing map[string]DevicePolicyRecord, installedRouter bool) error {
	root, err := run(ctx, "", "tc", "qdisc", "show", "dev", "br-lan")
	if err != nil {
		return err
	}
	own, err := DeviceRoot(root, installedRouter)
	handle := "6a10:"
	if err != nil && run.LegacyQueue(ctx, root, existing) {
		own, err, handle = true, nil, "1:"
	}
	if err != nil {
		if len(down) == 0 && !strings.Contains(root, "qdisc htb 6a10: ") && (!strings.Contains(root, "qdisc htb 1: ") || len(existing) == 0) {
			return nil
		}
		return err
	}
	if own {
		if _, err = run(ctx, "", "tc", "qdisc", "del", "dev", "br-lan", "root", "handle", handle); err != nil {
			return err
		}
		// Verify kernel deletion BEFORE forgetting the ownership stamp; otherwise
		// an unconfirmed delete would permanently orphan our own 6a10: root.
		out, readErr := run(ctx, "", "tc", "qdisc", "show", "dev", "br-lan")
		if readErr != nil || strings.Contains(out, "qdisc htb "+handle+" ") {
			return fmt.Errorf("下行队列清除未确认")
		}
	}
	if err = ForgetDeviceQueue(installedRouter); err != nil {
		return err
	}
	if len(down) == 0 {
		return nil
	}
	id, err := ReserveDeviceQueue(installedRouter)
	if err != nil {
		return err
	}
	if _, err = run(ctx, "", "tc", "qdisc", "add", "dev", "br-lan", "root", "handle", "6a10:", "htb", "default", id, "r2q", "100"); err != nil {
		// A timeout can occur after the kernel has already installed our root.
		// Keep the reservation until the next read verifies its unique id.
		return err
	}
	if _, err = run(ctx, DeviceTCBatch(down, id), "tc", "-batch", "-"); err == nil {
		return run.CheckDownload(ctx, down)
	}
	cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, readErr := run(cleanup, "", "tc", "qdisc", "show", "dev", "br-lan")
	if readErr != nil {
		return errors.Join(err, readErr)
	}
	owned, ownerErr := DeviceRoot(out, installedRouter)
	if !owned {
		return errors.Join(err, ownerErr)
	}
	_, delErr := run(cleanup, "", "tc", "qdisc", "del", "dev", "br-lan", "root", "handle", "6a10:")
	if delErr == nil {
		delErr = ForgetDeviceQueue(installedRouter)
	}
	return errors.Join(err, delErr)
}

// CheckDownload verifies every configured downstream MAC filter is present in tc.
func (run DeviceCommand) CheckDownload(ctx context.Context, down map[string]int) error {
	filters, err := run(ctx, "", "tc", "filter", "show", "dev", "br-lan", "parent", "6a10:")
	if err != nil {
		return err
	}
	for mac := range down {
		if !strings.Contains(strings.ToLower(filters), "dst_mac "+strings.ToLower(mac)) {
			return fmt.Errorf("下行规则回读失败")
		}
	}
	return nil
}

// DeviceNFT renders the nftables script for device uplink caps and curfews.
// Before transparent proxy redirection, all internet uploads from a station
// share one byte bucket. A separate set grants only short, renewable curfews.
// Traffic to the router (including rescue), LAN, DHCP and IPv6 discovery stays local.
func DeviceNFT(p DevicePlan, now time.Time) string {
	head := "table inet " + PolicyTable + "\ndelete table inet " + PolicyTable + "\n"
	blocked := make([]Elem, 0, len(p.Blocked))
	for _, mac := range p.Blocked {
		blocked = append(blocked, Elem{MAC: mac, Timeout: min(int64(90), max(int64(1), p.Until[mac]-now.Unix()))})
	}
	curfewElems := Topology{}.Elems(blocked, "")
	upRates := make(map[string]int, len(p.Up))
	for _, mac := range slices.Sorted(maps.Keys(p.Up)) {
		norm := UpperMAC(mac)
		mbps := p.Up[mac]
		if norm == "" || mbps <= 0 || mbps > 2500 {
			continue
		}
		upRates[norm] = mbps
	}
	if len(upRates)+len(curfewElems) == 0 {
		return head
	}
	var b strings.Builder
	b.WriteString(head + "table inet " + PolicyTable + " {\n")
	b.WriteString(renderSet("curfew", true, curfewElems))
	if len(upRates) > 0 {
		b.WriteString(renderSet("capped", false, slices.Sorted(maps.Keys(upRates))))
	}
	b.WriteString(" chain uplink {\n  type filter hook prerouting priority mangle - 9; policy accept;\n")
	b.WriteString("  iifname != \"br-lan\" return\n")
	if len(upRates) == 0 {
		b.WriteString("  ether saddr != @curfew return\n")
	} else {
		b.WriteString("  ether saddr != @capped ether saddr != @curfew return\n")
	}
	b.WriteString("  fib daddr type { local, broadcast, anycast, multicast } return\n")
	b.WriteString("  udp dport { 67, 68, 546, 547 } return\n")
	b.WriteString("  ip daddr { " + localIPv4CIDRs + " } return\n")
	b.WriteString("  ip6 daddr { fc00::/7, fe80::/10, ff00::/8 } return\n")
	b.WriteString("  ether saddr @curfew counter drop\n")
	for _, mac := range slices.Sorted(maps.Keys(upRates)) {
		rate := int64(upRates[mac]) * 125000
		fmt.Fprintf(&b, "  ether saddr %s limit rate over %d bytes/second burst %d bytes counter drop\n", mac, rate, max(int64(65536), rate/20))
	}
	b.WriteString(" }\n}\n")
	return b.String()
}

func policyTableListed(tables string) bool {
	target := "table inet " + PolicyTable
	for _, line := range strings.Split(tables, "\n") {
		if strings.TrimSpace(line) == target {
			return true
		}
	}
	return false
}

// Uplink applies and verifies the device uplink/curfew nftables table.
func (run DeviceCommand) Uplink(ctx context.Context, p DevicePlan) error {
	if _, err := run(ctx, DeviceNFT(p, time.Now()), "nft", "-f", "-"); err != nil {
		return err
	}
	if len(p.Blocked)+len(p.Up) == 0 {
		tables, err := run(ctx, "", "nft", "list", "tables")
		if err != nil {
			return err
		}
		if policyTableListed(tables) {
			return fmt.Errorf("策略表清除未确认")
		}
		return nil
	}
	return run.CheckUplink(ctx, p)
}

// CheckUplink verifies blocked and rate-limited MACs exist in the nftables table.
func (run DeviceCommand) CheckUplink(ctx context.Context, p DevicePlan) error {
	table, err := run(ctx, "", "nft", "list", "table", "inet", PolicyTable)
	if err != nil {
		return err
	}
	table = strings.ToUpper(table)
	for _, mac := range p.Blocked {
		if !strings.Contains(table, UpperMAC(mac)) {
			return fmt.Errorf("排期规则回读失败")
		}
	}
	for mac := range p.Up {
		if !strings.Contains(table, "ETHER SADDR "+UpperMAC(mac)+" LIMIT RATE OVER ") {
			return fmt.Errorf("上行规则回读失败")
		}
	}
	return nil
}

// ApplyDevicePlan rebuilds only the changed half of tc/nftables enforcement.
// No database reads or per-packet work in Go.
func ApplyDevicePlan(
	ctx context.Context,
	run DeviceCommand,
	prev, p DevicePlan,
	existing map[string]DevicePolicyRecord,
	force, installedRouter bool,
) (DevicePlan, error) {
	if run == nil {
		return prev, ErrUnavailable
	}
	var upErr, downErr error
	if force || prev.upDirty || !maps.Equal(p.Up, prev.Up) || !slices.Equal(p.Blocked, prev.Blocked) || len(p.Blocked) > 0 {
		upErr = run.Uplink(ctx, p)
	} else if len(p.Up) > 0 {
		upErr = run.CheckUplink(ctx, p)
	}
	// Even if one subsystem fails, rescue must attempt the other one.
	if force || prev.downDirty || !maps.Equal(p.Down, prev.Down) {
		downErr = run.Download(ctx, p.Down, existing, installedRouter)
	} else if len(p.Down) > 0 {
		downErr = run.CheckDownload(ctx, p.Down)
	}
	next := prev
	if upErr == nil {
		next.Up = maps.Clone(p.Up)
		next.Blocked = slices.Clone(p.Blocked)
		next.Until = maps.Clone(p.Until)
		next.upDirty = false
	} else {
		next.upDirty = true
	}
	if downErr == nil {
		next.Down = maps.Clone(p.Down)
		next.downDirty = false
	} else {
		next.downDirty = true
	}
	if err := errors.Join(upErr, downErr); err != nil {
		return next, err
	}
	next.Status = p.Status
	return next, nil
}
