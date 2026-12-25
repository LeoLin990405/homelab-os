package main

import (
	"fmt"
	"net/http"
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
	LatencyMs *float64 `json:"latencyMs,omitempty"`
}

func (a *Agent) recordFleetHistoryAndNotify(nodes []FleetNodeTelemetry) {
	nowMs := time.Now().UnixMilli()
	type notifyEvent struct {
		kind, key, label, detail string
	}
	var events []notifyEvent

	a.cache.mu.Lock()
	if a.cache.fleetHistory == nil {
		a.cache.fleetHistory = make(map[string][]FleetHistorySample, len(nodes))
	}
	if a.cache.fleetAlertState == nil {
		a.cache.fleetAlertState = make(map[string]bool, len(nodes))
	}
	spokeThermal := make(map[string]*float64)
	if a.cache.spoke != nil {
		for _, th := range a.cache.spoke.Thermal {
			if th.CPUMaxC != nil {
				v := *th.CPUMaxC
				k := strings.ToLower(strings.TrimSpace(th.Host))
				spokeThermal[k] = &v
				if trimmed := strings.TrimSuffix(k, "-direct"); trimmed != k {
					spokeThermal[trimmed] = &v
				}
			}
		}
	}
	for _, fn := range nodes {
		hot := fn.MaxTempC
		if hot == nil {
			hot = fn.TempC
		}
		if hot == nil {
			hot = spokeThermal[strings.ToLower(fn.ID)]
		}
		series := a.cache.fleetHistory[fn.ID]
		needSample := len(series) == 0 ||
			series[len(series)-1].Online != fn.Online ||
			nowMs-series[len(series)-1].At >= fleetHistoryStepMs
		if needSample {
			sample := FleetHistorySample{
				At:        nowMs,
				Online:    fn.Online,
				TempC:     hot,
				LatencyMs: fn.LatencyMs,
			}
			series = append(series, sample)
			if len(series) > fleetHistoryMaxPoints {
				series = series[len(series)-fleetHistoryMaxPoints:]
			}
			a.cache.fleetHistory[fn.ID] = series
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
	a.cache.mu.Unlock()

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
