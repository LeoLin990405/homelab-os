package ops

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"homelab-agent/internal/safeops"
)

func TestSnapshotRefusesUnreadableResource(t *testing.T) {
	dir := t.TempDir()
	good, bad := filepath.Join(dir, "good"), filepath.Join(dir, "bad")
	if err := os.WriteFile(good, []byte("config x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := []SnapshotResource{{ID: "good", Label: "good", Path: good}, {ID: "bad", Label: "bad", Path: bad}}
	out := filepath.Join(dir, "snapshots")
	if snap, err := CreateSnapshot(out, res, ""); err != nil || len(snap.Files) != 1 {
		t.Fatalf("a missing optional file must be skipped: %v", err)
	}
	res[1].Required = true
	if _, err := CreateSnapshot(out, res, ""); !errors.Is(err, ErrSnapshotIncomplete) {
		t.Fatalf("missing required file: err = %v, want ErrSnapshotIncomplete", err)
	}
	res[1].Required = false
	if err := os.WriteFile(bad, make([]byte, safeops.MaxConfig+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := CreateSnapshot(out, res, ""); !errors.Is(err, ErrSnapshotIncomplete) {
		t.Fatalf("err = %v, want ErrSnapshotIncomplete", err)
	}
	if got := ListSnapshots(out); len(got) != 1 {
		t.Fatalf("incomplete snapshot was stored: %d", len(got))
	}
}
