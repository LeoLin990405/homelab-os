package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"homelab-agent/internal/config"
	"homelab-agent/internal/store"
)

func TestFloorplanConfigAndSurveyCaptureLifecycle(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	sampleCalls := 0
	samples := []int{-51, -54, -52}
	a := &Agent{
		life: agentLifecycle{
			cfg:  Config{DataDir: dir},
			site: &config.SiteConfig{APNodes: []config.APNode{{ID: "ap-main", IP: "192.0.2.2"}, {ID: "ap-node", IP: "192.0.2.3", IsMesh: true}}},
		},
		sub: agentSubsystems{
			db: st,
		},
		cache: agentTelemetryCaches{
			cachedClients: []ClientTelemetry{
				{MAC: "02:00:00:00:01:01", IP: "192.0.2.130", Alias: "Test Phone", Online: true, Band: "5g", SSID: "LabWiFi (5G)", UplinkNode: "ap-main"},
				{MAC: "02:00:00:00:01:02", IP: "192.0.2.137", Alias: "Test Handset", Online: true, Band: "5g", SSID: "AP-Node Mesh", UplinkNode: "ap-node"},
				{MAC: "02:00:00:00:01:03", IP: "192.0.2.119", Alias: "Lab Host", Online: true, Band: "wired", SSID: "有线直连 (ETH)", UplinkNode: "router"},
			},
		},
		wireless: agentWirelessState{
			cachedRadios: []RadioTelemetry{
				{Iface: "wl0", Band: "5 GHz", TxPowerDbm: 31},
				{Iface: "wl1", Band: "2.4 GHz", TxPowerDbm: 28},
			},
			apClients: map[string]apClientInfo{
				"02:00:00:00:01:01": {Ifname: "wl0", UplinkNode: "ap-main", Band: "5g", SSID: "LabWiFi (5G)", Online: true, SignalDbm: -52},
				"02:00:00:00:01:02": {Ifname: "wl5", UplinkNode: "ap-node", Band: "5g", SSID: "AP-Node Mesh", Online: true, SignalDbm: -48},
			},
			sampleAPStation: func(_ context.Context, ifname, mac string) (apStationSample, bool) {
				if ifname != "wl0" || mac != "02:00:00:00:01:01" {
					return apStationSample{}, false
				}
				v := samples[sampleCalls%len(samples)]
				sampleCalls++
				return apStationSample{RSSIDbm: v, NoiseDbm: -96, SNRDb: v + 96, TxPowerDbm: 31, SSID: "LabWiFi"}, true
			},
		},
	}
	mux := http.NewServeMux()
	(floorplanRoutes{a}).register(mux)

	// 1. Unmatched Tailscale IP -> 409 select_client
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/floorplan/surveys/capture", bytes.NewBufferString(`{"x":5200,"y":7000}`))
	req.RemoteAddr = "100.64.0.124:55555"
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !bytes.Contains(rec.Body.Bytes(), []byte("select_client")) {
		t.Fatalf("expected 409 select_client for tailscale IP, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. Mesh AP-Node client (even with stale signalDbm) -> 409 bedroom_ap
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/floorplan/surveys/capture", bytes.NewBufferString(`{"x":8600,"y":2200,"clientMac":"02:00:00:00:01:02"}`))
	req.RemoteAddr = "192.0.2.137:55555"
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict || !bytes.Contains(rec.Body.Bytes(), []byte("bedroom_ap")) {
		t.Fatalf("expected 409 bedroom_ap for AP-Node client, got %d %s", rec.Code, rec.Body.String())
	}

	// 3. Auto-matched Test Phone on wl0 -> 200 with median RSSI (-52)
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/floorplan/surveys/capture", bytes.NewBufferString(`{"x":5200,"y":7000}`))
	req.RemoteAddr = "192.0.2.130:55555"
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 capture, got %d %s", rec.Code, rec.Body.String())
	}
	var capResp struct {
		OK     bool                     `json:"ok"`
		Survey store.FloorplanSurveyRow `json:"survey"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &capResp); err != nil || !capResp.OK {
		t.Fatalf("bad capture response: %v %s", err, rec.Body.String())
	}
	if capResp.Survey.RSSIDbm != -52 || capResp.Survey.Band != "5g" || capResp.Survey.Ifname != "wl0" || capResp.Survey.TxPowerDbm != 31 {
		t.Fatalf("unexpected captured survey: %+v", capResp.Survey)
	}

	// 4. GET /api/v1/floorplan/config returns saved survey & tx powers
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/floorplan/config", nil))
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(capResp.Survey.ID)) {
		t.Fatalf("expected config with saved survey, got %d %s", rec.Code, rec.Body.String())
	}

	// 5. Mark moved marks survey stale
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/floorplan/surveys/mark-moved", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("mark-moved failed: %d %s", rec.Code, rec.Body.String())
	}
	list, _ := st.ListFloorplanSurveys(context.Background())
	if len(list) != 1 || !list[0].Stale {
		t.Fatalf("expected survey marked stale, got %+v", list)
	}

	// 6. Delete single survey
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/v1/floorplan/surveys?id="+capResp.Survey.ID, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("delete survey failed: %d %s", rec.Code, rec.Body.String())
	}
	list, _ = st.ListFloorplanSurveys(context.Background())
	if len(list) != 0 {
		t.Fatalf("expected 0 surveys after delete, got %+v", list)
	}
}
