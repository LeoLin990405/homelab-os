package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"homelab-agent/internal/config"
)

func TestPortalRewriters(t *testing.T) {
	// 1. Strip frame-ancestors from CSP while keeping other directives
	csp := "default-src 'self'; frame-ancestors 'none'; script-src 'self'"
	gotCSP := stripFrameAncestorsCSP(csp)
	if strings.Contains(strings.ToLower(gotCSP), "frame-ancestors") {
		t.Fatalf("expected frame-ancestors stripped, got %q", gotCSP)
	}
	if !strings.Contains(gotCSP, "default-src 'self'") || !strings.Contains(gotCSP, "script-src 'self'") {
		t.Fatalf("expected other CSP directives preserved, got %q", gotCSP)
	}

	// 2. Set-Cookie Path scoping & Domain stripping
	ck := rewritePortalSetCookie("sysauth=abc123; path=/; domain=192.0.2.10; HttpOnly", "/embed/ap-main/")
	if !strings.Contains(ck, "path=/embed/ap-main/") {
		t.Fatalf("expected scoped cookie path, got %q", ck)
	}
	if strings.Contains(strings.ToLower(ck), "domain=") {
		t.Fatalf("expected cookie domain stripped, got %q", ck)
	}

	// 3. HTML root-anchored rewriting + <base> injection
	html := `<html><head><link rel="stylesheet" href="/luci-static/bootstrap/cascade.css"></head><body><form action="/cgi-bin/luci/"></form><script>var u="/cgi-bin/luci/admin/status";</script></body></html>`
	rewritten := string(rewritePortalHTML([]byte(html), "/embed/ap-main/"))
	if !strings.Contains(rewritten, `<base href="/embed/ap-main/">`) {
		t.Fatalf("expected base tag injected, got %s", rewritten)
	}
	if !strings.Contains(rewritten, `href="/embed/ap-main/luci-static/bootstrap/cascade.css"`) {
		t.Fatalf("expected href rewritten, got %s", rewritten)
	}
	if !strings.Contains(rewritten, `action="/embed/ap-main/cgi-bin/luci/"`) {
		t.Fatalf("expected action rewritten, got %s", rewritten)
	}
	if !strings.Contains(rewritten, `"/embed/ap-main/cgi-bin/luci/admin/status"`) {
		t.Fatalf("expected inline LuCI path rewritten, got %s", rewritten)
	}
}

func TestPortalAppsCatalogAndProxySecurity(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'self'")
		w.Header().Set("Set-Cookie", "sysauth=tok; path=/; HttpOnly")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/cgi-bin/luci/", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(`<html><head><title>TestLuCI</title></head><body><a href="/cgi-bin/luci/">Admin</a></body></html>`))
	}))
	defer upstream.Close()

	site := &config.SiteConfig{
		ControlPlane: &config.ControlPlaneConfig{
			BlockedHosts: []string{"blocked-box", "192.0.2.99"},
		},
		FleetNodes: []config.FleetNodeConfig{
			{ID: "ap-test", Name: "Test AP", Group: "路由与网络", Host: "192.0.2.10", WebURL: upstream.URL, OS: "openwrt"},
			{ID: "blocked-box", Name: "Blocked", Group: "其他", Host: "192.0.2.99", WebURL: upstream.URL},
			{ID: "nas-test", Name: "Test NAS", Group: "NAS 与存储", Host: "192.0.2.20", WebURL: "https://nas-test.example.ts.net:8443/"},
		},
	}
	a := &Agent{}
	a.life.site = site

	h := servicesRoutes{a: a}
	mux := http.NewServeMux()
	h.registerV2(mux)

	// 1. /api/v2/portal/apps lists allowlisted items and excludes blocked-box
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/portal/apps", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var payload struct {
		Apps []PortalAppItem `json:"apps"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal apps: %v", err)
	}
	foundAP, foundNAS := false, false
	for _, app := range payload.Apps {
		if app.ID == "blocked-box" {
			t.Fatalf("blocked host must never appear in portal catalog")
		}
		if app.ID == "ap-test" {
			foundAP = true
			if app.RecommendedMode != "proxy" {
				t.Fatalf("expected openwrt AP recommendedMode=proxy, got %q", app.RecommendedMode)
			}
		}
		if app.ID == "nas-test" {
			foundNAS = true
			if app.RecommendedMode != "direct" {
				t.Fatalf("expected :5666 NAS recommendedMode=direct, got %q", app.RecommendedMode)
			}
		}
	}
	if !foundAP || !foundNAS {
		t.Fatalf("expected both ap-test and nas-test in catalog, got %+v", payload.Apps)
	}

	// 2. Proxy request to unknown or blocked id must return 404 (strict anti-SSRF)
	for _, p := range []string{"/embed/unknown/", "/embed/blocked-box/", "/embed/http:/169.254.169.254/"} {
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest(http.MethodGet, p, nil))
		if r.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for %s, got %d", p, r.Code)
		}
	}

	// 3. Proxy request to allowlisted ap-test strips X-Frame-Options, rewrites HTML & Set-Cookie
	r := httptest.NewRecorder()
	mux.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/embed/ap-test/", nil))
	if r.Code != http.StatusOK {
		t.Fatalf("expected 200 from ap-test proxy, got %d: %s", r.Code, r.Body.String())
	}
	if r.Header().Get("X-Frame-Options") != "" {
		t.Fatalf("expected X-Frame-Options stripped, got %q", r.Header().Get("X-Frame-Options"))
	}
	if strings.Contains(strings.ToLower(r.Header().Get("Content-Security-Policy")), "frame-ancestors") {
		t.Fatalf("expected frame-ancestors stripped, got %q", r.Header().Get("Content-Security-Policy"))
	}
	if !strings.Contains(r.Body.String(), `href="/embed/ap-test/cgi-bin/luci/"`) {
		t.Fatalf("expected rewritten link in body, got %s", r.Body.String())
	}
	if ck := r.Header().Get("Set-Cookie"); !strings.Contains(ck, "path=/embed/ap-test/") {
		t.Fatalf("expected scoped Set-Cookie path, got %q", ck)
	}

	// 4. Redirect Location is rewritten under /embed/ap-test/
	rRedir := httptest.NewRecorder()
	mux.ServeHTTP(rRedir, httptest.NewRequest(http.MethodGet, "/embed/ap-test/redirect", nil))
	if rRedir.Code != http.StatusFound {
		t.Fatalf("expected 302, got %d", rRedir.Code)
	}
	if gotLoc := rRedir.Header().Get("Location"); gotLoc != "/embed/ap-test/cgi-bin/luci/" {
		t.Fatalf("expected rewritten Location, got %q", gotLoc)
	}
}

func TestPortalAppsHostIDLinkageAndURLDedup(t *testing.T) {
	site := &config.SiteConfig{
		HostName:    "lab-router-n100",
		GatewayIP:   "192.0.2.1",
		RouterLabel: "Main Router",
		PortalApps: []config.PortalAppConfig{
			{ID: "n100-adguard", Name: "AdGuard DNS", Group: "路由与网络", URL: "http://192.0.2.1:3003/"},
			{ID: "fnos-flash", Name: "Flash NAS (fnOS)", Group: "NAS 与存储", URL: "http://192.0.2.50:5666"},
		},
		FleetNodes: []config.FleetNodeConfig{
			{ID: "flash", Name: "Flash NAS", Group: "NAS 与存储", Host: "192.0.2.50", OS: "linux", SSHAlias: "flash", WebURL: "http://192.0.2.50:5666/"},
		},
	}
	a := &Agent{}
	a.life.site = site
	h := servicesRoutes{a: a}
	apps := h.resolvePortalApps()
	byID := make(map[string]PortalAppItem, len(apps))
	for _, it := range apps {
		byID[it.ID] = it
	}
	if adg, ok := byID["n100-adguard"]; !ok || adg.HostID != "n100" {
		t.Fatalf("expected n100-adguard hostId=n100, got %+v", adg)
	}
	if fl, ok := byID["fnos-flash"]; !ok || fl.HostID != "flash" {
		t.Fatalf("expected fnos-flash hostId=flash, got %+v", fl)
	}
	if _, dup := byID["flash"]; dup {
		t.Fatalf("expected duplicate fleetNode flash URL to be deduplicated against fnos-flash, got %+v", byID["flash"])
	}
}
