package main

import (
	"context"
	"net/http"
	"sort"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/registry"
)

func buildSwitchesStatusSnapshot(ctx context.Context, a *Agent) map[string]any {
	site := a.siteConfig()
	dataDir := a.life.cfg.DataDir
	list := collectAllMercurySwitches(ctx, site, dataDir)
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	return map[string]any{
		"ok":       true,
		"count":    len(list),
		"switches": list,
	}
}

func (h servicesRoutes) handleV2Switches(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	snap := buildSwitchesStatusSnapshot(r.Context(), h.a)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, snap)
}

func (h servicesRoutes) handleV2SwitchAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req MercurySwitchActionRequest
	if err := decodeJSONBody(w, r, &req, 8<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid switch action JSON")
		return
	}
	res, err := executeMercurySwitchAction(r.Context(), h.a.siteConfig(), h.a.life.cfg.DataDir, req)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	h.a.recordAudit("switch", "info", "Mercury switch HTTP CGI action executed", map[string]string{
		"switchId": req.SwitchID, "action": req.Action, "actor": actor.Label,
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}

func (b aiBackend) SwitchesStatus(ctx context.Context) (any, error) {
	return buildSwitchesStatusSnapshot(ctx, b.a), nil
}

func (b aiBackend) SwitchAction(ctx context.Context, req mcp.SwitchActionRequest, actor registry.Actor) (any, error) {
	res, err := executeMercurySwitchAction(ctx, b.a.siteConfig(), b.a.life.cfg.DataDir, MercurySwitchActionRequest{
		SwitchID:    req.SwitchID,
		Action:      req.Action,
		Port:        req.Port,
		Enabled:     req.Enabled,
		SpeedMode:   req.SpeedMode,
		FlowControl: req.FlowControl,
	})
	if err != nil {
		return nil, err
	}
	b.a.recordAudit("switch", "info", "MCP Mercury switch HTTP CGI action executed", map[string]string{
		"switchId": req.SwitchID, "action": req.Action, "actor": actor.Label,
	})
	return res, nil
}
