package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestExistingRouteContracts(t *testing.T) {
	// Ask the mux, never dispatch real system mutations on the test host.
	paths := []string{
		"/api/v1/health",
		"/api/v1/floorplan/pins",
		"/api/v1/ports/history",
		"/api/v1/radios",
		"/api/v1/telemetry",
		"/api/v1/docker/",
		"/api/v1/mihomo/select",
		"/api/v1/mihomo/mode",
		"/api/v1/mihomo/delay",
		"/api/v1/mihomo/connections/close",
		"/api/v1/mihomo/rules/update",
		"/api/v1/nikki/action",
		"/api/v1/nikki/rules",
		"/api/v1/dns/lookup",
		"/api/v1/lan-speed/ping",
		"/api/v1/lan-speed/down",
		"/api/v1/lan-speed/up",
		"/api/v1/speedtest",
		"/api/v1/proxy-speedtest",
		"/api/v1/speedtest/stream",
		"/api/v1/proxy-speedtest/stream",
		"/api/v1/speed-history",
		"/api/v1/ping",
		"/api/v1/clients/alias",
		"/api/v1/dhcp/static",
		"/api/v1/service",
		"/api/v1/system/sqm",
		"/api/v1/system/fan",
		"/api/v1/system/wan-reconnect",
		"/api/v1/system/backup",
		"/api/v1/system/reboot",
		"/api/v1/ip-vendors",
		"/api/v1/ip-vendors/scan",
		"/api/v1/autopilot/status",
		"/api/v1/autopilot/mode",
		"/api/v1/autopilot/probe",
		"/api/v1/autopilot/lane-lock",
		"/api/v1/analytics/traffic",
		"/api/v1/security/radar",
		"/api/v1/clients/audit",
		"/api/v1/files/roots",
		"/api/v1/files/list",
		"/api/v1/files/raw",
		"/api/v1/files/batch-rename",
		"/api/v1/files/delete",
		"/api/v1/files/mkdir",
		"/api/v1/files/move",
		"/api/v1/files/upload",
	}
	m := http.NewServeMux()
	(&Agent{}).registerRoutes(m)
	for _, path := range paths {
		_, pattern := m.Handler(&http.Request{Method: "GET", URL: &url.URL{Path: path}})
		if pattern != path {
			t.Errorf("%s routed to %q", path, pattern)
		}
	}
	if len(paths) != 48 {
		t.Fatal("incomplete 4.0.5 route inventory")
	}
}

func TestOverviewRadiosOnlyUseFreshSuccessfulSample(t *testing.T) {
	a := &Agent{}
	mux := http.NewServeMux()
	(statusRoutes{a}).register(mux)
	read := func(want int) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/radios?cached=1", nil))
		var body struct {
			OK      bool
			Radios  []RadioTelemetry
			History json.RawMessage
		}
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &body) != nil ||
			body.OK != (want > 0) || body.Radios == nil || len(body.Radios) != want || body.History != nil {
			t.Fatalf("unexpected summary: %s", rec.Body.String())
		}
	}
	read(0)
	a.wireless.cachedRadios = []RadioTelemetry{{Iface: "wl0", Band: "5 GHz", StrongestDbm: -55, CoChannelExternal: 4}}
	a.wireless.radiosSampled = time.Now()
	read(1)
	a.wireless.radiosChecked = time.Now() // Recent failed collection must not refresh an old sample.
	a.wireless.radiosSampled = time.Now().Add(-11 * time.Minute)
	read(0)
}
