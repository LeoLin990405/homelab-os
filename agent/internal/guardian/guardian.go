// Package guardian has no dependency on the console, Docker, an HTTP listener,
// the reporting database, or mounted storage. procd owns its lifecycle.
package guardian

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"syscall"
	"time"

	"homelab-agent/internal/safeops"
	"homelab-agent/internal/sysx"
)

const (
	Budget  = "/sys/fs/cgroup/homelab-guardian"
	Runtime = "/var/run/homelab-guardian"
)

// Local, best-effort datagram. The recovery worker never waits for the console.
const RestoreSocket = Runtime + "/restored.sock"

// Testable hooks; production code uses defaults.
var (
	runtimeDir    = Runtime
	budgetDir     = Budget
	oomScorePath  = "/proc/self/oom_score_adj"
	restoreSock   = RestoreSocket
	uptimeFn      = safeops.Uptime
	probeCheckFn  = Check
	serviceExecFn = runServiceExec
)

func enter() error {
	if err := os.MkdirAll(budgetDir, 0755); err != nil {
		return err
	}
	for name, value := range map[string]string{"memory.max": "33554432", "pids.max": "32", "cpu.max": "5000 20000", "cpu.weight": "50", "memory.oom.group": "0"} {
		if err := os.WriteFile(filepath.Join(budgetDir, name), []byte(value), 0644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(budgetDir, "cgroup.procs"), []byte(strconv.Itoa(os.Getpid())), 0644); err != nil {
		return err
	}
	if err := os.WriteFile(oomScorePath, []byte("-900"), 0600); err != nil {
		return err
	}
	return os.MkdirAll(runtimeDir, 0700)
}

func mark(name, value string) error {
	return sysx.Replace(filepath.Join(runtimeDir, name), []byte(fmt.Sprintf("%d %s", uptimeFn(), value)), 0600, false)
}

func fresh(name, value string, maxAge time.Duration) bool {
	b, err := os.ReadFile(filepath.Join(runtimeDir, name))
	if err != nil {
		return false
	}
	stamp, who, _ := strings.Cut(string(b), " ")
	n, err := strconv.ParseInt(stamp, 10, 64)
	age := uptimeFn() - time.Duration(n)
	return err == nil && n > 0 && age >= 0 && age <= maxAge && who == value
}

func Alive() bool             { return fresh("alive", "ok", 4*time.Second) }
func Verified(id string) bool { return fresh("checked", id, 8*time.Second) }
func Pulse() error            { return mark("publisher", "ok") }

func publishRestore(id string) {
	fd, err := syscall.Socket(syscall.AF_UNIX, syscall.SOCK_DGRAM, 0)
	if err != nil {
		return
	}
	defer syscall.Close(fd)
	if syscall.SetNonblock(fd, true) == nil {
		_ = syscall.Sendto(fd, []byte(id), 0, &syscall.SockaddrUnix{Name: restoreSock})
	}
}

type loopState struct {
	nextRetry time.Time
	nextProbe time.Time
	wasStale  bool
}

func (ls *loopState) applyRecoverError(err error, now time.Time, contextLabel string) {
	switch {
	case errors.Is(err, safeops.ErrBusy):
		ls.nextRetry = now.Add(3 * time.Second)
	case errors.Is(err, safeops.ErrManual), errors.Is(err, safeops.ErrDrift):
		log.Printf("%s requires local review: %v", contextLabel, err)
		ls.nextRetry = now.Add(5 * time.Minute)
	default:
		log.Printf("%s: %v", contextLabel, err)
		ls.nextRetry = now.Add(10 * time.Second)
	}
}

func (ls *loopState) step(store *safeops.Store, now time.Time) error {
	stale := !fresh("publisher", "ok", 50*time.Second)
	if stale != ls.wasStale {
		log.Printf("publisher stale=%v", stale)
		ls.wasStale = stale
	}
	if !ls.nextRetry.IsZero() && !store.HasPending() {
		ls.nextRetry = time.Time{}
	}
	if now.After(ls.nextRetry) {
		if err := store.Recover(""); err != nil {
			ls.applyRecoverError(err, now, "network recovery")
		}
	}
	if err := mark("alive", "ok"); err != nil {
		return err
	}
	if store.HasPending() && now.After(ls.nextProbe) && now.After(ls.nextRetry) {
		if p, err := store.Pending(); err == nil && p.Ready {
			if probeCheckFn() {
				if err = mark("checked", p.ID); err != nil {
					return err
				}
			} else {
				_ = os.Remove(filepath.Join(runtimeDir, "checked"))
				if err = store.Recover(p.ID); err != nil {
					ls.applyRecoverError(err, now, "recovery after health failure")
				}
			}
			ls.nextProbe = now.Add(4 * time.Second)
		}
	}
	return nil
}

func runLoop(ctx context.Context, store *safeops.Store, tickInterval time.Duration) error {
	var state loopState
	for {
		if err := state.step(store, time.Now()); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(tickInterval):
		}
	}
}

func Run() error {
	runtime.GOMAXPROCS(1)
	debug.SetMemoryLimit(14 << 20)
	if err := enter(); err != nil {
		return err
	}
	store := safeops.Installed(Restore)
	store.OnRestored = publishRestore
	// Heat protection must still run if an init script blocks or can't be reloaded.
	go func() {
		defer func() {
			if recover() != nil {
				log.Fatal("watchdog thermal loop failed")
			}
		}()
		for {
			Thermal("/sys/class/hwmon", runtimeDir)
			time.Sleep(15 * time.Second)
		}
	}()
	return runLoop(context.Background(), store, time.Second)
}

func runServiceExec(ctx context.Context, name, action string, isolated bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	cmd := sysx.Command(ctx, "/etc/init.d/"+name, action)
	if isolated {
		cmd = sysx.Command(ctx, "/bin/sh", "-c", `echo 0 > /proc/self/oom_score_adj || exit 1; exec "$1" "$2"`, "restore", "/etc/init.d/"+name, action)
		release, err := sysx.PrepareJob(cmd, "restore", true)
		if err != nil {
			return err
		}
		defer release()
	}
	return cmd.Run()
}

func RunService(ctx context.Context, name, action string, isolated bool) error {
	if name != "dnsmasq" && name != "nikki" && name != "sqm" && name != "firewall" {
		return errors.New("invalid recovery service")
	}
	if action != "restart" && action != "stop" && action != "enable" && action != "disable" {
		return errors.New("invalid recovery operation")
	}
	return serviceExecFn(ctx, name, action, isolated)
}

func Reload(ctx context.Context, svc safeops.Service, isolated bool) error {
	run := func(name, op string) error { return RunService(ctx, name, op, isolated) }
	switch svc.Name {
	case "nikki":
		return run("nikki", "restart")
	case "dhcp":
		return run("dnsmasq", "restart")
	case "firewall":
		return run("firewall", "restart")
	case "sqm":
		op := "disable"
		if svc.Boot {
			op = "enable"
		}
		if err := run("sqm", op); err != nil {
			return err
		}
		if svc.Active {
			return run("sqm", "restart")
		}
		return run("sqm", "stop")
	}
	return errors.New("unknown service")
}

func Restore(svc safeops.Service) error {
	ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
	defer cancel()
	return Reload(ctx, svc, true)
}
