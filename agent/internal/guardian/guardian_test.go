package guardian

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/safeops"
)

func setupGuardianTestEnv(t *testing.T) (dir string, clock *time.Duration) {
	t.Helper()
	dir = t.TempDir()
	now := 100 * time.Second
	clock = &now

	origRuntime := runtimeDir
	origBudget := budgetDir
	origOOM := oomScorePath
	origSock := restoreSock
	origUptime := uptimeFn
	origCheck := probeCheckFn
	origExec := serviceExecFn

	runtimeDir = filepath.Join(dir, "runtime")
	budgetDir = filepath.Join(dir, "cgroup")
	oomScorePath = filepath.Join(dir, "oom_score_adj")
	restoreSock = filepath.Join(dir, "restored.sock")
	uptimeFn = func() time.Duration { return *clock }

	if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		runtimeDir = origRuntime
		budgetDir = origBudget
		oomScorePath = origOOM
		restoreSock = origSock
		uptimeFn = origUptime
		probeCheckFn = origCheck
		serviceExecFn = origExec
	})
	return dir, clock
}

func TestEnterWritesBudgetAndOOM(t *testing.T) {
	dir, _ := setupGuardianTestEnv(t)
	if err := enter(); err != nil {
		t.Fatalf("enter failed: %v", err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "cgroup", "memory.max")); err != nil || string(b) != "33554432" {
		t.Fatalf("unexpected memory.max: %q (%v)", string(b), err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "oom_score_adj")); err != nil || string(b) != "-900" {
		t.Fatalf("unexpected oom_score_adj: %q (%v)", string(b), err)
	}
}

func TestMarkersAliveVerifiedAndPulse(t *testing.T) {
	_, clock := setupGuardianTestEnv(t)

	if Alive() || Verified("tx1") {
		t.Fatal("markers should be false before writing")
	}
	if err := Pulse(); err != nil {
		t.Fatalf("Pulse: %v", err)
	}
	if !fresh("publisher", "ok", 50*time.Second) {
		t.Fatal("publisher marker should be fresh")
	}
	if err := mark("alive", "ok"); err != nil {
		t.Fatal(err)
	}
	if err := mark("checked", "tx-abc"); err != nil {
		t.Fatal(err)
	}
	if !Alive() || !Verified("tx-abc") || Verified("tx-other") {
		t.Fatal("expected alive and matching tx-abc to be verified")
	}

	// Advance beyond Alive (4s) but within Verified (8s).
	*clock += 5 * time.Second
	if Alive() {
		t.Fatal("Alive should expire after 5s")
	}
	if !Verified("tx-abc") {
		t.Fatal("Verified should remain valid at 5s")
	}

	// Advance beyond Verified (8s).
	*clock += 5 * time.Second
	if Verified("tx-abc") {
		t.Fatal("Verified should expire after 10s")
	}

	// Negative age (clock jump backwards) must not be treated as fresh.
	*clock -= 20 * time.Second
	if fresh("publisher", "ok", 50*time.Second) {
		t.Fatal("negative age must not be fresh")
	}
}

func TestPublishRestoreDatagram(t *testing.T) {
	setupGuardianTestEnv(t)
	// Use a short socket path to stay under macOS 104-byte sun_path limit.
	sockDir, err := os.MkdirTemp("", "gd-sock-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockDir)
	restoreSock = filepath.Join(sockDir, "r.sock")

	// Missing socket must not panic or block.
	publishRestore("deadbeef")

	conn, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: restoreSock, Net: "unixgram"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	wantID := strings.Repeat("a", 32)
	publishRestore(wantID)
	_ = conn.SetReadDeadline(time.Now().Add(time.Second))
	buf := make([]byte, 64)
	n, _, err := conn.ReadFromUnix(buf)
	if err != nil {
		t.Fatalf("failed reading datagram: %v", err)
	}
	if string(buf[:n]) != wantID {
		t.Fatalf("got %q, want %q", string(buf[:n]), wantID)
	}
}

func TestRunServiceAndReloadValidationAndDispatch(t *testing.T) {
	setupGuardianTestEnv(t)
	type call struct {
		name, action string
		isolated     bool
	}
	var calls []call
	var failOn string
	serviceExecFn = func(_ context.Context, name, action string, isolated bool) error {
		calls = append(calls, call{name, action, isolated})
		if failOn == name+":"+action {
			return errors.New("boom")
		}
		return nil
	}

	ctx := context.Background()
	if err := RunService(ctx, "invalid", "restart", false); err == nil {
		t.Fatal("expected error for invalid service")
	}
	if err := RunService(ctx, "dnsmasq", "drop", false); err == nil {
		t.Fatal("expected error for invalid action")
	}
	if err := Reload(ctx, safeops.Service{Name: "unknown"}, false); err == nil {
		t.Fatal("expected error for unknown service")
	}

	for _, svc := range []safeops.Service{
		{Name: "nikki"},
		{Name: "dhcp"},
		{Name: "firewall"},
		{Name: "sqm", Boot: true, Active: true},
		{Name: "sqm", Boot: false, Active: false},
	} {
		if err := Reload(ctx, svc, false); err != nil {
			t.Fatalf("Reload(%+v): %v", svc, err)
		}
	}
	want := []call{
		{"nikki", "restart", false},
		{"dnsmasq", "restart", false},
		{"firewall", "restart", false},
		{"sqm", "enable", false},
		{"sqm", "restart", false},
		{"sqm", "disable", false},
		{"sqm", "stop", false},
	}
	if !reflect.DeepEqual(calls, want) {
		t.Fatalf("calls = %+v, want %+v", calls, want)
	}

	// SQM boot toggle failure must short-circuit before restart/stop.
	calls = nil
	failOn = "sqm:enable"
	if err := Reload(ctx, safeops.Service{Name: "sqm", Boot: true, Active: true}, false); err == nil {
		t.Fatal("expected sqm enable error")
	}
	if len(calls) != 1 {
		t.Fatalf("expected 1 call on sqm enable failure, got %+v", calls)
	}

	// Restore must invoke Reload with isolated=true.
	calls = nil
	failOn = ""
	if err := Restore(safeops.Service{Name: "dhcp"}); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	if len(calls) != 1 || calls[0] != (call{"dnsmasq", "restart", true}) {
		t.Fatalf("Restore calls = %+v", calls)
	}
}

func TestGuardianSnapshotApplyProbeCommitAndRollbackPaths(t *testing.T) {
	dir, clock := setupGuardianTestEnv(t)
	cfgPath := filepath.Join(dir, "dhcp.conf")
	before := []byte("option lease 'before'\n")
	after := []byte("option lease 'after'\n")
	if err := os.WriteFile(cfgPath, before, 0o600); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var restoredServices []safeops.Service
	var notifiedIDs []string
	var restoreErr error

	store := &safeops.Store{
		Dir:    filepath.Join(dir, "safeops"),
		Config: map[string]string{"dhcp": cfgPath},
		Boot:   "boot-test-1",
		Elapsed: func() time.Duration {
			return *clock
		},
		Restore: func(svc safeops.Service) error {
			mu.Lock()
			defer mu.Unlock()
			restoredServices = append(restoredServices, svc)
			return restoreErr
		},
		OnRestored: func(id string) {
			mu.Lock()
			defer mu.Unlock()
			notifiedIDs = append(notifiedIDs, id)
		},
	}

	// 1. Happy path: Snapshot/Apply -> Ready -> Probe passes -> Verified -> Commit!
	probeOK := true
	probeCheckFn = func() bool { return probeOK }

	id, err := store.Apply(safeops.Service{Name: "dhcp"}, before, after)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if err := store.Ready(id); err != nil {
		t.Fatalf("Ready: %v", err)
	}
	var st loopState
	now := time.Unix(1_700_000_000, 0)
	if err := st.step(store, now); err != nil {
		t.Fatalf("step(happy): %v", err)
	}
	if !Alive() {
		t.Fatal("guardian should mark alive after step")
	}
	if !Verified(id) {
		t.Fatal("guardian should mark pending tx verified when probe succeeds")
	}
	if err := store.Confirm(id); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if store.HasPending() {
		t.Fatal("pending transaction should be cleared after Confirm")
	}
	if cur, _ := os.ReadFile(cfgPath); string(cur) != string(after) {
		t.Fatalf("committed config lost: %q", string(cur))
	}

	// 2. Probe failure path: Apply -> Ready -> Probe fails -> Automatic Rollback + OnRestored!
	afterBad := []byte("option lease 'broken'\n")
	id2, err := store.Apply(safeops.Service{Name: "dhcp"}, after, afterBad)
	if err != nil {
		t.Fatalf("Apply 2: %v", err)
	}
	if err := store.Ready(id2); err != nil {
		t.Fatalf("Ready 2: %v", err)
	}
	probeOK = false
	now = now.Add(5 * time.Second)
	if err := st.step(store, now); err != nil {
		t.Fatalf("step(rollback): %v", err)
	}
	if Verified(id2) {
		t.Fatal("failed probe must not leave checked marker")
	}
	if store.HasPending() {
		t.Fatal("rollback should have cleared pending journal")
	}
	if cur, _ := os.ReadFile(cfgPath); string(cur) != string(after) {
		t.Fatalf("config not rolled back: got %q, want %q", string(cur), string(after))
	}
	if len(restoredServices) != 1 || restoredServices[0].Name != "dhcp" {
		t.Fatalf("expected 1 dhcp restore callback, got %+v", restoredServices)
	}
	if len(notifiedIDs) != 1 || notifiedIDs[0] != id2 {
		t.Fatalf("expected OnRestored(%s), got %+v", id2, notifiedIDs)
	}

	// 3. Deadline expiry + failing restore -> backoff handling (generic error, then ErrBusy, then ErrManual).
	afterFail := []byte("option lease 'expire'\n")
	id3, err := store.Apply(safeops.Service{Name: "dhcp"}, after, afterFail)
	if err != nil {
		t.Fatalf("Apply 3: %v", err)
	}
	if err := store.Ready(id3); err != nil {
		t.Fatalf("Ready 3: %v", err)
	}
	// Expire the safeops window so Recover("") triggers.
	*clock += safeops.Window + 5*time.Second
	restoreErr = errors.New("init script failed")
	now = now.Add(10 * time.Second)
	if err := st.step(store, now); err != nil {
		t.Fatalf("step(recover err): %v", err)
	}
	if !st.nextRetry.Equal(now.Add(10 * time.Second)) {
		t.Fatalf("expected 10s retry backoff on generic restore error, got %v", st.nextRetry.Sub(now))
	}
	// Trigger Recover("") again while within safeops retry cooldown -> ErrBusy -> 3s backoff.
	now = now.Add(11 * time.Second)
	if err := st.step(store, now); err != nil {
		t.Fatalf("step(busy): %v", err)
	}
	if !st.nextRetry.Equal(now.Add(3 * time.Second)) {
		t.Fatalf("expected 3s retry backoff on ErrBusy, got %v", st.nextRetry.Sub(now))
	}

	// Succeed recovery after cooldown expires and verify nextRetry clears on subsequent idle step.
	*clock += 45 * time.Second
	restoreErr = nil
	now = now.Add(5 * time.Second)
	if err := st.step(store, now); err != nil {
		t.Fatalf("step(recover ok): %v", err)
	}
	if store.HasPending() {
		t.Fatal("expected pending cleared once restore succeeded")
	}
	now = now.Add(time.Second)
	if err := st.step(store, now); err != nil {
		t.Fatalf("step(idle): %v", err)
	}
	if !st.nextRetry.IsZero() {
		t.Fatal("nextRetry should reset once no pending transaction remains")
	}
}

func TestProbesCheckWithDeps(t *testing.T) {
	ctx := context.Background()
	pt := config.ProbeTargets{
		LocalURL:     "https://192.0.2.1:443",
		ExternalHost: "console.example.invalid",
		ExtraTCP:     []string{"192.0.2.2:80", "127.0.0.1:9090"},
		LocalDNS:     "127.0.0.1:53",
	}

	// All TCP + DNS succeed.
	var dialed []string
	var lookedUp string
	var dnsUsed string
	ok := checkWithDeps(ctx, pt, probeDeps{
		dialTCP: func(_ context.Context, target string) error {
			dialed = append(dialed, target)
			return nil
		},
		lookupHost: func(_ context.Context, dnsAddr, host string) ([]string, error) {
			dnsUsed = dnsAddr
			lookedUp = host
			return []string{"192.0.2.1"}, nil
		},
	})
	if !ok {
		t.Fatal("expected checkWithDeps to succeed")
	}
	if !reflect.DeepEqual(dialed, []string{"192.0.2.1:443", "192.0.2.2:80", "127.0.0.1:9090"}) {
		t.Fatalf("unexpected dialed targets: %v", dialed)
	}
	if dnsUsed != "127.0.0.1:53" || lookedUp != "console.example.invalid." {
		t.Fatalf("unexpected dns lookup: %q / %q", dnsUsed, lookedUp)
	}

	// TCP failure short-circuits before DNS.
	dnsCalled := false
	ok = checkWithDeps(ctx, pt, probeDeps{
		dialTCP: func(_ context.Context, target string) error {
			if target == "192.0.2.2:80" {
				return errors.New("refused")
			}
			return nil
		},
		lookupHost: func(_ context.Context, _, _ string) ([]string, error) {
			dnsCalled = true
			return []string{"192.0.2.1"}, nil
		},
	})
	if ok || dnsCalled {
		t.Fatalf("expected tcp failure to return false without calling DNS (ok=%v dnsCalled=%v)", ok, dnsCalled)
	}

	// DNS failure returns false.
	ok = checkWithDeps(ctx, pt, probeDeps{
		dialTCP: func(_ context.Context, _ string) error { return nil },
		lookupHost: func(_ context.Context, _, _ string) ([]string, error) {
			return nil, errors.New("nxdomain")
		},
	})
	if ok {
		t.Fatal("expected dns failure to return false")
	}

	// Neutral empty ProbeTargets defaults to loopback 127.0.0.1:9090 and skips DNS.
	dialed = nil
	ok = checkWithDeps(ctx, config.ProbeTargets{}, probeDeps{
		dialTCP: func(_ context.Context, target string) error {
			dialed = append(dialed, target)
			return nil
		},
		lookupHost: func(_ context.Context, _, _ string) ([]string, error) {
			t.Fatal("DNS must not be called when ExternalHost is empty")
			return nil, nil
		},
	})
	if !ok || !reflect.DeepEqual(dialed, []string{"127.0.0.1:9090"}) {
		t.Fatalf("neutral targets failed: ok=%v dialed=%v", ok, dialed)
	}
}

func TestLoadProbeTargetsFromEnv(t *testing.T) {
	dir := t.TempDir()
	raw := `{"probeTargets":{"localUrl":"https://192.0.2.10:8443","externalHost":"gw.example.invalid"}}`
	if err := os.WriteFile(filepath.Join(dir, "site.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOMELAB_DATA_DIR", dir)
	pt := loadProbeTargets()
	if pt.LocalURL != "https://192.0.2.10:8443" || pt.ExternalHost != "gw.example.invalid" {
		t.Fatalf("loaded probe targets = %+v", pt)
	}
}

func TestEnterErrorPathsAndRunFailsOnEnter(t *testing.T) {
	dir, _ := setupGuardianTestEnv(t)
	// Point budgetDir at a regular file so MkdirAll fails.
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	budgetDir = filepath.Join(blocker, "sub")
	if err := enter(); err == nil {
		t.Fatal("expected enter error when budgetDir cannot be created")
	}
	if err := Run(); err == nil {
		t.Fatal("expected Run to return enter error")
	}

	// Point oomScorePath inside non-existent parent dir.
	budgetDir = filepath.Join(dir, "cgroup2")
	oomScorePath = filepath.Join(dir, "missing", "oom_score_adj")
	if err := enter(); err == nil {
		t.Fatal("expected enter error when oomScorePath cannot be written")
	}
}

func TestGuardianDriftManualAndRunLoop(t *testing.T) {
	dir, clock := setupGuardianTestEnv(t)
	cfgPath := filepath.Join(dir, "firewall.conf")
	before := []byte("base\n")
	after := []byte("next\n")
	if err := os.WriteFile(cfgPath, before, 0o600); err != nil {
		t.Fatal(err)
	}
	store := &safeops.Store{
		Dir:     filepath.Join(dir, "safeops"),
		Config:  map[string]string{"firewall": cfgPath},
		Boot:    "boot-drift",
		Elapsed: func() time.Duration { return *clock },
		Restore: func(safeops.Service) error { return nil },
	}
	id, err := store.Apply(safeops.Service{Name: "firewall"}, before, after)
	if err != nil || store.Ready(id) != nil {
		t.Fatalf("Apply/Ready: %v", err)
	}
	// Mutate live config externally to provoke ErrDrift on recovery.
	if err := os.WriteFile(cfgPath, []byte("drifted-by-user\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	*clock += safeops.Window + 2*time.Second
	var st loopState
	now := time.Unix(1_700_000_500, 0)
	if err := st.step(store, now); err != nil {
		t.Fatalf("step(drift): %v", err)
	}
	if !st.nextRetry.Equal(now.Add(5 * time.Minute)) {
		t.Fatalf("expected 5m retry backoff on ErrDrift, got %v", st.nextRetry.Sub(now))
	}

	// Verify runLoop exits cleanly on context cancellation and records Alive.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(15 * time.Millisecond)
		cancel()
	}()
	emptyStore := &safeops.Store{
		Dir:     filepath.Join(dir, "empty-safeops"),
		Config:  map[string]string{},
		Boot:    "boot-loop",
		Elapsed: func() time.Duration { return *clock },
		Restore: func(safeops.Service) error { return nil },
	}
	if err := runLoop(ctx, emptyStore, 5*time.Millisecond); err != nil {
		t.Fatalf("runLoop: %v", err)
	}
	if !Alive() {
		t.Fatal("runLoop must mark Alive")
	}

	// Verify FanLock works on a local runtime directory.
	release, err := FanLock(runtimeDir)
	if err != nil {
		t.Fatalf("FanLock: %v", err)
	}
	release()
}

func TestRealTCPProbeAndCheck(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if !CheckWithTargets(ctx, config.ProbeTargets{LocalURL: ln.Addr().String()}) {
		t.Fatal("CheckWithTargets should pass against live local TCP listener")
	}

	// Exercise Check() loading site.json via HOMELAB_DATA_DIR.
	dir := t.TempDir()
	raw := `{"probeTargets":{"localUrl":"` + ln.Addr().String() + `"}}`
	if err := os.WriteFile(filepath.Join(dir, "site.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOMELAB_DATA_DIR", dir)
	if !Check() {
		t.Fatal("Check() should pass against configured local listener")
	}

	// Closed listener must fail CheckWithTargets.
	closedAddr := ln.Addr().String()
	_ = ln.Close()
	if CheckWithTargets(ctx, config.ProbeTargets{LocalURL: closedAddr}) {
		t.Fatal("CheckWithTargets should fail against closed port")
	}
}

func TestStepAppliesBackoffWhenProbeFailureRecoverReturnsDrift(t *testing.T) {
	dir := t.TempDir()
	origRuntime := runtimeDir
	origUptime := uptimeFn
	origProbe := probeCheckFn
	runtimeDir = filepath.Join(dir, "run")
	if err := os.MkdirAll(runtimeDir, 0700); err != nil {
		t.Fatal(err)
	}
	uptime := 100 * time.Second
	uptimeFn = func() time.Duration { return uptime }
	probeCheckFn = func() bool { return false }
	defer func() {
		runtimeDir = origRuntime
		uptimeFn = origUptime
		probeCheckFn = origProbe
	}()

	cfgPath := filepath.Join(dir, "firewall")
	before := []byte("orig-fw")
	after := []byte("new-fw")
	if err := os.WriteFile(cfgPath, before, 0600); err != nil {
		t.Fatal(err)
	}
	store := &safeops.Store{
		Dir:     filepath.Join(dir, "journal"),
		Boot:    "boot-1",
		Elapsed: func() time.Duration { return uptime },
		Restore: func(safeops.Service) error { return nil },
		Config:  map[string]string{"firewall": cfgPath},
	}
	id, err := store.Apply(safeops.Service{Name: "firewall"}, before, after)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Ready(id); err != nil {
		t.Fatal(err)
	}
	// External drift happens right before probe fails!
	if err := os.WriteFile(cfgPath, []byte("drifted-external"), 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	var ls loopState
	if err := ls.step(store, now); err != nil {
		t.Fatal(err)
	}
	if ls.nextRetry.Sub(now) != 5*time.Minute {
		t.Fatalf("CE-B2 regression: expected 5m backoff when probe-failure Recover returns ErrDrift, got %v", ls.nextRetry.Sub(now))
	}
}
