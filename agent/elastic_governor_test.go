package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"homelab-agent/internal/auth"
)

func TestV2ElasticGovernorRBACAndConfigPersist(t *testing.T) {
	readTok := &auth.TokenInfo{ID: "t-read", Scopes: []string{auth.ScopeRead}}
	opsTok := &auth.TokenInfo{ID: "t-ops", Scopes: []string{auth.ScopeOps}}
	if !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/elastic-governor", readTok) {
		t.Fatal("GET /api/v2/elastic-governor must allow ScopeRead")
	}
	if auth.TokenRouteAllowed(http.MethodPost, "/api/v2/elastic-governor/config", readTok) {
		t.Fatal("POST /api/v2/elastic-governor/config must deny ScopeRead")
	}
	if !auth.TokenRouteAllowed(http.MethodPost, "/api/v2/elastic-governor/config", opsTok) {
		t.Fatal("POST /api/v2/elastic-governor/config must allow ScopeOps")
	}

	dir := t.TempDir()
	a := &Agent{}
	a.life.cfg.DataDir = dir
	h := servicesRoutes{a: a}

	rec := httptest.NewRecorder()
	h.handleV2ElasticGovernor(rec, httptest.NewRequest(http.MethodGet, "/api/v2/elastic-governor", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v2/elastic-governor status=%d body=%s", rec.Code, rec.Body.String())
	}
	var got ElasticGovernorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !got.OK || !got.Policy.Enabled || !got.Policy.AutoSleep {
		t.Fatalf("unexpected default policy: %+v", got.Policy)
	}

	// Update config with unsafe low idleGraceSec=10 -> must be sanitized to default 900s.
	body := bytes.NewBufferString(`{"enabled":true,"autoWake":true,"autoSleep":false,"autoMacEco":true,"idleGraceSec":10,"minAwakeSec":600,"wakeCooldownSec":300,"maxConcurrentWake":9,"pinnedNodes":["LEO-02","leo-02"]}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v2/elastic-governor/config", body)
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{AuthEnabled: false, Label: "test"}))
	rec2 := httptest.NewRecorder()
	h.handleV2ElasticGovernorConfig(rec2, req)
	if rec2.Code != http.StatusOK {
		t.Fatalf("POST config status=%d body=%s", rec2.Code, rec2.Body.String())
	}
	var updated ElasticGovernorResponse
	if err := json.Unmarshal(rec2.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated: %v", err)
	}
	if updated.Policy.AutoSleep != false || updated.Policy.IdleGraceSec != 900 || updated.Policy.MaxConcurrentWake != 4 || len(updated.Policy.PinnedNodes) != 1 || updated.Policy.PinnedNodes[0] != "leo-02" {
		t.Fatalf("sanitization failed: %+v", updated.Policy)
	}
}
