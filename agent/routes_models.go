package main

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/httpx"
)

func buildModelsStatusSnapshot(a *Agent) ModelFleetSnapshot {
	return globalModelMonitor.Snapshot(a.life.cfg.DataDir, time.Now())
}

func (h servicesRoutes) handleV2Models(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	snap := buildModelsStatusSnapshot(h.a)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, snap)
}

func (h servicesRoutes) handleV2ModelsIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeSpoke) && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "spoke or ops scope required")
		return
	}
	var snap ModelNodeSnapshot
	if err := decodeJSONBody(w, r, &snap, 256<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid model telemetry JSON")
		return
	}
	res, err := globalModelMonitor.Ingest(h.a.life.cfg.DataDir, snap, time.Now())
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	if res.NewNode || res.ReportedIncidents > 0 || res.ResolvedIncidents > 0 {
		h.a.recordAudit("local-model", "info", "local model telemetry milestone", map[string]string{
			"nodeId":   snap.NodeID,
			"reported": strconv.Itoa(res.ReportedIncidents),
			"resolved": strconv.Itoa(res.ResolvedIncidents),
			"actor":    actor.Label,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}

func (b aiBackend) ModelsStatus(_ context.Context) (any, error) {
	return buildModelsStatusSnapshot(b.a), nil
}
