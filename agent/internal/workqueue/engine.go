package workqueue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

const (
	DBFilename         = "homelab-workqueue.db"
	MaxRetainedEvents  = 20000
	DefaultLeaseTTLMs  = 60000
	DefaultBackoffBase = 2000
	DefaultBackoffCap  = 300000
	DefaultMaxAttempts = 3
)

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
	shift := attempt - 1
	if shift > 16 {
		shift = 16
	}
	delay := baseMs * (int64(1) << shift)
	if delay <= 0 || delay > capMs {
		return capMs
	}
	return delay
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

// CircuitBreaker tracks per-backend consecutive failures with closed -> open -> half_open transitions.
type CircuitBreaker struct {
	Backend      string `json:"backend"`
	Fallback     string `json:"fallback"`
	State        string `json:"state"` // closed | open | half_open
	ConsecFails  int    `json:"consecFails"`
	Threshold    int    `json:"threshold"`
	OpenUntilMs  int64  `json:"openUntilMs,omitempty"`
	TotalCalls   int64  `json:"totalCalls"`
	TotalFails   int64  `json:"totalFails"`
	LastLatency  float64 `json:"lastLatencyMs,omitempty"`
	LastError    string `json:"lastError,omitempty"`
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
}

type VideoBoostState struct {
	Active    bool   `json:"active"`
	UntilMs   int64  `json:"untilMs,omitempty"`
	Reason    string `json:"reason,omitempty"`
	BulkNode  string `json:"bulkNode,omitempty"`
	BulkRttMs int    `json:"bulkRttMs,omitempty"`
}

type Engine struct {
	dbPath    string
	db        *sql.DB
	writeMu   sync.Mutex
	subMu     sync.RWMutex
	subs      map[chan Event]struct{}
	cbMu      sync.RWMutex
	breakers  map[string]*CircuitBreaker
	videoMu   sync.RWMutex
	videoMode VideoBoostState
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
		dbPath:   dbPath,
		db:       db,
		subs:     make(map[chan Event]struct{}),
		breakers: defaultBreakers(),
		nowFn:    time.Now,
	}
	if err := e.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return e, nil
}

func defaultBreakers() map[string]*CircuitBreaker {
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
	out := make(map[string]*CircuitBreaker, len(defs))
	for _, d := range defs {
		out[d[0]] = &CircuitBreaker{Backend: d[0], Fallback: d[1], State: "closed", Threshold: 3}
	}
	return out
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
`
	_, err := e.db.Exec(ddl)
	return err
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
	e.videoMu.Lock()
	e.videoMode = st
	e.videoMu.Unlock()

	summary := "关闭观影优先模式，恢复 L3/L4 全速批处理"
	if active {
		summary = fmt.Sprintf("开启在线视频加速模式（出口 %s %dms · 自动抑制 L4 后台与限流 L3 批处理）", st.BulkNode, st.BulkRttMs)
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
	}
	return e.videoMode
}

// RecordBackendCall updates the per-backend circuit breaker state machine (closed -> open -> half_open).
func (e *Engine) RecordBackendCall(backend string, ok bool, latencyMs float64, errMsg string) CircuitBreaker {
	now := e.nowMs()
	key := strings.ToLower(strings.TrimSpace(backend))
	var tripped, recovered bool
	e.cbMu.Lock()
	cb := e.breakers[key]
	if cb == nil {
		cb = &CircuitBreaker{Backend: key, Fallback: "local-fallback", State: "closed", Threshold: 3}
		e.breakers[key] = cb
	}
	cb.TotalCalls++
	if !math.IsNaN(latencyMs) && !math.IsInf(latencyMs, 0) && latencyMs >= 0 {
		cb.LastLatency = math.Round(latencyMs*10) / 10
	}
	if ok {
		if cb.State == "open" || cb.State == "half_open" {
			recovered = true
		}
		cb.State = "closed"
		cb.ConsecFails = 0
		cb.OpenUntilMs = 0
		cb.LastError = ""
	} else {
		cb.TotalFails++
		cb.ConsecFails++
		cb.LastError = errMsg
		if cb.ConsecFails >= cb.Threshold {
			if cb.State != "open" {
				tripped = true
			}
			cb.State = "open"
			cb.OpenUntilMs = now + 30_000
		}
	}
	snap := *cb
	e.cbMu.Unlock()

	if tripped {
		_, _ = e.AppendEvent(context.Background(), Event{
			Lane: LaneRealtime, App: "circuit-breaker", Kind: "breaker.trip",
			NodeID: key, OK: false, Summary: fmt.Sprintf("熔断器跳闸 %s → 自动切备路 %s（连续失败 %d 次）", key, snap.Fallback, snap.ConsecFails),
		})
	} else if recovered {
		_, _ = e.AppendEvent(context.Background(), Event{
			Lane: LaneRealtime, App: "circuit-breaker", Kind: "breaker.close",
			NodeID: key, OK: true, Summary: fmt.Sprintf("熔断器恢复闭合 %s", key),
		})
	}
	return snap
}

func (e *Engine) ResolveBackend(backend string) (selected string, degraded bool, state string) {
	now := e.nowMs()
	key := strings.ToLower(strings.TrimSpace(backend))
	e.cbMu.Lock()
	defer e.cbMu.Unlock()
	cb := e.breakers[key]
	if cb == nil {
		return key, false, "closed"
	}
	if cb.State == "open" {
		if now >= cb.OpenUntilMs {
			cb.State = "half_open"
			return key, false, "half_open"
		}
		return cb.Fallback, true, "open"
	}
	return key, false, cb.State
}

func (e *Engine) BreakersSnapshot() []CircuitBreaker {
	now := e.nowMs()
	e.cbMu.Lock()
	out := make([]CircuitBreaker, 0, len(e.breakers))
	for _, cb := range e.breakers {
		cp := *cb
		if cp.State == "open" && now >= cp.OpenUntilMs {
			cp.State = "half_open"
		}
		out = append(out, cp)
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

func marshalCompact(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
