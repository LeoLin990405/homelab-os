package main

import (
	"context"
	"encoding/json"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

type tailscalePeerEntry struct {
	HostName    string
	DNSName     string
	OS          string
	TailscaleIP string
	DirectIP    string
	Relay       string
	Online      bool
	Self        bool
}

var tsPeersCache struct {
	mu      sync.RWMutex
	peers   []tailscalePeerEntry
	fetched time.Time
	loading bool
}

func extractAddrIP(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(s); err == nil {
		return strings.TrimSpace(h)
	}
	return s
}

func readTailscalePeersLive() []tailscalePeerEntry {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := sysx.Command(ctx, "tailscale", "status", "--json").Output()
	if err != nil {
		return nil
	}
	var parsed struct {
		Self struct {
			HostName     string   `json:"HostName"`
			DNSName      string   `json:"DNSName"`
			OS           string   `json:"OS"`
			TailscaleIPs []string `json:"TailscaleIPs"`
		} `json:"Self"`
		Peer map[string]struct {
			HostName     string   `json:"HostName"`
			DNSName      string   `json:"DNSName"`
			OS           string   `json:"OS"`
			TailscaleIPs []string `json:"TailscaleIPs"`
			CurAddr      string   `json:"CurAddr"`
			Relay        string   `json:"Relay"`
			Online       bool     `json:"Online"`
		} `json:"Peer"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil
	}
	out := make([]tailscalePeerEntry, 0, len(parsed.Peer)+1)
	if len(parsed.Self.TailscaleIPs) > 0 {
		out = append(out, tailscalePeerEntry{
			HostName:    strings.TrimSpace(parsed.Self.HostName),
			DNSName:     strings.TrimSuffix(strings.TrimSpace(parsed.Self.DNSName), "."),
			OS:          strings.TrimSpace(parsed.Self.OS),
			TailscaleIP: strings.TrimSpace(parsed.Self.TailscaleIPs[0]),
			Online:      true,
			Self:        true,
		})
	}
	for _, p := range parsed.Peer {
		if len(p.TailscaleIPs) == 0 {
			continue
		}
		out = append(out, tailscalePeerEntry{
			HostName:    strings.TrimSpace(p.HostName),
			DNSName:     strings.TrimSuffix(strings.TrimSpace(p.DNSName), "."),
			OS:          strings.TrimSpace(p.OS),
			TailscaleIP: strings.TrimSpace(p.TailscaleIPs[0]),
			DirectIP:    extractAddrIP(p.CurAddr),
			Relay:       strings.TrimSpace(p.Relay),
			Online:      p.Online,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].HostName < out[j].HostName })
	return out
}

func cachedTailscalePeersSnapshot() []tailscalePeerEntry {
	tsPeersCache.mu.RLock()
	fresh := !tsPeersCache.fetched.IsZero() && time.Since(tsPeersCache.fetched) < 30*time.Second
	loading := tsPeersCache.loading
	snap := append([]tailscalePeerEntry(nil), tsPeersCache.peers...)
	tsPeersCache.mu.RUnlock()
	if !fresh && !loading {
		tsPeersCache.mu.Lock()
		if !tsPeersCache.loading {
			tsPeersCache.loading = true
			go func() {
				defer recoverTask("tailscale.peers")
				peers := readTailscalePeersLive()
				tsPeersCache.mu.Lock()
				if peers != nil {
					tsPeersCache.peers = peers
				}
				tsPeersCache.fetched = time.Now()
				tsPeersCache.loading = false
				tsPeersCache.mu.Unlock()
			}()
		}
		tsPeersCache.mu.Unlock()
	}
	return snap
}

func normHostToken(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.TrimSuffix(s, ".lan")
	s = strings.TrimSuffix(s, ".local")
	return s
}

func hostIPOnly(host string) string {
	h := strings.TrimSpace(host)
	if h == "" {
		return ""
	}
	if ip, _, err := net.SplitHostPort(h); err == nil {
		return strings.TrimSpace(ip)
	}
	return h
}

func peerMatchesNode(p tailscalePeerEntry, node FleetNodeTelemetry, cfg config.FleetNodeConfig, ipSet map[string]bool) bool {
	if p.Self {
		return false
	}
	if ipSet[p.TailscaleIP] || (p.DirectIP != "" && ipSet[p.DirectIP]) {
		return true
	}
	id := strings.ToLower(strings.TrimSpace(node.ID))
	alias := strings.ToLower(strings.TrimSpace(cfg.SSHAlias))
	ph := normHostToken(p.HostName)
	if ph == "" {
		return false
	}
	if ph == id || (alias != "" && ph == alias) {
		return true
	}
	return id != "" && len(id) >= 3 && (strings.HasSuffix(ph, "-"+id) || strings.HasPrefix(ph, id+"-"))
}

func clientMatchesNode(c ClientTelemetry, node FleetNodeTelemetry, ipSet, macSet map[string]bool) bool {
	if c.IP != "" && ipSet[c.IP] {
		return true
	}
	if mac := strings.ToUpper(strings.TrimSpace(c.MAC)); mac != "" && macSet[mac] {
		return true
	}
	id := normHostToken(node.ID)
	ch := normHostToken(c.Hostname)
	ca := normHostToken(c.Alias)
	if id != "" && len(id) >= 3 {
		if ch == id || ca == id {
			return true
		}
		if strings.Contains(ch, "-"+id) || strings.HasSuffix(ch, id) && len(ch) <= len(id)+6 {
			return true
		}
	}
	return false
}

func extractAliasPortLabel(alias string) string {
	s := strings.TrimSpace(alias)
	if s == "" {
		return ""
	}
	for _, pair := range [][2]string{{"（", "）"}, {"(", ")"}} {
		if i := strings.LastIndex(s, pair[0]); i >= 0 {
			rest := s[i+len(pair[0]):]
			if j := strings.Index(rest, pair[1]); j > 0 {
				if lbl := strings.TrimSpace(rest[:j]); lbl != "" {
					return lbl
				}
			}
		}
	}
	return ""
}

func resolveHumanUplink(site *config.SiteConfig, uplink string) string {
	u := strings.TrimSpace(uplink)
	if u == "" {
		return ""
	}
	if strings.EqualFold(u, "router") {
		if site != nil {
			return site.RouterDisplayName()
		}
		return "主路由"
	}
	if site != nil {
		for _, ap := range site.APNodes {
			if strings.EqualFold(ap.ID, u) && strings.TrimSpace(ap.Name) != "" {
				return strings.TrimSpace(ap.Name)
			}
		}
	}
	return u
}

func buildClientInterfaceLabel(c ClientTelemetry) (string, string) {
	kind := "wifi"
	if c.Band == "wired" {
		kind = "wired"
	}
	if portLbl := extractAliasPortLabel(c.Alias); portLbl != "" {
		return portLbl, kind
	}
	if c.Band == "wired" {
		if c.LinkSpeedMbps >= 2500 {
			return "有线 2.5GbE", "wired"
		}
		if c.LinkSpeedMbps >= 1000 {
			return "有线 1GbE", "wired"
		}
		return "有线网口", "wired"
	}
	if c.Band != "" {
		return "Wi-Fi " + strings.ToUpper(c.Band), "wifi"
	}
	return "Wi-Fi", "wifi"
}

func attachMachineInterfaces(
	site *config.SiteConfig,
	nodes []FleetNodeTelemetry,
	clients []ClientTelemetry,
	tsPeers []tailscalePeerEntry,
) {
	if len(nodes) == 0 {
		return
	}
	cfgByID := make(map[string]config.FleetNodeConfig, len(nodes))
	if site != nil {
		for _, fn := range site.FleetNodes {
			cfgByID[strings.ToLower(strings.TrimSpace(fn.ID))] = fn
		}
	}
	oobByParent := make(map[string]FleetNodeTelemetry)
	for _, n := range nodes {
		low := strings.ToLower(strings.TrimSpace(n.ID))
		if strings.HasSuffix(low, "-ilo") {
			oobByParent[strings.TrimSuffix(low, "-ilo")] = n
		}
	}

	for i := range nodes {
		node := &nodes[i]
		lowID := strings.ToLower(strings.TrimSpace(node.ID))
		cfg := cfgByID[lowID]
		// Sub-services with host:port share a parent machine; skip grabbing LAN NICs.
		if strings.Contains(node.Host, ":") {
			continue
		}
		ipSet := make(map[string]bool, 4)
		macSet := make(map[string]bool, 4)
		primaryIP := hostIPOnly(node.Host)
		if primaryIP != "" {
			ipSet[primaryIP] = true
		}
		for _, ip := range cfg.ExtraIPs {
			if s := hostIPOnly(ip); s != "" {
				ipSet[s] = true
			}
		}
		if mac := strings.ToUpper(strings.TrimSpace(node.MAC)); mac != "" {
			macSet[mac] = true
		}
		if mac := strings.ToUpper(strings.TrimSpace(cfg.WolMAC)); mac != "" {
			macSet[mac] = true
		}
		for _, mac := range cfg.ExtraMACs {
			if m := strings.ToUpper(strings.TrimSpace(mac)); m != "" {
				macSet[m] = true
			}
		}

		var matchedPeer *tailscalePeerEntry
		for pi := range tsPeers {
			if peerMatchesNode(tsPeers[pi], *node, cfg, ipSet) {
				matchedPeer = &tsPeers[pi]
				if tsPeers[pi].DirectIP != "" {
					ipSet[tsPeers[pi].DirectIP] = true
				}
				break
			}
		}

		var ifaces []model.FleetInterfaceTelemetry
		seenIP := make(map[string]bool, 4)
		for ci := range clients {
			c := &clients[ci]
			if !clientMatchesNode(*c, *node, ipSet, macSet) {
				continue
			}
			if c.MachineID == "" {
				c.MachineID = node.ID
				c.MachineName = node.Name
			}
			label, kind := buildClientInterfaceLabel(*c)
			ifaces = append(ifaces, model.FleetInterfaceTelemetry{
				Label:     label,
				IP:        c.IP,
				MAC:       c.MAC,
				Kind:      kind,
				Band:      c.Band,
				SpeedMbps: c.LinkSpeedMbps,
				SignalDbm: c.SignalDbm,
				Uplink:    resolveHumanUplink(site, c.UplinkNode),
				Online:    c.Online,
				Primary:   c.IP == primaryIP,
				RxMbps:    c.RxMbps,
				TxMbps:    c.TxMbps,
			})
			if c.IP != "" {
				seenIP[c.IP] = true
			}
		}

		node.Interfaces = appendFallbackMachineInterfaces(ifaces, seenIP, *node, cfg, primaryIP, matchedPeer, oobByParent[lowID])
	}
}

func appendFallbackMachineInterfaces(
	ifaces []model.FleetInterfaceTelemetry,
	seenIP map[string]bool,
	node FleetNodeTelemetry,
	cfg config.FleetNodeConfig,
	primaryIP string,
	matchedPeer *tailscalePeerEntry,
	oob FleetNodeTelemetry,
) []model.FleetInterfaceTelemetry {
	if primaryIP != "" && !seenIP[primaryIP] {
		kind, ifaceLabel := "wired", "主接口"
		if strings.HasPrefix(primaryIP, "100.") {
			kind, ifaceLabel = "tailscale", "Tailscale"
		}
		ifaces = append(ifaces, model.FleetInterfaceTelemetry{
			Label: ifaceLabel, IP: primaryIP, MAC: strings.ToUpper(strings.TrimSpace(node.MAC)),
			Kind: kind, Online: node.Online, Primary: true,
		})
		seenIP[primaryIP] = true
	}
	if matchedPeer != nil && matchedPeer.TailscaleIP != "" && !seenIP[matchedPeer.TailscaleIP] {
		uplink := "Tailscale 直连"
		if matchedPeer.DirectIP == "" && matchedPeer.Relay != "" {
			uplink = "Tailscale 中继"
		}
		ifaces = append(ifaces, model.FleetInterfaceTelemetry{
			Label: "Tailscale 隧道", IP: matchedPeer.TailscaleIP, Kind: "tailscale",
			Uplink: uplink, Online: matchedPeer.Online,
		})
		seenIP[matchedPeer.TailscaleIP] = true
	}
	for _, extra := range cfg.ExtraIPs {
		eip := hostIPOnly(extra)
		if eip != "" && !seenIP[eip] {
			kind, label := "wired", "扩展网口"
			if strings.HasPrefix(eip, "100.") {
				kind, label = "tailscale", "Tailscale 隧道"
			}
			ifaces = append(ifaces, model.FleetInterfaceTelemetry{Label: label, IP: eip, Kind: kind, Online: false})
			seenIP[eip] = true
		}
	}
	if oob.ID != "" {
		if oobIP := hostIPOnly(oob.Host); oobIP != "" && !seenIP[oobIP] {
			ifaces = append(ifaces, model.FleetInterfaceTelemetry{
				Label: "iLO 带外", IP: oobIP, MAC: oob.MAC, Kind: "oob", Online: oob.Online,
			})
		}
	}
	return ifaces
}
