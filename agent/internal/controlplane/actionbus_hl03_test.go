package controlplane

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestHL03PurgedExpiredQueuedJobUnblocksDispatchWaiter(t *testing.T) {
	var curMs atomic.Int64
	start := time.Unix(1_800_000_000, 0)
	curMs.Store(start.UnixMilli())

	bus := NewActionBus()
	bus.nowFn = func() time.Time { return time.UnixMilli(curMs.Load()) }
	bus.Heartbeat("m5", []string{"ops"})

	done := make(chan error, 1)
	go func() {
		_, err := bus.Dispatch(context.Background(), "machine.power", map[string]any{
			"host": "leo-01", "action": "linux-s5", "confirm": true,
		}, "test")
		done <- err
	}()

	// Wait until job is queued in bus.inflight
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		bus.mu.Lock()
		n := len(bus.queue)
		bus.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Advance wall clock past job deadline and trigger Poll purge BEFORE Dispatch's timer fires!
	curMs.Add(60_000)
	bus.mu.Lock()
	bus.purgeExpiredQueueLocked(curMs.Load())
	bus.mu.Unlock()

	select {
	case err := <-done:
		if !errors.Is(err, ErrActionTimedOut) {
			t.Fatalf("expected ErrActionTimedOut after purge, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("HL-03 violated: Dispatch hung permanently after purgeExpiredQueueLocked")
	}
}
