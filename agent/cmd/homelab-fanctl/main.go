package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	defaultSocketPath = "/var/run/homelab-fanctl.sock"
	defaultHelperPath = "/usr/local/libexec/macos-smc-fanctl"
	defaultStatePath  = "/var/lib/homelab-fanctl/state.json"
	minTTLMinutes     = 5
	maxTTLMinutes     = 120
	defaultTTLMinutes = 30
	autoTriggerAvgC   = 85.0
	autoTriggerMaxC   = 95.0
	autoReleaseAvgC   = 72.0
)

type SMCFan struct {
	ID        int     `json:"id"`
	RPM       float64 `json:"rpm"`
	MinRPM    float64 `json:"minRpm"`
	MaxRPM    float64 `json:"maxRpm"`
	TargetRPM float64 `json:"targetRpm"`
	Mode      string  `json:"mode"`
	ModeKey   string  `json:"modeKey,omitempty"`
	Duty      float64 `json:"duty"`
}

type SMCStatus struct {
	OK         bool     `json:"ok"`
	FanCount   int      `json:"fanCount"`
	CPUAvg     float64  `json:"cpuAvg"`
	CPUMax     float64  `json:"cpuMax"`
	BatteryMax float64  `json:"batteryMax"`
	Fans       []SMCFan `json:"fans"`
	Error      string   `json:"error,omitempty"`
}

type DaemonState struct {
	Policy    string `json:"policy"`    // "auto" | "boost" | "max"
	Source    string `json:"source"`    // "user" | "auto_guard" | "ttl_expired"
	ExpiresAt int64  `json:"expiresAt"` // unix ms (0 when auto)
	AutoGuard bool   `json:"autoGuard"`
	UpdatedAt int64  `json:"updatedAt"`
}

type Request struct {
	Action  string `json:"action"` // "status" | "set" | "auto_guard"
	Mode    string `json:"mode,omitempty"`
	TTLMin  int    `json:"ttlMin,omitempty"`
	Enabled *bool  `json:"enabled,omitempty"`
}

type Response struct {
	OK        bool        `json:"ok"`
	Daemon    bool        `json:"daemon"`
	State     DaemonState `json:"state"`
	SMC       *SMCStatus  `json:"smc,omitempty"`
	Error     string      `json:"error,omitempty"`
	Remaining int         `json:"remainingSec,omitempty"`
}

type Controller struct {
	mu          sync.Mutex
	helperPath  string
	statePath   string
	state       DaemonState
	hotStreak   int
	coolStreak  int
	execCommand func(ctx context.Context, args ...string) ([]byte, error)
}

func newController(helperPath, statePath string) *Controller {
	c := &Controller{
		helperPath: helperPath,
		statePath:  statePath,
		state:      DaemonState{Policy: "auto", Source: "startup", UpdatedAt: time.Now().UnixMilli()},
		execCommand: func(ctx context.Context, args ...string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, helperPath, args...)
			return cmd.CombinedOutput()
		},
	}
	c.loadState()
	return c
}

func (c *Controller) loadState() {
	if c.statePath == "" {
		return
	}
	raw, err := os.ReadFile(c.statePath)
	if err != nil {
		return
	}
	var saved DaemonState
	if json.Unmarshal(raw, &saved) == nil {
		c.state.AutoGuard = saved.AutoGuard
	}
}

func (c *Controller) persistStateLocked() {
	if c.statePath == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(c.statePath), 0o750)
	raw, err := json.MarshalIndent(c.state, "", "  ")
	if err != nil {
		return
	}
	tmp := c.statePath + ".tmp"
	if os.WriteFile(tmp, raw, 0o640) == nil {
		_ = os.Rename(tmp, c.statePath)
	}
}

func (c *Controller) readSMC(ctx context.Context) (*SMCStatus, error) {
	out, err := c.execCommand(ctx, "status")
	if err != nil {
		return nil, fmt.Errorf("smc status failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	var st SMCStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, fmt.Errorf("parse smc status: %w", err)
	}
	return &st, nil
}

func clampTTL(ttl int) int {
	if ttl <= 0 {
		return defaultTTLMinutes
	}
	if ttl < minTTLMinutes {
		return minTTLMinutes
	}
	if ttl > maxTTLMinutes {
		return maxTTLMinutes
	}
	return ttl
}

func (c *Controller) SetMode(ctx context.Context, mode string, ttlMin int, source string) Response {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != "auto" && mode != "boost" && mode != "max" {
		return Response{OK: false, Daemon: true, Error: "invalid mode (allowed: auto, boost, max)"}
	}
	ttl := clampTTL(ttlMin)

	c.mu.Lock()
	defer c.mu.Unlock()

	out, err := c.execCommand(ctx, "set", mode)
	if err != nil {
		return Response{OK: false, Daemon: true, State: c.state, Error: fmt.Sprintf("apply %s failed: %s", mode, strings.TrimSpace(string(out)))}
	}
	var smc SMCStatus
	if uErr := json.Unmarshal(out, &smc); uErr != nil {
		log.Printf("fanctl parse smc status warn: %v", uErr)
	}

	now := time.Now()
	c.state.Policy = mode
	c.state.Source = source
	c.state.UpdatedAt = now.UnixMilli()
	if mode == "auto" {
		c.state.ExpiresAt = 0
		c.coolStreak = 0
	} else {
		c.state.ExpiresAt = now.Add(time.Duration(ttl) * time.Minute).UnixMilli()
	}
	c.persistStateLocked()
	return c.buildResponseLocked(&smc)
}

func (c *Controller) SetAutoGuard(enabled bool) Response {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state.AutoGuard = enabled
	c.state.UpdatedAt = time.Now().UnixMilli()
	c.hotStreak = 0
	c.coolStreak = 0
	c.persistStateLocked()
	return c.buildResponseLocked(nil)
}

func (c *Controller) Status(ctx context.Context) Response {
	smc, err := c.readSMC(ctx)
	c.mu.Lock()
	defer c.mu.Unlock()
	resp := c.buildResponseLocked(smc)
	if err != nil {
		resp.OK = false
		resp.Error = err.Error()
	}
	return resp
}

func (c *Controller) buildResponseLocked(smc *SMCStatus) Response {
	rem := 0
	if c.state.Policy != "auto" && c.state.ExpiresAt > 0 {
		diff := time.Until(time.UnixMilli(c.state.ExpiresAt))
		if diff > 0 {
			rem = int(diff.Seconds())
		}
	}
	return Response{
		OK:        true,
		Daemon:    true,
		State:     c.state,
		SMC:       smc,
		Remaining: rem,
	}
}

func (c *Controller) Tick(ctx context.Context) {
	c.mu.Lock()
	policy := c.state.Policy
	expiresAt := c.state.ExpiresAt
	source := c.state.Source
	autoGuard := c.state.AutoGuard
	c.mu.Unlock()

	// 1. Mandatory TTL watchdog: always return to macOS Auto when TTL expires.
	if policy != "auto" && expiresAt > 0 && time.Now().UnixMilli() >= expiresAt {
		log.Printf("fanctl watchdog: TTL expired for %s, returning to auto", policy)
		_ = c.SetMode(ctx, "auto", 0, "ttl_expired")
		return
	}

	// 2. Optional Auto-Thermal Guard: auto-boost on sustained >=85C, release after 3m <72C.
	if !autoGuard {
		return
	}
	smc, err := c.readSMC(ctx)
	if err != nil || smc == nil || smc.CPUAvg <= 0 {
		return
	}

	c.mu.Lock()
	if c.state.Policy == "auto" {
		if smc.CPUAvg >= autoTriggerAvgC || smc.CPUMax >= autoTriggerMaxC {
			c.hotStreak++
		} else {
			c.hotStreak = 0
		}
		shouldBoost := c.hotStreak >= 2
		if shouldBoost {
			c.hotStreak = 0
		}
		c.mu.Unlock()
		if shouldBoost {
			log.Printf("fanctl auto_guard: sustained high temp (avg=%.1fC max=%.1fC), engaging boost 30m", smc.CPUAvg, smc.CPUMax)
			_ = c.SetMode(ctx, "boost", 30, "auto_guard")
		}
		return
	}
	if source == "auto_guard" {
		if smc.CPUAvg < autoReleaseAvgC {
			c.coolStreak++
		} else {
			c.coolStreak = 0
		}
		shouldRelease := c.coolStreak >= 18
		if shouldRelease {
			c.coolStreak = 0
		}
		c.mu.Unlock()
		if shouldRelease {
			log.Printf("fanctl auto_guard: cooled down (avg=%.1fC), releasing to auto", smc.CPUAvg)
			_ = c.SetMode(ctx, "auto", 0, "auto_guard_cool")
		}
		return
	}
	c.mu.Unlock()
}

func (c *Controller) handleConn(conn net.Conn) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("fanctl handleConn panic recovered: %v", r)
		}
	}()
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	scanner := bufio.NewScanner(conn)
	if !scanner.Scan() {
		return
	}
	var req Request
	var resp Response
	if err := json.Unmarshal(scanner.Bytes(), &req); err != nil {
		resp = Response{OK: false, Daemon: true, Error: "invalid json request"}
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		switch req.Action {
		case "", "status":
			resp = c.Status(ctx)
		case "set":
			resp = c.SetMode(ctx, req.Mode, req.TTLMin, "user")
		case "auto_guard":
			if req.Enabled == nil {
				resp = Response{OK: false, Daemon: true, Error: "missing enabled boolean"}
			} else {
				resp = c.SetAutoGuard(*req.Enabled)
			}
		default:
			resp = Response{OK: false, Daemon: true, Error: "unknown action"}
		}
	}
	raw, _ := json.Marshal(resp)
	_, _ = conn.Write(append(raw, '\n'))
}

func runClient(socketPath string, req Request) int {
	conn, err := net.DialTimeout("unix", socketPath, 3*time.Second)
	if err != nil {
		out, _ := json.Marshal(Response{OK: false, Daemon: false, Error: err.Error()})
		fmt.Println(string(out))
		return 1
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(8 * time.Second))
	raw, _ := json.Marshal(req)
	if _, err := conn.Write(append(raw, '\n')); err != nil {
		out, _ := json.Marshal(Response{OK: false, Daemon: false, Error: err.Error()})
		fmt.Println(string(out))
		return 1
	}
	sc := bufio.NewScanner(conn)
	if sc.Scan() {
		fmt.Println(sc.Text())
		return 0
	}
	return 1
}

func main() {
	socketPath := flag.String("socket", defaultSocketPath, "Unix domain socket path")
	helperPath := flag.String("helper", defaultHelperPath, "Path to macos-smc-fanctl binary")
	statePath := flag.String("state", defaultStatePath, "Persistent daemon state JSON path")
	socketGroup := flag.String("group", "staff", "Group owning the Unix socket (0660)")
	flag.Parse()

	args := flag.Args()
	if len(args) > 0 && args[0] != "daemon" {
		switch args[0] {
		case "status":
			os.Exit(runClient(*socketPath, Request{Action: "status"}))
		case "set":
			if len(args) < 2 {
				fmt.Fprintln(os.Stderr, "usage: homelab-fanctl set <auto|boost|max> [ttlMin]")
				os.Exit(2)
			}
			ttl := defaultTTLMinutes
			if len(args) >= 3 {
				if n, err := strconv.Atoi(args[2]); err == nil {
					ttl = n
				}
			}
			os.Exit(runClient(*socketPath, Request{Action: "set", Mode: args[1], TTLMin: ttl}))
		case "auto-guard":
			if len(args) < 2 {
				fmt.Fprintln(os.Stderr, "usage: homelab-fanctl auto-guard <on|off>")
				os.Exit(2)
			}
			en := args[1] == "on" || args[1] == "true" || args[1] == "1"
			os.Exit(runClient(*socketPath, Request{Action: "auto_guard", Enabled: &en}))
		default:
			fmt.Fprintln(os.Stderr, "usage: homelab-fanctl [daemon | status | set <auto|boost|max> [ttlMin] | auto-guard <on|off>]")
			os.Exit(2)
		}
	}

	ctrl := newController(*helperPath, *statePath)
	_ = os.Remove(*socketPath)
	ln, err := net.Listen("unix", *socketPath)
	if err != nil {
		log.Fatalf("listen %s: %v", *socketPath, err)
	}
	defer func() {
		_ = ln.Close()
		_ = os.Remove(*socketPath)
	}()

	if grp, err := user.LookupGroup(*socketGroup); err == nil {
		if gid, err := strconv.Atoi(grp.Gid); err == nil {
			_ = os.Chown(*socketPath, 0, gid)
		}
	}
	if err := os.Chmod(*socketPath, 0o660); err != nil {
		log.Printf("chmod socket warn: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	// Always return fans to macOS Auto on clean shutdown.
	defer func() {
		resetCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = ctrl.SetMode(resetCtx, "auto", 0, "shutdown")
	}()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("fanctl watchdog panic recovered: %v", r)
			}
		}()
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				tCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
				ctrl.Tick(tCtx)
				cancel()
			}
		}
	}()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				log.Printf("fanctl shutdown watcher panic recovered: %v", r)
			}
		}()
		<-ctx.Done()
		_ = ln.Close()
	}()

	log.Printf("homelab-fanctl daemon listening on %s (helper=%s)", *socketPath, *helperPath)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) || ctx.Err() != nil {
				return
			}
			continue
		}
		go ctrl.handleConn(conn)
	}
}
