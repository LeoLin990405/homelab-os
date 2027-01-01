package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/registry"
)

type fakeBackend struct {
	enabled  bool
	upserts  int
	services []registry.ResolvedService
}

func (f *fakeBackend) MCPEnabled(time.Time) bool { return f.enabled }
func (f *fakeBackend) Overview(context.Context) OverviewSummary {
	return OverviewSummary{Host: "HomeLab Gateway", WANOnline: true, OnlineDevices: 3, TotalDevices: 5}
}
func (f *fakeBackend) ListDevices(context.Context, DeviceListRequest, registry.Actor) DeviceListResult {
	return DeviceListResult{Total: 1, Limit: 30, Devices: []DeviceSummary{{MAC: "02:00:00:00:01:11", IP: "192.0.2.50", Name: "Lab Host", Online: true}}}
}
func (f *fakeBackend) GetDevice(_ context.Context, req DeviceGetRequest, _ registry.Actor) (DeviceDetailResult, error) {
	svcs := f.services
	if svcs == nil {
		svcs = []registry.ResolvedService{}
	}
	return DeviceDetailResult{
		Kind:          registry.HostKindDevice,
		Device:        &DeviceSummary{MAC: req.MAC, IP: "192.0.2.50", Name: "Lab Host", ServiceCount: len(svcs)},
		ServicesTotal: len(svcs),
		Services:      svcs,
	}, nil
}
func (f *fakeBackend) ListServices(context.Context, registry.ListFilter, registry.Actor) ([]registry.ResolvedService, error) {
	if f.services != nil {
		return f.services, nil
	}
	return []registry.ResolvedService{}, nil
}
func (f *fakeBackend) UpsertService(_ context.Context, in registry.UpsertInput, actor registry.Actor) (registry.ResolvedService, string, error) {
	f.upserts++
	return registry.ResolvedService{
		RegisteredService: registry.RegisteredService{
			ID: "svc_1", Host: registry.HostRef{Kind: registry.HostKindDevice, MAC: "02:00:00:00:01:11"},
			IP: in.IP, Port: in.Port, Proto: in.Proto, Name: in.Name, Source: registry.SourceAgent, UpdatedBy: actor.Label, Revision: 1,
		},
	}, registry.OutcomeCreated, nil
}
func (f *fakeBackend) FleetStatus(_ context.Context, _ FleetStatusRequest) FleetStatusResult {
	ms := 1.2
	return FleetStatusResult{
		Total:  1,
		Online: 1,
		Alerts: []FleetAlert{},
		Nodes:  []FleetNodeSummary{{ID: "nas", Name: "NAS", Host: "192.0.2.20", Online: true, LatencyMs: &ms}},
	}
}
func (f *fakeBackend) FleetNode(_ context.Context, req FleetNodeRequest, _ registry.Actor) (FleetNodeDetailResult, error) {
	return FleetNodeDetailResult{
		Node:     FleetNodeSummary{ID: req.ID, Name: "NAS", Host: "192.0.2.20", Online: true},
		Services: []registry.ResolvedService{},
	}, nil
}
func (f *fakeBackend) FleetAlerts(context.Context) FleetAlertsResult {
	return FleetAlertsResult{TotalNodes: 1, OnlineNodes: 1, Alerts: []FleetAlert{}}
}
func (f *fakeBackend) ProxyStatus(context.Context) ProxyStatusResult {
	return ProxyStatusResult{Online: true, Version: "sing-box 1.12", Mode: "rule", Groups: []ProxyGroupSummary{{Name: "auto", Type: "URLTest", Now: "HK-1"}}}
}
func (f *fakeBackend) GatewayServices(context.Context) GatewayServicesResult {
	return GatewayServicesResult{Host: "HomeLab Gateway", WANProto: "dhcp", TailscaleOnline: true}
}
func (f *fakeBackend) SelectProxy(_ context.Context, group, node string, _ registry.Actor) (ProxySelectResult, error) {
	return ProxySelectResult{OK: true, Group: group, Node: node}, nil
}
func (f *fakeBackend) WakeDevice(_ context.Context, req WakeDeviceRequest, _ registry.Actor) (WakeDeviceResult, error) {
	mac := req.MAC
	if mac == "" {
		mac = "02:00:00:00:01:11"
	}
	return WakeDeviceResult{OK: true, MAC: mac, Target: req.NodeID}, nil
}
func (f *fakeBackend) EgressAudit(_ context.Context, _ bool) EgressAuditResult {
	return EgressAuditResult{CheckedAt: 1, Lanes: []EgressLaneResult{{ID: "proxy", Online: true, Grade: "C"}}}
}
func (f *fakeBackend) ComputeCapacity(_ context.Context, req ComputeCapacityRequest) (any, error) {
	return map[string]any{"ok": true, "os": req.OS, "minMemGb": req.MinMemGB, "summary": map[string]int{"idle": 2}, "nodes": []any{}}, nil
}
func (f *fakeBackend) JobsList(_ context.Context) (any, error) {
	return map[string]any{"ok": true, "jobs": []any{}}, nil
}
func (f *fakeBackend) JobsGet(_ context.Context, jobID string) (any, error) {
	return map[string]any{"ok": true, "job": map[string]any{"id": jobID, "status": "ok"}}, nil
}
func (f *fakeBackend) JobsRun(_ context.Context, req JobsRunRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "job": map[string]any{"id": "job_test1", "host": req.Host, "cmd": req.Cmd, "status": "running"}}, nil
}
func (f *fakeBackend) JobsCancel(_ context.Context, jobID string, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "job": map[string]any{"id": jobID, "status": "cancelled"}}, nil
}
func (f *fakeBackend) TaskQueue(_ context.Context) (any, error) {
	return map[string]any{"ok": true, "scheduler": map[string]any{"totalSlots": 6, "freeSlots": 6, "queuedCount": 0}}, nil
}
func (f *fakeBackend) TaskSubmit(_ context.Context, req TaskSubmitRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "task": map[string]any{"id": "tsk_test1", "title": req.Title, "status": "claimed"}}, nil
}
func (f *fakeBackend) TaskClaim(_ context.Context, req TaskClaimRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "claimed": true, "task": map[string]any{"id": "tsk_test1", "claimedBy": req.AgentID}}, nil
}
func (f *fakeBackend) TaskHeartbeat(_ context.Context, req TaskHeartbeatRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "task": map[string]any{"id": req.TaskID, "status": "running"}}, nil
}
func (f *fakeBackend) TaskComplete(_ context.Context, req TaskCompleteRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "task": map[string]any{"id": req.TaskID, "status": req.Status}}, nil
}
func (f *fakeBackend) TopologyHome(_ context.Context) (any, error) {
	return map[string]any{"ok": true, "summary": map[string]int{"routers": 2}, "tree": map[string]any{"id": "internet", "kind": "internet"}}, nil
}
func (f *fakeBackend) UpdatesStatus(_ context.Context, refresh bool) (any, error) {
	return map[string]any{"ok": true, "cached": !refresh, "summary": map[string]int{"totalHosts": 2, "upgradableHosts": 1}, "hosts": []any{}}, nil
}
func (f *fakeBackend) MachineUpgrade(_ context.Context, req MachineUpgradeRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "jobs": []any{map[string]any{"id": "job_upg1", "host": req.Host, "label": "upgrade:" + req.Host, "status": "running"}}, "skipped": []any{}}, nil
}
func (f *fakeBackend) EnergyStatus(_ context.Context, refresh bool) (any, error) {
	return map[string]any{"configured": true, "online": true, "bridgeState": "online", "refresh": refresh, "summary": map[string]any{"totalPowerW": 420.5}, "plugs": []any{}, "history": []any{}}, nil
}
func (f *fakeBackend) PowerModeStatus(_ context.Context, refresh bool) (any, error) {
	return map[string]any{"ok": true, "mode": "full", "refresh": refresh, "elasticTotal": 4, "hddTotal": 9}, nil
}
func (f *fakeBackend) PowerModeSwitch(_ context.Context, mode string, confirm bool, _ registry.Actor) (any, error) {
	if !confirm {
		return nil, fmt.Errorf("confirm=true required")
	}
	return map[string]any{"ok": true, "mode": mode}, nil
}
func (f *fakeBackend) IncidentsList(_ context.Context, statusFilter string) (any, error) {
	return map[string]any{"ok": true, "statusFilter": statusFilter, "incidents": []any{}}, nil
}
func (f *fakeBackend) IncidentReport(_ context.Context, req IncidentReportRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "created": true, "incident": map[string]any{"id": "inc_1", "title": req.Title}}, nil
}
func (f *fakeBackend) IncidentClaim(_ context.Context, req IncidentClaimRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "claimed": true, "incident": map[string]any{"id": req.IncidentID, "status": "triaging"}}, nil
}
func (f *fakeBackend) IncidentUpdate(_ context.Context, req IncidentUpdateRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "incident": map[string]any{"id": req.IncidentID, "status": req.Status}}, nil
}
func (f *fakeBackend) IncidentResolve(_ context.Context, req IncidentResolveRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "verified": true, "incident": map[string]any{"id": req.IncidentID, "status": "resolved"}}, nil
}
func (f *fakeBackend) APsStatus(_ context.Context) (any, error) {
	return map[string]any{"ok": true, "count": 0, "aps": []any{}}, nil
}
func (f *fakeBackend) APAction(_ context.Context, req APActionRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "apId": req.APID, "action": req.Action}, nil
}
func (f *fakeBackend) SwitchesStatus(_ context.Context) (any, error) {
	return map[string]any{"ok": true, "count": 0, "switches": []any{}}, nil
}
func (f *fakeBackend) SwitchAction(_ context.Context, req SwitchActionRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "switchId": req.SwitchID, "action": req.Action}, nil
}
func (f *fakeBackend) ModelsStatus(_ context.Context) (any, error) {
	return map[string]any{"ok": true, "nodes": []any{}}, nil
}
func (f *fakeBackend) ModelsRoute(_ context.Context, req ModelRouteToolRequest) (any, error) {
	return map[string]any{"ok": true, "lane": req.Lane, "decision": "local_direct"}, nil
}
func (f *fakeBackend) ModelsPolicy(_ context.Context) (any, error) {
	return map[string]any{"ok": true, "policy": map[string]any{"version": 1}}, nil
}
func (f *fakeBackend) ModelsAction(_ context.Context, req ModelActionToolRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "action": req.Action}, nil
}
func (f *fakeBackend) AIAssetsStatus(_ context.Context) (any, error) {
	return map[string]any{"ok": true, "nodes": []any{}, "mcpCatalog": []any{}, "skillCatalog": []any{}}, nil
}
func (f *fakeBackend) AIAssetsAction(_ context.Context, req AIAssetsActionRequest, _ registry.Actor) (any, error) {
	return map[string]any{"ok": true, "action": req.Action, "name": req.Name}, nil
}
func (f *fakeBackend) AIAssetsRecall(_ context.Context, req AIAssetsRecallRequest) (any, error) {
	return map[string]any{"ok": true, "query": req.Query, "hits": []any{}}, nil
}
func (f *fakeBackend) DispatchAction(_ context.Context, action string, args map[string]any, _ registry.Actor) (json.RawMessage, error) {
	raw, _ := json.Marshal(map[string]any{"ok": true, "action": action, "args": args})
	return raw, nil
}

func callMCP(srv *Server, tok *auth.TokenInfo, method string, headers map[string]string, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "/mcp", bytes.NewBufferString(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if tok != nil {
		req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{
			Authenticated: true, AuthEnabled: true, Method: "token", Label: tok.Name, Token: tok,
		}))
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	return rec
}

func TestMCPDualGenerationProtocolAndAudit(t *testing.T) {
	var audits []AuditEvent
	fb := &fakeBackend{enabled: true}
	srv := &Server{
		Version: "1.0.0",
		Backend: fb,
		Audit:   func(ev AuditEvent) { audits = append(audits, ev) },
	}
	readTok := &auth.TokenInfo{ID: "tok_read", Name: "Reader", Scopes: []string{auth.ScopeRead}}
	writeTok := &auth.TokenInfo{ID: "tok_write", Name: "SyncAgent", Scopes: []string{auth.ScopeRead, auth.ScopeRegistryWrite}}

	// 1. Disabled MCP returns 404.
	fb.enabled = false
	rec := callMCP(srv, readTok, http.MethodPost, nil, `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("disabled MCP want 404, got %d", rec.Code)
	}
	fb.enabled = true

	// 2. GET and DELETE return 405 with Allow: POST.
	for _, m := range []string{http.MethodGet, http.MethodDelete} {
		rec = callMCP(srv, readTok, m, nil, "")
		if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != http.MethodPost {
			t.Fatalf("%s /mcp want 405 Allow: POST, got %d allow=%q", m, rec.Code, rec.Header().Get("Allow"))
		}
	}

	const modernMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

	// 3. 2026-07-28 server/discover, tools/list, tools/call all include resultType="complete".
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"Accept":               "application/json, text/event-stream",
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "server/discover",
	}, `{"jsonrpc":"2.0","id":"d1","method":"server/discover","params":{`+modernMeta+`}}`)
	if rec.Code != http.StatusOK || rec.Header().Get("MCP-Protocol-Version") != ModernProtocolVersion {
		t.Fatalf("server/discover failed: %d %s", rec.Code, rec.Body.String())
	}

	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/list",
	}, `{"jsonrpc":"2.0","id":"l1","method":"tools/list","params":{`+modernMeta+`}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("modern tools/list want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var modernList struct {
		Result struct {
			ResultType string `json:"resultType"`
			CacheScope string `json:"cacheScope"`
			Tools      []any  `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &modernList); err != nil || modernList.Result.ResultType != "complete" || modernList.Result.CacheScope != "private" {
		t.Fatalf("modern tools/list missing resultType/cacheScope: %s", rec.Body.String())
	}

	// Percent-encoded and official Base64 sentinel Mcp-Name must both decode before comparison.
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "homelab%5Foverview",
	}, `{"jsonrpc":"2.0","id":"c1","method":"tools/call","params":{`+modernMeta+`,"name":"homelab_overview","arguments":{}}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("modern tools/call with percent-encoded Mcp-Name want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	b64Overview := "=?base64?" + base64.StdEncoding.EncodeToString([]byte("homelab_overview")) + "?="
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             b64Overview,
	}, `{"jsonrpc":"2.0","id":"c1b","method":"tools/call","params":{`+modernMeta+`,"name":"homelab_overview","arguments":{}}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("modern tools/call with Base64 sentinel Mcp-Name want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var modernCall struct {
		Result struct {
			ResultType string `json:"resultType"`
			Content    []any  `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &modernCall); err != nil || modernCall.Result.ResultType != "complete" {
		t.Fatalf("modern tools/call missing resultType: %s", rec.Body.String())
	}

	// 4. 2026-07-28 missing required routing headers or malformed/mismatched Base64/percent Mcp-Name returns 400 + -32020.
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
	}, `{"jsonrpc":"2.0","id":"m0","method":"tools/list","params":{`+modernMeta+`}}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing Mcp-Method on 2026-07-28 want 400, got %d", rec.Code)
	}
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/call",
	}, `{"jsonrpc":"2.0","id":"m2","method":"tools/call","params":{`+modernMeta+`,"name":"homelab_overview","arguments":{}}}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("missing Mcp-Name on 2026-07-28 tools/call want 400, got %d", rec.Code)
	}
	var errResp rpcResponse
	for _, badName := range []string{
		"bad%ZZ",
		"=?base64?truncated",
		"=?base64?!!!?=",
		"=?base64?/w==?=",
		"=?base64?" + base64.StdEncoding.EncodeToString([]byte("other_tool")) + "?=",
	} {
		rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
			"MCP-Protocol-Version": ModernProtocolVersion,
			"Mcp-Method":           "tools/call",
			"Mcp-Name":             badName,
		}, `{"jsonrpc":"2.0","id":"m3","method":"tools/call","params":{`+modernMeta+`,"name":"homelab_overview","arguments":{}}}`)
		errResp = rpcResponse{}
		if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &errResp) != nil || errResp.Error == nil || errResp.Error.Code != errCodeHeaderMatch {
			t.Fatalf("bad Mcp-Name %q want 400 -32020, got %d %s", badName, rec.Code, rec.Body.String())
		}
	}

	// 4b. 2026-07-28 missing _meta.clientCapabilities or _meta.protocolVersion returns 400 + -32602.
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/list",
	}, `{"jsonrpc":"2.0","id":"meta1","method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28"}}}`)
	errResp = rpcResponse{}
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &errResp) != nil || errResp.Error == nil || errResp.Error.Code != errCodeInvalidArg {
		t.Fatalf("missing _meta.clientCapabilities want 400 -32602, got %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/list",
	}, `{"jsonrpc":"2.0","id":"meta2","method":"tools/list","params":{"_meta":{"io.modelcontextprotocol/clientCapabilities":{}}}}`)
	errResp = rpcResponse{}
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &errResp) != nil || errResp.Error == nil || errResp.Error.Code != errCodeInvalidArg {
		t.Fatalf("missing _meta.protocolVersion want 400 -32602, got %d %s", rec.Code, rec.Body.String())
	}

	// 5. 2026-07-28 unknown/removed method returns HTTP 404 + -32601.
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "unknown/method",
	}, `{"jsonrpc":"2.0","id":"u1","method":"unknown/method","params":{`+modernMeta+`}}`)
	errResp = rpcResponse{}
	if rec.Code != http.StatusNotFound || json.Unmarshal(rec.Body.Bytes(), &errResp) != nil || errResp.Error == nil || errResp.Error.Code != errCodeMethodNF {
		t.Fatalf("modern unknown method want 404 -32601, got %d %s", rec.Code, rec.Body.String())
	}

	// 6. Header mismatch returns 400 + -32020.
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/list",
	}, `{"jsonrpc":"2.0","id":"m1","method":"ping","params":{`+modernMeta+`}}`)
	errResp = rpcResponse{}
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &errResp) != nil || errResp.Error == nil || errResp.Error.Code != errCodeHeaderMatch {
		t.Fatalf("want 400 -32020 HeaderMismatch, got %d %s", rec.Code, rec.Body.String())
	}

	// 7. Unsupported protocol version returns 400 + -32022 with data.supported and data.requested.
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": "2099-01-01",
	}, `{"jsonrpc":"2.0","id":"v1","method":"ping"}`)
	var badVerResp struct {
		Error struct {
			Code int `json:"code"`
			Data struct {
				Supported []string `json:"supported"`
				Requested string   `json:"requested"`
			} `json:"data"`
		} `json:"error"`
	}
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &badVerResp) != nil ||
		badVerResp.Error.Code != errCodeBadVersion || badVerResp.Error.Data.Requested != "2099-01-01" || len(badVerResp.Error.Data.Supported) == 0 {
		t.Fatalf("want 400 -32022 with supported & requested, got %d %s", rec.Code, rec.Body.String())
	}

	// 8. 2025-11-25 initialize + notifications/initialized -> 202 Accepted + ping + legacy unknown method HTTP 200.
	rec = callMCP(srv, readTok, http.MethodPost, nil, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}`)
	if rec.Code != http.StatusOK || rec.Header().Get("MCP-Protocol-Version") != "2025-11-25" {
		t.Fatalf("initialize failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{"MCP-Protocol-Version": "2025-11-25"}, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatalf("notification want 202 empty, got %d body=%q", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{"MCP-Protocol-Version": "2025-11-25"}, `{"jsonrpc":"2.0","id":9,"method":"ping"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy ping want 200, got %d", rec.Code)
	}
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{"MCP-Protocol-Version": "2025-11-25"}, `{"jsonrpc":"2.0","id":10,"method":"unknown/legacy"}`)
	errResp = rpcResponse{}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &errResp) != nil || errResp.Error == nil || errResp.Error.Code != errCodeMethodNF {
		t.Fatalf("legacy unknown method want 200 -32601, got %d %s", rec.Code, rec.Body.String())
	}

	// 9. Read-only token does not see upsert in tools/list and is denied on direct tools/call (with resultType on 2026-07-28).
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{"MCP-Protocol-Version": "2025-11-25"}, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte("homelab_upsert_service")) || bytes.Contains(rec.Body.Bytes(), []byte(`"resultType"`)) {
		t.Fatalf("legacy read-only tools/list invalid: %s", rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "homelab_upsert_service",
	}, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{`+modernMeta+`,"name":"homelab_upsert_service","arguments":{"ip":"192.0.2.50","port":8080,"proto":"http","name":"Demo"}}}`)
	if rec.Code != http.StatusOK || fb.upserts != 0 || !bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) || !bytes.Contains(rec.Body.Bytes(), []byte(`"resultType":"complete"`)) {
		t.Fatalf("read-only token should be denied write with resultType: %s", rec.Body.String())
	}

	// 10. Write token executes upsert and emits business audit event.
	rec = callMCP(srv, writeTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "homelab_upsert_service",
	}, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{`+modernMeta+`,"name":"homelab_upsert_service","arguments":{"ip":"192.0.2.50","port":8080,"proto":"http","name":"Demo"}}}`)
	if rec.Code != http.StatusOK || fb.upserts != 1 {
		t.Fatalf("write upsert failed: %d upserts=%d %s", rec.Code, fb.upserts, rec.Body.String())
	}
	if len(audits) < 2 || audits[len(audits)-1].TokenID != "tok_write" || audits[len(audits)-1].ServiceID != "svc_1" || audits[len(audits)-1].Result != registry.OutcomeCreated {
		t.Fatalf("expected structured business audit, got %+v", audits)
	}
}

func TestMCPListServicesFullCapacityPagination(t *testing.T) {
	// Populate a real registry.Store with 256 max-length Unicode + JSON-escaped records, reload it,
	// and paginate through all 256 via MCP with limit=50 while staying strictly under MaxResponseBytes.
	dir := t.TempDir()
	store := registry.NewStore(dir)
	ipToMAC := make(map[string]string, 8)
	macToIP := make(map[string]string, 8)
	for h := 0; h < 8; h++ {
		mac := fmt.Sprintf("02:00:00:00:02:%02X", h+1)
		ip := fmt.Sprintf("192.0.2.%d", 10+h)
		ipToMAC[ip] = mac
		macToIP[mac] = ip
	}
	hc := registry.HostContext{
		GatewayIP:   "192.0.2.1",
		GatewayName: "Lab Gateway",
		IsLANHostIP: func(ip net.IP) bool { return ip != nil && strings.HasPrefix(ip.String(), "192.0.2.") },
		LookupMACByIP: func(ip string) (string, bool) {
			return ipToMAC[ip], false
		},
		LookupIPByMAC: func(mac string) string { return macToIP[mac] },
		LookupNameByMAC: func(mac string) string {
			return strings.Repeat("<", 40) + "-" + mac[len(mac)-2:]
		},
	}
	admin := registry.Actor{IsAdmin: true, Label: strings.Repeat("<", 48)}
	now := time.Unix(1700000000, 0)

	nameBase := strings.Repeat("<", registry.MaxNameLen-6)
	noteBase := strings.Repeat("<", registry.MaxNoteLen-4)
	pathBase := "/" + strings.Repeat("&", registry.MaxPathLen-5)
	for h := 0; h < 8; h++ {
		mac := fmt.Sprintf("02:00:00:00:02:%02X", h+1)
		ip := fmt.Sprintf("192.0.2.%d", 10+h)
		for p := 0; p < registry.MaxServicesPerHost; p++ {
			if _, _, err := store.Upsert(registry.UpsertInput{
				ExternalKey: fmt.Sprintf("app:%02d-%02d:%s", h, p, strings.Repeat("x", registry.MaxExternalKeyLen-10)),
				MAC:         mac,
				IP:          ip,
				Port:        8000 + p,
				Proto:       "https",
				Path:        fmt.Sprintf("%s/%02d", pathBase, p),
				Name:        fmt.Sprintf("%s-%02d-%02d", nameBase, h, p),
				Note:        fmt.Sprintf("%s-%02d", noteBase, p),
			}, admin, hc, now); err != nil {
				t.Fatalf("seed h=%d p=%d failed: %v", h, p, err)
			}
		}
	}

	reloaded := registry.NewStore(dir)
	all, corrupt, err := reloaded.List(registry.ListFilter{}, admin, hc)
	if err != nil || corrupt || len(all) != registry.MaxServicesTotal {
		t.Fatalf("reloaded store invalid: len=%d corrupt=%v err=%v", len(all), corrupt, err)
	}

	srv := &Server{Version: "1.0.0", Backend: &fakeBackend{enabled: true, services: all}}
	tok := &auth.TokenInfo{ID: "tok_read", Name: "Reader", Scopes: []string{auth.ScopeRead}}

	const modernMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
	seenIDs := make(map[string]bool, registry.MaxServicesTotal)
	offset := 0
	pages := 0
	trimmed := false
	for {
		pages++
		if pages > registry.MaxServicesTotal {
			t.Fatalf("pagination did not terminate")
		}
		body := fmt.Sprintf(`{"jsonrpc":"2.0","id":"p%d","method":"tools/call","params":{%s,"name":"homelab_list_services","arguments":{"limit":50,"offset":%d}}}`, offset, modernMeta, offset)
		rec := callMCP(srv, tok, http.MethodPost, map[string]string{
			"MCP-Protocol-Version": ModernProtocolVersion,
			"Mcp-Method":           "tools/call",
			"Mcp-Name":             "homelab_list_services",
		}, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("page offset=%d failed: %d %s", offset, rec.Code, rec.Body.String())
		}
		if rec.Body.Len() > MaxResponseBytes {
			t.Fatalf("page offset=%d exceeded MaxResponseBytes: %d > %d", offset, rec.Body.Len(), MaxResponseBytes)
		}
		var env struct {
			Result struct {
				ResultType string `json:"resultType"`
				Content    []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Result.ResultType != "complete" || len(env.Result.Content) != 1 {
			t.Fatalf("bad page envelope: %s", rec.Body.String())
		}
		var page struct {
			Total      int                        `json:"total"`
			Count      int                        `json:"count"`
			HasMore    bool                       `json:"hasMore"`
			NextOffset int                        `json:"nextOffset"`
			Services   []registry.ResolvedService `json:"services"`
		}
		if err := json.Unmarshal([]byte(env.Result.Content[0].Text), &page); err != nil {
			t.Fatalf("bad page payload: %v", err)
		}
		if page.Total != registry.MaxServicesTotal || page.Count != len(page.Services) || page.Count == 0 {
			t.Fatalf("unexpected page counts: %+v", page)
		}
		if page.HasMore && page.Count < 50 {
			trimmed = true
		}
		for _, svc := range page.Services {
			if seenIDs[svc.ID] {
				t.Fatalf("duplicate service ID %s across pages", svc.ID)
			}
			seenIDs[svc.ID] = true
		}
		if !page.HasMore {
			break
		}
		if page.NextOffset != offset+page.Count {
			t.Fatalf("nextOffset=%d want %d", page.NextOffset, offset+page.Count)
		}
		offset = page.NextOffset
	}
	if len(seenIDs) != registry.MaxServicesTotal {
		t.Fatalf("paginated read saw %d unique services, want %d", len(seenIDs), registry.MaxServicesTotal)
	}
	if !trimmed {
		t.Fatalf("expected budget trimming to shrink at least one 50-item max-field page")
	}

	// Also verify homelab_get_device trims a single device's 32 max-field services within MaxResponseBytes across all 4 supported versions.
	hostSvcs := all[:registry.MaxServicesPerHost]
	devSrv := &Server{Version: "1.0.0", Backend: &fakeBackend{enabled: true, services: hostSvcs}}
	for _, ver := range SupportedVersions {
		hdrs := map[string]string{"MCP-Protocol-Version": ver}
		body := `{"jsonrpc":"2.0","id":"gd","method":"tools/call","params":{"name":"homelab_get_device","arguments":{"mac":"02:00:00:00:02:01"}}}`
		if isModernVersion(ver) {
			hdrs["Mcp-Method"] = "tools/call"
			hdrs["Mcp-Name"] = "homelab_get_device"
			body = `{"jsonrpc":"2.0","id":"gd","method":"tools/call","params":{` + modernMeta + `,"name":"homelab_get_device","arguments":{"mac":"02:00:00:00:02:01"}}}`
		}
		rec := callMCP(devSrv, tok, http.MethodPost, hdrs, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("version %s homelab_get_device want 200, got %d: %s", ver, rec.Code, rec.Body.String())
		}
		if rec.Body.Len() > MaxResponseBytes {
			t.Fatalf("version %s homelab_get_device exceeded budget: %d > %d", ver, rec.Body.Len(), MaxResponseBytes)
		}
		var env struct {
			Result struct {
				ResultType string `json:"resultType"`
				Content    []struct {
					Text string `json:"text"`
				} `json:"content"`
			} `json:"result"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || len(env.Result.Content) != 1 {
			t.Fatalf("version %s bad envelope: %s", ver, rec.Body.String())
		}
		if isModernVersion(ver) && env.Result.ResultType != "complete" {
			t.Fatalf("modern get_device missing resultType: %s", rec.Body.String())
		}
		var detail DeviceDetailResult
		if err := json.Unmarshal([]byte(env.Result.Content[0].Text), &detail); err != nil {
			t.Fatalf("version %s bad detail payload: %v", ver, err)
		}
		if detail.ServicesTotal != registry.MaxServicesPerHost || !detail.ServicesTruncated || len(detail.Services) == 0 || len(detail.Services) >= registry.MaxServicesPerHost {
			t.Fatalf("version %s expected truncated detail: total=%d truncated=%v returned=%d", ver, detail.ServicesTotal, detail.ServicesTruncated, len(detail.Services))
		}
	}
}

func TestMCPFleetAndOpsScopeTools(t *testing.T) {
	var audits []AuditEvent
	fb := &fakeBackend{enabled: true}
	srv := &Server{
		Version: "1.0.0",
		Backend: fb,
		Audit:   func(ev AuditEvent) { audits = append(audits, ev) },
	}
	readTok := &auth.TokenInfo{ID: "tok_r", Name: "Reader", Scopes: []string{auth.ScopeRead}}
	opsTok := &auth.TokenInfo{ID: "tok_o", Name: "OpsAgent", Scopes: []string{auth.ScopeRead, auth.ScopeOps}}
	hdrs := map[string]string{"MCP-Protocol-Version": "2025-11-25"}

	// Read-only token can call homelab_fleet_status, homelab_fleet_node, homelab_fleet_alerts, homelab_proxy_status, homelab_gateway_services.
	for _, tc := range []struct{ name, args string }{
		{"homelab_fleet_status", "{}"},
		{"homelab_fleet_node", `{"id":"nas"}`},
		{"homelab_fleet_alerts", "{}"},
		{"homelab_proxy_status", "{}"},
		{"homelab_gateway_services", "{}"},
	} {
		rec := callMCP(srv, readTok, http.MethodPost, hdrs, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tc.name, tc.args))
		if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
			t.Fatalf("read token calling %s failed: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}

	// Read-only token cannot see or call ops tools.
	rec := callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	if bytes.Contains(rec.Body.Bytes(), []byte("homelab_proxy_select")) || bytes.Contains(rec.Body.Bytes(), []byte("homelab_wake_device")) {
		t.Fatalf("read-only tools/list leaked ops tools: %s", rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"homelab_proxy_select","arguments":{"group":"auto","node":"HK-1"}}}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read-only token should be denied homelab_proxy_select: %s", rec.Body.String())
	}

	// Ops token sees and executes ops tools with audit records.
	rec = callMCP(srv, opsTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":4,"method":"tools/list"}`)
	if !bytes.Contains(rec.Body.Bytes(), []byte("homelab_proxy_select")) || !bytes.Contains(rec.Body.Bytes(), []byte("homelab_wake_device")) {
		t.Fatalf("ops tools/list missing ops tools: %s", rec.Body.String())
	}
	rec = callMCP(srv, opsTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"homelab_proxy_select","arguments":{"group":"auto","node":"HK-1"}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("ops token homelab_proxy_select failed: %s", rec.Body.String())
	}
	rec = callMCP(srv, opsTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"homelab_wake_device","arguments":{"nodeId":"nas"}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("ops token homelab_wake_device failed: %s", rec.Body.String())
	}
	if len(audits) < 3 {
		t.Fatalf("expected >=3 audit events for rejected+allowed ops calls, got %d", len(audits))
	}

	// Native v3 spoke-backed tools: L0 allowed on readTok, L1 denied on readTok & allowed on opsTok.
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"compute_k3s_pod_logs","arguments":{"namespace":"velero","pod":"p1"}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token compute_k3s_pod_logs failed: %s", rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"nas_docker_action","arguments":{"profile":"nas-1","container":"c1","action":"restart"}}}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token should be denied nas_docker_action: %s", rec.Body.String())
	}
	rec = callMCP(srv, opsTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"nas_docker_action","arguments":{"profile":"nas-1","container":"c1","action":"restart"}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("ops token nas_docker_action failed: %s", rec.Body.String())
	}

	// Native 4-OS, v3.1 resource, and v4 workspace tools: L0 allowed on readTok; L1/L2 denied on readTok & allowed on opsTok.
	for _, tc := range []struct{ name, args string }{
		{"machine_service_logs", `{"host":"k3s-1","service":"k3s","lines":50}`},
		{"machine_os_inspect", `{"host":"mac-1","kind":"pmset"}`},
		{"machine_memory_inspect", `{"host":"mac-1"}`},
		{"machine_storage_inspect", `{"host":"mac-1"}`},
		{"router_overview", `{"host":"router-1"}`},
		{"desktop_screenshot", `{"host":"mac-1"}`},
	} {
		rec = callMCP(srv, readTok, http.MethodPost, hdrs, fmt.Sprintf(`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tc.name, tc.args))
		if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
			t.Fatalf("read token calling %s failed: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	for _, tc := range []struct{ name, args string }{
		{"machine_service_control", `{"host":"k3s-1","service":"nginx","action":"restart"}`},
		{"machine_power", `{"host":"win-1","action":"reboot","confirm":true}`},
		{"machine_ollama_unload", `{"host":"mac-1","model":"qwen2.5:14b"}`},
		{"machine_cache_clean", `{"host":"mac-1","target":"go_build"}`},
		{"machine_process_kill", `{"host":"k3s-1","pid":4242,"confirm":true}`},
		{"router_service_restart", `{"host":"router-1","service":"dnsmasq"}`},
		{"terminal_exec", `{"host":"k3s-1","cmd":"uptime"}`},
		{"desktop_launch", `{"host":"win-1","crossdeskId":"123 456 789"}`},
	} {
		rec = callMCP(srv, readTok, http.MethodPost, hdrs, fmt.Sprintf(`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tc.name, tc.args))
		if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
			t.Fatalf("read token should be denied %s: %s", tc.name, rec.Body.String())
		}
		rec = callMCP(srv, opsTok, http.MethodPost, hdrs, fmt.Sprintf(`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tc.name, tc.args))
		if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
			t.Fatalf("ops token calling %s failed: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	// v4.2 + v4.4 + v4.5 + v4.7 Hub MCP tools: read-only tools allowed on readTok; job/task/upgrade ops denied on readTok & allowed on opsTok.
	for _, tc := range []struct{ name, args string }{
		{"homelab_compute_capacity", `{"os":"linux","minMemGb":4,"tools":["uv"]}`},
		{"homelab_task_queue", `{}`},
		{"homelab_jobs_list", `{}`},
		{"homelab_jobs_get", `{"jobId":"job_test1"}`},
		{"homelab_topology_home", `{}`},
		{"homelab_updates_status", `{"refresh":true}`},
		{"homelab_energy_status", `{"refresh":true}`},
		{"homelab_power_mode_status", `{"refresh":true}`},
	} {
		rec = callMCP(srv, readTok, http.MethodPost, hdrs, fmt.Sprintf(`{"jsonrpc":"2.0","id":20,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tc.name, tc.args))
		if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
			t.Fatalf("read token calling %s failed: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	for _, tc := range []struct{ name, args string }{
		{"homelab_jobs_run", `{"host":"k3s-1","cmd":"uname -a","label":"probe","timeoutSec":120}`},
		{"homelab_jobs_cancel", `{"jobId":"job_test1"}`},
		{"homelab_task_submit", `{"title":"pytest shard","weight":"heavy","needOs":"linux","autoClaim":true}`},
		{"homelab_task_claim", `{"agentId":"claude","os":"linux"}`},
		{"homelab_task_heartbeat", `{"taskId":"tsk_test1","leaseId":"lse_test1","progress":"50%"}`},
		{"homelab_task_complete", `{"taskId":"tsk_test1","leaseId":"lse_test1","status":"done"}`},
		{"homelab_machine_upgrade", `{"host":"k3s-1","confirm":false}`},
		{"homelab_power_mode_switch", `{"mode":"low-power","confirm":true}`},
		{"homelab_incident_report", `{"title":"smoke incident","nodeId":"flash","severity":"warn"}`},
		{"homelab_incident_claim", `{"incidentId":"inc_1","agentId":"orca-watchdog"}`},
		{"homelab_incident_update", `{"incidentId":"inc_1","status":"escalated","escalatedAgent":"agy","escalationMode":"plan"}`},
		{"homelab_incident_resolve", `{"incidentId":"inc_1"}`},
		{"homelab_switch_action", `{"switchId":"mercury-switch-a","action":"refresh"}`},
		{"homelab_ai_assets_action", `{"action":"scan_fleet"}`},
		{"homelab_pipeline_run", `{"dir":"~/projects/demo","dryRun":true}`},
		{"homelab_flash_dispatch", `{"op":"status"}`},
		{"homelab_mobile_shadowrocket_action", `{"op":"add_direct_domain","domain":"douban.com"}`},
	} {
		rec = callMCP(srv, readTok, http.MethodPost, hdrs, fmt.Sprintf(`{"jsonrpc":"2.0","id":21,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tc.name, tc.args))
		if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
			t.Fatalf("read token should be denied %s: %s", tc.name, rec.Body.String())
		}
		rec = callMCP(srv, opsTok, http.MethodPost, hdrs, fmt.Sprintf(`{"jsonrpc":"2.0","id":22,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, tc.name, tc.args))
		if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
			t.Fatalf("ops token calling %s failed: %d %s", tc.name, rec.Code, rec.Body.String())
		}
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":23,"method":"tools/call","params":{"name":"homelab_switches_status","arguments":{}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token calling homelab_switches_status failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":24,"method":"tools/call","params":{"name":"homelab_models_status","arguments":{}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token calling homelab_models_status failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":241,"method":"tools/call","params":{"name":"homelab_models_route","arguments":{"lane":"heavy_reasoning","callerApp":"orca"}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token calling homelab_models_route failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":242,"method":"tools/call","params":{"name":"homelab_models_policy","arguments":{}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token calling homelab_models_policy failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":25,"method":"tools/call","params":{"name":"homelab_ai_assets_status","arguments":{}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token calling homelab_ai_assets_status failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":26,"method":"tools/call","params":{"name":"homelab_ai_assets_recall","arguments":{"query":"OCR PDF"}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) || bytes.Contains(rec.Body.Bytes(), []byte(`"error":`)) {
		t.Fatalf("read token calling homelab_ai_assets_recall failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":27,"method":"tools/call","params":{"name":"homelab_pipeline_status","arguments":{"limit":5}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token calling homelab_pipeline_status failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":28,"method":"tools/call","params":{"name":"homelab_mobile_shadowrocket_status","arguments":{"verify":false}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token calling homelab_mobile_shadowrocket_status failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":29,"method":"tools/call","params":{"name":"homelab_silicon_status","arguments":{"verify":false}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token calling homelab_silicon_status failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = callMCP(srv, readTok, http.MethodPost, hdrs, `{"jsonrpc":"2.0","id":30,"method":"tools/call","params":{"name":"homelab_media_search","arguments":{"query":"硅片加速","limit":5}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("read token calling homelab_media_search failed: %d %s", rec.Code, rec.Body.String())
	}
	fullTok := &auth.TokenInfo{ID: "tok_all", Name: "Full", Scopes: []string{auth.ScopeRead, auth.ScopeRegistryWrite, auth.ScopeOps}}
	if got := len(listToolsForToken(fullTok)); got != 91 {
		t.Fatalf("expected 91 total MCP tools for full token, got %d", got)
	}
}
