package sysx

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProcessTreeCancellation(t *testing.T) {
	d := t.TempDir()
	marker := filepath.Join(d, "leak")
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	cmd := Command(ctx, "sh", "-c", "(sleep 1; echo survived > \"$1\") & wait", "test", marker)
	if err := cmd.Run(); err == nil || ctx.Err() != context.DeadlineExceeded {
		t.Fatalf("cancel: %v", err)
	}
	time.Sleep(900 * time.Millisecond)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("descendant survived")
	}
}
func TestJobLimits(t *testing.T) {
	if os.Getenv("HOMELAB_TEST_CGROUP") != "yes" {
		t.Skip("opt-in Linux cgroup test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, kind := range []string{"speed", "backup", "restore"} {
		cmd := Command(ctx, "cat", "/proc/self/cgroup")
		cleanup, err := PrepareJob(cmd, kind, true)
		if err != nil {
			t.Fatal(err)
		}
		if done, err := PrepareJob(Command(ctx, "true"), kind, true); err == nil {
			done()
			cleanup()
			t.Fatal("entered busy group")
		}
		if kind == "restore" {
			for name, want := range map[string]string{"memory.max": "536870912\n", "memory.oom.group": "0\n", "pids.max": "96\n", "cpu.max": "20000 20000\n"} {
				if b, e := os.ReadFile("/sys/fs/cgroup/homelab-jobs-restore/" + name); e != nil || string(b) != want {
					cleanup()
					t.Fatalf("restore %s: %q %v", name, b, e)
				}
			}
		}
		b, err := cmd.Output()
		cleanup()
		if err != nil || string(b) != "0::/homelab-jobs-"+kind+"\n" {
			t.Fatalf("%s %q %v", kind, b, err)
		}
	}
}
func TestAtomicFiles(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "config")
	if err := Replace(p, []byte("data"), 0600, true); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "data" {
		t.Fatal("incomplete atomic write")
	}
	if err := Replace(dir, nil, 0600, false); err == nil {
		t.Fatal("replaced directory")
	}
}
