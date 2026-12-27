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
	Detail         string              `json:"detail,omitempty"`
	Children       []HomeTopoNode      `json:"children,omitempty"`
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
	if isLocalGw || nodeHasTag(fn.Tags, "router") {
		return "router"
	}
	if nodeHasTag(fn.Tags, "ap") {
		return "ap"
	}
	if nodeHasTag(fn.Tags, "switch") {
		return "switch"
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
	standby := !online && strings.EqualFold(strings.TrimSpace(fn.PowerMode), "on-demand")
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
}

func groupTopologyClients(site *config.SiteConfig, clients []ClientTelemetry) (map[string][]HomeTopoInterface, map[string]string, map[string][]ClientTelemetry) {
	ifacesByMachine := make(map[string][]HomeTopoInterface)
	wifiUplinkByMachine := make(map[string]string)
	unmatchedWifiByAP := make(map[string][]ClientTelemetry)
	for _, c := range clients {
		mid := strings.ToLower(strings.TrimSpace(c.MachineID))
		if mid != "" {
			if isSiteHostBlocked(site, mid) {
				continue
			}
			ifacesByMachine[mid] = append(ifacesByMachine[mid], HomeTopoInterface{IP: c.IP, MAC: c.MAC, Band: c.Band, Online: c.Online})
			if c.Online && c.Band != "" && c.Band != "wired" && strings.TrimSpace(c.UplinkNode) != "" {
				wifiUplinkByMachine[mid] = strings.ToLower(strings.TrimSpace(c.UplinkNode))
			}
			continue
		}
		if c.Online && c.Band != "" && c.Band != "wired" && strings.TrimSpace(c.UplinkNode) != "" {
			apID := strings.ToLower(strings.TrimSpace(c.UplinkNode))
			unmatchedWifiByAP[apID] = append(unmatchedWifiByAP[apID], c)
		}
	}
	return ifacesByMachine, wifiUplinkByMachine, unmatchedWifiByAP
}

func classifyTopologyBuckets(
	site *config.SiteConfig,
	fleetMap map[string]FleetNodeTelemetry,
	hostMap map[string]model.SpokeHostDetail,
	clients []ClientTelemetry,
) homeTopoBuckets {
	ifacesByMachine, wifiUplinkByMachine, unmatchedWifiByAP := groupTopologyClients(site, clients)
	b := homeTopoBuckets{
		secondaryRouterPrefixes: make(map[string]string),
		wifiFleetByAP:           make(map[string][]HomeTopoNode),
		unmatchedWifiByAP:       unmatchedWifiByAP,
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
			isSecAP := nodeHasTag(fn.Tags, "downstairs")
			if !isSecAP && prefix != "" {
				for _, secP := range b.secondaryRouterPrefixes {
					if prefix == secP {
						isSecAP = true
						break
					}
				}
			}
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

func buildHomeTopologyTree(
	site *config.SiteConfig,
	sys SystemTelemetry,
	fleetMap map[string]FleetNodeTelemetry,
	hostMap map[string]model.SpokeHostDetail,
	clients []ClientTelemetry,
	spoke *model.SpokeSnapshot,
) (HomeTopoNode, map[string]int) {
	b := classifyTopologyBuckets(site, fleetMap, hostMap, clients)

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

	for i := range b.primaryAPs {
		apID := b.primaryAPs[i].ID
		b.primaryAPs[i].Children = append(b.primaryAPs[i].Children, b.wifiFleetByAP[apID]...)
		delete(b.wifiFleetByAP, apID)
		for _, c := range b.unmatchedWifiByAP[apID] {
			b.primaryAPs[i].Children = append(b.primaryAPs[i].Children, HomeTopoNode{
				ID: "client-" + strings.ToLower(strings.ReplaceAll(c.MAC, ":", "")),
				Name: firstNonEmptyStr(c.Alias, c.Hostname, c.IP), Role: c.Band, Kind: "phone", Host: c.IP, Online: c.Online,
			})
		}
	}
	for _, orphans := range b.wifiFleetByAP {
		b.wiredNodes = append(b.wiredNodes, orphans...)
	}

	secondaryClientsCount := 0
	for i := range b.secondaryRouters {
		rid := b.secondaryRouters[i].ID
		rPrefix := b.secondaryRouterPrefixes[rid]
		secIPs := make(map[string]bool)
		if ip := strings.TrimSpace(b.secondaryRouters[i].Host); ip != "" {
			secIPs[ip] = true
		}
		for _, sap := range b.secondaryAPs {
			if (rPrefix != "" && ipv4Slash24(sap.Host) == rPrefix) || len(b.secondaryRouters) == 1 {
				b.secondaryRouters[i].Children = append(b.secondaryRouters[i].Children, sap)
				if ip := strings.TrimSpace(sap.Host); ip != "" {
					secIPs[ip] = true
				}
			}
		}
		if spoke != nil {
			for _, rc := range spoke.RouterClients[rid] {
				if ip := strings.TrimSpace(rc.IP); ip != "" && secIPs[ip] {
					continue
				}
				b.secondaryRouters[i].Children = append(b.secondaryRouters[i].Children, HomeTopoNode{
					ID:     fmt.Sprintf("%s-client-%s", rid, strings.ReplaceAll(rc.IP, ".", "-")),
					Name:   firstNonEmptyStr(rc.Hostname, rc.IP),
					Role:   strings.ToUpper(rc.Source),
					Kind:   "desktop",
					Host:   rc.IP,
					Online: rc.Online,
				})
				secondaryClientsCount++
			}
		}
	}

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
