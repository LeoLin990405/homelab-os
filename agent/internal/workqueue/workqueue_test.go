package workqueue

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestWorkQueueIdempotencyFencingBackoffDLQAndVideoPreemption(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	e, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer e.Close()
	e.nowFn = func() time.Time { return now }
	ctx := context.Background()

	// 1. Idempotency key prevents duplicate job creation.
	j1, dedup1, err := e.Enqueue(ctx, EnqueueInput{
		IdempotencyKey: "blurt-req-42", Lane: LaneRealtime, App: "blurt", Kind: "asr.dual", MaxAttempts: 2,
	})
	if err != nil || dedup1 {
		t.Fatalf("first enqueue: dedup=%v err=%v", dedup1, err)
	}
	j1Dup, dedup2, err := e.Enqueue(ctx, EnqueueInput{
		IdempotencyKey: "blurt-req-42", Lane: LaneRealtime, App: "blurt", Kind: "asr.dual", MaxAttempts: 2,
	})
	if err != nil || !dedup2 || j1Dup.ID != j1.ID {
		t.Fatalf("duplicate enqueue must dedup: dedup=%v id=%s want=%s err=%v", dedup2, j1Dup.ID, j1.ID, err)
	}

	// 2. Priority ordering + Video Boost preemption of L4_background.
	_, _, _ = e.Enqueue(ctx, EnqueueInput{Lane: LaneBackground, App: "tidal", Kind: "archive.sweep"})
	_, _, _ = e.Enqueue(ctx, EnqueueInput{Lane: LaneBatch, App: "ci", Kind: "go.test"})
	e.SetVideoBoost(true, 3600, "youtube-4k", "bwg-hy2", 180)

	// Claim 1 -> must get L0_realtime first.
	c1, ok, err := e.ClaimNext(ctx, "m4a", 30_000, nil)
	if err != nil || !ok || c1.ID != j1.ID || c1.FenceToken != 1 {
		t.Fatalf("expected L0 job with fence=1, got ok=%v id=%s fence=%d err=%v", ok, c1.ID, c1.FenceToken, err)
	}

	// 3. Lease expiry -> reclaimed by worker-2 with fence=2 -> stale worker-1 rejected!
	now = now.Add(35 * time.Second)
	reaped, err := e.ReapExpiredLeases(ctx)
	if err != nil || reaped != 1 {
		t.Fatalf("reaped=%d err=%v", reaped, err)
	}
	// Advance past exponential backoff (2000ms)
	now = now.Add(5 * time.Second)
	c2, ok, err := e.ClaimNext(ctx, "m5", 30_000, nil)
	if err != nil || !ok || c2.ID != j1.ID || c2.FenceToken != 2 {
		t.Fatalf("expected reclaim fence=2, got ok=%v id=%s fence=%d err=%v", ok, c2.ID, c2.FenceToken, err)
	}
	if _, err := e.Complete(ctx, j1.ID, c1.FenceToken, `{"stale":true}`, 10); !errors.Is(err, ErrStaleFenceToken) {
		t.Fatalf("stale fence=1 MUST be rejected, got err=%v", err)
	}

	// 4. Fail on final attempt (2/2) -> transitions cleanly to dead_letter (DLQ) -> ReplayDLQ restores!
	failed, err := e.Fail(ctx, j1.ID, c2.FenceToken, "upstream 503")
	if err != nil || failed.Status != "dead_letter" {
		t.Fatalf("expected dead_letter, got status=%s err=%v", failed.Status, err)
	}
	replayed, err := e.ReplayDLQ(ctx, j1.ID)
	if err != nil || replayed.Status != "queued" || replayed.Attempt != 0 {
		t.Fatalf("replay DLQ failed: %+v err=%v", replayed, err)
	}

	// Complete replayed L0 job + L3 batch job; verify L4_background stays yielded while Video Boost is active!
	c3, ok, _ := e.ClaimNext(ctx, "m4a", 30_000, nil)
	if !ok || c3.ID != j1.ID {
		t.Fatalf("expected replayed L0 job, got %+v", c3)
	}
	_, _ = e.Complete(ctx, c3.ID, c3.FenceToken, `{"ok":true}`, 42)
	cBatch, ok, _ := e.ClaimNext(ctx, "flash", 30_000, nil)
	if !ok || cBatch.Lane != LaneBatch {
		t.Fatalf("expected L3_batch, got ok=%v lane=%s", ok, cBatch.Lane)
	}
	_, _ = e.Complete(ctx, cBatch.ID, cBatch.FenceToken, `{"ok":true}`, 500)
	// Now only L4_background remains, but Video Boost is active -> MUST yield (ok=false)!
	if _, okBg, _ := e.ClaimNext(ctx, "flash", 30_000, nil); okBg {
		t.Fatal("L4_background MUST yield while Video Boost is active")
	}
	e.SetVideoBoost(false, 60, "done", "bwg-hy2", 180)
	cBg, okBg, _ := e.ClaimNext(ctx, "flash", 30_000, nil)
	if !okBg || cBg.Lane != LaneBackground {
		t.Fatalf("L4_background should resume after Video Boost off, got ok=%v", okBg)
	}
}

func TestWorkQueueConcurrentClaimZeroDoubleBookAndCircuitBreaker(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	e, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer e.Close()
	e.nowFn = func() time.Time { return now }
	ctx := context.Background()

	for i := 0; i < 20; i++ {
		_, _, err := e.Enqueue(ctx, EnqueueInput{Lane: LaneInteractive, App: "memfw", Kind: "rerank"})
		if err != nil {
			t.Fatalf("enqueue %d: %v", i, err)
		}
	}

	var mu sync.Mutex
	seen := make(map[string]int)
	var wg sync.WaitGroup
	for w := 0; w < 8; w++ {
		wg.Add(1)
		go func(wid int) {
			defer wg.Done()
			for {
				j, ok, err := e.ClaimNext(ctx, "worker", 30_000, nil)
				if err != nil || !ok {
					return
				}
				mu.Lock()
				seen[j.ID]++
				mu.Unlock()
			}
		}(w)
	}
	wg.Wait()
	if len(seen) != 20 {
		t.Fatalf("claimed %d unique jobs, want 20", len(seen))
	}
	for id, cnt := range seen {
		if cnt != 1 {
			t.Fatalf("job %s claimed %d times (double-book!)", id, cnt)
		}
	}

	// Circuit breaker (Sony gobreaker/v2): 3 failures -> OPEN -> routes to fallback -> after timeout HALF_OPEN -> success closes.
	e.cbTimeout = 40 * time.Millisecond
	e.cbMu.Lock()
	e.breakers["flash-rerank"] = e.newManagedBreaker("flash-rerank", "lexical-fallback", 3)
	e.cbMu.Unlock()

	for i := 0; i < 3; i++ {
		e.RecordBackendCall("flash-rerank", false, 50, "timeout")
	}
	sel, deg, st := e.ResolveBackend("flash-rerank")
	if !deg || sel != "lexical-fallback" || st != "open" {
		t.Fatalf("expected Sony gobreaker open fallback, got sel=%s deg=%v st=%s", sel, deg, st)
	}
	time.Sleep(55 * time.Millisecond)
	sel2, deg2, st2 := e.ResolveBackend("flash-rerank")
	if deg2 || sel2 != "flash-rerank" || st2 != "half_open" {
		t.Fatalf("expected Sony gobreaker half_open probe, got sel=%s deg=%v st=%s", sel2, deg2, st2)
	}
	e.RecordBackendCall("flash-rerank", true, 12, "")
	_, deg3, st3 := e.ResolveBackend("flash-rerank")
	if deg3 || st3 != "closed" {
		t.Fatalf("expected Sony gobreaker closed after recovery, got deg=%v st=%s", deg3, st3)
	}

	// Verify cenkalti/backoff/v4 jittered backoff stays within strict bounds [0.75*base, 1.25*cap].
	for att := 1; att <= 10; att++ {
		ms := ComputeBackoffMs(att, 2000, 60000)
		if ms < 1500 || ms > 75000 {
			t.Fatalf("backoff attempt=%d out of bounds: %dms", att, ms)
		}
	}
}
