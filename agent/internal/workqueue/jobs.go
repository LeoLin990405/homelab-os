package workqueue

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/google/uuid"
)

func newJobID() string {
	return "wq_" + strings.ReplaceAll(uuid.NewString(), "-", "")[:12]
}

func scanJobRow(scanner interface{ Scan(dest ...any) error }) (Job, error) {
	var j Job
	var idem sql.NullString
	err := scanner.Scan(
		&j.ID, &idem, &j.Lane, &j.Priority, &j.App, &j.Kind, &j.TargetNode,
		&j.Status, &j.Attempt, &j.MaxAttempts, &j.FenceToken, &j.WorkerID,
		&j.LeaseUntilMs, &j.RunAfterMs, &j.PayloadJSON, &j.ResultJSON,
		&j.LastError, &j.CreatedAtMs, &j.UpdatedAtMs,
	)
	if idem.Valid {
		j.IdempotencyKey = idem.String
	}
	return j, err
}

const jobSelectCols = `id, idempotency_key, lane, priority, app, kind, target_node, status, attempt, max_attempts, fence_token, worker_id, lease_until_ms, run_after_ms, payload_json, result_json, last_error, created_at_ms, updated_at_ms`

// Enqueue inserts a job atomically with idempotency-key deduplication (ZERO double-execution).
func (e *Engine) Enqueue(ctx context.Context, in EnqueueInput) (Job, bool, error) {
	prio, ok := LanePriority(in.Lane)
	if !ok {
		return Job{}, false, ErrInvalidLane
	}
	now := e.nowMs()
	maxAtt := in.MaxAttempts
	if maxAtt < 1 {
		maxAtt = DefaultMaxAttempts
	}
	if maxAtt > 10 {
		maxAtt = 10
	}
	id := strings.TrimSpace(in.ID)
	if id == "" {
		id = newJobID()
	}
	app := strings.TrimSpace(in.App)
	if app == "" {
		app = "homelab-os"
	}
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "generic"
	}
	runAfter := now
	if in.DelayMs > 0 {
		runAfter += in.DelayMs
	}
	idemKey := strings.TrimSpace(in.IdempotencyKey)
	if idemKey != "" && e.idemCache != nil {
		if cached, hit := e.idemCache.Get(idemKey); hit {
			// WQ1 contract: return stable jobId + current authoritative DB state (not stale queued cache)
			row := e.db.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE id = ?`, cached.ID)
			if live, err := scanJobRow(row); err == nil {
				e.idemCache.Add(idemKey, live)
				return live, true, nil
			}
			return cached, true, nil
		}
	}
	var idemArg any
	if idemKey != "" {
		idemArg = idemKey
	}

	e.writeMu.Lock()
	if idemKey != "" {
		row := e.db.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE idempotency_key = ?`, idemKey)
		if existing, err := scanJobRow(row); err == nil {
			e.writeMu.Unlock()
			if e.idemCache != nil {
				e.idemCache.Add(idemKey, existing)
			}
			return existing, true, nil
		}
	}
	j := Job{
		ID:             id,
		IdempotencyKey: idemKey,
		Lane:           in.Lane,
		Priority:       prio,
		App:            app,
		Kind:           kind,
		TargetNode:     strings.TrimSpace(in.TargetNode),
		Status:         "queued",
		Attempt:        0,
		MaxAttempts:    maxAtt,
		FenceToken:     0,
		RunAfterMs:     runAfter,
		PayloadJSON:    in.PayloadJSON,
		CreatedAtMs:    now,
		UpdatedAtMs:    now,
	}
	_, err := e.db.ExecContext(ctx,
		`INSERT INTO jobs(id, idempotency_key, lane, priority, app, kind, target_node, status, attempt, max_attempts, fence_token, worker_id, lease_until_ms, run_after_ms, payload_json, result_json, last_error, created_at_ms, updated_at_ms)
		 VALUES(?, ?, ?, ?, ?, ?, ?, 'queued', 0, ?, 0, '', 0, ?, ?, '', '', ?, ?)`,
		j.ID, idemArg, j.Lane, j.Priority, j.App, j.Kind, j.TargetNode, j.MaxAttempts, j.RunAfterMs, j.PayloadJSON, now, now,
	)
	e.writeMu.Unlock()
	if err != nil {
		return Job{}, false, err
	}
	if idemKey != "" && e.idemCache != nil {
		e.idemCache.Add(idemKey, j)
	}

	_, _ = e.AppendEvent(ctx, Event{
		Lane: j.Lane, App: j.App, Kind: "job.enqueued", NodeID: j.TargetNode, JobID: j.ID, OK: true,
		Summary: fmt.Sprintf("[%s] %s 入队 %s（幂等=%v）", j.Lane, j.App, j.Kind, idemKey != ""),
	})
	return j, false, nil
}

// ClaimNext atomically claims the highest-priority runnable job with monotonic fencing token
// and L0/L1 Video Boost preemption (yields L4_background when Video Boost or L0/L1 active).
func (e *Engine) ClaimNext(ctx context.Context, workerID string, leaseTTLMs int64, allowedLanes []string) (Job, bool, error) {
	workerID = strings.TrimSpace(workerID)
	if workerID == "" {
		workerID = "worker-anon"
	}
	if leaseTTLMs < 5000 {
		leaseTTLMs = DefaultLeaseTTLMs
	}
	now := e.nowMs()
	videoBoost := e.GetVideoBoost().Active

	e.writeMu.Lock()

	// Reclaim expired leases first inside the same critical section (HL-08: propagate errors).
	if _, err := e.reapExpiredLocked(ctx, now); err != nil {
		e.writeMu.Unlock()
		return Job{}, false, err
	}

	// Check if L0_realtime or L1_video currently has running jobs -> preempt L4_background & cap L3_batch (HL-07).
	var hiActive int
	if err := e.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE status = 'running' AND priority <= 1`).Scan(&hiActive); err != nil {
		e.writeMu.Unlock()
		return Job{}, false, err
	}
	hiPressure := videoBoost || hiActive > 0
	maxAllowedPrio := 4
	if hiPressure {
		maxAllowedPrio = 3 // Yield L4_background completely while Video Boost or L0/L1 realtime active!
	}

	var args []any
	q := `SELECT ` + jobSelectCols + ` FROM jobs WHERE status = 'queued' AND run_after_ms <= ? AND priority <= ?`
	args = append(args, now, maxAllowedPrio)
	if len(allowedLanes) > 0 {
		ph := make([]string, len(allowedLanes))
		for i, l := range allowedLanes {
			ph[i] = "?"
			args = append(args, strings.TrimSpace(l))
		}
		q += ` AND lane IN (` + strings.Join(ph, ",") + `)`
	}
	q += ` ORDER BY priority ASC, run_after_ms ASC, created_at_ms ASC LIMIT 1`

	j, err := scanJobRow(e.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		e.writeMu.Unlock()
		return Job{}, false, nil
	}
	if err != nil {
		e.writeMu.Unlock()
		return Job{}, false, err
	}

	// Enforce Video Boost OR L0/L1 high-priority batch cap & golang.org/x/time/rate lane token bucket (HL-07).
	if hiPressure && j.Priority == 3 {
		var batchRunning int
		if err := e.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM jobs WHERE status = 'running' AND priority = 3`).Scan(&batchRunning); err != nil {
			e.writeMu.Unlock()
			return Job{}, false, err
		}
		if batchRunning >= 1 {
			e.writeMu.Unlock()
			return Job{}, false, nil
		}
	}
	if lim := e.laneLimiter(j.Lane); lim != nil && !lim.Allow() {
		e.writeMu.Unlock()
		return Job{}, false, nil
	}

	nextFence := j.FenceToken + 1
	nextAttempt := j.Attempt + 1
	leaseUntil := now + leaseTTLMs
	res, err := e.db.ExecContext(ctx,
		`UPDATE jobs SET status='running', attempt=?, fence_token=?, worker_id=?, lease_until_ms=?, updated_at_ms=?
		 WHERE id=? AND status='queued' AND fence_token=?`,
		nextAttempt, nextFence, workerID, leaseUntil, now, j.ID, j.FenceToken,
	)
	e.writeMu.Unlock()
	if err != nil {
		return Job{}, false, err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return Job{}, false, nil
	}
	j.Status = "running"
	j.Attempt = nextAttempt
	j.FenceToken = nextFence
	j.WorkerID = workerID
	j.LeaseUntilMs = leaseUntil
	j.UpdatedAtMs = now

	_, _ = e.AppendEvent(ctx, Event{
		TsMs: now, Lane: j.Lane, App: j.App, Kind: "job.claimed", NodeID: j.WorkerID, JobID: j.ID, OK: true,
		Summary: fmt.Sprintf("[%s] %s 领单 %s（attempt %d/%d, fence=%d）", j.Lane, j.WorkerID, j.Kind, j.Attempt, j.MaxAttempts, j.FenceToken),
	})
	return j, true, nil
}

// Complete marks a running job completed ONLY if fenceToken matches (Kleppmann fencing guarantee).
func (e *Engine) Complete(ctx context.Context, jobID string, fenceToken int64, resultJSON string, latencyMs float64) (Job, error) {
	now := e.nowMs()
	e.writeMu.Lock()
	j, err := scanJobRow(e.db.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE id=?`, jobID))
	if errors.Is(err, sql.ErrNoRows) {
		e.writeMu.Unlock()
		return Job{}, ErrJobNotFound
	}
	if err != nil {
		e.writeMu.Unlock()
		return Job{}, err
	}
	if j.Status != "running" || j.FenceToken != fenceToken {
		e.writeMu.Unlock()
		return j, ErrStaleFenceToken
	}
	_, err = e.db.ExecContext(ctx,
		`UPDATE jobs SET status='completed', result_json=?, lease_until_ms=0, updated_at_ms=?
		 WHERE id=? AND status='running' AND fence_token=?`,
		resultJSON, now, jobID, fenceToken,
	)
	e.writeMu.Unlock()
	if err != nil {
		return Job{}, err
	}
	j.Status = "completed"
	j.ResultJSON = resultJSON
	j.LeaseUntilMs = 0
	j.UpdatedAtMs = now
	_, _ = e.AppendEvent(ctx, Event{
		Lane: j.Lane, App: j.App, Kind: "job.completed", NodeID: j.WorkerID, JobID: j.ID, OK: true,
		LatencyMs: latencyMs,
		Summary:   fmt.Sprintf("[%s] %s 完成（%.0fms, fence=%d）", j.Lane, j.Kind, latencyMs, j.FenceToken),
	})
	return j, nil
}

// Fail transitions a running job to exponential-backoff retry or dead_letter (DLQ) with fencing check.
func (e *Engine) Fail(ctx context.Context, jobID string, fenceToken int64, errMsg string) (Job, error) {
	now := e.nowMs()
	e.writeMu.Lock()
	j, err := scanJobRow(e.db.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE id=?`, jobID))
	if errors.Is(err, sql.ErrNoRows) {
		e.writeMu.Unlock()
		return Job{}, ErrJobNotFound
	}
	if err != nil {
		e.writeMu.Unlock()
		return Job{}, err
	}
	if j.Status != "running" || j.FenceToken != fenceToken {
		e.writeMu.Unlock()
		return j, ErrStaleFenceToken
	}

	nextStatus := "dead_letter"
	runAfter := now
	evKind := "job.dlq"
	if j.Attempt < j.MaxAttempts {
		nextStatus = "queued"
		runAfter = now + ComputeBackoffMs(j.Attempt, DefaultBackoffBase, DefaultBackoffCap)
		evKind = "job.retried"
	}
	_, err = e.db.ExecContext(ctx,
		`UPDATE jobs SET status=?, last_error=?, lease_until_ms=0, run_after_ms=?, updated_at_ms=?
		 WHERE id=? AND status='running' AND fence_token=?`,
		nextStatus, errMsg, runAfter, now, jobID, fenceToken,
	)
	e.writeMu.Unlock()
	if err != nil {
		return Job{}, err
	}
	j.Status = nextStatus
	j.LastError = errMsg
	j.LeaseUntilMs = 0
	j.RunAfterMs = runAfter
	j.UpdatedAtMs = now
	_, _ = e.AppendEvent(ctx, Event{
		Lane: j.Lane, App: j.App, Kind: evKind, NodeID: j.WorkerID, JobID: j.ID, OK: false,
		Summary: fmt.Sprintf("[%s] %s → %s（attempt %d/%d: %s）", j.Lane, j.Kind, nextStatus, j.Attempt, j.MaxAttempts, errMsg),
	})
	return j, nil
}

// ReplayDLQ moves a dead-lettered job back to queued with attempt=0 so operators can replay cleanly.
func (e *Engine) ReplayDLQ(ctx context.Context, jobID string) (Job, error) {
	now := e.nowMs()
	e.writeMu.Lock()
	j, err := scanJobRow(e.db.QueryRowContext(ctx, `SELECT `+jobSelectCols+` FROM jobs WHERE id=?`, jobID))
	if errors.Is(err, sql.ErrNoRows) {
		e.writeMu.Unlock()
		return Job{}, ErrJobNotFound
	}
	if err != nil {
		e.writeMu.Unlock()
		return Job{}, err
	}
	if j.Status != "dead_letter" {
		e.writeMu.Unlock()
		return j, fmt.Errorf("workqueue: job %s is %s, not dead_letter", jobID, j.Status)
	}
	_, err = e.db.ExecContext(ctx,
		`UPDATE jobs SET status='queued', attempt=0, worker_id='', lease_until_ms=0, run_after_ms=?, last_error='', updated_at_ms=?
		 WHERE id=? AND status='dead_letter'`,
		now, now, jobID,
	)
	e.writeMu.Unlock()
	if err != nil {
		return Job{}, err
	}
	j.Status = "queued"
	j.Attempt = 0
	j.WorkerID = ""
	j.LeaseUntilMs = 0
	j.RunAfterMs = now
	j.LastError = ""
	j.UpdatedAtMs = now
	_, _ = e.AppendEvent(ctx, Event{
		Lane: j.Lane, App: j.App, Kind: "job.replayed", JobID: j.ID, OK: true,
		Summary: fmt.Sprintf("[%s] 死信重放 %s", j.Lane, j.Kind),
	})
	return j, nil
}

func (e *Engine) ReapExpiredLeases(ctx context.Context) (int, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	return e.reapExpiredLocked(ctx, e.nowMs())
}

func (e *Engine) reapExpiredLocked(ctx context.Context, now int64) (int, error) {
	rows, err := e.db.QueryContext(ctx,
		`SELECT id, attempt, max_attempts FROM jobs WHERE status='running' AND lease_until_ms > 0 AND lease_until_ms <= ?`, now)
	if err != nil {
		return 0, err
	}
	type expItem struct {
		id      string
		attempt int
		maxAtt  int
	}
	var items []expItem
	for rows.Next() {
		var it expItem
		if err := rows.Scan(&it.id, &it.attempt, &it.maxAtt); err != nil {
			_ = rows.Close()
			return 0, err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return 0, err
	}
	_ = rows.Close()

	reaped := 0
	for _, it := range items {
		nextSt := "dead_letter"
		runAfter := now
		if it.attempt < it.maxAtt {
			nextSt = "queued"
			runAfter = now + ComputeBackoffMs(it.attempt, DefaultBackoffBase, DefaultBackoffCap)
		}
		res, err := e.db.ExecContext(ctx,
			`UPDATE jobs SET status=?, lease_until_ms=0, run_after_ms=?, last_error='lease_expired', updated_at_ms=? WHERE id=? AND status='running'`,
			nextSt, runAfter, now, it.id,
		)
		if err != nil {
			return reaped, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			reaped += int(n)
		}
	}
	return reaped, nil
}

func (e *Engine) ListJobs(ctx context.Context, status string, limit int) ([]Job, error) {
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	var args []any
	q := `SELECT ` + jobSelectCols + ` FROM jobs`
	if status = strings.TrimSpace(status); status != "" && status != "all" {
		q += ` WHERE status = ?`
		args = append(args, status)
	}
	q += ` ORDER BY updated_at_ms DESC LIMIT ?`
	args = append(args, limit)
	rows, err := e.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Job, 0, limit)
	for rows.Next() {
		j, err := scanJobRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

func (e *Engine) LaneStats(ctx context.Context) ([]LaneMetrics, error) {
	lanes := []string{LaneRealtime, LaneVideo, LaneInteractive, LaneBatch, LaneBackground}
	byLane := make(map[string]*LaneMetrics, len(lanes))
	for i, l := range lanes {
		limVal := 0.0
		if lim := e.laneLimiter(l); lim != nil {
			limVal = float64(lim.Limit())
			if math.IsInf(limVal, 0) {
				limVal = 999
			}
		}
		byLane[l] = &LaneMetrics{Lane: l, Priority: i, RateLimit: limVal}
	}
	rows, err := e.db.QueryContext(ctx, `SELECT lane, status, COUNT(*) FROM jobs GROUP BY lane, status`)
	if err == nil {
		for rows.Next() {
			var l, st string
			var cnt int
			if rows.Scan(&l, &st, &cnt) == nil {
				if m := byLane[l]; m != nil {
					switch st {
					case "queued":
						m.Queued = cnt
					case "running":
						m.Running = cnt
					case "completed":
						m.Completed = cnt
					case "dead_letter":
						m.DeadLetter = cnt
					}
				}
			}
		}
		_ = rows.Close()
	}
	// Compute per-lane event count & P95 latency over recent 200 events per lane.
	for _, l := range lanes {
		m := byLane[l]
		_ = e.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM event_store WHERE lane = ?`, l).Scan(&m.EventsCount)
		lRows, lErr := e.db.QueryContext(ctx, `SELECT latency_ms FROM event_store WHERE lane = ? AND latency_ms > 0 ORDER BY seq DESC LIMIT 200`, l)
		if lErr == nil {
			var vals []float64
			for lRows.Next() {
				var v float64
				if lRows.Scan(&v) == nil {
					vals = append(vals, v)
				}
			}
			_ = lRows.Close()
			if len(vals) > 0 {
				sort.Float64s(vals)
				idx := int(math.Ceil(0.95*float64(len(vals)))) - 1
				if idx < 0 {
					idx = 0
				}
				if idx >= len(vals) {
					idx = len(vals) - 1
				}
				m.P95Ms = math.Round(vals[idx]*10) / 10
			}
		}
	}
	out := make([]LaneMetrics, 0, len(lanes))
	for _, l := range lanes {
		out = append(out, *byLane[l])
	}
	return out, nil
}
