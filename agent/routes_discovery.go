package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
)

type DiscoveredMachine struct {
	Key            string                          `json:"key"`
	SuggestedID    string                          `json:"suggestedId"`
	Name           string                          `json:"name"`
	Hostname       string                          `json:"hostname,omitempty"`
	OS             string                          `json:"os,omitempty"`
	Vendor         string                          `json:"vendor,omitempty"`
	PrimaryIP      string                          `json:"primaryIp"`
	PrimaryMAC     string                          `json:"primaryMac,omitempty"`
	Sources        []string                        `json:"sources"`
	Online         bool                            `json:"online"`
	Priority       string                          `json:"priority"` // "recommended" | "endpoint"
	SuggestedGroup string                          `json:"suggestedGroup"`
	SuggestedRole  string                          `json:"suggestedRole"`
	Ignored        bool                            `json:"ignored,omitempty"`
	Interfaces     []model.FleetInterfaceTelemetry `json:"interfaces"`
}

var (
	discoveryStoreMu sync.Mutex
	safeNodeIDRe     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{1,39}$`)
)

func discoveryIgnoredPath(dataDir string) string {
	if strings.TrimSpace(dataDir) == "" {
		return ""
	}
	return filepath.Join(dataDir, "discovery-ignored.json")
}

func loadIgnoredDiscoveryKeys(dataDir string) map[string]bool {
	out := make(map[string]bool)
	p := discoveryIgnoredPath(dataDir)
	if p == "" {
		return out
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return out
	}
	var keys []string
	if err := json.Unmarshal(raw, &keys); err != nil {
		return out
	}
	for _, k := range keys {
		if v := strings.ToLower(strings.TrimSpace(k)); v != "" {
			out[v] = true
		}
	}
	return out
}

func saveIgnoredDiscoveryKeys(dataDir string, keys map[string]bool) error {
	p := discoveryIgnoredPath(dataDir)
	if p == "" {
		return nil
	}
	list := make([]string, 0, len(keys))
	for k, v := range keys {
		if v {
			list = append(list, k)
		}
	}
	sort.Strings(list)
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func slugifyMachineID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, ".lan")
	s = strings.TrimSuffix(s, ".local")
	var b strings.Builder
	prevDash := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') {
			b.WriteByte(c)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 28 {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) < 2 {
		return "node-" + strings.ReplaceAll(s, ".", "-")
	}
	return out
}

func classifyDiscovered(name, osName, vendor string, hasTS, wired bool) (priority, group, role string) {
	low := strings.ToLower(name + " " + osName + " " + vendor)
	if strings.Contains(low, "nas") || strings.Contains(low, "synology") || strings.Contains(low, "qnap") || strings.Contains(low, "zspace") || strings.Contains(low, "fnos") {
		return "recommended", "NAS 与存储", "网络存储"
	}
	if strings.Contains(low, "iphone") || strings.Contains(low, "ipad") || strings.Contains(low, "android") || strings.Contains(low, "watch") || strings.Contains(low, "ios") {
		return "endpoint", "普通终端", "移动终端"
	}
	if strings.Contains(low, "espressif") || strings.Contains(low, "tuya") || strings.Contains(low, "xiaomi") || strings.Contains(low, "aqara") || strings.Contains(low, "midea") || strings.Contains(low, "homepod") {
		return "endpoint", "普通终端", "智能家居 IoT"
	}
	if strings.Contains(low, "openwrt") || strings.Contains(low, "router") || strings.Contains(low, "mikrotik") || strings.Contains(low, "switch") {
		return "recommended", "路由与网络", "网络设备"
	}
	if strings.Contains(low, "vps") || strings.Contains(low, "cloud") {
		return "recommended", "云端 VPS", "云端节点"
	}
	if strings.Contains(low, "linux") || strings.Contains(low, "ubuntu") || strings.Contains(low, "debian") || strings.Contains(low, "pve") || strings.Contains(low, "proxmox") {
		return "recommended", "K3s 集群", "Linux 主机"
	}
	if strings.Contains(low, "mac") || strings.Contains(low, "windows") || strings.Contains(low, "pc-") || hasTS || wired {
		return "recommended", "桌面与分身", "桌面 / 主机"
	}
	return "endpoint", "普通终端", "局域网设备"
}

func isBlockedDiscovery(site *config.SiteConfig, tokens ...string) bool {
	if site == nil || site.ControlPlane == nil {
		return false
	}
	for _, b := range site.ControlPlane.BlockedHosts {
		lb := strings.ToLower(strings.TrimSpace(b))
		if lb == "" {
			continue
		}
		for _, tok := range tokens {
			lt := strings.ToLower(strings.TrimSpace(tok))
			if lt == "" {
				continue
			}
			if lt == lb || strings.HasSuffix(lt, "-"+lb) || strings.HasPrefix(lt, lb+"-") {
				return true
			}
		}
	}
	return false
}

func urlHostIP(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u == nil {
		return ""
	}
	return hostIPOnly(u.Hostname())
}

func collectKnownSets(site *config.SiteConfig, nodes []FleetNodeTelemetry) (ips, macs, ids map[string]bool) {
	ips = make(map[string]bool, 64)
	macs = make(map[string]bool, 64)
	ids = make(map[string]bool, 64)
	if site != nil {
		if site.GatewayIP != "" {
			ips[site.GatewayIP] = true
		}
		for _, ap := range site.APNodes {
			if ap.IP != "" {
				ips[ap.IP] = true
			}
			if ap.MAC != "" {
				macs[strings.ToUpper(ap.MAC)] = true
			}
		}
		for _, m := range site.InfraMACs {
			macs[strings.ToUpper(strings.TrimSpace(m))] = true
		}
		for _, fn := range site.FleetNodes {
			ids[strings.ToLower(strings.TrimSpace(fn.ID))] = true
			if ip := hostIPOnly(fn.Host); ip != "" {
				ips[ip] = true
			}
			for _, eip := range fn.ExtraIPs {
				if ip := hostIPOnly(eip); ip != "" {
					ips[ip] = true
				}
			}
			for _, rawURL := range []string{fn.MetricsURL, fn.URL, fn.WebURL} {
				if ip := urlHostIP(rawURL); ip != "" {
					ips[ip] = true
				}
			}
			if m := strings.ToUpper(strings.TrimSpace(fn.MAC)); m != "" {
				macs[m] = true
			}
			if m := strings.ToUpper(strings.TrimSpace(fn.WolMAC)); m != "" {
				macs[m] = true
			}
			for _, em := range fn.ExtraMACs {
				if m := strings.ToUpper(strings.TrimSpace(em)); m != "" {
					macs[m] = true
				}
			}
		}
	}
	for _, n := range nodes {
		for _, iface := range n.Interfaces {
			if iface.IP != "" {
				ips[iface.IP] = true
			}
			if iface.MAC != "" {
				macs[strings.ToUpper(iface.MAC)] = true
			}
		}
	}
	return ips, macs, ids
}

func lastIPOctet(ip string) string {
	parts := strings.Split(strings.TrimSpace(ip), ".")
	if len(parts) == 4 && parts[3] != "" {
		return parts[3]
	}
	return ""
}

func humanizeDiscoveredName(alias, hostname, model, ip, band string) string {
	if s := strings.TrimSpace(alias); s != "" && net.ParseIP(s) == nil {
		return s
	}
	if s := strings.TrimSpace(hostname); s != "" && s != "*" && net.ParseIP(s) == nil {
		return s
	}
	suffix := lastIPOctet(ip)
	base := strings.TrimSpace(model)
	if base == "" {
		if band == "wired" {
			base = "未命名有线设备"
		} else {
			base = "未命名无线设备"
		}
	}
	if suffix != "" {
		return base + " #" + suffix
	}
	return base
}

func buildDiscoveredMachines(
	site *config.SiteConfig,
	nodes []FleetNodeTelemetry,
	clients []ClientTelemetry,
	tsPeers []tailscalePeerEntry,
	ignored map[string]bool,
) []DiscoveredMachine {
	knownIPs, knownMACs, _ := collectKnownSets(site, nodes)
	buckets := make(map[string]*DiscoveredMachine)
	ipToKey := make(map[string]string)

	for _, p := range tsPeers {
		if p.Self || knownIPs[p.TailscaleIP] || (p.DirectIP != "" && knownIPs[p.DirectIP]) {
			continue
		}
		if isBlockedDiscovery(site, p.HostName, p.DNSName, p.TailscaleIP) {
			continue
		}
		key := "ts:" + p.TailscaleIP
		name := p.HostName
		if name == "" {
			name = p.TailscaleIP
		}
		prio, grp, role := classifyDiscovered(name, p.OS, "", true, false)
		uplink := "direct"
		if p.DirectIP == "" && p.Relay != "" {
			uplink = "relay:" + p.Relay
		}
		dm := &DiscoveredMachine{
			Key:            key,
			SuggestedID:    slugifyMachineID(name),
			Name:           name,
			Hostname:       p.HostName,
			OS:             strings.ToLower(p.OS),
			PrimaryIP:      p.TailscaleIP,
			Sources:        []string{"tailscale"},
			Online:         p.Online,
			Priority:       prio,
			SuggestedGroup: grp,
			SuggestedRole:  role,
			Ignored:        ignored[strings.ToLower(key)],
			Interfaces: []model.FleetInterfaceTelemetry{{
				Label:  "Tailscale",
				IP:     p.TailscaleIP,
				Kind:   "tailscale",
				Uplink: uplink,
				Online: p.Online,
			}},
		}
		buckets[key] = dm
		if p.DirectIP != "" {
			ipToKey[p.DirectIP] = key
		}
	}

	for _, c := range clients {
		if c.MachineID != "" || knownIPs[c.IP] || knownMACs[strings.ToUpper(c.MAC)] {
			continue
		}
		if isBlockedDiscovery(site, c.Hostname, c.Alias, c.IP) {
			continue
		}
		macUp := strings.ToUpper(strings.TrimSpace(c.MAC))
		label, kind := buildClientInterfaceLabel(c)
		iface := model.FleetInterfaceTelemetry{
			Label:     label,
			IP:        c.IP,
			MAC:       macUp,
			Kind:      kind,
			Band:      c.Band,
			SpeedMbps: c.LinkSpeedMbps,
			SignalDbm: c.SignalDbm,
			Uplink:    c.UplinkNode,
			Online:    c.Online,
			RxMbps:    c.RxMbps,
			TxMbps:    c.TxMbps,
		}
		if existingKey, ok := ipToKey[c.IP]; ok {
			dm := buckets[existingKey]
			dm.Interfaces = append([]model.FleetInterfaceTelemetry{iface}, dm.Interfaces...)
			dm.PrimaryIP = c.IP
			if dm.PrimaryMAC == "" {
				dm.PrimaryMAC = macUp
			}
			if !slices.Contains(dm.Sources, "lan") {
				dm.Sources = append(dm.Sources, "lan")
			}
			dm.Online = dm.Online || c.Online
			continue
		}
		// Group multi-NIC unmanaged hosts sharing an explicit non-IP hostname
		key := "mac:" + strings.ToLower(macUp)
		normH := normHostToken(c.Hostname)
		if normH != "" && normH != "*" && net.ParseIP(normH) == nil {
			key = "host:" + normH
		}
		if dm, ok := buckets[key]; ok {
			dm.Interfaces = append(dm.Interfaces, iface)
			dm.Online = dm.Online || c.Online
			continue
		}
		displayName := humanizeDiscoveredName(c.Alias, c.Hostname, c.Model, c.IP, c.Band)
		prio, grp, role := classifyDiscovered(displayName, "", c.Model, false, c.Band == "wired")
		buckets[key] = &DiscoveredMachine{
			Key:            key,
			SuggestedID:    slugifyMachineID(displayName),
			Name:           displayName,
			Hostname:       c.Hostname,
			Vendor:         c.Model,
			PrimaryIP:      c.IP,
			PrimaryMAC:     macUp,
			Sources:        []string{"lan"},
			Online:         c.Online,
			Priority:       prio,
			SuggestedGroup: grp,
			SuggestedRole:  role,
			Ignored:        ignored[strings.ToLower(key)] || ignored["mac:"+strings.ToLower(macUp)],
			Interfaces:     []model.FleetInterfaceTelemetry{iface},
		}
	}

	out := make([]DiscoveredMachine, 0, len(buckets))
	for _, dm := range buckets {
		out = append(out, *dm)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Ignored != out[j].Ignored {
			return !out[i].Ignored
		}
		if out[i].Priority != out[j].Priority {
			return out[i].Priority == "recommended"
		}
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return out[i].Name < out[j].Name
	})
	return out
}

func (h servicesRoutes) handleV2FleetDiscovered(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	h.a.cache.mu.RLock()
	clients := append([]ClientTelemetry(nil), h.a.cache.cachedClients...)
	nodes := append([]FleetNodeTelemetry(nil), h.a.cache.fleetNodes...)
	h.a.cache.mu.RUnlock()
	tsPeers := cachedTailscalePeersSnapshot()
	site := h.a.siteConfig()
	attachMachineInterfaces(site, nodes, clients, tsPeers)

	discoveryStoreMu.Lock()
	ignored := loadIgnoredDiscoveryKeys(h.a.life.cfg.DataDir)
	discoveryStoreMu.Unlock()

	items := buildDiscoveredMachines(site, nodes, clients, tsPeers, ignored)
	recommended := 0
	for _, it := range items {
		if !it.Ignored && it.Priority == "recommended" {
			recommended++
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"ok":                  true,
		"recommended":         recommended,
		"total":               len(items),
		"autoRegisterClients": site != nil && site.AutoRegisterClients,
		"items":               items,
	})
}

func (h servicesRoutes) handleV2FleetIgnore(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req struct {
		Key     string `json:"key"`
		Ignored bool   `json:"ignored"`
	}
	if err := decodeJSONBody(w, r, &req, 4<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON")
		return
	}
	key := strings.ToLower(strings.TrimSpace(req.Key))
	if key == "" || len(key) > 96 {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "key is required")
		return
	}
	discoveryStoreMu.Lock()
	ignored := loadIgnoredDiscoveryKeys(h.a.life.cfg.DataDir)
	if req.Ignored {
		ignored[key] = true
	} else {
		delete(ignored, key)
	}
	err := saveIgnoredDiscoveryKeys(h.a.life.cfg.DataDir, ignored)
	discoveryStoreMu.Unlock()
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "failed to save ignore state")
		return
	}
	h.a.recordAudit("discovery", "info", "更新自动发现忽略状态", map[string]string{"key": key, "actor": actor.Label})
	writeJSON(w, map[string]any{"ok": true, "key": key, "ignored": req.Ignored})
}

func (h servicesRoutes) handleV2FleetAdopt(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req struct {
		ID        string   `json:"id"`
		Name      string   `json:"name"`
		Role      string   `json:"role"`
		Group     string   `json:"group"`
		Host      string   `json:"host"`
		MAC       string   `json:"mac"`
		ExtraIPs  []string `json:"extraIps"`
		ExtraMACs []string `json:"extraMacs"`
		OS        string   `json:"os"`
		PowerMode string   `json:"powerMode"`
		Tags      []string `json:"tags"`
	}
	if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid adopt JSON")
		return
	}
	id := strings.ToLower(strings.TrimSpace(req.ID))
	name := strings.TrimSpace(req.Name)
	host := strings.TrimSpace(req.Host)
	if !safeNodeIDRe.MatchString(id) || host == "" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "valid id and host are required")
		return
	}
	if name == "" {
		name = id
	}
	site := h.a.siteConfig()
	if site.IsCorrupt() {
		writeAPIError(w, http.StatusConflict, httpx.CodeInternalError, "site.json is corrupt; refusing write")
		return
	}
	if isBlockedDiscovery(site, id, name, host) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "host is blocked by isolation policy")
		return
	}
	for _, existing := range site.FleetNodes {
		if strings.EqualFold(existing.ID, id) {
			writeAPIError(w, http.StatusConflict, httpx.CodeBadRequest, "node id already exists")
			return
		}
	}

	group := normalizeAdoptGroup(req.Group)
	pm := strings.ToLower(strings.TrimSpace(req.PowerMode))
	if pm != "on-demand" {
		pm = "always-on"
	}
	newNode := config.FleetNodeConfig{
		ID:        id,
		Name:      name,
		Role:      strings.TrimSpace(req.Role),
		Group:     group,
		Host:      host,
		MAC:       strings.ToUpper(strings.TrimSpace(req.MAC)),
		ExtraIPs:  req.ExtraIPs,
		ExtraMACs: req.ExtraMACs,
		OS:        strings.ToLower(strings.TrimSpace(req.OS)),
		PowerMode: pm,
		Tags:      req.Tags,
	}

	if err := appendFleetNodeToSite(h.a.life.cfg.DataDir, newNode); err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	reloaded := config.Load(h.a.life.cfg.DataDir)
	if !reloaded.IsCorrupt() {
		h.a.reloadSiteConfig(reloaded)
	}
	h.a.recordAudit("discovery", "info", "纳管自动发现主机", map[string]string{
		"id": id, "host": host, "group": group, "actor": actor.Label,
	})
	// Trigger a non-blocking immediate probe for the new fleet list.
	go func() {
		defer recoverTask("discovery.probe")
		ctx, cancel := context.WithTimeout(h.a.agentBaseContext(), 8*time.Second)
		defer cancel()
		fresh := probeFleetNodes(ctx, h.a.siteConfig().FleetNodes)
		h.a.cache.mu.Lock()
		h.a.cache.fleetNodes = h.a.debounceFleetNodesLocked(fresh)
		h.a.cache.mu.Unlock()
		if h.a.cache.refreshTelemCh != nil {
			select {
			case h.a.cache.refreshTelemCh <- struct{}{}:
			default:
			}
		}
	}()
	writeJSON(w, map[string]any{"ok": true, "node": newNode})
}

func normalizeAdoptGroup(raw string) string {
	g := strings.TrimSpace(raw)
	low := strings.ToLower(g)
	if low == "" || low == "desktop" {
		return "桌面与分身"
	}
	if low == "nas" {
		return "NAS 与存储"
	}
	if low == "router" {
		return "路由与网络"
	}
	if low == "k3s" {
		return "K3s 集群"
	}
	if low == "vps" {
		return "云端 VPS"
	}
	if low == "family" {
		return "家庭终端与手机"
	}
	if low == "other" {
		return "其他节点"
	}
	return g
}

func appendFleetNodeToSite(dataDir string, node config.FleetNodeConfig) error {
	discoveryStoreMu.Lock()
	defer discoveryStoreMu.Unlock()
	sitePath := filepath.Join(strings.TrimSpace(dataDir), "site.json")
	raw, err := os.ReadFile(sitePath)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return err
	}
	_ = os.WriteFile(sitePath+".bak.adopt", raw, 0o600)
	var existing []any
	if arr, ok := doc["fleetNodes"].([]any); ok {
		existing = arr
	}
	nodeRaw, err := json.Marshal(node)
	if err != nil {
		return err
	}
	var nodeObj any
	if err := json.Unmarshal(nodeRaw, &nodeObj); err != nil {
		return err
	}
	doc["fleetNodes"] = append(existing, nodeObj)
	encoded, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	tmp := sitePath + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, sitePath)
}
