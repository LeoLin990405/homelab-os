package auth

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/config"
)

func TestTokenLifecycleAndPermissionMatrix(t *testing.T) {
	mgr, handler, authPath, proxySecret := newTestAuthHandler(t, true)
	mux := http.NewServeMux()
	site := testSiteConfig()
	deps := Deps{
		SiteConfig: func() *config.SiteConfig { return site },
		LookupMAC: func(ip string) string {
			if ip == "192.0.2.119" {
				return "02:00:00:00:01:11"
			}
			return ""
		},
	}
	mgr.RegisterRoutes(mux, deps)
	mux.HandleFunc("/api/v1/services", func(w http.ResponseWriter, r *http.Request) {
		dec, _ := DecisionFromContext(r.Context())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"method":"` + dec.Method + `"}`))
	})
	mux.HandleFunc("/api/v1/services/delete", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/api/v1/ai/overview", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/api/v1/system/reboot", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	wrapped := mgr.Middleware(mux, deps)
	_ = handler

	// 1. Whitelisted MAC cannot create a token without valid admin password.
	badPassBody, _ := json.Marshal(map[string]any{
		"currentPassword": "WrongPassword!",
		"name":            "Mac Agent",
		"scopes":          []string{ScopeRead, ScopeRegistryWrite},
	})
	rec := httptest.NewRecorder()
	wrapped.ServeHTTP(rec, makeProxiedReq(http.MethodPost, "/api/v1/tokens", "192.0.2.119", proxySecret, badPassBody, "https"))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong password on whitelisted MAC, got %d: %s", rec.Code, rec.Body.String())
	}

	// 2. Valid admin password creates a scoped token and returns plaintext once.
	createBody, _ := json.Marshal(map[string]any{
		"currentPassword": "TestSecret!2026",
		"name":            "Mac Agent",
		"scopes":          []string{ScopeRegistryWrite},
		"allowedHosts":    []string{"02:00:00:00:01:11"},
		"ttlDays":         30,
	})
	rec = httptest.NewRecorder()
	wrapped.ServeHTTP(rec, makeProxiedReq(http.MethodPost, "/api/v1/tokens", "192.0.2.119", proxySecret, createBody, "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("create token failed: %d %s", rec.Code, rec.Body.String())
	}
	var created struct {
		OK     bool           `json:"ok"`
		Token  MaskedAPIToken `json:"token"`
		Secret string         `json:"secret"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || !strings.HasPrefix(created.Secret, TokenPrefix) {
		t.Fatalf("invalid create response: %s", rec.Body.String())
	}

	// 3. Confused deputy: invalid Bearer from whitelisted MAC must NEVER fall back to whitelist.
	req := makeProxiedReq(http.MethodGet, "/api/v1/services", "192.0.2.119", proxySecret, nil, "https")
	req.Header.Set("Authorization", "Bearer "+TokenPrefix+"invalid_secret_value_1234567890")
	rec = httptest.NewRecorder()
	wrapped.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for invalid Bearer on whitelisted MAC, got %d", rec.Code)
	}

	// 4. MCP never accepts whitelisted MAC without Bearer token.
	rec = httptest.NewRecorder()
	wrapped.ServeHTTP(rec, makeProxiedReq(http.MethodPost, "/mcp", "192.0.2.119", proxySecret, []byte(`{}`), "https"))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for /mcp without Bearer token, got %d", rec.Code)
	}

	// 5. registry:write token can GET/POST /api/v1/services and hit /mcp, but is 403 on delete, overview, tokens, reboot.
	for _, tc := range []struct {
		method string
		path   string
		want   int
	}{
		{http.MethodGet, "/api/v1/services", http.StatusOK},
		{http.MethodPost, "/api/v1/services", http.StatusOK},
		{http.MethodPost, "/mcp", http.StatusOK},
		{http.MethodPost, "/api/v1/services/delete", http.StatusForbidden},
		{http.MethodGet, "/api/v1/ai/overview", http.StatusForbidden},
		{http.MethodGet, "/api/v1/tokens", http.StatusForbidden},
		{http.MethodPost, "/api/v1/system/reboot", http.StatusForbidden},
	} {
		r := httptest.NewRequest(tc.method, tc.path, bytes.NewReader(nil))
		r.Header.Set("Authorization", "Bearer "+created.Secret)
		rr := httptest.NewRecorder()
		wrapped.ServeHTTP(rr, r)
		if rr.Code != tc.want {
			t.Errorf("%s %s: got %d, want %d", tc.method, tc.path, rr.Code, tc.want)
		}
	}

	// 6. Toggle MCP requires admin password.
	mcpBody, _ := json.Marshal(map[string]any{"currentPassword": "TestSecret!2026", "enabled": true})
	rec = httptest.NewRecorder()
	wrapped.ServeHTTP(rec, makeProxiedReq(http.MethodPost, "/api/v1/mcp/config", "192.0.2.119", proxySecret, mcpBody, "https"))
	if rec.Code != http.StatusOK || !mgr.MCPEnabled(time.Now()) {
		t.Fatalf("expected MCP enabled, got %d %s", rec.Code, rec.Body.String())
	}

	// 7. Revoke invalidates the token immediately.
	revokeBody, _ := json.Marshal(map[string]any{"currentPassword": "TestSecret!2026", "id": created.Token.ID})
	rec = httptest.NewRecorder()
	wrapped.ServeHTTP(rec, makeProxiedReq(http.MethodPost, "/api/v1/tokens/revoke", "192.0.2.119", proxySecret, revokeBody, "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke failed: %d %s", rec.Code, rec.Body.String())
	}
	r := httptest.NewRequest(http.MethodGet, "/api/v1/services", nil)
	r.Header.Set("Authorization", "Bearer "+created.Secret)
	rec = httptest.NewRecorder()
	wrapped.ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token should return 401, got %d", rec.Code)
	}

	// 8. Re-running --init-auth changes sessionSecretHex epoch and invalidates all previous tokens.
	createBody2, _ := json.Marshal(map[string]any{
		"currentPassword": "TestSecret!2026",
		"name":            "ReadOnly",
		"scopes":          []string{ScopeRead},
	})
	rec = httptest.NewRecorder()
	wrapped.ServeHTTP(rec, makeProxiedReq(http.MethodPost, "/api/v1/tokens", "192.0.2.119", proxySecret, createBody2, "https"))
	if rec.Code != http.StatusOK {
		t.Fatalf("create second token failed: %d", rec.Code)
	}
	var created2 struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created2)

	if err := RunInitFromReader(strings.NewReader("NewAdminPass!2026\n"), authPath, ""); err != nil {
		t.Fatalf("re-init auth failed: %v", err)
	}
	mgr.mu.Lock()
	mgr.lastChecked = time.Time{}
	mgr.mu.Unlock()
	r = httptest.NewRequest(http.MethodGet, "/api/v1/ai/overview", nil)
	r.Header.Set("Authorization", "Bearer "+created2.Secret)
	rec = httptest.NewRecorder()
	wrapped.ServeHTTP(rec, r)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("token from old auth epoch should be rejected with 401, got %d", rec.Code)
	}

	// 9. Corrupt api-tokens.json fails closed and refuses writes.
	tokenFile := filepath.Join(filepath.Dir(authPath), "api-tokens.json")
	if err := os.WriteFile(tokenFile, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := mgr.CurrentConfig(time.Now().Add(5 * time.Second))
	if _, _, err := mgr.CreateToken(cfg, "AfterCorrupt", []string{ScopeRead}, nil, 0, time.Now().Add(5*time.Second)); err != ErrTokenStoreCorrupt {
		t.Fatalf("expected ErrTokenStoreCorrupt, got %v", err)
	}
}
