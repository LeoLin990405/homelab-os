package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"homelab-agent/internal/httpx"
)

const (
	fleetHistoryMaxPoints = 288 // 24h at 5-minute intervals
	fleetHistoryStepMs    = int64(5 * 60 * 1000)
)

type FleetHistorySample struct {
	At        int64    `json:"at"`
	Online    bool     `json:"online"`
	TempC     *float64 `json:"tempC,omitempty"`
	Load1     *float64 `json:"load1,omitempty"`
	MemPct    *float64 `json:"memPct,omitempty"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
}

func (a *Agent) fleetHistoryPath() string {
	if a == nil || strings.TrimSpace(a.life.cfg.DataDir) == "" {
		return ""
	}
	return filepath.Join(a.life.cfg.DataDir, "fleet-history.json")
}

func (a *Agent) loadFleetHistory() {
	p := a.fleetHistoryPath()
	if p == "" {
		return
	}
	raw, err := os.ReadFile(p)
	if err != nil || len(raw) == 0 || len(raw) > 2<<20 {
		return
	}
	var saved map[string][]FleetHistorySample
	if json.Unmarshal(raw, &saved) != nil {
		return
	}
	cutoff := time.Now().Add(-24 * time.Hour).UnixMilli()
	cleaned := make(map[string][]FleetHistorySample, len(saved))
	for id, list := range saved {
		var keep []FleetHistorySample
		for _, s := range list {
			if s.At >= cutoff {
				keep = append(keep, s)
			}
		}
		if len(keep) > fleetHistoryMaxPoints {
			keep = keep[len(keep)-fleetHistoryMaxPoints:]
		}
		if len(keep) > 0 {
			cleaned[id] = keep
		}
	}
	a.cache.mu.Lock()
	a.cache.fleetHistory = cleaned
	a.cache.mu.Unlock()
}

func (a *Agent) saveFleetHistorySnapshot(data map[string][]FleetHistorySample) {
	p := a.fleetHistoryPath()
	if p == "" || len(data) == 0 {
		return
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, p)
}

func (a *Agent) recordFleetHistoryAndNotify(nodes []FleetNodeTelemetry) {
	nowMs := time.Now().UnixMilli()
	type notifyEvent struct {
		kind, key, label, detail string
	}
	var events []notifyEvent
	var persistCopy map[string][]FleetHistorySample

	a.cache.mu.Lock()
	if a.cache.fleetHistory == nil {
		a.cache.fleetHistory = make(map[string][]FleetHistorySample, len(nodes))
	}
	if a.cache.fleetAlertState == nil {
		a.cache.fleetAlertState = make(map[string]bool, len(nodes))
	}
	enriched := enrichFleetNodesFromSpoke(nodes, a.cache.spoke.WithFreshness(time.Now()))
	dirty := false
	for _, fn := range enriched {
		tempVal := fn.TempC
		if tempVal == nil {
			tempVal = fn.MaxTempC
		}
		var memPct *float64
		if fn.MemUsedGB != nil && fn.MemTotalGB != nil && *fn.MemTotalGB > 0 {
			v := round1((*fn.MemUsedGB / *fn.MemTotalGB) * 100.0)
			if v > 100 {
				v = 100
			}
			memPct = &v
		}
		series := a.cache.fleetHistory[fn.ID]
		needSample := len(series) == 0 ||
			series[len(series)-1].Online != fn.Online ||
			nowMs-series[len(series)-1].At >= fleetHistoryStepMs
		if needSample {
			sample := FleetHistorySample{
				At:        nowMs,
				Online:    fn.Online,
				TempC:     tempVal,
				Load1:     fn.Load1,
				MemPct:    memPct,
				LatencyMs: fn.LatencyMs,
			}
			series = append(series, sample)
			if len(series) > fleetHistoryMaxPoints {
				series = series[len(series)-fleetHistoryMaxPoints:]
			}
			a.cache.fleetHistory[fn.ID] = series
			dirty = true
		}

		// Transition-based alert push for critical fleet events (respects on-demand standby).
		alerts := computeNodeAlerts(fn)
		hasCrit := false
		var critDetail string
		for _, al := range alerts {
			if al.Severity == "critical" {
				hasCrit = true
				critDetail = al.Detail
				break
			}
		}
		prevCrit := a.cache.fleetAlertState[fn.ID]
		if hasCrit != prevCrit {
			a.cache.fleetAlertState[fn.ID] = hasCrit
			if hasCrit {
				events = append(events, notifyEvent{
					kind: "device", key: "fleet-" + fn.ID,
					label: "节点告警", detail: fmt.Sprintf("%s (%s)", fn.Name, critDetail),
				})
			} else if prevCrit {
				events = append(events, notifyEvent{
					kind: "device", key: "fleet-" + fn.ID,
					label: "节点恢复", detail: fn.Name,
				})
			}
		}
	}
	if dirty {
		persistCopy = make(map[string][]FleetHistorySample, len(a.cache.fleetHistory))
		for k, s := range a.cache.fleetHistory {
			persistCopy[k] = append([]FleetHistorySample(nil), s...)
		}
	}
	a.cache.mu.Unlock()

	if persistCopy != nil {
		a.saveFleetHistorySnapshot(persistCopy)
	}
	if a.sub.notify != nil {
		for _, ev := range events {
			a.sub.notify.publish(ev.kind, ev.key, ev.label, ev.detail)
		}
	}
}

func (h servicesRoutes) handleV2FleetHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	nodeID := strings.TrimSpace(r.URL.Query().Get("nodeId"))
	h.a.cache.mu.RLock()
	out := make(map[string][]FleetHistorySample)
	if nodeID != "" {
		if s := h.a.cache.fleetHistory[nodeID]; len(s) > 0 {
			out[nodeID] = append([]FleetHistorySample(nil), s...)
		}
	} else {
		for k, s := range h.a.cache.fleetHistory {
			out[k] = append([]FleetHistorySample(nil), s...)
		}
	}
	h.a.cache.mu.RUnlock()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"windowHours": 24,
		"stepSec":     300,
		"nodes":       out,
	})
}
