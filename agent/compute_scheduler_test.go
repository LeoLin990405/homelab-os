package main

import (
	"fmt"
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

	// 1. Submit a macOS task -> prefers always-on m4a over battery laptop m5!
	t1, meta1, err := sched.Submit(dir, TaskSubmitInput{
		Title: "homelab-os macos test", Repo: "homelab-os",
		Weight: "medium", NeedOS: "macos", NeedTools: []string{"go", "node"},
		SubmittedBy: "claude", AutoClaim: true, TTLSec: 120,
	}, nodes)
	if err != nil {
		t.Fatalf("submit t1: %v", err)
	}
	if !meta1["claimed"].(bool) || t1.AssignedHost != "m4a" {
		t.Fatalf("expected m4a claimed over battery m5, got status=%s host=%s", t1.Status, t1.AssignedHost)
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
