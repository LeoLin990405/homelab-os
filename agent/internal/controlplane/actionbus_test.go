package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestActionBusRoundtripAndGuardrails(t *testing.T) {
	bus := NewActionBus()

	// Guardrails must reject before even checking online spokes
	for _, tc := range []struct {
		action string
		args   map[string]any
	}{
		{"thermal.status", map[string]any{"host": "m2"}},
		{"ops.tri_layer_status", map[string]any{"only": "m5,m2"}},
		{"ops.ego_check", map[string]any{"node": "m2"}},
		{"compute.k3s_rollout_restart", map[string]any{"namespace": "kube-system", "deployment": "coredns"}},
		{"nas.docker_action", map[string]any{"profile": "ha500", "container": "x", "action": "rm"}},
		{"nas.files", map[string]any{"profile": "ha500", "path": "/vol1/../../etc/passwd"}},
	} {
		if _, err := bus.Dispatch(context.Background(), tc.action, tc.args, "tester"); !errors.Is(err, ErrInvalidArguments) {
			t.Fatalf("expected ErrInvalidArguments for %s(%v), got %v", tc.action, tc.args, err)
		}
	}

	// Fast-fail when no spoke online
	if _, err := bus.Dispatch(context.Background(), "compute.k3s_overview", nil, "tester"); !errors.Is(err, ErrNoOnlineSpoke) {
		t.Fatalf("expected ErrNoOnlineSpoke, got %v", err)
	}

	// Register spoke & execute roundtrip
	bus.Heartbeat("m5-spoke", []string{"fnos", "k3s", "thermal", "ops"})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	done := make(chan ActionRecord, 1)
	errCh := make(chan error, 1)
	go func() {
		rec, err := bus.Dispatch(ctx, "compute.k3s_pod_logs", map[string]any{
			"namespace": "velero",
			"pod":       "sample-pod",
			"tailLines": 20,
		}, "admin")
		if err != nil {
			errCh <- err
			return
		}
		done <- rec
	}()

	job := bus.Poll(ctx, "m5-spoke", []string{"k3s"}, 2*time.Second)
	if job == nil || job.Action != "compute.k3s_pod_logs" {
		t.Fatalf("expected claimed job, got %+v", job)
	}
	// Wrong spoke rejected
	if err := bus.Complete(job.ID, "other-spoke", true, json.RawMessage(`{}`), ""); !errors.Is(err, ErrSpokeMismatch) {
		t.Fatalf("expected ErrSpokeMismatch, got %v", err)
	}
	if err := bus.Complete(job.ID, "m5-spoke", true, json.RawMessage(`{"logs":"ok line"}`), ""); err != nil {
		t.Fatalf("complete failed: %v", err)
	}

	select {
	case err := <-errCh:
		t.Fatalf("dispatch failed: %v", err)
	case rec := <-done:
		if rec.Status != "ok" || rec.SpokeID != "m5-spoke" || string(rec.Result) != `{"logs":"ok line"}` {
			t.Fatalf("unexpected record: %+v", rec)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for dispatch")
	}

	hist := bus.RecentActions(10)
	if len(hist) != 1 || hist[0].Action != "compute.k3s_pod_logs" {
		t.Fatalf("unexpected history: %+v", hist)
	}
}

func TestActionBusPriorityAndFailover(t *testing.T) {
	bus := NewActionBus()
	bus.HeartbeatWithPriority("m4a", []string{"fnos", "k3s", "thermal", "ops"}, 10)
	bus.HeartbeatWithPriority("m5", []string{"fnos", "k3s", "thermal", "ops"}, 20)

	spokes := bus.Spokes()
	if len(spokes) != 2 || spokes[0].ID != "m4a" || spokes[1].ID != "m5" {
		t.Fatalf("expected spokes ordered by priority [m4a, m5], got %+v", spokes)
	}

	// Host-targeted thermal action prefers matching spoke (m5)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan ActionRecord, 1)
	go func() {
		rec, err := bus.Dispatch(ctx, "thermal.status", map[string]any{"host": "m5"}, "admin")
		if err == nil {
			done <- rec
		}
	}()
	// m4a polls briefly first; should NOT steal m5's job during grace window
	if j := bus.PollWithPriority(ctx, "m4a", []string{"thermal"}, 10, 120*time.Millisecond); j != nil {
		t.Fatalf("m4a should not steal m5-preferred job during grace window, got %+v", j)
	}
	j5 := bus.PollWithPriority(ctx, "m5", []string{"thermal"}, 20, 1*time.Second)
	if j5 == nil {
		t.Fatal("expected m5 to claim m5-preferred job")
	}
	if err := bus.Complete(j5.ID, "m5", true, json.RawMessage(`{"ok":true}`), ""); err != nil {
		t.Fatalf("complete failed: %v", err)
	}
	rec := <-done
	if rec.SpokeID != "m5" {
		t.Fatalf("expected spokeId=m5, got %s", rec.SpokeID)
	}
}
