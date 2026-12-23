package autopilot

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

// 1. P0-A: Follow MUST NEVER follow Core into an unverified AnyTLS on US1!
func TestP0AFollowerNeverFollowsUnverifiedHost(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	e, _, _, _ := ms.newTestEngine(t, nil)
	if err := e.SetMode(ModeActive); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	ms.mu.Lock()
	ms.groups["🇺🇸 US1"] = GroupInfo{Name: "🇺🇸 US1", Type: "Selector", Now: "🇺🇸 US1 AnyTLS", All: []string{"🇺🇸 US1 Reality", "🇺🇸 US1 AnyTLS"}}
	ms.groups["Core"] = GroupInfo{Name: "Core", Type: "Selector", Now: "🇺🇸 US1", All: []string{"🇺🇸 US1", "🇺🇸 US2", "🇺🇸 US3", "🇺🇸 US-Public"}}
	ms.groups["Follow"] = GroupInfo{Name: "Follow", Type: "Selector", Now: "🇺🇸 US2", All: []string{"🇺🇸 US1", "🇺🇸 US2", "🇺🇸 US3"}}
	ms.mu.Unlock()

	if _, err := e.syncFromMihomo(); err != nil {
		t.Fatal(err)
	}
	markVerifiedHealthy(e, "us2", "reality", now, 150, 13.0)
	markVerifiedHealthy(e, "us3", "reality", now, 200, 11.0)
	p1a := e.hostStates["us1"].Protocols["anytls"]
	p1a.ProbeGroupOK = true
	p1a.HasLiveness = true
	p1a.Reachable = true
	p1a.LivenessAt = now.Unix()
	p1a.WarmValid = false

	e.recomputeAndActuate(context.Background(), now)

	ms.mu.Lock()
	followNow := ms.groups["Follow"].Now
	puts := append([]string(nil), ms.puts...)
	ms.mu.Unlock()
	if followNow != "🇺🇸 US2" {
		t.Fatalf("Follow must NOT follow Core into unverified US1 AnyTLS, got %q (puts=%v)", followNow, puts)
	}
}

// 2. P0-B: Unrecognized leaf enters config_error (forbids switch & cleanup), and target leaf drift aborts PUT!
func TestP0BUnknownLeafAndTargetLeafDriftAbort(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	e, _, _, _ := ms.newTestEngine(t, nil)
	if err := e.SetMode(ModeActive); err != nil {
		t.Fatal(err)
	}

	ms.mu.Lock()
	ms.groups["🇺🇸 US1"] = GroupInfo{Name: "🇺🇸 US1", Type: "Selector", Now: "🇺🇸 US1 Trojan", All: []string{"🇺🇸 US1 Trojan"}}
	ms.mu.Unlock()

	if _, err := e.syncFromMihomo(); err != nil {
		t.Fatal(err)
	}
	if !e.hostStates["us1"].UnknownLeaf || e.hostStates["us1"].Status != "config_error" {
		t.Fatalf("expected UnknownLeaf=true and config_error, got unknown=%v status=%q",
			e.hostStates["us1"].UnknownLeaf, e.hostStates["us1"].Status)
	}

	now := time.Now()
	ms.mu.Lock()
	ms.groups["🇺🇸 US1"] = GroupInfo{Name: "🇺🇸 US1", Type: "Selector", Now: "🇺🇸 US1 Reality", All: []string{"🇺🇸 US1 Reality", "🇺🇸 US1 AnyTLS"}}
	ms.mu.Unlock()
	if _, err := e.syncFromMihomo(); err != nil {
		t.Fatal(err)
	}
	p1 := e.hostStates["us1"].Protocols["reality"]
	p1.HasLiveness = true
	p1.Reachable = false
	p1.HardDownConfirmed = true
	markVerifiedHealthy(e, "us2", "reality", now, 150, 13.0)
	markVerifiedHealthy(e, "us3", "reality", now, 200, 11.0)

	ms.mu.Lock()
	ms.groups["🇺🇸 US2"] = GroupInfo{Name: "🇺🇸 US2", Type: "Selector", Now: "🇺🇸 US2 AnyTLS", All: []string{"🇺🇸 US2 Reality", "🇺🇸 US2 AnyTLS"}}
	ms.mu.Unlock()

	e.recomputeAndActuate(context.Background(), now)
	ms.mu.Lock()
	coreNow := ms.groups["Core"].Now
	ms.mu.Unlock()
	if coreNow != "🇺🇸 US1" {
		t.Fatalf("target host leaf drift (US2 Reality -> unverified AnyTLS) must abort lane PUT, got coreNow=%q", coreNow)
	}
}

// 3. P1-A + P1-B: NextWarmAt cleared on recovery/pass, due-only pass probes ONLY due protocol,
// and invalid cold_reconnect NEVER refreshes WarmAt!
func TestP1AP1BNextWarmClearedDueTargetedAndInvalidDoesNotRefreshTTL(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	mp := newMockProber()
	e, _, _, _ := ms.newTestEngine(t, mp)

	base := time.Date(2026, 12, 15, 14, 0, 0, 0, cstZone)
	e.nowFn = func() time.Time { return base }

	for _, hid := range []string{"us1", "us2", "us3", "us4"} {
		markVerifiedHealthy(e, hid, "reality", base, 155, 13.0)
	}
	origWarmAt := e.hostStates["us1"].Protocols["reality"].WarmAt

	tLater := base.Add(30 * time.Minute)
	e.applyWarmResult("us1", "reality", WarmProbeResult{Valid: false, Err: "cold_reconnect"}, tLater, 1)
	if e.hostStates["us1"].Protocols["reality"].WarmAt != origWarmAt {
		t.Fatalf("invalid cold_reconnect must NOT refresh WarmAt")
	}

	e.nowFn = func() time.Time { return tLater.Add(15 * time.Second) }
	e.runWarmBandwidthPass(context.Background(), e.now(), false, 2)
	if mp.warmHits[19101] != 1 || mp.warmHits[19103] != 0 || mp.warmHits[19105] != 0 || mp.warmHits[19107] != 0 {
		t.Fatalf("due-only pass must probe ONLY due protocol 19101, got hits=%v", mp.warmHits)
	}
	if e.hostStates["us1"].Protocols["reality"].NextWarmAt != 0 {
		t.Fatalf("NextWarmAt must be cleared to 0 after healthy reverify, got %d", e.hostStates["us1"].Protocols["reality"].NextWarmAt)
	}
}

// 4. P1-C: 1st transient liveness fail enters PendingConfirm, 2nd check succeeds -> eligibility preserved!
func TestP1CTransientLivenessPreservesEligibility(t *testing.T) {
	e := New(t.TempDir(), testTopology(t), Deps{})
	now := time.Now()
	markVerifiedHealthy(e, "us2", "reality", now, 150, 13.0)

	e.applyLivenessOutcome("us2", "reality", LivenessResult{OK: false, Err: "timeout"}, now, 1, false)
	p := e.hostStates["us2"].Protocols["reality"]
	if !p.PendingConfirm || !p.CoreEligible {
		t.Fatalf("1st liveness fail must enter PendingConfirm while preserving CoreEligible, got pending=%v core=%v", p.PendingConfirm, p.CoreEligible)
	}
	e.applyLivenessOutcome("us2", "reality", LivenessResult{OK: true, LatencyMs: 145, Status: 204}, now.Add(2*time.Second), 1, true)
	if p.PendingConfirm || !p.Reachable || !p.CoreEligible || p.Status != "healthy" {
		t.Fatalf("2nd liveness pass must restore healthy status and preserve eligibility, got %+v", p)
	}
}

// 5. P1-E + P1-F: Core PUT failure cancels Follow follow; manual host protocol override protects AnyTLS!
func TestP1EP1FCorePutFailureStopsFollowerAndManualProtoProtected(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	e, _, _, _ := ms.newTestEngine(t, nil)
	if err := e.SetMode(ModeActive); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if _, err := e.syncFromMihomo(); err != nil {
		t.Fatal(err)
	}
	p1 := e.hostStates["us1"].Protocols["reality"]
	p1.HasLiveness = true
	p1.Reachable = false
	p1.HardDownConfirmed = true
	markVerifiedHealthy(e, "us2", "reality", now, 150, 13.0)
	markVerifiedHealthy(e, "us3", "reality", now, 200, 11.0)
	ms.mu.Lock()
	ms.failPutFor["Core"] = true
	ms.mu.Unlock()

	e.recomputeAndActuate(context.Background(), now)
	ms.mu.Lock()
	coreNow := ms.groups["Core"].Now
	followNow := ms.groups["Follow"].Now
	ms.mu.Unlock()
	if coreNow != "🇺🇸 US1" {
		t.Fatalf("expected Core PUT to fail and remain US1, got %q", coreNow)
	}
	if followNow != "🇺🇸 US1" {
		t.Fatalf("Core PUT failure must cancel dependent Follow actuation in same cycle, got %q", followNow)
	}

	ms.mu.Lock()
	ms.failPutFor["Core"] = false
	ms.groups["Core"] = GroupInfo{Name: "Core", Type: "Selector", Now: "🇺🇸 US2", All: []string{"🇺🇸 US1", "🇺🇸 US2", "🇺🇸 US3", "🇺🇸 US-Public"}}
	ms.groups["Follow"] = GroupInfo{Name: "Follow", Type: "Selector", Now: "🇺🇸 US2", All: []string{"🇺🇸 US1", "🇺🇸 US2", "🇺🇸 US3"}}
	ms.mu.Unlock()
	markVerifiedHealthy(e, "us1", "reality", now, 145, 14.0)
	e.hostStates["us1"].Protocols["reality"].CorePassStreak = 3
	e.laneStates["core"].LiveNow = "🇺🇸 US2"
	e.laneStates["core"].LastManagedNow = "🇺🇸 US2"
	e.laneStates["follow"].LiveNow = "🇺🇸 US2"
	e.laneStates["follow"].LastManagedNow = "🇺🇸 US2"
	_ = e.SetLaneLock("core", true)
	e.recomputeAndActuate(context.Background(), now)
	ms.mu.Lock()
	followAfterLock := ms.groups["Follow"].Now
	ms.mu.Unlock()
	if followAfterLock != "🇺🇸 US2" {
		t.Fatalf("when Core is locked on US2, Follow must follow Core's actual US2 (not jump to US1), got %q (prev=%q)", followAfterLock, followNow)
	}

	// P1-F: User manually switches US2 -> AnyTLS; even when US2 Reality is healthy with 3 passes, Phase 1 must NOT overwrite!
	if err := e.RunExternalSelect("🇺🇸 US2", "🇺🇸 US2 AnyTLS", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	e.hostStates["us2"].Protocols["reality"].CorePassStreak = 3
	ms.mu.Lock()
	ms.groups["🇺🇸 US2"] = GroupInfo{Name: "🇺🇸 US2", Type: "Selector", Now: "🇺🇸 US2 AnyTLS", All: []string{"🇺🇸 US2 Reality", "🇺🇸 US2 AnyTLS"}}
	ms.puts = nil
	ms.mu.Unlock()
	e.recomputeAndActuate(context.Background(), now)
	ms.mu.Lock()
	us2Now := ms.groups["🇺🇸 US2"].Now
	ms.mu.Unlock()
	if us2Now != "🇺🇸 US2 AnyTLS" {
		t.Fatalf("manual host protocol override must protect US2 AnyTLS, got %q", us2Now)
	}
}

// 6. P0-3 REAL CONCURRENCY: Calling real SetMode(dry_run) from another goroutine while PUT #1 is in flight
// aborts PUT #2 immediately AND does NOT deadlock!
func TestP03RealConcurrentSetModeAbortsRemainingPuts(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	e, _, _, _ := ms.newTestEngine(t, nil)
	if err := e.SetMode(ModeActive); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	if _, err := e.syncFromMihomo(); err != nil {
		t.Fatal(err)
	}
	p1 := e.hostStates["us1"].Protocols["reality"]
	p1.HasLiveness = true
	p1.Reachable = false
	p1.HardDownConfirmed = true
	markVerifiedHealthy(e, "us2", "reality", now, 150, 13.0)
	markVerifiedHealthy(e, "us3", "reality", now, 200, 11.0)
	markVerifiedHealthy(e, "us4", "reality", now, 450, 5.6)

	setModeDone := make(chan error, 1)
	ms.mu.Lock()
	ms.putHook = func(group, _ string) {
		if group == "Core" {
			go func() {
				setModeDone <- e.SetMode(ModeDryRun)
			}()
			time.Sleep(30 * time.Millisecond)
		}
	}
	ms.mu.Unlock()

	e.recomputeAndActuate(context.Background(), now)

	select {
	case err := <-setModeDone:
		if err != nil {
			t.Fatalf("concurrent SetMode failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatalf("concurrent SetMode deadlocked!")
	}

	ms.mu.Lock()
	puts := append([]string(nil), ms.puts...)
	ms.mu.Unlock()
	if len(puts) != 1 || puts[0] != "Core->🇺🇸 US2" {
		t.Fatalf("real SetMode(dry_run) during PUT #1 must abort PUT #2 (Follow), got puts=%v", puts)
	}
}

// 7. P1-G + P1-H + Carrier safety: Bidirectional WAN/Autopilot bandwidth mutex, budget persisted across restart,
// and foreign carriers NOT misclassified as China Telecom / China Mobile!
func TestBidirectionalBandwidthMutexPersistenceAndCarrierStrictness(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	mp := newMockProber()
	e, speedMu, speedTesting, sem := ms.newTestEngine(t, mp)

	if !TryAcquireBandwidthSlot(speedMu, speedTesting, sem) {
		t.Fatalf("autopilot should acquire free slot")
	}
	wanGot := make(chan bool, 1)
	go func() {
		wanGot <- AcquireWANBandwidthSlot(context.Background(), speedMu, speedTesting, sem)
	}()
	select {
	case <-wanGot:
		t.Fatalf("WAN speedtest must wait while Autopilot holds bandwidth slot")
	case <-time.After(60 * time.Millisecond):
	}
	ReleaseBandwidthSlot(sem)
	select {
	case ok := <-wanGot:
		if !ok {
			t.Fatalf("WAN speedtest should acquire slot after Autopilot releases")
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("WAN speedtest did not wake after Autopilot released slot")
	}
	if TryAcquireBandwidthSlot(speedMu, speedTesting, sem) {
		t.Fatalf("autopilot must NOT acquire slot while WAN speedtest holds it")
	}
	ReleaseWANBandwidthSlot(speedMu, speedTesting, sem)

	// P1-H: Budget persisted immediately across restart!
	mp.warm[19103] = WarmProbeResult{Valid: true, Reused: true, Target: "vultr", TTFBMs: 155, BodyMbps: 13.0, Bytes: warmProbeTotalBytes}
	if !e.probeSingleWarmWithBudget(context.Background(), "us2", "reality", 19103, false, time.Now(), 1) {
		t.Fatalf("warm probe failed")
	}
	reloaded := New(e.dataDir, testTopology(t), Deps{})
	if reloaded.hostStates["us2"].MonthlyBytes != warmProbeTotalBytes {
		t.Fatalf("expected persisted MonthlyBytes %d across restart, got %d", warmProbeTotalBytes, reloaded.hostStates["us2"].MonthlyBytes)
	}

	if _, id := classifyCNCarrier("T-Mobile USA", "T-Mobile", "AS21928"); id != "other" {
		t.Fatalf("T-Mobile must NOT be misclassified as China Mobile, got %q", id)
	}
	if _, id := classifyCNCarrier("British Telecom", "BT Group", "AS2856"); id != "other" {
		t.Fatalf("British Telecom must NOT be misclassified as China Telecom, got %q", id)
	}
	if d, id := classifyCNCarrier("Chinanet", "China Telecom", "AS4134"); d != "China Telecom" || id != "telecom" {
		t.Fatalf("AS4134 must classify as China Telecom, got %q %q", d, id)
	}
	if filepath.Base(reloaded.path) != "autopilot.json" {
		t.Fatalf("unexpected persist path")
	}
}

// 8. Round-3 Regressions: PendingConfirm rejected as candidate, missing host group -> config_error,
// abort mid-DELETE, inactive Reality respects backoff, budgetPersistErr self-heals, and SetMode logs accurate prev->to!
func TestRound3EdgeCasesPendingConfirmMissingGroupMultiDeleteBackoffAndPersistRecovery(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	mp := newMockProber()
	e, _, _, _ := ms.newTestEngine(t, mp)

	now := time.Now()
	markVerifiedHealthy(e, "us2", "reality", now, 150, 13.0)
	e.hostStates["us2"].Protocols["reality"].PendingConfirm = true
	if isVerifiedCandidateLocked(e.hostStates["us2"].Protocols["reality"], "core", now) {
		t.Fatalf("PendingConfirm protocol must NEVER pass isVerifiedCandidateLocked")
	}
	e.hostStates["us2"].Protocols["reality"].PendingConfirm = false

	ms.mu.Lock()
	delete(ms.groups, "🇺🇸 US4")
	ms.mu.Unlock()
	if _, err := e.syncFromMihomo(); err != nil {
		t.Fatal(err)
	}
	if !e.hostStates["us4"].UnknownLeaf || e.hostStates["us4"].Status != "config_error" || e.hostStates["us4"].ActiveProtocol != "" {
		t.Fatalf("missing host group must enter config_error, got %+v", e.hostStates["us4"])
	}

	before := time.Now().Add(-20 * time.Second).Format(time.RFC3339Nano)
	ms.mu.Lock()
	ms.conns = []mockMihomoConn{
		{ID: "c1", Start: before, Chains: []string{"🇺🇸 US1 Reality", "Core"}, Host: "a.com"},
		{ID: "c2", Start: before, Chains: []string{"🇺🇸 US1 Reality", "Core"}, Host: "b.com"},
	}
	ms.deletes = nil
	ms.mu.Unlock()
	calls := 0
	closed := closeDeadProtocolConnections(ms.mihomoReq, "Core", "🇺🇸 US1 Reality", nil, time.Now(), func() bool {
		calls++
		return calls <= 3
	})
	if closed != 1 || len(ms.deletes) != 1 {
		t.Fatalf("abort mid-multi-DELETE must stop after 1st delete, got closed=%d deletes=%v", closed, ms.deletes)
	}

	e.hostStates["us1"].ActiveProtocol = "anytls"
	e.hostStates["us1"].ActiveNode = "🇺🇸 US1 AnyTLS"
	e.hostStates["us1"].BackoffUntil = now.Add(30 * time.Minute).Unix()
	e.laneStates["core"].LiveNow = "🇺🇸 US2"
	e.laneStates["follow"].LiveNow = "🇺🇸 US2"
	e.laneStates["bulk"].LiveNow = "🇺🇸 US3"
	e.laneStates["pinned"].LiveNow = "🇺🇸 US2"
	e.runWarmBandwidthPass(context.Background(), now, true, 99)
	if mp.warmHits[19101] != 0 {
		t.Fatalf("non-carrying degraded host under BackoffUntil must skip periodic Reality recheck, got hits=%d", mp.warmHits[19101])
	}

	e.mu.Lock()
	e.budgetPersistErr = "injected transient disk error"
	ok := e.reserveBudgetLocked("us2", warmProbeTotalBytes)
	errAfter := e.budgetPersistErr
	e.reconcileBudgetAndPersistLocked("us2", warmProbeTotalBytes, 0)
	e.mu.Unlock()
	if !ok || errAfter != "" {
		t.Fatalf("budgetPersistErr should self-heal once savePersistedLocked succeeds, ok=%v err=%q", ok, errAfter)
	}

	if err := e.SetMode(ModeActive); err != nil {
		t.Fatal(err)
	}
	if err := e.SetMode(ModeDryRun); err != nil {
		t.Fatal(err)
	}
	snap := e.Snapshot()
	if len(snap.Events) == 0 || snap.Events[0].From != ModeActive || snap.Events[0].To != ModeDryRun {
		t.Fatalf("expected mode log active->dry_run, got %+v", snap.Events[0])
	}
}

func TestAutopilotBackoffLadderAndBulkCooldown(t *testing.T) {
	ms := newMockMihomoServer()
	defer ms.srv.Close()
	e, _, _, _ := ms.newTestEngine(t, nil)
	if err := e.SetMode(ModeActive); err != nil {
		t.Fatal(err)
	}
	if _, err := e.syncFromMihomo(); err != nil {
		t.Fatal(err)
	}

	base := time.Date(2026, 12, 19, 9, 0, 0, 0, cstZone)
	badWarm := WarmProbeResult{Valid: true, Reused: true, Target: "vultr", TTFBMs: 360, BodyMbps: 2.5, TotalMs: 1200, Bytes: warmProbeTotalBytes}
	e.applyWarmResult("us1", "reality", badWarm, base, 1)
	if e.hostStates["us1"].BackoffUntil != 0 {
		t.Fatalf("expected no backoff on 1st warm fail, got %d", e.hostStates["us1"].BackoffUntil)
	}
	wantSteps := []time.Duration{5 * time.Minute, 15 * time.Minute, 30 * time.Minute, 60 * time.Minute, 120 * time.Minute, 240 * time.Minute, 240 * time.Minute}
	for i, want := range wantSteps {
		now := base.Add(time.Duration(i+1) * time.Hour)
		e.applyWarmResult("us1", "reality", badWarm, now, uint64(i+2))
		gotDur := time.Unix(e.hostStates["us1"].BackoffUntil, 0).Sub(now)
		if gotDur != want {
			t.Fatalf("step %d: expected backoff %v, got %v", i, want, gotDur)
		}
	}

	now := base.Add(10 * time.Hour)
	markVerifiedHealthy(e, "us2", "reality", now, 145, 13.5)
	markVerifiedHealthy(e, "us4", "reality", now, 220, 9.5)
	p1 := e.hostStates["us1"].Protocols["reality"]
	p1.HasLiveness, p1.Reachable, p1.HardDownConfirmed = true, false, true
	p3 := e.hostStates["us3"].Protocols["reality"]
	p3.HasLiveness, p3.Reachable, p3.HardDownConfirmed = true, false, true

	e.recomputeAndActuate(context.Background(), now)
	coreCD := time.Unix(e.laneStates["core"].CooldownUntil, 0).Sub(now)
	bulkCD := time.Unix(e.laneStates["bulk"].CooldownUntil, 0).Sub(now)
	if coreCD != promoteCooldown {
		t.Fatalf("expected core promote cooldown %v, got %v", promoteCooldown, coreCD)
	}
	if bulkCD != bulkPromoteCooldown {
		t.Fatalf("expected bulk promote cooldown %v, got %v", bulkPromoteCooldown, bulkCD)
	}
}

func TestOnEventHookAndPausedStartup(t *testing.T) {
	var got []string
	e := New(t.TempDir(), testTopology(t), Deps{
		OnEvent: func(ev DecisionEvent) { got = append(got, ev.Kind) },
	})
	if err := e.SetMode(ModePaused); err != nil {
		t.Fatal(err)
	}
	if e.StartupCycle(context.Background()) {
		t.Fatal("paused startup must not run cycle")
	}
	if e.probing.Load() || e.cycleSeq != 0 {
		t.Fatal("paused startup touched probing/cycleSeq")
	}
	if len(got) == 0 || got[0] != "mode" {
		t.Fatalf("expected OnEvent hook to fire for mode change, got %v", got)
	}
}
