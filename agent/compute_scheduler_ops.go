package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func (s *ComputeScheduler) Submit(dataDir string, in TaskSubmitInput, nodes []computeNodeCapacity) (ScheduledTask, map[string]any, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return ScheduledTask{}, nil, errors.New("title is required")
	}
	if len(title) > 120 {
		title = title[:120]
	}
	weight, needSlots, needMem, ttlSec := normalizeWeightSpec(in.Weight, in.NeedSlots, in.NeedMemGB, in.TTLSec)
	prio := in.Priority
	if prio <= 0 {
		prio = schedulerDefaultPrio
	}
	if prio > 100 {
		prio = 100
	}
	actor := strings.TrimSpace(in.SubmittedBy)
	if actor == "" {
		actor = "agent"
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	now := s.nowMs()
	s.reapExpiredLocked(now)

	task := ScheduledTask{
		ID:            newSchedulerID("tsk"),
		Title:         title,
		Repo:          strings.TrimSpace(in.Repo),
		Weight:        weight,
		NeedSlots:     needSlots,
		NeedMemGB:     needMem,
		NeedOS:        strings.ToLower(strings.TrimSpace(in.NeedOS)),
		NeedTools:     normalizeToolList(in.NeedTools),
		PreferredHost: strings.ToLower(strings.TrimSpace(in.PreferredHost)),
		Cmd:           strings.TrimSpace(in.Cmd),
		Cwd:           strings.TrimSpace(in.Cwd),
		Priority:      prio,
		SubmittedBy:   actor,
		TTLSec:        ttlSec,
		Status:        "queued",
		Version:       1,
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	if in.AutoClaim {
		hasHigherQueued := false
		for _, q := range s.tasks {
			if q.Status == "queued" && taskRanksBefore(q, task) {
				hasHigherQueued = true
				break
			}
		}
		if hasHigherQueued {
			s.promoteQueueLocked(now, nodes)
		}
		hrMap := s.headroomMapLocked(nodes)
		higherWaiters := make([]ScheduledTask, 0)
		for _, q := range s.tasks {
			if q.Status == "queued" && taskRanksBefore(q, task) {
				higherWaiters = append(higherWaiters, q)
			}
		}
		best, reason := pickBestNodeForTaskGuarded(task, nodes, hrMap, func(n computeNodeCapacity, hr *NodeHeadroom) bool {
			return s.nodeBackfillAllowsLocked(task, n, hr, higherWaiters)
		})
		if best.ID != "" {
			task.Status = "claimed"
			task.ClaimedBy = actor
			task.AssignedHost = best.ID
			task.AssignedName = best.Name
			task.LeaseID = newSchedulerID("lse")
			task.ClaimedAt = now
			task.LeaseExpiresAt = now + int64(ttlSec)*1000
			task.Version++
		} else {
			task.WaitReason = reason
		}
	}

	prevTasks := append([]ScheduledTask(nil), s.tasks...)
	s.tasks = append(s.tasks, task)
	if task.Status == "queued" {
		s.promoteQueueLocked(now, nodes)
		task = s.tasks[len(s.tasks)-1]
	}
	if err := s.commitLocked(dataDir, "job.enqueued", task); err != nil {
		s.tasks = prevTasks
		return ScheduledTask{}, nil, fmt.Errorf("persist submit failed: %w", err)
	}
	sink := s.onEvent
	hrAfter := s.headroomMapLocked(nodes)
	var hostHeadroom *NodeHeadroom
	if task.AssignedHost != "" {
		hostHeadroom = hrAfter[strings.ToLower(task.AssignedHost)]
	}
	meta := map[string]any{
		"claimed":      task.Status == "claimed",
		"ready":        task.Status == "ready",
		"queued":       task.Status == "queued",
		"hostHeadroom": hostHeadroom,
	}
	if sink != nil {
		go dispatchComputeTaskEvent(sink, "job.enqueued", task)
	}
	return task, meta, nil
}

func (s *ComputeScheduler) Claim(dataDir string, in TaskClaimInput, nodes []computeNodeCapacity) (ScheduledTask, bool, string, error) {
	agentID := strings.TrimSpace(in.AgentID)
	if agentID == "" {
		return ScheduledTask{}, false, "", errors.New("agentId is required")
	}
	wantTaskID := strings.TrimSpace(in.TaskID)
	wantHost := strings.ToLower(strings.TrimSpace(in.Host))
	wantOS := strings.ToLower(strings.TrimSpace(in.OS))
	wantRepo := strings.TrimSpace(in.Repo)
	agentTools := normalizeToolList(in.Tools)

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	now := s.nowMs()
	s.reapExpiredLocked(now)
	s.promoteQueueLocked(now, nodes)
	hrMap := s.headroomMapLocked(nodes)

	candidates := make([]int, 0)
	for i := range s.tasks {
		t := s.tasks[i]
		if wantTaskID != "" {
			if t.ID == wantTaskID {
				candidates = append(candidates, i)
				break
			}
			continue
		}
		if t.Status != "ready" && t.Status != "queued" {
			continue
		}
		if wantRepo != "" && !strings.EqualFold(t.Repo, wantRepo) {
			continue
		}
		if wantOS != "" && t.NeedOS != "" && !strings.EqualFold(t.NeedOS, wantOS) {
			continue
		}
		if len(agentTools) > 0 && !nodeHasAllTools(agentTools, t.NeedTools) {
			continue
		}
		candidates = append(candidates, i)
	}

	if wantTaskID != "" && len(candidates) == 0 {
		return ScheduledTask{}, false, "task not found", errors.New("task not found")
	}

	sort.SliceStable(candidates, func(a, b int) bool {
		ta, tb := s.tasks[candidates[a]], s.tasks[candidates[b]]
		if (ta.Status == "ready") != (tb.Status == "ready") {
			return ta.Status == "ready"
		}
		if ta.Priority != tb.Priority {
			return ta.Priority > tb.Priority
		}
		return ta.CreatedAt < tb.CreatedAt
	})

	nodeByID := make(map[string]computeNodeCapacity, len(nodes))
	for _, n := range nodes {
		nodeByID[strings.ToLower(strings.TrimSpace(n.ID))] = n
	}

	lastReason := "no runnable tasks in queue"
	for _, idx := range candidates {
		t := &s.tasks[idx]
		if t.Status != "ready" && t.Status != "queued" {
			lastReason = fmt.Sprintf("task %s is already %s", t.ID, t.Status)
			continue
		}

		var chosenHost, chosenName string
		readyHostValid := false
		if t.Status == "ready" && t.AssignedHost != "" && (wantHost == "" || strings.EqualFold(t.AssignedHost, wantHost)) {
			hid := strings.ToLower(strings.TrimSpace(t.AssignedHost))
			if n, ok := nodeByID[hid]; ok {
				hr := hrMap[hid]
				if hr != nil && taskNodeFeasible(*t, n, hr.MaxSlots) &&
					hr.UsedSlots <= hr.MaxSlots && hr.ReservedMemGB <= sanitizeMemGB(n.MemAvailGB) {
					chosenHost = t.AssignedHost
					chosenName = t.AssignedName
					readyHostValid = true
				}
			}
		}
		if !readyHostValid {
			probe := *t
			if wantHost != "" {
				probe.PreferredHost = wantHost
			}
			best, reason := pickBestNodeForTask(probe, nodes, hrMap)
			if best.ID == "" {
				lastReason = reason
				continue
			}
			chosenHost = best.ID
			chosenName = best.Name
		}

		ttl := t.TTLSec
		if in.TTLSec >= schedulerMinTTLSec && in.TTLSec <= schedulerMaxTTLSec {
			ttl = in.TTLSec
		}
		prevTasks := append([]ScheduledTask(nil), s.tasks...)
		t.Status = "claimed"
		t.ClaimedBy = agentID
		t.AssignedHost = chosenHost
		t.AssignedName = chosenName
		t.LeaseID = newSchedulerID("lse")
		t.ClaimedAt = now
		t.LeaseExpiresAt = now + int64(ttl)*1000
		t.QueuePos = 0
		t.WaitReason = ""
		t.Version++
		t.UpdatedAt = now
		claimed := *t
		s.promoteQueueLocked(now, nodes)
		if err := s.persistLocked(dataDir); err != nil {
			s.tasks = prevTasks
			return ScheduledTask{}, false, "", fmt.Errorf("persist claim failed: %w", err)
		}
		return claimed, true, "", nil
	}

	_ = s.persistLocked(dataDir)
	return ScheduledTask{}, false, lastReason, nil
}

func (s *ComputeScheduler) Heartbeat(dataDir string, in TaskHeartbeatInput) (ScheduledTask, error) {
	taskID := strings.TrimSpace(in.TaskID)
	leaseID := strings.TrimSpace(in.LeaseID)
	if taskID == "" || leaseID == "" {
		return ScheduledTask{}, errors.New("taskId and leaseId are required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	now := s.nowMs()
	s.reapExpiredLocked(now)

	for i := range s.tasks {
		t := &s.tasks[i]
		if t.ID != taskID {
			continue
		}
		if t.Status != "claimed" && t.Status != "running" {
			return ScheduledTask{}, fmt.Errorf("task %s is %s (cannot heartbeat)", taskID, t.Status)
		}
		if t.LeaseID != leaseID {
			return ScheduledTask{}, errors.New("leaseId mismatch")
		}
		if aid := strings.TrimSpace(in.AgentID); aid != "" && t.ClaimedBy != "" && t.ClaimedBy != aid {
			return ScheduledTask{}, errors.New("agentId mismatch")
		}
		ext := in.ExtendSec
		if ext <= 0 {
			ext = t.TTLSec
		}
		if ext < schedulerMinTTLSec {
			ext = schedulerMinTTLSec
		}
		if ext > schedulerMaxTTLSec {
			ext = schedulerMaxTTLSec
		}
		prevTasks := append([]ScheduledTask(nil), s.tasks...)
		t.Status = "running"
		if p := strings.TrimSpace(in.Progress); p != "" {
			if len(p) > 200 {
				p = p[:200]
			}
			t.Progress = p
		}
		if jid := strings.TrimSpace(in.JobID); jid != "" {
			t.JobID = jid
		}
		t.LeaseExpiresAt = now + int64(ext)*1000
		t.UpdatedAt = now
		t.Version++
		hbTask := *t
		if err := s.persistLocked(dataDir); err != nil {
			s.tasks = prevTasks
			return ScheduledTask{}, fmt.Errorf("persist heartbeat failed: %w", err)
		}
		return hbTask, nil
	}
	return ScheduledTask{}, errors.New("task not found")
}

func (s *ComputeScheduler) Complete(dataDir string, in TaskCompleteInput, nodes []computeNodeCapacity) (ScheduledTask, error) {
	taskID := strings.TrimSpace(in.TaskID)
	if taskID == "" {
		return ScheduledTask{}, errors.New("taskId is required")
	}
	st := strings.ToLower(strings.TrimSpace(in.Status))
	if st != "done" && st != "failed" && st != "cancelled" {
		return ScheduledTask{}, errors.New("status must be done, failed, or cancelled")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureLoadedLocked(dataDir)
	now := s.nowMs()
	s.reapExpiredLocked(now)

	for i := range s.tasks {
		t := &s.tasks[i]
		if t.ID != taskID {
			continue
		}
		if isTerminalTaskStatus(t.Status) {
			if t.Status == st && (in.Force || st == "cancelled" || (t.LeaseID != "" && strings.TrimSpace(in.LeaseID) == t.LeaseID)) {
				return *t, nil
			}
			return ScheduledTask{}, fmt.Errorf("task %s is already %s", taskID, t.Status)
		}
		if !in.Force && st != "cancelled" {
			if (t.Status != "claimed" && t.Status != "running") || t.LeaseID == "" {
				return ScheduledTask{}, fmt.Errorf("task %s is %s (cannot complete without active lease)", taskID, t.Status)
			}
			if strings.TrimSpace(in.LeaseID) != t.LeaseID {
				return ScheduledTask{}, errors.New("leaseId mismatch")
			}
		}
		prevTasks := append([]ScheduledTask(nil), s.tasks...)
		t.Status = st
		t.ExitCode = in.ExitCode
		if sum := strings.TrimSpace(in.Summary); sum != "" {
			if len(sum) > 400 {
				sum = sum[:400]
			}
			t.Summary = sum
		}
		if in.TestResult != nil {
			t.TestResult = in.TestResult
		}
		if ep := strings.TrimSpace(in.EvidencePath); ep != "" {
			t.EvidencePath = ep
		}
		t.LeaseExpiresAt = 0
		t.QueuePos = 0
		t.FinishedAt = now
		t.UpdatedAt = now
		t.Version++
		res := *t
		s.promoteQueueLocked(now, nodes)
		if err := s.commitLocked(dataDir, "job.completed", res); err != nil {
			s.tasks = prevTasks
			return ScheduledTask{}, fmt.Errorf("persist complete failed: %w", err)
		}
		appendComputeEvidence(dataDir, res)
		if sink := s.onEvent; sink != nil {
			go dispatchComputeTaskEvent(sink, "job.completed", res)
		}
		return res, nil
	}
	return ScheduledTask{}, errors.New("task not found")
}

func dispatchComputeTaskEvent(sink ComputeTaskEventSink, kind string, task ScheduledTask) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[compute-scheduler] event sink panic (%s): %v", kind, r)
		}
	}()
	sink(kind, task)
}

func (s *ComputeScheduler) trimAndMarshalLocked() ([]byte, error) {
	if len(s.tasks) > schedulerMaxHistory {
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
	return json.Marshal(s.tasks)
}

func (s *ComputeScheduler) persistLocked(dataDir string) error {
	return s.commitLocked(dataDir, "", ScheduledTask{})
}

func (s *ComputeScheduler) commitLocked(dataDir, eventKind string, task ScheduledTask) error {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return nil
	}
	raw, err := s.trimAndMarshalLocked()
	if err != nil {
		log.Printf("scheduler: marshal failed: %v", err)
		return err
	}
	if s.committer != nil {
		if err := s.committer(dir, raw, eventKind, task); err != nil {
			log.Printf("scheduler: transactional commit failed (%s): %v", eventKind, err)
			return err
		}
		if err := atomicWriteFile(filepath.Join(dir, "compute-scheduler.json"), raw, 0o600); err != nil {
			log.Printf("scheduler: json mirror write failed: %v", err)
		}
		return nil
	}
	if err := atomicWriteFile(filepath.Join(dir, "compute-scheduler.json"), raw, 0o600); err != nil {
		log.Printf("scheduler: persist failed: %v", err)
		return err
	}
	return nil
}

func taskRanksBefore(a, b ScheduledTask) bool {
	if a.Priority != b.Priority {
		return a.Priority > b.Priority
	}
	if a.CreatedAt != b.CreatedAt {
		return a.CreatedAt < b.CreatedAt
	}
	return a.ID < b.ID
}

func taskNodeFeasible(t ScheduledTask, n computeNodeCapacity, maxSlots int) bool {
	wantHost := strings.ToLower(strings.TrimSpace(t.PreferredHost))
	if wantHost != "" && strings.ToLower(strings.TrimSpace(n.ID)) != wantHost {
		return false
	}
	wantOS := strings.ToLower(strings.TrimSpace(t.NeedOS))
	if wantOS != "" && !strings.EqualFold(n.OS, wantOS) {
		return false
	}
	if !n.Online || maxSlots < t.NeedSlots {
		return false
	}
	if !nodeHasAllTools(n.Tools, t.NeedTools) {
		return false
	}
	return sanitizeMemGB(n.MemAvailGB) >= sanitizeMemGB(t.NeedMemGB)
}

func (s *ComputeScheduler) nodeBackfillAllowsLocked(cand ScheduledTask, n computeNodeCapacity, hr *NodeHeadroom, waiters []ScheduledTask) bool {
	if len(waiters) == 0 {
		return true
	}
	nodeID := strings.ToLower(strings.TrimSpace(n.ID))
	availMem := sanitizeMemGB(n.MemAvailGB)
	candMem := sanitizeMemGB(cand.NeedMemGB)
	for _, w := range waiters {
		if !taskRanksBefore(w, cand) {
			continue
		}
		if !taskNodeFeasible(w, n, hr.MaxSlots) {
			continue
		}
		bfSlots := 0
		bfMem := 0.0
		for _, a := range s.tasks {
			if !isActiveLeaseStatus(a.Status) || strings.ToLower(strings.TrimSpace(a.AssignedHost)) != nodeID {
				continue
			}
			if taskRanksBefore(w, a) {
				bfSlots += a.NeedSlots
				bfMem = round1(bfMem + sanitizeMemGB(a.NeedMemGB))
			}
		}
		if bfSlots+cand.NeedSlots+w.NeedSlots > hr.MaxSlots {
			return false
		}
		if round1(bfMem+candMem+sanitizeMemGB(w.NeedMemGB)) > availMem {
			return false
		}
	}
	return true
}

func (s *ComputeScheduler) reapUnhealthyReadyLocked(now int64, nodes []computeNodeCapacity) bool {
	byID := make(map[string]computeNodeCapacity, len(nodes))
	for _, n := range nodes {
		byID[strings.ToLower(strings.TrimSpace(n.ID))] = n
	}
	changed := false
	for i := range s.tasks {
		t := &s.tasks[i]
		if t.Status != "ready" {
			continue
		}
		n, ok := byID[strings.ToLower(strings.TrimSpace(t.AssignedHost))]
		if !ok || !taskNodeFeasible(*t, n, computeNodeMaxSlots(n)) {
			t.Status = "queued"
			t.AssignedHost = ""
			t.AssignedName = ""
			t.LeaseExpiresAt = 0
			t.WaitReason = "assigned node unavailable; requeued"
			t.Version++
			t.UpdatedAt = now
			changed = true
		}
	}
	return changed
}

func (s *ComputeScheduler) resetForTest(nowFn func() time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadedDir = ""
	s.tasks = nil
	if nowFn != nil {
		s.nowFn = nowFn
	} else {
		s.nowFn = time.Now
	}
}
