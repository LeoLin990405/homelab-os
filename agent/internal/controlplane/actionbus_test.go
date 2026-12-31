package controlplane

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestActionBusRoundtripAndGuardrails(t *testing.T) {
	SetPolicy([]string{"isolated-host"}, []string{"mac-1", "win-1"})
	t.Cleanup(func() { SetPolicy(nil, nil) })

	bus := NewActionBus()

	// Guardrails must reject before even checking online spokes
	for _, tc := range []struct {
		action string
		args   map[string]any
	}{
		{"thermal.status", map[string]any{"host": "isolated-host"}},
		{"ops.tri_layer_status", map[string]any{"only": "mac-1,isolated-host"}},
		{"ops.ego_check", map[string]any{"node": "isolated-host"}},
		{"ops.ego_check", map[string]any{"node": "router-1"}},
		{"compute.k3s_rollout_restart", map[string]any{"namespace": "kube-system", "deployment": "coredns"}},
		{"nas.docker_action", map[string]any{"profile": "nas-1", "container": "x", "action": "rm"}},
		{"nas.files", map[string]any{"profile": "nas-1", "path": "/vol1/../../etc/passwd"}},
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
	bus.Heartbeat("mac-1-spoke", []string{"fnos", "k3s", "thermal", "ops"})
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

	job := bus.Poll(ctx, "mac-1-spoke", []string{"k3s"}, 2*time.Second)
	if job == nil || job.Action != "compute.k3s_pod_logs" {
		t.Fatalf("expected claimed job, got %+v", job)
	}
	// Wrong spoke rejected
	if err := bus.Complete(job.ID, "other-spoke", true, json.RawMessage(`{}`), ""); !errors.Is(err, ErrSpokeMismatch) {
		t.Fatalf("expected ErrSpokeMismatch, got %v", err)
	}
	if err := bus.Complete(job.ID, "mac-1-spoke", true, json.RawMessage(`{"logs":"ok line"}`), ""); err != nil {
		t.Fatalf("complete failed: %v", err)
	}

	select {
	case err := <-errCh:
		t.Fatalf("dispatch failed: %v", err)
	case rec := <-done:
		if rec.Status != "ok" || rec.SpokeID != "mac-1-spoke" || string(rec.Result) != `{"logs":"ok line"}` {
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
	SetPolicy(nil, nil)
	bus := NewActionBus()
	bus.HeartbeatWithPriority("mac-2", []string{"fnos", "k3s", "thermal", "ops"}, 10)
	bus.HeartbeatWithPriority("mac-1", []string{"fnos", "k3s", "thermal", "ops"}, 20)

	spokes := bus.Spokes()
	if len(spokes) != 2 || spokes[0].ID != "mac-2" || spokes[1].ID != "mac-1" {
		t.Fatalf("expected spokes ordered by priority [mac-2, mac-1], got %+v", spokes)
	}

	// Host-targeted thermal action prefers matching spoke (mac-1)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan ActionRecord, 1)
	go func() {
		rec, err := bus.Dispatch(ctx, "thermal.status", map[string]any{"host": "mac-1"}, "admin")
		if err == nil {
			done <- rec
		}
	}()
	// mac-2 polls briefly first; should NOT steal mac-1's job during grace window
	if j := bus.PollWithPriority(ctx, "mac-2", []string{"thermal"}, 10, 120*time.Millisecond); j != nil {
		t.Fatalf("mac-2 should not steal mac-1-preferred job during grace window, got %+v", j)
	}
	j1 := bus.PollWithPriority(ctx, "mac-1", []string{"thermal"}, 20, 1*time.Second)
	if j1 == nil {
		t.Fatal("expected mac-1 to claim mac-1-preferred job")
	}
	if err := bus.Complete(j1.ID, "mac-1", true, json.RawMessage(`{"ok":true}`), ""); err != nil {
		t.Fatalf("complete failed: %v", err)
	}
	rec := <-done
	if rec.SpokeID != "mac-1" {
		t.Fatalf("expected spokeId=mac-1, got %s", rec.SpokeID)
	}
}

func TestMachineNativeValidationAndGuardrails(t *testing.T) {
	SetPolicy([]string{"isolated-host"}, nil)
	t.Cleanup(func() { SetPolicy(nil, nil) })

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

	// Reject invalid inputs, blocked host, critical service stop, com.apple.* control, and unconfirmed L2 power
	rejectCases := []struct {
		name   string
		action string
		args   map[string]any
	}{
		{"logs blocked host", "machine.service_logs", map[string]any{"host": "isolated-host", "service": "ollama"}},
		{"logs bad service traversal", "machine.service_logs", map[string]any{"host": "k3s-1", "service": "../etc/passwd"}},
		{"logs bad service shell", "machine.service_logs", map[string]any{"host": "k3s-1", "service": "nginx;rm -rf /"}},
		{"logs lines too high", "machine.service_logs", map[string]any{"host": "k3s-1", "service": "nginx", "lines": 500}},
		{"logs lines zero", "machine.service_logs", map[string]any{"host": "k3s-1", "service": "nginx", "lines": 0}},
		{"control blocked host", "machine.service_control", map[string]any{"host": "isolated-host", "service": "ollama", "action": "restart"}},
		{"control bad action", "machine.service_control", map[string]any{"host": "k3s-1", "service": "nginx", "action": "kill"}},
		{"control stop sshd", "machine.service_control", map[string]any{"host": "k3s-1", "service": "sshd", "action": "stop"}},
		{"control stop ssh.service", "machine.service_control", map[string]any{"host": "k3s-1", "service": "ssh.service", "action": "stop"}},
		{"control stop tailscaled", "machine.service_control", map[string]any{"host": "k3s-1", "service": "tailscaled", "action": "stop"}},
		{"control stop tailscale.ipn", "machine.service_control", map[string]any{"host": "win-1", "service": "tailscale.ipn", "action": "stop"}},
		{"control stop dropbear", "machine.service_control", map[string]any{"host": "router-1", "service": "dropbear", "action": "stop"}},
		{"control stop dnsmasq", "machine.service_control", map[string]any{"host": "router-1", "service": "dnsmasq", "action": "stop"}},
		{"control stop network", "machine.service_control", map[string]any{"host": "router-1", "service": "network", "action": "stop"}},
		{"control stop winmgmt", "machine.service_control", map[string]any{"host": "win-1", "service": "Winmgmt", "action": "stop"}},
		{"control stop rpcss", "machine.service_control", map[string]any{"host": "win-1", "service": "RpcSs", "action": "stop"}},
		{"control stop systemd-*", "machine.service_control", map[string]any{"host": "k3s-1", "service": "systemd-journald", "action": "stop"}},
		{"control stop com.apple.*", "machine.service_control", map[string]any{"host": "mac-1", "service": "com.apple.Finder", "action": "stop"}},
		{"control restart com.apple.*", "machine.service_control", map[string]any{"host": "mac-1", "service": "com.apple.WindowServer", "action": "restart"}},
		{"inspect blocked host", "machine.os_inspect", map[string]any{"host": "isolated-host", "kind": "info"}},
		{"inspect invalid kind", "machine.os_inspect", map[string]any{"host": "mac-1", "kind": "secrets"}},
		{"power blocked host", "machine.power", map[string]any{"host": "isolated-host", "action": "reboot", "confirm": true}},
		{"power missing confirm", "machine.power", map[string]any{"host": "k3s-1", "action": "reboot"}},
		{"power confirm false", "machine.power", map[string]any{"host": "k3s-1", "action": "reboot", "confirm": false}},
		{"power wrong action", "machine.power", map[string]any{"host": "k3s-1", "action": "halt", "confirm": true}},
	}
	for _, tc := range rejectCases {
		if _, err := bus.Dispatch(context.Background(), tc.action, tc.args, "tester"); !errors.Is(err, ErrInvalidArguments) {
			t.Fatalf("%s: expected ErrInvalidArguments, got %v", tc.name, err)
		}
	}

	// Valid arguments (including ego_check when allowedEgoNodes is empty) reach ErrNoOnlineSpoke
	allowCases := []struct {
		action string
		args   map[string]any
	}{
		{"ops.ego_check", map[string]any{"node": "any-host"}},
		{"machine.service_logs", map[string]any{"host": "k3s-1", "service": "k3s", "lines": 50}},
		{"machine.service_control", map[string]any{"host": "k3s-1", "service": "nginx", "action": "restart"}},
		{"machine.service_control", map[string]any{"host": "k3s-1", "service": "nginx", "action": "stop"}},
		{"machine.os_inspect", map[string]any{"host": "router-1", "kind": "uci"}},
		{"machine.power", map[string]any{"host": "k3s-1", "action": "reboot", "confirm": true}},
	}
	for _, tc := range allowCases {
		if _, err := bus.Dispatch(context.Background(), tc.action, tc.args, "tester"); !errors.Is(err, ErrNoOnlineSpoke) {
			t.Fatalf("expected valid %s(%v) to reach ErrNoOnlineSpoke, got %v", tc.action, tc.args, err)
		}
	}

	// Target summarization includes host/service, host/kind, host/action
	if got := summarizeActionTarget(map[string]any{"host": "k3s-1", "service": "k3s"}); got != "k3s-1/k3s" {
		t.Fatalf("summarizeActionTarget service = %q, want k3s-1/k3s", got)
	}
	if got := summarizeActionTarget(map[string]any{"host": "mac-1", "kind": "pmset"}); got != "mac-1/pmset" {
		t.Fatalf("summarizeActionTarget kind = %q, want mac-1/pmset", got)
	}
	if got := summarizeActionTarget(map[string]any{"host": "win-1", "action": "reboot", "confirm": true}); got != "win-1/reboot" {
		t.Fatalf("summarizeActionTarget action = %q, want win-1/reboot", got)
	}

	// v3.1 resource governance actions
	for _, want := range []struct {
		name string
		tier string
	}{
		{"machine.memory_inspect", "L0"},
		{"machine.storage_inspect", "L0"},
		{"machine.ollama_unload", "L1"},
		{"machine.cache_clean", "L1"},
		{"machine.process_kill", "L2"},
	} {
		spec, ok := bus.Spec(want.name)
		if !ok || spec.Tier != want.tier {
			t.Fatalf("spec %s = (%v, %s), want tier %s", want.name, ok, spec.Tier, want.tier)
		}
	}
	for _, tc := range []struct {
		action string
		args   map[string]any
	}{
		{"machine.memory_inspect", map[string]any{"host": "isolated-host"}},
		{"machine.storage_inspect", map[string]any{"host": "isolated-host"}},
		{"machine.ollama_unload", map[string]any{"host": "k3s-1", "model": "-bad"}},
		{"machine.cache_clean", map[string]any{"host": "k3s-1", "target": "/tmp/arbitrary"}},
		{"machine.cache_clean", map[string]any{"host": "k3s-1", "target": "openwrt_tmp"}},
		{"machine.process_kill", map[string]any{"host": "k3s-1", "pid": 1, "confirm": true}},
		{"machine.process_kill", map[string]any{"host": "k3s-1", "pid": 500, "confirm": false}},
	} {
		if _, err := bus.Dispatch(context.Background(), tc.action, tc.args, "tester"); !errors.Is(err, ErrInvalidArguments) {
			t.Fatalf("expected ErrInvalidArguments for %s(%v), got %v", tc.action, tc.args, err)
		}
	}
	if !IsCriticalProcessName("sshd") || !IsCriticalProcessName("/usr/sbin/tailscaled") || !IsCriticalProcessName("CSRSS.EXE") || IsCriticalProcessName("python3") {
		t.Fatal("unexpected IsCriticalProcessName result")
	}
	if got := summarizeActionTarget(map[string]any{"host": "k3s-1", "pid": 4242, "confirm": true}); got != "k3s-1/pid:4242" {
		t.Fatalf("summarizeActionTarget pid = %q, want k3s-1/pid:4242", got)
	}
}

func TestWorkspaceActionsValidation(t *testing.T) {
	SetPolicy([]string{"isolated-host"}, nil)
	defer SetPolicy(nil, nil)

	specs := DefaultSpecs()
	for _, name := range []string{"router.overview", "router.service_restart", "terminal.exec", "desktop.launch", "desktop.screenshot"} {
		if _, ok := specs[name]; !ok {
			t.Fatalf("missing action spec %q", name)
		}
	}

	if err := specs["router.overview"].validate(map[string]any{"host": "router-1"}); err != nil {
		t.Fatalf("router.overview valid host failed: %v", err)
	}
	if err := specs["router.overview"].validate(map[string]any{"host": "isolated-host"}); err == nil {
		t.Fatal("router.overview should reject blocked host")
	}

	if err := specs["router.service_restart"].validate(map[string]any{"host": "router-1", "service": "dnsmasq"}); err != nil {
		t.Fatalf("router.service_restart valid args failed: %v", err)
	}
	if err := specs["router.service_restart"].validate(map[string]any{"host": "router-1", "service": "../bad"}); err == nil {
		t.Fatal("router.service_restart should reject path traversal")
	}

	if err := specs["terminal.exec"].validate(map[string]any{"host": "k3s-1", "cmd": "uptime", "cwd": "/tmp"}); err != nil {
		t.Fatalf("terminal.exec valid args failed: %v", err)
	}
	if err := specs["terminal.exec"].validate(map[string]any{"host": "k3s-1", "cmd": "a\nb"}); err == nil {
		t.Fatal("terminal.exec should reject multiline cmd")
	}
	if err := specs["terminal.exec"].validate(map[string]any{"host": "k3s-1", "cmd": "ls", "cwd": "/tmp/../../etc"}); err == nil {
		t.Fatal("terminal.exec should reject traversal cwd")
	}

	if err := specs["desktop.launch"].validate(map[string]any{"host": "win-1", "crossdeskId": "123 456 789"}); err != nil {
		t.Fatalf("desktop.launch valid args failed: %v", err)
	}
	if err := specs["desktop.launch"].validate(map[string]any{"host": "win-1", "crossdeskId": "bad;id"}); err == nil {
		t.Fatal("desktop.launch should reject unsafe crossdeskId")
	}
	if err := specs["desktop.screenshot"].validate(map[string]any{"host": "mac-1"}); err != nil {
		t.Fatalf("desktop.screenshot valid args failed: %v", err)
	}

	// machine.upgrade validation
	upgSpec, ok := specs["machine.upgrade"]
	if !ok || upgSpec.Tier != "L1" || upgSpec.TimeoutSec != 300 {
		t.Fatalf("unexpected machine.upgrade spec: ok=%v spec=%+v", ok, upgSpec)
	}
	if err := upgSpec.validate(map[string]any{"host": "k3s-1", "confirm": false}); err != nil {
		t.Fatalf("machine.upgrade valid host failed: %v", err)
	}
	if err := upgSpec.validate(map[string]any{"host": "isolated-host"}); err == nil {
		t.Fatal("machine.upgrade should reject blocked host")
	}
	if err := upgSpec.validate(map[string]any{"host": "q2c"}); err == nil {
		t.Fatal("machine.upgrade should reject readonly q2c host")
	}
	if err := upgSpec.validate(map[string]any{"host": "k3s-1", "confirm": "yes"}); err == nil {
		t.Fatal("machine.upgrade should reject non-bool confirm")
	}
}

func TestActionBusRejectsUnclaimedCompleteAndEmptySpokePoll(t *testing.T) {
	SetPolicy(nil, nil)
	bus := NewActionBus()
	bus.Heartbeat("mac-1", []string{"k3s"})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	// Dispatch a job; before any spoke polls, inspect its queued ID via internal state.
	doneCh := make(chan ActionRecord, 1)
	errCh := make(chan error, 1)
	go func() {
		rec, err := bus.Dispatch(ctx, "compute.k3s_overview", nil, "admin")
		if err != nil {
			errCh <- err
			return
		}
		doneCh <- rec
	}()

	// Wait until job is queued
	var queuedID string
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		bus.mu.Lock()
		if len(bus.queue) == 1 {
			queuedID = bus.queue[0].ID
		}
		bus.mu.Unlock()
		if queuedID != "" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if queuedID == "" {
		t.Fatal("job was not queued")
	}

	// Regression for Quint v1 counterexample: empty spokeID MUST NOT complete unclaimed job!
	if err := bus.Complete(queuedID, "", true, json.RawMessage(`{"fake":true}`), ""); !errors.Is(err, ErrSpokeMismatch) {
		t.Fatalf("expected ErrSpokeMismatch on empty-spoke Complete of unclaimed job, got %v", err)
	}
	if err := bus.Complete(queuedID, "mac-1", true, json.RawMessage(`{"fake":true}`), ""); !errors.Is(err, ErrSpokeMismatch) {
		t.Fatalf("expected ErrSpokeMismatch on Complete of unclaimed job, got %v", err)
	}

	// Empty / whitespace spokeID MUST NOT claim a job via Poll!
	if j := bus.Poll(ctx, "   ", []string{"k3s"}, 50*time.Millisecond); j != nil {
		t.Fatalf("empty spokeID must not claim job, got %+v", j)
	}

	// Real spoke claims with mixed-case caps & padded spokeID, and completes cleanly!
	job := bus.Poll(ctx, " mac-1 ", []string{"K3S"}, time.Second)
	if job == nil || job.ID != queuedID {
		t.Fatalf("expected real spoke to claim %s, got %+v", queuedID, job)
	}
	if err := bus.Complete(job.ID, "MAC-1", true, json.RawMessage(`{"real":true}`), ""); err != nil {
		t.Fatalf("expected case-normalized Complete to succeed, got %v", err)
	}
	select {
	case err := <-errCh:
		t.Fatalf("dispatch failed: %v", err)
	case rec := <-doneCh:
		if rec.Status != "ok" || rec.SpokeID != "mac-1" {
			t.Fatalf("unexpected record: %+v", rec)
		}
	case <-ctx.Done():
		t.Fatal("dispatch timed out")
	}
}

func TestActionBusPurgesExpiredQueueAndAtomicCancelAgreement(t *testing.T) {
	SetPolicy(nil, nil)
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	bus := NewActionBus()
	bus.nowFn = func() time.Time { return now }
	bus.Heartbeat("Mac-1", []string{"k3s"})

	// Stale uppercase entry replaced deterministically by fresh lowercase heartbeat (no duplicate spokes!)
	now = now.Add(80 * time.Second)
	bus.Heartbeat("mac-1", []string{"k3s"})
	if sp := bus.Spokes(); len(sp) != 1 || !sp[0].Online {
		t.Fatalf("expected single online canonical spoke, got %+v", sp)
	}

	// Fill queue with 64 expired jobs; Dispatch MUST purge expired entries instead of returning ErrQueueFull!
	bus.mu.Lock()
	for i := 0; i < maxQueuedJobs; i++ {
		j := &ActionJob{
			ID:        newJobID(),
			Action:    "compute.k3s_overview",
			Deadline:  now.Add(-time.Second).UnixMilli(),
			capability: "k3s",
			doneCh:    make(chan struct{}),
		}
		bus.queue = append(bus.queue, j)
		bus.inflight[j.ID] = j
	}
	bus.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	doneCh := make(chan error, 1)
	go func() {
		_, err := bus.Dispatch(ctx, "compute.k3s_overview", nil, "admin")
		doneCh <- err
	}()
	job := bus.Poll(ctx, "mac-1", []string{"k3s"}, time.Second)
	if job == nil {
		t.Fatal("expected new job after expired queue purge")
	}
	if err := bus.Complete(job.ID, "mac-1", true, json.RawMessage(`{"ok":true}`), ""); err != nil {
		t.Fatalf("complete failed: %v", err)
	}
	if err := <-doneCh; err != nil {
		t.Fatalf("dispatch failed after expired purge: %v", err)
	}

	// Atomic cancelJob agreement: after Complete() wins, cancelJob MUST return false (no timeout split-brain).
	bus.mu.Lock()
	j2 := &ActionJob{ID: "act_atomic", claimedBy: "mac-1", doneCh: make(chan struct{})}
	bus.inflight[j2.ID] = j2
	bus.mu.Unlock()
	if err := bus.Complete(j2.ID, "mac-1", true, json.RawMessage(`{}`), ""); err != nil {
		t.Fatalf("complete j2: %v", err)
	}
	if bus.cancelJob(j2.ID) {
		t.Fatal("cancelJob returned true after Complete already won")
	}
}
