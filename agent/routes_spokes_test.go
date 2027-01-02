package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/model"
)

func TestSpokeScopeAndIngestSummaryRoundtrip(t *testing.T) {
	readTok := &auth.TokenInfo{ID: "t1", Name: "r", Scopes: []string{auth.ScopeRead}}
	spokeTok := &auth.TokenInfo{ID: "t2", Name: "s", Scopes: []string{auth.ScopeSpoke}}
	opsTok := &auth.TokenInfo{ID: "t3", Name: "o", Scopes: []string{auth.ScopeOps}}

	if auth.TokenRouteAllowed(http.MethodPost, "/api/v1/spokes/ingest", readTok) {
		t.Fatal("read-only token must not be allowed to POST /api/v1/spokes/ingest")
	}
	if !auth.TokenRouteAllowed(http.MethodPost, "/api/v1/spokes/ingest", spokeTok) {
		t.Fatal("spoke token should be allowed to POST /api/v1/spokes/ingest")
	}
	if !auth.TokenRouteAllowed(http.MethodPost, "/api/v1/spokes/ingest", opsTok) {
		t.Fatal("ops token should be allowed to POST /api/v1/spokes/ingest")
	}
	if !auth.TokenRouteAllowed(http.MethodGet, "/api/v1/spokes/summary", readTok) {
		t.Fatal("read token should be allowed to GET /api/v1/spokes/summary")
	}

	dir := t.TempDir()
	a := &Agent{}
	a.life.cfg.DataDir = dir
	h := servicesRoutes{a: a}

	payload := model.SpokeSnapshot{
		Source:        "m5",
		UpdatedAt:     time.Now().Add(-5 * time.Second).UnixMilli(),
		StaleAfterSec: 180,
		NAS:           []model.SpokeNASSnapshot{{Profile: "ha500", Online: true, DockerAvailable: true, DockerRunning: 16, DockerTotal: 16}},
		K3s:           &model.SpokeK3sSnapshot{Online: true, NodeCount: 3, ReadyNodes: 3, TotalPods: 118, RunningPods: 85, UnhealthyCount: 33},
	}
	raw, _ := json.Marshal(payload)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/spokes/ingest", bytes.NewReader(raw))
	rec := httptest.NewRecorder()
	h.handleSpokesIngest(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 ingest, got %d: %s", rec.Code, rec.Body.String())
	}

	rec2 := httptest.NewRecorder()
	h.handleSpokesSummary(rec2, httptest.NewRequest(http.MethodGet, "/api/v1/spokes/summary", nil))
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 summary, got %d", rec2.Code)
	}
	var sum struct {
		Available bool                 `json:"available"`
		Spoke     *model.SpokeSnapshot `json:"spoke"`
	}
	if err := json.Unmarshal(rec2.Body.Bytes(), &sum); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if !sum.Available || sum.Spoke == nil || sum.Spoke.Stale || len(sum.Spoke.NAS) != 1 || sum.Spoke.K3s.NodeCount != 3 {
		t.Fatalf("unexpected summary: %+v", sum)
	}

	// Verify disk persistence and stale calculation
	a2 := &Agent{}
	a2.life.cfg.DataDir = dir
	a2.loadSpokeCache()
	if a2.cache.spoke == nil || a2.cache.spoke.Source != "m5" {
		t.Fatalf("expected spoke cache restored from disk, got %+v", a2.cache.spoke)
	}
	stale := a2.cache.spoke.WithFreshness(time.Now().Add(10 * time.Minute))
	if !stale.Stale {
		t.Fatal("expected snapshot older than TTL to be marked stale")
	}
	a.life.workers.Wait()
	time.Sleep(15 * time.Millisecond)
}

func TestMergeKnowledgeSnapshot(t *testing.T) {
	prev := &model.SpokeKnowledgeSnapshot{
		Memfw:  &model.SpokeMemfwStatus{Available: true, Memories: 1862, PendingCandidates: 144, Sessions: 15199},
		QMD:    &model.SpokeQMDStatus{Available: true, ActiveDocs: 42274, VectorDocs: 41301, CoveragePct: 98.4},
		Qdrant: &model.SpokeQdrantStatus{Online: true, Points: 1862},
	}
	// Secondary/primary spoke without local memfw vault reports only HA500 QMD + authoritative rows
	cur := &model.SpokeKnowledgeSnapshot{
		Memfw:  &model.SpokeMemfwStatus{Available: true, AuthoritativeRows: 2257},
		QMD:    &model.SpokeQMDStatus{Available: true, ActiveDocs: 42300, VectorDocs: 41400, CoveragePct: 98.6},
		Qdrant: &model.SpokeQdrantStatus{Online: true, Points: 1865},
	}
	merged := mergeKnowledgeSnapshot(prev, cur)
	if merged.Memfw.Memories != 1862 || merged.Memfw.AuthoritativeRows != 2257 {
		t.Fatalf("expected merged memfw to keep 1862 memories and update authRows=2257, got %+v", merged.Memfw)
	}
	if merged.QMD.ActiveDocs != 42300 || merged.Qdrant.Points != 1865 {
		t.Fatalf("expected fresh QMD/Qdrant to win, got qmd=%+v qdrant=%+v", merged.QMD, merged.Qdrant)
	}
}

func TestFleetOfflineDebounce(t *testing.T) {
	a := &Agent{}
	// First probe: vps-bwg online, nucbox offline since boot
	r1 := a.debounceFleetNodesLocked([]FleetNodeTelemetry{
		{ID: "vps-bwg", Online: true, Host: "198.51.100.10"},
		{ID: "nucbox", Online: false, Host: "198.51.100.11"},
	})
	a.cache.fleetNodes = r1
	if !r1[0].Online || r1[1].Online {
		t.Fatalf("first probe unexpected: %+v", r1)
	}

	// Second probe: single transient failure on vps-bwg should stay online (debounced)
	r2 := a.debounceFleetNodesLocked([]FleetNodeTelemetry{
		{ID: "vps-bwg", Online: false, Host: "198.51.100.10"},
		{ID: "nucbox", Online: false, Host: "198.51.100.11"},
	})
	a.cache.fleetNodes = r2
	if !r2[0].Online {
		t.Fatal("expected single transient miss on previously online node to be debounced")
	}
	if r2[1].Online {
		t.Fatal("offline-since-boot node must remain offline")
	}

	// Third probe: 2nd consecutive failure flips vps-bwg offline
	r3 := a.debounceFleetNodesLocked([]FleetNodeTelemetry{
		{ID: "vps-bwg", Online: false, Host: "198.51.100.10"},
		{ID: "nucbox", Online: false, Host: "198.51.100.11"},
	})
	if r3[0].Online {
		t.Fatal("expected 2nd consecutive miss to mark vps-bwg offline")
	}
}

func TestMergeK3sAndOpsExpireZombieCache(t *testing.T) {
	track := &nasProfileTrack{}
	prevK3s := &model.SpokeK3sSnapshot{Online: true, NodeCount: 3, ReadyNodes: 3, TotalPods: 103, RunningPods: 85}
	// Seed online owner
	_ = mergeK3sSnapshotWithTrack("m5", nil, prevK3s, track, false)
	// First transient miss keeps prev online when fleet is not known offline
	m1 := mergeK3sSnapshotWithTrack("m5", prevK3s, &model.SpokeK3sSnapshot{Online: false, Error: "timeout"}, track, false)
	if !m1.Online {
		t.Fatal("expected single transient k3s miss to stay online")
	}
	// Second consecutive miss from same owner expires zombie k3s cache
	m2 := mergeK3sSnapshotWithTrack("m5", m1, &model.SpokeK3sSnapshot{Online: false, Error: "timeout"}, track, false)
	if m2.Online || m2.NodeCount != 3 {
		t.Fatalf("expected 2nd k3s miss to expire offline preserving NodeCount=3, got %+v", m2)
	}
	// When all k3s fleet nodes are known offline, expiration is immediate even on first report
	track2 := &nasProfileTrack{}
	_ = mergeK3sSnapshotWithTrack("m5", nil, prevK3s, track2, false)
	mFleetOff := mergeK3sSnapshotWithTrack("m4a", prevK3s, &model.SpokeK3sSnapshot{Online: false, Error: "refused"}, track2, true)
	if mFleetOff.Online || mFleetOff.NodeCount != 3 {
		t.Fatalf("expected immediate k3s offline when all fleet nodes are offline, got %+v", mFleetOff)
	}

	// Ops lock state must expire after 2 consecutive !SSHOk reports
	locked := true
	opsTrack := make(map[string]nasProfileTrack)
	prevOps := []model.SpokeOpsHost{{Host: "n305", SSHOk: true, Locked: &locked}}
	_ = mergeOpsSnapshotsWithTrack("m5", nil, prevOps, opsTrack)
	o1 := mergeOpsSnapshotsWithTrack("m5", prevOps, []model.SpokeOpsHost{{Host: "n305", SSHOk: false}}, opsTrack)
	if !o1[0].SSHOk {
		t.Fatal("expected 1st transient ops miss to debounce")
	}
	o2 := mergeOpsSnapshotsWithTrack("m5", o1, []model.SpokeOpsHost{{Host: "n305", SSHOk: false}}, opsTrack)
	if o2[0].SSHOk || o2[0].Locked != nil {
		t.Fatalf("expected 2nd ops miss to clear stale locked status, got %+v", o2[0])
	}

	// Insights must suppress ops-lock when fleet knows node is offline
	items, pen := evaluateSpokeInsights(&model.SpokeSnapshot{
		K3s: &model.SpokeK3sSnapshot{Online: false, UnhealthyCount: 4},
		Ops: []model.SpokeOpsHost{{Host: "n305", SSHOk: true, Locked: &locked}},
	}, map[string]bool{"n305": false})
	if len(items) != 0 || pen != 0 {
		t.Fatalf("expected offline n305 & offline k3s to emit 0 insights, got %+v (pen=%d)", items, pen)
	}
}
