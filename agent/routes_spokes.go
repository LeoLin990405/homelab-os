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
	prev := h.a.cache.spoke
	firstSync := prev == nil
	if prev != nil {
		prevAge := time.Since(time.UnixMilli(prev.UpdatedAt))
		if !prev.WithFreshness(time.Now()).Stale || prevAge <= 15*time.Minute {
			snap.NAS = mergeNASSnapshotsWithTrack(snap.Source, prev.NAS, snap.NAS, h.a.cache.nasTrack)
			if (snap.K3s == nil || !snap.K3s.Online) && prev.K3s != nil && prev.K3s.Online {
				snap.K3s = prev.K3s
			}
			if len(snap.Thermal) == 0 && len(prev.Thermal) > 0 {
				snap.Thermal = prev.Thermal
			}
			snap.Ops = mergeOpsSnapshots(prev.Ops, snap.Ops)
			snap.Hosts = mergeHostDetails(prev.Hosts, snap.Hosts)
			snap.RouterClients = mergeRouterClients(prev.RouterClients, snap.RouterClients)
			snap.Knowledge = mergeKnowledgeSnapshot(prev.Knowledge, snap.Knowledge)
			snap.StorageTiers = mergeStorageTiers(prev.StorageTiers, snap.StorageTiers)
		} else {
			updateNASTrackFromSnapshot(snap.Source, snap.NAS, h.a.cache.nasTrack)
		}
	} else {
		updateNASTrackFromSnapshot(snap.Source, snap.NAS, h.a.cache.nasTrack)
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

type nasProfileTrack struct {
	lastOnlineSource string
	offlineStreak    int
}

func updateNASTrackFromSnapshot(source string, cur []model.SpokeNASSnapshot, track map[string]nasProfileTrack) {
	if track == nil {
		return
	}
	src := strings.ToLower(strings.TrimSpace(source))
	for _, c := range cur {
		k := strings.ToLower(strings.TrimSpace(c.Profile))
		if k == "" {
			continue
		}
		if c.Online {
			track[k] = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
		} else {
			tr := track[k]
			tr.offlineStreak++
			track[k] = tr
		}
	}
}

func mergeNASSnapshots(prev, cur []model.SpokeNASSnapshot) []model.SpokeNASSnapshot {
	return mergeNASSnapshotsWithTrack("", prev, cur, nil)
}

func mergeNASSnapshotsWithTrack(source string, prev, cur []model.SpokeNASSnapshot, track map[string]nasProfileTrack) []model.SpokeNASSnapshot {
	if len(cur) == 0 {
		return prev
	}
	if len(prev) == 0 {
		updateNASTrackFromSnapshot(source, cur, track)
		return cur
	}
	// Union prev ∪ cur by profile so a partial spoke (e.g. m4a without fnos-cli) never erases
	// fnOS NAS nodes (flash/ha500/gen8) reported by another spoke (m5), while consecutive offline
	// reports from the SAME spoke (>=2) expire stale online status (HL-09).
	src := strings.ToLower(strings.TrimSpace(source))
	byProf := make(map[string]model.SpokeNASSnapshot, len(prev)+len(cur))
	order := make([]string, 0, len(prev)+len(cur))
	for _, p := range prev {
		k := strings.ToLower(strings.TrimSpace(p.Profile))
		if k == "" {
			continue
		}
		byProf[k] = p
		order = append(order, k)
	}
	for _, c := range cur {
		k := strings.ToLower(strings.TrimSpace(c.Profile))
		if k == "" {
			continue
		}
		if existing, exists := byProf[k]; exists {
			if c.Online {
				if track != nil {
					track[k] = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
				}
				byProf[k] = c
				continue
			}
			if !c.Online && existing.Online {
				if track != nil {
					tr := track[k]
					sameOwner := tr.lastOnlineSource == "" || src == "" || strings.EqualFold(tr.lastOnlineSource, src)
					if sameOwner {
						tr.offlineStreak++
						track[k] = tr
						if tr.offlineStreak >= 2 {
							byProf[k] = c
						}
					}
				}
				continue
			}
			byProf[k] = c
		} else {
			if track != nil && c.Online {
				track[k] = nasProfileTrack{lastOnlineSource: src, offlineStreak: 0}
			}
			order = append(order, k)
			byProf[k] = c
		}
	}
	out := make([]model.SpokeNASSnapshot, 0, len(order))
	for _, k := range order {
		out = append(out, byProf[k])
	}
	return out
}

func mergeKnowledgeSnapshot(prev, cur *model.SpokeKnowledgeSnapshot) *model.SpokeKnowledgeSnapshot {
	if cur == nil {
		return prev
	}
	if prev == nil {
		return cur
	}
	merged := *cur
	if merged.QMD == nil || !merged.QMD.Available {
		if prev.QMD != nil && prev.QMD.Available {
			merged.QMD = prev.QMD
		}
	}
	if merged.Qdrant == nil || !merged.Qdrant.Online {
		if prev.Qdrant != nil && prev.Qdrant.Online {
			merged.Qdrant = prev.Qdrant
		}
	}
	if merged.LanceDB == nil {
		merged.LanceDB = prev.LanceDB
	}
	if merged.VectorWorkflow == nil {
		merged.VectorWorkflow = prev.VectorWorkflow
	}
	if prev.Memfw != nil && prev.Memfw.Memories > 0 {
		if merged.Memfw == nil || merged.Memfw.Memories == 0 {
			cp := *prev.Memfw
			if merged.Memfw != nil && merged.Memfw.AuthoritativeRows > 0 {
				cp.AuthoritativeRows = merged.Memfw.AuthoritativeRows
			}
			merged.Memfw = &cp
		}
	}
	return &merged
}

func mergeStorageTiers(prev, cur []model.SpokeStorageTier) []model.SpokeStorageTier {
	if len(cur) == 0 {
		return prev
	}
	if len(prev) == 0 {
		return cur
	}
	prevByID := make(map[string]model.SpokeStorageTier, len(prev))
	for _, p := range prev {
		prevByID[strings.ToLower(p.ID)] = p
	}
	out := make([]model.SpokeStorageTier, len(cur))
	for i, c := range cur {
		if !c.Online {
			if p, ok := prevByID[strings.ToLower(c.ID)]; ok && p.Online {
				out[i] = p
				continue
			}
		}
		out[i] = c
	}
	return out
}

func mergeOpsSnapshots(prev, cur []model.SpokeOpsHost) []model.SpokeOpsHost {
	if len(cur) == 0 {
		return prev
	}
	if len(prev) == 0 {
		return cur
	}
	prevByHost := make(map[string]model.SpokeOpsHost, len(prev))
	for _, p := range prev {
		prevByHost[strings.ToLower(p.Host)] = p
	}
	out := make([]model.SpokeOpsHost, len(cur))
	for i, c := range cur {
		if !c.SSHOk {
			if p, ok := prevByHost[strings.ToLower(c.Host)]; ok && p.SSHOk {
				out[i] = p
				continue
			}
		}
		out[i] = c
	}
	return out
}

func mergeHostDetails(prev, cur []model.SpokeHostDetail) []model.SpokeHostDetail {
	if len(cur) == 0 {
		return prev
	}
	if len(prev) == 0 {
		return cur
	}
	byID := make(map[string]model.SpokeHostDetail, len(prev)+len(cur))
	order := make([]string, 0, len(prev)+len(cur))
	for _, p := range prev {
		k := strings.ToLower(p.HostID)
		if k == "" {
			continue
		}
		byID[k] = p
		order = append(order, k)
	}
	for _, c := range cur {
		k := strings.ToLower(c.HostID)
		if k == "" {
			continue
		}
		if _, exists := byID[k]; !exists {
			order = append(order, k)
		}
		byID[k] = c
	}
	out := make([]model.SpokeHostDetail, 0, len(order))
	for _, k := range order {
		out = append(out, byID[k])
	}
	return out
}

func enrichFleetNodesFromSpoke(nodes []FleetNodeTelemetry, spoke *model.SpokeSnapshot) []FleetNodeTelemetry {
	if len(nodes) == 0 || spoke == nil || spoke.Stale {
		return nodes
	}
	hostsByID := make(map[string]model.SpokeHostDetail, len(spoke.Hosts))
	for _, h := range spoke.Hosts {
		k := strings.ToLower(strings.TrimSpace(h.HostID))
		if k != "" {
			hostsByID[k] = h
		}
	}
	thermalByID := make(map[string]model.SpokeThermalHost, len(spoke.Thermal)*2)
	for _, th := range spoke.Thermal {
		k := strings.ToLower(strings.TrimSpace(th.Host))
		if k == "" {
			continue
		}
		thermalByID[k] = th
		if trimmed := strings.TrimSuffix(k, "-direct"); trimmed != k {
			thermalByID[trimmed] = th
		}
	}

	out := make([]FleetNodeTelemetry, len(nodes))
	for i, n := range nodes {
		id := strings.ToLower(strings.TrimSpace(n.ID))
		hostOS := ""
		if h, ok := hostsByID[id]; ok {
			hostOS = h.OS
			if n.OS == "" && h.OS != "" {
				n.OS = h.OS
			}
			if n.Load1 == nil && h.Load1 > 0 {
				v := round2(h.Load1)
				n.Load1 = &v
			}
			// Prefer real Windows host RAM over WSL2 virtual RAM if Windows probe reported it.
			if h.MemTotalGB > 0 && (n.MemTotalGB == nil || (strings.EqualFold(h.OS, "Windows") && *n.MemTotalGB < h.MemTotalGB)) {
				tot := round1(h.MemTotalGB)
				n.MemTotalGB = &tot
				if h.MemUsedGB > 0 {
					used := round1(h.MemUsedGB)
					n.MemUsedGB = &used
				}
			}
			if h.DiskTotalGB > 0 && (n.DiskTotalGB == nil || strings.EqualFold(h.OS, "Windows")) {
				tot := round1(h.DiskTotalGB)
				used := round1(h.DiskUsedGB)
				n.DiskTotalGB = &tot
				n.DiskUsedGB = &used
				if len(n.Volumes) == 0 || strings.EqualFold(h.OS, "Windows") {
					pct := h.DiskPct
					if pct <= 0 && tot > 0 {
						pct = round1(used * 100.0 / tot)
					}
					mountName := "/"
					if strings.EqualFold(h.OS, "Windows") {
						mountName = "C:"
					}
					n.Volumes = []model.FleetVolumeTelemetry{{
						Mount:   mountName,
						UsedGB:  used,
						TotalGB: tot,
						UsedPct: pct,
					}}
				}
			}
			if n.UptimeSec == 0 && h.UptimeSec > 0 {
				n.UptimeSec = h.UptimeSec
			}
			if len(n.Services) == 0 && len(h.Services) > 0 {
				svcs := make([]model.FleetServiceStatus, 0, len(h.Services))
				for _, s := range h.Services {
					st := "active"
					if s.State == "error" || s.State == "failed" {
						st = "failed"
					} else if s.State == "stopped" {
						st = "inactive"
					}
					svcs = append(svcs, model.FleetServiceStatus{
						Name:   s.Name,
						State:  st,
						Kind:   s.Kind,
						Source: "spoke",
					})
				}
				n.Services = svcs
			}
		}
		if th, ok := thermalByID[id]; ok {
			// For Apple Silicon Macs, report sustained CPUAvgC as TempC and CPUMaxC as MaxTempC
			// so transient single-core bursts don't mask sustained package temperature.
			isMac := isMacOSString(n.OS) || isMacOSString(hostOS) || strings.Contains(strings.ToLower(th.Driver), "applesmc")
			if n.TempC == nil {
				if isMac && th.CPUAvgC != nil {
					v := round1(*th.CPUAvgC)
					n.TempC = &v
				} else if th.CPUMaxC != nil {
					v := round1(*th.CPUMaxC)
					n.TempC = &v
				}
			}
			if n.MaxTempC == nil && th.CPUMaxC != nil {
				v := round1(*th.CPUMaxC)
				n.MaxTempC = &v
			}
		}
		out[i] = n
	}
	return out
}
