package main

import (
	"context"
	"net/http"
	"strings"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/registry"
)

func (h servicesRoutes) handleV2Incidents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	now := time.Now()
	live := h.a.buildLiveInsights()
	globalIncidentBus.SyncFromInsights(h.a.life.cfg.DataDir, live.Items, now)
	snap := globalIncidentBus.Snapshot(h.a.life.cfg.DataDir, r.URL.Query().Get("status"), now)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"ok":          true,
		"healthScore": live.HealthScore,
		"snapshot":    snap,
	})
}

func (h servicesRoutes) handleV2IncidentReport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req IncidentReportInput
	if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid incident report JSON")
		return
	}
	inc, created, err := globalIncidentBus.Report(h.a.life.cfg.DataDir, req, time.Now())
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	h.a.recordAudit("incident", "warn", "incident reported", map[string]string{
		"incidentId": inc.ID, "fingerprint": inc.Fingerprint, "node": inc.NodeID, "actor": actor.Label,
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "created": created, "incident": inc})
}

func (h servicesRoutes) handleV2IncidentClaim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req IncidentClaimInput
	if err := decodeJSONBody(w, r, &req, 8<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid incident claim JSON")
		return
	}
	if strings.TrimSpace(req.AgentID) == "" {
		req.AgentID = actor.Label
	}
	now := time.Now()
	live := h.a.buildLiveInsights()
	globalIncidentBus.SyncFromInsights(h.a.life.cfg.DataDir, live.Items, now)
	inc, claimed, reason, err := globalIncidentBus.Claim(h.a.life.cfg.DataDir, req, now)
	if err != nil {
		writeAPIError(w, http.StatusNotFound, httpx.CodeNotFound, err.Error())
		return
	}
	if claimed {
		h.a.recordAudit("incident", "info", "incident claimed", map[string]string{
			"incidentId": inc.ID, "agent": req.AgentID, "actor": actor.Label,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "claimed": claimed, "reason": reason, "incident": inc})
}

func (h servicesRoutes) handleV2IncidentUpdate(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req IncidentUpdateInput
	if err := decodeJSONBody(w, r, &req, 32<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid incident update JSON")
		return
	}
	inc, err := globalIncidentBus.Update(h.a.life.cfg.DataDir, req, time.Now())
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	h.a.recordAudit("incident", "info", "incident updated", map[string]string{
		"incidentId": inc.ID, "status": inc.Status, "escalatedAgent": inc.EscalatedAgent, "actor": actor.Label,
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "incident": inc})
}

func (h servicesRoutes) handleV2IncidentResolve(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req IncidentResolveInput
	if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid incident resolve JSON")
		return
	}
	now := time.Now()
	live := h.a.buildLiveInsights()
	inc, verified, reason, err := globalIncidentBus.Resolve(h.a.life.cfg.DataDir, req, live.Items, now)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	h.a.recordAudit("incident", "notice", "incident resolve attempted", map[string]string{
		"incidentId": inc.ID, "status": inc.Status, "reason": reason, "actor": actor.Label,
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "verified": verified, "reason": reason, "incident": inc})
}

// MCP Backend bridge methods

func (b aiBackend) IncidentsList(_ context.Context, statusFilter string) (any, error) {
	now := time.Now()
	live := b.a.buildLiveInsights()
	globalIncidentBus.SyncFromInsights(b.a.life.cfg.DataDir, live.Items, now)
	snap := globalIncidentBus.Snapshot(b.a.life.cfg.DataDir, statusFilter, now)
	return map[string]any{
		"ok":          true,
		"healthScore": live.HealthScore,
		"summary":     snap.Summary,
		"incidents":   snap.Incidents,
	}, nil
}

func (b aiBackend) IncidentReport(_ context.Context, req mcp.IncidentReportRequest, actor registry.Actor) (any, error) {
	inc, created, err := globalIncidentBus.Report(b.a.life.cfg.DataDir, IncidentReportInput{
		Fingerprint: req.Fingerprint,
		Severity:    req.Severity,
		Category:    req.Category,
		NodeID:      req.NodeID,
		Title:       req.Title,
		Summary:     req.Summary,
		Cause:       req.Cause,
	}, time.Now())
	if err != nil {
		return nil, err
	}
	b.a.recordAudit("incident", "warn", "MCP incident reported", map[string]string{
		"incidentId": inc.ID, "fingerprint": inc.Fingerprint, "actor": actor.Label,
	})
	return map[string]any{"ok": true, "created": created, "incident": inc}, nil
}

func (b aiBackend) IncidentClaim(_ context.Context, req mcp.IncidentClaimRequest, actor registry.Actor) (any, error) {
	agentID := strings.TrimSpace(req.AgentID)
	if agentID == "" {
		agentID = actor.Label
	}
	now := time.Now()
	live := b.a.buildLiveInsights()
	globalIncidentBus.SyncFromInsights(b.a.life.cfg.DataDir, live.Items, now)
	inc, claimed, reason, err := globalIncidentBus.Claim(b.a.life.cfg.DataDir, IncidentClaimInput{
		IncidentID: req.IncidentID,
		AgentID:    agentID,
	}, now)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "claimed": claimed, "reason": reason, "incident": inc}, nil
}

func (b aiBackend) IncidentUpdate(_ context.Context, req mcp.IncidentUpdateRequest, actor registry.Actor) (any, error) {
	inc, err := globalIncidentBus.Update(b.a.life.cfg.DataDir, IncidentUpdateInput{
		IncidentID:      req.IncidentID,
		Status:          req.Status,
		EvidenceSummary: req.EvidenceSummary,
		EscalatedAgent:  req.EscalatedAgent,
		EscalationMode:  req.EscalationMode,
		PlanSummary:     req.PlanSummary,
		SessionRef:      req.SessionRef,
		CooldownMinutes: req.CooldownMinutes,
	}, time.Now())
	if err != nil {
		return nil, err
	}
	b.a.recordAudit("incident", "info", "MCP incident updated", map[string]string{
		"incidentId": inc.ID, "status": inc.Status, "escalatedAgent": inc.EscalatedAgent, "actor": actor.Label,
	})
	return map[string]any{"ok": true, "incident": inc}, nil
}

func (b aiBackend) IncidentResolve(_ context.Context, req mcp.IncidentResolveRequest, actor registry.Actor) (any, error) {
	now := time.Now()
	live := b.a.buildLiveInsights()
	inc, verified, reason, err := globalIncidentBus.Resolve(b.a.life.cfg.DataDir, IncidentResolveInput{
		IncidentID: req.IncidentID,
		VerifyNote: req.VerifyNote,
		Dismiss:    req.Dismiss,
		Force:      req.Force,
	}, live.Items, now)
	if err != nil {
		return nil, err
	}
	b.a.recordAudit("incident", "notice", "MCP incident resolve", map[string]string{
		"incidentId": inc.ID, "status": inc.Status, "reason": reason, "actor": actor.Label,
	})
	return map[string]any{"ok": true, "verified": verified, "reason": reason, "incident": inc}, nil
}
