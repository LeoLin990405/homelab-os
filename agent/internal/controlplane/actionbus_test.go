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

func TestMachineNativeValidationAndGuardrails(t *testing.T) {
	bus := NewActionBus()

	// Verify all 4 native actions exist with expected tier/scope/capability
	for _, want := range []struct {
		name string
		tier string
		cap  string
	}{
		{"machine.service_logs", "L0", "ops"},
		{"machine.service_control", "L1", "ops"},
		{"machine.os_inspect", "L0", "ops"},
		{"machine.power", "L2", "ops"},
	} {
		spec, ok := bus.Spec(want.name)
		if !ok {
			t.Fatalf("missing spec %s", want.name)
		}
		if spec.Tier != want.tier || spec.Capability != want.cap {
			t.Fatalf("spec %s = (%s, %s), want (%s, %s)", want.name, spec.Tier, spec.Capability, want.tier, want.cap)
		}
	}

	// Reject invalid inputs, m2 host, critical service stop, com.apple.* control, and unconfirmed L2 power
	rejectCases := []struct {
		name   string
		action string
		args   map[string]any
	}{
		{"logs m2 blocked", "machine.service_logs", map[string]any{"host": "m2", "service": "ollama"}},
		{"logs bad service traversal", "machine.service_logs", map[string]any{"host": "leo-01", "service": "../etc/passwd"}},
		{"logs bad service shell", "machine.service_logs", map[string]any{"host": "leo-01", "service": "nginx;rm -rf /"}},
		{"logs lines too high", "machine.service_logs", map[string]any{"host": "leo-01", "service": "nginx", "lines": 500}},
		{"logs lines zero", "machine.service_logs", map[string]any{"host": "leo-01", "service": "nginx", "lines": 0}},
		{"control m2 blocked", "machine.service_control", map[string]any{"host": "m2", "service": "ollama", "action": "restart"}},
		{"control bad action", "machine.service_control", map[string]any{"host": "leo-01", "service": "nginx", "action": "kill"}},
		{"control stop sshd", "machine.service_control", map[string]any{"host": "leo-01", "service": "sshd", "action": "stop"}},
		{"control stop ssh.service", "machine.service_control", map[string]any{"host": "leo-01", "service": "ssh.service", "action": "stop"}},
		{"control stop tailscaled", "machine.service_control", map[string]any{"host": "leo-01", "service": "tailscaled", "action": "stop"}},
		{"control stop tailscale.ipn", "machine.service_control", map[string]any{"host": "n305", "service": "tailscale.ipn", "action": "stop"}},
		{"control stop dropbear", "machine.service_control", map[string]any{"host": "r4s", "service": "dropbear", "action": "stop"}},
		{"control stop dnsmasq", "machine.service_control", map[string]any{"host": "r4s", "service": "dnsmasq", "action": "stop"}},
		{"control stop network", "machine.service_control", map[string]any{"host": "r4s", "service": "network", "action": "stop"}},
		{"control stop winmgmt", "machine.service_control", map[string]any{"host": "n305", "service": "Winmgmt", "action": "stop"}},
		{"control stop rpcss", "machine.service_control", map[string]any{"host": "n305", "service": "RpcSs", "action": "stop"}},
		{"control stop systemd-*", "machine.service_control", map[string]any{"host": "leo-01", "service": "systemd-journald", "action": "stop"}},
		{"control stop com.apple.*", "machine.service_control", map[string]any{"host": "m4a", "service": "com.apple.Finder", "action": "stop"}},
		{"control restart com.apple.*", "machine.service_control", map[string]any{"host": "m4a", "service": "com.apple.WindowServer", "action": "restart"}},
		{"inspect m2 blocked", "machine.os_inspect", map[string]any{"host": "m2", "kind": "info"}},
		{"inspect invalid kind", "machine.os_inspect", map[string]any{"host": "m4a", "kind": "secrets"}},
		{"power m2 blocked", "machine.power", map[string]any{"host": "m2", "action": "reboot", "confirm": true}},
		{"power missing confirm", "machine.power", map[string]any{"host": "leo-01", "action": "reboot"}},
		{"power confirm false", "machine.power", map[string]any{"host": "leo-01", "action": "reboot", "confirm": false}},
		{"power wrong action", "machine.power", map[string]any{"host": "leo-01", "action": "halt", "confirm": true}},
	}
	for _, tc := range rejectCases {
		if _, err := bus.Dispatch(context.Background(), tc.action, tc.args, "tester"); !errors.Is(err, ErrInvalidArguments) {
			t.Fatalf("%s: expected ErrInvalidArguments, got %v", tc.name, err)
		}
	}

	// Valid arguments pass validation and hit ErrNoOnlineSpoke when no spoke is registered
	allowCases := []struct {
		action string
		args   map[string]any
	}{
		{"machine.service_logs", map[string]any{"host": "leo-01", "service": "k3s", "lines": 50}},
		{"machine.service_control", map[string]any{"host": "leo-01", "service": "nginx", "action": "restart"}},
		{"machine.service_control", map[string]any{"host": "leo-01", "service": "nginx", "action": "stop"}},
		{"machine.os_inspect", map[string]any{"host": "r4s", "kind": "uci"}},
		{"machine.power", map[string]any{"host": "leo-01", "action": "reboot", "confirm": true}},
	}
	for _, tc := range allowCases {
		if _, err := bus.Dispatch(context.Background(), tc.action, tc.args, "tester"); !errors.Is(err, ErrNoOnlineSpoke) {
			t.Fatalf("expected valid %s(%v) to reach ErrNoOnlineSpoke, got %v", tc.action, tc.args, err)
		}
	}

	// Target summarization includes host/service, host/kind, host/action
	if got := summarizeActionTarget(map[string]any{"host": "leo-01", "service": "k3s"}); got != "leo-01/k3s" {
		t.Fatalf("summarizeActionTarget service = %q, want leo-01/k3s", got)
	}
	if got := summarizeActionTarget(map[string]any{"host": "m4a", "kind": "pmset"}); got != "m4a/pmset" {
		t.Fatalf("summarizeActionTarget kind = %q, want m4a/pmset", got)
	}
	if got := summarizeActionTarget(map[string]any{"host": "n305", "action": "reboot", "confirm": true}); got != "n305/reboot" {
		t.Fatalf("summarizeActionTarget action = %q, want n305/reboot", got)
	}
}
