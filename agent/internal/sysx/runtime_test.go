package sysx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRecoverTaskCatchesPanic(t *testing.T) {
	returned := false
	func() {
		defer RecoverTask("test-worker")
		panic("boom")
	}()
	returned = true
	if !returned {
		t.Fatal("expected RecoverTask to catch panic")
	}
}

func TestBackupCorruptFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	backup := BackupCorruptFile(path, "invalid json")
	if backup == "" || !strings.HasPrefix(backup, path+".corrupt-") {
		t.Fatalf("unexpected backup path %q", backup)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected original file to be renamed away, err=%v", err)
	}
	got, err := os.ReadFile(backup)
	if err != nil || string(got) != "{bad" {
		t.Fatalf("unexpected backup contents %q err=%v", string(got), err)
	}
	if missing := BackupCorruptFile(filepath.Join(dir, "missing.json"), "gone"); missing != "" {
		t.Fatalf("expected empty string on missing source, got %q", missing)
	}
}

func TestRoundingHelpers(t *testing.T) {
	if got := Round1(1.25); got != 1.3 {
		t.Fatalf("Round1(1.25) = %v, want 1.3", got)
	}
	if got := Round1(1.24); got != 1.2 {
		t.Fatalf("Round1(1.24) = %v, want 1.2", got)
	}
	if got := Round2(1.235); got != 1.24 {
		t.Fatalf("Round2(1.235) = %v, want 1.24", got)
	}
	if got := Round2(1.234); got != 1.23 {
		t.Fatalf("Round2(1.234) = %v, want 1.23", got)
	}
}

func TestNormalizeMAC(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{" 02:AA:BB:CC:DD:EE ", "02:aa:bb:cc:dd:ee"},
		{"02-aa-bb-cc-dd-ee", "02:aa:bb:cc:dd:ee"},
		{"not-a-mac", ""},
		{"", ""},
	}
	for _, tc := range cases {
		if got := NormalizeMAC(tc.in); got != tc.want {
			t.Fatalf("NormalizeMAC(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
