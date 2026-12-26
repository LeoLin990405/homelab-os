package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/auth"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/triage"
)

func (h servicesRoutes) handleV2AITriage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req struct {
		Host  string `json:"host"`
		Focus string `json:"focus"`
	}
	if r.ContentLength != 0 {
		if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
			writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid triage request JSON")
			return
		}
	}
	focus := strings.ToLower(strings.TrimSpace(req.Focus))
	if focus == "" {
		focus = "all"
	}
	if focus != "all" && focus != "memory" && focus != "storage" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "focus must be memory, storage, or all")
		return
	}
	host := strings.ToLower(strings.TrimSpace(req.Host))
	if host != "" && cp.IsBlockedHost(host) {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "host is blocked by Homelab isolation policy")
		return
	}

	insights := h.a.buildLiveInsights()
	if host == "" {
		host = pickDefaultTriageHost(insights, h.a.actionBus().Spokes())
	}
	if host == "" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "host is required when no online spoke is available")
		return
	}
	if cp.IsBlockedHost(host) {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "host is blocked by Homelab isolation policy")
		return
	}

	var memMap, storMap map[string]any
	var wg sync.WaitGroup
	bus := h.a.actionBus()
	if focus == "all" || focus == "memory" {
		wg.Add(1)
		go func() {
			defer recoverTask("triage.memory")
			defer wg.Done()
			if rec, err := bus.Dispatch(r.Context(), "machine.memory_inspect", map[string]any{"host": host}, actor.Label); err == nil && len(rec.Result) > 0 {
				var m map[string]any
				if json.Unmarshal(rec.Result, &m) == nil {
					memMap = m
				}
			}
		}()
	}
	if focus == "all" || focus == "storage" {
		wg.Add(1)
		go func() {
			defer recoverTask("triage.storage")
			defer wg.Done()
			if rec, err := bus.Dispatch(r.Context(), "machine.storage_inspect", map[string]any{"host": host}, actor.Label); err == nil && len(rec.Result) > 0 {
				var s map[string]any
				if json.Unmarshal(rec.Result, &s) == nil {
					storMap = s
				}
			}
		}()
	}
	wg.Wait()

	var hostInsights []triage.InsightContext
	for _, it := range insights.Items {
		if strings.EqualFold(it.NodeID, host) {
			hostInsights = append(hostInsights, triage.InsightContext{
				Severity: it.Severity, Category: it.Category, Title: it.Title, Summary: it.Summary,
			})
		}
	}

	res := triage.EvaluateRules(host, focus, memMap, storMap, hostInsights, time.Now())
	if site := h.a.siteConfig(); site != nil && site.AI != nil {
		res = triage.EnrichWithLLM(r.Context(), site.AI, res, nil)
	}
	h.a.recordAudit("controlplane", "info", "AI resource triage completed", map[string]string{
		"host": host, "focus": focus, "engine": res.Engine, "severity": res.Severity, "actor": actor.Label,
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}

func pickDefaultTriageHost(insights LiveInsightsResponse, spokes []cp.SpokeInfo) string {
	for _, it := range insights.Items {
		if id := strings.ToLower(strings.TrimSpace(it.NodeID)); id != "" && !cp.IsBlockedHost(id) {
			return id
		}
	}
	for _, sp := range spokes {
		if sp.Online && !cp.IsBlockedHost(sp.ID) {
			return strings.ToLower(strings.TrimSpace(sp.ID))
		}
	}
	return ""
}
