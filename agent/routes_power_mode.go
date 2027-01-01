package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
)

const (
	PowerModeFull     = "full"
	PowerModeLowPower = "low-power"
)

type PowerModeStep struct {
	Step       string `json:"step"`
	Target     string `json:"target"`
	Status     string `json:"status"` // "ok" | "skipped" | "error"
	Detail     string `json:"detail,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

type persistedPowerModeState struct {
	Mode          string          `json:"mode"`
	SwitchedAt    int64           `json:"switchedAt,omitempty"`
	SwitchedBy    string          `json:"switchedBy,omitempty"`
	BaselineWatts *float64        `json:"baselineWatts,omitempty"`
	LastRun       []PowerModeStep `json:"lastRun,omitempty"`
}

type PowerModeElasticNode struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Group       string `json:"group,omitempty"`
	OS          string `json:"os,omitempty"`
	SleepMethod string `json:"sleepMethod"`
	WolMAC      string `json:"wolMac,omitempty"`
	Online      bool   `json:"online"`
	Standby     bool   `json:"standby"`
}

type PowerModeNASDisk struct {
	Name       string `json:"name"`
	Model      string `json:"model,omitempty"`
	PowerState string `json:"powerState,omitempty"`
}

type PowerModeNASSummary struct {
	Host            string             `json:"host"`
	Name            string             `json:"name"`
	Online          bool               `json:"online"`
	AllFlash        bool               `json:"allFlash"`
	ActiveDisks     int                `json:"activeDisks"`
	StandbyDisks    int                `json:"standbyDisks"`
	TotalDisks      int                `json:"totalDisks"`
	LowPowerDockers []string           `json:"lowPowerDockers,omitempty"`
	Disks           []PowerModeNASDisk `json:"disks,omitempty"`
}

type PowerModeResponse struct {
	OK             bool                   `json:"ok"`
	Mode           string                 `json:"mode"`
	SwitchedAt     int64                  `json:"switchedAt,omitempty"`
	SwitchedBy     string                 `json:"switchedBy,omitempty"`
	CurrentWatts   *float64               `json:"currentWatts,omitempty"`
	BaselineWatts  *float64               `json:"baselineWatts,omitempty"`
	DeltaWatts     *float64               `json:"deltaWatts,omitempty"`
	EssentialCount int                    `json:"essentialCount"`
	ElasticOnline  int                    `json:"elasticOnline"`
	ElasticTotal   int                    `json:"elasticTotal"`
	HDDActive      int                    `json:"hddActive"`
	HDDStandby     int                    `json:"hddStandby"`
	HDDTotal       int                    `json:"hddTotal"`
	ElasticNodes   []PowerModeElasticNode `json:"elasticNodes"`
	NASStorage     []PowerModeNASSummary  `json:"nasStorage"`
	LastRun        []PowerModeStep        `json:"lastRun,omitempty"`
}

type PowerModeApplyRequest struct {
	Mode    string `json:"mode"`
	Confirm bool   `json:"confirm"`
}

type powerModeStateStore struct {
	mu     sync.Mutex
	loaded map[string]persistedPowerModeState
}

var globalPowerModeStore = &powerModeStateStore{
	loaded: make(map[string]persistedPowerModeState),
}

func normalizeGlobalPowerMode(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case PowerModeLowPower, "low", "sleep", "eco":
		return PowerModeLowPower
	default:
		return PowerModeFull
	}
}

func (s *powerModeStateStore) filePath(dataDir string) string {
	d := strings.TrimSpace(dataDir)
	if d == "" {
		return ""
	}
	return filepath.Join(d, "power_mode.json")
}

func (s *powerModeStateStore) get(dataDir string, site *config.SiteConfig) persistedPowerModeState {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := strings.TrimSpace(dataDir)
	if st, ok := s.loaded[key]; ok && st.Mode != "" {
		return st
	}
	def := PowerModeFull
	if site != nil && site.PowerProfiles != nil && strings.TrimSpace(site.PowerProfiles.DefaultMode) != "" {
		def = normalizeGlobalPowerMode(site.PowerProfiles.DefaultMode)
	}
	st := persistedPowerModeState{Mode: def}
	if p := s.filePath(dataDir); p != "" {
		if raw, err := os.ReadFile(p); err == nil && len(raw) > 0 {
			var disk persistedPowerModeState
			if json.Unmarshal(raw, &disk) == nil && disk.Mode != "" {
				disk.Mode = normalizeGlobalPowerMode(disk.Mode)
				st = disk
			}
		}
	}
	s.loaded[key] = st
	return st
}

func (s *powerModeStateStore) save(dataDir string, st persistedPowerModeState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.Mode = normalizeGlobalPowerMode(st.Mode)
	key := strings.TrimSpace(dataDir)
	p := s.filePath(dataDir)
	if p != "" {
		raw, err := json.MarshalIndent(st, "", "  ")
		if err != nil {
			return err
		}
		tmp := p + ".tmp"
		if err := os.WriteFile(tmp, raw, 0o600); err != nil {
			return err
		}
		if err := os.Rename(tmp, p); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	s.loaded[key] = st
	return nil
}

func applyGlobalPowerModeToFleet(dataDir string, site *config.SiteConfig, nodes []config.FleetNodeConfig) []config.FleetNodeConfig {
	if len(nodes) == 0 {
		return nodes
	}
	st := globalPowerModeStore.get(dataDir, site)
	if st.Mode != PowerModeLowPower {
		return nodes
	}
	out := make([]config.FleetNodeConfig, len(nodes))
	copy(out, nodes)
	for i := range out {
		sm := strings.ToLower(strings.TrimSpace(out[i].SleepMethod))
		if sm != "" && sm != "macos-lowpower" {
			out[i].PowerMode = "on-demand"
		}
	}
	return out
}

func buildPowerModePayload(ctx context.Context, a *Agent, refresh bool) PowerModeResponse {
	site := a.siteConfig()
	dataDir := ""
	if a != nil {
		dataDir = a.life.cfg.DataDir
	}
	st := globalPowerModeStore.get(dataDir, site)

	var currentW *float64
	if a != nil {
		en := buildEnergyPayload(ctx, a, refresh)
		if en.Configured && en.Online && en.Summary.TotalPowerW > 0 {
			w := round1(en.Summary.TotalPowerW)
			currentW = &w
		}
	}
	var deltaW *float64
	if currentW != nil && st.BaselineWatts != nil {
		d := round1(*currentW - *st.BaselineWatts)
		deltaW = &d
	}

	fleetByID := make(map[string]FleetNodeTelemetry)
	var spoke *model.SpokeSnapshot
	if a != nil {
		a.cache.mu.RLock()
		for _, fn := range a.cache.fleetNodes {
			fleetByID[strings.ToLower(strings.TrimSpace(fn.ID))] = fn
		}
		spoke = a.cache.spoke
		a.cache.mu.RUnlock()
	}

	var elastic []PowerModeElasticNode
	essentialCount := 0
	elasticOnline := 0
	if site != nil {
		for _, cfg := range site.FleetNodes {
			sm := strings.ToLower(strings.TrimSpace(cfg.SleepMethod))
			if sm == "" {
				essentialCount++
				continue
			}
			live := fleetByID[strings.ToLower(strings.TrimSpace(cfg.ID))]
			wolMAC := strings.ToUpper(strings.TrimSpace(cfg.WolMAC))
			if wolMAC == "" {
				wolMAC = strings.ToUpper(strings.TrimSpace(cfg.MAC))
			}
			isStandby := !live.Online && (st.Mode == PowerModeLowPower || strings.EqualFold(cfg.PowerMode, "on-demand"))
			if live.Online {
				elasticOnline++
			}
			elastic = append(elastic, PowerModeElasticNode{
				ID:          cfg.ID,
				Name:        cfg.Name,
				Group:       cfg.Group,
				OS:          strings.ToLower(strings.TrimSpace(cfg.OS)),
				SleepMethod: sm,
				WolMAC:      wolMAC,
				Online:      live.Online,
				Standby:     isStandby,
			})
		}
	}

	nasStorage, hddActive, hddStandby, hddTotal := summarizePowerModeNAS(site, spoke, fleetByID)

	if elastic == nil {
		elastic = []PowerModeElasticNode{}
	}
	if nasStorage == nil {
		nasStorage = []PowerModeNASSummary{}
	}

	return PowerModeResponse{
		OK:             true,
		Mode:           st.Mode,
		SwitchedAt:     st.SwitchedAt,
		SwitchedBy:     st.SwitchedBy,
		CurrentWatts:   currentW,
		BaselineWatts:  st.BaselineWatts,
		DeltaWatts:     deltaW,
		EssentialCount: essentialCount,
		ElasticOnline:  elasticOnline,
		ElasticTotal:   len(elastic),
		HDDActive:      hddActive,
		HDDStandby:     hddStandby,
		HDDTotal:       hddTotal,
		ElasticNodes:   elastic,
		NASStorage:     nasStorage,
		LastRun:        st.LastRun,
	}
}

func summarizePowerModeNAS(
	site *config.SiteConfig,
	spoke *model.SpokeSnapshot,
	fleetByID map[string]FleetNodeTelemetry,
) ([]PowerModeNASSummary, int, int, int) {
	spindownByHost := make(map[string]config.NASSpindownConfig)
	if site != nil && site.PowerProfiles != nil {
		for _, sc := range site.PowerProfiles.NASSpindown {
			spindownByHost[strings.ToLower(strings.TrimSpace(sc.Host))] = sc
		}
	}
	cfgByID := make(map[string]config.FleetNodeConfig)
	if site != nil {
		for _, cfg := range site.FleetNodes {
			cfgByID[strings.ToLower(strings.TrimSpace(cfg.ID))] = cfg
		}
	}
	var nasStorage []PowerModeNASSummary
	hddActive, hddStandby, hddTotal := 0, 0, 0
	if spoke == nil {
		return nasStorage, 0, 0, 0
	}
	for _, nas := range spoke.NAS {
		pid := strings.ToLower(strings.TrimSpace(nas.Profile))
		sc, hasSpindown := spindownByHost[pid]
		live := fleetByID[pid]
		cfg := cfgByID[pid]
		isAllFlash := !hasSpindown && (slices.Contains(cfg.Tags, "all-flash") || slices.Contains(live.Tags, "all-flash"))
		sum := PowerModeNASSummary{
			Host:            nas.Profile,
			Name:            firstNonEmptyStr(cfg.Name, live.Name, nas.Name, strings.ToUpper(nas.Profile)),
			Online:          nas.Online || live.Online,
			AllFlash:        isAllFlash,
			LowPowerDockers: sc.LowPowerStopDockers,
		}
		for _, d := range nas.Disks {
			low := strings.ToLower(strings.TrimSpace(d.Name))
			if strings.HasPrefix(low, "md") || strings.HasPrefix(low, "dm-") || strings.HasPrefix(low, "loop") || strings.HasPrefix(low, "zram") || strings.HasPrefix(low, "mmcblk") {
				continue
			}
			ps := strings.ToLower(strings.TrimSpace(d.PowerState))
			if isAllFlash || strings.HasPrefix(low, "nvme") {
				if strings.HasPrefix(low, "nvme") {
					sum.Disks = append(sum.Disks, PowerModeNASDisk{Name: d.Name, Model: d.Model, PowerState: "nvme"})
				}
				continue
			}
			if ps == "" {
				continue
			}
			sum.TotalDisks++
			hddTotal++
			if ps == "standby" || ps == "sleeping" {
				sum.StandbyDisks++
				hddStandby++
			} else {
				sum.ActiveDisks++
				hddActive++
			}
			sum.Disks = append(sum.Disks, PowerModeNASDisk{Name: d.Name, Model: d.Model, PowerState: ps})
		}
		nasStorage = append(nasStorage, sum)
	}
	return nasStorage, hddActive, hddStandby, hddTotal
}

func applyPowerMode(ctx context.Context, a *Agent, req PowerModeApplyRequest, actor string) (PowerModeResponse, error) {
	rawMode := strings.ToLower(strings.TrimSpace(req.Mode))
	if rawMode != PowerModeFull && rawMode != PowerModeLowPower {
		return PowerModeResponse{}, errors.New("mode must be 'full' or 'low-power'")
	}
	if !req.Confirm {
		return PowerModeResponse{}, errors.New("confirm=true is required to switch Homelab power mode")
	}
	site := a.siteConfig()
	dataDir := a.life.cfg.DataDir

	// Capture baseline power before switching.
	var baselineW *float64
	en := buildEnergyPayload(ctx, a, true)
	if en.Configured && en.Online && en.Summary.TotalPowerW > 0 {
		w := round1(en.Summary.TotalPowerW)
		baselineW = &w
	}

	// Persist mode right away so Hub suppresses false alerts while elastic nodes sleep.
	st := persistedPowerModeState{
		Mode:          rawMode,
		SwitchedAt:    time.Now().UnixMilli(),
		SwitchedBy:    actor,
		BaselineWatts: baselineW,
	}
	if err := globalPowerModeStore.save(dataDir, st); err != nil {
		return PowerModeResponse{}, fmt.Errorf("persist power mode: %w", err)
	}

	fleetOnline := make(map[string]bool)
	a.cache.mu.RLock()
	for _, fn := range a.cache.fleetNodes {
		fleetOnline[strings.ToLower(strings.TrimSpace(fn.ID))] = fn.Online
	}
	a.cache.mu.RUnlock()

	bus := a.actionBus()
	var steps []PowerModeStep

	if rawMode == PowerModeLowPower {
		steps = executeLowPowerSteps(ctx, site, fleetOnline, bus, actor)
	} else {
		// Full mode: wake all elastic nodes via WoL, restore macos-lowpower, resume NAS containers & normal idle timer.
		sender := sendMagicPacketUDP
		if a.sub.policy6 != nil && a.sub.policy6.sendWOL != nil {
			sender = a.sub.policy6.sendWOL
		}
		if site != nil {
			for _, n := range site.FleetNodes {
				sm := strings.ToLower(strings.TrimSpace(n.SleepMethod))
				if sm == "" {
					continue
				}
				if sm == "macos-lowpower" {
					t0 := time.Now()
					_, err := bus.Dispatch(ctx, "machine.power", map[string]any{
						"host":    n.ID,
						"action":  "macos-lowpower-off",
						"confirm": true,
					}, actor)
					if err != nil {
						steps = append(steps, PowerModeStep{
							Step: "macos-lowpower-off", Target: n.ID, Status: "error", Detail: err.Error(), DurationMs: time.Since(t0).Milliseconds(),
						})
					} else {
						steps = append(steps, PowerModeStep{
							Step: "macos-lowpower-off", Target: n.ID, Status: "ok", Detail: "lowpowermode=0 restored", DurationMs: time.Since(t0).Milliseconds(),
						})
					}
					continue
				}
				t0 := time.Now()
				if fleetOnline[strings.ToLower(n.ID)] {
					steps = append(steps, PowerModeStep{
						Step: "wol", Target: n.ID, Status: "skipped", Detail: "already online",
					})
					continue
				}
				macRaw := strings.TrimSpace(n.WolMAC)
				if macRaw == "" {
					macRaw = strings.TrimSpace(n.MAC)
				}
				hw, err := net.ParseMAC(macRaw)
				if err != nil || len(hw) != 6 {
					steps = append(steps, PowerModeStep{
						Step: "wol", Target: n.ID, Status: "error", Detail: "missing/invalid wolMac", DurationMs: time.Since(t0).Milliseconds(),
					})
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
					steps = append(steps, PowerModeStep{
						Step: "wol", Target: n.ID, Status: "error", Detail: sendErr.Error(), DurationMs: time.Since(t0).Milliseconds(),
					})
				} else {
					steps = append(steps, PowerModeStep{
						Step: "wol", Target: n.ID, Status: "ok", Detail: "3x WoL magic packet sent to " + strings.ToUpper(hw.String()), DurationMs: time.Since(t0).Milliseconds(),
					})
				}
			}
			if site.PowerProfiles != nil {
				for _, sc := range site.PowerProfiles.NASSpindown {
					t0 := time.Now()
					idleM := sc.FullIdleMinutes
					if idleM <= 0 {
						idleM = 30
					}
					_, err := bus.Dispatch(ctx, "nas.spindown", map[string]any{
						"host":        sc.Host,
						"action":      "full",
						"idleMinutes": idleM,
						"containers":  sc.LowPowerStopDockers,
						"timers":      sc.LowPowerPauseTimers,
					}, actor)
					if err != nil {
						steps = append(steps, PowerModeStep{
							Step: "nas.spindown", Target: sc.Host, Status: "error", Detail: err.Error(), DurationMs: time.Since(t0).Milliseconds(),
						})
					} else {
						steps = append(steps, PowerModeStep{
							Step: "nas.spindown", Target: sc.Host, Status: "ok",
							Detail:     fmt.Sprintf("resumed %d container(s), idle=%dm", len(sc.LowPowerStopDockers), idleM),
							DurationMs: time.Since(t0).Milliseconds(),
						})
					}
				}
			}
		}
	}

	st.LastRun = steps
	_ = globalPowerModeStore.save(dataDir, st)
	a.recordAudit("operation", "notice", "切换全网电源模式为 "+rawMode, map[string]string{
		"mode":  rawMode,
		"actor": actor,
	})
	if a.cache.refreshTelemCh != nil {
		select {
		case a.cache.refreshTelemCh <- struct{}{}:
		default:
		}
	}
	return buildPowerModePayload(ctx, a, false), nil
}

func (h servicesRoutes) handleV2PowerMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	refresh := r.URL.Query().Get("refresh") == "1" || strings.EqualFold(r.URL.Query().Get("refresh"), "true")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, buildPowerModePayload(r.Context(), h.a, refresh))
}

func (h servicesRoutes) handleV2PowerModeApply(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "insufficient scope: ops required")
		return
	}
	var req PowerModeApplyRequest
	if err := decodeJSONBody(w, r, &req, 4096); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON body")
		return
	}
	actorLabel := strings.TrimSpace(actor.Label)
	if actorLabel == "" {
		actorLabel = "console"
	}
	res, err := applyPowerMode(r.Context(), h.a, req, actorLabel)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}

func executeLowPowerSteps(
	ctx context.Context,
	site *config.SiteConfig,
	fleetOnline map[string]bool,
	bus *cp.ActionBus,
	actor string,
) []PowerModeStep {
	var steps []PowerModeStep
	var k3sNodes, otherSleep, macLow []config.FleetNodeConfig
	if site != nil {
		for _, cfg := range site.FleetNodes {
			switch strings.ToLower(strings.TrimSpace(cfg.SleepMethod)) {
			case "k3s-s5":
				k3sNodes = append(k3sNodes, cfg)
			case "win-s3", "linux-s5", "linux-s3":
				otherSleep = append(otherSleep, cfg)
			case "macos-lowpower":
				macLow = append(macLow, cfg)
			}
		}
	}
	slices.Reverse(k3sNodes)
	for _, n := range append(k3sNodes, otherSleep...) {
		t0 := time.Now()
		if !fleetOnline[strings.ToLower(n.ID)] {
			steps = append(steps, PowerModeStep{
				Step: "sleep:" + n.SleepMethod, Target: n.ID, Status: "skipped", Detail: "already offline/standby",
			})
			continue
		}
		_, err := bus.Dispatch(ctx, "machine.power", map[string]any{
			"host": n.ID, "action": strings.ToLower(strings.TrimSpace(n.SleepMethod)), "confirm": true,
		}, actor)
		if err != nil {
			steps = append(steps, PowerModeStep{
				Step: "sleep:" + n.SleepMethod, Target: n.ID, Status: "error", Detail: err.Error(), DurationMs: time.Since(t0).Milliseconds(),
			})
		} else {
			steps = append(steps, PowerModeStep{
				Step: "sleep:" + n.SleepMethod, Target: n.ID, Status: "ok", Detail: "scheduled graceful shutdown/sleep", DurationMs: time.Since(t0).Milliseconds(),
			})
		}
	}
	for _, n := range macLow {
		t0 := time.Now()
		_, err := bus.Dispatch(ctx, "machine.power", map[string]any{
			"host": n.ID, "action": "macos-lowpower-on", "confirm": true,
		}, actor)
		if err != nil {
			steps = append(steps, PowerModeStep{
				Step: "macos-lowpower-on", Target: n.ID, Status: "error", Detail: err.Error(), DurationMs: time.Since(t0).Milliseconds(),
			})
		} else {
			steps = append(steps, PowerModeStep{
				Step: "macos-lowpower-on", Target: n.ID, Status: "ok", Detail: "lowpowermode=1 enabled", DurationMs: time.Since(t0).Milliseconds(),
			})
		}
	}
	if site != nil && site.PowerProfiles != nil {
		for _, sc := range site.PowerProfiles.NASSpindown {
			t0 := time.Now()
			idleM := sc.LowPowerIdleMinutes
			if idleM <= 0 {
				idleM = 10
			}
			_, err := bus.Dispatch(ctx, "nas.spindown", map[string]any{
				"host": sc.Host, "action": "low-power", "idleMinutes": idleM,
				"containers": sc.LowPowerStopDockers, "timers": sc.LowPowerPauseTimers,
			}, actor)
			if err != nil {
				steps = append(steps, PowerModeStep{
					Step: "nas.spindown", Target: sc.Host, Status: "error", Detail: err.Error(), DurationMs: time.Since(t0).Milliseconds(),
				})
			} else {
				steps = append(steps, PowerModeStep{
					Step: "nas.spindown", Target: sc.Host, Status: "ok",
					Detail:     fmt.Sprintf("paused %d HDD container(s), idle=%dm, standby requested", len(sc.LowPowerStopDockers), idleM),
					DurationMs: time.Since(t0).Milliseconds(),
				})
			}
		}
	}
	return steps
}
