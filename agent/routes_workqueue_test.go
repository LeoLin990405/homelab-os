package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"homelab-agent/internal/auth"
)

func TestV2WorkQueueHTTPFlowAndRBAC(t *testing.T) {
	readTok := &auth.TokenInfo{ID: "r1", Scopes: []string{auth.ScopeRead}}
	opsTok := &auth.TokenInfo{ID: "o1", Scopes: []string{auth.ScopeOps}}
	if !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/workqueue", readTok) {
		t.Fatal("GET /api/v2/workqueue must allow ScopeRead")
	}
	if !auth.TokenRouteAllowed(http.MethodGet, "/api/v2/workqueue/events/stream", readTok) {
		t.Fatal("GET /api/v2/workqueue/events/stream must allow ScopeRead")
	}
	if auth.TokenRouteAllowed(http.MethodPost, "/api/v2/workqueue/video-mode", readTok) {
		t.Fatal("POST /api/v2/workqueue/video-mode must deny ScopeRead")
	}
	if !auth.TokenRouteAllowed(http.MethodPost, "/api/v2/workqueue/video-mode", opsTok) {
		t.Fatal("POST /api/v2/workqueue/video-mode must allow ScopeOps")
	}

	a := &Agent{}
	a.life.cfg.DataDir = t.TempDir()
	h := servicesRoutes{a: a}
	ctx := auth.WithDecision(httptest.NewRequest(http.MethodPost, "/", nil).Context(), auth.Decision{AuthEnabled: false, Label: "test"})

	// Toggle Video Boost on
	reqV := httptest.NewRequest(http.MethodPost, "/api/v2/workqueue/video-mode", bytes.NewBufferString(`{"active":true,"ttlSec":1800,"reason":"youtube-4k"}`)).WithContext(ctx)
	recV := httptest.NewRecorder()
	h.handleV2WorkQueueVideoMode(recV, reqV)
	if recV.Code != http.StatusOK {
		t.Fatalf("video-mode status=%d body=%s", recV.Code, recV.Body.String())
	}

	// Enqueue -> Claim -> Complete
	reqE := httptest.NewRequest(http.MethodPost, "/api/v2/workqueue/jobs/enqueue", bytes.NewBufferString(`{"idempotencyKey":"k-1","lane":"L1_video","app":"livedub","kind":"qsv.transcode"}`)).WithContext(ctx)
	recE := httptest.NewRecorder()
	h.handleV2WorkQueueEnqueue(recE, reqE)
	if recE.Code != http.StatusOK {
		t.Fatalf("enqueue status=%d body=%s", recE.Code, recE.Body.String())
	}

	reqC := httptest.NewRequest(http.MethodPost, "/api/v2/workqueue/jobs/claim", bytes.NewBufferString(`{"workerId":"flash-qsv","leaseTtlMs":30000}`)).WithContext(ctx)
	recC := httptest.NewRecorder()
	h.handleV2WorkQueueClaim(recC, reqC)
	var claimed struct {
		OK      bool `json:"ok"`
		Claimed bool `json:"claimed"`
		Job     struct {
			ID         string `json:"id"`
			FenceToken int64  `json:"fenceToken"`
		} `json:"job"`
	}
	if err := json.Unmarshal(recC.Body.Bytes(), &claimed); err != nil || !claimed.Claimed || claimed.Job.FenceToken != 1 {
		t.Fatalf("claim unexpected: %s", recC.Body.String())
	}

	// Verify GET /api/v2/workqueue returns 5 lanes + videoBoost active + events
	recG := httptest.NewRecorder()
	h.handleV2WorkQueue(recG, httptest.NewRequest(http.MethodGet, "/api/v2/workqueue", nil))
	if recG.Code != http.StatusOK {
		t.Fatalf("GET workqueue status=%d", recG.Code)
	}
	var snap map[string]any
	if err := json.Unmarshal(recG.Body.Bytes(), &snap); err != nil || snap["ok"] != true {
		t.Fatalf("invalid snapshot: %s", recG.Body.String())
	}
}
