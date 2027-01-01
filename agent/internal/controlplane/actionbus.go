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
	spokeOnlineTTL       = 75 * time.Second
	maxHistoryRecords    = 120
	maxQueuedJobs        = 64
	defaultSpokePriority = 50
	preferredGraceMs     = 1500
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
	Priority     int      `json:"priority,omitempty"`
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

	capability     string
	preferredSpoke string
	claimedBy      string
	doneCh         chan struct{}
	closed         bool
	expired        bool
	ok             bool
	result         json.RawMessage
	errMsg         string
}

func closeJobDoneLocked(j *ActionJob) {
	if j != nil && !j.closed {
		j.closed = true
		close(j.doneCh)
	}
}

type ActionRecord struct {
	ID         string          `json:"id"`
	Action     string          `json:"action"`
	Target     string          `json:"target,omitempty"`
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

func summarizeActionTarget(args map[string]any) string {
	if len(args) == 0 {
		return ""
	}
	if h := strArg(args, "host"); h != "" {
		if svc := strArg(args, "service"); svc != "" {
			return h + "/" + svc
		}
		if kind := strArg(args, "kind"); kind != "" {
			return h + "/" + kind
		}
		if m := strArg(args, "model"); m != "" {
			return h + "/" + m
		}
		if tgt := strArg(args, "target"); tgt != "" {
			return h + "/" + tgt
		}
		if pid, ok := intArg(args, "pid"); ok && pid > 0 {
			return fmt.Sprintf("%s/pid:%d", h, pid)
		}
		if act := strArg(args, "action"); act != "" {
			return h + "/" + act
		}
		return h
	}
	if p := strArg(args, "profile"); p != "" {
		if d := strArg(args, "disk"); d != "" {
			return p + "/" + d
		}
		if c := strArg(args, "container"); c != "" {
			return p + "/" + c
		}
		return p
	}
	if ns := strArg(args, "namespace"); ns != "" {
		if dep := strArg(args, "deployment"); dep != "" {
			return ns + "/" + dep
		}
		if pod := strArg(args, "pod"); pod != "" {
			return ns + "/" + pod
		}
		return ns
	}
	if n := strArg(args, "node"); n != "" {
		return n
	}
	if o := strArg(args, "only"); o != "" {
		return o
	}
	if r := strArg(args, "repo"); r != "" {
		return r
	}
	if d := strArg(args, "dir"); d != "" {
		parts := strings.Split(strings.TrimRight(d, "/"), "/")
		return parts[len(parts)-1]
	}
	if rid := strArg(args, "runId"); rid != "" {
		return rid
	}
	return ""
}

type ActionBus struct {
	mu       sync.Mutex
	specs    map[string]ActionSpec
	spokes   map[string]*SpokeInfo
	queue    []*ActionJob
	inflight map[string]*ActionJob
	history  []ActionRecord
	waitCh   chan struct{}
	nowFn    func() time.Time
}

func NewActionBus() *ActionBus {
	return &ActionBus{
		specs:    DefaultSpecs(),
		spokes:   make(map[string]*SpokeInfo),
		inflight: make(map[string]*ActionJob),
		waitCh:   make(chan struct{}),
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
	b.HeartbeatWithPriority(spokeID, caps, defaultSpokePriority)
}

func normalizeSpokeCaps(caps []string) []string {
	cleanCaps := make([]string, 0, len(caps))
	for _, c := range caps {
		v := strings.ToLower(strings.TrimSpace(c))
		if v != "" && !slices.Contains(cleanCaps, v) {
			cleanCaps = append(cleanCaps, v)
		}
	}
	sort.Strings(cleanCaps)
	return cleanCaps
}

func (b *ActionBus) HeartbeatWithPriority(spokeID string, caps []string, priority int) {
	id := strings.TrimSpace(spokeID)
	if id == "" {
		return
	}
	if priority <= 0 {
		priority = defaultSpokePriority
	}
	cleanCaps := normalizeSpokeCaps(caps)
	now := b.nowFn()
	b.mu.Lock()
	b.spokes[strings.ToLower(id)] = &SpokeInfo{
		ID:           id,
		Capabilities: cleanCaps,
		Priority:     priority,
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
	sort.Slice(out, func(i, j int) bool {
		if out[i].Priority != out[j].Priority {
			return out[i].Priority < out[j].Priority
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func (b *ActionBus) pickPreferredSpokeLocked(capName string, args map[string]any, now time.Time) (string, bool) {
	targetHost := strings.ToLower(strings.TrimSpace(strArg(args, "host")))
	var best *SpokeInfo
	for _, s := range b.spokes {
		if now.Sub(time.UnixMilli(s.LastSeen)) > spokeOnlineTTL || !slices.Contains(s.Capabilities, capName) {
			continue
		}
		if targetHost != "" && strings.EqualFold(s.ID, targetHost) {
			return s.ID, true
		}
		if best == nil || s.Priority < best.Priority || (s.Priority == best.Priority && s.ID < best.ID) {
			best = s
		}
	}
	if best == nil {
		return "", false
	}
	return best.ID, true
}

func (b *ActionBus) isSpokeOnlineLocked(spokeID string, now time.Time) bool {
	s, ok := b.spokes[strings.ToLower(strings.TrimSpace(spokeID))]
	if !ok {
		return false
	}
	return now.Sub(time.UnixMilli(s.LastSeen)) <= spokeOnlineTTL
}

func (b *ActionBus) purgeExpiredQueueLocked(nowMs int64) {
	for i := 0; i < len(b.queue); {
		j := b.queue[i]
		if j.Deadline < nowMs {
			b.queue = append(b.queue[:i], b.queue[i+1:]...)
			delete(b.inflight, j.ID)
			j.expired = true
			j.ok = false
			j.errMsg = ErrActionTimedOut.Error()
			closeJobDoneLocked(j)
			continue
		}
		i++
	}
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

func (b *ActionBus) broadcastLocked() {
	close(b.waitCh)
	b.waitCh = make(chan struct{})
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
	b.purgeExpiredQueueLocked(start.UnixMilli())
	preferred, okSpoke := b.pickPreferredSpokeLocked(spec.Capability, args, start)
	if !okSpoke {
		b.mu.Unlock()
		return ActionRecord{}, fmt.Errorf("%w (%s)", ErrNoOnlineSpoke, spec.Capability)
	}
	if len(b.queue) >= maxQueuedJobs {
		b.mu.Unlock()
		return ActionRecord{}, ErrQueueFull
	}
	job := &ActionJob{
		ID:             newJobID(),
		Action:         spec.Name,
		Tier:           spec.Tier,
		Args:           args,
		Actor:          actor,
		CreatedAt:      start.UnixMilli(),
		Deadline:       start.Add(timeout).UnixMilli(),
		capability:     spec.Capability,
		preferredSpoke: preferred,
		doneCh:         make(chan struct{}),
	}
	b.queue = append(b.queue, job)
	b.inflight[job.ID] = job
	b.broadcastLocked()
	b.mu.Unlock()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-job.doneCh:
		return b.finishCompletedJob(job, start)
	case <-timer.C:
		if !b.cancelJob(job.ID) {
			<-job.doneCh
			return b.finishCompletedJob(job, start)
		}
		end := b.nowFn()
		rec := ActionRecord{
			ID: job.ID, Action: job.Action, Target: summarizeActionTarget(job.Args), Tier: job.Tier, Actor: job.Actor,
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

func (b *ActionBus) finishCompletedJob(job *ActionJob, start time.Time) (ActionRecord, error) {
	end := b.nowFn()
	b.mu.Lock()
	delete(b.inflight, job.ID)
	expired := job.expired
	rec := ActionRecord{
		ID:         job.ID,
		Action:     job.Action,
		Target:     summarizeActionTarget(job.Args),
		Tier:       job.Tier,
		Actor:      job.Actor,
		SpokeID:    job.claimedBy,
		Status:     "ok",
		DurationMs: end.Sub(start).Milliseconds(),
		CreatedAt:  job.CreatedAt,
		FinishedAt: end.UnixMilli(),
		Result:     job.result,
	}
	if expired {
		rec.Status = "timeout"
		rec.Error = ErrActionTimedOut.Error()
	} else if !job.ok {
		rec.Status = "error"
		rec.Error = job.errMsg
	}
	b.appendHistoryLocked(rec)
	b.mu.Unlock()
	if expired {
		return rec, ErrActionTimedOut
	}
	if !job.ok {
		return rec, errors.New(job.errMsg)
	}
	return rec, nil
}

func (b *ActionBus) cancelJob(jobID string) bool {
	b.mu.Lock()
	_, existed := b.inflight[jobID]
	delete(b.inflight, jobID)
	for i, j := range b.queue {
		if j.ID == jobID {
			b.queue = append(b.queue[:i], b.queue[i+1:]...)
			break
		}
	}
	b.mu.Unlock()
	return existed
}

func (b *ActionBus) claimNextLocked(spokeID string, caps []string) (*ActionJob, time.Duration) {
	now := b.nowFn()
	nowMs := now.UnixMilli()
	b.purgeExpiredQueueLocked(nowMs)
	var retryAfter time.Duration
	for i := 0; i < len(b.queue); {
		j := b.queue[i]
		if slices.Contains(caps, j.capability) {
			if j.preferredSpoke != "" && !strings.EqualFold(j.preferredSpoke, spokeID) && b.isSpokeOnlineLocked(j.preferredSpoke, now) {
				ageMs := nowMs - j.CreatedAt
				if ageMs < preferredGraceMs {
					wait := time.Duration(preferredGraceMs-ageMs) * time.Millisecond
					if retryAfter == 0 || wait < retryAfter {
						retryAfter = wait
					}
					i++
					continue
				}
			}
			b.queue = append(b.queue[:i], b.queue[i+1:]...)
			j.claimedBy = spokeID
			return j, 0
		}
		i++
	}
	return nil, retryAfter
}

// Poll registers the Spoke heartbeat and waits up to waitDur for one matching job.
func (b *ActionBus) Poll(ctx context.Context, spokeID string, caps []string, waitDur time.Duration) *ActionJob {
	return b.PollWithPriority(ctx, spokeID, caps, defaultSpokePriority, waitDur)
}

// PollWithPriority registers the Spoke heartbeat with priority and waits up to waitDur for one matching job.
func (b *ActionBus) PollWithPriority(ctx context.Context, spokeID string, caps []string, priority int, waitDur time.Duration) *ActionJob {
	id := strings.TrimSpace(spokeID)
	if id == "" {
		return nil
	}
	cleanCaps := normalizeSpokeCaps(caps)
	b.HeartbeatWithPriority(id, cleanCaps, priority)
	if waitDur <= 0 || waitDur > 25*time.Second {
		waitDur = 20 * time.Second
	}
	deadline := time.NewTimer(waitDur)
	defer deadline.Stop()

	for {
		b.mu.Lock()
		job, retryAfter := b.claimNextLocked(id, cleanCaps)
		ch := b.waitCh
		b.mu.Unlock()
		if job != nil {
			return job
		}

		var graceTimer *time.Timer
		var graceCh <-chan time.Time
		if retryAfter > 0 {
			graceTimer = time.NewTimer(retryAfter)
			graceCh = graceTimer.C
		}

		select {
		case <-ch:
			if graceTimer != nil {
				graceTimer.Stop()
			}
			b.HeartbeatWithPriority(id, cleanCaps, priority)
		case <-graceCh:
			b.HeartbeatWithPriority(id, cleanCaps, priority)
		case <-deadline.C:
			if graceTimer != nil {
				graceTimer.Stop()
			}
			b.HeartbeatWithPriority(id, cleanCaps, priority)
			return nil
		case <-ctx.Done():
			if graceTimer != nil {
				graceTimer.Stop()
			}
			return nil
		}
	}
}

// Complete delivers a Spoke's execution outcome back to the waiting Dispatch caller.
func (b *ActionBus) Complete(jobID, spokeID string, ok bool, result json.RawMessage, errMsg string) error {
	sid := strings.TrimSpace(spokeID)
	if sid == "" {
		return ErrSpokeMismatch
	}
	b.mu.Lock()
	job, exists := b.inflight[strings.TrimSpace(jobID)]
	if !exists {
		b.mu.Unlock()
		return ErrJobNotFound
	}
	if job.claimedBy == "" || !strings.EqualFold(job.claimedBy, sid) {
		b.mu.Unlock()
		return ErrSpokeMismatch
	}
	job.ok = ok
	job.result = append(json.RawMessage(nil), result...)
	job.errMsg = strings.TrimSpace(errMsg)
	closeJobDoneLocked(job)
	delete(b.inflight, job.ID)
	b.mu.Unlock()
	return nil
}
