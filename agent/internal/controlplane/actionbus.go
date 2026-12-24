// Package controlplane implements the HomelabOS v3 bidirectional ActionBus,
// Spoke presence registry, and unified RBAC/audit action execution layer.
package controlplane

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	spokeOnlineTTL    = 75 * time.Second
	maxHistoryRecords = 120
	maxQueuedJobs     = 64
)

var (
	ErrUnknownAction    = errors.New("unknown control-plane action")
	ErrNoOnlineSpoke    = errors.New("no online spoke available with required capability")
	ErrQueueFull        = errors.New("action queue full")
	ErrJobNotFound      = errors.New("action job not found or expired")
	ErrSpokeMismatch    = errors.New("spoke does not own this action job")
	ErrActionTimedOut   = errors.New("spoke action timed out")
	ErrInvalidArguments = errors.New("invalid action arguments")
)

type SpokeInfo struct {
	ID           string   `json:"id"`
	Capabilities []string `json:"capabilities"`
	LastSeen     int64    `json:"lastSeen"`
	Online       bool     `json:"online"`
}

type ActionJob struct {
	ID        string         `json:"id"`
	Action    string         `json:"action"`
	Tier      string         `json:"tier"`
	Args      map[string]any `json:"args,omitempty"`
	Actor     string         `json:"actor"`
	CreatedAt int64          `json:"createdAt"`
	Deadline  int64          `json:"deadline"`

	capability string
	claimedBy  string
	doneCh     chan struct{}
	ok         bool
	result     json.RawMessage
	errMsg     string
}

type ActionRecord struct {
	ID         string          `json:"id"`
	Action     string          `json:"action"`
	Tier       string          `json:"tier"`
	Actor      string          `json:"actor"`
	SpokeID    string          `json:"spokeId,omitempty"`
	Status     string          `json:"status"` // "ok" | "error" | "timeout"
	DurationMs int64           `json:"durationMs"`
	CreatedAt  int64           `json:"createdAt"`
	FinishedAt int64           `json:"finishedAt"`
	Error      string          `json:"error,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
}

type ActionBus struct {
	mu       sync.Mutex
	specs    map[string]ActionSpec
	spokes   map[string]*SpokeInfo
	queue    []*ActionJob
	inflight map[string]*ActionJob
	history  []ActionRecord
	notifyCh chan struct{}
	nowFn    func() time.Time
}

func NewActionBus() *ActionBus {
	return &ActionBus{
		specs:    DefaultSpecs(),
		spokes:   make(map[string]*SpokeInfo),
		inflight: make(map[string]*ActionJob),
		notifyCh: make(chan struct{}, 1),
		nowFn:    time.Now,
	}
}

func newJobID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "act_" + hex.EncodeToString(b[:])
}

func (b *ActionBus) Spec(action string) (ActionSpec, bool) {
	s, ok := b.specs[strings.TrimSpace(action)]
	return s, ok
}

func (b *ActionBus) Catalog() []ActionSpec {
	out := make([]ActionSpec, 0, len(b.specs))
	for _, s := range b.specs {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (b *ActionBus) Heartbeat(spokeID string, caps []string) {
	id := strings.TrimSpace(spokeID)
	if id == "" {
		return
	}
	cleanCaps := make([]string, 0, len(caps))
	for _, c := range caps {
		v := strings.ToLower(strings.TrimSpace(c))
		if v != "" && !slices.Contains(cleanCaps, v) {
			cleanCaps = append(cleanCaps, v)
		}
	}
	sort.Strings(cleanCaps)
	now := b.nowFn()
	b.mu.Lock()
	b.spokes[id] = &SpokeInfo{
		ID:           id,
		Capabilities: cleanCaps,
		LastSeen:     now.UnixMilli(),
		Online:       true,
	}
	b.mu.Unlock()
}

func (b *ActionBus) Spokes() []SpokeInfo {
	now := b.nowFn()
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]SpokeInfo, 0, len(b.spokes))
	for _, s := range b.spokes {
		cp := *s
		cp.Online = now.Sub(time.UnixMilli(cp.LastSeen)) <= spokeOnlineTTL
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (b *ActionBus) hasCapableSpokeLocked(capName string, now time.Time) bool {
	for _, s := range b.spokes {
		if now.Sub(time.UnixMilli(s.LastSeen)) <= spokeOnlineTTL && slices.Contains(s.Capabilities, capName) {
			return true
		}
	}
	return false
}

func (b *ActionBus) RecentActions(limit int) []ActionRecord {
	if limit <= 0 || limit > maxHistoryRecords {
		limit = 40
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(b.history)
	if n == 0 {
		return []ActionRecord{}
	}
	if limit > n {
		limit = n
	}
	out := make([]ActionRecord, 0, limit)
	for i := n - 1; i >= n-limit; i-- {
		rec := b.history[i]
		// Omit bulky result payload from list view; keep metadata & errors crisp.
		rec.Result = nil
		out = append(out, rec)
	}
	return out
}

func (b *ActionBus) RecordExternal(rec ActionRecord) {
	b.mu.Lock()
	b.appendHistoryLocked(rec)
	b.mu.Unlock()
}

func (b *ActionBus) appendHistoryLocked(rec ActionRecord) {
	if len(b.history) >= maxHistoryRecords {
		copy(b.history, b.history[1:])
		b.history[len(b.history)-1] = rec
		return
	}
	b.history = append(b.history, rec)
}

func (b *ActionBus) wakePollers() {
	select {
	case b.notifyCh <- struct{}{}:
	default:
	}
}

// Dispatch validates, queues, waits for an online capable Spoke to execute, and records audit history.
func (b *ActionBus) Dispatch(ctx context.Context, action string, args map[string]any, actor string) (ActionRecord, error) {
	spec, ok := b.Spec(action)
	if !ok {
		return ActionRecord{}, ErrUnknownAction
	}
	if spec.validate != nil {
		if err := spec.validate(args); err != nil {
			return ActionRecord{}, fmt.Errorf("%w: %v", ErrInvalidArguments, err)
		}
	}
	start := b.nowFn()
	timeout := time.Duration(spec.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 20 * time.Second
	}

	b.mu.Lock()
	if !b.hasCapableSpokeLocked(spec.Capability, start) {
		b.mu.Unlock()
		return ActionRecord{}, fmt.Errorf("%w (%s)", ErrNoOnlineSpoke, spec.Capability)
	}
	if len(b.queue) >= maxQueuedJobs {
		b.mu.Unlock()
		return ActionRecord{}, ErrQueueFull
	}
	job := &ActionJob{
		ID:         newJobID(),
		Action:     spec.Name,
		Tier:       spec.Tier,
		Args:       args,
		Actor:      actor,
		CreatedAt:  start.UnixMilli(),
		Deadline:   start.Add(timeout).UnixMilli(),
		capability: spec.Capability,
		doneCh:     make(chan struct{}),
	}
	b.queue = append(b.queue, job)
	b.inflight[job.ID] = job
	b.mu.Unlock()
	b.wakePollers()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-job.doneCh:
		end := b.nowFn()
		b.mu.Lock()
		delete(b.inflight, job.ID)
		rec := ActionRecord{
			ID:         job.ID,
			Action:     job.Action,
			Tier:       job.Tier,
			Actor:      job.Actor,
			SpokeID:    job.claimedBy,
			Status:     "ok",
			DurationMs: end.Sub(start).Milliseconds(),
			CreatedAt:  job.CreatedAt,
			FinishedAt: end.UnixMilli(),
			Result:     job.result,
		}
		if !job.ok {
			rec.Status = "error"
			rec.Error = job.errMsg
		}
		b.appendHistoryLocked(rec)
		b.mu.Unlock()
		if !job.ok {
			return rec, errors.New(job.errMsg)
		}
		return rec, nil
	case <-timer.C:
		b.cancelJob(job.ID)
		end := b.nowFn()
		rec := ActionRecord{
			ID: job.ID, Action: job.Action, Tier: job.Tier, Actor: job.Actor,
			Status: "timeout", DurationMs: end.Sub(start).Milliseconds(),
			CreatedAt: job.CreatedAt, FinishedAt: end.UnixMilli(), Error: ErrActionTimedOut.Error(),
		}
		b.RecordExternal(rec)
		return rec, ErrActionTimedOut
	case <-ctx.Done():
		b.cancelJob(job.ID)
		return ActionRecord{}, ctx.Err()
	}
}

func (b *ActionBus) cancelJob(jobID string) {
	b.mu.Lock()
	delete(b.inflight, jobID)
	for i, j := range b.queue {
		if j.ID == jobID {
			b.queue = append(b.queue[:i], b.queue[i+1:]...)
			break
		}
	}
	b.mu.Unlock()
}

func (b *ActionBus) claimNextLocked(spokeID string, caps []string) *ActionJob {
	nowMs := b.nowFn().UnixMilli()
	for i := 0; i < len(b.queue); {
		j := b.queue[i]
		if j.Deadline < nowMs {
			b.queue = append(b.queue[:i], b.queue[i+1:]...)
			delete(b.inflight, j.ID)
			continue
		}
		if slices.Contains(caps, j.capability) {
			b.queue = append(b.queue[:i], b.queue[i+1:]...)
			j.claimedBy = spokeID
			return j
		}
		i++
	}
	return nil
}

// Poll registers the Spoke heartbeat and waits up to waitDur for one matching job.
func (b *ActionBus) Poll(ctx context.Context, spokeID string, caps []string, waitDur time.Duration) *ActionJob {
	b.Heartbeat(spokeID, caps)
	if waitDur <= 0 || waitDur > 25*time.Second {
		waitDur = 20 * time.Second
	}
	deadline := time.NewTimer(waitDur)
	defer deadline.Stop()

	for {
		b.mu.Lock()
		if job := b.claimNextLocked(spokeID, caps); job != nil {
			b.mu.Unlock()
			return job
		}
		b.mu.Unlock()

		select {
		case <-b.notifyCh:
			b.Heartbeat(spokeID, caps)
		case <-deadline.C:
			b.Heartbeat(spokeID, caps)
			return nil
		case <-ctx.Done():
			return nil
		}
	}
}

// Complete delivers a Spoke's execution outcome back to the waiting Dispatch caller.
func (b *ActionBus) Complete(jobID, spokeID string, ok bool, result json.RawMessage, errMsg string) error {
	b.mu.Lock()
	job, exists := b.inflight[strings.TrimSpace(jobID)]
	if !exists {
		b.mu.Unlock()
		return ErrJobNotFound
	}
	if job.claimedBy != strings.TrimSpace(spokeID) {
		b.mu.Unlock()
		return ErrSpokeMismatch
	}
	job.ok = ok
	job.result = append(json.RawMessage(nil), result...)
	job.errMsg = strings.TrimSpace(errMsg)
	close(job.doneCh)
	delete(b.inflight, job.ID)
	b.mu.Unlock()
	return nil
}
