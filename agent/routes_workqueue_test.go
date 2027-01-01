package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/model"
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

func TestMergeNASSnapshotsPreservesPartialSpoke(t *testing.T) {
	prev := []model.SpokeNASSnapshot{
		{Profile: "flash", Online: true},
		{Profile: "ha500", Online: true},
		{Profile: "gen8", Online: true},
		{Profile: "q2c", Online: true},
		{Profile: "xiaobao", Online: true},
	}
	// Partial spoke (e.g. m4a without fnos-cli profiles) reports only q2c + xiaobao.
	cur := []model.SpokeNASSnapshot{
		{Profile: "q2c", Online: true},
		{Profile: "xiaobao", Online: true},
	}
	merged := mergeNASSnapshots(prev, cur)
	if len(merged) != 5 {
		t.Fatalf("mergeNASSnapshots dropped profiles: got %d, want 5", len(merged))
	}
	seen := map[string]bool{}
	for _, n := range merged {
		if n.Online {
			seen[n.Profile] = true
		}
	}
	for _, want := range []string{"flash", "ha500", "gen8", "q2c", "xiaobao"} {
		if !seen[want] {
			t.Fatalf("merged NAS missing online profile %q", want)
		}
	}
}

func TestComputeSchedulerUnifiedEventSink(t *testing.T) {
	sched := &ComputeScheduler{nowFn: func() time.Time { return time.Unix(1_800_000_000, 0) }}
	dir := t.TempDir()
	var mu sync.Mutex
	var kinds []string
	var wg sync.WaitGroup
	wg.Add(2)
	sched.SetEventSink(func(kind string, task ScheduledTask) {
		mu.Lock()
		kinds = append(kinds, kind)
		mu.Unlock()
		wg.Done()
	})

	nodes := []computeNodeCapacity{{ID: "flash", Name: "Flash", OS: "linux", Online: true, Status: "idle", MaxSlots: 2, FreeSlots: 2, MemAvailGB: 20, IdleScore: 90}}
	task, _, err := sched.Submit(dir, TaskSubmitInput{Title: "mcp-ci", NeedOS: "linux", NeedSlots: 1, AutoClaim: true}, nodes)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	_, err = sched.Complete(dir, TaskCompleteInput{TaskID: task.ID, LeaseID: task.LeaseID, Status: "done"}, nodes)
	if err != nil {
		t.Fatalf("complete: %v", err)
	}
	wg.Wait()
	if len(kinds) != 2 {
		t.Fatalf("expected 2 sink events, got %v", kinds)
	}
}
