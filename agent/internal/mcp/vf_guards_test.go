package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/registry"
)

type failingModelsBackend struct {
	fakeBackend
}

func (f *failingModelsBackend) ModelsAction(_ context.Context, _ ModelActionToolRequest, _ registry.Actor) (any, error) {
	return nil, errors.New("cooler preset rejected")
}

func TestMCPVF_ReadOnlyTokenDeniedAllMutatingToolsAndReindex(t *testing.T) {
	var audits []AuditEvent
	fb := &fakeBackend{enabled: true}
	srv := &Server{
		Version: "1.0.0",
		Backend: fb,
		Audit:   func(ev AuditEvent) { audits = append(audits, ev) },
	}
	readTok := &auth.TokenInfo{ID: "tok_ro", Name: "ReadOnly", Scopes: []string{auth.ScopeRead}}
	opsTok := &auth.TokenInfo{ID: "tok_ops", Name: "Ops", Scopes: []string{auth.ScopeRead, auth.ScopeOps}}
	hdrs := map[string]string{"MCP-Protocol-Version": "2025-11-25"}

	// Exhaustively check every non-readOnly tool in allTools and spokeTools against read-only token.
	for _, entry := range allTools {
		ro, _ := entry.def.Annotations["readOnlyHint"].(bool)
		if ro {
			continue
		}
		rec := callMCP(srv, readTok, http.MethodPost, hdrs,
			fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, entry.def.Name))
		if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
			t.Fatalf("read-only token bypassed scope guard on allTools mutating tool %s: %d %s", entry.def.Name, rec.Code, rec.Body.String())
		}
	}
	for _, entry := range spokeTools {
		ro, _ := entry.def.Annotations["readOnlyHint"].(bool)
		if ro && entry.tier == "L0" {
			continue
		}
		rec := callMCP(srv, readTok, http.MethodPost, hdrs,
			fmt.Sprintf(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":%q,"arguments":{}}}`, entry.def.Name))
		if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
			t.Fatalf("read-only token bypassed scope guard on spoke mutating tool %s: %d %s", entry.def.Name, rec.Code, rec.Body.String())
		}
	}

	// VF counterexample: homelab_ai_assets_recall with reindex=true MUST be denied for read-only token and audited.
	beforeAudits := len(audits)
	rec := callMCP(srv, readTok, http.MethodPost, hdrs,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"homelab_ai_assets_recall","arguments":{"query":"ocr","reindex":true}}}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) || !bytes.Contains(rec.Body.Bytes(), []byte("ops required for reindex")) {
		t.Fatalf("read-only token allowed reindex=true on homelab_ai_assets_recall: %d %s", rec.Code, rec.Body.String())
	}
	if len(audits) <= beforeAudits || audits[len(audits)-1].ErrorKind != "scope_denied" {
		t.Fatalf("expected scope_denied security audit for reindex=true denial, got %+v", audits[beforeAudits:])
	}

	// Ops token IS allowed to pass reindex=true.
	rec = callMCP(srv, opsTok, http.MethodPost, hdrs,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"homelab_ai_assets_recall","arguments":{"query":"ocr","reindex":true}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("ops token denied reindex=true on homelab_ai_assets_recall: %d %s", rec.Code, rec.Body.String())
	}
}

func TestMCPVF_ModelsActionAuditedOnSuccessAndRejection(t *testing.T) {
	var audits []AuditEvent
	opsTok := &auth.TokenInfo{ID: "tok_ops", Name: "Ops", Scopes: []string{auth.ScopeRead, auth.ScopeOps}}
	hdrs := map[string]string{"MCP-Protocol-Version": "2025-11-25"}

	okSrv := &Server{
		Version: "1.0.0",
		Backend: &fakeBackend{enabled: true},
		Audit:   func(ev AuditEvent) { audits = append(audits, ev) },
	}
	rec := callMCP(okSrv, opsTok, http.MethodPost, hdrs,
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"homelab_models_action","arguments":{"action":"set_cooler_mode","nodeId":"m5","model":"strong"}}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("homelab_models_action success failed: %d %s", rec.Code, rec.Body.String())
	}
	if len(audits) != 1 || audits[0].Tool != "homelab_models_action" || audits[0].Result != "ok" {
		t.Fatalf("expected ok audit for homelab_models_action, got %+v", audits)
	}

	failSrv := &Server{
		Version: "1.0.0",
		Backend: &failingModelsBackend{fakeBackend{enabled: true}},
		Audit:   func(ev AuditEvent) { audits = append(audits, ev) },
	}
	rec = callMCP(failSrv, opsTok, http.MethodPost, hdrs,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"homelab_models_action","arguments":{"action":"set_cooler_mode","nodeId":"m5","model":"invalid"}}}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("homelab_models_action rejection expected isError: %d %s", rec.Code, rec.Body.String())
	}
	if len(audits) != 2 || audits[1].Tool != "homelab_models_action" || audits[1].Result != "rejected" {
		t.Fatalf("expected rejected audit for homelab_models_action, got %+v", audits)
	}
}

func TestMCPVF_HeaderUTF8NullArgsAndExactNameMatch(t *testing.T) {
	srv := &Server{Version: "1.0.0", Backend: &fakeBackend{enabled: true}}
	readTok := &auth.TokenInfo{ID: "tok_ro", Name: "ReadOnly", Scopes: []string{auth.ScopeRead}}
	const modernMeta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

	// 1. Percent-encoded invalid UTF-8 in Mcp-Name must be rejected with 400 -32020.
	rec := callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "%FF%FE",
	}, `{"jsonrpc":"2.0","id":"u1","method":"tools/call","params":{`+modernMeta+`,"name":"homelab_overview","arguments":{}}}`)
	var errResp rpcResponse
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &errResp) != nil || errResp.Error == nil || errResp.Error.Code != errCodeHeaderMatch {
		t.Fatalf("invalid UTF-8 percent-encoded Mcp-Name want 400 -32020, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. Whitespace-padded params.name must fail Mcp-Name exact match with 400 -32020 (not slip past header validation).
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{
		"MCP-Protocol-Version": ModernProtocolVersion,
		"Mcp-Method":           "tools/call",
		"Mcp-Name":             "homelab_overview",
	}, `{"jsonrpc":"2.0","id":"u2","method":"tools/call","params":{`+modernMeta+`,"name":" homelab_overview ","arguments":{}}}`)
	errResp = rpcResponse{}
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &errResp) != nil || errResp.Error == nil || errResp.Error.Code != errCodeHeaderMatch {
		t.Fatalf("whitespace-padded params.name want 400 -32020, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Explicit JSON "arguments": null must normalize to {} cleanly.
	rec = callMCP(srv, readTok, http.MethodPost, map[string]string{"MCP-Protocol-Version": "2025-11-25"},
		`{"jsonrpc":"2.0","id":"u3","method":"tools/call","params":{"name":"homelab_list_devices","arguments":null}}`)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte(`"isError":true`)) {
		t.Fatalf("arguments:null should normalize to {}: %d %s", rec.Code, rec.Body.String())
	}
}
