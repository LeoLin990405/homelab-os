package main

import (
	"fmt"
	gw "homelab-agent/internal/gateway"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// A private parent exits abruptly while its child stays silent, just as
// the speed worker can be silent during a transfer. No external traffic.
func TestWorkerDiesWithParent(t *testing.T) {
	path := os.Getenv("HL_TEST_PID_PATH")
	switch os.Getenv("HL_TEST_ROLE") {
	case "worker":
		if err := os.WriteFile(path, []byte(fmt.Sprint(os.Getpid())), 0600); err != nil {
			os.Exit(4)
		}
		time.Sleep(6 * time.Second)
		os.Exit(5)
	case "parent":
		runtime.LockOSThread()
		cmd := exec.Command(os.Args[0], "-test.run=^TestWorkerDiesWithParent$")
		cmd.Env = append(os.Environ(), "HL_TEST_ROLE=worker")
		gw.ProtectWANWorker(cmd)
		if err := cmd.Start(); err != nil {
			os.Exit(2)
		}
		until := time.Now().Add(2 * time.Second)
		for time.Now().Before(until) {
			if readTrim(path) != "" {
				os.Exit(0)
			}
			time.Sleep(10 * time.Millisecond)
		}
		os.Exit(3)
	}
	path = filepath.Join(t.TempDir(), "child-pid")
	cmd := exec.Command(os.Args[0], "-test.run=^TestWorkerDiesWithParent$")
	cmd.Env = append(os.Environ(), "HL_TEST_ROLE=parent", "HL_TEST_PID_PATH="+path)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(readTrim(path))
	if err != nil || pid <= 1 {
		t.Fatal("missing child PID")
	}
	until := time.Now().Add(time.Second)
	for time.Now().Before(until) {
		st, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if os.IsNotExist(err) || strings.Contains(string(st), ") Z ") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("child still running after abrupt exit of the parent")
}
