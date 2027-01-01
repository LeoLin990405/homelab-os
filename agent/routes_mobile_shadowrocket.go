package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/httpx"
)

func resolveDefaultMobilePhone(site *config.SiteConfig) (hostPort, name, nodeID string) {
	if site == nil {
		return "", "", ""
	}
	for _, fn := range site.FleetNodes {
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		osName := strings.ToLower(strings.TrimSpace(fn.OS))
		isIOS := osName == "ios" || strings.Contains(id, "iphone") || slices.ContainsFunc(fn.Tags, func(t string) bool {
			lt := strings.ToLower(strings.TrimSpace(t))
			return lt == "ios" || lt == "phone"
		})
		if !isIOS {
			continue
		}
		h := strings.TrimSpace(fn.Host)
		if h != "" && !strings.Contains(h, ":") {
			h = net.JoinHostPort(h, "8080")
		}
		return h, strings.TrimSpace(fn.Name), fn.ID
	}
	return "", "", ""
}

func writeSpokeDispatchError(w http.ResponseWriter, err error) {
	code := http.StatusBadGateway
	errCode := httpx.CodeInternalError
	switch {
	case errors.Is(err, cp.ErrInvalidArguments) || errors.Is(err, cp.ErrUnknownAction):
		code = http.StatusBadRequest
		errCode = httpx.CodeBadRequest
	case errors.Is(err, cp.ErrNoOnlineSpoke):
		code = http.StatusServiceUnavailable
		errCode = httpx.CodeBusy
	case errors.Is(err, cp.ErrActionTimedOut):
		code = http.StatusGatewayTimeout
		errCode = httpx.CodeUpstreamError
	}
	writeAPIError(w, code, errCode, err.Error())
}

func (h servicesRoutes) handleV2MobileShadowrocket(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	defaultHost, phoneName, phoneID := resolveDefaultMobilePhone(h.a.siteConfig())
	phoneHost := strings.TrimSpace(q.Get("phoneHost"))
	if phoneHost == "" {
		phoneHost = defaultHost
	}
	verify := q.Get("verify") == "1" || strings.EqualFold(q.Get("verify"), "true")
	args := map[string]any{"verify": verify}
	if phoneHost != "" {
		args["phoneHost"] = phoneHost
	}

	actor := actorFromRequest(r)
	rec, err := h.a.actionBus().Dispatch(r.Context(), "mobile.shadowrocket_status", args, actor.Label)
	if err != nil {
		writeSpokeDispatchError(w, err)
		return
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Result, &payload); err != nil {
		writeAPIError(w, http.StatusBadGateway, httpx.CodeUpstreamError, "invalid spoke shadowrocket payload")
		return
	}
	payload["phoneName"] = phoneName
	payload["phoneNodeId"] = phoneID
	payload["defaultPhoneHost"] = defaultHost
	payload["spokeId"] = rec.SpokeID
	payload["durationMs"] = rec.DurationMs
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, payload)
}

func (h servicesRoutes) handleV2MobileShadowrocketAction(w http.ResponseWriter, r *http.Request) {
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
		Op        string `json:"op"`
		PhoneHost string `json:"phoneHost"`
		Domain    string `json:"domain"`
		PushWifi  bool   `json:"pushWifi"`
	}
	if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
		writeDecodeJSONError(w, err, "invalid shadowrocket action JSON")
		return
	}
	defaultHost, phoneName, phoneID := resolveDefaultMobilePhone(h.a.siteConfig())
	phoneHost := strings.TrimSpace(req.PhoneHost)
	if phoneHost == "" {
		phoneHost = defaultHost
	}
	args := map[string]any{
		"op":       strings.TrimSpace(req.Op),
		"pushWifi": req.PushWifi,
	}
	if phoneHost != "" {
		args["phoneHost"] = phoneHost
	}
	if strings.TrimSpace(req.Domain) != "" {
		args["domain"] = strings.TrimSpace(req.Domain)
	}

	rec, err := h.a.actionBus().Dispatch(r.Context(), "mobile.shadowrocket_action", args, actor.Label)
	lvl := "notice"
	status := rec.Status
	if err != nil {
		lvl = "warn"
		if status == "" {
			status = "error"
		}
	}
	h.a.recordAudit("operation", lvl, "手机 Shadowrocket 分流操作", map[string]string{
		"op":     strings.TrimSpace(req.Op),
		"domain": strings.TrimSpace(req.Domain),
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
		writeAPIError(w, http.StatusBadGateway, httpx.CodeUpstreamError, "invalid spoke action payload")
		return
	}
	payload["phoneName"] = phoneName
	payload["phoneNodeId"] = phoneID
	payload["defaultPhoneHost"] = defaultHost
	payload["spokeId"] = rec.SpokeID
	payload["durationMs"] = rec.DurationMs
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, payload)
}
