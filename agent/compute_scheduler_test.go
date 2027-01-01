package main

import (
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testComputeNodesFixture() []computeNodeCapacity {
	bat := 88
	return []computeNodeCapacity{
		{
			ID: "flash", Name: "全闪 NAS", OS: "linux", Online: true,
			Cores: 8, MemTotalGB: 32, MemAvailGB: 26, Status: "idle", IdleScore: 90,
			Tools: []string{"docker", "git", "go", "node", "python3", "uv"},
		},
		{
			ID: "m4a", Name: "Mac mini M4a", OS: "macos", Online: true,
			Cores: 10, MemTotalGB: 16, MemAvailGB: 10, Status: "idle", IdleScore: 82,
			Tools: []string{"cargo", "git", "go", "node", "pytest", "python3", "uv"},
		},
		{
			ID: "m5", Name: "MacBook Pro M5", OS: "macos", Online: true,
			Cores: 14, MemTotalGB: 48, MemAvailGB: 30, Status: "idle", IdleScore: 86,
			BatteryPct: &bat,
			Tools:      []string{"cargo", "git", "go", "node", "pytest", "python3", "uv"},
		},
		{
			ID: "leo-01", Name: "Ubuntu K3s-A", OS: "linux", Online: false, PowerMode: "on-demand",
			Cores: 6, MemTotalGB: 16, MemAvailGB: 0, Status: "standby", IdleScore: 0,
		},
	}
}

func TestComputeSchedulerConcurrentClaimNoDoubleBook(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	sched := &ComputeScheduler{nowFn: func() time.Time { return now }}
	nodes := []computeNodeCapacity{
		{
			ID: "flash", Name: "全闪 NAS", OS: "linux", Online: true,
			Cores: 4, MemTotalGB: 12, MemAvailGB: 8, Status: "idle", IdleScore: 90, // 2 slots max
			Tools: []string{"git", "python3", "uv"},
		},
	}

	// 10 agents concurrently request a heavy task (2 slots / 6GB) with autoClaim=true.
	// Strictly ONE must win the lease; the remaining 9 must be atomically queued!
	const workers = 10
	var claimedCount int32
	var queuedCount int32
	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func(idx int) {
			defer wg.Done()
			tsk, _, err := sched.Submit(dir, TaskSubmitInput{
				Title:       fmt.Sprintf("heavy-suite-%d", idx),
				Repo:        "memfw",
				Weight:      "heavy",
				NeedOS:      "linux",
				NeedTools:   []string{"uv"},
				SubmittedBy: fmt.Sprintf("agent-%d", idx),
				AutoClaim:   true,
			}, nodes)
			if err != nil {
				t.Errorf("submit %d failed: %v", idx, err)
				return
			}
			switch tsk.Status {
			case "claimed":
				atomic.AddInt32(&claimedCount, 1)
			case "queued":
				atomic.AddInt32(&queuedCount, 1)
			default:
				t.Errorf("unexpected status %q for task %s", tsk.Status, tsk.ID)
			}
		}(i)
	}
	wg.Wait()

	if claimedCount != 1 || queuedCount != workers-1 {
		t.Fatalf("expected 1 claimed and %d queued, got claimed=%d queued=%d", workers-1, claimedCount, queuedCount)
	}

	enriched, snap := sched.EnrichNodesAndSnapshot(dir, nodes)
	if enriched[0].UsedSlots != 2 || enriched[0].FreeSlots != 0 {
		t.Fatalf("expected flash slots 2/2 used (0 free), got used=%d free=%d", enriched[0].UsedSlots, enriched[0].FreeSlots)
	}
	if snap["queuedCount"].(int) != workers-1 {
		t.Fatalf("expected queuedCount=%d, got %v", workers-1, snap["queuedCount"])
	}
}

func TestComputeSchedulerLifecyclePromoteAndTTLExpiry(t *testing.T) {
	dir := t.TempDir()
	cur := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	sched := &ComputeScheduler{nowFn: func() time.Time { return cur }}
	nodes := testComputeNodesFixture()

	// 1. Submit a macOS task -> prefers local M5 workstation (keeps M4a dedicated to 24x7 small models).
	t1, meta1, err := sched.Submit(dir, TaskSubmitInput{
		Title: "homelab-os macos test", Repo: "homelab-os",
		Weight: "medium", NeedOS: "macos", NeedTools: []string{"go", "node"},
		SubmittedBy: "claude", AutoClaim: true, TTLSec: 120,
	}, nodes)
	if err != nil {
		t.Fatalf("submit t1: %v", err)
	}
	if !meta1["claimed"].(bool) || t1.AssignedHost != "m5" {
		t.Fatalf("expected m5 claimed for macos local tests over m4a, got status=%s host=%s", t1.Status, t1.AssignedHost)
	}

	// 2. Fill flash's 4 slots with two heavy Linux tasks (2 slots each).
	l1, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "memfw full-1", Weight: "heavy", NeedOS: "linux", NeedTools: []string{"uv"},
		SubmittedBy: "claude", AutoClaim: true, TTLSec: 60,
	}, nodes)
	if err != nil || l1.Status != "claimed" || l1.AssignedHost != "flash" {
		t.Fatalf("expected l1 claimed on flash, got %+v err=%v", l1, err)
	}
	l2, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "memfw full-2", Weight: "heavy", NeedOS: "linux", NeedTools: []string{"uv"},
		SubmittedBy: "codex", AutoClaim: true, TTLSec: 60,
	}, nodes)
	if err != nil || l2.Status != "claimed" || l2.AssignedHost != "flash" {
		t.Fatalf("expected l2 claimed on flash, got %+v err=%v", l2, err)
	}

	// 3. Third heavy Linux task must queue AND cite wakeable standby leo-01!
	l3, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "lance-corpus heavy", Weight: "heavy", NeedOS: "linux", NeedTools: []string{"uv"},
		SubmittedBy: "antigravity", AutoClaim: true, Priority: 80,
	}, nodes)
	if err != nil || l3.Status != "queued" || l3.QueuePos != 1 {
		t.Fatalf("expected l3 queued at pos 1, got status=%s pos=%d err=%v", l3.Status, l3.QueuePos, err)
	}
	if l3.WaitReason == "" {
		t.Fatalf("expected waitReason mentioning standby/full, got empty")
	}

	// 4. Heartbeat extends l1 and transitions it to running.
	hb, err := sched.Heartbeat(dir, TaskHeartbeatInput{
		TaskID: l1.ID, LeaseID: l1.LeaseID, Progress: "pytest shard 1/2", ExtendSec: 300,
	})
	if err != nil || hb.Status != "running" || hb.Progress != "pytest shard 1/2" {
		t.Fatalf("heartbeat failed: %+v err=%v", hb, err)
	}

	// 5. Advance clock 70s -> l2 expires (60s TTL), l1 stays running (300s extended), l3 auto-promotes to ready!
	cur = cur.Add(70 * time.Second)
	_, snap := sched.EnrichNodesAndSnapshot(dir, nodes)
	if snap["readyCount"].(int) != 1 {
		t.Fatalf("expected l3 promoted to ready after l2 expired, got readyCount=%v", snap["readyCount"])
	}

	// 6. Another worker claims l3 from the ready queue cleanly.
	claimed, ok, reason, err := sched.Claim(dir, TaskClaimInput{
		AgentID: "codex-worker-2", OS: "linux",
	}, nodes)
	if err != nil || !ok || claimed.ID != l3.ID || claimed.AssignedHost != "flash" {
		t.Fatalf("expected codex-worker-2 to claim l3 on flash, got ok=%v reason=%q task=%+v err=%v", ok, reason, claimed, err)
	}

	// 7. Complete l3 with structured TestResult -> persists evidence & releases flash slots.
	exitZero := 0
	doneTask, err := sched.Complete(dir, TaskCompleteInput{
		TaskID: l3.ID, LeaseID: claimed.LeaseID, Status: "done", ExitCode: &exitZero,
		Summary: "All 420 tests passed",
		TestResult: &TaskTestResult{
			Passed: 420, Failed: 0, Skipped: 3, Category: "pass", Manifest: "verified",
		},
	}, nodes)
	if err != nil || doneTask.Status != "done" || doneTask.TestResult == nil || doneTask.TestResult.Passed != 420 {
		t.Fatalf("complete failed: %+v err=%v", doneTask, err)
	}

	// 8. Verify fresh scheduler instance reloads persisted state from disk.
	schedReload := &ComputeScheduler{nowFn: func() time.Time { return cur }}
	_, snapReload := schedReload.EnrichNodesAndSnapshot(dir, nodes)
	if snapReload["activeCount"].(int) != 2 { // t1 on m4a + l1 on flash
		t.Fatalf("expected 2 active leases after reload, got %v", snapReload["activeCount"])
	}
}

func TestComputeSchedulerNaNInfMemorySanitized(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	sched := &ComputeScheduler{nowFn: func() time.Time { return now }}
	nodes := []computeNodeCapacity{
		{
			ID: "flash", Name: "Flash", OS: "linux", Online: true,
			Cores: 8, MemTotalGB: 32, MemAvailGB: 4.0, Status: "idle", IdleScore: 90,
		},
	}

	// NaN NeedMemGB on heavy (default 6.0 GB) must NOT bypass 4.0 GB node limit or poison accounting.
	t1, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "nan-mem", Weight: "heavy", NeedMemGB: math.NaN(),
		NeedOS: "linux", SubmittedBy: "agent-1", AutoClaim: true,
	}, nodes)
	if err != nil {
		t.Fatalf("submit nan-mem: %v", err)
	}
	if math.IsNaN(t1.NeedMemGB) || t1.NeedMemGB != 6.0 {
		t.Fatalf("expected NaN NeedMemGB sanitized to heavy default 6.0, got %v", t1.NeedMemGB)
	}
	if t1.Status != "queued" {
		t.Fatalf("expected 6GB task queued on 4GB node, got status=%s", t1.Status)
	}

	// +Inf NeedMemGB must also sanitize safely and not bypass.
	t2, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "inf-mem", Weight: "medium", NeedMemGB: math.Inf(1),
		NeedOS: "linux", SubmittedBy: "agent-2", AutoClaim: true,
	}, nodes)
	if err != nil {
		t.Fatalf("submit inf-mem: %v", err)
	}
	if math.IsNaN(t2.NeedMemGB) || math.IsInf(t2.NeedMemGB, 0) || t2.NeedMemGB != 3.0 {
		t.Fatalf("expected +Inf NeedMemGB sanitized to medium default 3.0, got %v", t2.NeedMemGB)
	}

	// NaN node MemAvailGB must never admit memory-requiring tasks or produce NaN RemainingMemGB.
	nanNodes := []computeNodeCapacity{
		{
			ID: "badnode", Name: "Bad", OS: "linux", Online: true,
			Cores: 8, MemTotalGB: 32, MemAvailGB: math.NaN(), Status: "idle", IdleScore: 90,
		},
	}
	enriched, _ := sched.EnrichNodesAndSnapshot(dir, nanNodes)
	if math.IsNaN(enriched[0].RemainingMemGB) || enriched[0].RemainingMemGB != 0 {
		t.Fatalf("expected NaN MemAvailGB clamped to 0, got %v", enriched[0].RemainingMemGB)
	}
}

func TestComputeSchedulerResidualBackfillNoStarvationAndInfeasibleNoDeadlock(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	sched := &ComputeScheduler{nowFn: func() time.Time { return now }}
	nodes := []computeNodeCapacity{
		{
			ID: "flash", Name: "Flash", OS: "linux", Online: true,
			Cores: 8, MemTotalGB: 32, MemAvailGB: 12.0, Status: "idle", IdleScore: 90, // 4 slots, 12 GB
		},
	}

	// H1 (prio 90, 2 slots, 6 GB) running; H2 (prio 90, 2 slots, 8 GB) queued behind H1.
	h1, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "H1", Weight: "heavy", NeedSlots: 2, NeedMemGB: 6.0, Priority: 90,
		NeedOS: "linux", SubmittedBy: "w1", AutoClaim: true,
	}, nodes)
	if err != nil || h1.Status != "claimed" {
		t.Fatalf("expected H1 claimed, got %+v err=%v", h1, err)
	}
	now = now.Add(time.Second)
	h2, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "H2", Weight: "heavy", NeedSlots: 2, NeedMemGB: 8.0, Priority: 90,
		NeedOS: "linux", SubmittedBy: "w2",
	}, nodes)
	if err != nil || h2.Status != "queued" {
		t.Fatalf("expected H2 queued, got %+v err=%v", h2, err)
	}

	// L1 (prio 10, 1 slot, 2 GB) CAN backfill (residual 2 + H2 8 = 10 <= 12).
	now = now.Add(time.Second)
	l1, _, _ := sched.Submit(dir, TaskSubmitInput{
		Title: "L1", Weight: "light", NeedSlots: 1, NeedMemGB: 2.0, Priority: 10,
		NeedOS: "linux", SubmittedBy: "bf1", AutoClaim: true,
	}, nodes)
	if l1.Status != "claimed" {
		t.Fatalf("expected work-conserving L1 backfill claimed, got %s (%s)", l1.Status, l1.WaitReason)
	}

	// L2 (prio 10, 1 slot, 2 GB) CAN backfill (residual 4 + H2 8 = 12 <= 12).
	now = now.Add(time.Second)
	l2, _, _ := sched.Submit(dir, TaskSubmitInput{
		Title: "L2", Weight: "light", NeedSlots: 1, NeedMemGB: 2.0, Priority: 10,
		NeedOS: "linux", SubmittedBy: "bf2", AutoClaim: true,
	}, nodes)
	if l2.Status != "claimed" {
		t.Fatalf("expected work-conserving L2 backfill claimed, got %s (%s)", l2.Status, l2.WaitReason)
	}

	// H1 finishes -> H2 MUST promote immediately without waiting for L1/L2!
	now = now.Add(time.Second)
	if _, err := sched.Complete(dir, TaskCompleteInput{
		TaskID: h1.ID, LeaseID: h1.LeaseID, Status: "done",
	}, nodes); err != nil {
		t.Fatalf("complete H1: %v", err)
	}
	_, snap := sched.EnrichNodesAndSnapshot(dir, nodes)
	ready := snap["readyTasks"].([]ScheduledTask)
	if len(ready) != 1 || ready[0].ID != h2.ID {
		t.Fatalf("expected H2 immediately promoted to ready after H1 finished, got ready=%+v", ready)
	}

	// Separate check: L3 (3 GB) while H1(6GB) runs and H2(8GB) waits MUST be blocked (3+8=11 > 10)!
	sched2 := &ComputeScheduler{nowFn: func() time.Time { return now }}
	smallNodes := []computeNodeCapacity{
		{
			ID: "flash", Name: "Flash", OS: "linux", Online: true,
			Cores: 8, MemTotalGB: 32, MemAvailGB: 10.0, Status: "idle", IdleScore: 90,
		},
	}
	_, _, _ = sched2.Submit(t.TempDir(), TaskSubmitInput{
		Title: "H1", NeedSlots: 2, NeedMemGB: 6.0, Priority: 90, NeedOS: "linux", AutoClaim: true,
	}, smallNodes)
	now = now.Add(time.Second)
	_, _, _ = sched2.Submit(dir, TaskSubmitInput{
		Title: "H2", NeedSlots: 2, NeedMemGB: 8.0, Priority: 90, NeedOS: "linux",
	}, smallNodes)
	now = now.Add(time.Second)
	lStarve, _, _ := sched2.Submit(dir, TaskSubmitInput{
		Title: "L-starve", NeedSlots: 1, NeedMemGB: 3.0, Priority: 10, NeedOS: "linux", AutoClaim: true,
	}, smallNodes)
	if lStarve.Status != "queued" {
		t.Fatalf("expected starving backfill L(3GB) blocked when H2(8GB) waits on 10GB node, got %s", lStarve.Status)
	}

	// CEGIS check: Infeasible high-priority waiter (8 slots / 64 GB) must NOT deadlock feasible L on empty node!
	sched3 := &ComputeScheduler{nowFn: func() time.Time { return now }}
	d3 := t.TempDir()
	imp, _, _ := sched3.Submit(d3, TaskSubmitInput{
		Title: "impossible-high", NeedSlots: 8, NeedMemGB: 64.0, Priority: 100, NeedOS: "linux",
	}, smallNodes)
	if imp.Status != "queued" {
		t.Fatalf("expected impossible task queued, got %s", imp.Status)
	}
	now = now.Add(time.Second)
	feas, _, _ := sched3.Submit(d3, TaskSubmitInput{
		Title: "feasible-low", NeedSlots: 1, NeedMemGB: 2.0, Priority: 10, NeedOS: "linux", AutoClaim: true,
	}, smallNodes)
	if feas.Status != "claimed" {
		t.Fatalf("infeasible high-priority waiter deadlocked feasible low-priority task: status=%s reason=%q", feas.Status, feas.WaitReason)
	}
}

func TestComputeSchedulerAutoClaimNoPriorityQueueJump(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	sched := &ComputeScheduler{nowFn: func() time.Time { return now }}
	nodes := []computeNodeCapacity{
		{
			ID: "flash", Name: "Flash", OS: "linux", Online: true,
			Cores: 4, MemTotalGB: 12, MemAvailGB: 8.0, Status: "idle", IdleScore: 90, // 2 slots
		},
	}

	// T1 fills both slots with 60s TTL
	t1, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "T1", Weight: "heavy", Priority: 50, NeedOS: "linux", AutoClaim: true, TTLSec: 60,
	}, nodes)
	if err != nil || t1.Status != "claimed" {
		t.Fatalf("expected T1 claimed, got %+v err=%v", t1, err)
	}
	// High-priority waiter W (prio 90) queues
	now = now.Add(10 * time.Second)
	w, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "W-high", Weight: "heavy", Priority: 90, NeedOS: "linux",
	}, nodes)
	if err != nil || w.Status != "queued" {
		t.Fatalf("expected W queued, got %+v err=%v", w, err)
	}
	// T1 expires; low-priority L (prio 10, AutoClaim=true) arrives -> MUST NOT steal W's slots!
	now = now.Add(60 * time.Second)
	l, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "L-low", Weight: "heavy", Priority: 10, NeedOS: "linux", AutoClaim: true,
	}, nodes)
	if err != nil {
		t.Fatalf("submit L: %v", err)
	}
	if l.Status != "queued" {
		t.Fatalf("low-priority AutoClaim task jumped queue ahead of prio 90 waiter: status=%s", l.Status)
	}
	_, snap := sched.EnrichNodesAndSnapshot(dir, nodes)
	ready := snap["readyTasks"].([]ScheduledTask)
	if len(ready) != 1 || ready[0].ID != w.ID {
		t.Fatalf("expected high-priority waiter W promoted to ready, got %+v", ready)
	}
}

func TestComputeSchedulerReadyClaimRejectsHotOfflineNode(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	sched := &ComputeScheduler{nowFn: func() time.Time { return now }}
	healthy := []computeNodeCapacity{
		{
			ID: "flash", Name: "Flash", OS: "linux", Online: true,
			Cores: 8, MemTotalGB: 32, MemAvailGB: 16.0, Status: "idle", IdleScore: 90,
		},
	}

	// Task becomes ready on flash
	tsk, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "ready-task", Weight: "heavy", NeedOS: "linux",
	}, healthy)
	if err != nil || tsk.Status != "ready" || tsk.AssignedHost != "flash" {
		t.Fatalf("expected ready on flash, got %+v err=%v", tsk, err)
	}

	// Node overheats before Claim() is called -> Claim MUST reject and requeue instead of granting lease on hot node!
	hot := []computeNodeCapacity{
		{
			ID: "flash", Name: "Flash", OS: "linux", Online: true,
			Cores: 8, MemTotalGB: 32, MemAvailGB: 16.0, Status: "hot", IdleScore: 0,
		},
	}
	_, claimed, _, err := sched.Claim(dir, TaskClaimInput{AgentID: "worker-1", OS: "linux"}, hot)
	if err != nil {
		t.Fatalf("claim on hot node returned unexpected error: %v", err)
	}
	if claimed {
		t.Fatal("Claim() granted a lease on an overheated (Status=hot) node!")
	}
}

func TestComputeSchedulerCompleteAndHeartbeatOwnershipGuards(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	sched := &ComputeScheduler{nowFn: func() time.Time { return now }}
	nodes := []computeNodeCapacity{
		{
			ID: "flash", Name: "Flash", OS: "linux", Online: true,
			Cores: 4, MemTotalGB: 12, MemAvailGB: 8.0, Status: "idle", IdleScore: 90,
		},
	}

	// 1. Unclaimed "ready" task cannot be marked "done" without Force.
	unclaimed, _, _ := sched.Submit(dir, TaskSubmitInput{
		Title: "unclaimed", Weight: "light", NeedOS: "linux",
	}, nodes)
	if _, err := sched.Complete(dir, TaskCompleteInput{TaskID: unclaimed.ID, Status: "done"}, nodes); err == nil {
		t.Fatal("expected error completing unclaimed ready task as done")
	}
	// Cancelling unclaimed task IS still allowed.
	if c, err := sched.Complete(dir, TaskCompleteInput{TaskID: unclaimed.ID, Status: "cancelled"}, nodes); err != nil || c.Status != "cancelled" {
		t.Fatalf("expected cancel of unclaimed task to succeed, got %+v err=%v", c, err)
	}

	// 2. Heartbeat rejects wrong AgentID when supplied.
	leased, _, _ := sched.Submit(dir, TaskSubmitInput{
		Title: "leased", Weight: "light", NeedOS: "linux", SubmittedBy: "worker-A", AutoClaim: true, TTLSec: 60,
	}, nodes)
	if _, err := sched.Heartbeat(dir, TaskHeartbeatInput{
		TaskID: leased.ID, LeaseID: leased.LeaseID, AgentID: "worker-B",
	}); err == nil {
		t.Fatal("expected error on Heartbeat with mismatched AgentID")
	}

	// 3. After TTL expiry, stale Complete(status="done") MUST fail (not silently return nil!).
	now = now.Add(70 * time.Second)
	if _, err := sched.Complete(dir, TaskCompleteInput{
		TaskID: leased.ID, LeaseID: leased.LeaseID, Status: "done",
	}, nodes); err == nil {
		t.Fatal("expected error when completing an expired task as done")
	}

	// 4. Duplicate idempotent Complete(status="done") with same lease succeeds with zero slot underflow.
	t2, _, _ := sched.Submit(dir, TaskSubmitInput{
		Title: "idempotent", Weight: "heavy", NeedOS: "linux", SubmittedBy: "worker-A", AutoClaim: true, TTLSec: 60,
	}, nodes)
	if _, err := sched.Complete(dir, TaskCompleteInput{TaskID: t2.ID, LeaseID: t2.LeaseID, Status: "done"}, nodes); err != nil {
		t.Fatalf("first complete failed: %v", err)
	}
	if _, err := sched.Complete(dir, TaskCompleteInput{TaskID: t2.ID, LeaseID: t2.LeaseID, Status: "done"}, nodes); err != nil {
		t.Fatalf("idempotent duplicate complete failed: %v", err)
	}
	enriched, _ := sched.EnrichNodesAndSnapshot(dir, nodes)
	if enriched[0].UsedSlots != 0 || enriched[0].FreeSlots != enriched[0].MaxSlots {
		t.Fatalf("slot accounting drifted after duplicate complete: used=%d free=%d max=%d",
			enriched[0].UsedSlots, enriched[0].FreeSlots, enriched[0].MaxSlots)
	}
}

func TestComputeSchedulerOSRoutingN305WindowsAndM5MacOS(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	sched := &ComputeScheduler{nowFn: func() time.Time { return now }}
	bat := 90
	nodes := []computeNodeCapacity{
		{
			ID: "n305", Name: "Win11 测试节点 N305", OS: "windows", Online: true,
			Cores: 8, MemTotalGB: 16, MemAvailGB: 11, Status: "idle", IdleScore: 84,
			Tools: []string{"git", "go", "node", "npm", "pnpm", "python3", "uv"},
		},
		{
			ID: "m4a", Name: "Mac mini M4a", OS: "macos", Online: true,
			Cores: 10, MemTotalGB: 16, MemAvailGB: 12, Status: "idle", IdleScore: 88,
			Tools: []string{"git", "go", "node", "python3", "uv"},
		},
		{
			ID: "m5", Name: "MacBook Pro M5", OS: "macos", Online: true,
			Cores: 14, MemTotalGB: 128, MemAvailGB: 64, Status: "idle", IdleScore: 76,
			BatteryPct: &bat,
			Tools:      []string{"git", "go", "node", "pnpm", "python3", "uv"},
		},
		{
			ID: "leo-03", Name: "Ubuntu K3s-C", OS: "linux", Online: true,
			Cores: 12, MemTotalGB: 32, MemAvailGB: 24, Status: "idle", IdleScore: 85,
			Tools: []string{"cargo", "git", "go", "node", "pnpm", "python3", "uv"},
		},
	}

	winTask, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "win-ci", Weight: "medium", NeedOS: "windows", NeedTools: []string{"go", "uv"},
		SubmittedBy: "pipeline", AutoClaim: true,
	}, nodes)
	if err != nil || winTask.AssignedHost != "n305" {
		t.Fatalf("expected windows task routed to n305, got host=%s err=%v", winTask.AssignedHost, err)
	}

	macTask, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "mac-local", Weight: "medium", NeedOS: "macos", NeedTools: []string{"go"},
		SubmittedBy: "pipeline", AutoClaim: true,
	}, nodes)
	if err != nil || macTask.AssignedHost != "m5" {
		t.Fatalf("expected macos task routed locally to m5 (protecting m4a small-model hub), got host=%s err=%v", macTask.AssignedHost, err)
	}

	linuxTask, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "linux-heavy", Weight: "heavy", NeedOS: "linux", NeedTools: []string{"go"},
		SubmittedBy: "pipeline", AutoClaim: true,
	}, nodes)
	if err != nil || linuxTask.AssignedHost != "leo-03" {
		t.Fatalf("expected linux heavy task routed to leo-03, got host=%s err=%v", linuxTask.AssignedHost, err)
	}
}

func TestComputeSchedulerOmarchyLaptopGuards(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	sched := &ComputeScheduler{nowFn: func() time.Time { return now }}
	bat := 80
	nodes := []computeNodeCapacity{
		{
			ID: "a1706", Name: "Omarchy A1706", OS: "linux", Online: true,
			Cores: 4, MemTotalGB: 16, MemAvailGB: 12, Status: "idle", IdleScore: 95,
			BatteryPct: &bat, Tools: []string{"git", "go", "python3"},
		},
		{
			ID: "a1278", Name: "Omarchy A1278", OS: "linux", Online: true,
			Cores: 4, MemTotalGB: 16, MemAvailGB: 12, Status: "idle", IdleScore: 90,
			BatteryPct: &bat, Tools: []string{"git", "go", "python3"},
		},
		{
			ID: "a1398", Name: "Omarchy A1398", OS: "linux", Online: true,
			Cores: 8, MemTotalGB: 16, MemAvailGB: 12, Status: "idle", IdleScore: 90,
			BatteryPct: &bat, Tools: []string{"git", "go", "python3"},
		},
		{
			ID: "flash", Name: "全闪 NAS", OS: "linux", Online: true,
			Cores: 8, MemTotalGB: 32, MemAvailGB: 24, Status: "idle", IdleScore: 80,
			Tools: []string{"git", "go", "python3"},
		},
	}

	enriched, _ := sched.EnrichNodesAndSnapshot(dir, nodes)
	byID := map[string]computeNodeCapacity{}
	for _, n := range enriched {
		byID[n.ID] = n
	}
	if byID["a1706"].MaxSlots != 0 {
		t.Fatalf("expected a1706 portable laptop hard-locked to 0 slots, got %d", byID["a1706"].MaxSlots)
	}
	if len(byID["a1706"].CanAccept) != 1 || byID["a1706"].CanAccept[0] != "portable_protected" {
		t.Fatalf("expected a1706 canAccept=[portable_protected], got %v", byID["a1706"].CanAccept)
	}
	if byID["a1278"].MaxSlots != 1 {
		t.Fatalf("expected a1278 capped at 1 light slot, got %d", byID["a1278"].MaxSlots)
	}
	// Heavy Linux build must pick flash over laptops a1398/a1278/a1706.
	t1, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "heavy-linux", Weight: "heavy", NeedOS: "linux", NeedTools: []string{"go"},
		SubmittedBy: "test", AutoClaim: true,
	}, nodes)
	if err != nil || t1.AssignedHost != "flash" {
		t.Fatalf("expected flash over laptops for heavy linux, got host=%s err=%v", t1.AssignedHost, err)
	}
	// Even explicitly targeting a1706 cannot claim slots.
	t2, _, err := sched.Submit(dir, TaskSubmitInput{
		Title: "blocked-portable", Weight: "light", NeedOS: "linux", PreferredHost: "a1706",
		SubmittedBy: "test", AutoClaim: true,
	}, nodes)
	if err != nil || t2.Status != "queued" {
		t.Fatalf("expected a1706 preferred task queued (0 slots), got status=%s host=%s err=%v", t2.Status, t2.AssignedHost, err)
	}
}
