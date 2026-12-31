package autopilot

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func serverPort(t *testing.T, srvURL string) int {
	t.Helper()
	u, err := url.Parse(srvURL)
	if err != nil {
		t.Fatalf("parse url %q: %v", srvURL, err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse port %q: %v", u.Port(), err)
	}
	return port
}

func TestValidateExactByteRangeAndLoopbackTransport(t *testing.T) {
	trAuth := makeLoopbackProxyTransport(19101, "user", "pass", time.Second)
	if trAuth.Proxy == nil {
		t.Fatal("expected proxy function on transport")
	}
	trNoAuth := makeLoopbackProxyTransport(19102, "", "", time.Second)
	if trNoAuth.Proxy == nil {
		t.Fatal("expected proxy function without auth")
	}

	cases := []struct {
		hdr   string
		start int64
		end   int64
		want  bool
	}{
		{"bytes 0-10/100", 0, 10, true},
		{"bytes 0-10/*", 0, 10, true},
		{"items 0-10/100", 0, 10, false},
		{"bytes 0-10", 0, 10, false},
		{"bytes 0-10/", 0, 10, false},
		{"bytes 1-10/100", 0, 10, false},
		{"bytes 0-10/abc", 0, 10, false},
		{"bytes 0-10/10", 0, 10, false},
	}
	for _, tc := range cases {
		if got := validateExactByteRange(tc.hdr, tc.start, tc.end); got != tc.want {
			t.Fatalf("validateExactByteRange(%q, %d, %d) = %v, want %v", tc.hdr, tc.start, tc.end, got, tc.want)
		}
	}
}

func TestLiveProberLivenessAndWarmStages(t *testing.T) {
	// Local HTTP proxy stub on 127.0.0.1 for ProbeLiveness.
	var livenessStatus int
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(livenessStatus)
	}))
	defer proxySrv.Close()
	proxyPort := serverPort(t, proxySrv.URL)

	prober := &liveProber{authFn: func() (string, string) { return "u", "p" }}
	ctx := context.Background()

	livenessStatus = http.StatusNoContent
	okRes := prober.ProbeLiveness(ctx, proxyPort, "http://probe.invalid/generate_204")
	if !okRes.OK || okRes.Status != http.StatusNoContent {
		t.Fatalf("expected OK 204 liveness, got %+v", okRes)
	}

	livenessStatus = http.StatusServiceUnavailable
	badRes := prober.ProbeLiveness(ctx, proxyPort, "http://probe.invalid/generate_204")
	if badRes.OK || badRes.Status != http.StatusServiceUnavailable || !strings.Contains(badRes.Err, "HTTP 503") {
		t.Fatalf("expected 503 failure, got %+v", badRes)
	}

	urlErrRes := prober.ProbeLiveness(ctx, proxyPort, "://bad-url")
	if urlErrRes.OK || urlErrRes.Err == "" {
		t.Fatalf("expected invalid url error, got %+v", urlErrRes)
	}

	// Closed port fast error for both ProbeLiveness and ProbeWarm (primary & fallback).
	closedSrv := httptest.NewServer(http.NotFoundHandler())
	closedPort := serverPort(t, closedSrv.URL)
	closedSrv.Close()
	if res := prober.ProbeLiveness(ctx, closedPort, "http://probe.invalid/generate_204"); res.OK || res.Err == "" {
		t.Fatalf("expected dial error on closed port, got %+v", res)
	}
	if wr := prober.ProbeWarm(ctx, closedPort, false); wr.Valid || wr.Target != "vultr" {
		t.Fatalf("expected primary warm error on closed port, got %+v", wr)
	}
	if wr := prober.ProbeWarm(ctx, closedPort, true); wr.Valid || wr.Target != "cloudflare" {
		t.Fatalf("expected fallback warm error on closed port, got %+v", wr)
	}

	// Test runWarmupStage & runMeasureStage over real keep-alive HTTP/1.1 connection.
	warmBuf := bytes.Repeat([]byte("a"), warmProbeWarmupBytes)
	measBuf := bytes.Repeat([]byte("b"), warmProbeMeasureBytes)
	var mode string
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode {
		case "primary-ok":
			if r.Header.Get("Range") == fmt.Sprintf("bytes=0-%d", warmProbeWarmupBytes-1) {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", warmProbeWarmupBytes-1, warmProbeTotalBytes+1024))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(warmBuf)
				return
			}
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", warmProbeWarmupBytes, warmProbeTotalBytes-1, warmProbeTotalBytes+1024))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(measBuf)
		case "fallback-ok":
			w.WriteHeader(http.StatusOK)
			if strings.Contains(r.URL.RawQuery, "warmup") {
				_, _ = w.Write(warmBuf)
			} else {
				_, _ = w.Write(measBuf)
			}
		case "cold-reconnect":
			w.Header().Set("Connection", "close")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(measBuf)
		case "bad-status":
			w.WriteHeader(http.StatusInternalServerError)
		case "short-body":
			if r.Header.Get("Range") != "" {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes 0-%d/%d", warmProbeWarmupBytes-1, warmProbeTotalBytes+1024))
				if strings.HasPrefix(r.Header.Get("Range"), fmt.Sprintf("bytes=%d-", warmProbeWarmupBytes)) {
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", warmProbeWarmupBytes, warmProbeTotalBytes-1, warmProbeTotalBytes+1024))
				}
				w.WriteHeader(http.StatusPartialContent)
			} else {
				w.WriteHeader(http.StatusOK)
			}
			_, _ = w.Write([]byte("short"))
		}
	}))
	defer origin.Close()

	makeKeepAliveClient := func() *http.Client {
		return &http.Client{
			Transport: &http.Transport{
				DisableCompression:  true,
				MaxIdleConns:        2,
				MaxIdleConnsPerHost: 2,
			},
			Timeout: 5 * time.Second,
		}
	}

	// Primary happy path: warmup + reused measure.
	mode = "primary-ok"
	c1 := makeKeepAliveClient()
	n1, errRes := runWarmupStage(ctx, c1, "vultr", origin.URL+"/bin", false)
	if errRes != nil || n1 != warmProbeWarmupBytes {
		t.Fatalf("primary warmup failed: n1=%d err=%+v", n1, errRes)
	}
	res1 := runMeasureStage(ctx, c1, "vultr", origin.URL+"/bin", false, n1)
	if !res1.Valid || !res1.Reused || res1.Bytes != warmProbeTotalBytes || res1.BodyMbps <= 0 {
		t.Fatalf("primary measure failed: %+v", res1)
	}

	// Fallback happy path: warmup (200) + reused measure (200).
	mode = "fallback-ok"
	c2 := makeKeepAliveClient()
	n2, errRes := runWarmupStage(ctx, c2, "cloudflare", origin.URL+"/down?warmup=1", true)
	if errRes != nil || n2 != warmProbeWarmupBytes {
		t.Fatalf("fallback warmup failed: n2=%d err=%+v", n2, errRes)
	}
	res2 := runMeasureStage(ctx, c2, "cloudflare", origin.URL+"/down?measure=1", true, n2)
	if !res2.Valid || !res2.Reused {
		t.Fatalf("fallback measure failed: %+v", res2)
	}

	// Measure without prior keep-alive triggers cold_reconnect.
	mode = "cold-reconnect"
	c3 := makeKeepAliveClient()
	coldRes := runMeasureStage(ctx, c3, "cloudflare", origin.URL+"/down", true, warmProbeWarmupBytes)
	if coldRes.Valid || coldRes.Err != "cold_reconnect" {
		t.Fatalf("expected cold_reconnect, got %+v", coldRes)
	}

	// Bad status & short body on warmup and measure (both primary and fallback).
	mode = "bad-status"
	if _, e := runWarmupStage(ctx, c3, "vultr", origin.URL+"/bin", false); e == nil || !strings.Contains(e.Err, "bad status") {
		t.Fatalf("expected primary bad status, got %+v", e)
	}
	if _, e := runWarmupStage(ctx, c3, "cloudflare", origin.URL+"/down", true); e == nil || !strings.Contains(e.Err, "expected 200") {
		t.Fatalf("expected fallback bad status, got %+v", e)
	}
	if r := runMeasureStage(ctx, c3, "vultr", origin.URL+"/bin", false, 0); r.Valid || !strings.Contains(r.Err, "bad status") {
		t.Fatalf("expected measure primary bad status, got %+v", r)
	}
	if r := runMeasureStage(ctx, c3, "cloudflare", origin.URL+"/down", true, 0); r.Valid || !strings.Contains(r.Err, "expected 200") {
		t.Fatalf("expected measure fallback bad status, got %+v", r)
	}

	mode = "short-body"
	if _, e := runWarmupStage(ctx, c3, "vultr", origin.URL+"/bin", false); e == nil || !strings.Contains(e.Err, "size mismatch") {
		t.Fatalf("expected warmup size mismatch, got %+v", e)
	}
	if r := runMeasureStage(ctx, c3, "vultr", origin.URL+"/bin", false, warmProbeWarmupBytes); r.Valid || !strings.Contains(r.Err, "size mismatch") {
		t.Fatalf("expected measure size mismatch, got %+v", r)
	}

	// Invalid URL & transport error on warmup and measure.
	if _, e := runWarmupStage(ctx, c3, "vultr", "://bad", false); e == nil {
		t.Fatal("expected warmup url error")
	}
	if r := runMeasureStage(ctx, c3, "vultr", "://bad", false, 0); r.Valid || r.Err == "" {
		t.Fatal("expected measure url error")
	}
	if r := runMeasureStage(ctx, c3, "vultr", closedSrv.URL+"/bin", false, 0); r.Valid || !strings.Contains(r.Err, "measure:") {
		t.Fatalf("expected measure dial error, got %+v", r)
	}
}

func TestBandwidthSlotMutexAndMihomoHelpers(t *testing.T) {
	// Nil safety.
	if !TryAcquireBandwidthSlot(nil, nil, nil) {
		t.Fatal("nil TryAcquireBandwidthSlot should return true")
	}
	ReleaseBandwidthSlot(nil)
	if !AcquireWANBandwidthSlot(context.Background(), nil, nil, nil) {
		t.Fatal("nil AcquireWANBandwidthSlot should return true")
	}
	ReleaseWANBandwidthSlot(nil, nil, nil)

	var mu sync.Mutex
	var testingFlag bool
	sem := make(chan struct{}, 1)

	// AcquireWANBandwidthSlot succeeds then rejects re-entry while active.
	if !AcquireWANBandwidthSlot(context.Background(), &mu, &testingFlag, sem) {
		t.Fatal("expected WAN slot acquire")
	}
	if AcquireWANBandwidthSlot(context.Background(), &mu, &testingFlag, sem) {
		t.Fatal("re-entrant WAN slot acquire must fail")
	}
	if TryAcquireBandwidthSlot(&mu, &testingFlag, sem) {
		t.Fatal("TryAcquire must fail while WAN testing is active")
	}
	ReleaseWANBandwidthSlot(&mu, &testingFlag, sem)
	// Extra release hits non-blocking default branch.
	ReleaseBandwidthSlot(sem)
	ReleaseWANBandwidthSlot(&mu, &testingFlag, sem)

	// Semaphore busy causes TryAcquire and canceled AcquireWAN to fail cleanly.
	sem <- struct{}{}
	if TryAcquireBandwidthSlot(&mu, &testingFlag, sem) {
		t.Fatal("TryAcquire should fail when sem full")
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if AcquireWANBandwidthSlot(canceledCtx, &mu, &testingFlag, sem) {
		t.Fatal("canceled AcquireWAN should fail")
	}
	if testingFlag {
		t.Fatal("failed AcquireWAN must reset testingFlag to false")
	}
	<-sem

	// fetchMihomoGroups & selectMihomoGroupVerified error paths.
	errReq := func(string, string, io.Reader) (*http.Response, error) {
		return nil, errors.New("boom")
	}
	if _, err := fetchMihomoGroups(errReq); err == nil {
		t.Fatal("expected fetchMihomoGroups transport error")
	}
	if err := selectMihomoGroupVerified(errReq, "g", "t"); err == nil {
		t.Fatal("expected selectMihomoGroupVerified PUT error")
	}
	http500Req := func(string, string, io.Reader) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusInternalServerError, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("err"))}, nil
	}
	if _, err := fetchMihomoGroups(http500Req); err == nil {
		t.Fatal("expected fetchMihomoGroups HTTP 500 error")
	}
	if err := selectMihomoGroupVerified(http500Req, "g", "t"); err == nil {
		t.Fatal("expected selectMihomoGroupVerified HTTP 500 error")
	}
	badJSONReq := func(string, string, io.Reader) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader("{bad"))}, nil
	}
	if _, err := fetchMihomoGroups(badJSONReq); err == nil {
		t.Fatal("expected fetchMihomoGroups bad JSON error")
	}

	// selectMihomoGroupVerified mismatch verification.
	mismatchReq := func(method, _ string, _ io.Reader) (*http.Response, error) {
		if method == http.MethodPut {
			return &http.Response{StatusCode: http.StatusNoContent, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"proxies":{"g":{"now":"other"}}}`))}, nil
	}
	if err := selectMihomoGroupVerified(mismatchReq, "g", "want"); err == nil || !strings.Contains(err.Error(), "verify") {
		t.Fatalf("expected verify mismatch error, got %v", err)
	}

	// closeDeadProtocolConnections filters & guards.
	if n := closeDeadProtocolConnections(nil, "g", "n", nil, time.Now(), nil); n != 0 {
		t.Fatalf("nil req returned %d", n)
	}
	if n := closeDeadProtocolConnections(errReq, "g", "n", nil, time.Now(), func() bool { return false }); n != 0 {
		t.Fatalf("aborted returned %d", n)
	}
	if n := closeDeadProtocolConnections(errReq, "g", "n", nil, time.Now(), nil); n != 0 {
		t.Fatalf("err req returned %d", n)
	}
	if n := closeDeadProtocolConnections(http500Req, "g", "n", nil, time.Now(), nil); n != 0 {
		t.Fatalf("500 req returned %d", n)
	}
	if n := closeDeadProtocolConnections(badJSONReq, "g", "n", nil, time.Now(), nil); n != 0 {
		t.Fatalf("bad json req returned %d", n)
	}

	ms := newMockMihomoServer()
	defer ms.srv.Close()
	switchAt := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	ms.conns = []mockMihomoConn{
		{ID: "", Start: switchAt.Add(-time.Minute).Format(time.RFC3339Nano), Chains: []string{"🇺🇸 US1", "🇺🇸 US1 Reality"}, Host: "app.example"},
		{ID: "protected", Start: switchAt.Add(-time.Minute).Format(time.RFC3339Nano), Chains: []string{"Pinned", "🇺🇸 US1", "🇺🇸 US1 Reality"}, Host: "pay.example"},
		{ID: "probe", Start: switchAt.Add(-time.Minute).Format(time.RFC3339Nano), Chains: []string{"Probe-US1-Reality", "🇺🇸 US1", "🇺🇸 US1 Reality"}, Host: "app.example"},
		{ID: "speed", Start: switchAt.Add(-time.Minute).Format(time.RFC3339Nano), Chains: []string{"Speed", "🇺🇸 US1", "🇺🇸 US1 Reality"}, Host: "app.example"},
		{ID: "bad-time", Start: "not-a-timestamp", Chains: []string{"🇺🇸 US1", "🇺🇸 US1 Reality"}, Host: "app.example"},
		{ID: "after-switch", Start: switchAt.Add(time.Second).Format(time.RFC3339Nano), Chains: []string{"🇺🇸 US1", "🇺🇸 US1 Reality"}, Host: "app.example"},
		{ID: "eligible-1", Start: switchAt.Add(-time.Minute).Format(time.RFC3339Nano), Chains: []string{"🇺🇸 US1", "🇺🇸 US1 Reality"}, Host: "app.example"},
		{ID: "eligible-2", Start: switchAt.Add(-time.Minute).Format(time.RFC3339Nano), Chains: []string{"🇺🇸 US1", "🇺🇸 US1 Reality"}, Host: "app2.example"},
	}
	engine := New(t.TempDir(), testTopology(t), Deps{})
	// Allow only eligible-1 before shouldContinue flips to false.
	checks := 0
	closed := closeDeadProtocolConnections(ms.mihomoReq, "🇺🇸 US1", "🇺🇸 US1 Reality", engine.protectedGroups("Speed"), switchAt, func() bool {
		checks++
		return checks <= 10
	})
	if closed != 1 {
		t.Fatalf("expected 1 closed connection before abort, got %d", closed)
	}
}

func TestCycleSyncFreezeRecoveryAndTriage(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	mp := newMockProber()

	now := time.Date(2026, 12, 20, 14, 0, 0, 0, cstZone)
	e, _, _, _ := ms.newTestEngine(t, mp)
	e.nowFn = func() time.Time { return now }

	// Run exits immediately on canceled context.
	cCtx, cancel := context.WithCancel(context.Background())
	cancel()
	e.Run(cCtx)

	// StartupCycle returns false in ModePaused, true in ModeDryRun.
	if err := e.SetMode(ModePaused); err != nil {
		t.Fatal(err)
	}
	if e.StartupCycle(context.Background()) {
		t.Fatal("StartupCycle should not run while paused")
	}
	if err := e.SetMode(ModeDryRun); err != nil {
		t.Fatal(err)
	}
	if !e.StartupCycle(context.Background()) {
		t.Fatal("StartupCycle should run in dry_run")
	}

	// Re-entrant RunCycle while probing=true returns immediately.
	e.probing.Store(true)
	e.RunCycle(context.Background(), true, false, false)
	e.probing.Store(false)

	// WAN down freezes engine.
	wanDown := true
	e.SetDeps(Deps{
		MihomoReq: ms.mihomoReq,
		IsWANDown: func() bool { return wanDown },
		Prober:    mp,
	})
	e.RunCycle(context.Background(), true, false, false)
	if !e.Snapshot().Frozen {
		t.Fatal("expected engine frozen when WAN is down")
	}
	wanDown = false

	// Recovery from frozen: <2 passing stays frozen; >=2 passing unfreezes.
	for _, port := range []int{19101, 19103, 19105, 19107} {
		mp.liveness[port] = LivenessResult{OK: false, Err: "timeout"}
	}
	// Only 1 passes -> stays frozen.
	mp.liveness[19101] = LivenessResult{OK: true, LatencyMs: 120, Status: 204}
	e.RunCycle(context.Background(), true, false, false)
	if !e.Snapshot().Frozen {
		t.Fatal("expected engine to stay frozen with only 1 passing host")
	}

	// >=3 failing hosts triggers global freeze from unfrozen state.
	e.mu.Lock()
	e.frozen = false
	e.freezeReason = ""
	e.mu.Unlock()
	e.RunCycle(context.Background(), true, false, false)
	if !e.Snapshot().Frozen || !strings.Contains(e.Snapshot().FreezeReason, "独立主机同时探测失败") {
		t.Fatalf("expected global freeze on >=3 host failures, got frozen=%v reason=%q", e.Snapshot().Frozen, e.Snapshot().FreezeReason)
	}

	// Restore 3 hosts -> unfreezes cleanly.
	mp.liveness[19101] = LivenessResult{OK: true, LatencyMs: 120, Status: 204}
	mp.liveness[19103] = LivenessResult{OK: true, LatencyMs: 130, Status: 204}
	mp.liveness[19105] = LivenessResult{OK: true, LatencyMs: 140, Status: 204}
	mp.liveness[19107] = LivenessResult{OK: true, LatencyMs: 150, Status: 204}
	e.RunCycle(context.Background(), true, false, false)
	if e.Snapshot().Frozen {
		t.Fatalf("expected unfreeze when >=2 hosts pass, reason=%q", e.Snapshot().FreezeReason)
	}

	// Single-host liveness failure enters PendingConfirm then runs confirmAndTriageHost with backup warm probe.
	mp.liveness[19101] = LivenessResult{OK: false, Err: "reset"}
	mp.liveness[19102] = LivenessResult{OK: true, LatencyMs: 135, Status: 204}
	e.RunCycle(context.Background(), true, false, false)
	us1 := e.hostStates["us1"]
	if !us1.Protocols["reality"].HardDownConfirmed || us1.Protocols["reality"].Status != "down" {
		t.Fatalf("expected us1 reality confirmed down after triage, got %+v", us1.Protocols["reality"])
	}
	if !us1.Protocols["anytls"].WarmValid {
		t.Fatal("expected backup protocol anytls to be warm-probed during triage")
	}

	// Direct confirmAndTriageHost on UnknownLeaf is a no-op; backup fallback liveness path.
	e.mu.Lock()
	e.hostStates["us4"].UnknownLeaf = true
	e.mu.Unlock()
	e.confirmAndTriageHost(context.Background(), e.hosts[3], 99)

	// hasDueProtocolWarmLocked & doDueWarmOnly path.
	e.mu.Lock()
	e.hostStates["us2"].Protocols["reality"].ProbeGroupOK = true
	e.hostStates["us2"].Protocols["reality"].NextWarmAt = now.Unix()
	due := e.hasDueProtocolWarmLocked(now)
	e.mu.Unlock()
	if !due {
		t.Fatal("expected hasDueProtocolWarmLocked to return true")
	}
	mp.liveness[19101] = LivenessResult{OK: true, LatencyMs: 120, Status: 204}
	e.RunCycle(context.Background(), false, false, true)

	// requiredEligibilityForHostLocked across all branches.
	e.mu.Lock()
	if got := e.requiredEligibilityForHostLocked(e.hosts[0]); got != "core" {
		t.Fatalf("us1 required = %q, want core", got)
	}
	if got := e.requiredEligibilityForHostLocked(e.hosts[2]); got != "bulk" {
		t.Fatalf("us3 required = %q, want bulk", got)
	}
	// Make us1 not carried by any lane to hit tier fallback (core vs bulk).
	e.laneStates["core"].LiveNow = "🇺🇸 US2"
	e.laneStates["follow"].LiveNow = "🇺🇸 US2"
	e.laneStates["bulk"].LiveNow = "🇺🇸 US2"
	if got := e.requiredEligibilityForHostLocked(e.hosts[0]); got != "core" {
		t.Fatalf("idle core host required = %q, want core", got)
	}
	if got := e.requiredEligibilityForHostLocked(e.hosts[3]); got != "bulk" {
		t.Fatalf("idle bulk host required = %q, want bulk", got)
	}
	e.mu.Unlock()

	// applyLivenessOutcome edge cases: unknown host/proto, degraded recovery, backoff step cap.
	e.applyLivenessOutcome("missing", "reality", LivenessResult{OK: true}, now, 1, false)
	e.applyLivenessOutcome("us1", "missing", LivenessResult{OK: true}, now, 1, false)
	e.mu.Lock()
	e.hostStates["us2"].Protocols["reality"].WarmValid = true
	e.hostStates["us2"].Protocols["reality"].CoreEligible = false
	e.hostStates["us2"].Protocols["reality"].BulkEligible = false
	e.hostStates["us2"].BackoffStep = len(backoffSteps) + 2
	e.mu.Unlock()
	e.applyLivenessOutcome("us2", "reality", LivenessResult{OK: true, LatencyMs: 100}, now, 2, false)
	if e.hostStates["us2"].Protocols["reality"].Status != "degraded" {
		t.Fatalf("expected degraded status when warm valid but ineligible, got %q", e.hostStates["us2"].Protocols["reality"].Status)
	}
	e.applyLivenessOutcome("us2", "reality", LivenessResult{OK: false, Err: "fail"}, now, 3, true)
	if e.hostStates["us2"].BackoffUntil == 0 {
		t.Fatal("expected backoff scheduled on confirmed fail")
	}

	// syncFromMihomo: active mode external host & lane override + invalid/recovered probe group + missing host group + error.
	if err := e.SetMode(ModeActive); err != nil {
		t.Fatal(err)
	}
	ms.mu.Lock()
	g1 := ms.groups["🇺🇸 US1"]
	g1.Now = "🇺🇸 US1 AnyTLS"
	ms.groups["🇺🇸 US1"] = g1
	gl := ms.groups["Core"]
	gl.Now = "🇺🇸 US2"
	ms.groups["Core"] = gl
	delete(ms.groups, "🇺🇸 US4")
	delete(ms.groups, "Probe-US3-AnyTLS")
	ms.mu.Unlock()

	e.mu.Lock()
	e.hostStates["us1"].LastManagedNode = "🇺🇸 US1 Reality"
	e.hostStates["us1"].ManualProtocolOverride = false
	e.laneStates["core"].LastManagedNow = "🇺🇸 US1"
	e.laneStates["core"].Locked = false
	e.laneStates["core"].ExternalOverride = false
	e.hostStates["us2"].Protocols["reality"].Status = "config_error"
	e.mu.Unlock()

	if _, err := e.syncFromMihomo(); err != nil {
		t.Fatalf("syncFromMihomo: %v", err)
	}
	if !e.hostStates["us1"].ManualProtocolOverride {
		t.Fatal("expected ManualProtocolOverride on external host switch")
	}
	if !e.laneStates["core"].ExternalOverride {
		t.Fatal("expected ExternalOverride on external lane switch")
	}
	if !e.hostStates["us4"].UnknownLeaf || e.hostStates["us4"].Status != "config_error" {
		t.Fatalf("expected missing host group -> config_error, got %+v", e.hostStates["us4"])
	}
	if e.hostStates["us3"].Protocols["anytls"].ProbeGroupOK {
		t.Fatal("expected missing probe group to mark ProbeGroupOK=false")
	}
	if e.hostStates["us2"].Protocols["reality"].Status != "unknown" {
		t.Fatalf("expected valid probe group to recover from config_error, got %q", e.hostStates["us2"].Protocols["reality"].Status)
	}

	// MihomoReq error in RunCycle freezes engine; nil MihomoReq in syncFromMihomo returns nil, nil.
	e.SetDeps(Deps{
		MihomoReq: func(string, string, io.Reader) (*http.Response, error) { return nil, errors.New("offline") },
		Prober:    mp,
	})
	e.RunCycle(context.Background(), false, false, false)
	if !e.Snapshot().Frozen {
		t.Fatal("expected frozen when MihomoReq fails")
	}
	e.SetDeps(Deps{MihomoReq: nil, Prober: mp})
	if g, err := e.syncFromMihomo(); g != nil || err != nil {
		t.Fatalf("nil MihomoReq sync = (%v, %v), want (nil, nil)", g, err)
	}
}

func TestWanISPClassificationAndCachePaths(t *testing.T) {
	// isPublicUnicastIP
	ipCases := []struct {
		ip   string
		want bool
	}{
		{"", false},
		{"not-an-ip", false},
		{"127.0.0.1", false},
		{"169.254.1.1", false},
		{"100.64.0.1", false},
		{"198.18.0.1", false},
		{"192.0.2.10", true},
		{"2001:db8::1", true},
	}
	for _, tc := range ipCases {
		if got := isPublicUnicastIP(tc.ip); got != tc.want {
			t.Fatalf("isPublicUnicastIP(%q) = %v, want %v", tc.ip, got, tc.want)
		}
	}

	// extractExactASN
	if got := extractExactASN(" (AS4134), ChinaNet"); got != "AS4134" {
		t.Fatalf("extractExactASN = %q, want AS4134", got)
	}
	if got := extractExactASN("ASbad no-asn"); got != "" {
		t.Fatalf("extractExactASN(invalid) = %q, want empty", got)
	}

	// classifyCNCarrier across exact ASN, Chinese/English names, and foreign fallback.
	carrierCases := []struct {
		isp, org, asn string
		wantID        string
		wantDisp      string
	}{
		{"", "", "AS4134", "telecom", "China Telecom"},
		{"", "", "AS4837", "unicom", "China Unicom"},
		{"", "", "AS9808", "mobile", "China Mobile"},
		{"ChinaNet Backbone", "", "", "telecom", "China Telecom"},
		{"中国联通", "", "", "unicom", "China Unicom"},
		{"CMCC Broadband", "", "", "mobile", "China Mobile"},
		{"Example Fiber", "", "", "other", "Example Fiber"},
		{"", "Example Org", "", "other", "Example Org"},
	}
	for _, tc := range carrierCases {
		disp, cid := classifyCNCarrier(tc.isp, tc.org, tc.asn)
		if cid != tc.wantID || disp != tc.wantDisp {
			t.Fatalf("classifyCNCarrier(%q,%q,%q) = (%q,%q), want (%q,%q)", tc.isp, tc.org, tc.asn, disp, cid, tc.wantDisp, tc.wantID)
		}
	}

	// ResolveWanISP: private IP, memory cache hit, disk cache hit, and rate-limited skip (zero network).
	var mu sync.Mutex
	var cache WanISPCache
	var attempts map[string]time.Time
	dir := t.TempDir()

	if isp, asn, cid := ResolveWanISP(context.Background(), dir, "127.0.0.1", &mu, &cache, &attempts); isp != "" || asn != "" || cid != "" {
		t.Fatalf("private IP should return empty, got %q %q %q", isp, asn, cid)
	}

	// Write valid disk cache for 198.51.100.20 and verify ResolveWanISP loads it.
	diskJSON := fmt.Sprintf(`{"ip":"198.51.100.20","isp":"China Telecom","asn":"AS4134","carrierId":"telecom","updatedAt":%d}`, time.Now().Unix())
	if err := os.WriteFile(filepath.Join(dir, "wan-isp.json"), []byte(diskJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	isp, asn, cid := ResolveWanISP(context.Background(), dir, "198.51.100.20", &mu, &cache, &attempts)
	if isp != "China Telecom" || asn != "AS4134" || cid != "telecom" {
		t.Fatalf("disk cache hit failed: %q %q %q", isp, asn, cid)
	}
	// Second call hits in-memory cache immediately.
	isp2, asn2, cid2 := ResolveWanISP(context.Background(), dir, "198.51.100.20", &mu, &cache, &attempts)
	if isp2 != "China Telecom" || asn2 != "AS4134" || cid2 != "telecom" {
		t.Fatalf("memory cache hit failed: %q %q %q", isp2, asn2, cid2)
	}
	// Rate-limited IP returns immediately without hitting network.
	attempts["203.0.113.5"] = time.Now()
	if i3, a3, c3 := ResolveWanISP(context.Background(), dir, "203.0.113.5", &mu, &cache, &attempts); i3 != "" || a3 != "" || c3 != "" {
		t.Fatalf("rate-limited IP should return empty, got %q %q %q", i3, a3, c3)
	}
}

func TestStateControlAPIsAndPersistence(t *testing.T) {
	dir := t.TempDir()
	realNow := time.Now().In(cstZone)
	now := time.Date(realNow.Year(), realNow.Month(), 20, 15, 0, 0, 0, cstZone)
	curMonth := realNow.Format("2006-01")

	// Seed autopilot.json with >80 events, monthlyBytes, laneLocks, hostProtoOverride.
	var evs []DecisionEvent
	for i := 0; i < 85; i++ {
		evs = append(evs, DecisionEvent{Ts: now.Unix() - int64(i), Kind: "probe", Target: "us1", Reason: "seed"})
	}
	seed, err := json.Marshal(persistedState{
		Mode:              ModeActive,
		MonthKey:          curMonth,
		MonthlyBytes:      map[string]int64{"us1": 1048576},
		LaneLocks:         map[string]bool{"core": true},
		HostProtoOverride: map[string]bool{"us2": true},
		Events:            evs,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "autopilot.json"), seed, 0o600); err != nil {
		t.Fatal(err)
	}
	e := New(dir, testTopology(t), Deps{})
	e.nowFn = func() time.Time { return now }
	if e.mode != ModeActive || !e.laneStates["core"].Locked || !e.hostStates["us2"].ManualProtocolOverride || e.hostStates["us1"].MonthlyBytes != 1048576 || len(e.events) != maxLogEntries {
		t.Fatalf("loadPersisted state mismatch: mode=%s coreLock=%v us2Ov=%v us1Bytes=%d events=%d", e.mode, e.laneStates["core"].Locked, e.hostStates["us2"].ManualProtocolOverride, e.hostStates["us1"].MonthlyBytes, len(e.events))
	}

	// SetMode validation & idempotent path.
	if err := e.SetMode("bogus"); err == nil {
		t.Fatal("expected error for invalid mode")
	}
	if err := e.SetMode(ModeActive); err != nil {
		t.Fatalf("idempotent SetMode failed: %v", err)
	}

	// SetLaneLock unknown lane error, unlock path.
	if err := e.SetLaneLock("unknown-lane", true); err == nil {
		t.Fatal("expected error for unknown lane")
	}
	if err := e.SetLaneLock("core", false); err != nil || e.laneStates["core"].Locked {
		t.Fatalf("unlock core failed: err=%v locked=%v", err, e.laneStates["core"].Locked)
	}

	// RunExternalSelect: error propagation, lane select, host known leaf, host unknown leaf.
	if err := e.RunExternalSelect("Core", "🇺🇸 US2", func() error { return errors.New("put failed") }); err == nil {
		t.Fatal("expected RunExternalSelect to propagate doPut error")
	}
	if err := e.RunExternalSelect("Core", "🇺🇸 US2", func() error { return nil }); err != nil {
		t.Fatalf("lane RunExternalSelect failed: %v", err)
	}
	if !e.laneStates["core"].ExternalOverride || e.laneStates["core"].LiveNow != "🇺🇸 US2" {
		t.Fatalf("lane override not recorded: %+v", e.laneStates["core"])
	}
	if err := e.RunExternalSelect("🇺🇸 US1", "🇺🇸 US1 AnyTLS", func() error { return nil }); err != nil {
		t.Fatalf("host known leaf RunExternalSelect failed: %v", err)
	}
	if e.hostStates["us1"].ActiveProtocol != "anytls" || !e.hostStates["us1"].ManualProtocolOverride {
		t.Fatalf("host known leaf state mismatch: %+v", e.hostStates["us1"])
	}
	if err := e.RunExternalSelect("🇺🇸 US1", "🇺🇸 Foreign-Leaf", func() error { return nil }); err != nil {
		t.Fatalf("host unknown leaf RunExternalSelect failed: %v", err)
	}
	if !e.hostStates["us1"].UnknownLeaf || e.hostStates["us1"].Status != "config_error" {
		t.Fatalf("host unknown leaf state mismatch: %+v", e.hostStates["us1"])
	}

	// ObservePassiveTraffic & isPassiveExemptLocked & busy window.
	e.ObservePassiveTraffic(0.5, map[string]float64{"🇺🇸 US2 Reality": 20.0}, false)
	e.ObservePassiveTraffic(0.5, map[string]float64{"🇺🇸 US2 Reality": 20.0}, false)
	e.ObservePassiveTraffic(0.5, map[string]float64{"🇺🇸 US2 Reality": 20.0}, false)
	markVerifiedHealthy(e, "us2", "reality", now, 150, 12.0)
	e.mu.Lock()
	exempt := e.isPassiveExemptLocked(e.hostStates["us2"].Protocols["reality"], now)
	busy := e.isBusyWindowLocked(now)
	e.mu.Unlock()
	if !exempt || !busy {
		t.Fatalf("expected passive exempt & busy window true, got exempt=%v busy=%v", exempt, busy)
	}
	// Gap resets passive streaks.
	e.ObservePassiveTraffic(0.0, nil, true)
	if e.passiveStreak["🇺🇸 US2 Reality"] != 0 {
		t.Fatal("expected gapDetected to reset passive streaks")
	}

	// Month rollover clears monthly bytes.
	e.mu.Lock()
	e.rolloverMonthLocked(now.AddDate(0, 1, 0))
	e.mu.Unlock()
	if e.hostStates["us1"].MonthlyBytes != 0 {
		t.Fatal("expected month rollover to reset MonthlyBytes")
	}
}

func TestSingleHostTopologyCanUnfreezeAfterWANRecovery(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	mp := newMockProber()
	mp.liveness[19101] = LivenessResult{OK: true, LatencyMs: 110, Status: 204}
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, cstZone)
	e, _, _, _ := ms.newTestEngine(t, mp)
	e.nowFn = func() time.Time { return now }
	e.hosts = e.hosts[:1]

	wanDown := true
	e.SetDeps(Deps{
		MihomoReq: ms.mihomoReq,
		IsWANDown: func() bool { return wanDown },
		Prober:    mp,
	})

	// WAN down freezes engine
	e.RunCycle(context.Background(), true, false, false)
	if !e.Snapshot().Frozen {
		t.Fatal("expected frozen on WAN outage")
	}
	// WAN recovers: single surviving host passes -> MUST unfreeze (CE-C1)
	wanDown = false
	now = now.Add(30 * time.Second)
	e.RunCycle(context.Background(), true, false, false)
	if e.Snapshot().Frozen {
		t.Fatalf("CE-C1 regression: 1-host engine stayed permanently frozen after WAN recovery: %s", e.Snapshot().FreezeReason)
	}
}
