package sysx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceCoveragePaths(t *testing.T) {
	dir := t.TempDir()

	// Non-durable atomic replace creating nested parent directory and updating existing file.
	nested := filepath.Join(dir, "sub", "state.json")
	if err := Replace(nested, []byte(`{"v":1}`), 0o640, false); err != nil {
		t.Fatalf("Replace(durable=false) failed: %v", err)
	}
	info, err := os.Stat(nested)
	if err != nil {
		t.Fatalf("stat nested: %v", err)
	}
	if got := info.Mode().Perm(); got != 0o640 {
		t.Fatalf("perm = %o, want 640", got)
	}
	if err := Replace(nested, []byte(`{"v":2}`), 0o600, false); err != nil {
		t.Fatalf("Replace overwrite failed: %v", err)
	}
	raw, err := os.ReadFile(nested)
	if err != nil || string(raw) != `{"v":2}` {
		t.Fatalf("overwrite content = %q, err = %v", string(raw), err)
	}

	// MkdirAll fails when an ancestor path is an existing regular file.
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Replace(filepath.Join(blocker, "child.json"), []byte("data"), 0o600, false); err == nil {
		t.Fatal("expected error when parent dir is a regular file")
	}

	// CreateTemp fails inside a read-only directory (skip when running as root).
	if os.Geteuid() != 0 {
		roDir := filepath.Join(dir, "readonly")
		if err := os.MkdirAll(roDir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(roDir, 0o700) }()
		if err := Replace(filepath.Join(roDir, "file.json"), []byte("data"), 0o600, true); err == nil {
			t.Fatal("expected error when directory is read-only")
		}
	}
}

func TestCommandNormalExitAndCancelDoneProcess(t *testing.T) {
	cmd := Command(context.Background(), "true")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start true: %v", err)
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("wait true: %v", err)
	}
	// Cancelling an already-exited process group translates ESRCH to os.ErrProcessDone.
	if err := cmd.Cancel(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("Cancel on exited process = %v, want nil or ErrProcessDone", err)
	}
}

func TestPrepareJobAndToolJobNonLinux(t *testing.T) {
	cmd := Command(context.Background(), "true")

	cleanup, err := PrepareJob(cmd, "speed", false)
	if err != nil || cleanup == nil {
		t.Fatalf("PrepareJob(installed=false) failed: err=%v cleanupNil=%v", err, cleanup == nil)
	}
	cleanup()

	if _, err := PrepareJob(cmd, "speed", true); err == nil {
		t.Fatal("PrepareJob(installed=true) expected error on non-linux")
	}

	toolCleanup, err := PrepareToolJob(cmd, "diag", false)
	if err != nil || toolCleanup == nil {
		t.Fatalf("PrepareToolJob(installed=false) failed: err=%v cleanupNil=%v", err, toolCleanup == nil)
	}
	toolCleanup()

	if _, err := PrepareToolJob(cmd, "diag", true); err == nil {
		t.Fatal("PrepareToolJob(installed=true) expected error on non-linux")
	}

	if ErrJobBusy == nil || ErrJobBusy.Error() == "" {
		t.Fatal("expected non-empty ErrJobBusy")
	}
}

func TestRuntimeHelpersEdgeCases(t *testing.T) {
	// RecoverTask when no panic occurs should be a clean no-op.
	func() {
		defer RecoverTask("noop-worker")
	}()

	// 8-byte EUI-64 MAC must be rejected by NormalizeMAC.
	if got := NormalizeMAC("02:00:00:00:00:00:00:01"); got != "" {
		t.Fatalf("NormalizeMAC(8-byte) = %q, want empty", got)
	}
}
