package safeops

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestRealDeadline(t *testing.T) {
	if os.Getenv("HOMELAB_REAL_DEADLINE") != "yes" {
		t.Skip("opt-in cold crash + 30s watchdog drill")
	}
	path := os.Getenv("HL_FIXTURE")
	child := path != ""
	if !child {
		path = t.TempDir()
		if err := os.WriteFile(filepath.Join(path, "config"), []byte("known good"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := &Store{Dir: path, Config: map[string]string{"sqm": filepath.Join(path, "config")}, Elapsed: Uptime, Boot: "qa"}
	if child {
		id, err := s.Apply(Service{Name: "sqm"}, []byte("known good"), []byte("trial"))
		if err != nil || s.Ready(id) != nil {
			t.Fatal(err)
		}
		os.Exit(42)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestRealDeadline$")
	cmd.Env = append(os.Environ(), "HL_FIXTURE="+path)
	start := Uptime()
	if cmd.Run() == nil || cmd.ProcessState.ExitCode() != 42 {
		t.Fatal("child did not exit after applying")
	}
	calls := 0
	s.Restore = func(Service) error { calls++; return nil }
	for i := 0; i < 70 && s.HasPending(); i++ {
		if err := s.Recover(""); err != nil {
			t.Fatal(err)
		}
		if s.HasPending() {
			time.Sleep(500 * time.Millisecond)
		}
	}
	d := Uptime() - start
	b, err := os.ReadFile(s.Config["sqm"])
	if err != nil || string(b) != "known good" || calls != 1 || s.HasPending() || d < Window || d > Window+4*time.Second {
		t.Fatalf("deadline %v restores %d", d, calls)
	}
	t.Logf("detached recovery completed after %v", d)
}
