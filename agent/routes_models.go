package main

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/workqueue"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/registry"
)

func buildModelsStatusSnapshot(a *Agent) ModelFleetSnapshot {
	now := time.Now()
	snap := globalModelMonitor.Snapshot(a.life.cfg.DataDir, now)
	pol := globalModelPolicy.Load(a.life.cfg.DataDir)
	snap.Policy = &pol
	snap.Routing = buildLiveRoutingSummary(snap, pol, now)
	snap.ConnectedClients, snap.RecentRoutes = globalModelRouteHistory.Snapshot(a.life.cfg.DataDir, now)
	return snap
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

func (h servicesRoutes) handleV2ModelsPolicy(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		pol := globalModelPolicy.Load(h.a.life.cfg.DataDir)
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"ok": true, "policy": pol})
	case http.MethodPost, http.MethodPut:
		actor := actorFromRequest(r)
		if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
			writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
			return
		}
		var next ModelRoutingPolicy
		if err := decodeJSONBody(w, r, &next, 128<<10); err != nil {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid model policy JSON")
			return
		}
		saved, err := globalModelPolicy.Save(h.a.life.cfg.DataDir, next)
		if err != nil {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
			return
		}
		h.a.recordAudit("local-model", "info", "updated model routing policy", map[string]string{
			"lanes": strconv.Itoa(len(saved.Lanes)),
			"actor": actor.Label,
		})
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, map[string]any{"ok": true, "policy": saved})
	default:
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
	}
}

func (h servicesRoutes) handleV2ModelsRoute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var req ModelRouteRequest
	if err := decodeJSONBody(w, r, &req, 32<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid model route request JSON")
		return
	}
	now := time.Now()
	fleet := globalModelMonitor.Snapshot(h.a.life.cfg.DataDir, now)
	pol := globalModelPolicy.Load(h.a.life.cfg.DataDir)
	dec := EvaluateModelRoute(req, fleet, pol, now)
	globalModelRouteHistory.Record(h.a.life.cfg.DataDir, "http", req.CallerApp, dec, now)
	selectedNode := ""
	if dec.Selected != nil {
		selectedNode = dec.Selected.NodeID
	}
	h.a.recordAudit("local-model", "info", "model route evaluated", map[string]string{
		"lane":     dec.Lane,
		"decision": dec.Decision,
		"nodeId":   selectedNode,
		"caller":   req.CallerApp,
	})
	wqLane := workqueue.LaneInteractive
	if dec.Lane == "decision" || dec.Lane == "voice_dictation" || dec.Lane == "omni_realtime" {
		wqLane = workqueue.LaneRealtime
	} else if dec.Lane == "light_background" {
		wqLane = workqueue.LaneBackground
	}
	emitWorkQueueEventBestEffort(r.Context(), h.a, workqueue.Event{
		Lane: wqLane, App: firstNonEmptyStr(req.CallerApp, "model-router"), Kind: "route.decision",
		NodeID: selectedNode, OK: dec.Selected != nil,
		Summary: fmt.Sprintf("模型分流 [%s] → %s (%s)", dec.Lane, firstNonEmptyStr(selectedNode, "fallback"), dec.Decision),
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, dec)
}

func (h servicesRoutes) handleV2ModelsAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req ModelActionRequest
	if err := decodeJSONBody(w, r, &req, 32<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid model action JSON")
		return
	}
	var (
		res ModelActionResult
		err error
	)
	switch req.Action {
	case "set_cooler_mode":
		res, err = ExecuteCoolerModelAction(r.Context(), h.a.actionBus(), req, actor.Label)
	case "set_cooler_policy":
		res, err = ExecuteCoolerPolicyAction(r.Context(), h.a.actionBus(), req, actor.Label)
	case "set_cooling_synergy":
		res, err = ExecuteCoolingSynergyAction(r.Context(), h.a.actionBus(), req, actor.Label)
	case "set_fan_mode":
		res, err = ExecuteInternalFanAction(r.Context(), h.a.actionBus(), req, actor.Label)
	case "set_display_sleep":
		res, err = ExecuteDisplaySleepAction(r.Context(), h.a.actionBus(), req, actor.Label)
	default:
		res, err = ExecuteModelAction(r.Context(), h.a.life.cfg.DataDir, req, "")
	}
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	h.a.recordAudit("local-model", "info", "model control action executed", map[string]string{
		"action": res.Action,
		"nodeId": res.NodeID,
		"laneId": res.LaneID,
		"model":  res.Model,
		"actor":  actor.Label,
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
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

func (b aiBackend) ModelsRoute(_ context.Context, req mcp.ModelRouteToolRequest) (any, error) {
	now := time.Now()
	fleet := globalModelMonitor.Snapshot(b.a.life.cfg.DataDir, now)
	pol := globalModelPolicy.Load(b.a.life.cfg.DataDir)
	dec := EvaluateModelRoute(ModelRouteRequest{
		Lane:               req.Lane,
		CallerApp:          req.CallerApp,
		EstimatedVRAMGB:    req.EstimatedVRAMGB,
		PreferNode:         req.PreferNode,
		AllowCloudFallback: req.AllowCloudFallback,
	}, fleet, pol, now)
	globalModelRouteHistory.Record(b.a.life.cfg.DataDir, "mcp", req.CallerApp, dec, now)
	return dec, nil
}

func (b aiBackend) ModelsPolicy(_ context.Context) (any, error) {
	return map[string]any{
		"ok":     true,
		"policy": globalModelPolicy.Load(b.a.life.cfg.DataDir),
	}, nil
}

func (b aiBackend) ModelsAction(ctx context.Context, req mcp.ModelActionToolRequest, actor registry.Actor) (any, error) {
	mreq := ModelActionRequest{
		Action: req.Action,
		NodeID: req.NodeID,
		Port:   req.Port,
		Model:  req.Model,
		LaneID: req.LaneID,
	}
	var (
		res ModelActionResult
		err error
	)
	switch mreq.Action {
	case "set_cooler_mode":
		res, err = ExecuteCoolerModelAction(ctx, b.a.actionBus(), mreq, actor.Label)
	case "set_cooler_policy":
		res, err = ExecuteCoolerPolicyAction(ctx, b.a.actionBus(), mreq, actor.Label)
	case "set_cooling_synergy":
		res, err = ExecuteCoolingSynergyAction(ctx, b.a.actionBus(), mreq, actor.Label)
	case "set_fan_mode":
		res, err = ExecuteInternalFanAction(ctx, b.a.actionBus(), mreq, actor.Label)
	case "set_display_sleep":
		res, err = ExecuteDisplaySleepAction(ctx, b.a.actionBus(), mreq, actor.Label)
	default:
		res, err = ExecuteModelAction(ctx, b.a.life.cfg.DataDir, mreq, "")
	}
	if err != nil {
		return nil, err
	}
	b.a.recordAudit("local-model", "info", "mcp model control action", map[string]string{
		"action": res.Action,
		"nodeId": res.NodeID,
		"laneId": res.LaneID,
		"model":  res.Model,
		"actor":  actor.Label,
	})
	return res, nil
}
