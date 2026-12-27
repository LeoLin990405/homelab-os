package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	cp "homelab-agent/internal/controlplane"
)

func buildUpdatesTestAgent(t *testing.T) (*Agent, servicesRoutes) {
	t.Helper()
	globalUpdatesCache.clear()
	t.Cleanup(func() {
		globalUpdatesCache.clear()
		cp.SetPolicy(nil, nil)
	})

	site := config.Default()
	site.HostName = "lab-router-gw1"
	site.GatewayIP = "192.0.2.1"
	site.LANSubnet = "192.0.2.0/24"
	site.ControlPlane = &config.ControlPlaneConfig{
		BlockedHosts: []string{"isolated-host"},
		NASProfiles:  []string{"nas-fnos"},
	}
	site.FleetNodes = []config.FleetNodeConfig{
		{ID: "gw1", Name: "Main Gateway", Role: "Gateway", Group: "Network", Host: "192.0.2.1", OS: "openwrt", SSHAlias: "gw1", Tags: []string{"openwrt", "router", "gateway"}},
		{ID: "router-2", Name: "Side Router", Role: "Router", Group: "Network", Host: "203.0.113.1", OS: "openwrt", SSHAlias: "router-2", Tags: []string{"openwrt", "router"}},
		{ID: "linux-ready", Name: "Ubuntu Ready", Role: "Compute", Group: "Server", Host: "192.0.2.11", OS: "linux", SSHAlias: "linux-ready", Sweep: true},
		{ID: "linux-uptodate", Name: "Ubuntu Current", Role: "Compute", Group: "Server", Host: "192.0.2.12", OS: "linux", SSHAlias: "linux-uptodate", Sweep: true},
		{ID: "linux-sudo", Name: "Arch Needs Sudo", Role: "Compute", Group: "Server", Host: "192.0.2.13", OS: "linux", SSHAlias: "linux-sudo", Sweep: true},
		{ID: "mac-ready", Name: "Mac Workstation", Role: "Workstation", Group: "Desktop", Host: "192.0.2.20", OS: "macos", SSHAlias: "mac-ready"},
		{ID: "win-offline", Name: "Win Standby", Role: "Desktop", Group: "Desktop", Host: "192.0.2.21", OS: "windows", SSHAlias: "win-offline", PowerMode: "on-demand"},
		{ID: "nas-fnos", Name: "Storage fnOS", Role: "NAS", Group: "NAS", Host: "192.0.2.25", OS: "linux", SSHAlias: "nas-fnos", Tags: []string{"nas"}},
		{ID: "nas-ro", Name: "Closed NAS", Role: "NAS", Group: "NAS", Host: "192.0.2.26", Tags: []string{"nas", "readonly"}},
		{ID: "isolated-host", Name: "Blocked Host", Role: "Desktop", Group: "Desktop", Host: "192.0.2.99", OS: "macos"},
		// Passive / excluded nodes
		{ID: "modem-1", Name: "Modem", Role: "Modem", Group: "Network", Host: "198.51.100.1", Tags: []string{"modem"}},
		{ID: "sw-1", Name: "Switch", Role: "Switch", Group: "Network", Host: "192.0.2.3", Tags: []string{"switch"}},
		{ID: "ap-passive", Name: "Passive AP", Role: "AP", Group: "Network", Host: "192.0.2.4", Tags: []string{"ap"}},
		{ID: "phone-1", Name: "Phone", Role: "Phone", Group: "Client", Host: "192.0.2.50", Tags: []string{"phone"}},
		{ID: "svc-1", Name: "HTTP Probe", Role: "Service", Group: "Monitor", Host: "192.0.2.11:8080", Tags: []string{"service"}},
	}
	site.Normalize()
	syncControlPlanePolicy(site)

	a := &Agent{}
	ctx, cancel := context.WithCancel(context.Background())
	a.life.ctx = ctx
	t.Cleanup(func() {
		cancel()
		a.life.workers.Wait()
	})
	a.life.cfg.DataDir = t.TempDir()
	a.life.site = site
	a.cache.fleetNodes = []FleetNodeTelemetry{
		{ID: "gw1", Online: true},
		{ID: "router-2", Online: true},
		{ID: "linux-ready", Online: true},
		{ID: "linux-uptodate", Online: true},
		{ID: "linux-sudo", Online: true},
		{ID: "mac-ready", Online: true},
		{ID: "win-offline", Online: false},
		{ID: "nas-fnos", Online: true},
		{ID: "nas-ro", Online: true},
		{ID: "isolated-host", Online: true},
	}
	return a, servicesRoutes{a: a}
}

func withOpsAuth(req *http.Request) *http.Request {
	opsTok := &auth.TokenInfo{ID: "tok_ops", Name: "OpsTester", Scopes: []string{auth.ScopeRead, auth.ScopeOps}}
	return req.WithContext(auth.WithDecision(req.Context(), auth.Decision{
		Authenticated: true, Method: "token", Label: opsTok.Name, Token: opsTok,
	}))
}

func withReadAuth(req *http.Request) *http.Request {
	readTok := &auth.TokenInfo{ID: "tok_read", Name: "ReadTester", Scopes: []string{auth.ScopeRead}}
	return req.WithContext(auth.WithDecision(req.Context(), auth.Decision{
		Authenticated: true, Method: "token", Label: readTok.Name, Token: readTok,
	}))
}

func TestUpdatesSudoStepsExactMatch(t *testing.T) {
	for _, tc := range []struct {
		mgr, user, wantRule, wantVerify string
	}{
		{"apt", "opsuser", "opsuser ALL=(root) NOPASSWD: /usr/bin/apt-get --version, /usr/bin/apt-get update, /usr/bin/apt-get -y upgrade", "sudo -n /usr/bin/apt-get --version"},
		{"pacman", "archuser", "archuser ALL=(root) NOPASSWD: /usr/bin/pacman -V, /usr/bin/pacman -Syu --noconfirm", "sudo -n /usr/bin/pacman -V"},
		{"dnf", "feduser", "feduser ALL=(root) NOPASSWD: /usr/bin/dnf --version, /usr/bin/dnf -y upgrade", "sudo -n /usr/bin/dnf --version"},
	} {
		steps := buildSudoSetupSteps(tc.mgr, tc.user)
		if len(steps) != 3 {
			t.Fatalf("%s: want 3 steps, got %+v", tc.mgr, steps)
		}
		if !strings.Contains(steps[0], tc.wantRule) || strings.Contains(steps[0], "NOPASSWD: ALL") {
			t.Fatalf("%s: unexpected sudoers rule: %q", tc.mgr, steps[0])
		}
		if !strings.Contains(steps[1], "visudo -cf /etc/sudoers.d/homelab-updates") {
			t.Fatalf("%s: missing visudo validation step: %q", tc.mgr, steps[1])
		}
		if steps[2] != tc.wantVerify {
			t.Fatalf("%s: verify step got %q want %q", tc.mgr, steps[2], tc.wantVerify)
		}
	}
	// Unsafe usernames fall back to $USER
	badSteps := buildSudoSetupSteps("apt", "root;rm -rf /")
	if !strings.Contains(badSteps[0], "$USER ALL=(root)") {
		t.Fatalf("unsafe username was not sanitized: %q", badSteps[0])
	}
}

func TestUpdatesSweepCacheRefreshAndGuards(t *testing.T) {
	a, h := buildUpdatesTestAgent(t)

	// Auth allowlist verification
	readTok := &auth.TokenInfo{ID: "r", Name: "R", Scopes: []string{auth.ScopeRead}}
	opsTok := &auth.TokenInfo{ID: "o", Name: "O", Scopes: []string{auth.ScopeOps}}
	if !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/updates", readTok) {
		t.Fatal("GET /api/v2/updates must be allowed for ScopeRead")
	}
	if auth.TokenRouteAllowed(http.MethodPost, "/api/v2/updates/upgrade", readTok) {
		t.Fatal("POST /api/v2/updates/upgrade must be denied for ScopeRead")
	}
	if !auth.TokenRouteAllowed(http.MethodPost, "/api/v2/updates/upgrade", opsTok) {
		t.Fatal("POST /api/v2/updates/upgrade must be allowed for ScopeOps")
	}

	var inspectCalls atomic.Int32
	var upgradeMu sync.Mutex
	upgradeCalls := map[string]bool{}
	origDispatch := dispatchUpdatesAction
	t.Cleanup(func() { dispatchUpdatesAction = origDispatch })

	dispatchUpdatesAction = func(_ context.Context, _ *Agent, action string, args map[string]any, _ string) (json.RawMessage, error) {
		host, _ := args["host"].(string)
		if action == "machine.os_inspect" {
			inspectCalls.Add(1)
			switch host {
			case "gw1":
				return json.Marshal(spokeUpdatesInspectPayload{Host: host, OS: "openwrt", Kind: "updates", Manager: "opkg", Permission: "ready", User: "root", UpgradableCount: 1, Items: []UpdatePackageItem{{Name: "curl", Current: "8.1", Target: "8.2"}}})
			case "router-2":
				return json.Marshal(spokeUpdatesInspectPayload{Host: host, OS: "openwrt", Kind: "updates", Manager: "apk", Permission: "ready", User: "root", UpgradableCount: 2, Items: []UpdatePackageItem{{Name: "dnsmasq", Current: "2.89", Target: "2.90"}, {Name: "dropbear", Current: "2024", Target: "2025"}}})
			case "linux-ready":
				return json.Marshal(spokeUpdatesInspectPayload{Host: host, OS: "linux", Kind: "updates", Manager: "apt", Permission: "ready", User: "ubuntu", UpgradableCount: 2, Items: []UpdatePackageItem{{Name: "openssl", Current: "3.0.1", Target: "3.0.2"}, {Name: "git", Current: "2.43", Target: "2.44"}}})
			case "linux-uptodate":
				return json.Marshal(spokeUpdatesInspectPayload{Host: host, OS: "linux", Kind: "updates", Manager: "apt", Permission: "ready", User: "ubuntu", UpgradableCount: 0})
			case "linux-sudo":
				return json.Marshal(spokeUpdatesInspectPayload{Host: host, OS: "linux", Kind: "updates", Manager: "pacman", Permission: "needs_sudo", User: "labuser", UpgradableCount: 3, Items: []UpdatePackageItem{{Name: "linux", Current: "6.12.1", Target: "6.12.3"}}})
			case "mac-ready":
				return json.Marshal(spokeUpdatesInspectPayload{Host: host, OS: "macos", Kind: "updates", Manager: "homebrew", Permission: "ready", User: "dev", UpgradableCount: 1, Items: []UpdatePackageItem{{Name: "ripgrep", Current: "14.0", Target: "14.1"}}})
			case "nas-fnos":
				return json.Marshal(spokeUpdatesInspectPayload{Host: host, OS: "linux", Kind: "updates", Manager: "apt", Permission: "ready", User: "admin", UpgradableCount: 4, Items: []UpdatePackageItem{{Name: "base-files", Current: "12", Target: "12.1"}}})
			default:
				t.Errorf("unexpected inspect call for host %q", host)
				return nil, cp.ErrInvalidArguments
			}
		}
		if action == "machine.upgrade" {
			upgradeMu.Lock()
			confirm, _ := args["confirm"].(bool)
			upgradeCalls[host] = confirm
			upgradeMu.Unlock()
			bigOut := strings.Repeat("U", 40<<10) // 40KB to verify 32KB output cap
			return json.Marshal(spokeUpgradeResultPayload{Host: host, OS: "linux", Manager: "apt", OK: true, Summary: "upgraded cleanly", Output: bigOut, DurationMs: 42})
		}
		return nil, cp.ErrUnknownAction
	}

	// 1. First GET /api/v2/updates sweeps 7 online inspectable hosts (skips offline win-offline, readonly nas-ro, blocked isolated-host, passive hardware).
	rec := httptest.NewRecorder()
	h.handleV2Updates(rec, withReadAuth(httptest.NewRequest(http.MethodGet, "/api/v2/updates", nil)))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v2/updates want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp FleetUpdatesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.OK || resp.Cached {
		t.Fatalf("decode first updates response: err=%v cached=%v body=%s", err, resp.Cached, rec.Body.String())
	}
	if inspectCalls.Load() != 7 {
		t.Fatalf("expected 7 inspect dispatches (skipping offline/readonly/blocked/passive), got %d", inspectCalls.Load())
	}
	byID := make(map[string]HostUpdateStatus, len(resp.Hosts))
	for _, host := range resp.Hosts {
		byID[host.ID] = host
	}
	for _, excluded := range []string{"isolated-host", "modem-1", "sw-1", "ap-passive", "phone-1", "svc-1"} {
		if _, found := byID[excluded]; found {
			t.Fatalf("excluded/blocked host %q leaked into /api/v2/updates", excluded)
		}
	}
	if byID["linux-ready"].Permission != "ready" || !byID["linux-ready"].CanUpgrade || byID["linux-ready"].RiskTier != "safe_1click" {
		t.Fatalf("linux-ready mismatch: %+v", byID["linux-ready"])
	}
	if byID["linux-sudo"].Permission != "needs_sudo" || byID["linux-sudo"].CanUpgrade || len(byID["linux-sudo"].SudoSetupSteps) != 3 {
		t.Fatalf("linux-sudo mismatch: %+v", byID["linux-sudo"])
	}
	if byID["router-2"].RiskTier != "guarded_confirm" || !byID["router-2"].RequiresConfirm || byID["router-2"].Manager != "apk" {
		t.Fatalf("router-2 mismatch: %+v", byID["router-2"])
	}
	if byID["nas-fnos"].RiskTier != "advisory" || byID["nas-fnos"].Permission != "advisory_only" || byID["nas-fnos"].CanUpgrade {
		t.Fatalf("nas-fnos mismatch: %+v", byID["nas-fnos"])
	}
	if byID["nas-ro"].RiskTier != "readonly" || byID["nas-ro"].Permission != "readonly" || byID["nas-ro"].CanUpgrade {
		t.Fatalf("nas-ro mismatch: %+v", byID["nas-ro"])
	}
	if byID["win-offline"].Permission != "offline" || byID["win-offline"].CanUpgrade {
		t.Fatalf("win-offline mismatch: %+v", byID["win-offline"])
	}
	if resp.Summary.TotalHosts != 9 || resp.Summary.OnlineHosts != 8 || resp.Summary.ReadyHosts != 3 || resp.Summary.NeedsSudoHosts != 1 || resp.Summary.GuardedHosts != 2 || resp.Summary.AdvisoryHosts != 1 || resp.Summary.ReadonlyHosts != 1 {
		t.Fatalf("unexpected summary counts: %+v", resp.Summary)
	}

	// 2. Second GET /api/v2/updates hits 5m cache (zero new inspect calls).
	rec = httptest.NewRecorder()
	h.handleV2Updates(rec, withReadAuth(httptest.NewRequest(http.MethodGet, "/api/v2/updates", nil)))
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.Cached {
		t.Fatalf("second GET want cached=true, got %+v", resp)
	}
	if inspectCalls.Load() != 7 {
		t.Fatalf("cached GET should not re-inspect, got %d calls", inspectCalls.Load())
	}

	// 3. ?refresh=1 bypasses cache and re-inspects all 7 online inspectable hosts.
	rec = httptest.NewRecorder()
	h.handleV2Updates(rec, withReadAuth(httptest.NewRequest(http.MethodGet, "/api/v2/updates?refresh=1", nil)))
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || resp.Cached || inspectCalls.Load() != 14 {
		t.Fatalf("refresh=1 should re-inspect 7 hosts: cached=%v calls=%d", resp.Cached, inspectCalls.Load())
	}

	// 4. Guard checks on POST /api/v2/updates/upgrade
	// 4a. Read-only token -> 403
	rec = httptest.NewRecorder()
	h.handleV2UpdatesUpgrade(rec, withReadAuth(httptest.NewRequest(http.MethodPost, "/api/v2/updates/upgrade", bytes.NewBufferString(`{"host":"linux-ready"}`))))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read token upgrade want 403, got %d", rec.Code)
	}
	// 4b. Blocked host -> 403
	rec = httptest.NewRecorder()
	h.handleV2UpdatesUpgrade(rec, withOpsAuth(httptest.NewRequest(http.MethodPost, "/api/v2/updates/upgrade", bytes.NewBufferString(`{"host":"isolated-host"}`))))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("blocked host upgrade want 403, got %d", rec.Code)
	}
	// 4c. Readonly host -> 403
	rec = httptest.NewRecorder()
	h.handleV2UpdatesUpgrade(rec, withOpsAuth(httptest.NewRequest(http.MethodPost, "/api/v2/updates/upgrade", bytes.NewBufferString(`{"host":"nas-ro"}`))))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("readonly host upgrade want 403, got %d", rec.Code)
	}
	// 4d. Advisory host -> 400
	rec = httptest.NewRecorder()
	h.handleV2UpdatesUpgrade(rec, withOpsAuth(httptest.NewRequest(http.MethodPost, "/api/v2/updates/upgrade", bytes.NewBufferString(`{"host":"nas-fnos"}`))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("advisory host upgrade want 400, got %d", rec.Code)
	}
	// 4e. Needs sudo -> 409
	rec = httptest.NewRecorder()
	h.handleV2UpdatesUpgrade(rec, withOpsAuth(httptest.NewRequest(http.MethodPost, "/api/v2/updates/upgrade", bytes.NewBufferString(`{"host":"linux-sudo"}`))))
	if rec.Code != http.StatusConflict {
		t.Fatalf("needs_sudo host upgrade want 409, got %d", rec.Code)
	}
	// 4f. Guarded router without confirm -> 400
	rec = httptest.NewRecorder()
	h.handleV2UpdatesUpgrade(rec, withOpsAuth(httptest.NewRequest(http.MethodPost, "/api/v2/updates/upgrade", bytes.NewBufferString(`{"host":"router-2","confirm":false}`))))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("guarded router without confirm want 400, got %d", rec.Code)
	}

	// 5. Guarded router WITH confirm=true -> 200, async job finishes, output capped at 32KB, cache invalidated for router-2 only.
	rec = httptest.NewRecorder()
	h.handleV2UpdatesUpgrade(rec, withOpsAuth(httptest.NewRequest(http.MethodPost, "/api/v2/updates/upgrade", bytes.NewBufferString(`{"host":"router-2","confirm":true}`))))
	if rec.Code != http.StatusOK {
		t.Fatalf("guarded router with confirm=true want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var trig UpgradeTriggerResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &trig); err != nil || !trig.OK || len(trig.Jobs) != 1 || trig.Jobs[0].Label != "upgrade:router-2" {
		t.Fatalf("unexpected router-2 upgrade response: %s", rec.Body.String())
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		jobs := globalJobStore.list(a.life.cfg.DataDir)
		if len(jobs) > 0 && jobs[0].ID == trig.Jobs[0].ID && jobs[0].Status == "ok" {
			if !strings.Contains(jobs[0].Stdout, "[truncated at 32KB]") {
				t.Fatalf("expected 32KB output cap marker, got len=%d", len(jobs[0].Stdout))
			}
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	upgradeMu.Lock()
	gotConfirm := upgradeCalls["router-2"]
	upgradeMu.Unlock()
	if !gotConfirm {
		t.Fatal("expected machine.upgrade to receive confirm=true for router-2")
	}
	// Next GET /api/v2/updates should re-inspect ONLY router-2 (14 -> 15 calls) and attach lastUpgradeJob.
	rec = httptest.NewRecorder()
	h.handleV2Updates(rec, withReadAuth(httptest.NewRequest(http.MethodGet, "/api/v2/updates", nil)))
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode post-upgrade updates: %v", err)
	}
	if inspectCalls.Load() != 15 {
		t.Fatalf("expected single-host cache invalidation for router-2 (15 calls), got %d", inspectCalls.Load())
	}
	var router2 HostUpdateStatus
	for _, host := range resp.Hosts {
		if host.ID == "router-2" {
			router2 = host
		}
	}
	if router2.LastUpgradeJob == nil || router2.LastUpgradeJob.ID != trig.Jobs[0].ID || router2.LastUpgradeJob.Status != "ok" {
		t.Fatalf("expected router-2 lastUpgradeJob attached, got %+v", router2.LastUpgradeJob)
	}

	// 6. allReady=true launches ONLY online + ready + safe_1click + upgradableCount>0 (linux-ready & mac-ready).
	rec = httptest.NewRecorder()
	h.handleV2UpdatesUpgrade(rec, withOpsAuth(httptest.NewRequest(http.MethodPost, "/api/v2/updates/upgrade", bytes.NewBufferString(`{"allReady":true}`))))
	if rec.Code != http.StatusOK {
		t.Fatalf("allReady upgrade want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	trig = UpgradeTriggerResponse{}
	if err := json.Unmarshal(rec.Body.Bytes(), &trig); err != nil || !trig.OK {
		t.Fatalf("decode allReady response: %v %s", err, rec.Body.String())
	}
	if len(trig.Jobs) != 2 || len(trig.Skipped) != 7 {
		t.Fatalf("expected 2 started jobs (linux-ready, mac-ready) and 7 skipped, got jobs=%+v skipped=%+v", trig.Jobs, trig.Skipped)
	}
	startedHosts := map[string]bool{}
	for _, j := range trig.Jobs {
		startedHosts[j.Host] = true
	}
	if !startedHosts["linux-ready"] || !startedHosts["mac-ready"] {
		t.Fatalf("expected linux-ready and mac-ready started, got %+v", startedHosts)
	}
	// Let background upgrade goroutines finish cleanly before TempDir cleanup.
	time.Sleep(100 * time.Millisecond)

	// 7. Verify audit trail recorded our upgrade guards & triggers.
	page := a.toolbox().audit.query(auditQuery{Category: "controlplane", Until: time.Now().Add(time.Minute).UnixMilli(), Limit: 50})
	if len(page.Events) < 6 {
		t.Fatalf("expected >=6 audit entries for rejected+started upgrades, got %d", len(page.Events))
	}
}
