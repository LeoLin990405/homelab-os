package gateway

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/netip"
	"sort"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/sysx"
	"homelab-agent/internal/traffic"
)

type DHCPPool struct {
	Interface string `json:"interface"`
	Start     string `json:"start,omitempty"`
	End       string `json:"end,omitempty"`
	Lease     string `json:"lease,omitempty"`
}

type LedgerAddress struct {
	IP       string `json:"ip"`
	MAC      string `json:"mac,omitempty"`
	Name     string `json:"name,omitempty"`
	Kind     string `json:"kind"`
	Expires  *int64 `json:"expires,omitempty"` // zero denotes an explicitly infinite lease
	LastSeen int64  `json:"lastSeen,omitempty"`
}

type DHCPLedger struct {
	Sources map[string]bool `json:"sources"`
	Pools   []DHCPPool      `json:"pools"`
	Entries []LedgerAddress `json:"entries"`
}

// LedgerDeps supplies runtime commands and enrichment hooks for ReadLedger.
type LedgerDeps struct {
	RunCmd     func(ctx context.Context, name string, args ...string) ([]byte, error)
	ReadLeases func(path string) ([]byte, error)
	Audit      *traffic.ClientAuditStore
	Clients    ClientMaps
}

func poolPrefixes(raw []byte) (map[string]netip.Prefix, bool) {
	var dump struct {
		Interfaces []struct {
			Name      string `json:"interface"`
			Addresses []struct {
				Address string
				Mask    int
			} `json:"ipv4-address"`
		} `json:"interface"`
	}
	if json.Unmarshal(raw, &dump) != nil || dump.Interfaces == nil {
		return nil, false
	}
	out := map[string]netip.Prefix{}
	for _, nic := range dump.Interfaces {
		if len(nic.Addresses) == 0 {
			continue
		}
		addr := nic.Addresses[0]
		if ip, err := netip.ParseAddr(addr.Address); err == nil && ip.Is4() && addr.Mask > 0 && addr.Mask <= 32 {
			out[nic.Name] = netip.PrefixFrom(ip, addr.Mask).Masked()
		}
	}
	return out, true
}

func makePool(s InventorySection, prefix netip.Prefix) DHCPPool {
	o := s.Options
	p := DHCPPool{Interface: o["interface"], Lease: o["leasetime"]}
	if !prefix.IsValid() {
		return p
	}
	start, e1 := strconv.ParseUint(o["start"], 10, 32)
	count, e2 := strconv.ParseUint(o["limit"], 10, 32)
	if e1 != nil || e2 != nil || count == 0 || start+count > uint64(1)<<(32-prefix.Bits()) {
		return p
	}
	ip := prefix.Addr().As4()
	base := binary.BigEndian.Uint32(ip[:])
	binary.BigEndian.PutUint32(ip[:], base+uint32(start))
	p.Start = netip.AddrFrom4(ip).String()
	binary.BigEndian.PutUint32(ip[:], base+uint32(start+count-1))
	p.End = netip.AddrFrom4(ip).String()
	return p
}

func ledgerMAC(s string) string {
	return strings.ToUpper(sysx.NormalizeMAC(s))
}

func BuildLedger(secs []InventorySection, prefixes map[string]netip.Prefix, leases, neighbors []byte, now int64) DHCPLedger {
	out := DHCPLedger{Sources: map[string]bool{"config": true, "leases": true, "neighbors": true}, Pools: []DHCPPool{}, Entries: []LedgerAddress{}}
	type identity struct{ ip, mac string }
	rows := map[identity]*LedgerAddress{}
	static := map[string]map[string]bool{}
	owners := map[string]map[string]bool{}
	row := func(ip, mac string) *LedgerAddress {
		k := identity{ip, mac}
		if rows[k] == nil {
			rows[k] = &LedgerAddress{IP: ip, MAC: mac, Kind: "observed"}
			if owners[ip] == nil {
				owners[ip] = map[string]bool{}
			}
			owners[ip][mac] = true
		}
		return rows[k]
	}
	for _, s := range secs {
		o := s.Options
		if s.Kind == "dhcp" && o["ignore"] != "1" && o["dhcpv4"] != "disabled" {
			out.Pools = append(out.Pools, makePool(s, prefixes[o["interface"]]))
		}
		if s.Kind != "host" {
			continue
		}
		addr, err := netip.ParseAddr(o["ip"])
		if err != nil || !addr.Is4() {
			continue
		}
		macs := strings.Fields(o["mac"])
		if len(macs) == 0 {
			macs = []string{""}
		}
		for _, v := range macs {
			mac := ledgerMAC(v)
			r := row(addr.String(), mac)
			r.Name, r.Kind = o["name"], "static"
			if static[mac] == nil {
				static[mac] = map[string]bool{}
			}
			static[mac][r.IP] = true
		}
	}
	parseLedgerLeases(leases, now, row, out.Sources)
	parseLedgerNeighbors(neighbors, now, row, out.Sources)
	changedMAC := map[string]bool{}
	for _, r := range rows {
		if r.Expires != nil && len(static[r.MAC]) > 0 && !static[r.MAC][r.IP] {
			r.Kind = "conflict"
			changedMAC[r.MAC] = true
		}
	}
	for _, r := range rows {
		if len(owners[r.IP]) > 1 || changedMAC[r.MAC] && static[r.MAC][r.IP] {
			r.Kind = "conflict"
		}
		out.Entries = append(out.Entries, *r)
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		if (a.Kind == "conflict") != (b.Kind == "conflict") {
			return a.Kind == "conflict"
		}
		if a.IP == b.IP {
			return a.MAC < b.MAC
		}
		return netip.MustParseAddr(a.IP).Less(netip.MustParseAddr(b.IP))
	})
	return out
}

func parseLedgerLeases(leases []byte, now int64, row func(ip, mac string) *LedgerAddress, sources map[string]bool) {
	for _, line := range strings.Split(string(leases), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] == "duid" {
			continue
		}
		if len(f) < 4 {
			sources["leases"] = false
			continue
		}
		ip, err := netip.ParseAddr(f[2])
		if err == nil && ip.Is6() {
			continue
		}
		exp, e := strconv.ParseInt(f[0], 10, 64)
		mac := ledgerMAC(f[1])
		if err != nil || !ip.Is4() || mac == "" || e != nil || exp < 0 {
			sources["leases"] = false
			continue
		}
		if exp != 0 && exp <= now {
			continue
		}
		r := row(ip.String(), mac)
		r.Expires = &exp
		if r.Kind != "static" {
			r.Kind = "dynamic"
		}
		if r.Name == "" && f[3] != "*" {
			r.Name = f[3]
		}
	}
}

func parseLedgerNeighbors(neighbors []byte, now int64, row func(ip, mac string) *LedgerAddress, sources map[string]bool) {
	for _, line := range strings.Split(string(neighbors), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		ip, err := netip.ParseAddr(f[0])
		if err != nil {
			sources["neighbors"] = false
			continue
		}
		state := f[len(f)-1]
		if !ip.Is4() || state == "FAILED" || state == "INCOMPLETE" {
			continue
		}
		for i := 1; i+1 < len(f); i++ {
			if f[i] != "lladdr" {
				continue
			}
			mac := ledgerMAC(f[i+1])
			if mac == "" {
				sources["neighbors"] = false
				break
			}
			r := row(ip.String(), mac)
			if state == "REACHABLE" {
				r.LastSeen = now
			}
			break
		}
	}
}

func ReadLedger(ctx context.Context, secs []InventorySection, configKnown, withPools bool, deps LedgerDeps) DHCPLedger {
	var prefixes map[string]netip.Prefix
	var netKnown bool
	if withPools && deps.RunCmd != nil {
		b, err := deps.RunCmd(ctx, "ubus", "call", "network.interface", "dump")
		if err == nil {
			prefixes, netKnown = poolPrefixes(b)
		}
	}
	var leases []byte
	var lerr error
	if deps.ReadLeases != nil {
		leases, lerr = deps.ReadLeases("/tmp/dhcp.leases")
	}
	var neighbors []byte
	var nerr error
	if deps.RunCmd != nil {
		neighbors, nerr = deps.RunCmd(ctx, "ip", "-4", "neigh", "show", "dev", "br-lan")
		if nerr != nil {
			neighbors = nil
		}
	}
	out := BuildLedger(secs, prefixes, leases, neighbors, time.Now().Unix())
	out.Sources["config"], out.Sources["interfaces"] = configKnown, netKnown
	out.Sources["neighbors"] = out.Sources["neighbors"] && nerr == nil
	out.Sources["leases"] = out.Sources["leases"] && lerr == nil
	if deps.Audit != nil {
		deps.Audit.Mu.RLock()
		for i := range out.Entries {
			r := &out.Entries[i]
			if tr := deps.Audit.Tracks[r.MAC]; tr != nil && tr.IP == r.IP {
				r.LastSeen = max(r.LastSeen, tr.LastSeen)
				if r.Name == "" {
					r.Name = tr.Name
				}
			}
		}
		deps.Audit.Mu.RUnlock()
	}
	if deps.Clients.Mu != nil && deps.Clients.Aliases != nil {
		deps.Clients.Mu.Lock()
		for i := range out.Entries {
			if alias := (*deps.Clients.Aliases)[out.Entries[i].MAC]; alias != "" {
				out.Entries[i].Name = alias
			}
		}
		deps.Clients.Mu.Unlock()
	}
	return out
}

func (d DHCPLedger) CheckPin(ip, mac string) (int, string) {
	for _, r := range d.Entries {
		if r.IP == ip && r.MAC != mac {
			return 409, fmt.Sprintf("地址 %s 已被占用或存在冲突", ip)
		}
	}
	if !d.Sources["config"] || !d.Sources["leases"] || !d.Sources["neighbors"] {
		return 503, "DHCP 冲突检查数据不完整"
	}
	return 0, ""
}
