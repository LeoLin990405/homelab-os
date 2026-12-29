package main

import (
	"fmt"
	"net"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
)

type HomeTopoInterface struct {
	IP     string `json:"ip,omitempty"`
	MAC    string `json:"mac,omitempty"`
	Band   string `json:"band,omitempty"`
	Online bool   `json:"online"`
}

type HomeTopoNode struct {
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	Role           string              `json:"role,omitempty"`
	Kind           string              `json:"kind"` // "internet"|"modem"|"router"|"ap"|"switch"|"nas"|"server"|"desktop"|"phone"|"vps"|"group"
	Host           string              `json:"host,omitempty"`
	Group          string              `json:"group,omitempty"`
	Online         bool                `json:"online"`
	Standby        bool                `json:"standby,omitempty"`
	LatencyMs      *float64            `json:"latencyMs,omitempty"`
	TempC          *float64            `json:"tempC,omitempty"`
	Load1          *float64            `json:"load1,omitempty"`
	MemPct         *float64            `json:"memPct,omitempty"`
	InterfaceCount int                 `json:"interfaceCount,omitempty"`
	Interfaces     []HomeTopoInterface `json:"interfaces,omitempty"`
	MachineID      string              `json:"machineId,omitempty"`
	HasTerminal    bool                `json:"hasTerminal,omitempty"`
	AutoDiscovered bool                `json:"autoDiscovered,omitempty"`
	Detail         string              `json:"detail,omitempty"`
	Children       []HomeTopoNode      `json:"children,omitempty"`
}

func normTopoMAC(mac string) string {
	return strings.NewReplacer(":", "", "-", "").Replace(strings.ToLower(strings.TrimSpace(mac)))
}

func isTopoWordMatch(s, word string) bool {
	return slices.Contains(strings.FieldsFunc(s, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	}), word)
}

func containsAnySubstr(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func inferClientTopoKind(name, role string) string {
	s := strings.ToLower(strings.TrimSpace(name + " " + role))
	if s == "" {
		return "desktop"
	}
	if isTopoWordMatch(s, "ap") || containsAnySubstr(s, "ax6000", "ax3000", "openwrt", "mesh", "router") {
		return "ap"
	}
	if containsAnySubstr(s, "switch", "mercury") {
		return "switch"
	}
	if containsAnySubstr(s, "nas", "synology", "qnap", "zspace", "fnos") {
		return "nas"
	}
	if containsAnySubstr(s, "iphone", "android", "phone", "xiaomi", "huawei", "pixel", "galaxy", "oppo", "vivo") {
		return "phone"
	}
	if containsAnySubstr(s, "ubuntu", "debian", "proxmox", "k3s", "server", "linux") {
		return "server"
	}
	return "desktop"
}

func clientTopoNodeID(prefix, mac, ip string) string {
	if nm := normTopoMAC(mac); nm != "" {
		return prefix + "-" + nm
	}
	return prefix + "-" + strings.ReplaceAll(strings.TrimSpace(ip), ".", "-")
}

func addFleetNodeEndpoints(fn config.FleetNodeConfig, ips, macs map[string]bool) {
	if ip := strings.TrimSpace(fn.Host); ip != "" {
		ips[ip] = true
	}
	for _, ip := range fn.ExtraIPs {
		if s := strings.TrimSpace(ip); s != "" {
			ips[s] = true
		}
	}
	if nm := normTopoMAC(fn.MAC); nm != "" {
		macs[nm] = true
	}
	for _, m := range fn.ExtraMACs {
		if nm := normTopoMAC(m); nm != "" {
			macs[nm] = true
		}
	}
}

func recordTopoNodeEndpoints(n HomeTopoNode, ips, macs map[string]bool) {
	if ip := strings.TrimSpace(n.Host); ip != "" {
		ips[ip] = true
	}
	for _, ic := range n.Interfaces {
		if ip := strings.TrimSpace(ic.IP); ip != "" {
			ips[ip] = true
		}
		if nm := normTopoMAC(ic.MAC); nm != "" {
			macs[nm] = true
		}
	}
}

func fleetNodeZoneTags(site *config.SiteConfig) map[string]map[string]bool {
	out := make(map[string]map[string]bool)
	if site == nil {
		return out
	}
	for _, fn := range site.FleetNodes {
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		if id == "" {
			continue
		}
		for _, t := range fn.Tags {
			lt := strings.ToLower(strings.TrimSpace(t))
			if lt == "" || slices.Contains([]string{"router", "ap", "openwrt", "gateway", "modem", "switch", "mesh", "wifi", "lan", "network", "ssh"}, lt) {
				continue
			}
			if out[id] == nil {
				out[id] = make(map[string]bool)
			}
			out[id][lt] = true
		}
	}
	return out
}

func shareTopoTag(a, b map[string]bool) bool {
	for t := range a {
		if b[t] {
			return true
		}
	}
	return false
}

func collectBlockedTopoEndpoints(site *config.SiteConfig) (map[string]bool, map[string]bool) {
	blockedIPs, blockedMACs := make(map[string]bool), make(map[string]bool)
	if site == nil {
		return blockedIPs, blockedMACs
	}
	for _, fn := range site.FleetNodes {
		if id := strings.ToLower(strings.TrimSpace(fn.ID)); id != "" && isSiteHostBlocked(site, id) {
			addFleetNodeEndpoints(fn, blockedIPs, blockedMACs)
		}
	}
	return blockedIPs, blockedMACs
}

func isTopoClientBlocked(site *config.SiteConfig, ip, mac string, names []string, blockedIPs, blockedMACs map[string]bool) bool {
	if normIP := strings.TrimSpace(ip); normIP != "" {
		if blockedIPs[normIP] || isSiteHostBlocked(site, normIP) {
			return true
		}
	}
	if nm := normTopoMAC(mac); nm != "" && blockedMACs[nm] {
		return true
	}
	for _, name := range names {
		n := strings.TrimSpace(name)
		if n == "" {
			continue
		}
		if isSiteHostBlocked(site, n) {
			return true
		}
		if short := strings.SplitN(n, ".", 2)[0]; short != "" && short != n && isSiteHostBlocked(site, short) {
			return true
		}
	}
	return false
}

func isTopologyExcludedFleetNode(fn config.FleetNodeConfig) bool {
	if strings.Contains(strings.TrimSpace(fn.Host), ":") {
		return true
	}
	return nodeHasTag(fn.Tags, "service") || nodeHasTag(fn.Tags, "ilo")
}

func topoNodeHasTerminal(fn config.FleetNodeConfig, osName string, isLocalGw bool) bool {
	if isLocalGw {
		return true
	}
	for _, t := range []string{"modem", "switch", "phone", "mobile", "iot", "service", "ilo", "camera", "printer"} {
		if nodeHasTag(fn.Tags, t) {
			return false
		}
	}
	if strings.TrimSpace(fn.SSHAlias) != "" {
		return true
	}
	if nodeHasTag(fn.Tags, "ap") {
		return fn.Port == 22
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(fn.URL)), "icmp://") {
		return false
	}
	return fn.Port == 22 || osName == "linux" || osName == "macos" || osName == "windows" || osName == "openwrt"
}

func ipv4Slash24(host string) string {
	ip := net.ParseIP(strings.TrimSpace(host)).To4()
	if ip == nil {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.", ip[0], ip[1], ip[2])
}

func classifyTopoKind(fn config.FleetNodeConfig, osName string, isLocalGw bool) string {
	if nodeHasTag(fn.Tags, "modem") {
		return "modem"
	}
	if isLocalGw {
		return "router"
	}
	if nodeHasTag(fn.Tags, "ap") {
		return "ap"
	}
	if nodeHasTag(fn.Tags, "switch") {
		return "switch"
	}
	if nodeHasTag(fn.Tags, "router") {
		return "router"
	}
	if nodeHasTag(fn.Tags, "vps") || strings.HasPrefix(strings.ToLower(fn.ID), "vps-") {
		return "vps"
	}
	if nodeHasTag(fn.Tags, "nas") || strings.Contains(strings.ToLower(fn.Role), "nas") {
		return "nas"
	}
	if nodeHasTag(fn.Tags, "phone") || nodeHasTag(fn.Tags, "mobile") || strings.Contains(strings.ToLower(fn.Role), "phone") {
		return "phone"
	}
	if osName == "macos" || osName == "windows" || nodeHasTag(fn.Tags, "desktop") {
		return "desktop"
	}
	return "server"
}

func buildFleetTopoNode(fn config.FleetNodeConfig, osName string, isLocalGw bool, ft *FleetNodeTelemetry, ifaces []HomeTopoInterface) HomeTopoNode {
	id := strings.ToLower(strings.TrimSpace(fn.ID))
	name := strings.TrimSpace(fn.Name)
	if name == "" {
		name = id
	}
	online := isLocalGw
	if ft != nil && ft.Online {
		online = true
	}
	for _, ic := range ifaces {
		if ic.Online {
			online = true
			break
		}
	}
	standby := !online && (strings.EqualFold(strings.TrimSpace(fn.PowerMode), "on-demand") || strings.TrimSpace(fn.SleepMethod) != "")
	node := HomeTopoNode{
		ID:             id,
		Name:           name,
		Role:           strings.TrimSpace(fn.Role),
		Kind:           classifyTopoKind(fn, osName, isLocalGw),
		Host:           strings.TrimSpace(fn.Host),
		Group:          strings.TrimSpace(fn.Group),
		Online:         online,
		Standby:        standby,
		InterfaceCount: len(ifaces),
		Interfaces:     ifaces,
		MachineID:      id,
		HasTerminal:    topoNodeHasTerminal(fn, osName, isLocalGw),
	}
	if ft != nil {
		node.LatencyMs = ft.LatencyMs
		node.TempC = ft.TempC
		node.Load1 = ft.Load1
		if ft.MemTotalGB != nil && *ft.MemTotalGB > 0 && ft.MemUsedGB != nil {
			p := round1((*ft.MemUsedGB / *ft.MemTotalGB) * 100.0)
			node.MemPct = &p
		}
	}
	return node
}

func buildHomeTopologyPayload(a *Agent) map[string]any {
	site := a.siteConfig()
	fleetMap, hostMap, _ := snapshotTerminalMaps(a)

	a.cache.mu.RLock()
	clients := append([]ClientTelemetry(nil), a.cache.cachedClients...)
	sys := a.cache.cachedSystem
	spoke := a.cache.spoke.WithFreshness(time.Now())
	a.cache.mu.RUnlock()

	tree, summary := buildHomeTopologyTree(site, sys, fleetMap, hostMap, clients, spoke)
	return map[string]any{
		"ok":          true,
		"generatedAt": time.Now().UnixMilli(),
		"summary":     summary,
		"tree":        tree,
	}
}

func (h servicesRoutes) handleV2TopologyHome(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, buildHomeTopologyPayload(h.a))
}

type homeTopoBuckets struct {
	modemCfg                *config.FleetNodeConfig
	modemPrefix             string
	localGwNode             *HomeTopoNode
	upstreamNodes           []HomeTopoNode
	secondaryRouters        []HomeTopoNode
	secondaryRouterPrefixes map[string]string
	secondaryAPs            []HomeTopoNode
	primaryAPs              []HomeTopoNode
	wiredNodes              []HomeTopoNode
	vpsNodes                []HomeTopoNode
	wifiFleetByAP           map[string][]HomeTopoNode
	unmatchedWifiByAP       map[string][]ClientTelemetry
	unmatchedWired          []ClientTelemetry
}

func groupTopologyClients(site *config.SiteConfig, clients []ClientTelemetry) (map[string][]HomeTopoInterface, map[string]string, map[string][]ClientTelemetry, []ClientTelemetry) {
	ifacesByMachine := make(map[string][]HomeTopoInterface)
	wifiUplinkByMachine := make(map[string]string)
	unmatchedWifiByAP := make(map[string][]ClientTelemetry)
	var unmatchedWired []ClientTelemetry
	for _, c := range clients {
		mid := strings.ToLower(strings.TrimSpace(c.MachineID))
		band := strings.ToLower(strings.TrimSpace(c.Band))
		uplink := strings.ToLower(strings.TrimSpace(c.UplinkNode))
		if mid != "" {
			if isSiteHostBlocked(site, mid) {
				continue
			}
			ifacesByMachine[mid] = append(ifacesByMachine[mid], HomeTopoInterface{IP: c.IP, MAC: c.MAC, Band: c.Band, Online: c.Online})
			if c.Online && band != "" && band != "wired" && uplink != "" {
				wifiUplinkByMachine[mid] = uplink
			}
			continue
		}
		if !c.Online {
			continue
		}
		if band != "" && band != "wired" && uplink != "" {
			unmatchedWifiByAP[uplink] = append(unmatchedWifiByAP[uplink], c)
		} else if band == "wired" || (band == "" && uplink == "") {
			unmatchedWired = append(unmatchedWired, c)
		}
	}
	return ifacesByMachine, wifiUplinkByMachine, unmatchedWifiByAP, unmatchedWired
}

func classifyTopologyBuckets(
	site *config.SiteConfig,
	fleetMap map[string]FleetNodeTelemetry,
	hostMap map[string]model.SpokeHostDetail,
	clients []ClientTelemetry,
) homeTopoBuckets {
	ifacesByMachine, wifiUplinkByMachine, unmatchedWifiByAP, unmatchedWired := groupTopologyClients(site, clients)
	b := homeTopoBuckets{
		secondaryRouterPrefixes: make(map[string]string),
		wifiFleetByAP:           make(map[string][]HomeTopoNode),
		unmatchedWifiByAP:       unmatchedWifiByAP,
		unmatchedWired:          unmatchedWired,
	}
	primaryPrefix := ipv4Slash24(site.GatewayIP)
	for i := range site.FleetNodes {
		fn := &site.FleetNodes[i]
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		if id != "" && !isSiteHostBlocked(site, id) && nodeHasTag(fn.Tags, "modem") {
			b.modemCfg = fn
			b.modemPrefix = ipv4Slash24(fn.Host)
			break
		}
	}

	placedIDs := make(map[string]bool)
	apUplinkByID := make(map[string]string)
	if site != nil {
		for _, ap := range site.APNodes {
			aid := strings.ToLower(strings.TrimSpace(ap.ID))
			up := strings.ToLower(strings.TrimSpace(ap.UplinkNode))
			if aid != "" && up != "" {
				apUplinkByID[aid] = up
			}
		}
	}
	for _, fn := range site.FleetNodes {
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		if id == "" || isSiteHostBlocked(site, id) || isTopologyExcludedFleetNode(fn) || (b.modemCfg != nil && strings.EqualFold(b.modemCfg.ID, fn.ID)) {
			continue
		}
		osName := normalizeTerminalOS(fn.OS, hostMap[id].OS)
		localGw := isLocalGatewayNode(site, fn)
		var ftPtr *FleetNodeTelemetry
		if ft, ok := fleetMap[id]; ok {
			cp := ft
			ftPtr = &cp
		}
		node := buildFleetTopoNode(fn, osName, localGw, ftPtr, ifacesByMachine[id])
		prefix := ipv4Slash24(fn.Host)
		switch {
		case localGw:
			cp := node
			cp.Kind = "router"
			b.localGwNode = &cp
			placedIDs[id] = true
		case isSecondaryOpenWrtRouter(site, fn, osName, strings.TrimSpace(fn.SSHAlias)):
			b.secondaryRouters = append(b.secondaryRouters, node)
			if prefix != "" && prefix != b.modemPrefix {
				b.secondaryRouterPrefixes[id] = prefix
			}
			placedIDs[id] = true
		case b.modemPrefix != "" && prefix == b.modemPrefix && (node.Kind == "ap" || node.Kind == "router"):
			b.upstreamNodes = append(b.upstreamNodes, node)
			placedIDs[id] = true
		case node.Kind == "router" && (nodeHasTag(fn.Tags, "downstairs") || (primaryPrefix != "" && prefix != "" && prefix != primaryPrefix)):
			b.secondaryRouters = append(b.secondaryRouters, node)
			if prefix != "" {
				b.secondaryRouterPrefixes[id] = prefix
			}
			placedIDs[id] = true
		}
	}

	secRouterIDs := make(map[string]bool, len(b.secondaryRouters))
	for _, sr := range b.secondaryRouters {
		secRouterIDs[strings.ToLower(strings.TrimSpace(sr.ID))] = true
	}

	for _, fn := range site.FleetNodes {
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		if id == "" || placedIDs[id] || isSiteHostBlocked(site, id) || isTopologyExcludedFleetNode(fn) || (b.modemCfg != nil && strings.EqualFold(b.modemCfg.ID, fn.ID)) {
			continue
		}
		osName := normalizeTerminalOS(fn.OS, hostMap[id].OS)
		var ftPtr *FleetNodeTelemetry
		if ft, ok := fleetMap[id]; ok {
			cp := ft
			ftPtr = &cp
		}
		node := buildFleetTopoNode(fn, osName, false, ftPtr, ifacesByMachine[id])
		prefix := ipv4Slash24(fn.Host)
		if node.Kind == "vps" {
			b.vpsNodes = append(b.vpsNodes, node)
			continue
		}
		if node.Kind == "ap" {
			explicitUp := apUplinkByID[id]
			isSecAP := len(b.secondaryRouters) > 0 && (secRouterIDs[explicitUp] || nodeHasTag(fn.Tags, "downstairs") || (primaryPrefix != "" && prefix != "" && prefix != primaryPrefix))
			if isSecAP {
				b.secondaryAPs = append(b.secondaryAPs, node)
			} else {
				b.primaryAPs = append(b.primaryAPs, node)
			}
			continue
		}
		if apID := wifiUplinkByMachine[id]; apID != "" {
			b.wifiFleetByAP[apID] = append(b.wifiFleetByAP[apID], node)
			continue
		}
		b.wiredNodes = append(b.wiredNodes, node)
	}
	return b
}

func appendUnmatchedWiredClients(
	site *config.SiteConfig,
	b *homeTopoBuckets,
	blockedIPs, blockedMACs map[string]bool,
) {
	if len(b.unmatchedWired) == 0 {
		return
	}
	seenIPs, seenMACs := make(map[string]bool), make(map[string]bool)
	if b.localGwNode != nil {
		recordTopoNodeEndpoints(*b.localGwNode, seenIPs, seenMACs)
	}
	for _, list := range [][]HomeTopoNode{b.upstreamNodes, b.secondaryRouters, b.secondaryAPs, b.primaryAPs, b.wiredNodes, b.vpsNodes} {
		for _, n := range list {
			recordTopoNodeEndpoints(n, seenIPs, seenMACs)
		}
	}
	for _, list := range b.wifiFleetByAP {
		for _, n := range list {
			recordTopoNodeEndpoints(n, seenIPs, seenMACs)
		}
	}
	if site != nil {
		if ip := strings.TrimSpace(site.GatewayIP); ip != "" {
			seenIPs[ip] = true
		}
		for _, fn := range site.FleetNodes {
			if !isTopologyExcludedFleetNode(fn) {
				addFleetNodeEndpoints(fn, seenIPs, seenMACs)
			}
		}
		for _, ap := range site.APNodes {
			if ip := strings.TrimSpace(ap.IP); ip != "" {
				seenIPs[ip] = true
			}
		}
	}
	for _, c := range b.unmatchedWired {
		ip := strings.TrimSpace(c.IP)
		mac := strings.TrimSpace(c.MAC)
		nm := normTopoMAC(mac)
		if (ip == "" && nm == "") || (ip != "" && seenIPs[ip]) || (nm != "" && seenMACs[nm]) {
			continue
		}
		if isTopoClientBlocked(site, ip, mac, []string{c.Alias, c.Hostname}, blockedIPs, blockedMACs) {
			continue
		}
		name := firstNonEmptyStr(c.Alias, c.Hostname, c.Model, ip)
		band := firstNonEmptyStr(c.Band, "wired")
		ifaces := []HomeTopoInterface{{IP: ip, MAC: mac, Band: band, Online: c.Online}}
		b.wiredNodes = append(b.wiredNodes, HomeTopoNode{
			ID:             clientTopoNodeID("client", mac, ip),
			Name:           name,
			Role:           firstNonEmptyStr(c.Model, band),
			Kind:           inferClientTopoKind(strings.Join([]string{c.Alias, c.Hostname, c.Model}, " "), band),
			Host:           ip,
			Online:         c.Online,
			AutoDiscovered: true,
			InterfaceCount: len(ifaces),
			Interfaces:     ifaces,
		})
		if ip != "" {
			seenIPs[ip] = true
		}
		if nm != "" {
			seenMACs[nm] = true
		}
	}
}

func attachSecondaryRouterClients(
	site *config.SiteConfig,
	b *homeTopoBuckets,
	spoke *model.SpokeSnapshot,
	blockedIPs, blockedMACs map[string]bool,
) int {
	secondaryClientsCount := 0
	zoneTags := fleetNodeZoneTags(site)
	primaryPrefix := ""
	apUplinkByID := make(map[string]string)
	if site != nil {
		primaryPrefix = ipv4Slash24(site.GatewayIP)
		for _, ap := range site.APNodes {
			aid := strings.ToLower(strings.TrimSpace(ap.ID))
			up := strings.ToLower(strings.TrimSpace(ap.UplinkNode))
			if aid != "" && up != "" {
				apUplinkByID[aid] = up
			}
		}
	}
	secRouterIDs := make(map[string]bool, len(b.secondaryRouters))
	for _, sr := range b.secondaryRouters {
		secRouterIDs[strings.ToLower(strings.TrimSpace(sr.ID))] = true
	}
	attachedAP := make(map[string]bool)
	for i := range b.secondaryRouters {
		rid := strings.ToLower(strings.TrimSpace(b.secondaryRouters[i].ID))
		rPrefix := b.secondaryRouterPrefixes[rid]
		secIPs, secMACs := make(map[string]bool), make(map[string]bool)
		recordTopoNodeEndpoints(b.secondaryRouters[i], secIPs, secMACs)
		clientIPs, clientPrefixes := make(map[string]bool), make(map[string]bool)
		if spoke != nil {
			for _, rc := range spoke.RouterClients[rid] {
				if ip := strings.TrimSpace(rc.IP); ip != "" {
					clientIPs[ip] = true
					if p := ipv4Slash24(ip); p != "" {
						clientPrefixes[p] = true
					}
				}
			}
		}
		for _, sap := range b.secondaryAPs {
			if attachedAP[sap.ID] {
				continue
			}
			sapID := strings.ToLower(strings.TrimSpace(sap.ID))
			explicitUp := apUplinkByID[sapID]
			var matched bool
			if explicitUp != "" && secRouterIDs[explicitUp] {
				matched = explicitUp == rid
			} else {
				sapIP := strings.TrimSpace(sap.Host)
				sapPrefix := ipv4Slash24(sapIP)
				matched = (rPrefix != "" && sapPrefix == rPrefix) ||
					clientIPs[sapIP] || (sapPrefix != "" && clientPrefixes[sapPrefix]) ||
					shareTopoTag(zoneTags[rid], zoneTags[sap.ID]) ||
					len(b.secondaryRouters) == 1
			}
			if matched {
				attachedAP[sap.ID] = true
				b.secondaryRouters[i].Children = append(b.secondaryRouters[i].Children, sap)
				recordTopoNodeEndpoints(sap, secIPs, secMACs)
			}
		}
		if spoke == nil {
			continue
		}
		for _, rc := range spoke.RouterClients[rid] {
			ip := strings.TrimSpace(rc.IP)
			mac := strings.TrimSpace(rc.MAC)
			nm := normTopoMAC(mac)
			if primaryPrefix != "" && ip != "" && ipv4Slash24(ip) == primaryPrefix {
				continue
			}
			if (ip != "" && secIPs[ip]) || (nm != "" && secMACs[nm]) {
				continue
			}
			if isTopoClientBlocked(site, ip, mac, []string{rc.Hostname}, blockedIPs, blockedMACs) {
				continue
			}
			name := firstNonEmptyStr(rc.Hostname, ip)
			role := strings.ToUpper(strings.TrimSpace(rc.Source))
			ifaces := []HomeTopoInterface{{IP: ip, MAC: mac, Online: rc.Online}}
			b.secondaryRouters[i].Children = append(b.secondaryRouters[i].Children, HomeTopoNode{
				ID:             fmt.Sprintf("%s-client-%s", rid, strings.ReplaceAll(ip, ".", "-")),
				Name:           name,
				Role:           role,
				Kind:           inferClientTopoKind(name, role),
				Host:           ip,
				Online:         rc.Online,
				AutoDiscovered: true,
				InterfaceCount: len(ifaces),
				Interfaces:     ifaces,
			})
			if ip != "" {
				secIPs[ip] = true
			}
			if nm != "" {
				secMACs[nm] = true
			}
			secondaryClientsCount++
		}
	}
	return secondaryClientsCount
}

func buildHomeTopologyTree(
	site *config.SiteConfig,
	sys SystemTelemetry,
	fleetMap map[string]FleetNodeTelemetry,
	hostMap map[string]model.SpokeHostDetail,
	clients []ClientTelemetry,
	spoke *model.SpokeSnapshot,
) (HomeTopoNode, map[string]int) {
	b := classifyTopologyBuckets(site, fleetMap, hostMap, clients)
	blockedIPs, blockedMACs := collectBlockedTopoEndpoints(site)

	knownAPIDs := make(map[string]bool)
	for _, a := range b.primaryAPs {
		knownAPIDs[a.ID] = true
	}
	for _, a := range b.secondaryAPs {
		knownAPIDs[a.ID] = true
	}
	for _, ap := range site.APNodes {
		apID := strings.ToLower(strings.TrimSpace(ap.ID))
		if apID != "" && !knownAPIDs[apID] {
			b.primaryAPs = append(b.primaryAPs, HomeTopoNode{
				ID: apID, Name: firstNonEmptyStr(ap.Name, apID), Role: ap.Model,
				Kind: "ap", Host: ap.IP, Online: true,
			})
			knownAPIDs[apID] = true
		}
	}

	for i := range b.secondaryAPs {
		apID := b.secondaryAPs[i].ID
		b.secondaryAPs[i].Children = append(b.secondaryAPs[i].Children, b.wifiFleetByAP[apID]...)
		delete(b.wifiFleetByAP, apID)
		for _, c := range b.unmatchedWifiByAP[apID] {
			if isTopoClientBlocked(site, c.IP, c.MAC, []string{c.Alias, c.Hostname}, blockedIPs, blockedMACs) {
				continue
			}
			name := firstNonEmptyStr(c.Alias, c.Hostname, c.Model, c.IP)
			ifaces := []HomeTopoInterface{{IP: strings.TrimSpace(c.IP), MAC: strings.TrimSpace(c.MAC), Band: c.Band, Online: c.Online}}
			b.secondaryAPs[i].Children = append(b.secondaryAPs[i].Children, HomeTopoNode{
				ID:             clientTopoNodeID("client", c.MAC, c.IP),
				Name:           name,
				Role:           firstNonEmptyStr(c.Model, c.Band),
				Kind:           inferClientTopoKind(strings.Join([]string{c.Alias, c.Hostname, c.Model}, " "), c.Band),
				Host:           strings.TrimSpace(c.IP),
				Online:         c.Online,
				AutoDiscovered: true,
				InterfaceCount: len(ifaces),
				Interfaces:     ifaces,
			})
		}
	}
	for i := range b.primaryAPs {
		apID := b.primaryAPs[i].ID
		b.primaryAPs[i].Children = append(b.primaryAPs[i].Children, b.wifiFleetByAP[apID]...)
		delete(b.wifiFleetByAP, apID)
		for _, c := range b.unmatchedWifiByAP[apID] {
			if isTopoClientBlocked(site, c.IP, c.MAC, []string{c.Alias, c.Hostname}, blockedIPs, blockedMACs) {
				continue
			}
			name := firstNonEmptyStr(c.Alias, c.Hostname, c.Model, c.IP)
			ifaces := []HomeTopoInterface{{IP: strings.TrimSpace(c.IP), MAC: strings.TrimSpace(c.MAC), Band: c.Band, Online: c.Online}}
			b.primaryAPs[i].Children = append(b.primaryAPs[i].Children, HomeTopoNode{
				ID:             clientTopoNodeID("client", c.MAC, c.IP),
				Name:           name,
				Role:           firstNonEmptyStr(c.Model, c.Band),
				Kind:           inferClientTopoKind(strings.Join([]string{c.Alias, c.Hostname, c.Model}, " "), c.Band),
				Host:           strings.TrimSpace(c.IP),
				Online:         c.Online,
				AutoDiscovered: true,
				InterfaceCount: len(ifaces),
				Interfaces:     ifaces,
			})
		}
	}
	for _, orphans := range b.wifiFleetByAP {
		b.wiredNodes = append(b.wiredNodes, orphans...)
	}
	appendUnmatchedWiredClients(site, &b, blockedIPs, blockedMACs)
	secondaryClientsCount := attachSecondaryRouterClients(site, &b, spoke, blockedIPs, blockedMACs)

	gw := HomeTopoNode{ID: "gateway", Name: site.RouterDisplayName(), Role: "Gateway", Kind: "router", Host: site.GatewayIP, Online: true, HasTerminal: true}
	if b.localGwNode != nil {
		gw = *b.localGwNode
	}
	gw.Children = append(gw.Children, b.primaryAPs...)
	if len(b.wiredNodes) > 0 {
		sort.Slice(b.wiredNodes, func(i, j int) bool { return b.wiredNodes[i].Name < b.wiredNodes[j].Name })
		gw.Children = append(gw.Children, HomeTopoNode{
			ID: "group-wired-backbone", Name: "Wired Backbone & Switches",
			Kind: "group", Online: true, Children: b.wiredNodes,
		})
	}
	if len(b.vpsNodes) > 0 {
		sort.Slice(b.vpsNodes, func(i, j int) bool { return b.vpsNodes[i].Name < b.vpsNodes[j].Name })
		gw.Children = append(gw.Children, HomeTopoNode{
			ID: "group-cloud-egress", Name: "Cloud & Proxy Egress",
			Kind: "group", Online: true, Children: b.vpsNodes,
		})
	}

	root := HomeTopoNode{
		ID: "internet", Name: "Internet WAN", Role: sys.WanISP,
		Kind: "internet", Host: sys.WanIP, Online: sys.WanOnline, LatencyMs: sys.WanLatencyMs,
	}
	if b.modemCfg != nil {
		var mft *FleetNodeTelemetry
		if ft, ok := fleetMap[strings.ToLower(strings.TrimSpace(b.modemCfg.ID))]; ok {
			cp := ft
			mft = &cp
		}
		modemNode := buildFleetTopoNode(*b.modemCfg, "", false, mft, nil)
		modemNode.Kind = "modem"
		modemNode.Children = append(modemNode.Children, b.upstreamNodes...)
		modemNode.Children = append(modemNode.Children, gw)
		modemNode.Children = append(modemNode.Children, b.secondaryRouters...)
		root.Children = []HomeTopoNode{modemNode}
	} else {
		root.Children = append(root.Children, gw)
		root.Children = append(root.Children, b.secondaryRouters...)
	}

	summary := map[string]int{
		"routers":          1 + len(b.secondaryRouters),
		"aps":              len(b.primaryAPs) + len(b.secondaryAPs) + len(b.upstreamNodes),
		"wired":            len(b.wiredNodes),
		"vps":              len(b.vpsNodes),
		"secondaryClients": secondaryClientsCount,
	}
	return root, summary
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func mergeRouterClients(prev, cur map[string][]model.SpokeRouterClient) map[string][]model.SpokeRouterClient {
	if len(cur) == 0 {
		return prev
	}
	if len(prev) == 0 {
		return cur
	}
	out := make(map[string][]model.SpokeRouterClient, len(prev)+len(cur))
	for k, v := range prev {
		out[k] = append([]model.SpokeRouterClient(nil), v...)
	}
	for k, v := range cur {
		if len(v) > 0 || len(out[k]) == 0 {
			out[k] = append([]model.SpokeRouterClient(nil), v...)
		}
	}
	return out
}

func isSecondaryOpenWrtRouter(site *config.SiteConfig, fn config.FleetNodeConfig, osName, alias string) bool {
	if alias == "" || osName != "openwrt" || isLocalGatewayNode(site, fn) || nodeHasTag(fn.Tags, "ap") {
		return false
	}
	if !nodeHasTag(fn.Tags, "router") && !nodeHasTag(fn.Tags, "downstairs") {
		return false
	}
	if nodeHasTag(fn.Tags, "downstairs") {
		return true
	}
	if site != nil && site.LANNet() != nil {
		if ip := net.ParseIP(strings.TrimSpace(fn.Host)); ip != nil {
			return !site.ContainsLANIP(ip)
		}
	}
	return !slices.Contains([]string{"", "127.0.0.1"}, strings.TrimSpace(fn.Host))
}
