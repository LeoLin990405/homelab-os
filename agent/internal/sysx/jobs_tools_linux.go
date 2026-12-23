//go:build linux

package sysx

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

// ErrJobBusy: a job of the same class is running. Every other error from
// PrepareToolJob is a fault of the environment, not contention.
var ErrJobBusy = errors.New("job busy")

// Diagnostic tools started on demand. One slot per class, never in the
// agent's own group, so a runaway scan or capture cannot take the console down.
func PrepareToolJob(cmd *exec.Cmd, class string, installed bool) (func(), error) {
	if !installed {
		return func() {}, nil
	}
	var ram, cpu, pids string
	switch class {
	case "scan": // du
		ram, cpu, pids = "67108864", "8000 20000", "8"
	case "capture": // tcpdump
		ram, cpu, pids = "50331648", "10000 20000", "8"
	case "probe": // traceroute, smartctl, hdparm, avahi-browse
		ram, cpu, pids = "33554432", "5000 20000", "16"
	default:
		return nil, errors.New("invalid job class")
	}
	dir := filepath.Join("/sys/fs/cgroup", "homelab-jobs-"+class)
	lock, err := os.OpenFile("/var/run/homelab-job-"+class+".lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrJobBusy
		}
		return nil, fmt.Errorf("job lock: %w", err)
	}
	var fd *os.File
	cleanup := func() {
		if fd != nil {
			fd.Close()
		}
		_ = os.Remove(dir)
		lock.Close()
	}
	if err = os.Mkdir(dir, 0755); err != nil && !os.IsExist(err) {
		cleanup()
		return nil, err
	}
	list, err := os.ReadFile(dir + "/cgroup.procs")
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("job group: %w", err)
	}
	if len(list) > 0 { // a previous job of this class is still being torn down
		cleanup()
		return nil, ErrJobBusy
	}
	for _, kv := range [][2]string{{"memory.max", ram}, {"memory.oom.group", "1"}, {"cpu.weight", "10"}, {"cpu.max", cpu}, {"pids.max", pids}} {
		if err = os.WriteFile(dir+"/"+kv[0], []byte(kv[1]), 0644); err != nil {
			cleanup()
			return nil, fmt.Errorf("job %s: %w", kv[0], err)
		}
	}
	if fd, err = os.Open(dir); err != nil {
		cleanup()
		return nil, err
	}
	cmd.SysProcAttr.UseCgroupFD = true
	cmd.SysProcAttr.CgroupFD = int(fd.Fd())
	cmd.SysProcAttr.Pdeathsig = syscall.SIGKILL
	return func() { _ = os.WriteFile(dir+"/cgroup.kill", []byte("1"), 0600); cleanup() }, nil
}
