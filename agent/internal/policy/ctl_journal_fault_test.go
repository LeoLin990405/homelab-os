package policy

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"homelab-agent/internal/sysx"
)

func TestRescueInvalidatesQueuedRestrict(t *testing.T) {
	c, k, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	held, resume := make(chan struct{}), make(chan struct{})
	stall := false
	c.writeFile = func(path string, b []byte) error {
		if stall {
			select {
			case <-held:
			default:
				close(held)
				<-resume
			}
		}
		return sysx.Replace(path, b, 0o600, true)
	}
	stall = true
	releaseDone := make(chan error, 1)
	go func() { releaseDone <- c.Release(ctx, op, tKid) }()
	select {
	case <-held:
	case <-time.After(2 * time.Second):
		t.Fatal("release never reached the journal")
	}
	queued := make(chan error, 1)
	go func() { queued <- c.Restrict(ctx, op, tTV, ModePause, 0) }()
	time.Sleep(50 * time.Millisecond)
	if _, err := c.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	close(resume)
	if err := <-releaseDone; err != nil && !errors.Is(err, ErrBusy) {
		t.Fatal("release after clear", err)
	}
	if err := <-queued; !errors.Is(err, ErrBusy) {
		t.Fatalf("queued restrict survived clear: %v", err)
	}
	last := strings.ToLower(k.last())
	if strings.Contains(last, "ether saddr "+strings.ToLower(tTV)) {
		t.Fatal("queued restrict reapplied after rescue clear")
	}
	if n := len(c.St.Entries); n != 0 {
		t.Fatalf("memory still lists %d limits", n)
	}
}

func TestExpireDoesNotReapplyAfterOpenKernel(t *testing.T) {
	c, k, clock, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 60); err != nil {
		t.Fatal(err)
	}
	if err := c.Restrict(ctx, op, tTV, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	c.settle(c.St.clone(), KernelOpen)
	if c.kernel != KernelOpen {
		t.Fatal(c.kernel)
	}
	loads := k.loads()
	clock.add(2 * time.Minute)
	c.Expire()
	if k.loads() != loads {
		t.Fatal("expiry rebuilt nft while the kernel was intentionally open")
	}
	if len(c.St.Entries) != 1 || c.St.Entries[0].MAC != tTV {
		t.Fatalf("expected only the permanent peer left in memory: %+v", c.St.Entries)
	}
}

func TestRescuePreemptsStalledJournal(t *testing.T) {
	for _, phase := range []string{PhasePending, PhaseApplied, PhaseConfirm} {
		t.Run(phase, func(t *testing.T) {
			c, k, _, _ := testControl(t, true)
			ctx := context.Background()
			op := Operator{IP: "127.0.0.1"}
			if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
				t.Fatal(err)
			}
			entered, resume := make(chan struct{}), make(chan struct{})
			c.writeFile = func(path string, b []byte) error {
				if _, entry, found := strings.Cut(string(b), tTV); found && strings.Contains(entry, `"phase":"`+phase+`"`) {
					close(entered)
					<-resume
				}
				return sysx.Replace(path, b, 0o600, true)
			}
			result := make(chan error, 1)
			go func() { result <- c.Restrict(ctx, op, tTV, ModeLAN, 0) }()
			select {
			case <-entered:
			case <-time.After(2 * time.Second):
				t.Fatal("missing journal phase", phase)
			}
			clearCtx, cancel := context.WithTimeout(ctx, time.Second)
			defer cancel()
			saved, err := c.Clear(clearCtx)
			if err != nil || saved || strings.Contains(k.last(), "hook forward") || rescueViewOf(c).Note != UnsavedLift {
				t.Errorf("clear waited for storage or lost the retry warning: %v %v %+v", saved, err, rescueViewOf(c))
			}
			close(resume)
			if err := <-result; !errors.Is(err, ErrBusy) {
				t.Fatal("stale writer finished", err)
			}
			if strings.Contains(k.last(), "hook forward") || rescueViewOf(c).Note != "" {
				t.Fatal("stale journal or rules")
			}
			n, _ := reloadControl(c, c.boot)
			if len(n.St.Entries) != 0 {
				t.Fatal("restart replayed a superseded write")
			}
		})
	}
}

func TestRescueChecksKernelBeforeSaving(t *testing.T) {
	c, k, _, _ := testControl(t, true)
	ctx := context.Background()
	if err := c.Restrict(ctx, Operator{}, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	old := strings.TrimPrefix(k.last(), ctlHead)
	run := c.Runner.NFT
	c.Runner.NFT = func(ctx context.Context, script string, args ...string) ([]byte, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 5*time.Second {
			t.Errorf("unbounded %s", args)
		}
		switch args[0] {
		case "list":
			if args[1] == "table" {
				return []byte(old), nil
			}
		case "-f", "delete":
			return nil, nil
		}
		return run(ctx, script, args...)
	}
	c.writeFile = func(string, []byte) error { t.Error("saved without verification"); return errDisk }
	if saved, err := c.Clear(ctx); saved || !errors.Is(err, ErrKernel) {
		t.Fatal(saved, err)
	}
	if v := rescueViewOf(c); !v.Unknown || v.Limits != 1 {
		t.Fatal(v)
	}
}

func TestOnlyDurablyConfirmedLimitsSurvive(t *testing.T) {
	c, k, _, _ := testControl(t, true)
	var snapshots [][]byte
	c.writeFile = func(path string, b []byte) error {
		if path == c.path {
			snapshots = append(snapshots, append([]byte{}, b...))
		}
		return sysx.Replace(path, b, 0o600, true)
	}
	if err := c.Restrict(context.Background(), Operator{}, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	if len(snapshots) != 3 {
		t.Fatal(len(snapshots))
	}
	for i, phase := range []string{PhasePending, PhaseApplied, PhaseConfirm} {
		if !strings.Contains(string(snapshots[i]), `"phase":"`+phase+`"`) {
			t.Fatal(string(snapshots[i]))
		}
		if err := os.WriteFile(c.path, snapshots[i], 0o600); err != nil {
			t.Fatal(err)
		}
		deps := c.deps
		deps.Runner = k.runner()
		n := NewControlPlane(deps)
		k.set(func(k *fakeKernel) { k.table = true })
		n.Load()
		n.Restore()
		if k.present() != (phase == PhaseConfirm) || (len(n.St.Entries) > 0) != (phase == PhaseConfirm) {
			t.Fatalf("%s: %+v", phase, n.St)
		}
	}
	c.writeFile = func(path string, b []byte) error {
		if _, entry, found := strings.Cut(string(b), tTV); found && strings.Contains(entry, `"phase":"confirmed"`) {
			return errDisk
		}
		return sysx.Replace(path, b, 0o600, true)
	}
	if err := c.Restrict(context.Background(), Operator{}, tTV, ModeLAN, 0); err == nil {
		t.Fatal("lost commit was accepted")
	}
	if strings.Contains(k.last(), strings.ToLower(tTV)) || len(c.St.Entries) != 1 {
		t.Fatal("lost commit left a restriction")
	}
	if n, _ := reloadControl(c, c.boot); len(n.St.Entries) != 1 || n.St.Entries[0].MAC != tKid {
		t.Fatal(n.St.Entries)
	}
}

func TestConfirmSyncFailureDoesNotReplay(t *testing.T) {
	c, k, _, _ := testControl(t, true)
	if err := c.Restrict(context.Background(), Operator{}, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	published := false
	c.writeFile = func(path string, b []byte) error {
		if path == c.confirmingPath() {
			return sysx.Replace(path, b, 0o600, true)
		}
		if _, entry, found := strings.Cut(string(b), tTV); found && strings.Contains(entry, `"phase":"confirmed"`) {
			if err := sysx.Replace(path, b, 0o600, false); err != nil {
				return err
			}
			published = true
			return errDisk
		}
		if published && path == c.path {
			return errDisk
		}
		return sysx.Replace(path, b, 0o600, true)
	}
	if err := c.Restrict(context.Background(), Operator{}, tTV, ModeLAN, 0); err == nil {
		t.Fatal("post-rename sync failure was accepted")
	}
	if _, err := os.Stat(c.confirmingPath()); err != nil {
		t.Fatal("marker cleared before prev was durable")
	}
	if raw, err := os.ReadFile(c.path); err != nil || !strings.Contains(string(raw), tTV) {
		t.Fatal("expected half-published confirm file to remain for the restart check")
	}
	if n, _ := reloadControl(c, c.boot); len(n.St.Entries) != 0 || n.loadErr == "" {
		t.Fatalf("half-published confirm was restored: %+v %q", n.St.Entries, n.loadErr)
	}
	if _, err := os.Stat(c.confirmingPath()); !os.IsNotExist(err) {
		t.Fatal("confirming marker survived load cleanup")
	}
	if strings.Contains(k.last(), strings.ToLower(tTV)) {
		t.Fatal("half-published confirm still in the kernel after restart")
	}
}

func TestSupersededWriterRewritesClearedJournal(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	held, resume := make(chan struct{}), make(chan struct{})
	stall := false
	c.writeFile = func(path string, b []byte) error {
		if stall && path == c.path {
			select {
			case <-held:
			default:
				close(held)
				<-resume
			}
		}
		return sysx.Replace(path, b, 0o600, true)
	}
	stall = true
	releaseDone := make(chan error, 1)
	go func() { releaseDone <- c.Release(ctx, op, tKid) }()
	select {
	case <-held:
	case <-time.After(2 * time.Second):
		t.Fatal("release never reached the journal")
	}
	queued := make(chan error, 1)
	go func() { queued <- c.Restrict(ctx, op, tTV, ModeLAN, 0) }()
	time.Sleep(50 * time.Millisecond)
	if _, err := c.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	close(resume)
	if err := <-releaseDone; err != nil && !errors.Is(err, ErrBusy) {
		t.Fatalf("release after clear: %v", err)
	}
	if err := <-queued; err != nil && !errors.Is(err, ErrBusy) {
		t.Fatalf("queued restrict after clear: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		raw, err := os.ReadFile(c.path)
		if err == nil && !strings.Contains(string(raw), tKid) && !strings.Contains(string(raw), tTV) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("superseded writer left a limit on disk: %v %s", err, raw)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestConfirmMarkerRestoredWhenSyncFails(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	if err := c.Restrict(context.Background(), Operator{}, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	c.syncConfirming = func() error { return errDisk }
	c.writeFile = func(path string, b []byte) error {
		if path == c.confirmingPath() {
			return sysx.Replace(path, b, 0o600, true)
		}
		body := string(b)
		if strings.Contains(body, tTV) && strings.Contains(body, `"phase":"confirmed"`) {
			return sysx.Replace(path, b, 0o600, true)
		}
		if strings.Contains(body, tKid) && !strings.Contains(body, tTV) {
			return errDisk
		}
		return sysx.Replace(path, b, 0o600, true)
	}
	if err := c.Restrict(context.Background(), Operator{}, tTV, ModeLAN, 0); err == nil {
		t.Fatal("confirm with marker sync failure was accepted")
	}
	if _, err := os.Stat(c.confirmingPath()); err != nil {
		t.Fatal("marker was not restored after sync failure")
	}
	if n, _ := reloadControl(c, c.boot); len(n.St.Entries) != 0 {
		t.Fatalf("half-confirm restored after marker sync failure: %+v", n.St.Entries)
	}
}

func TestRollbackDoesNotRecreateMarkerAfterPrevSaved(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		raw, err := os.ReadFile(c.path)
		if err == nil && strings.Contains(string(raw), `"guard"`) && strings.Contains(string(raw), tKid) {
			if _, err := os.Stat(c.confirmingPath()); os.IsNotExist(err) {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("clear did not persist guard")
		}
		time.Sleep(20 * time.Millisecond)
	}
	c.syncConfirming = func() error { return errDisk }
	c.writeFile = func(path string, b []byte) error {
		return sysx.Replace(path, b, 0o600, true)
	}
	if err := c.Restrict(ctx, op, tTV, ModeLAN, 0); err == nil {
		t.Fatal("confirm with marker sync failure was accepted")
	}
	if _, err := os.Stat(c.confirmingPath()); !os.IsNotExist(err) {
		t.Fatal("marker recreated after durable prev rollback")
	}
	raw, err := os.ReadFile(c.path)
	if err != nil || !strings.Contains(string(raw), tKid) || strings.Contains(string(raw), tTV) {
		t.Fatalf("guard/prev lost after rollback: %v %s", err, raw)
	}
	if n, _ := reloadControl(c, c.boot); n.loadErr != "" || len(n.St.Guard) == 0 {
		t.Fatalf("restart discarded guard under recreated marker: %+v %q", n.St, n.loadErr)
	}
}

func TestClearRetiresOrphanConfirmingMarker(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	if err := sysx.Replace(c.confirmingPath(), []byte("1"), 0o600, true); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(c.confirmingPath()); os.IsNotExist(err) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("clear left confirming marker beside the emptied journal")
		}
		time.Sleep(20 * time.Millisecond)
	}
	raw, err := os.ReadFile(c.path)
	if err != nil || !strings.Contains(string(raw), tKid) {
		t.Fatalf("guard lost after clear: %v %s", err, raw)
	}
	if n, _ := reloadControl(c, c.boot); n.loadErr != "" || len(n.St.Guard) == 0 {
		t.Fatalf("restart discarded cleared guard: %+v %q", n.St, n.loadErr)
	}
}

func TestExpireRechecksKernelAfterGate(t *testing.T) {
	c, k, clock, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 60); err != nil {
		t.Fatal(err)
	}
	if err := c.Restrict(ctx, op, tTV, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	held, resume := make(chan struct{}), make(chan struct{})
	go func() {
		if err := c.gate.Acquire(ctx); err != nil {
			t.Errorf("hold gate: %v", err)
			return
		}
		close(held)
		<-resume
		c.gate.Release()
	}()
	select {
	case <-held:
	case <-time.After(2 * time.Second):
		t.Fatal("gate was not held")
	}
	clock.add(2 * time.Minute)
	done := make(chan struct{})
	go func() {
		c.Expire()
		close(done)
	}()
	time.Sleep(50 * time.Millisecond)
	c.Mu.Lock()
	c.kernel = KernelOpen
	c.Mu.Unlock()
	loads := k.loads()
	close(resume)
	<-done
	if k.loads() != loads {
		t.Fatal("expiry rebuilt nft after the kernel was opened concurrently")
	}
}

func TestClearMarkerRetireFailureDoesNotReportSaved(t *testing.T) {
	c, _, _, _ := testControl(t, true)
	ctx := context.Background()
	op := Operator{IP: "127.0.0.1"}
	if err := c.Restrict(ctx, op, tKid, ModePause, 0); err != nil {
		t.Fatal(err)
	}
	if err := sysx.Replace(c.confirmingPath(), []byte("1"), 0o600, true); err != nil {
		t.Fatal(err)
	}
	c.syncConfirming = func() error { return errDisk }
	saved, err := c.Clear(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if saved {
		t.Fatal("clear reported saved while confirming retire failed")
	}
}
