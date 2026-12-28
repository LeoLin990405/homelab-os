package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
)

const (
	autoRegisterMinInterval = 60 * time.Second
	autoRegisterMaxNodes    = 60
)

var autoRegState struct {
	mu      sync.Mutex
	lastRun time.Time
}

func setSiteAutoRegisterFlag(dataDir string, enabled bool) error {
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
	_ = os.WriteFile(sitePath+".bak.autoreg", raw, 0o600)
	doc["autoRegisterClients"] = enabled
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

func (h servicesRoutes) handleV2FleetAutoRegister(w http.ResponseWriter, r *http.Request) {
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
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSONBody(w, r, &req, 4<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON")
		return
	}
	site := h.a.siteConfig()
	if site.IsCorrupt() {
		writeAPIError(w, http.StatusConflict, httpx.CodeInternalError, "site.json is corrupt; refusing write")
		return
	}
	if err := setSiteAutoRegisterFlag(h.a.life.cfg.DataDir, req.Enabled); err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "failed to update autoRegisterClients")
		return
	}
	reloaded := config.Load(h.a.life.cfg.DataDir)
	if !reloaded.IsCorrupt() {
		h.a.reloadSiteConfig(reloaded)
	}
	h.a.recordAudit("discovery", "info", "切换新入网设备自动注册开关", map[string]string{
		"actor": actor.Label,
	})
	if req.Enabled {
		go func() {
			defer recoverTask("discovery.autoreg")
			maybeAutoRegisterClients(h.a)
		}()
	}
	writeJSON(w, map[string]any{"ok": true, "autoRegisterClients": req.Enabled})
}

func isUnidentifiedDiscovery(dm DiscoveredMachine) bool {
	h := strings.TrimSpace(dm.Hostname)
	if h == "" || h == "*" || strings.HasPrefix(dm.Name, "未命名") {
		return true
	}
	return false
}

func shouldAutoRegisterDiscovered(site *config.SiteConfig, dm DiscoveredMachine, existingIDs map[string]bool) bool {
	if dm.Ignored || !dm.Online || dm.PrimaryIP == "" {
		return false
	}
	// Never blindly auto-register unidentified MACs/NICs as standalone machines;
	// keep them in pending discovery so their parent host can be verified first.
	if isUnidentifiedDiscovery(dm) {
		return false
	}
	isLAN := false
	for _, src := range dm.Sources {
		if src == "lan" {
			isLAN = true
			break
		}
	}
	if !isLAN || isBlockedDiscovery(site, dm.SuggestedID, dm.Name, dm.PrimaryIP) {
		return false
	}
	return safeNodeIDRe.MatchString(dm.SuggestedID) && !existingIDs[dm.SuggestedID]
}

func maybeAutoRegisterClients(a *Agent) {
	if a == nil || strings.TrimSpace(a.life.cfg.DataDir) == "" {
		return
	}
	site := a.siteConfig()
	if site == nil || !site.AutoRegisterClients || site.IsCorrupt() || len(site.FleetNodes) >= autoRegisterMaxNodes {
		return
	}
	autoRegState.mu.Lock()
	if !autoRegState.lastRun.IsZero() && time.Since(autoRegState.lastRun) < autoRegisterMinInterval {
		autoRegState.mu.Unlock()
		return
	}
	autoRegState.lastRun = time.Now()
	autoRegState.mu.Unlock()

	a.cache.mu.RLock()
	clients := append([]ClientTelemetry(nil), a.cache.cachedClients...)
	nodes := append([]FleetNodeTelemetry(nil), a.cache.fleetNodes...)
	a.cache.mu.RUnlock()
	if len(clients) == 0 {
		return
	}
	tsPeers := cachedTailscalePeersSnapshot()
	attachMachineInterfaces(site, nodes, clients, tsPeers)

	discoveryStoreMu.Lock()
	ignored := loadIgnoredDiscoveryKeys(a.life.cfg.DataDir)
	discoveryStoreMu.Unlock()

	discovered := buildDiscoveredMachines(site, nodes, clients, tsPeers, ignored)
	_, _, existingIDs := collectKnownSets(site, nodes)
	added := 0
	for _, dm := range discovered {
		if len(site.FleetNodes)+added >= autoRegisterMaxNodes {
			break
		}
		if !shouldAutoRegisterDiscovered(site, dm, existingIDs) {
			continue
		}
		id := dm.SuggestedID
		group := "家庭终端与手机"
		isRec := dm.Priority == "recommended"
		if isRec && dm.SuggestedGroup != "" && dm.SuggestedGroup != "普通终端" {
			group = dm.SuggestedGroup
		}
		newNode := config.FleetNodeConfig{
			ID:        id,
			Name:      dm.Name,
			Role:      dm.SuggestedRole,
			Group:     group,
			Host:      dm.PrimaryIP,
			URL:       "icmp://" + dm.PrimaryIP,
			MAC:       dm.PrimaryMAC,
			OS:        dm.OS,
			PowerMode: "on-demand",
			Tags:      []string{"auto-discovered"},
		}
		for _, iface := range dm.Interfaces {
			if iface.IP != "" && iface.IP != dm.PrimaryIP {
				newNode.ExtraIPs = append(newNode.ExtraIPs, iface.IP)
			}
			if iface.MAC != "" && iface.MAC != dm.PrimaryMAC {
				newNode.ExtraMACs = append(newNode.ExtraMACs, iface.MAC)
			}
		}
		if err := appendFleetNodeToSite(a.life.cfg.DataDir, newNode); err == nil {
			existingIDs[id] = true
			added++
			a.recordAudit("discovery", "info", "自动注册新入网家庭设备", map[string]string{
				"id": id, "host": dm.PrimaryIP, "group": group,
			})
		}
	}
	if added > 0 {
		reloaded := config.Load(a.life.cfg.DataDir)
		if !reloaded.IsCorrupt() {
			a.reloadSiteConfig(reloaded)
		}
	}
}
