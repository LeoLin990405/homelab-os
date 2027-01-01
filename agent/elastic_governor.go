package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	"homelab-agent/internal/fleettune"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/workqueue"
)

type ElasticGovernorEvent struct {
	Timestamp int64  `json:"timestamp"`
	NodeID    string `json:"nodeId"`
	Action    string `json:"action"` // "wake" | "sleep" | "mac_full" | "mac_eco"
	Status    string `json:"status"` // "ok" | "error"
	Detail    string `json:"detail,omitempty"`
}

type elasticNodeTrack struct {
	awakeSince      time.Time
	idleSince       time.Time
	lastWakeAt      time.Time
	lastOnline      bool
	lastMacLowPower *bool
}

type elasticGovernorStore struct {
	mu          sync.Mutex
	loaded      map[string]fleettune.ElasticPolicy
	tracks      map[string]*elasticNodeTrack
	events      []ElasticGovernorEvent
	lastTickAt  int64
	lastPlan    *fleettune.ElasticPlan
	tickRunning bool
}

var globalElasticGovernor = &elasticGovernorStore{
	loaded: make(map[string]fleettune.ElasticPolicy),
	tracks: make(map[string]*elasticNodeTrack),
}

func (g *elasticGovernorStore) filePath(dataDir string) string {
	d := strings.TrimSpace(dataDir)
	if d == "" {
		return ""
	}
	return filepath.Join(d, "elastic_governor.json")
}

func (g *elasticGovernorStore) getPolicy(dataDir string) fleettune.ElasticPolicy {
	g.mu.Lock()
	defer g.mu.Unlock()
	key := strings.TrimSpace(dataDir)
	if pol, ok := g.loaded[key]; ok {
		return fleettune.SanitizeElasticPolicy(pol)
	}
	pol := fleettune.DefaultElasticPolicy()
	if p := g.filePath(dataDir); p != "" {
		if raw, err := os.ReadFile(p); err == nil && len(raw) > 0 {
			var disk fleettune.ElasticPolicy
			if json.Unmarshal(raw, &disk) == nil {
				pol = fleettune.SanitizeElasticPolicy(disk)
			}
		}
	}
	g.loaded[key] = pol
	return pol
}

func (g *elasticGovernorStore) savePolicy(dataDir string, pol fleettune.ElasticPolicy) (fleettune.ElasticPolicy, error) {
	pol = fleettune.SanitizeElasticPolicy(pol)
	g.mu.Lock()
	defer g.mu.Unlock()
	key := strings.TrimSpace(dataDir)
	p := g.filePath(dataDir)
	if p != "" {
		raw, err := json.MarshalIndent(pol, "", "  ")
		if err != nil {
			return g.loaded[key], err
		}
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o600); err != nil {
			return g.loaded[key], err
		}
		if err := os.Rename(tmp, p); err != nil {
			_ = os.Remove(tmp)
			return g.loaded[key], err
		}
	}
	g.loaded[key] = pol
	return pol, nil
}

func (g *elasticGovernorStore) recordEventLocked(ev ElasticGovernorEvent) {
	g.events = append([]ElasticGovernorEvent{ev}, g.events...)
	if len(g.events) > 25 {
		g.events = g.events[:25]
	}
}

func isProtected24x7Node(id string, sm string) bool {
	low := strings.ToLower(strings.TrimSpace(id))
	switch low {
	case "flash", "m4a", "m5", "nucbox", "ha500", "gen8", "xiaobao", "q2c":
		return true
	}
	return strings.EqualFold(strings.TrimSpace(sm), "macos-lowpower") || strings.TrimSpace(sm) == ""
}

func (g *elasticGovernorStore) buildInputs(a *Agent, now time.Time) ([]fleettune.ElasticNodeState, fleettune.ElasticQueuePressure, map[string]config.FleetNodeConfig) {
	site := a.siteConfig()
	dataDir := ""
	if a != nil {
		dataDir = a.life.cfg.DataDir
	}
	fleetByID := make(map[string]FleetNodeTelemetry)
	if a != nil {
		a.cache.mu.RLock()
		for _, fn := range a.cache.fleetNodes {
			fleetByID[strings.ToLower(strings.TrimSpace(fn.ID))] = fn
		}
		a.cache.mu.RUnlock()
	}

	// Read active leases & queued counts from globalComputeScheduler without mutating.
	activeByHost := make(map[string]int)
	queue := fleettune.ElasticQueuePressure{}
	_, schedSnap := globalComputeScheduler.EnrichNodesAndSnapshot(dataDir, nil)
	if leases, ok := schedSnap["activeLeases"].([]ScheduledTask); ok {
		queue.ActiveTotal = len(leases)
		for _, l := range leases {
			h := strings.ToLower(strings.TrimSpace(l.AssignedHost))
			if h != "" {
				activeByHost[h]++
			}
		}
	}
	if queued, ok := schedSnap["queuedTasks"].([]ScheduledTask); ok {
		for _, qt := range queued {
			if strings.EqualFold(qt.NeedOS, "windows") {
				queue.QueuedWindows++
			} else {
				queue.QueuedLinux++
			}
		}
	}

	cfgByID := make(map[string]config.FleetNodeConfig)
	var nodes []fleettune.ElasticNodeState
	pol := g.getPolicy(dataDir)
	var effectiveFleet []config.FleetNodeConfig
	if site != nil {
		effectiveFleet = applyGlobalPowerModeToFleet(dataDir, site, site.FleetNodes)
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	for _, cfg := range effectiveFleet {
			id := strings.ToLower(strings.TrimSpace(cfg.ID))
			if id == "" {
				continue
			}
			sm := strings.ToLower(strings.TrimSpace(cfg.SleepMethod))
			if sm == "" && id != "flash" {
				continue
			}
			cfgByID[id] = cfg
			live := fleetByID[id]
			tr := g.tracks[id]
			if tr == nil {
				tr = &elasticNodeTrack{}
				g.tracks[id] = tr
			}

			leases := activeByHost[id]
			load1 := 0.0
			if live.Load1 != nil {
				load1 = *live.Load1
			}
			tempC := 0.0
			if live.TempC != nil {
				tempC = *live.TempC
			}
			nvmeC := 0.0
			if live.MaxTempC != nil {
				nvmeC = *live.MaxTempC
			}

			if live.Online {
				if !tr.lastOnline || tr.awakeSince.IsZero() {
					if live.UptimeSec > 0 {
						tr.awakeSince = now.Add(-time.Duration(live.UptimeSec) * time.Second)
					} else {
						tr.awakeSince = now
					}
				}
				isIdle := leases == 0 && load1 < pol.IdleLoadMax
				if isIdle {
					if tr.idleSince.IsZero() {
						tr.idleSince = now
					}
				} else {
					tr.idleSince = time.Time{}
				}
			} else {
				tr.awakeSince = time.Time{}
				tr.idleSince = time.Time{}
			}
			tr.lastOnline = live.Online

			var awakeSec, idleSec, sinceWake int64
			if live.Online && !tr.awakeSince.IsZero() {
				awakeSec = int64(now.Sub(tr.awakeSince).Seconds())
			}
			if live.Online && !tr.idleSince.IsZero() {
				idleSec = int64(now.Sub(tr.idleSince).Seconds())
			}
			if tr.lastWakeAt.IsZero() {
				sinceWake = pol.WakeCooldownSec + 60
			} else {
				sinceWake = int64(now.Sub(tr.lastWakeAt).Seconds())
			}

			wolMAC := strings.TrimSpace(cfg.WolMAC)
			if wolMAC == "" {
				wolMAC = strings.TrimSpace(cfg.MAC)
			}
			osLow := strings.ToLower(strings.TrimSpace(cfg.OS))
			if osLow == "" {
				osLow = "linux"
			}
			alwaysOn := sm == "" || strings.EqualFold(strings.TrimSpace(cfg.PowerMode), "always-on")
			prot := isProtected24x7Node(id, sm) || alwaysOn
			if live.Online && prot && osLow == "linux" && (id == "flash" || id == "nucbox") {
				capSlots := 2
				if free := capSlots - leases; free > 0 {
					queue.AlwaysOnFreeLinux += free
				}
			}

			nodes = append(nodes, fleettune.ElasticNodeState{
				ID:               id,
				Name:             firstNonEmptyStr(cfg.Name, live.Name, strings.ToUpper(id)),
				OS:               osLow,
				SleepMethod:      sm,
				AlwaysOn:         alwaysOn,
				Protected24x7:    prot,
				Online:           live.Online,
				HasWolMAC:        wolMAC != "",
				ActiveLeases:     leases,
				Load1:            load1,
				TempC:            tempC,
				NvmeTempC:        nvmeC,
				AwakeSec:         awakeSec,
				IdleSec:          idleSec,
				SinceLastWakeSec: sinceWake,
			})
		}
	return nodes, queue, cfgByID
}

// RunElasticGovernorTick evaluates the Wave-13 Elastic Governor and dispatches safe wake/sleep/eco actions.
func RunElasticGovernorTick(ctx context.Context, a *Agent, now time.Time) fleettune.ElasticPlan {
	dataDir := ""
	if a != nil {
		dataDir = a.life.cfg.DataDir
	}
	pol := globalElasticGovernor.getPolicy(dataDir)
	nodes, queue, cfgByID := globalElasticGovernor.buildInputs(a, now)
	plan := fleettune.EvaluateElasticGovernor(nodes, queue, pol)

	globalElasticGovernor.mu.Lock()
	globalElasticGovernor.lastTickAt = now.Unix()
	planCopy := plan
	globalElasticGovernor.lastPlan = &planCopy
	if globalElasticGovernor.tickRunning || !pol.Enabled || a == nil {
		globalElasticGovernor.mu.Unlock()
		return plan
	}
	globalElasticGovernor.tickRunning = true
	globalElasticGovernor.mu.Unlock()
	defer func() {
		globalElasticGovernor.mu.Lock()
		globalElasticGovernor.tickRunning = false
		globalElasticGovernor.mu.Unlock()
	}()

	bus := a.actionBus()
	sender := sendMagicPacketUDP
	if a.sub.policy6 != nil && a.sub.policy6.sendWOL != nil {
		sender = a.sub.policy6.sendWOL
	}
	// 1. Scale up standby elastic nodes via WoL when queue is saturated.
	for _, id := range plan.WakeNodes {
		cfg, ok := cfgByID[id]
		if !ok {
			continue
		}
		macStr := strings.TrimSpace(cfg.WolMAC)
		if macStr == "" {
			macStr = strings.TrimSpace(cfg.MAC)
		}
		hw, err := net.ParseMAC(macStr)
		if err != nil || len(hw) != 6 {
			continue
		}
		var sendErr error
		for burst := 0; burst < 3; burst++ {
			if e := sender(hw); e != nil {
				sendErr = e
			}
			if burst < 2 {
				time.Sleep(40 * time.Millisecond)
			}
		}
		if sendErr != nil {
			globalElasticGovernor.mu.Lock()
			globalElasticGovernor.recordEventLocked(ElasticGovernorEvent{
				Timestamp: now.Unix(), NodeID: id, Action: "wake", Status: "error", Detail: sendErr.Error(),
			})
			globalElasticGovernor.mu.Unlock()
			continue
		}
		globalElasticGovernor.mu.Lock()
		if tr := globalElasticGovernor.tracks[id]; tr != nil {
			tr.lastWakeAt = now
		}
		globalElasticGovernor.recordEventLocked(ElasticGovernorEvent{
			Timestamp: now.Unix(), NodeID: id, Action: "wake", Status: "ok", Detail: "auto WoL scale-up on queue saturation",
		})
		globalElasticGovernor.mu.Unlock()
		a.recordAudit("operation", "notice", "弹性自治唤醒 "+id, map[string]string{"action": "wake", "node": id})
		emitWorkQueueEventBestEffort(ctx, a, workqueue.Event{
			Lane: workqueue.LaneBackground, App: "elastic-governor", Kind: "elastic.wake",
			NodeID: id, OK: true, Summary: "高并发队列饱和，自动 WoL 唤醒弹性节点 " + id,
		})
	}

	// 2. Gracefully sleep sustained-idle elastic S3/S5 nodes.
	for _, id := range plan.SleepNodes {
		cfg, ok := cfgByID[id]
		if !ok {
			continue
		}
		sm := strings.ToLower(strings.TrimSpace(cfg.SleepMethod))
		if isProtected24x7Node(id, sm) || strings.EqualFold(strings.TrimSpace(cfg.PowerMode), "always-on") {
			continue
		}
		dCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		_, err := bus.Dispatch(dCtx, "machine.power", map[string]any{
			"host": cfg.ID, "action": sm, "confirm": true,
		}, "elastic-governor")
		cancel()
		ev := ElasticGovernorEvent{Timestamp: now.Unix(), NodeID: id, Action: "sleep", Status: "ok", Detail: fmt.Sprintf("auto %s after sustained idle", sm)}
		if err != nil {
			ev.Status = "error"
			ev.Detail = err.Error()
		} else {
			a.recordAudit("operation", "notice", "弹性自治空闲休眠 "+id, map[string]string{"action": sm, "node": id})
			emitWorkQueueEventBestEffort(ctx, a, workqueue.Event{
				Lane: workqueue.LaneBackground, App: "elastic-governor", Kind: "elastic.sleep",
				NodeID: id, OK: true, Summary: "持续空闲达标，自动优雅休眠弹性节点 " + id + " (" + sm + ")",
			})
		}
		globalElasticGovernor.mu.Lock()
		globalElasticGovernor.recordEventLocked(ev)
		globalElasticGovernor.mu.Unlock()
	}

	// 3. Coordinate macOS low-power toggle (M4a) only on state transitions.
	for id, wantEco := range plan.MacLowPowerTarget {
		globalElasticGovernor.mu.Lock()
		tr := globalElasticGovernor.tracks[id]
		already := tr != nil && tr.lastMacLowPower != nil && *tr.lastMacLowPower == wantEco
		globalElasticGovernor.mu.Unlock()
		if already {
			continue
		}
		act := "macos-lowpower-off"
		label := "mac_full"
		if wantEco {
			act = "macos-lowpower-on"
			label = "mac_eco"
		}
		dCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		_, err := bus.Dispatch(dCtx, "machine.power", map[string]any{
			"host": id, "action": act, "confirm": true,
		}, "elastic-governor")
		cancel()
		globalElasticGovernor.mu.Lock()
		if err == nil {
			if tr == nil {
				tr = &elasticNodeTrack{}
				globalElasticGovernor.tracks[id] = tr
			}
			v := wantEco
			tr.lastMacLowPower = &v
			globalElasticGovernor.recordEventLocked(ElasticGovernorEvent{
				Timestamp: now.Unix(), NodeID: id, Action: label, Status: "ok", Detail: act,
			})
		} else {
			globalElasticGovernor.recordEventLocked(ElasticGovernorEvent{
				Timestamp: now.Unix(), NodeID: id, Action: label, Status: "error", Detail: err.Error(),
			})
		}
		globalElasticGovernor.mu.Unlock()
	}

	return plan
}

func startElasticGovernorLoop(a *Agent) {
	a.startWorker(func() {
		// Wait 90s after boot so initial fleet telemetry & spoke snapshots settle before any autonomous action.
		select {
		case <-a.life.ctx.Done():
			return
		case <-time.After(90 * time.Second):
		}
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for {
			func() {
				defer recoverTask("elastic_governor_tick")
				RunElasticGovernorTick(a.life.ctx, a, time.Now())
			}()
			select {
			case <-a.life.ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	log.Printf("elastic-governor: autonomous high-concurrency wake & idle-sleep loop registered (60s tick)")
}

type ElasticGovernorResponse struct {
	OK         bool                   `json:"ok"`
	Policy     fleettune.ElasticPolicy `json:"policy"`
	LastTickAt int64                  `json:"lastTickAt,omitempty"`
	Plan       fleettune.ElasticPlan  `json:"plan"`
	Events     []ElasticGovernorEvent `json:"events"`
}

func buildElasticGovernorResponse(a *Agent) ElasticGovernorResponse {
	dataDir := ""
	if a != nil {
		dataDir = a.life.cfg.DataDir
	}
	pol := globalElasticGovernor.getPolicy(dataDir)
	nodes, queue, _ := globalElasticGovernor.buildInputs(a, time.Now())
	plan := fleettune.EvaluateElasticGovernor(nodes, queue, pol)
	globalElasticGovernor.mu.Lock()
	lastTick := globalElasticGovernor.lastTickAt
	events := append([]ElasticGovernorEvent(nil), globalElasticGovernor.events...)
	globalElasticGovernor.mu.Unlock()
	if events == nil {
		events = []ElasticGovernorEvent{}
	}
	return ElasticGovernorResponse{
		OK:         true,
		Policy:     pol,
		LastTickAt: lastTick,
		Plan:       plan,
		Events:     events,
	}
}

func (h servicesRoutes) handleV2ElasticGovernor(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, buildElasticGovernorResponse(h.a))
}

func (h servicesRoutes) handleV2ElasticGovernorConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "insufficient scope: ops required")
		return
	}
	var req fleettune.ElasticPolicy
	if err := decodeJSONBody(w, r, &req, 8192); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON body")
		return
	}
	dataDir := ""
	if h.a != nil {
		dataDir = h.a.life.cfg.DataDir
	}
	saved, err := globalElasticGovernor.savePolicy(dataDir, req)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	if h.a != nil && h.a.life.ctx != nil {
		h.a.recordAudit("operation", "notice", "更新弹性自治策略", map[string]string{
			"enabled":   fmt.Sprintf("%v", saved.Enabled),
			"autoWake":  fmt.Sprintf("%v", saved.AutoWake),
			"autoSleep": fmt.Sprintf("%v", saved.AutoSleep),
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, buildElasticGovernorResponse(h.a))
}
