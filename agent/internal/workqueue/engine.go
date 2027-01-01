package workqueue

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cenkalti/backoff/v4"
	"github.com/hashicorp/golang-lru/v2/expirable"
	"github.com/sony/gobreaker/v2"
	"golang.org/x/time/rate"
	_ "modernc.org/sqlite"
)

const (
	DBFilename         = "homelab-workqueue.db"
	MaxRetainedEvents  = 20000
	DefaultLeaseTTLMs  = 60000
	DefaultBackoffBase = 2000
	DefaultBackoffCap  = 300000
	DefaultMaxAttempts = 3
	IdemLRUCapacity    = 4096
	IdemLRUTTL         = 15 * time.Minute
)

// ComposedLibraries lists the battle-tested 3rd-party libraries composed into this engine.
var ComposedLibraries = []string{
	"modernc.org/sqlite@v1.64.0 (WAL Event Store & Transactional Queue)",
	"github.com/sony/gobreaker/v2@v2.4.0 (Circuit Breakers)",
	"github.com/cenkalti/backoff/v4@v4.3.0 (Jittered Exponential Backoff)",
	"golang.org/x/time/rate@v0.16.0 (Per-Lane Token Bucket QoS)",
	"github.com/hashicorp/golang-lru/v2@v2.0.7 (Bounded Expirable Idempotency Cache)",
	"github.com/google/uuid@v1.6.0 (Collision-Free Job IDs)",
}

// QoS Lanes in strict priority order (0 = highest).
const (
	LaneRealtime    = "L0_realtime"
	LaneVideo       = "L1_video"
	LaneInteractive = "L2_interactive"
	LaneBatch       = "L3_batch"
	LaneBackground  = "L4_background"
)

var (
	ErrStaleFenceToken = errors.New("workqueue: stale fencing token (lease reclaimed by another worker)")
	ErrJobNotFound     = errors.New("workqueue: job not found")
	ErrInvalidLane     = errors.New("workqueue: invalid lane")
	errBackendFailed   = errors.New("workqueue: backend call failed")
)

func LanePriority(lane string) (int, bool) {
	switch strings.TrimSpace(lane) {
	case LaneRealtime:
		return 0, true
	case LaneVideo:
		return 1, true
	case LaneInteractive:
		return 2, true
	case LaneBatch:
		return 3, true
	case LaneBackground:
		return 4, true
	default:
		return 99, false
	}
}

// ComputeBackoffMs delegates jittered exponential backoff calculation to cenkalti/backoff/v4.
func ComputeBackoffMs(attempt int, baseMs, capMs int64) int64 {
	if attempt < 1 {
		attempt = 1
	}
	if baseMs < 100 {
		baseMs = DefaultBackoffBase
	}
	if capMs < baseMs {
		capMs = DefaultBackoffCap
	}
	bo := backoff.NewExponentialBackOff(
		backoff.WithInitialInterval(time.Duration(baseMs)*time.Millisecond),
		backoff.WithMaxInterval(time.Duration(capMs)*time.Millisecond),
		backoff.WithMultiplier(2.0),
		backoff.WithRandomizationFactor(0.25),
		backoff.WithMaxElapsedTime(0),
	)
	bo.Reset()
	var dur time.Duration
	steps := attempt
	if steps > 16 {
		steps = 16
	}
	for i := 0; i < steps; i++ {
		dur = bo.NextBackOff()
	}
	ms := dur.Milliseconds()
	minAllowed := int64(float64(baseMs) * 0.75)
	maxAllowed := int64(float64(capMs) * 1.25)
	if ms < minAllowed {
		return minAllowed
	}
	if ms > maxAllowed {
		return maxAllowed
	}
	return ms
}

// Event is an immutable, monotonically sequenced record in the SQLite WAL event_store.
type Event struct {
	Seq         int64   `json:"seq"`
	TsMs        int64   `json:"tsMs"`
	Lane        string  `json:"lane"`
	App         string  `json:"app"`
	Kind        string  `json:"kind"`
	NodeID      string  `json:"nodeId,omitempty"`
	JobID       string  `json:"jobId,omitempty"`
	LatencyMs   float64 `json:"latencyMs,omitempty"`
	OK          bool    `json:"ok"`
	Summary     string  `json:"summary"`
	PayloadJSON string  `json:"payloadJson,omitempty"`
}

// Job is a transactional multi-lane background task with idempotency, fencing token, retry backoff, and DLQ.
type Job struct {
	ID             string `json:"id"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
	Lane           string `json:"lane"`
	Priority       int    `json:"priority"`
	App            string `json:"app"`
	Kind           string `json:"kind"`
	TargetNode     string `json:"targetNode,omitempty"`
	Status         string `json:"status"` // queued | running | completed | dead_letter
	Attempt        int    `json:"attempt"`
	MaxAttempts    int    `json:"maxAttempts"`
	FenceToken     int64  `json:"fenceToken"`
	WorkerID       string `json:"workerId,omitempty"`
	LeaseUntilMs   int64  `json:"leaseUntilMs,omitempty"`
	RunAfterMs     int64  `json:"runAfterMs"`
	PayloadJSON    string `json:"payloadJson,omitempty"`
	ResultJSON     string `json:"resultJson,omitempty"`
	LastError      string `json:"lastError,omitempty"`
	CreatedAtMs    int64  `json:"createdAtMs"`
	UpdatedAtMs    int64  `json:"updatedAtMs"`
}

type EnqueueInput struct {
	ID             string `json:"id,omitempty"`
	IdempotencyKey string `json:"idempotencyKey,omitempty"`
	Lane           string `json:"lane"`
	App            string `json:"app"`
	Kind           string `json:"kind"`
	TargetNode     string `json:"targetNode,omitempty"`
	MaxAttempts    int    `json:"maxAttempts,omitempty"`
	PayloadJSON    string `json:"payloadJson,omitempty"`
	DelayMs        int64  `json:"delayMs,omitempty"`
}

// CircuitBreaker is the JSON view of a Sony gobreaker/v2 backend circuit breaker.
type CircuitBreaker struct {
	Backend     string  `json:"backend"`
	Fallback    string  `json:"fallback"`
	State       string  `json:"state"` // closed | open | half_open
	ConsecFails int     `json:"consecFails"`
	Threshold   int     `json:"threshold"`
	TotalCalls  int64   `json:"totalCalls"`
	TotalFails  int64   `json:"totalFails"`
	LastLatency float64 `json:"lastLatencyMs,omitempty"`
	LastError   string  `json:"lastError,omitempty"`
	Library     string  `json:"library"`
}

type managedBreaker struct {
	backend     string
	fallback    string
	threshold   uint32
	cb          *gobreaker.CircuitBreaker[struct{}]
	totalCalls  int64
	totalFails  int64
	lastLatency float64
	lastError   string
}

type LaneMetrics struct {
	Lane        string  `json:"lane"`
	Priority    int     `json:"priority"`
	Queued      int     `json:"queued"`
	Running     int     `json:"running"`
	Completed   int     `json:"completed"`
	DeadLetter  int     `json:"deadLetter"`
	EventsCount int     `json:"eventsCount"`
	P95Ms       float64 `json:"p95Ms"`
	RateLimit   float64 `json:"rateLimitPerSec"`
}

type VideoBoostState struct {
	Active         bool   `json:"active"`
	PauseRequested bool   `json:"pauseRequested,omitempty"`
	UntilMs        int64  `json:"untilMs,omitempty"`
	Reason         string `json:"reason,omitempty"`
	BulkNode       string `json:"bulkNode,omitempty"`
	BulkRttMs      int    `json:"bulkRttMs,omitempty"`
}

type Engine struct {
	dbPath    string
	db        *sql.DB
	writeMu   sync.Mutex
	subMu     sync.RWMutex
	subs      map[chan Event]struct{}
	cbMu      sync.Mutex
	breakers  map[string]*managedBreaker
	limiters  map[string]*rate.Limiter
	idemCache *expirable.LRU[string, Job]
	videoMu   sync.RWMutex
	videoMode VideoBoostState
	cbTimeout time.Duration
	nowFn     func() time.Time
}

func Open(dataDir string) (*Engine, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("workqueue: empty dataDir")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, DBFilename)
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(4)
	db.SetMaxIdleConns(2)

	e := &Engine{
		dbPath:    dbPath,
		db:        db,
		subs:      make(map[chan Event]struct{}),
		breakers:  make(map[string]*managedBreaker),
		limiters:  defaultLaneLimiters(),
		idemCache: expirable.NewLRU[string, Job](IdemLRUCapacity, nil, IdemLRUTTL),
		cbTimeout: 30 * time.Second,
		nowFn:     time.Now,
	}
	e.initDefaultBreakers()
	if err := e.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return e, nil
}

func defaultLaneLimiters() map[string]*rate.Limiter {
	return map[string]*rate.Limiter{
		LaneRealtime:    rate.NewLimiter(rate.Inf, 64),
		LaneVideo:       rate.NewLimiter(rate.Limit(50), 32),
		LaneInteractive: rate.NewLimiter(rate.Limit(30), 20),
		LaneBatch:       rate.NewLimiter(rate.Limit(10), 8),
		LaneBackground:  rate.NewLimiter(rate.Limit(4), 4),
	}
}

func (e *Engine) newManagedBreaker(backend, fallback string, threshold uint32) *managedBreaker {
	mb := &managedBreaker{
		backend:   backend,
		fallback:  fallback,
		threshold: threshold,
	}
	mb.cb = gobreaker.NewCircuitBreaker[struct{}](gobreaker.Settings{
		Name:        backend,
		MaxRequests: 1,
		Timeout:     e.cbTimeout,
		ReadyToTrip: func(counts gobreaker.Counts) bool {
			return counts.ConsecutiveFailures >= threshold
		},
		OnStateChange: func(name string, from, to gobreaker.State) {
			if to == gobreaker.StateOpen {
				_, _ = e.AppendEvent(context.Background(), Event{
					Lane: LaneRealtime, App: "gobreaker", Kind: "breaker.trip",
					NodeID: name, OK: false,
					Summary: fmt.Sprintf("Sony gobreaker 熔断 %s → 自动切备路 %s", name, fallback),
				})
			} else if from != gobreaker.StateClosed && to == gobreaker.StateClosed {
				_, _ = e.AppendEvent(context.Background(), Event{
					Lane: LaneRealtime, App: "gobreaker", Kind: "breaker.close",
					NodeID: name, OK: true,
					Summary: fmt.Sprintf("Sony gobreaker 恢复闭合 %s", name),
				})
			}
		},
	})
	return mb
}

func (e *Engine) initDefaultBreakers() {
	defs := [][2]string{
		{"m4a-sensenova", "m5-omlx"},
		{"m4a-asr-dual", "m5-minicpm"},
		{"m5-omlx", "m4a-ollama"},
		{"flash-rerank", "lexical-fallback"},
		{"flash-qsv", "nucbox-qsv"},
		{"nucbox-micro", "m4a-ollama"},
		{"nucbox-qsv", "m5-videotoolbox"},
		{"n100-video-bulk", "bwg-reality"},
	}
	for _, d := range defs {
		e.breakers[d[0]] = e.newManagedBreaker(d[0], d[1], 3)
	}
}

func (e *Engine) Close() error {
	if e == nil || e.db == nil {
		return nil
	}
	return e.db.Close()
}

func (e *Engine) nowMs() int64 {
	if e.nowFn != nil {
		return e.nowFn().UnixMilli()
	}
	return time.Now().UnixMilli()
}

func (e *Engine) migrate() error {
	const ddl = `
CREATE TABLE IF NOT EXISTS event_store (
	seq          INTEGER PRIMARY KEY AUTOINCREMENT,
	ts_ms        INTEGER NOT NULL,
	lane         TEXT NOT NULL,
	app          TEXT NOT NULL,
	kind         TEXT NOT NULL,
	node_id      TEXT NOT NULL DEFAULT '',
	job_id       TEXT NOT NULL DEFAULT '',
	latency_ms   REAL NOT NULL DEFAULT 0,
	ok           INTEGER NOT NULL DEFAULT 1,
	summary      TEXT NOT NULL DEFAULT '',
	payload_json TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_event_lane_seq ON event_store(lane, seq DESC);
CREATE INDEX IF NOT EXISTS idx_event_app_seq  ON event_store(app, seq DESC);

CREATE TABLE IF NOT EXISTS jobs (
	id              TEXT PRIMARY KEY,
	idempotency_key TEXT UNIQUE,
	lane            TEXT NOT NULL,
	priority        INTEGER NOT NULL,
	app             TEXT NOT NULL,
	kind            TEXT NOT NULL,
	target_node     TEXT NOT NULL DEFAULT '',
	status          TEXT NOT NULL,
	attempt         INTEGER NOT NULL DEFAULT 0,
	max_attempts    INTEGER NOT NULL DEFAULT 3,
	fence_token     INTEGER NOT NULL DEFAULT 0,
	worker_id       TEXT NOT NULL DEFAULT '',
	lease_until_ms  INTEGER NOT NULL DEFAULT 0,
	run_after_ms    INTEGER NOT NULL DEFAULT 0,
	payload_json    TEXT NOT NULL DEFAULT '',
	result_json     TEXT NOT NULL DEFAULT '',
	last_error      TEXT NOT NULL DEFAULT '',
	created_at_ms   INTEGER NOT NULL,
	updated_at_ms   INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_jobs_sched ON jobs(status, priority ASC, run_after_ms ASC, created_at_ms ASC);

CREATE TABLE IF NOT EXISTS compute_scheduler_state (
	id            INTEGER PRIMARY KEY CHECK (id = 1),
	tasks_json    BLOB NOT NULL,
	updated_at_ms INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS compute_event_outbox (
	dedup_key     TEXT PRIMARY KEY,
	event_seq     INTEGER NOT NULL DEFAULT 0,
	created_at_ms INTEGER NOT NULL
);
`
	_, err := e.db.Exec(ddl)
	return err
}

// LoadComputeTaskSnapshot returns the durable ComputeScheduler JSON snapshot stored in SQLite (if any).
func (e *Engine) LoadComputeTaskSnapshot(ctx context.Context) ([]byte, error) {
	var raw []byte
	err := e.db.QueryRowContext(ctx, `SELECT tasks_json FROM compute_scheduler_state WHERE id = 1`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return raw, nil
}

// CommitComputeTaskSnapshot atomically persists ComputeScheduler state and (when dedupKey != "")
// commits the corresponding event into event_store inside a SINGLE SQLite transaction (HL-04 / HL-05).
func (e *Engine) CommitComputeTaskSnapshot(ctx context.Context, tasksJSON []byte, dedupKey string, ev Event) (Event, error) {
	now := e.nowMs()
	if _, ok := LanePriority(ev.Lane); !ok {
		ev.Lane = LaneBatch
	}
	if ev.TsMs <= 0 {
		ev.TsMs = now
	}
	if math.IsNaN(ev.LatencyMs) || math.IsInf(ev.LatencyMs, 0) || ev.LatencyMs < 0 {
		ev.LatencyMs = 0
	}
	if strings.TrimSpace(ev.App) == "" {
		ev.App = "homelab-os"
	}
	okInt := 0
	if ev.OK {
		okInt = 1
	}

	e.writeMu.Lock()
	tx, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		e.writeMu.Unlock()
		return Event{}, err
	}
	rollback := func(cause error) (Event, error) {
		_ = tx.Rollback()
		e.writeMu.Unlock()
		return Event{}, cause
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO compute_scheduler_state(id, tasks_json, updated_at_ms) VALUES(1, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET tasks_json=excluded.tasks_json, updated_at_ms=excluded.updated_at_ms`,
		tasksJSON, now,
	); err != nil {
		return rollback(err)
	}

	emitted := false
	if dk := strings.TrimSpace(dedupKey); dk != "" {
		resOut, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO compute_event_outbox(dedup_key, event_seq, created_at_ms) VALUES(?, 0, ?)`,
			dk, now,
		)
		if err != nil {
			return rollback(err)
		}
		ins, _ := resOut.RowsAffected()
		if ins > 0 {
			resEv, err := tx.ExecContext(ctx,
				`INSERT INTO event_store(ts_ms, lane, app, kind, node_id, job_id, latency_ms, ok, summary, payload_json)
				 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				ev.TsMs, ev.Lane, ev.App, ev.Kind, ev.NodeID, ev.JobID, ev.LatencyMs, okInt, ev.Summary, ev.PayloadJSON,
			)
			if err != nil {
				return rollback(err)
			}
			if seq, idErr := resEv.LastInsertId(); idErr == nil {
				ev.Seq = seq
				_, _ = tx.ExecContext(ctx, `UPDATE compute_event_outbox SET event_seq=? WHERE dedup_key=?`, seq, dk)
			}
			emitted = true
		}
	}
	if err := tx.Commit(); err != nil {
		e.writeMu.Unlock()
		return Event{}, err
	}
	e.writeMu.Unlock()
	if emitted {
		e.broadcast(ev)
	}
	return ev, nil
}

func (e *Engine) Subscribe() chan Event {
	ch := make(chan Event, 64)
	e.subMu.Lock()
	e.subs[ch] = struct{}{}
	e.subMu.Unlock()
	return ch
}

func (e *Engine) Unsubscribe(ch chan Event) {
	e.subMu.Lock()
	delete(e.subs, ch)
	e.subMu.Unlock()
	close(ch)
}

func (e *Engine) broadcast(ev Event) {
	e.subMu.RLock()
	for ch := range e.subs {
		select {
		case ch <- ev:
		default:
		}
	}
	e.subMu.RUnlock()
}

func (e *Engine) AppendEvent(ctx context.Context, ev Event) (Event, error) {
	if _, ok := LanePriority(ev.Lane); !ok {
		ev.Lane = LaneInteractive
	}
	if ev.TsMs <= 0 {
		ev.TsMs = e.nowMs()
	}
	if math.IsNaN(ev.LatencyMs) || math.IsInf(ev.LatencyMs, 0) || ev.LatencyMs < 0 {
		ev.LatencyMs = 0
	}
	if strings.TrimSpace(ev.App) == "" {
		ev.App = "homelab-os"
	}
	okInt := 0
	if ev.OK {
		okInt = 1
	}

	e.writeMu.Lock()
	res, err := e.db.ExecContext(ctx,
		`INSERT INTO event_store(ts_ms, lane, app, kind, node_id, job_id, latency_ms, ok, summary, payload_json)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.TsMs, ev.Lane, ev.App, ev.Kind, ev.NodeID, ev.JobID, ev.LatencyMs, okInt, ev.Summary, ev.PayloadJSON,
	)
	if err == nil {
		if seq, idErr := res.LastInsertId(); idErr == nil {
			ev.Seq = seq
			if seq%500 == 0 {
				_, _ = e.db.ExecContext(ctx, `DELETE FROM event_store WHERE seq <= ?`, seq-MaxRetainedEvents)
			}
		}
	}
	e.writeMu.Unlock()
	if err != nil {
		return ev, err
	}
	e.broadcast(ev)
	return ev, nil
}

func (e *Engine) laneLimiter(lane string) *rate.Limiter {
	e.videoMu.RLock()
	lim := e.limiters[lane]
	e.videoMu.RUnlock()
	return lim
}

func (e *Engine) resetLaneLimitersLocked(videoActive bool) {
	if videoActive {
		e.limiters[LaneBatch] = rate.NewLimiter(rate.Limit(1), 1)
		e.limiters[LaneBackground] = rate.NewLimiter(0, 0)
	} else {
		e.limiters[LaneBatch] = rate.NewLimiter(rate.Limit(10), 8)
		e.limiters[LaneBackground] = rate.NewLimiter(rate.Limit(4), 4)
	}
}

func (e *Engine) SetVideoBoost(active bool, ttlSec int, reason, bulkNode string, bulkRttMs int) VideoBoostState {
	now := e.nowMs()
	if ttlSec < 60 {
		ttlSec = 3600
	}
	if ttlSec > 21600 {
		ttlSec = 21600
	}
	st := VideoBoostState{
		Active:    active,
		Reason:    strings.TrimSpace(reason),
		BulkNode:  strings.TrimSpace(bulkNode),
		BulkRttMs: bulkRttMs,
	}
	if active {
		st.UntilMs = now + int64(ttlSec)*1000
	}
	st.PauseRequested = active
	e.videoMu.Lock()
	e.videoMode = st
	e.resetLaneLimitersLocked(active)
	e.videoMu.Unlock()

	summary := "关闭观影优先模式，恢复 L3/L4 令牌桶全速配额"
	if active {
		summary = fmt.Sprintf("开启在线视频加速（出口 %s %dms · x/time/rate 限流 L3=1/s · 挂起 L4 后台）", st.BulkNode, st.BulkRttMs)
	}
	_, _ = e.AppendEvent(context.Background(), Event{
		Lane: LaneVideo, App: "video-qos", Kind: "video.accel",
		NodeID: "n100", OK: true, LatencyMs: float64(bulkRttMs), Summary: summary,
	})
	return st
}

func (e *Engine) GetVideoBoost() VideoBoostState {
	e.videoMu.Lock()
	defer e.videoMu.Unlock()
	if e.videoMode.Active && e.videoMode.UntilMs > 0 && e.nowMs() >= e.videoMode.UntilMs {
		e.videoMode.Active = false
		e.videoMode.PauseRequested = false
		e.resetLaneLimitersLocked(false)
	}
	return e.videoMode
}

func gobreakerStateStr(st gobreaker.State) string {
	switch st {
	case gobreaker.StateOpen:
		return "open"
	case gobreaker.StateHalfOpen:
		return "half_open"
	default:
		return "closed"
	}
}

// RecordBackendCall routes telemetry directly through Sony gobreaker/v2 Execute().
func (e *Engine) RecordBackendCall(backend string, ok bool, latencyMs float64, errMsg string) CircuitBreaker {
	key := strings.ToLower(strings.TrimSpace(backend))
	e.cbMu.Lock()
	mb := e.breakers[key]
	if mb == nil {
		mb = e.newManagedBreaker(key, "local-fallback", 3)
		e.breakers[key] = mb
	}
	mb.totalCalls++
	if !math.IsNaN(latencyMs) && !math.IsInf(latencyMs, 0) && latencyMs >= 0 {
		mb.lastLatency = math.Round(latencyMs*10) / 10
	}
	if !ok {
		mb.totalFails++
		mb.lastError = errMsg
	} else {
		mb.lastError = ""
	}
	cb := mb.cb
	e.cbMu.Unlock()

	_, _ = cb.Execute(func() (struct{}, error) {
		if ok {
			return struct{}{}, nil
		}
		return struct{}{}, errBackendFailed
	})

	e.cbMu.Lock()
	defer e.cbMu.Unlock()
	return e.snapshotBreakerLocked(mb)
}

func (e *Engine) snapshotBreakerLocked(mb *managedBreaker) CircuitBreaker {
	counts := mb.cb.Counts()
	return CircuitBreaker{
		Backend:     mb.backend,
		Fallback:    mb.fallback,
		State:       gobreakerStateStr(mb.cb.State()),
		ConsecFails: int(counts.ConsecutiveFailures),
		Threshold:   int(mb.threshold),
		TotalCalls:  mb.totalCalls,
		TotalFails:  mb.totalFails,
		LastLatency: mb.lastLatency,
		LastError:   mb.lastError,
		Library:     "sony/gobreaker/v2",
	}
}

func (e *Engine) ResolveBackend(backend string) (selected string, degraded bool, state string) {
	key := strings.ToLower(strings.TrimSpace(backend))
	e.cbMu.Lock()
	mb := e.breakers[key]
	e.cbMu.Unlock()
	if mb == nil {
		return key, false, "closed"
	}
	st := mb.cb.State()
	if st == gobreaker.StateOpen {
		return mb.fallback, true, "open"
	}
	return key, false, gobreakerStateStr(st)
}

func (e *Engine) BreakersSnapshot() []CircuitBreaker {
	e.cbMu.Lock()
	out := make([]CircuitBreaker, 0, len(e.breakers))
	for _, mb := range e.breakers {
		out = append(out, e.snapshotBreakerLocked(mb))
	}
	e.cbMu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].Backend < out[j].Backend })
	return out
}

func (e *Engine) ListEvents(ctx context.Context, lane, app string, sinceSeq int64, limit int) ([]Event, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var args []any
	var where []string
	if lane = strings.TrimSpace(lane); lane != "" && lane != "all" {
		where = append(where, "lane = ?")
		args = append(args, lane)
	}
	if app = strings.TrimSpace(app); app != "" && app != "all" {
		where = append(where, "app = ?")
		args = append(args, app)
	}
	if sinceSeq > 0 {
		where = append(where, "seq > ?")
		args = append(args, sinceSeq)
	}
	q := `SELECT seq, ts_ms, lane, app, kind, node_id, job_id, latency_ms, ok, summary, payload_json FROM event_store`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY seq DESC LIMIT ?"
	args = append(args, limit)

	rows, err := e.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Event, 0, limit)
	for rows.Next() {
		var ev Event
		var okInt int
		if err := rows.Scan(&ev.Seq, &ev.TsMs, &ev.Lane, &ev.App, &ev.Kind, &ev.NodeID, &ev.JobID, &ev.LatencyMs, &okInt, &ev.Summary, &ev.PayloadJSON); err != nil {
			return nil, err
		}
		ev.OK = okInt != 0
		out = append(out, ev)
	}
	return out, rows.Err()
}
