package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
)

const (
	managedJobsMaxHistory = 60
	managedJobTimeout     = 90 * time.Second
	managedJobMaxTimeout  = 1800 * time.Second
	managedJobMaxOutBytes = 64 << 10
)

type computeActiveProc struct {
	HostID   string   `json:"hostId,omitempty"`
	HostName string   `json:"hostName,omitempty"`
	PID      int      `json:"pid"`
	Name     string   `json:"name"`
	Category string   `json:"category"` // "compile" | "agent" | "inference" | "workload"
	CPUPct   float64  `json:"cpuPct"`
	MemPct   float64  `json:"memPct"`
	TempC    *float64 `json:"tempC,omitempty"`
}

type computeNodeCapacity struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Role        string              `json:"role,omitempty"`
	Group       string              `json:"group,omitempty"`
	OS          string              `json:"os,omitempty"`
	Online      bool                `json:"online"`
	PowerMode   string              `json:"powerMode,omitempty"`
	Cores       int                 `json:"cores"`
	Load1       *float64            `json:"load1,omitempty"`
	LoadRatio   float64             `json:"loadRatio"`
	MemTotalGB  float64             `json:"memTotalGb"`
	MemUsedGB   float64             `json:"memUsedGb"`
	MemAvailGB  float64             `json:"memAvailGb"`
	TempC          *float64               `json:"tempC,omitempty"`
	MaxTempC       *float64               `json:"maxTempC,omitempty"`
	BatteryPct     *int                   `json:"batteryPct,omitempty"`
	SpinningHDDs   bool                   `json:"spinningHdds,omitempty"`
	Locked         *bool                  `json:"locked,omitempty"`
	Status         string                 `json:"status"` // "idle" | "busy" | "hot" | "standby" | "offline"
	IdleScore      int                    `json:"idleScore"`
	Reasons        []string               `json:"reasons"`
	Tools          []string               `json:"tools,omitempty"`
	MaxSlots       int                    `json:"maxSlots"`
	UsedSlots      int                    `json:"usedSlots"`
	FreeSlots      int                    `json:"freeSlots"`
	ReservedMemGB  float64                `json:"reservedMemGb"`
	RemainingMemGB float64                `json:"remainingMemGb"`
	CanAccept      []string               `json:"canAccept,omitempty"`
	ActiveTasks    []ScheduledTaskSummary `json:"activeTasks,omitempty"`
	ActiveProcs    []computeActiveProc    `json:"activeProcs"`
}

type ManagedJob struct {
	ID         string `json:"id"`
	Host       string `json:"host"`
	HostName   string `json:"hostName,omitempty"`
	Label      string `json:"label,omitempty"`
	Cmd        string `json:"cmd"`
	Cwd        string `json:"cwd,omitempty"`
	Actor      string `json:"actor,omitempty"`
	TaskID     string `json:"taskId,omitempty"`
	LeaseID    string `json:"leaseId,omitempty"`
	TimeoutSec int    `json:"timeoutSec,omitempty"`
	Status     string `json:"status"` // "running" | "ok" | "error" | "cancelled"
	ExitCode   int    `json:"exitCode"`
	Stdout     string `json:"stdout,omitempty"`
	Stderr     string `json:"stderr,omitempty"`
	Error      string `json:"error,omitempty"`
	StartedAt  int64  `json:"startedAt"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

type managedJobStore struct {
	mu        sync.Mutex
	loadedDir string
	jobs      []ManagedJob
	cancels   map[string]context.CancelFunc
}

var globalJobStore = &managedJobStore{
	cancels: make(map[string]context.CancelFunc),
}

func (s *managedJobStore) ensureLoadedLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" || s.loadedDir == dir {
		return
	}
	s.loadedDir = dir
	s.jobs = nil
	raw, err := os.ReadFile(filepath.Join(dir, "jobs-history.json"))
	if err != nil || len(raw) == 0 {
		return
	}
	var loaded []ManagedJob
	if err := json.Unmarshal(raw, &loaded); err != nil {
		log.Printf("jobs: failed to parse jobs-history.json: %v", err)
		return
	}
	for i := range loaded {
		if loaded[i].Status == "running" {
			loaded[i].Status = "error"
			loaded[i].Error = "interrupted by hub restart"
		}
	}
	if len(loaded) > managedJobsMaxHistory {
		loaded = loaded[len(loaded)-managedJobsMaxHistory:]
	}
	s.jobs = loaded
}

func (s *managedJobStore) persistLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return
	}
	raw, err := json.Marshal(s.jobs)
	if err != nil {
		log.Printf("jobs: marshal failed: %v", err)
		return
	}
	if err := atomicWriteFile(filepath.Join(dir, "jobs-history.json"), raw, 0o600); err != nil {
		log.Printf("jobs: persist failed: %v", err)
	}
}

func (s *managedJobStore) list(dataDir string) []ManagedJob {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	out := make([]ManagedJob, 0, len(s.jobs))
	for i := len(s.jobs) - 1; i >= 0; i-- {
		out = append(out, s.jobs[i])
	}
	return out
}

func (s *managedJobStore) addRunning(dataDir string, job ManagedJob, cancel context.CancelFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	s.jobs = append(s.jobs, job)
	if len(s.jobs) > managedJobsMaxHistory {
		s.jobs = s.jobs[len(s.jobs)-managedJobsMaxHistory:]
	}
	s.cancels[job.ID] = cancel
	s.persistLocked(dataDir)
}

func (s *managedJobStore) finish(dataDir, id, status string, exitCode int, stdout, stderr, errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cancels, id)
	now := time.Now().UnixMilli()
	for i := range s.jobs {
		if s.jobs[i].ID != id {
			continue
		}
		if s.jobs[i].Status == "cancelled" {
			status = "cancelled"
		}
		s.jobs[i].Status = status
		s.jobs[i].ExitCode = exitCode
		s.jobs[i].Stdout = capJobText(stdout)
		s.jobs[i].Stderr = capJobText(stderr)
		s.jobs[i].Error = strings.TrimSpace(errMsg)
		s.jobs[i].FinishedAt = now
		s.jobs[i].DurationMs = max(int64(0), now-s.jobs[i].StartedAt)
		break
	}
	s.persistLocked(dataDir)
}

func (s *managedJobStore) cancel(dataDir, id string) (ManagedJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	for i := range s.jobs {
		if s.jobs[i].ID != id {
			continue
		}
		if fn, ok := s.cancels[id]; ok {
			fn()
			delete(s.cancels, id)
		}
		if s.jobs[i].Status == "running" {
			now := time.Now().UnixMilli()
			s.jobs[i].Status = "cancelled"
			s.jobs[i].FinishedAt = now
			s.jobs[i].DurationMs = max(int64(0), now-s.jobs[i].StartedAt)
			s.persistLocked(dataDir)
		}
		return s.jobs[i], true
	}
	return ManagedJob{}, false
}

func capJobText(s string) string {
	if len(s) > managedJobMaxOutBytes {
		return s[:managedJobMaxOutBytes] + "\n...[truncated at 64KB]"
	}
	return s
}

func (s *managedJobStore) get(dataDir, id string) (ManagedJob, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	for i := range s.jobs {
		if s.jobs[i].ID == id {
			return s.jobs[i], true
		}
	}
	return ManagedJob{}, false
}

func newManagedJobID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "job_" + hex.EncodeToString(b[:])
}

func isNonComputeNode(fn config.FleetNodeConfig, osName string) bool {
	if strings.Contains(strings.TrimSpace(fn.Host), ":") {
		return true
	}
	g := strings.TrimSpace(fn.Group)
	if g == "路由与网络" || g == "家庭终端与手机" {
		return true
	}
	lowGroup := strings.ToLower(g)
	if strings.Contains(lowGroup, "router") || strings.Contains(lowGroup, "phone") {
		return true
	}
	if osName == "openwrt" {
		return true
	}
	for _, t := range []string{"modem", "switch", "ap", "router", "ilo", "service", "phone", "mobile", "iot"} {
		if nodeHasTag(fn.Tags, t) {
			return true
		}
	}
	return false
}

func isEphemeralProbeProc(p model.SpokeHostProc, loadRatio float64) bool {
	low := strings.ToLower(strings.TrimSpace(p.Name))
	if slash := strings.LastIndexAny(low, `/\`); slash >= 0 {
		low = low[slash+1:]
	}
	low = strings.TrimSuffix(low, ".exe")
	isGenericPython := low == "python" || low == "python3" || strings.HasPrefix(low, "python3.")
	// Remote SSH telemetry collector runs `python3 - <<'PY'` which briefly spikes
	// 20-60% CPU with <2% RAM while capturing `ps` output on an otherwise idle host.
	return isGenericPython && p.MemPct < 2.0 && loadRatio < 0.20
}

func classifyComputeProc(name string) (string, bool) {
	low := strings.ToLower(strings.TrimSpace(name))
	if slash := strings.LastIndexAny(low, `/\`); slash >= 0 {
		low = low[slash+1:]
	}
	low = strings.TrimSuffix(low, ".exe")
	for _, kw := range []string{"ollama", "llama", "mlx"} {
		if strings.Contains(low, kw) {
			return "inference", true
		}
	}
	for _, kw := range []string{"claude", "codex"} {
		if strings.Contains(low, kw) {
			return "agent", true
		}
	}
	for _, kw := range []string{"rustc", "cargo", "gcc", "g++", "clang", "cmake", "make", "vite", "tsc"} {
		if strings.Contains(low, kw) {
			return "compile", true
		}
	}
	if low == "go" || strings.HasPrefix(low, "go1.") {
		return "compile", true
	}
	for _, kw := range []string{"pytest", "python", "node", "ffmpeg", "uv"} {
		if low == kw || strings.HasPrefix(low, kw) {
			return "workload", true
		}
	}
	return "", false
}

func scoreComputeNode(n *computeNodeCapacity, isMac bool) {
	if !n.Online {
		n.IdleScore = 0
		if n.PowerMode == "on-demand" {
			n.Status = "standby"
			n.Reasons = []string{"On-demand standby"}
		} else {
			n.Status = "offline"
			n.Reasons = []string{"Node offline"}
		}
		return
	}
	tempHot := 72.0
	if isMac {
		tempHot = 82.0
	}
	hasTelemetry := n.MemTotalGB > 0 && (n.Load1 != nil || n.OS == "windows")
	isHot := (n.TempC != nil && *n.TempC >= tempHot) || n.LoadRatio >= 0.85
	memAvailPct := 0.0
	if n.MemTotalGB > 0 {
		memAvailPct = n.MemAvailGB / n.MemTotalGB
	}
	isHeavyIdle := hasTelemetry && !isHot && n.LoadRatio < 0.35 && n.MemAvailGB >= 4.0
	isLightIdle := hasTelemetry && !isHot && n.LoadRatio < 0.30 && memAvailPct >= 0.45 && n.MemAvailGB >= 0.4 && len(n.ActiveProcs) == 0
	isIdle := isHeavyIdle || isLightIdle

	score := 100 - int(n.LoadRatio*45.0)
	if n.MemTotalGB > 0 {
		score -= int((n.MemUsedGB / n.MemTotalGB) * 25.0)
		if n.MemTotalGB < 1.5 {
			score -= 18
		} else if n.MemTotalGB < 4.0 {
			score -= 10
		}
	}
	if n.TempC != nil && *n.TempC > 55 {
		score -= int((*n.TempC - 55.0) * 1.2)
	}
	score -= len(n.ActiveProcs) * 8
	if n.Locked != nil && *n.Locked {
		score -= 5
	}
	var reasons []string
	switch {
	case isHot:
		n.Status = "hot"
		if score > 25 {
			score = 25
		}
		if n.TempC != nil && *n.TempC >= tempHot {
			reasons = append(reasons, fmt.Sprintf("High temp %.0fC", *n.TempC))
		}
		if n.LoadRatio >= 0.85 {
			reasons = append(reasons, fmt.Sprintf("Saturated load %.2fx", n.LoadRatio))
		}
	case !hasTelemetry:
		n.Status = "unmonitored"
		if score > 45 {
			score = 45
		}
		if n.MemTotalGB == 0 {
			reasons = append(reasons, "No RAM telemetry")
		} else {
			reasons = append(reasons, "No load telemetry")
		}
	case isIdle:
		n.Status = "idle"
		reasons = append(reasons, fmt.Sprintf("Low load %.2fx", n.LoadRatio))
		if n.MemAvailGB >= 4.0 {
			reasons = append(reasons, fmt.Sprintf("%.1f GB RAM free", n.MemAvailGB))
		} else {
			reasons = append(reasons, fmt.Sprintf("Lightweight idle %.1f GB free", n.MemAvailGB))
		}
	default:
		n.Status = "busy"
		if score > 65 {
			score = 65
		}
		if n.LoadRatio >= 0.35 {
			reasons = append(reasons, fmt.Sprintf("Active load %.2fx", n.LoadRatio))
		}
		if n.MemTotalGB > 0 && n.MemAvailGB < 4.0 && memAvailPct < 0.45 {
			reasons = append(reasons, fmt.Sprintf("Low free RAM %.1f GB", n.MemAvailGB))
		}
		if len(reasons) == 0 {
			reasons = append(reasons, "Active workload")
		}
	}
	if len(n.ActiveProcs) > 0 {
		reasons = append(reasons, fmt.Sprintf("%d heavy proc(s)", len(n.ActiveProcs)))
	}
	n.IdleScore = max(0, min(100, score))
	n.Reasons = reasons
}

func buildComputeNodeItem(
	fn config.FleetNodeConfig,
	osName string,
	hd model.SpokeHostDetail,
	ft FleetNodeTelemetry,
	hasFleet bool,
	rawOnline bool,
	hasRawFleet bool,
	op model.SpokeOpsHost,
	hasOp bool,
	th model.SpokeThermalHost,
	hasTh bool,
) (computeNodeCapacity, []computeActiveProc) {
	id := strings.ToLower(strings.TrimSpace(fn.ID))
	cores := hd.Cores
	if cores <= 0 {
		cores = 4
	}
	var load1 *float64
	if hasFleet && ft.Load1 != nil {
		v := round2(*ft.Load1)
		load1 = &v
	} else if hd.Load1 > 0 {
		v := round2(hd.Load1)
		load1 = &v
	}
	loadRatio := 0.0
	if load1 != nil {
		loadRatio = round2(*load1 / float64(cores))
	}
	var memTot, memUsed float64
	if hasFleet && ft.MemTotalGB != nil && *ft.MemTotalGB > 0 {
		memTot = round1(*ft.MemTotalGB)
		if ft.MemUsedGB != nil {
			memUsed = round1(*ft.MemUsedGB)
		}
	} else if hd.MemTotalGB > 0 {
		memTot = round1(hd.MemTotalGB)
		memUsed = round1(hd.MemUsedGB)
	}
	memAvail := round1(max(0.0, memTot-memUsed))

	isMac := isMacOSString(osName) || (hasTh && strings.Contains(strings.ToLower(th.Driver), "applesmc"))
	var tempC, maxTempC *float64
	if hasFleet && ft.TempC != nil {
		v := round1(*ft.TempC)
		tempC = &v
	} else if hasTh {
		if isMac && th.CPUAvgC != nil {
			v := round1(*th.CPUAvgC)
			tempC = &v
		} else if th.CPUMaxC != nil {
			v := round1(*th.CPUMaxC)
			tempC = &v
		}
	}
	if hasFleet && ft.MaxTempC != nil {
		v := round1(*ft.MaxTempC)
		maxTempC = &v
	} else if hasTh && th.CPUMaxC != nil {
		v := round1(*th.CPUMaxC)
		maxTempC = &v
	}

	name := strings.TrimSpace(fn.Name)
	if name == "" {
		name = id
	}
	var locked *bool
	if hasOp {
		locked = op.Locked
	}
	online := (hasFleet && ft.Online) || (hasOp && op.SSHOk)
	if hasRawFleet {
		online = rawOnline
	}
	procs := make([]computeActiveProc, 0)
	if online {
		for _, p := range hd.TopProcs {
			if p.CPUPct < 12 && p.MemPct < 10 {
				continue
			}
			if isEphemeralProbeProc(p, loadRatio) {
				continue
			}
			if cat, ok := classifyComputeProc(p.Name); ok {
				procs = append(procs, computeActiveProc{
					HostID: id, HostName: name, PID: p.PID, Name: p.Name,
					Category: cat, CPUPct: round1(p.CPUPct), MemPct: round1(p.MemPct), TempC: tempC,
				})
			}
		}
	}
	powerMode := strings.ToLower(strings.TrimSpace(fn.PowerMode))
	if powerMode == "" && strings.TrimSpace(fn.SleepMethod) != "" {
		powerMode = "on-demand"
	}
	hasHDDs := false
	for _, d := range hd.Disks {
		if strings.EqualFold(strings.TrimSpace(d.Kind), "hdd") {
			hasHDDs = true
			break
		}
	}
	if !hasHDDs && (nodeHasTag(fn.Tags, "cold-backup") || (nodeHasTag(fn.Tags, "nas") && !nodeHasTag(fn.Tags, "all-flash"))) {
		hasHDDs = true
	}
	item := computeNodeCapacity{
		ID: id, Name: name, Role: strings.TrimSpace(fn.Role), Group: strings.TrimSpace(fn.Group),
		OS: osName, Online: online,
		PowerMode: powerMode,
		Cores: cores, Load1: load1, LoadRatio: loadRatio,
		MemTotalGB: memTot, MemUsedGB: memUsed, MemAvailGB: memAvail,
		TempC: tempC, MaxTempC: maxTempC, BatteryPct: hd.BatteryPct, SpinningHDDs: hasHDDs, Locked: locked,
		Tools: normalizeToolList(hd.Tools), ActiveProcs: procs,
	}
	scoreComputeNode(&item, isMac)
	return item, procs
}

func collectComputeNodesRaw(a *Agent) ([]computeNodeCapacity, []computeActiveProc) {
	site := a.siteConfig()
	fleetMap, hostMap, opsMap := snapshotTerminalMaps(a)
	rawOnlineMap := snapshotRawFleetOnline(a)
	a.cache.mu.RLock()
	spoke := a.cache.spoke.WithFreshness(time.Now())
	a.cache.mu.RUnlock()

	thermalMap := make(map[string]model.SpokeThermalHost)
	if spoke != nil {
		for _, th := range spoke.Thermal {
			if k := strings.ToLower(strings.TrimSpace(th.Host)); k != "" {
				thermalMap[k] = th
			}
		}
	}

	nodes := make([]computeNodeCapacity, 0, len(site.FleetNodes))
	activeJobs := make([]computeActiveProc, 0, 8)
	for _, fn := range site.FleetNodes {
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		if id == "" || isSiteHostBlocked(site, id) {
			continue
		}
		hd := hostMap[id]
		osName := normalizeTerminalOS(fn.OS, hd.OS)
		if isNonComputeNode(fn, osName) {
			continue
		}
		ft, hasFleet := fleetMap[id]
		rawOnline, hasRawFleet := rawOnlineMap[id]
		op, hasOp := opsMap[id]
		th, hasTh := thermalMap[id]
		item, procs := buildComputeNodeItem(fn, osName, hd, ft, hasFleet, rawOnline, hasRawFleet, op, hasOp, th, hasTh)
		activeJobs = append(activeJobs, procs...)
		nodes = append(nodes, item)
	}
	return nodes, activeJobs
}

func buildComputeCapacityPayload(a *Agent, osFilter string, minMemGB float64, needTools []string, needSlots int) map[string]any {
	osFilter = strings.ToLower(strings.TrimSpace(osFilter))
	wantTools := normalizeToolList(needTools)

	rawNodes, activeJobs := collectComputeNodesRaw(a)
	enrichedAll, schedSnap := globalComputeScheduler.EnrichNodesAndSnapshot(a.life.cfg.DataDir, rawNodes)

	nodes := make([]computeNodeCapacity, 0, len(enrichedAll))
	summary := map[string]int{"total": 0, "online": 0, "idle": 0, "busy": 0, "hot": 0, "standby": 0, "unmonitored": 0}
	for _, item := range enrichedAll {
		if osFilter != "" && item.OS != osFilter {
			continue
		}
		if minMemGB > 0 && item.RemainingMemGB < minMemGB {
			continue
		}
		if len(wantTools) > 0 && !nodeHasAllTools(item.Tools, wantTools) {
			continue
		}
		if needSlots > 0 && item.FreeSlots < needSlots {
			continue
		}
		summary["total"]++
		if item.Online {
			summary["online"]++
		}
		if item.Status != "offline" {
			summary[item.Status]++
		}
		nodes = append(nodes, item)
	}

	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].IdleScore != nodes[j].IdleScore {
			return nodes[i].IdleScore > nodes[j].IdleScore
		}
		if nodes[i].FreeSlots != nodes[j].FreeSlots {
			return nodes[i].FreeSlots > nodes[j].FreeSlots
		}
		if nodes[i].RemainingMemGB != nodes[j].RemainingMemGB {
			return nodes[i].RemainingMemGB > nodes[j].RemainingMemGB
		}
		return nodes[i].ID < nodes[j].ID
	})
	sort.Slice(activeJobs, func(i, j int) bool { return activeJobs[i].CPUPct > activeJobs[j].CPUPct })

	recommended := make([]computeNodeCapacity, 0, 3)
	for _, n := range nodes {
		if n.Status == "idle" && n.FreeSlots > 0 && n.RemainingMemGB >= 4.0 && n.BatteryPct == nil && !n.SpinningHDDs {
			recommended = append(recommended, n)
			if len(recommended) >= 3 {
				break
			}
		}
	}
	if len(recommended) < 3 {
		for _, n := range nodes {
			if n.Status == "idle" && n.FreeSlots > 0 && !slices.ContainsFunc(recommended, func(r computeNodeCapacity) bool { return r.ID == n.ID }) {
				recommended = append(recommended, n)
				if len(recommended) >= 3 {
					break
				}
			}
		}
	}

	return map[string]any{
		"ok":          true,
		"generatedAt": time.Now().UnixMilli(),
		"summary":     summary,
		"recommended": recommended,
		"nodes":       nodes,
		"activeJobs":  activeJobs,
		"managedJobs": globalJobStore.list(a.life.cfg.DataDir),
		"scheduler":   schedSnap,
	}
}

func (h servicesRoutes) handleV2ComputeCapacity(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	osFilter := strings.ToLower(strings.TrimSpace(q.Get("os")))
	minMemGB, _ := strconv.ParseFloat(strings.TrimSpace(q.Get("minMemGb")), 64)
	needSlots, _ := strconv.Atoi(strings.TrimSpace(q.Get("needSlots")))
	var needTools []string
	if raw := strings.TrimSpace(q.Get("tools")); raw != "" {
		needTools = strings.Split(raw, ",")
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, buildComputeCapacityPayload(h.a, osFilter, minMemGB, needTools, needSlots))
}

func (h servicesRoutes) handleV2Jobs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"ok":   true,
		"jobs": globalJobStore.list(h.a.life.cfg.DataDir),
	})
}

func (h servicesRoutes) handleV2JobsGet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "id is required")
		return
	}
	job, ok := globalJobStore.get(h.a.life.cfg.DataDir, id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, httpx.CodeNotFound, "job not found")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "job": job})
}

func completeBoundTask(a *Agent, dataDir string, job ManagedJob, status string, exitCode int, errMsg string) {
	if strings.TrimSpace(job.TaskID) == "" || strings.TrimSpace(job.LeaseID) == "" {
		return
	}
	tStatus := "done"
	switch status {
	case "cancelled":
		tStatus = "cancelled"
	case "error":
		tStatus = "failed"
	}
	sum := fmt.Sprintf("managed job %s finished (%s, exit=%d)", job.ID, status, exitCode)
	if errMsg != "" {
		sum += ": " + errMsg
	}
	nodes, _ := collectComputeNodesRaw(a)
	_, _ = globalComputeScheduler.Complete(dataDir, TaskCompleteInput{
		TaskID: job.TaskID, LeaseID: job.LeaseID, Status: tStatus,
		ExitCode: &exitCode, Summary: sum,
	}, nodes)
}

func runManagedJobWorker(a *Agent, dataDir string, job ManagedJob, localGw bool, jobCtx context.Context, cancel context.CancelFunc) {
	defer recoverTask("job.run")
	defer cancel()
	if localGw {
		res := runLocalGatewayShell(jobCtx, job.Cmd, job.Cwd)
		status := "ok"
		errMsg := ""
		if errors.Is(jobCtx.Err(), context.Canceled) {
			status = "cancelled"
		} else if !res.OK {
			status = "error"
		}
		globalJobStore.finish(dataDir, job.ID, status, res.ExitCode, res.Stdout, res.Stderr, errMsg)
		completeBoundTask(a, dataDir, job, status, res.ExitCode, errMsg)
		return
	}
	args := map[string]any{"host": job.Host, "cmd": job.Cmd}
	if job.Cwd != "" {
		args["cwd"] = job.Cwd
	}
	rec, err := a.actionBus().Dispatch(jobCtx, "terminal.exec", args, job.Actor)
	if err != nil {
		status := "error"
		if errors.Is(jobCtx.Err(), context.Canceled) {
			status = "cancelled"
		}
		globalJobStore.finish(dataDir, job.ID, status, -1, "", "", err.Error())
		completeBoundTask(a, dataDir, job, status, -1, err.Error())
		return
	}
	var out terminalExecResponse
	if len(rec.Result) > 0 {
		if uErr := json.Unmarshal(rec.Result, &out); uErr != nil {
			out = terminalExecResponse{OK: true, Stdout: string(rec.Result)}
		}
	}
	status := "ok"
	if !out.OK || out.ExitCode != 0 {
		status = "error"
	}
	globalJobStore.finish(dataDir, job.ID, status, out.ExitCode, out.Stdout, out.Stderr, "")
	completeBoundTask(a, dataDir, job, status, out.ExitCode, "")
}

func startManagedJob(a *Agent, rawHost, rawCmd, rawLabel, rawCwd, actorLabel string) (ManagedJob, int, string, error) {
	return startManagedJobWithOpts(a, rawHost, rawCmd, rawLabel, rawCwd, actorLabel, 0, "", "")
}

func startManagedJobWithOpts(a *Agent, rawHost, rawCmd, rawLabel, rawCwd, actorLabel string, timeoutSec int, taskID, leaseID string) (ManagedJob, int, string, error) {
	host := strings.ToLower(strings.TrimSpace(rawHost))
	cmdStr := strings.TrimSpace(rawCmd)
	cwd := strings.TrimSpace(rawCwd)
	label := strings.TrimSpace(rawLabel)
	if host == "" {
		return ManagedJob{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("host is required")
	}
	site := a.siteConfig()
	if isSiteHostBlocked(site, host) {
		a.recordAudit("controlplane", "warn", "managed job blocked by isolation policy", map[string]string{
			"host": host, "actor": actorLabel, "status": "blocked",
		})
		return ManagedJob{}, http.StatusForbidden, httpx.CodeForbidden, errors.New("host is blocked by Homelab isolation policy")
	}
	if cmdStr == "" || len(cmdStr) > terminalMaxCmdLen || strings.ContainsAny(cmdStr, "\r\n") {
		return ManagedJob{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("single-line cmd (1-512 chars) is required")
	}
	if cwd != "" && (len(cwd) > terminalMaxCwdLen || strings.ContainsAny(cwd, "\r\n\x00") || slices.Contains(strings.Split(cwd, "/"), "..")) {
		return ManagedJob{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("invalid cwd path")
	}
	known, localGw := resolveTerminalHostTarget(site, a.actionBus().Spokes(), host)
	if !known {
		return ManagedJob{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("unknown job host")
	}
	hostName := host
	if site != nil {
		for _, fn := range site.FleetNodes {
			if strings.EqualFold(strings.TrimSpace(fn.ID), host) && strings.TrimSpace(fn.Name) != "" {
				hostName = strings.TrimSpace(fn.Name)
				break
			}
		}
	}
	if len(label) > 80 {
		label = label[:80]
	}
	timeout := managedJobTimeout
	if timeoutSec >= 10 {
		timeout = time.Duration(timeoutSec) * time.Second
		if timeout > managedJobMaxTimeout {
			timeout = managedJobMaxTimeout
		}
	}
	effTimeoutSec := int(timeout.Seconds())
	job := ManagedJob{
		ID:         newManagedJobID(),
		Host:       host,
		HostName:   hostName,
		Label:      label,
		Cmd:        cmdStr,
		Cwd:        cwd,
		Actor:      actorLabel,
		TaskID:     strings.TrimSpace(taskID),
		LeaseID:    strings.TrimSpace(leaseID),
		TimeoutSec: effTimeoutSec,
		Status:     "running",
		StartedAt:  time.Now().UnixMilli(),
	}
	dataDir := a.life.cfg.DataDir
	if job.TaskID != "" && job.LeaseID != "" {
		if _, err := globalComputeScheduler.Heartbeat(dataDir, TaskHeartbeatInput{
			TaskID: job.TaskID, LeaseID: job.LeaseID, JobID: job.ID,
			Progress: "running managed job " + job.ID, ExtendSec: effTimeoutSec + 60,
		}); err != nil {
			return ManagedJob{}, http.StatusConflict, httpx.CodeBadRequest, fmt.Errorf("bind task lease failed: %w", err)
		}
	}
	jobCtx, cancel := context.WithTimeout(a.agentBaseContext(), timeout)
	globalJobStore.addRunning(dataDir, job, cancel)
	a.recordAudit("controlplane", "info", "managed remote job started", map[string]string{
		"jobId": job.ID, "host": host, "actor": actorLabel, "taskId": job.TaskID,
	})
	go runManagedJobWorker(a, dataDir, job, localGw, jobCtx, cancel)
	return job, http.StatusOK, "", nil
}

func (h servicesRoutes) handleV2JobsRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req struct {
		Host       string `json:"host"`
		Cmd        string `json:"cmd"`
		Label      string `json:"label"`
		Cwd        string `json:"cwd"`
		TimeoutSec int    `json:"timeoutSec"`
		TaskID     string `json:"taskId"`
		LeaseID    string `json:"leaseId"`
	}
	if err := decodeJSONBody(w, r, &req, 8<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid job request JSON")
		return
	}
	job, status, code, err := startManagedJobWithOpts(h.a, req.Host, req.Cmd, req.Label, req.Cwd, actor.Label, req.TimeoutSec, req.TaskID, req.LeaseID)
	if err != nil {
		writeAPIError(w, status, code, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "job": job})
}

func cancelManagedJobByID(a *Agent, id, actorLabel string) (ManagedJob, bool) {
	job, ok := globalJobStore.cancel(a.life.cfg.DataDir, id)
	a.recordAudit("controlplane", "info", "managed remote job cancel requested", map[string]string{
		"jobId": id, "actor": actorLabel, "found": strconv.FormatBool(ok),
	})
	return job, ok
}

func (h servicesRoutes) handleV2JobsCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSONBody(w, r, &req, 4<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid cancel request JSON")
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "job id is required")
		return
	}
	job, ok := cancelManagedJobByID(h.a, id, actor.Label)
	if !ok {
		writeAPIError(w, http.StatusNotFound, httpx.CodeNotFound, "job not found")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "job": job})
}
