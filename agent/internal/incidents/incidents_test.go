package incidents

import (
	"testing"
	"time"
)

func TestIncidentBusDebounceStormCooldownAndVerifier(t *testing.T) {
	dir := t.TempDir()
	bus := &IncidentBus{}
	t0 := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

	alert1 := SmartInsightItem{
		ID:       "failed-flash-svc",
		Severity: "warn",
		Category: "node",
		NodeID:   "flash",
		Title:    "flash 存在失败服务",
		Summary:  "test-svc.service failed",
	}

	// 1. Single sighting must NOT open an incident (debounce >= 2 consecutive scans)
	bus.SyncFromInsights(dir, []SmartInsightItem{alert1}, t0)
	snap := bus.Snapshot(dir, "active", t0)
	if snap.Summary.ActiveTotal != 0 {
		t.Fatalf("single transient sighting must not open incident, got %d", snap.Summary.ActiveTotal)
	}

	// 2. Second consecutive sighting promotes to open incident
	bus.SyncFromInsights(dir, []SmartInsightItem{alert1}, t0.Add(time.Minute))
	snap = bus.Snapshot(dir, "active", t0.Add(time.Minute))
	if snap.Summary.Open != 1 || len(snap.Incidents) != 1 {
		t.Fatalf("expected 1 open incident after 2nd scan, got %+v", snap.Summary)
	}
	incID := snap.Incidents[0].ID

	// 3. Super-Agent claims & escalates in Option A plan mode (sets 30m cooldown)
	claimed, ok, reason, err := bus.Claim(dir, IncidentClaimInput{IncidentID: incID, AgentID: "orca-watchdog"}, t0.Add(2*time.Minute))
	if err != nil || !ok || claimed.Status != "triaging" {
		t.Fatalf("expected claim to succeed, ok=%v reason=%q err=%v", ok, reason, err)
	}
	upd, err := bus.Update(dir, IncidentUpdateInput{
		IncidentID:     incID,
		Status:         "escalated",
		EscalatedAgent: "agy",
		EscalationMode: "plan",
		PlanSummary:    "Root cause identified; awaiting user approval",
	}, t0.Add(3*time.Minute))
	if err != nil || upd.Status != "escalated" || upd.CooldownUntil <= t0.Add(3*time.Minute).Unix() {
		t.Fatalf("expected escalated with cooldown, got %+v err=%v", upd, err)
	}

	// 4. Independent Verifier MUST reject resolution while alert1 is still active in live telemetry
	resInc, verified, vReason, err := bus.Resolve(dir, IncidentResolveInput{IncidentID: incID}, []SmartInsightItem{alert1}, t0.Add(4*time.Minute))
	if err != nil || verified || resInc.Status != "verifying" {
		t.Fatalf("verifier must reject fake resolve while live alert persists; verified=%v status=%s reason=%q err=%v", verified, resInc.Status, vReason, err)
	}

	// 5. Once live telemetry clears, Verifier approves resolution
	resInc2, verified2, _, err := bus.Resolve(dir, IncidentResolveInput{IncidentID: incID}, nil, t0.Add(5*time.Minute))
	if err != nil || !verified2 || resInc2.Status != "resolved" {
		t.Fatalf("verifier must approve resolution when live alert cleared; verified=%v status=%s err=%v", verified2, resInc2.Status, err)
	}

	// 6. Storm circuit-breaker: >=4 distinct incidents in 5m pauses automatic claiming
	for i := 0; i < 4; i++ {
		_, _, err := bus.Report(dir, IncidentReportInput{
			Severity: "critical",
			Category: "node",
			NodeID:   "node-" + string(rune('a'+i)),
			Title:    "storm test",
		}, t0.Add(6*time.Minute))
		if err != nil {
			t.Fatalf("report storm %d: %v", i, err)
		}
	}
	stormSnap := bus.Snapshot(dir, "active", t0.Add(6*time.Minute))
	if !stormSnap.Summary.StormPaused {
		t.Fatalf("expected storm circuit-breaker to engage on 4 concurrent incidents")
	}
	_, autoClaimed, stormMsg, err := bus.Claim(dir, IncidentClaimInput{AgentID: "orca-watchdog"}, t0.Add(6*time.Minute))
	if err != nil || autoClaimed || stormMsg == "" {
		t.Fatalf("expected auto claim to pause during storm, autoClaimed=%v msg=%q", autoClaimed, stormMsg)
	}
}
