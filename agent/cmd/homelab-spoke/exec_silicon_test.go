package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestProbeM4aAndNucBoxSiliconEndpoints(t *testing.T) {
	m4aSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "node": "m4a", "rss_mb": 4680.0,
			"silicon_pool": map[string]any{"hardCeilingMb": 14336, "totalCommittedMb": 9496},
		})
	}))
	defer m4aSrv.Close()

	selftestCalled := false
	nucSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/media/selftest" && r.Method == http.MethodPost {
			selftestCalled = true
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "preferredCodec": "h264_vaapi", "bestFps1080p": 50.8})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok": true, "service": "homelab-qsv-media",
			"hardware": map[string]any{"driAvailable": true},
		})
	}))
	defer nucSrv.Close()

	uM4a, _ := url.Parse(m4aSrv.URL)
	// Test direct hostPort fallback by passing explicit localhost test server
	resM4a := probeM4aSmallModelHubWithTarget(context.Background(), uM4a.Host)
	if online, _ := resM4a["online"].(bool); !online {
		t.Fatalf("expected m4a online, got %+v", resM4a)
	}

	uNuc, _ := url.Parse(nucSrv.URL)
	resNuc := probeNucBoxQSVWithTarget(context.Background(), uNuc.Host, true)
	if online, _ := resNuc["online"].(bool); !online || !selftestCalled {
		t.Fatalf("expected nucbox online with selftest called, got res=%+v selftest=%v", resNuc, selftestCalled)
	}
}
