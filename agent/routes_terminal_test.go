package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/model"
)

func buildTerminalTestAgent(t *testing.T) (*Agent, servicesRoutes) {
	t.Helper()
	site := config.Default()
	site.HostName = "lab-router-gw1"
	site.RouterLabel = "Main Gateway"
	site.GatewayIP = "192.0.2.1"
	site.ControlPlane = &config.ControlPlaneConfig{
		BlockedHosts: []string{"isolated-host"},
	}
	site.FleetNodes = []config.FleetNodeConfig{
		{ID: "gw1", Name: "Gateway 1", Role: "Router", Group: "Router", Host: "192.0.2.1", OS: "openwrt", SSHAlias: "gw1", Tags: []string{"openwrt", "gateway"}},
		{ID: "router-2", Name: "Router 2", Role: "Router", Group: "Router", Host: "192.0.2.2", OS: "openwrt", SSHAlias: "router-2-direct", Sweep: true, Tags: []string{"openwrt"}},
		{ID: "win-1", Name: "Win Box", Role: "Desktop", Group: "Desktop", Host: "192.0.2.10", OS: "windows", CrossDeskID: "100200300", Sweep: true},
		{ID: "mac-1", Name: "Mac Mini", Role: "Desktop", Group: "Desktop", Host: "192.0.2.20", OS: "macos", CrossDeskID: "400500600"},
		{ID: "k3s-1", Name: "K3s Node 1", Role: "Compute", Group: "K3s", Host: "192.0.2.30", OS: "linux", Sweep: true},
		{ID: "modem-1", Name: "Optical Modem", Role: "Modem", Group: "Router", Host: "192.0.2.254", Port: 80, Tags: []string{"modem"}},
		{ID: "svc-monitor", Name: "Gatus", Role: "Monitor", Group: "NAS", Host: "192.0.2.250", Tags: []string{"monitor", "service"}},
		{ID: "phone-1", Name: "Phone", Role: "Phone", Group: "Mobile", Host: "192.0.2.251", OS: "ios", Tags: []string{"phone", "ios"}},
		{ID: "isolated-host", Name: "Isolated", Role: "Desktop", Group: "Desktop", Host: "192.0.2.99", OS: "macos", CrossDeskID: "999999999"},
	}
	site.Normalize()
	syncControlPlanePolicy(site)
	t.Cleanup(func() { cp.SetPolicy(nil, nil) })

	a := &Agent{}
	a.life.site = site
	a.cache.fleetNodes = []FleetNodeTelemetry{
		{ID: "gw1", Online: true},
		{ID: "router-2", Online: true},
		{ID: "win-1", Online: true},
		{ID: "mac-1", Online: true},
		{ID: "k3s-1", Online: false},
	}
	lockedTrue := true
	a.cache.spoke = &model.SpokeSnapshot{
		Source:        "mac-1",
		UpdatedAt:     9999999999999,
		StaleAfterSec: 3600,
		Ops: []model.SpokeOpsHost{
			{Host: "win-1", SSHOk: true, CrossDeskOk: true, Locked: &lockedTrue, Detail: "OK · UP · LOCK"},
			{Host: "mac-1", SSHOk: true, CrossDeskOk: true, Detail: "local · UP"},
		},
	}
	return a, servicesRoutes{a: a}
}

func TestTerminalAndDesktopHostCatalogsExcludeBlocked(t *testing.T) {
	_, h := buildTerminalTestAgent(t)

	// 1. GET /api/v2/terminal/hosts
	rec := httptest.NewRecorder()
	h.handleV2TerminalHosts(rec, httptest.NewRequest(http.MethodGet, "/api/v2/terminal/hosts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("terminal/hosts want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var termResp struct {
		Hosts []terminalHostItem `json:"hosts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &termResp); err != nil {
		t.Fatalf("unmarshal terminal/hosts: %v", err)
	}
	ids := make(map[string]terminalHostItem, len(termResp.Hosts))
	for _, it := range termResp.Hosts {
		ids[it.ID] = it
	}
	if _, leaked := ids["isolated-host"]; leaked {
		t.Fatal("isolated-host leaked in /api/v2/terminal/hosts")
	}
	if _, modem := ids["modem-1"]; modem {
		t.Fatal("non-SSH modem should be omitted from /api/v2/terminal/hosts")
	}
	if _, svc := ids["svc-monitor"]; svc {
		t.Fatal("non-SSH service/monitor should be omitted from /api/v2/terminal/hosts")
	}
	if _, phone := ids["phone-1"]; phone {
		t.Fatal("non-SSH phone/ios node should be omitted from /api/v2/terminal/hosts")
	}
	if gw, ok := ids["gw1"]; !ok || !gw.IsLocalGateway || !gw.IsOpenWrt || !gw.Online {
		t.Fatalf("unexpected gw1 item: %+v", gw)
	}
	if w, ok := ids["win-1"]; !ok || !w.HasDesktop || w.CrossDeskID != "100200300" {
		t.Fatalf("unexpected win-1 item: %+v", w)
	}

	// 2. GET /api/v2/desktop/hosts
	rec = httptest.NewRecorder()
	h.handleV2DesktopHosts(rec, httptest.NewRequest(http.MethodGet, "/api/v2/desktop/hosts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("desktop/hosts want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var deskResp struct {
		Hosts []desktopHostItem `json:"hosts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &deskResp); err != nil {
		t.Fatalf("unmarshal desktop/hosts: %v", err)
	}
	if len(deskResp.Hosts) != 2 {
		t.Fatalf("expected 2 desktop hosts (win-1, mac-1), got %d: %+v", len(deskResp.Hosts), deskResp.Hosts)
	}
	for _, d := range deskResp.Hosts {
		if d.ID == "isolated-host" {
			t.Fatal("isolated-host leaked in /api/v2/desktop/hosts")
		}
		if d.ID == "win-1" && (d.Locked == nil || !*d.Locked || !d.CrossDeskOk) {
			t.Fatalf("expected win-1 ops lock/crossdesk status merged, got %+v", d)
		}
	}
}

func TestTerminalExecGuardsAndLocalGatewayExecution(t *testing.T) {
	_, h := buildTerminalTestAgent(t)
	readTok := &auth.TokenInfo{ID: "tok_r", Name: "Reader", Scopes: []string{auth.ScopeRead}}
	opsTok := &auth.TokenInfo{ID: "tok_o", Name: "Ops", Scopes: []string{auth.ScopeOps}}

	// 1. Read-only token denied (403)
	req := httptest.NewRequest(http.MethodPost, "/api/v2/terminal/exec", bytes.NewBufferString(`{"host":"gw1","cmd":"echo hi"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Reader", Token: readTok}))
	rec := httptest.NewRecorder()
	h.handleV2TerminalExec(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read token want 403, got %d", rec.Code)
	}

	// 2. Blocked host rejected with 403
	req = httptest.NewRequest(http.MethodPost, "/api/v2/terminal/exec", bytes.NewBufferString(`{"host":"isolated-host","cmd":"uptime"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	rec = httptest.NewRecorder()
	h.handleV2TerminalExec(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("blocked host want 403, got %d: %s", rec.Code, rec.Body.String())
	}

	// 3. Unknown host rejected with 400
	req = httptest.NewRequest(http.MethodPost, "/api/v2/terminal/exec", bytes.NewBufferString(`{"host":"no-such-node","cmd":"uptime"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	rec = httptest.NewRecorder()
	h.handleV2TerminalExec(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown host want 400, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Multi-line cmd rejected with 400
	req = httptest.NewRequest(http.MethodPost, "/api/v2/terminal/exec", bytes.NewBufferString(`{"host":"gw1","cmd":"echo a\necho b"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	rec = httptest.NewRecorder()
	h.handleV2TerminalExec(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("multiline cmd want 400, got %d", rec.Code)
	}

	// 5. Local gateway execution works even with zero spokes online
	req = httptest.NewRequest(http.MethodPost, "/api/v2/terminal/exec", bytes.NewBufferString(`{"host":"gw1","cmd":"printf 'gw-ok'"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	rec = httptest.NewRecorder()
	h.handleV2TerminalExec(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("local gateway exec want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out terminalExecResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode exec response: %v", err)
	}
	if !out.OK || out.Host != "gw1" || out.ExitCode != 0 || strings.TrimSpace(out.Stdout) != "gw-ok" {
		t.Fatalf("unexpected local gateway exec output: %+v", out)
	}

	// 6. Auth TokenRouteAllowed checks for new routes
	if !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/terminal/hosts", readTok) || !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/desktop/hosts", readTok) {
		t.Fatal("read token should be allowed GET /api/v2/terminal/hosts and /api/v2/desktop/hosts")
	}
	if auth.TokenRouteAllowed(http.MethodPost, "/api/v2/terminal/exec", readTok) || !auth.TokenRouteAllowed(http.MethodPost, "/api/v2/terminal/exec", opsTok) {
		t.Fatal("POST /api/v2/terminal/exec should require ScopeOps")
	}

	// 7. Local gateway matching via site.HostName trailing segment even when omitted from FleetNodes
	gwSite := config.Default()
	gwSite.HostName = "Lab-Router-GW01"
	gwSite.RouterLabel = "Core Router"
	gwSite.Normalize()
	gwAgent := &Agent{}
	gwAgent.life.site = gwSite
	gwHandler := servicesRoutes{a: gwAgent}

	rec = httptest.NewRecorder()
	gwHandler.handleV2TerminalHosts(rec, httptest.NewRequest(http.MethodGet, "/api/v2/terminal/hosts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("synthesized terminal/hosts want 200, got %d", rec.Code)
	}
	var gwHosts struct {
		Hosts []terminalHostItem `json:"hosts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &gwHosts); err != nil || len(gwHosts.Hosts) != 1 || gwHosts.Hosts[0].ID != "gw01" || !gwHosts.Hosts[0].IsLocalGateway {
		t.Fatalf("expected synthesized local gateway gw01, got %+v (err=%v)", gwHosts.Hosts, err)
	}
	for _, hostAlias := range []string{"gw01", "lab-router-gw01", "gateway", "local"} {
		req = httptest.NewRequest(http.MethodPost, "/api/v2/terminal/exec", bytes.NewBufferString(`{"host":"`+hostAlias+`","cmd":"printf 'ok'"}`))
		req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
		rec = httptest.NewRecorder()
		gwHandler.handleV2TerminalExec(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("local gateway alias %q want 200, got %d: %s", hostAlias, rec.Code, rec.Body.String())
		}
	}
}
