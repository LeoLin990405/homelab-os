package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	schedulerMaxHistory     = 120
	schedulerReadyWindowSec = 60
	schedulerMinTTLSec      = 30
	schedulerMaxTTLSec      = 3600
	schedulerDefaultPrio    = 50
)

type TaskTestResult struct {
	Passed   int      `json:"passed"`
	Failed   int      `json:"failed"`
	Skipped  int      `json:"skipped"`
	Reruns   int      `json:"reruns,omitempty"`
	Category string   `json:"category,omitempty"` // "pass" | "product" | "contract" | "env" | "flaky" | "unfrozen"
	Commit   string   `json:"commit,omitempty"`
	Manifest string   `json:"manifest,omitempty"` // "verified" | "mismatch" | "none"
	Failures []string `json:"failures,omitempty"`
}

type ScheduledTask struct {
	ID             string          `json:"id"`
	Title          string          `json:"title"`
	Repo           string          `json:"repo,omitempty"`
	Weight         string          `json:"weight"` // "light" | "medium" | "heavy"
	NeedSlots      int             `json:"needSlots"`
	NeedMemGB      float64         `json:"needMemGb"`
	NeedOS         string          `json:"needOs,omitempty"`
	NeedTools      []string        `json:"needTools,omitempty"`
	PreferredHost  string          `json:"preferredHost,omitempty"`
	Cmd            string          `json:"cmd,omitempty"`
	Cwd            string          `json:"cwd,omitempty"`
	Priority       int             `json:"priority"`
	SubmittedBy    string          `json:"submittedBy"`
	ClaimedBy      string          `json:"claimedBy,omitempty"`
	AssignedHost   string          `json:"assignedHost,omitempty"`
	AssignedName   string          `json:"assignedName,omitempty"`
	LeaseID        string          `json:"leaseId,omitempty"`
	LeaseExpiresAt int64           `json:"leaseExpiresAt,omitempty"`
	TTLSec         int             `json:"ttlSec"`
	Status         string          `json:"status"` // "queued" | "ready" | "claimed" | "running" | "done" | "failed" | "cancelled" | "expired"
	QueuePos       int             `json:"queuePos,omitempty"`
	WaitReason     string          `json:"waitReason,omitempty"`
	Progress       string          `json:"progress,omitempty"`
	JobID          string          `json:"jobId,omitempty"`
	ExitCode       *int            `json:"exitCode,omitempty"`
	Summary        string          `json:"summary,omitempty"`
	TestResult     *TaskTestResult `json:"testResult,omitempty"`
	EvidencePath   string          `json:"evidencePath,omitempty"`
	Version        int             `json:"version"`
	CreatedAt      int64           `json:"createdAt"`
	ClaimedAt      int64           `json:"claimedAt,omitempty"`
	FinishedAt     int64           `json:"finishedAt,omitempty"`
	UpdatedAt      int64           `json:"updatedAt"`
}

type ScheduledTaskSummary struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Repo           string `json:"repo,omitempty"`
	Weight         string `json:"weight"`
	NeedSlots      int    `json:"needSlots"`
	NeedMemGB      float64 `json:"needMemGb"`
	Status         string `json:"status"`
	ClaimedBy      string `json:"claimedBy,omitempty"`
	SubmittedBy    string `json:"submittedBy"`
	Progress       string `json:"progress,omitempty"`
	LeaseExpiresAt int64  `json:"leaseExpiresAt,omitempty"`
	StartedAt      int64  `json:"startedAt,omitempty"`
}

type TaskSubmitInput struct {
	Title         string   `json:"title"`
	Repo          string   `json:"repo,omitempty"`
	Weight        string   `json:"weight,omitempty"`
	NeedSlots     int      `json:"needSlots,omitempty"`
	NeedMemGB     float64  `json:"needMemGb,omitempty"`
	NeedOS        string   `json:"needOs,omitempty"`
	NeedTools     []string `json:"needTools,omitempty"`
	PreferredHost string   `json:"preferredHost,omitempty"`
	Cmd           string   `json:"cmd,omitempty"`
	Cwd           string   `json:"cwd,omitempty"`
	Priority      int      `json:"priority,omitempty"`
	TTLSec        int      `json:"ttlSec,omitempty"`
	SubmittedBy   string   `json:"submittedBy,omitempty"`
	AutoClaim     bool     `json:"autoClaim,omitempty"`
}

type TaskClaimInput struct {
	TaskID  string   `json:"taskId,omitempty"`
	AgentID string   `json:"agentId"`
	Host    string   `json:"host,omitempty"`
	OS      string   `json:"os,omitempty"`
	Tools   []string `json:"tools,omitempty"`
	Repo    string   `json:"repo,omitempty"`
	TTLSec  int      `json:"ttlSec,omitempty"`
}

type TaskHeartbeatInput struct {
	TaskID    string `json:"taskId"`
	LeaseID   string `json:"leaseId"`
	AgentID   string `json:"agentId,omitempty"`
	Progress  string `json:"progress,omitempty"`
	JobID     string `json:"jobId,omitempty"`
	ExtendSec int    `json:"extendSec,omitempty"`
}

type TaskCompleteInput struct {
	TaskID       string          `json:"taskId"`
	LeaseID      string          `json:"leaseId,omitempty"`
	Status       string          `json:"status"` // "done" | "failed" | "cancelled"
	ExitCode     *int            `json:"exitCode,omitempty"`
	Summary      string          `json:"summary,omitempty"`
	TestResult   *TaskTestResult `json:"testResult,omitempty"`
	EvidencePath string          `json:"evidencePath,omitempty"`
	Force        bool            `json:"force,omitempty"`
}

type NodeHeadroom struct {
	MaxSlots       int                    `json:"maxSlots"`
	UsedSlots      int                    `json:"usedSlots"`
	FreeSlots      int                    `json:"freeSlots"`
	ReservedMemGB  float64                `json:"reservedMemGb"`
	RemainingMemGB float64                `json:"remainingMemGb"`
	CanAccept      []string               `json:"canAccept"`
	ActiveTasks    []ScheduledTaskSummary `json:"activeTasks"`
}

type ComputeTaskEventSink func(kind string, task ScheduledTask)

type ComputeScheduler struct {
	mu        sync.Mutex
	loadedDir string
	tasks     []ScheduledTask
	nowFn     func() time.Time
	onEvent   ComputeTaskEventSink
}

func (s *ComputeScheduler) SetEventSink(fn ComputeTaskEventSink) {
	s.mu.Lock()
	s.onEvent = fn
	s.mu.Unlock()
}

var globalComputeScheduler = &ComputeScheduler{
	nowFn: time.Now,
}

func (s *ComputeScheduler) nowMs() int64 {
	if s.nowFn != nil {
		return s.nowFn().UnixMilli()
	}
	return time.Now().UnixMilli()
}

func sanitizeMemGB(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
		return 0
	}
	return round1(v)
}

func normalizeWeightSpec(weight string, slots int, memGB float64, ttlSec int) (string, int, float64, int) {
	w := strings.ToLower(strings.TrimSpace(weight))
	var defSlots int
	var defMem float64
	var defTTL int
	switch w {
	case "heavy":
		defSlots, defMem, defTTL = 2, 6.0, 1800
	case "medium":
		defSlots, defMem, defTTL = 1, 3.0, 900
	default:
		w = "light"
		defSlots, defMem, defTTL = 1, 1.0, 600
	}
	if slots <= 0 {
		slots = defSlots
	}
	if slots > 8 {
		slots = 8
	}
	if math.IsNaN(memGB) || math.IsInf(memGB, 0) || memGB <= 0 {
		memGB = defMem
	}
	if memGB > 64 {
		memGB = 64
	}
	roundedMem := round1(memGB)
	if roundedMem <= 0 {
		roundedMem = 0.1
	}
	if ttlSec <= 0 {
		ttlSec = defTTL
	}
	if ttlSec < schedulerMinTTLSec {
		ttlSec = schedulerMinTTLSec
	}
	if ttlSec > schedulerMaxTTLSec {
		ttlSec = schedulerMaxTTLSec
	}
	return w, slots, roundedMem, ttlSec
}

func normalizeToolList(tools []string) []string {
	seen := make(map[string]struct{}, len(tools))
	out := make([]string, 0, len(tools))
	for _, t := range tools {
		k := strings.ToLower(strings.TrimSpace(t))
		if k == "" {
			continue
		}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func newSchedulerID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "_" + hex.EncodeToString(b[:])
}

func computeNodeMaxSlots(n computeNodeCapacity) int {
	if !n.Online || n.Status == "hot" || n.Status == "offline" || n.Status == "standby" || n.Status == "unmonitored" || n.SpinningHDDs {
		return 0
	}
	id := strings.ToLower(strings.TrimSpace(n.ID))
	// Portable couch/ops laptop a1706: hard-locked to 0 CI slots so background builds never drain battery or overheat.
	if id == "a1706" {
		return 0
	}
	var slots int
	switch {
	case n.MemTotalGB < 3.0:
		slots = 1
	case n.Cores >= 8 && n.MemTotalGB >= 24.0:
		slots = 4
	case n.Cores >= 8 && n.MemTotalGB >= 12.0:
		slots = 3
	case n.Cores >= 4 && n.MemTotalGB >= 8.0:
		slots = 2
	default:
		slots = 1
	}
	// Interactive laptop/workstation protection: keep extra headroom when battery is present.
	if n.BatteryPct != nil && slots > 2 {
		slots = 2
	}
	// Older 2C4T ops/serial laptop a1278: cap at 1 light slot (never accept heavy multi-slot compiles).
	if id == "a1278" && slots > 1 {
		slots = 1
	}
	return slots
}

func isActiveLeaseStatus(status string) bool {
	return status == "ready" || status == "claimed" || status == "running"
}

func isTerminalTaskStatus(status string) bool {
	return status == "done" || status == "failed" || status == "cancelled" || status == "expired"
}

func (s *ComputeScheduler) ensureLoadedLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" || s.loadedDir == dir {
		return
	}
	s.loadedDir = dir
	s.tasks = nil
	raw, err := os.ReadFile(filepath.Join(dir, "compute-scheduler.json"))
	if err != nil || len(raw) == 0 {
		return
	}
	var loaded []ScheduledTask
	if err := json.Unmarshal(raw, &loaded); err != nil {
		log.Printf("scheduler: failed to parse compute-scheduler.json: %v", err)
		return
	}
	if len(loaded) > schedulerMaxHistory {
		loaded = loaded[len(loaded)-schedulerMaxHistory:]
	}
	s.tasks = loaded
}

func (s *ComputeScheduler) persistLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return
	}
	if len(s.tasks) > schedulerMaxHistory {
		// Keep all non-terminal tasks plus most recent terminal tasks.
		active := make([]ScheduledTask, 0, len(s.tasks))
		done := make([]ScheduledTask, 0, len(s.tasks))
		for _, t := range s.tasks {
			if isTerminalTaskStatus(t.Status) {
				done = append(done, t)
			} else {
				active = append(active, t)
			}
		}
		keepDone := max(0, schedulerMaxHistory-len(active))
		if len(done) > keepDone {
			done = done[len(done)-keepDone:]
		}
		s.tasks = append(done, active...)
	}
	raw, err := json.Marshal(s.tasks)
	if err != nil {
		log.Printf("scheduler: marshal failed: %v", err)
		return
	}
	if err := atomicWriteFile(filepath.Join(dir, "compute-scheduler.json"), raw, 0o600); err != nil {
		log.Printf("scheduler: persist failed: %v", err)
	}
}

func appendComputeEvidence(dataDir string, task ScheduledTask) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" || task.TestResult == nil {
		return
	}
	rec := map[string]any{
		"ts":         time.Now().UTC().Format(time.RFC3339),
		"taskId":     task.ID,
		"title":      task.Title,
		"repo":       task.Repo,
		"host":       task.AssignedHost,
		"claimedBy":  task.ClaimedBy,
		"status":     task.Status,
		"exitCode":   task.ExitCode,
		"durationMs": max(int64(0), task.FinishedAt-task.ClaimedAt),
		"testResult": task.TestResult,
		"summary":    task.Summary,
	}
	line, err := json.Marshal(rec)
	if err != nil {
		return
	}
	p := filepath.Join(dir, "compute-evidence.jsonl")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(line, '\n'))
}

func (s *ComputeScheduler) reapExpiredLocked(now int64) bool {
	changed := false
	for i := range s.tasks {
		t := &s.tasks[i]
		if t.LeaseExpiresAt <= 0 || now <= t.LeaseExpiresAt {
			continue
		}
		switch t.Status {
		case "ready":
			t.Status = "queued"
			t.AssignedHost = ""
			t.AssignedName = ""
			t.LeaseExpiresAt = 0
			t.WaitReason = "reservation window expired; requeued"
			t.Version++
			t.UpdatedAt = now
			changed = true
		case "claimed", "running":
			t.Status = "expired"
			t.Summary = strings.TrimSpace(t.Summary + " [lease TTL expired; slots reclaimed]")
			t.FinishedAt = now
			t.UpdatedAt = now
			t.Version++
			changed = true
		}
	}
	return changed
}

func nodeHasAllTools(nodeTools, needTools []string) bool {
	if len(needTools) == 0 {
		return true
	}
	if len(nodeTools) == 0 {
		return false
	}
	for _, want := range needTools {
		if !slices.Contains(nodeTools, want) {
			return false
		}
	}
	return true
}

func (s *ComputeScheduler) headroomMapLocked(nodes []computeNodeCapacity) map[string]*NodeHeadroom {
	out := make(map[string]*NodeHeadroom, len(nodes))
	for _, n := range nodes {
		id := strings.ToLower(strings.TrimSpace(n.ID))
		ms := computeNodeMaxSlots(n)
		out[id] = &NodeHeadroom{
			MaxSlots:       ms,
			FreeSlots:      ms,
			RemainingMemGB: sanitizeMemGB(n.MemAvailGB),
			ActiveTasks:    make([]ScheduledTaskSummary, 0),
		}
	}
	for _, t := range s.tasks {
		if !isActiveLeaseStatus(t.Status) {
			continue
		}
		hid := strings.ToLower(strings.TrimSpace(t.AssignedHost))
		hr, ok := out[hid]
		if !ok {
			continue
		}
		needMem := sanitizeMemGB(t.NeedMemGB)
		hr.UsedSlots += t.NeedSlots
		hr.ReservedMemGB = round1(hr.ReservedMemGB + needMem)
		hr.ActiveTasks = append(hr.ActiveTasks, ScheduledTaskSummary{
			ID:             t.ID,
			Title:          t.Title,
			Repo:           t.Repo,
			Weight:         t.Weight,
			NeedSlots:      t.NeedSlots,
			NeedMemGB:      needMem,
			Status:         t.Status,
			ClaimedBy:      t.ClaimedBy,
			SubmittedBy:    t.SubmittedBy,
			Progress:       t.Progress,
			LeaseExpiresAt: t.LeaseExpiresAt,
			StartedAt:      t.ClaimedAt,
		})
	}
	for _, n := range nodes {
		id := strings.ToLower(strings.TrimSpace(n.ID))
		hr := out[id]
		avail := sanitizeMemGB(n.MemAvailGB)
		hr.FreeSlots = max(0, hr.MaxSlots-hr.UsedSlots)
		hr.RemainingMemGB = round1(max(0.0, avail-hr.ReservedMemGB))
		hr.CanAccept = deriveCanAccept(n, hr)
	}
	return out
}

func deriveCanAccept(n computeNodeCapacity, hr *NodeHeadroom) []string {
	if !n.Online {
		if n.PowerMode == "on-demand" {
			return []string{"standby_wakeable"}
		}
		return []string{"offline"}
	}
	if n.Status == "hot" {
		return []string{"hot_backoff"}
	}
	if n.Status == "unmonitored" {
		return []string{"unmonitored"}
	}
	if n.SpinningHDDs {
		return []string{"hdd_sleep_protected"}
	}
	if strings.EqualFold(strings.TrimSpace(n.ID), "a1706") {
		return []string{"portable_protected"}
	}
	if hr.FreeSlots <= 0 {
		return []string{"full"}
	}
	var caps []string
	if hr.FreeSlots >= 1 && hr.RemainingMemGB >= 0.4 {
		caps = append(caps, "light")
	}
	if hr.FreeSlots >= 1 && hr.RemainingMemGB >= 3.0 {
		caps = append(caps, "medium")
	}
	if hr.FreeSlots >= 2 && hr.RemainingMemGB >= 6.0 {
		caps = append(caps, "heavy")
	}
	if len(caps) == 0 {
		return []string{"low_mem"}
	}
	return caps
}

func pickBestNodeForTask(t ScheduledTask, nodes []computeNodeCapacity, hrMap map[string]*NodeHeadroom) (computeNodeCapacity, string) {
	return pickBestNodeForTaskGuarded(t, nodes, hrMap, nil)
}

func pickBestNodeForTaskGuarded(
	t ScheduledTask,
	nodes []computeNodeCapacity,
	hrMap map[string]*NodeHeadroom,
	guard func(computeNodeCapacity, *NodeHeadroom) bool,
) (computeNodeCapacity, string) {
	wantOS := strings.ToLower(strings.TrimSpace(t.NeedOS))
	wantHost := strings.ToLower(strings.TrimSpace(t.PreferredHost))
	needMem := sanitizeMemGB(t.NeedMemGB)
	var best *computeNodeCapacity
	bestRank := -100000

	sawOS := false
	sawTools := false
	sawSlots := false
	sawMem := false
	blockedByReservation := false
	wakeable := make([]string, 0, 4)

	for i := range nodes {
		n := nodes[i]
		id := strings.ToLower(strings.TrimSpace(n.ID))
		if wantHost != "" && id != wantHost {
			continue
		}
		if wantOS != "" && !strings.EqualFold(n.OS, wantOS) {
			continue
		}
		sawOS = true
		if !n.Online {
			if n.PowerMode == "on-demand" {
				wakeable = append(wakeable, n.ID)
			}
			continue
		}
		if !nodeHasAllTools(n.Tools, t.NeedTools) {
			continue
		}
		sawTools = true
		hr := hrMap[id]
		if hr == nil || hr.FreeSlots < t.NeedSlots {
			continue
		}
		sawSlots = true
		if hr.RemainingMemGB < needMem {
			continue
		}
		sawMem = true
		if guard != nil && !guard(n, hr) {
			blockedByReservation = true
			continue
		}
		// Rank favors idle score, free slots, remaining memory, and OS-dedicated nodes:
		// - Linux heavy builds: leo-03 > leo-01/02 > flash > nucbox (M5/M4a protected)
		// - Windows tests/builds: dedicated Win11 test node n305 (+150)
		// - macOS local tests: local M5 workstation (+180), keeping M4a dedicated to 24x7 small AI models (-180)
		rank := n.IdleScore*10 + hr.FreeSlots*25 + int(hr.RemainingMemGB)
		if t.Weight == "heavy" || t.NeedSlots >= 2 {
			switch id {
			case "leo-03":
				rank += 130
			case "leo-01", "leo-02":
				rank += 95
			case "nucbox", "a1398":
				rank -= 60
			}
		}
		switch id {
		case "a1398":
			rank -= 30
		case "a1278":
			rank -= 90
		}
		if wantOS == "windows" && id == "n305" {
			rank += 150
		}
		if wantOS == "macos" {
			switch id {
			case "m5":
				rank += 180
			case "m4a":
				rank -= 180
			}
		} else {
			if n.BatteryPct != nil || id == "m5" {
				rank -= 220
			}
			if id == "m4a" {
				rank -= 150
			}
		}
		if n.SpinningHDDs {
			rank -= 150
		}
		if best == nil || rank > bestRank {
			cand := n
			best = &cand
			bestRank = rank
		}
	}
	if best != nil {
		return *best, ""
	}
	switch {
	case wantHost != "" && !sawOS:
		return computeNodeCapacity{}, fmt.Sprintf("preferred host %s unavailable", wantHost)
	case !sawOS:
		return computeNodeCapacity{}, fmt.Sprintf("no online node matches os=%s", wantOS)
	case !sawTools && len(t.NeedTools) > 0:
		return computeNodeCapacity{}, fmt.Sprintf("no online node has tools %v", t.NeedTools)
	case !sawSlots:
		if len(wakeable) > 0 {
			return computeNodeCapacity{}, fmt.Sprintf("all matching nodes full (wakeable standby: %s)", strings.Join(wakeable, ", "))
		}
		return computeNodeCapacity{}, "all matching nodes at slot capacity"
	case !sawMem:
		if len(wakeable) > 0 {
			return computeNodeCapacity{}, fmt.Sprintf("insufficient free memory (wakeable standby: %s)", strings.Join(wakeable, ", "))
		}
		return computeNodeCapacity{}, fmt.Sprintf("insufficient free memory (need %.1f GB)", needMem)
	case blockedByReservation:
		return computeNodeCapacity{}, "headroom reserved for higher-priority queued task"
	default:
		return computeNodeCapacity{}, fmt.Sprintf("insufficient free memory (need %.1f GB)", needMem)
	}
}

func (s *ComputeScheduler) promoteQueueLocked(now int64, nodes []computeNodeCapacity) bool {
	changed := s.reapUnhealthyReadyLocked(now, nodes)
	hrMap := s.headroomMapLocked(nodes)
	queuedIdx := make([]int, 0)
	for i := range s.tasks {
		if s.tasks[i].Status == "queued" {
			queuedIdx = append(queuedIdx, i)
		}
	}
	sort.SliceStable(queuedIdx, func(a, b int) bool {
		return taskRanksBefore(s.tasks[queuedIdx[a]], s.tasks[queuedIdx[b]])
	})
	pos := 0
	blockedWaiters := make([]ScheduledTask, 0)
	for _, idx := range queuedIdx {
		t := &s.tasks[idx]
		best, reason := pickBestNodeForTaskGuarded(*t, nodes, hrMap, func(n computeNodeCapacity, hr *NodeHeadroom) bool {
			return s.nodeBackfillAllowsLocked(*t, n, hr, blockedWaiters)
		})
		if best.ID != "" {
			t.Status = "ready"
			t.AssignedHost = best.ID
			t.AssignedName = best.Name
			t.LeaseExpiresAt = now + int64(schedulerReadyWindowSec)*1000
			t.QueuePos = 0
			t.WaitReason = ""
			t.Version++
			t.UpdatedAt = now
			// Deduct from working hrMap so subsequent queued items see accurate remaining headroom.
			if hr := hrMap[strings.ToLower(best.ID)]; hr != nil {
				hr.UsedSlots += t.NeedSlots
				hr.FreeSlots = max(0, hr.MaxSlots-hr.UsedSlots)
				hr.ReservedMemGB = round1(hr.ReservedMemGB + sanitizeMemGB(t.NeedMemGB))
				hr.RemainingMemGB = round1(max(0.0, sanitizeMemGB(best.MemAvailGB)-hr.ReservedMemGB))
			}
			changed = true
		} else {
			blockedWaiters = append(blockedWaiters, *t)
			pos++
			if t.QueuePos != pos || t.WaitReason != reason {
				t.QueuePos = pos
				t.WaitReason = reason
				changed = true
			}
		}
	}
	return changed
}

func wakeableNodePriority(id string) int {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "leo-03":
		return 10
	case "leo-01":
		return 20
	case "leo-02":
		return 30
	case "nucbox":
		return 40
	case "n305":
		return 50
	default:
		return 90
	}
}

func (s *ComputeScheduler) EnrichNodesAndSnapshot(dataDir string, nodes []computeNodeCapacity) ([]computeNodeCapacity, map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	now := s.nowMs()
	reaped := s.reapExpiredLocked(now)
	promoted := s.promoteQueueLocked(now, nodes)
	if reaped || promoted {
		s.persistLocked(dataDir)
	}
	hrMap := s.headroomMapLocked(nodes)
	enriched := make([]computeNodeCapacity, len(nodes))
	wakeable := make([]map[string]any, 0)
	totalSlots, usedSlots, freeSlots := 0, 0, 0
	for i, n := range nodes {
		id := strings.ToLower(strings.TrimSpace(n.ID))
		if hr := hrMap[id]; hr != nil {
			n.MaxSlots = hr.MaxSlots
			n.UsedSlots = hr.UsedSlots
			n.FreeSlots = hr.FreeSlots
			n.ReservedMemGB = hr.ReservedMemGB
			n.RemainingMemGB = hr.RemainingMemGB
			n.CanAccept = hr.CanAccept
			n.ActiveTasks = hr.ActiveTasks
			totalSlots += hr.MaxSlots
			usedSlots += hr.UsedSlots
			freeSlots += hr.FreeSlots
			// Reflect slot saturation in node status & idle score so capacity views stay consistent.
			if n.Online && hr.MaxSlots > 0 && hr.FreeSlots == 0 && n.Status == "idle" {
				n.Status = "busy"
				if n.IdleScore > 55 {
					n.IdleScore = 55
				}
				n.Reasons = append(n.Reasons, fmt.Sprintf("Slots full %d/%d", hr.UsedSlots, hr.MaxSlots))
			} else if n.Online && hr.UsedSlots > 0 {
				n.IdleScore = max(0, n.IdleScore-hr.UsedSlots*12)
				n.Reasons = append(n.Reasons, fmt.Sprintf("Slots %d/%d free", hr.FreeSlots, hr.MaxSlots))
			}
		}
		if !n.Online && n.PowerMode == "on-demand" {
			wakeable = append(wakeable, map[string]any{
				"id": n.ID, "name": n.Name, "os": n.OS, "role": n.Role,
			})
		}
		enriched[i] = n
	}

	activeLeases := make([]ScheduledTask, 0)
	readyTasks := make([]ScheduledTask, 0)
	queuedTasks := make([]ScheduledTask, 0)
	recentDone := make([]ScheduledTask, 0)
	for i := len(s.tasks) - 1; i >= 0; i-- {
		t := s.tasks[i]
		switch t.Status {
		case "claimed", "running":
			activeLeases = append(activeLeases, t)
		case "ready":
			readyTasks = append(readyTasks, t)
		case "queued":
			queuedTasks = append(queuedTasks, t)
		default:
			if len(recentDone) < 25 {
				recentDone = append(recentDone, t)
			}
		}
	}
	sort.SliceStable(queuedTasks, func(i, j int) bool {
		if queuedTasks[i].QueuePos != queuedTasks[j].QueuePos {
			return queuedTasks[i].QueuePos < queuedTasks[j].QueuePos
		}
		return queuedTasks[i].CreatedAt < queuedTasks[j].CreatedAt
	})

	sort.SliceStable(wakeable, func(i, j int) bool {
		return wakeableNodePriority(fmt.Sprint(wakeable[i]["id"])) < wakeableNodePriority(fmt.Sprint(wakeable[j]["id"]))
	})

	schedSnap := map[string]any{
		"totalSlots":    totalSlots,
		"usedSlots":     usedSlots,
		"freeSlots":     freeSlots,
		"activeCount":   len(activeLeases),
		"readyCount":    len(readyTasks),
		"queuedCount":   len(queuedTasks),
		"activeLeases":  activeLeases,
		"readyTasks":    readyTasks,
		"queuedTasks":   queuedTasks,
		"recentTasks":   recentDone,
		"wakeableNodes": wakeable,
	}
	return enriched, schedSnap
}
