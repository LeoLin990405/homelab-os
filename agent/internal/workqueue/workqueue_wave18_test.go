package workqueue

import (
	"context"
	"testing"
	"time"
)

func TestHL07HighPriorityRunningCapsL3WithoutVideoBoost(t *testing.T) {
	eng, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	ctx := context.Background()

	// Enqueue & claim 1 L0_realtime job (videoBoost is FALSE)
	if _, _, err := eng.Enqueue(ctx, EnqueueInput{Lane: LaneRealtime, App: "blurt", Kind: "asr"}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := eng.ClaimNext(ctx, "m4a", 30000, []string{LaneRealtime}); err != nil || !ok {
		t.Fatalf("claim L0 failed: ok=%v err=%v", ok, err)
	}

	// Enqueue 2 L3_batch jobs; only the first may be claimed while L0 is running!
	for i := 0; i < 2; i++ {
		if _, _, err := eng.Enqueue(ctx, EnqueueInput{Lane: LaneBatch, App: "ci", Kind: "build"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, err := eng.ClaimNext(ctx, "flash", 30000, []string{LaneBatch}); err != nil || !ok {
		t.Fatalf("first L3 claim should succeed: ok=%v err=%v", ok, err)
	}
	if j2, ok, err := eng.ClaimNext(ctx, "nucbox", 30000, []string{LaneBatch}); err != nil || ok {
		t.Fatalf("HL-07 violated: second L3 claimed while L0 active: ok=%v job=%+v err=%v", ok, j2, err)
	}
}

func TestHL08ReapExpiredPropagatesSQLiteFailure(t *testing.T) {
	eng, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	now := time.Unix(1_800_000_000, 0)
	eng.nowFn = func() time.Time { return now }
	ctx := context.Background()

	if _, _, err := eng.Enqueue(ctx, EnqueueInput{Lane: LaneInteractive, App: "test", Kind: "k", MaxAttempts: 1}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := eng.ClaimNext(ctx, "w1", 5000, nil); err != nil || !ok {
		t.Fatalf("claim failed: ok=%v err=%v", ok, err)
	}

	// Install SQLite trigger that aborts UPDATE on jobs to inject failure
	if _, err := eng.db.ExecContext(ctx, `CREATE TRIGGER block_reap_upd BEFORE UPDATE ON jobs BEGIN SELECT RAISE(ABORT, 'injected update error'); END;`); err != nil {
		t.Fatal(err)
	}
	now = now.Add(6 * time.Second)
	n, err := eng.ReapExpiredLeases(ctx)
	if err == nil {
		t.Fatalf("HL-08 violated: ReapExpiredLeases returned err=nil (n=%d) on injected UPDATE failure", n)
	}
	if n != 0 {
		t.Fatalf("HL-08 violated: expected 0 committed reaps on failure, got %d", n)
	}
}

func TestWQ1IdempotentReplayReturnsCurrentLiveStateAndL4PauseRequested(t *testing.T) {
	eng, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	ctx := context.Background()

	j1, dup1, err := eng.Enqueue(ctx, EnqueueInput{IdempotencyKey: "k-live", Lane: LaneInteractive, App: "a", Kind: "k"})
	if err != nil || dup1 {
		t.Fatalf("initial enqueue failed: dup=%v err=%v", dup1, err)
	}
	claimed, ok, err := eng.ClaimNext(ctx, "w1", 30000, nil)
	if err != nil || !ok {
		t.Fatalf("claim failed: ok=%v err=%v", ok, err)
	}
	if _, err := eng.Complete(ctx, claimed.ID, claimed.FenceToken, `{"done":true}`, 10); err != nil {
		t.Fatal(err)
	}
	// Duplicate Enqueue in same process must return current live status "completed" (not stale cached "queued")!
	j2, dup2, err := eng.Enqueue(ctx, EnqueueInput{IdempotencyKey: "k-live", Lane: LaneInteractive, App: "a", Kind: "k"})
	if err != nil || !dup2 || j2.ID != j1.ID || j2.Status != "completed" {
		t.Fatalf("WQ1 contract violated: got dup=%v id=%s status=%s", dup2, j2.ID, j2.Status)
	}

	st := eng.SetVideoBoost(true, 300, "test", "bwg-hy2", 120)
	if !st.Active || !st.PauseRequested {
		t.Fatalf("L4 soft-pause contract violated: expected Active && PauseRequested, got %+v", st)
	}
}
