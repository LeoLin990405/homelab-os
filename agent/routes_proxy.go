package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"homelab-agent/internal/httpx"
	"io"
	"net/http"
	"net/url"
	"strings"
)

type proxyRoutes struct{ a *Agent }

func (h proxyRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/api/v1/mihomo/select", h.handleMihomoSelect)
	mux.HandleFunc("/api/v1/mihomo/mode", h.handleMihomoMode)
	mux.HandleFunc("/api/v1/mihomo/delay", h.handleMihomoDelay)
	mux.HandleFunc("/api/v1/mihomo/connections/close", h.handleMihomoConnectionsClose)
	mux.HandleFunc("/api/v1/mihomo/rules/update", h.handleMihomoRulesUpdate)
}

func (h proxyRoutes) handleMihomoSelect(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Group string `json:"group"`
		Name  string `json:"name"`
	}
	if err := decodeJSONBody(w, r, &body, 4096); err != nil {
		writeDecodeJSONError(w, err, "bad json")
		return
	}
	body.Group = strings.TrimSpace(body.Group)
	body.Name = strings.TrimSpace(body.Name)
	if body.Group == "" || body.Name == "" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "missing group or name")
		return
	}
	payload, _ := json.Marshal(map[string]string{"name": body.Name})
	ob := opsBridge{a}
	statusOK := false
	doPut := func() error {
		resp, err := ob.mihomoReqCtx(r.Context(), http.MethodPut, "/proxies/"+url.PathEscape(body.Group), bytes.NewReader(payload))
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			return fmt.Errorf("mihomo HTTP %d", resp.StatusCode)
		}
		statusOK = true
		return nil
	}
	var putErr error
	if a.sub.autopilot != nil {
		putErr = a.sub.autopilot.RunExternalSelect(body.Group, body.Name, doPut)
	} else {
		putErr = doPut()
	}
	if putErr != nil {
		a.recordAudit("operation", "warn", fmt.Sprintf("切换代理分组 %s 失败", body.Group), map[string]string{
			"group": body.Group, "node": body.Name, "error": putErr.Error(), "client": requestClientIP(r),
		})
		writeJSONStatus(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "切换代理分组失败"})
		return
	}
	a.recordAudit("operation", "notice", fmt.Sprintf("切换代理分组 %s -> %s", body.Group, body.Name), map[string]string{
		"group": body.Group, "node": body.Name, "client": requestClientIP(r),
	})
	ob.refreshMihomoMeta(true)
	a.publishTelemetryOnce()
	writeJSON(w, map[string]any{"ok": statusOK})
}

func (h proxyRoutes) handleMihomoMode(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSONBody(w, r, &body, 4096); err != nil {
		writeDecodeJSONError(w, err, "bad json")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	switch mode {
	case "rule", "global", "direct":
	case "":
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "missing mode")
		return
	default:
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid mode")
		return
	}
	if !a.confirmed(r, "proxy-mode", mode) {
		writeAPIError(w, http.StatusPreconditionRequired, httpx.CodeConfirmRequired, "需要二次确认")
		return
	}
	ob := opsBridge{a}
	payload, _ := json.Marshal(map[string]string{"mode": mode})
	resp, err := ob.mihomoReqCtx(r.Context(), http.MethodPatch, "/configs", bytes.NewReader(payload))
	if err != nil {
		a.recordAudit("operation", "warn", "切换代理模式失败: "+mode, map[string]string{"mode": mode, "error": err.Error(), "client": requestClientIP(r)})
		writeAPIError(w, http.StatusBadGateway, httpx.CodeUpstreamError, "切换代理模式失败")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		a.recordAudit("operation", "warn", "切换代理模式失败: "+mode, map[string]string{"mode": mode, "status": fmt.Sprintf("%d", resp.StatusCode), "client": requestClientIP(r)})
		writeAPIError(w, http.StatusBadGateway, httpx.CodeUpstreamError, "切换代理模式失败")
		return
	}
	a.recordAudit("operation", "notice", "切换代理模式为 "+mode, map[string]string{"mode": mode, "client": requestClientIP(r)})
	ob.refreshMihomoMeta(true)
	a.publishTelemetryOnce()
	writeJSON(w, map[string]any{"ok": true})
}

func (h proxyRoutes) handleMihomoDelay(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	group, ok := delayScope(io.LimitReader(r.Body, 4096))
	if !ok {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid delay scope")
		return
	}
	merged, failed := a.testDelays(r.Context(), group)
	if len(merged) == 0 {
		writeJSON(w, map[string]any{"ok": false, "delays": merged})
		return
	}
	// Immediately refresh cached Mihomo proxy latencies & pre-encoded telemetry before replying.
	(opsBridge{a}).refreshMihomoMeta(true)
	a.publishTelemetryOnce()
	writeJSON(w, map[string]any{"ok": failed == 0, "partial": failed > 0, "delays": merged})
}

func (h proxyRoutes) handleMihomoConnectionsClose(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var body struct {
		ID  string `json:"id"`
		All bool   `json:"all"`
	}
	if err := decodeJSONBody(w, r, &body, 4096); err != nil {
		writeDecodeJSONError(w, err, "bad json")
		return
	}
	if strings.HasPrefix(strings.TrimSpace(body.ID), "gw:") {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "网关直连流由内核管理，不支持通过 Mihomo 断开")
		return
	}
	if body.ID == "" && !body.All {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "specify id or all=true")
		return
	}
	path := "/connections"
	if body.ID != "" {
		path = "/connections/" + url.PathEscape(body.ID)
	}
	resp, err := (opsBridge{a}).mihomoReqCtx(r.Context(), http.MethodDelete, path, nil)
	if err != nil {
		writeAPIError(w, http.StatusBadGateway, httpx.CodeUpstreamError, "断开代理连接失败")
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		a.recordAudit("operation", "warn", "断开代理连接失败", map[string]string{
			"id": body.ID, "all": fmt.Sprintf("%t", body.All), "status": fmt.Sprintf("%d", resp.StatusCode), "client": requestClientIP(r),
		})
		writeAPIError(w, http.StatusBadGateway, httpx.CodeUpstreamError, "断开代理连接失败")
		return
	}
	a.recordAudit("operation", "info", "断开代理连接", map[string]string{
		"id": body.ID, "all": fmt.Sprintf("%t", body.All), "client": requestClientIP(r),
	})
	a.publishTelemetryOnce()
	writeJSON(w, map[string]any{"ok": true})
}

func (h proxyRoutes) handleMihomoRulesUpdate(w http.ResponseWriter, r *http.Request) {
	a := h.a
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	ob := opsBridge{a}
	provs, fetchErr := ob.fetchMihomoRuleProvidersWithErr()
	if fetchErr != nil {
		a.recordAudit("operation", "warn", "刷新代理规则集失败", map[string]string{"error": fetchErr.Error(), "client": requestClientIP(r)})
		writeJSONStatus(w, http.StatusBadGateway, map[string]any{
			"ok":      false,
			"error":   "获取代理规则集失败",
			"updated": 0,
			"total":   0,
		})
		return
	}
	updated := 0
	for _, p := range provs {
		resp, err := ob.mihomoReqCtx(r.Context(), http.MethodPut, "/providers/rules/"+url.PathEscape(p.Name), nil)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode < 400 {
				updated++
			}
		}
	}
	a.startWorker(func() {
		if rprovs, err := ob.fetchMihomoRuleProvidersWithErr(); err == nil {
			a.mihomo.mu.Lock()
			a.mihomo.ruleProvs = rprovs
			a.mihomo.mu.Unlock()
		}
	})
	allFailed := len(provs) > 0 && updated == 0
	a.recordAudit("operation", "notice", fmt.Sprintf("刷新代理规则集 %d/%d", updated, len(provs)), map[string]string{
		"updated": fmt.Sprintf("%d", updated), "total": fmt.Sprintf("%d", len(provs)), "client": requestClientIP(r),
	})
	if allFailed {
		writeJSONStatus(w, http.StatusBadGateway, map[string]any{"ok": false, "error": "刷新代理规则集失败", "updated": updated, "total": len(provs)})
		return
	}
	writeJSON(w, map[string]any{"ok": true, "updated": updated, "total": len(provs)})
}
