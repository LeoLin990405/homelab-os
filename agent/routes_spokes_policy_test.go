package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"homelab-agent/internal/config"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/model"
)

func TestBuildSpokePolicyAndHeartbeatEndpoint(t *testing.T) {
	site := config.Default()
	site.ControlPlane = &config.ControlPlaneConfig{
		BlockedHosts:    []string{"isolated-host"},
		AllowedEgoNodes: []string{"mac-1", "win-1"},
		NASProfiles:     []string{"nas-1", "nas-2"},
		KnowledgeHost:   "nas-1",
		ThermalDefault:  "mac-1",
	}
	site.FleetNodes = []config.FleetNodeConfig{
		{ID: "router-1", Name: "Router", Host: "192.0.2.1", OS: "openwrt", SSHAlias: "router-1-direct", Sweep: true},
		{ID: "win-1", Name: "Win Box", Host: "192.0.2.10", OS: "windows", Sweep: true},
		{ID: "isolated-host", Name: "Blocked", Host: "192.0.2.99", OS: "macos", Sweep: true},
		{ID: "mac-1", Name: "Mac Mini", Host: "192.0.2.20", OS: "macos"},
	}
	site.Normalize()

	pol := buildSpokePolicy(site)
	if len(pol.BlockedHosts) != 1 || pol.BlockedHosts[0] != "isolated-host" {
		t.Fatalf("unexpected blockedHosts: %+v", pol.BlockedHosts)
	}
	if len(pol.SweepHosts) != 2 || pol.SweepHosts[0] != "router-1" || pol.SweepHosts[1] != "win-1" {
		t.Fatalf("expected isolated-host excluded from sweepHosts, got %+v", pol.SweepHosts)
	}
	if got := pol.HostTargets["router-1"]; got.SSHTarget != "router-1-direct" || got.OS != "openwrt" {
		t.Fatalf("unexpected router-1 target: %+v", got)
	}
	if got := pol.HostTargets["win-1"]; got.SSHTarget != "win-1" || got.OS != "windows" {
		t.Fatalf("unexpected win-1 target: %+v", got)
	}
	if _, exists := pol.HostTargets["isolated-host"]; exists {
		t.Fatal("blocked host should not appear in hostTargets")
	}

	// Verify syncControlPlanePolicy wires site.ControlPlane into controlplane package
	syncControlPlanePolicy(site)
	t.Cleanup(func() { cp.SetPolicy(nil, nil) })
	if !cp.IsBlockedHost("isolated-host") || cp.IsBlockedHost("mac-1") {
		t.Fatal("controlplane policy not synced from SiteConfig")
	}

	// Verify /api/v2/spokes/heartbeat returns synced policy and registers spoke
	a := &Agent{}
	a.life.site = site
	h := servicesRoutes{a: a}
	req := httptest.NewRequest(http.MethodGet, "/api/v2/spokes/heartbeat?spokeId=mac-1&caps=ops,thermal&priority=10", nil)
	rec := httptest.NewRecorder()
	h.handleV2SpokeHeartbeat(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("heartbeat HTTP %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK     bool              `json:"ok"`
		Policy model.SpokePolicy `json:"policy"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || !resp.OK {
		t.Fatalf("invalid heartbeat JSON: %v %s", err, rec.Body.String())
	}
	if resp.Policy.KnowledgeHost != "nas-1" || len(resp.Policy.HostTargets) != 3 {
		t.Fatalf("unexpected heartbeat policy payload: %+v", resp.Policy)
	}
	if sp := a.actionBus().Spokes(); len(sp) != 1 || sp[0].ID != "mac-1" {
		t.Fatalf("heartbeat did not register spoke: %+v", sp)
	}
}
