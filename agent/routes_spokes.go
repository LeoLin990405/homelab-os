package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
)

const (
	spokeMaxPayloadBytes = 512 << 10
	spokeDefaultTTLSec   = 180
	fleetDebounceMisses  = 2
)

func (a *Agent) debounceFleetNodesLocked(fresh []FleetNodeTelemetry) []FleetNodeTelemetry {
	if a.cache.fleetFailStreak == nil {
		a.cache.fleetFailStreak = make(map[string]int, len(fresh))
	}
	if a.cache.fleetEverOnline == nil {
		a.cache.fleetEverOnline = make(map[string]bool, len(fresh))
	}
	prevByID := make(map[string]FleetNodeTelemetry, len(a.cache.fleetNodes))
	for _, p := range a.cache.fleetNodes {
		prevByID[p.ID] = p
	}
	out := make([]FleetNodeTelemetry, len(fresh))
	for i, cur := range fresh {
		if cur.Online {
			a.cache.fleetFailStreak[cur.ID] = 0
			a.cache.fleetEverOnline[cur.ID] = true
			out[i] = cur
			continue
		}
		streak := a.cache.fleetFailStreak[cur.ID] + 1
		a.cache.fleetFailStreak[cur.ID] = streak
		// Nodes that were previously healthy get a 1-miss grace window to absorb
		// transient trans-Pacific WireGuard jitter. Nodes offline since boot stay offline.
		if a.cache.fleetEverOnline[cur.ID] && streak < fleetDebounceMisses {
			if prev, ok := prevByID[cur.ID]; ok && prev.Online {
				prev.CheckedAt = cur.CheckedAt
				out[i] = prev
				continue
			}
		}
		out[i] = cur
	}
	return out
}

func (a *Agent) spokeCachePath() string {
	if a == nil || strings.TrimSpace(a.life.cfg.DataDir) == "" {
		return ""
	}
	return filepath.Join(a.life.cfg.DataDir, "spoke_cache.json")
}

func (a *Agent) loadSpokeCache() {
	p := a.spokeCachePath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil || len(raw) == 0 || len(raw) > spokeMaxPayloadBytes {
		return
	}
	var snap model.SpokeSnapshot
	if json.Unmarshal(raw, &snap) != nil || strings.TrimSpace(snap.Source) == "" {
		return
	}
	a.cache.mu.Lock()
	a.cache.spoke = &snap
	a.cache.mu.Unlock()
}

func (a *Agent) saveSpokeCache(snap *model.SpokeSnapshot) error {
	p := a.spokeCachePath()
	if p == "" || snap == nil {
		return nil
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

func (h servicesRoutes) handleSpokesIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, spokeMaxPayloadBytes+1))
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "failed to read body")
		return
	}
	if len(body) > spokeMaxPayloadBytes {
		writeAPIError(w, http.StatusRequestEntityTooLarge, httpx.CodeBadRequest, "spoke payload exceeds 256KB limit")
		return
	}
	var snap model.SpokeSnapshot
	if err := json.Unmarshal(body, &snap); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid spoke JSON payload")
		return
	}
	snap.Source = strings.TrimSpace(snap.Source)
	if snap.Source == "" || len(snap.Source) > 64 {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "source is required (1-64 chars)")
		return
	}
	if snap.UpdatedAt <= 0 {
		snap.UpdatedAt = time.Now().UnixMilli()
	}
	if snap.StaleAfterSec <= 0 {
		snap.StaleAfterSec = spokeDefaultTTLSec
	}
	if len(snap.NAS) > 16 {
		snap.NAS = snap.NAS[:16]
	}
	if len(snap.Thermal) > 32 {
		snap.Thermal = snap.Thermal[:32]
	}
	if len(snap.Ops) > 32 {
		snap.Ops = snap.Ops[:32]
	}

	h.a.cache.mu.Lock()
	if h.a.cache.nasTrack == nil {
		h.a.cache.nasTrack = make(map[string]nasProfileTrack)
	}
	if h.a.cache.opsTrack == nil {
		h.a.cache.opsTrack = make(map[string]nasProfileTrack)
	}
	if h.a.cache.storageTrack == nil {
		h.a.cache.storageTrack = make(map[string]nasProfileTrack)
	}
	k3sFleetOffline := allTaggedFleetNodesOffline(h.a.cache.fleetNodes, "k3s")
	prev := h.a.cache.spoke
	firstSync := prev == nil
	if prev != nil {
		prevAge := time.Since(time.UnixMilli(prev.UpdatedAt))
		if !prev.WithFreshness(time.Now()).Stale || prevAge <= 15*time.Minute {
			snap.NAS = mergeNASSnapshotsWithTrack(snap.Source, prev.NAS, snap.NAS, h.a.cache.nasTrack)
			snap.K3s = mergeK3sSnapshotWithTrack(snap.Source, prev.K3s, snap.K3s, &h.a.cache.k3sTrack, k3sFleetOffline)
			if len(snap.Thermal) == 0 && len(prev.Thermal) > 0 {
				snap.Thermal = prev.Thermal
			}
			snap.Ops = mergeOpsSnapshotsWithTrack(snap.Source, prev.Ops, snap.Ops, h.a.cache.opsTrack)
			snap.Hosts = mergeHostDetails(prev.Hosts, snap.Hosts)
			snap.RouterClients = mergeRouterClients(prev.RouterClients, snap.RouterClients)
			snap.Knowledge = mergeKnowledgeSnapshot(prev.Knowledge, snap.Knowledge)
			snap.StorageTiers = mergeStorageTiersWithTrack(snap.Source, prev.StorageTiers, snap.StorageTiers, h.a.cache.storageTrack)
		} else {
			updateNASTrackFromSnapshot(snap.Source, snap.NAS, h.a.cache.nasTrack)
			updateK3sTrackFromSnapshot(snap.Source, snap.K3s, &h.a.cache.k3sTrack)
			updateOpsTrackFromSnapshot(snap.Source, snap.Ops, h.a.cache.opsTrack)
			updateStorageTrackFromSnapshot(snap.Source, snap.StorageTiers, h.a.cache.storageTrack)
		}
	} else {
		updateNASTrackFromSnapshot(snap.Source, snap.NAS, h.a.cache.nasTrack)
		updateK3sTrackFromSnapshot(snap.Source, snap.K3s, &h.a.cache.k3sTrack)
		updateOpsTrackFromSnapshot(snap.Source, snap.Ops, h.a.cache.opsTrack)
		updateStorageTrackFromSnapshot(snap.Source, snap.StorageTiers, h.a.cache.storageTrack)
	}
	h.a.cache.spoke = &snap
	h.a.cache.mu.Unlock()
	_ = h.a.saveSpokeCache(&snap)
	if firstSync {
		h.a.recordAudit("spoke", "info", "Spoke 遥测接入已同步", map[string]string{
			"source": snap.Source,
		})
	}
	if h.a.cache.refreshTelemCh != nil {
		select {
		case h.a.cache.refreshTelemCh <- struct{}{}:
		default:
		}
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"ok":        true,
		"source":    snap.Source,
		"updatedAt": snap.UpdatedAt,
		"nasCount":  len(snap.NAS),
		"hasK3s":    snap.K3s != nil,
		"thermal":   len(snap.Thermal),
		"ops":       len(snap.Ops),
		"policy":    buildLiveSpokePolicy(h.a),
	})
}

func normalizePolicyStrings(in []string) []string {
	var out []string
	for _, s := range in {
		v := strings.ToLower(strings.TrimSpace(s))
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func buildLiveSpokePolicy(a *Agent) model.SpokePolicy {
	var site *config.SiteConfig
	if a != nil {
		site = a.siteConfig()
	}
	pol := buildSpokePolicy(site)
	if a != nil {
		st := globalPowerModeStore.get(a.life.cfg.DataDir, site)
		pol.PowerMode = st.Mode
		if st.Mode == PowerModeLowPower {
			pol.LowPowerIntervalSec = 300
		}
	}
	return pol
}

func buildSpokePolicy(site *config.SiteConfig) model.SpokePolicy {
	pol := model.SpokePolicy{}
	if site == nil {
		return pol
	}
	if site.ControlPlane != nil {
		pol.BlockedHosts = normalizePolicyStrings(site.ControlPlane.BlockedHosts)
		pol.AllowedEgoNodes = normalizePolicyStrings(site.ControlPlane.AllowedEgoNodes)
		pol.NASProfiles = normalizePolicyStrings(site.ControlPlane.NASProfiles)
		pol.KnowledgeHost = strings.TrimSpace(site.ControlPlane.KnowledgeHost)
		pol.ThermalDefault = strings.ToLower(strings.TrimSpace(site.ControlPlane.ThermalDefault))
	}
	targets := make(map[string]model.SpokeHostTarget)
	for _, fn := range site.FleetNodes {
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		if id == "" || slices.Contains(pol.BlockedHosts, id) {
			continue
		}
		if fn.Sweep && !slices.Contains(pol.SweepHosts, id) {
			pol.SweepHosts = append(pol.SweepHosts, id)
		}
		alias := strings.TrimSpace(fn.SSHAlias)
		osName := strings.ToLower(strings.TrimSpace(fn.OS))
		if isSecondaryOpenWrtRouter(site, fn, osName, alias) && !slices.Contains(pol.SecondaryRouters, id) {
			pol.SecondaryRouters = append(pol.SecondaryRouters, id)
		}
		if alias != "" || osName != "" {
			if alias == "" {
				alias = id
			}
			targets[id] = model.SpokeHostTarget{SSHTarget: alias, OS: osName}
		}
		isNAS := false
		isSubService := false
		for _, t := range fn.Tags {
			lt := strings.ToLower(strings.TrimSpace(t))
			if lt == "nas" {
				isNAS = true
			}
			if lt == "service" || lt == "ilo" || lt == "monitor" || lt == "lancedb" {
				isSubService = true
			}
		}
		if isNAS && !isSubService && alias != "" && !slices.Contains(pol.NASProfiles, id) && !slices.Contains(pol.SSHNASHosts, id) {
			pol.SSHNASHosts = append(pol.SSHNASHosts, id)
		}
	}
	if len(targets) > 0 {
		pol.HostTargets = targets
	}
	return pol
}

func isMacOSString(osStr string) bool {
	low := strings.ToLower(strings.TrimSpace(osStr))
	return strings.Contains(low, "macos") || strings.Contains(low, "darwin")
}

func (h servicesRoutes) handleSpokesSummary(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	h.a.cache.mu.RLock()
	snap := h.a.cache.spoke.WithFreshness(time.Now())
	h.a.cache.mu.RUnlock()

	w.Header().Set("Cache-Control", "no-store")
	if snap == nil {
		writeJSON(w, map[string]any{"available": false})
		return
	}
	writeJSON(w, map[string]any{
		"available": true,
		"spoke":     snap,
	})
}

