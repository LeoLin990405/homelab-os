package incidents

import (
	"fmt"
	"testing"
	"time"
)

func TestVF_AutoResolveRequiresTwoConsecutiveVerifyingClears(t *testing.T) {
	dir := t.TempDir()
	bus := &IncidentBus{}
	t0 := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)

	alert := SmartInsightItem{
		ID:       "disk-hot",
		Severity: "warn",
		Category: "storage",
		NodeID:   "flash",
		Title:    "NVMe temp high",
		Summary:  "temp=75C",
	}

	// Open incident via 2 consecutive sightings.
	bus.SyncFromInsights(dir, []SmartInsightItem{alert}, t0)
	bus.SyncFromInsights(dir, []SmartInsightItem{alert}, t0.Add(time.Minute))
	snap := bus.Snapshot(dir, "active", t0.Add(time.Minute))
	if len(snap.Incidents) != 1 {
		t.Fatalf("expected 1 open incident, got %d", len(snap.Incidents))
	}
	incID := snap.Incidents[0].ID

	// Counterexample from Quint v1 & Z3 v1:
	// 2 clear scans while still "open" must NOT accumulate stale clearStreak for future "verifying".
	bus.SyncFromInsights(dir, nil, t0.Add(2*time.Minute))
	bus.SyncFromInsights(dir, nil, t0.Add(3*time.Minute))

	// Operator calls Resolve while live probe is active -> moves to "verifying".
	res, verified, _, err := bus.Resolve(dir, IncidentResolveInput{IncidentID: incID}, []SmartInsightItem{alert}, t0.Add(4*time.Minute))
	if err != nil || verified || res.Status != "verifying" {
		t.Fatalf("expected rejected resolve -> verifying, got status=%s verified=%v err=%v", res.Status, verified, err)
	}

	// Single clear scan in "verifying" MUST NOT auto-resolve!
	bus.SyncFromInsights(dir, nil, t0.Add(5*time.Minute))
	snap1 := bus.Snapshot(dir, "all", t0.Add(5*time.Minute))
	if snap1.Incidents[0].Status != "verifying" {
		t.Fatalf("premature auto-resolve after only 1 verifying clear scan: status=%s", snap1.Incidents[0].Status)
	}

	// Second consecutive clear scan in "verifying" MUST auto-resolve and clean clearStreaks.
	bus.SyncFromInsights(dir, nil, t0.Add(6*time.Minute))
	snap2 := bus.Snapshot(dir, "all", t0.Add(6*time.Minute))
	if snap2.Incidents[0].Status != "resolved" {
		t.Fatalf("expected auto-resolve after 2 consecutive verifying clear scans, got status=%s", snap2.Incidents[0].Status)
	}
	bus.mu.Lock()
	remainingStreaks := len(bus.clearStreaks)
	bus.mu.Unlock()
	if remainingStreaks != 0 {
		t.Fatalf("expected clearStreaks cleaned after resolve, got %d leftover entries", remainingStreaks)
	}
}

func TestVF_TerminalStateImmutableAndNoDuplicateActivePerFingerprint(t *testing.T) {
	dir := t.TempDir()
	bus := &IncidentBus{}
	t0 := time.Date(2026, 12, 31, 11, 0, 0, 0, time.UTC)

	alert := SmartInsightItem{
		ID:       "svc-down",
		Severity: "critical",
		Category: "node",
		NodeID:   "m4a",
		Title:    "service down",
		Summary:  "down",
	}

	inc1, created, err := bus.Report(dir, IncidentReportInput{
		Fingerprint: incidentFingerprint(alert),
		Severity:    "critical",
		Category:    "node",
		NodeID:      "m4a",
		Title:       "service down",
	}, t0)
	if err != nil || !created {
		t.Fatalf("report1: %v", err)
	}

	// Resolve inc1 cleanly.
	if _, ok, _, err := bus.Resolve(dir, IncidentResolveInput{IncidentID: inc1.ID}, nil, t0.Add(time.Minute)); err != nil || !ok {
		t.Fatalf("resolve1 failed: ok=%v err=%v", ok, err)
	}

	// Open a fresh incident inc2 for the same fingerprint.
	inc2, created2, err := bus.Report(dir, IncidentReportInput{
		Fingerprint: incidentFingerprint(alert),
		Severity:    "critical",
		Category:    "node",
		NodeID:      "m4a",
		Title:       "service down again",
	}, t0.Add(2*time.Minute))
	if err != nil || !created2 || inc2.ID == inc1.ID {
		t.Fatalf("report2 failed: created=%v id=%s err=%v", created2, inc2.ID, err)
	}

	// Counterexample from Quint v1: Update(inc1) MUST NOT reopen resolved inc1.
	if _, err := bus.Update(dir, IncidentUpdateInput{IncidentID: inc1.ID, Status: "verifying"}, t0.Add(3*time.Minute)); err == nil {
		t.Fatalf("Update() unexpectedly reopened terminal resolved incident %s", inc1.ID)
	}

	// Resolve(inc1) while live alert is firing MUST NOT flip resolved inc1 back to "verifying"!
	got1, ok1, _, err := bus.Resolve(dir, IncidentResolveInput{IncidentID: inc1.ID}, []SmartInsightItem{alert}, t0.Add(4*time.Minute))
	if err != nil || !ok1 || got1.Status != "resolved" {
		t.Fatalf("Resolve() mutated already-resolved incident: status=%s ok=%v err=%v", got1.Status, ok1, err)
	}

	snap := bus.Snapshot(dir, "active", t0.Add(4*time.Minute))
	if snap.Summary.ActiveTotal != 1 {
		t.Fatalf("expected exactly 1 active incident for fingerprint, got %d", snap.Summary.ActiveTotal)
	}
}

func TestVF_StormAndCooldownRecoveryAndInMemoryBoundedHistory(t *testing.T) {
	bus := &IncidentBus{} // empty dataDir: in-memory mode must STILL cap history!
	t0 := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

	// Trigger storm with 4 incidents at t0.
	var ids []string
	for i := 0; i < 4; i++ {
		inc, _, err := bus.Report("", IncidentReportInput{
			Severity: "warn",
			Category: "node",
			NodeID:   fmt.Sprintf("n%d", i),
			Title:    fmt.Sprintf("alert-%d", i),
		}, t0)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, inc.ID)
	}
	if _, claimed, _, _ := bus.Claim("", IncidentClaimInput{AgentID: "bot"}, t0.Add(time.Minute)); claimed {
		t.Fatal("expected auto-claim blocked during storm")
	}

	// Recovery: after storm window (5m + 1s), storm MUST clear and auto-claim MUST succeed!
	claimedInc, claimed, reason, err := bus.Claim("", IncidentClaimInput{AgentID: "bot"}, t0.Add(incidentStormWindow+time.Second))
	if err != nil || !claimed {
		t.Fatalf("expected storm recovery to allow auto-claim, claimed=%v reason=%q err=%v", claimed, reason, err)
	}

	// Escalate sets 30m cooldown; return to open; auto-claim must wait until cooldown expires then succeed.
	tEsc := t0.Add(incidentStormWindow + 2*time.Second)
	if _, err := bus.Update("", IncidentUpdateInput{IncidentID: claimedInc.ID, Status: "escalated"}, tEsc); err != nil {
		t.Fatal(err)
	}
	if _, err := bus.Update("", IncidentUpdateInput{IncidentID: claimedInc.ID, Status: "open"}, tEsc.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	// Resolve the other 3 so only claimedInc is open.
	for _, id := range ids {
		if id != claimedInc.ID {
			_, _, _, _ = bus.Resolve("", IncidentResolveInput{IncidentID: id}, nil, tEsc.Add(2*time.Second))
		}
	}
	if _, ok, _, _ := bus.Claim("", IncidentClaimInput{AgentID: "bot"}, tEsc.Add(10*time.Minute)); ok {
		t.Fatal("expected auto-claim blocked during cooldown")
	}
	if _, ok, reason, err := bus.Claim("", IncidentClaimInput{AgentID: "bot"}, tEsc.Add(incidentDefaultCooldown+time.Second)); err != nil || !ok {
		t.Fatalf("expected cooldown recovery to allow auto-claim, ok=%v reason=%q err=%v", ok, reason, err)
	}

	// Bounded in-memory history even when dataDir == "": > incidentMaxHistory closed incidents get pruned.
	for i := 0; i < incidentMaxHistory+50; i++ {
		inc, _, err := bus.Report("", IncidentReportInput{
			Severity: "info",
			Category: "ops",
			NodeID:   "m5",
			Title:    fmt.Sprintf("hist-%d", i),
		}, t0.Add(2*time.Hour+time.Duration(i)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		_, _, _, _ = bus.Resolve("", IncidentResolveInput{IncidentID: inc.ID, Dismiss: true}, nil, t0.Add(2*time.Hour+time.Duration(i)*time.Second))
	}
	bus.mu.Lock()
	totalStored := len(bus.incidents)
	bus.mu.Unlock()
	if totalStored > incidentMaxHistory {
		t.Fatalf("in-memory history unbounded: got %d > %d", totalStored, incidentMaxHistory)
	}
}
