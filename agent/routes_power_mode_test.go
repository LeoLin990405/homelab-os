package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	"homelab-agent/internal/model"
)

func TestPowerModeStatusAndAlertSuppression(t *testing.T) {
	dir := t.TempDir()
	site := &config.SiteConfig{
		FleetNodes: []config.FleetNodeConfig{
			{ID: "flash", Name: "All-Flash NAS", Host: "192.0.2.10", Tags: []string{"nas", "all-flash"}},
			{ID: "ha500", Name: "HA500", Host: "192.0.2.11", Tags: []string{"nas"}},
			{ID: "leo-01", Name: "K3s-A", Host: "192.0.2.21", MAC: "02:00:00:00:00:01", SleepMethod: "k3s-s5", PowerMode: "always-on"},
			{ID: "n305", Name: "N305", Host: "192.0.2.24", MAC: "02:00:00:00:00:04", WolMAC: "02:00:00:00:00:44", SleepMethod: "win-s3", PowerMode: "always-on"},
			{ID: "m4a", Name: "M4a", Host: "192.0.2.25", SleepMethod: "macos-lowpower", PowerMode: "always-on"},
		},
		PowerProfiles: &config.PowerProfilesConfig{
			DefaultMode: "full",
			NASSpindown: []config.NASSpindownConfig{
				{Host: "ha500", LowPowerIdleMinutes: 10, FullIdleMinutes: 30, LowPowerStopDockers: []string{"paperless"}},
			},
		},
	}

	ctx, cancel := context.WithCancel(context.Background())
	a := &Agent{}
	a.life.ctx = ctx
	a.life.cfg.DataDir = dir
	a.life.site = site
	t.Cleanup(func() {
		cancel()
		a.life.workers.Wait()
	})
	a.cache.fleetNodes = []FleetNodeTelemetry{
		{ID: "flash", Name: "All-Flash NAS", Online: true, Tags: []string{"nas", "all-flash"}},
		{ID: "ha500", Name: "HA500", Online: true, Tags: []string{"nas"}},
		{ID: "leo-01", Name: "K3s-A", Online: false, SleepMethod: "k3s-s5"},
		{ID: "n305", Name: "N305", Online: true, SleepMethod: "win-s3", WolMAC: "02:00:00:00:00:44"},
		{ID: "m4a", Name: "M4a", Online: true, SleepMethod: "macos-lowpower"},
	}
	a.cache.spoke = &model.SpokeSnapshot{
		Source: "m4a",
		NAS: []model.SpokeNASSnapshot{
			{Profile: "flash", Name: "All-Flash NAS", Online: true, Disks: []model.SpokeNASDisk{{Name: "nvme0n1", PowerState: "nvme"}}},
			{Profile: "ha500", Name: "HA500", Online: true, Disks: []model.SpokeNASDisk{
				{Name: "sda", PowerState: "active/idle"},
				{Name: "sdc", PowerState: "standby"},
			}},
		},
	}

	// Default full mode keeps leo-01 always-on.
	effFull := applyGlobalPowerModeToFleet(dir, site, site.FleetNodes)
	if effFull[2].PowerMode != "always-on" {
		t.Fatalf("expected leo-01 always-on in full mode, got %q", effFull[2].PowerMode)
	}

	// Persisting low-power dynamically turns elastic sleep nodes into on-demand (while keeping macos-lowpower always-on).
	if err := globalPowerModeStore.save(dir, persistedPowerModeState{Mode: PowerModeLowPower}); err != nil {
		t.Fatalf("save low-power: %v", err)
	}
	effLow := applyGlobalPowerModeToFleet(dir, site, site.FleetNodes)
	if effLow[2].PowerMode != "on-demand" || effLow[3].PowerMode != "on-demand" {
		t.Fatalf("expected elastic nodes on-demand in low-power mode, got %q / %q", effLow[2].PowerMode, effLow[3].PowerMode)
	}
	if effLow[4].PowerMode != "always-on" {
		t.Fatalf("expected macos-lowpower m4a to remain always-on, got %q", effLow[4].PowerMode)
	}

	// Verify token RBAC allowlist for /api/v2/power-mode endpoints.
	readTok := &auth.TokenInfo{ID: "r1", Scopes: []string{auth.ScopeRead}}
	opsTok := &auth.TokenInfo{ID: "o1", Scopes: []string{auth.ScopeOps}}
	if !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/power-mode", readTok) {
		t.Fatal("GET /api/v2/power-mode must allow ScopeRead")
	}
	if auth.TokenRouteAllowed(http.MethodPost, "/api/v2/power-mode/apply", readTok) {
		t.Fatal("POST /api/v2/power-mode/apply must deny ScopeRead")
	}
	if !auth.TokenRouteAllowed(http.MethodPost, "/api/v2/power-mode/apply", opsTok) {
		t.Fatal("POST /api/v2/power-mode/apply must allow ScopeOps")
	}

	// Verify GET /api/v2/power-mode summarizes HDD standby and All-Flash NAS accurately.
	h := servicesRoutes{a: a}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v2/power-mode", nil)
	h.handleV2PowerMode(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v2/power-mode status=%d body=%s", rec.Code, rec.Body.String())
	}
	var payload PowerModeResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode power-mode: %v", err)
	}
	if payload.Mode != PowerModeLowPower || payload.ElasticTotal != 3 || payload.HDDTotal != 2 || payload.HDDStandby != 1 || payload.HDDActive != 1 {
		t.Fatalf("unexpected power-mode summary: %+v", payload)
	}

	// Verify POST /api/v2/power-mode/apply enforces confirm=true and sends WoL to WolMAC in full mode.
	var woken []string
	a.sub.policy6 = &policy6State{
		wolLast: map[string]time.Time{},
		sendWOL: func(mac net.HardwareAddr) error {
			woken = append(woken, mac.String())
			return nil
		},
	}
	// Reject without confirm
	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodPost, "/api/v2/power-mode/apply", bytes.NewBufferString(`{"mode":"full","confirm":false}`))
	req2 = req2.WithContext(auth.WithDecision(req2.Context(), auth.Decision{AuthEnabled: false, Label: "test"}))
	h.handleV2PowerModeApply(rec2, req2)
	if rec2.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without confirm, got %d", rec2.Code)
	}

	// Switch to full mode with confirm=true wakes offline leo-01 via 3x WoL burst.
	resFull, err := applyPowerMode(context.Background(), a, PowerModeApplyRequest{Mode: PowerModeFull, Confirm: true}, "test")
	if err != nil {
		t.Fatalf("apply full mode: %v", err)
	}
	if resFull.Mode != PowerModeFull || len(woken) != 3 || woken[0] != "02:00:00:00:00:01" {
		t.Fatalf("expected 3x WoL to leo-01, got mode=%s woken=%v", resFull.Mode, woken)
	}
}
