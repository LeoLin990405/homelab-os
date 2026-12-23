package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	"homelab-agent/internal/policy"
)

func newTestPolicy6Agent(t *testing.T) *Agent {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	a := &Agent{
		life: agentLifecycle{
			cfg:    Config{DataDir: t.TempDir()},
			ctx:    ctx,
			cancel: cancel,
		},
		clients: agentClientIdentity{
			macToIPv4: map[string]string{"02:00:00:00:1E:04": "192.0.2.184"},
		},
	}
	a.sub.policy6 = newPolicy6State(a)
	t.Cleanup(func() {
		cancel()
		a.life.workers.Wait()
	})
	return a
}

func TestBuildMagicPacketAndWOLRoute(t *testing.T) {
	hw, err := net.ParseMAC("02:00:00:00:02:92")
	if err != nil {
		t.Fatal(err)
	}
	pkt := policy.BuildMagicPacket(hw)
	if len(pkt) != 102 {
		t.Fatalf("len=%d want 102", len(pkt))
	}
	for i := 0; i < 6; i++ {
		if pkt[i] != 0xff {
			t.Fatalf("header byte %d=%x want 0xff", i, pkt[i])
		}
	}
	for i := 0; i < 16; i++ {
		if !bytes.Equal(pkt[6+i*6:12+i*6], hw) {
			t.Fatalf("rep %d mismatch", i)
		}
	}

	a := newTestPolicy6Agent(t)
	var sentMAC string
	a.sub.policy6.sendWOL = func(mac net.HardwareAddr) error {
		sentMAC = mac.String()
		return nil
	}
	mux := http.NewServeMux()
	(policy6Routes{deps: agentPolicyDeps{a}}).register(mux)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/clients/wol", bytes.NewBufferString(`{"mac":"02:00:00:00:02:92","name":"MacBook"}`))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != http.StatusOK || sentMAC != "02:00:00:00:02:92" {
		t.Fatalf("wol code=%d mac=%q body=%s", w.Code, sentMAC, w.Body.String())
	}

	wRate := httptest.NewRecorder()
	mux.ServeHTTP(wRate, httptest.NewRequest(http.MethodPost, "/api/v1/clients/wol", bytes.NewBufferString(`{"mac":"02:00:00:00:02:92"}`)))
	if wRate.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 on immediate repeat WOL, got %d", wRate.Code)
	}

	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/clients/wol", bytes.NewBufferString(`{"mac":"ff:ff:ff:ff:ff:ff"}`))
	wBad := httptest.NewRecorder()
	mux.ServeHTTP(wBad, reqBad)
	if wBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for broadcast MAC, got %d", wBad.Code)
	}
}

func TestDeviceControlAndZoneFirewallCRUD(t *testing.T) {
	a := newTestPolicy6Agent(t)
	a.sub.policy6.command = mockDeviceCommand
	a.sub.policy6.applyZBF = func(_ context.Context, rules []ZoneFirewallRule, _ []string) (bool, string, map[string]bool) {
		enforced := map[string]bool{}
		for _, r := range rules {
			enforced[r.ID] = r.Enabled
		}
		return true, "mock-nft-ok", enforced
	}
	mux := http.NewServeMux()
	(policy6Routes{deps: agentPolicyDeps{a}}).register(mux)

	body := `{"action":"upsert","device":{"mac":"02:00:00:00:1e:04","name":"Study Phone","ip":"192.0.2.184","downMbps":10,"upMbps":2,"scheduleEnabled":true,"weekdayStart":"22:30","weekdayEnd":"07:00","weekendStart":"23:30","weekendEnd":"07:30","dailyQuotaGb":2,"quotaAction":"throttle_1m","enabled":true}}`
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/v1/policy/device-control", bytes.NewBufferString(body)))
	if w.Code != http.StatusOK {
		t.Fatalf("upsert code=%d body=%s", w.Code, w.Body.String())
	}

	w2 := httptest.NewRecorder()
	mux.ServeHTTP(w2, httptest.NewRequest(http.MethodPost, "/api/v1/policy/device-control", bytes.NewBufferString(`{"action":"override30m","mac":"02:00:00:00:1e:04"}`)))
	if w2.Code != http.StatusOK {
		t.Fatalf("override code=%d body=%s", w2.Code, w2.Body.String())
	}

	w3 := httptest.NewRecorder()
	mux.ServeHTTP(w3, httptest.NewRequest(http.MethodGet, "/api/v1/policy/device-control", nil))
	var gotDev struct {
		Devices []DevicePolicyRecord `json:"devices"`
	}
	if err := json.Unmarshal(w3.Body.Bytes(), &gotDev); err != nil || len(gotDev.Devices) != 1 || gotDev.Devices[0].OverrideUntil == 0 {
		t.Fatalf("get devices failed: %+v", gotDev)
	}

	wZ := httptest.NewRecorder()
	mux.ServeHTTP(wZ, httptest.NewRequest(http.MethodPost, "/api/v1/policy/zones", bytes.NewBufferString(`{"action":"add","rule":{"srcZone":"iot","dstZone":"external","name":"Block telemetry","action":"block","protoPort":"TCP 443"}}`)))
	if wZ.Code != http.StatusOK {
		t.Fatalf("zone add code=%d body=%s", wZ.Code, wZ.Body.String())
	}
	var zResp struct {
		Rules []ZoneFirewallRule `json:"rules"`
	}
	_ = json.Unmarshal(wZ.Body.Bytes(), &zResp)
	customID := zResp.Rules[len(zResp.Rules)-1].ID

	wDelBuiltin := httptest.NewRecorder()
	mux.ServeHTTP(wDelBuiltin, httptest.NewRequest(http.MethodPost, "/api/v1/policy/zones", bytes.NewBufferString(`{"action":"delete","id":"zbf-iot-int-drop"}`)))
	if wDelBuiltin.Code != http.StatusForbidden {
		t.Fatalf("expected 403 deleting builtin rule, got %d", wDelBuiltin.Code)
	}

	wDelCustom := httptest.NewRecorder()
	mux.ServeHTTP(wDelCustom, httptest.NewRequest(http.MethodPost, "/api/v1/policy/zones", bytes.NewBufferString(`{"action":"delete","id":"`+customID+`"}`)))
	if wDelCustom.Code != http.StatusOK {
		t.Fatalf("expected 200 deleting custom rule, got %d", wDelCustom.Code)
	}
}
