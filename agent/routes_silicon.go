package main

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"

	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
)

func resolveSiliconServiceHost(site *config.SiteConfig, idNeedle, defaultPort string) string {
	if site == nil {
		return ""
	}
	want := strings.ToLower(strings.TrimSpace(idNeedle))
	for _, fn := range site.FleetNodes {
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		if id == want || strings.Contains(id, want) {
			h := strings.TrimSpace(fn.Host)
			if h == "" {
				continue
			}
			if !strings.Contains(h, ":") {
				h = net.JoinHostPort(h, defaultPort)
			}
			return h
		}
	}
	return ""
}

func (h servicesRoutes) handleV2Silicon(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	verify := q.Get("verify") == "1" || strings.EqualFold(q.Get("verify"), "true")
	site := h.a.siteConfig()
	args := map[string]any{"verify": verify}
	if nuc := resolveSiliconServiceHost(site, "nucbox", "18110"); nuc != "" {
		args["nucboxHost"] = nuc
	}
	if m4a := resolveSiliconServiceHost(site, "m4a", "18090"); m4a != "" {
		args["m4aHost"] = m4a
	}
	actor := actorFromRequest(r)
	rec, err := h.a.actionBus().Dispatch(r.Context(), "silicon.status", args, actor.Label)
	if err != nil {
		writeSpokeDispatchError(w, err)
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Result, &payload); err != nil {
		writeAPIError(w, http.StatusBadGateway, httpx.CodeUpstreamError, "invalid spoke silicon payload")
		return
	}
	payload["spokeId"] = rec.SpokeID
	payload["durationMs"] = rec.DurationMs
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, payload)
}

func (h servicesRoutes) handleV2SiliconMediaSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
		writeDecodeJSONError(w, err, "invalid media search JSON")
		return
	}
	args := map[string]any{"query": strings.TrimSpace(req.Query)}
	if req.Limit > 0 {
		args["limit"] = req.Limit
	}
	actor := actorFromRequest(r)
	rec, err := h.a.actionBus().Dispatch(r.Context(), "silicon.media_search", args, actor.Label)
	lvl := "info"
	status := rec.Status
	if err != nil {
		lvl = "warn"
		if status == "" {
			status = "error"
		}
	}
	h.a.recordAudit("local-model", lvl, "多模态素材语义检索", map[string]string{
		"query":  strings.TrimSpace(req.Query),
		"actor":  actor.Label,
		"status": status,
		"client": requestClientIP(r),
	})
	if err != nil {
		writeSpokeDispatchError(w, err)
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Result, &payload); err != nil {
		writeAPIError(w, http.StatusBadGateway, httpx.CodeUpstreamError, "invalid media search payload")
		return
	}
	payload["durationMs"] = rec.DurationMs
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, payload)
}
