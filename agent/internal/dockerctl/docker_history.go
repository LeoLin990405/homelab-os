package dockerctl

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

// 24 hours of per-container load, folded from the samples the existing
// Docker probe already takes. No collection of its own.
const (
	HistBucket = 5 * time.Minute
	HistPoints = 288
)

// StatSample holds one live Docker container resource sample.
type StatSample struct {
	CPUPct     float64
	MemMB      float64
	MemLimitMB float64
	Name       string
	Sampled    bool
	HasNet     bool
	NetRx      uint64
	NetTx      uint64
}

// HistPoint is one 5-minute folded container telemetry bucket.
type HistPoint struct {
	T   int64   `json:"t"` // bucket start, ms
	CPU float64 `json:"cpu"`
	Mem float64 `json:"mem"` // MB
	// Bytes in the bucket. Absent when the container shares the host network
	// or when no pair of consecutive readings of one container fell in it.
	Rx *int64 `json:"rx,omitempty"`
	Tx *int64 `json:"tx,omitempty"`
	n  int
}

// A copy that shares no memory with the bucket still being added to.
func (p HistPoint) clone() HistPoint {
	if p.Rx != nil {
		v := *p.Rx
		p.Rx = &v
	}
	if p.Tx != nil {
		v := *p.Tx
		p.Tx = &v
	}
	return p
}

// The last counters of one container instance. A new ID, a counter that went
// backwards or a gap in sampling starts over without producing a value.
type dockerNetBase struct {
	id     string
	rx, tx uint64
	at     time.Time
}

// AuditFunc records an operational or container audit event.
type AuditFunc func(category, level, summary string, fields map[string]string)

// History maintains 24h per-container resource history and lifecycle change detection.
type History struct {
	mu      sync.Mutex
	path    string
	loaded  bool
	series  map[string][]HistPoint
	open    map[string]*HistPoint
	lastNet map[string]dockerNetBase
	bucket  int64
	saving  atomic.Bool
	running map[string]bool // last observed set, nil before the first observation
	byUser  map[string]time.Time
	unwell  map[string]bool
}

// SetPath sets the persistence file path before first load.
func (h *History) SetPath(path string) {
	h.mu.Lock()
	if !h.loaded && path != "" {
		h.path = path
	}
	h.mu.Unlock()
}

func (h *History) loadLocked() {
	if h.loaded {
		return
	}
	h.loaded = true
	h.series, h.open, h.lastNet = map[string][]HistPoint{}, map[string]*HistPoint{}, map[string]dockerNetBase{}
	if h.path == "" {
		return
	}
	b, err := os.ReadFile(h.path)
	if err != nil || len(b) > 8<<20 {
		return
	}
	var saved struct {
		Series map[string][]HistPoint `json:"series"`
	}
	if json.Unmarshal(b, &saved) != nil {
		return
	}
	cutoff := time.Now().Add(-24 * time.Hour).UnixMilli()
	for name, pts := range saved.Series {
		if len(h.series) >= 64 || len(pts) > HistPoints {
			continue
		}
		keep := pts[:0]
		for _, p := range pts {
			if p.T >= cutoff {
				keep = append(keep, p)
			}
		}
		if len(keep) > 0 {
			h.series[name] = keep
		}
	}
}

// Observe folds one stats snapshot into the open 5-minute bucket and returns
// serialized JSON whenever a previous bucket closes and needs persistence.
func (h *History) Observe(now time.Time, stats map[string]StatSample) (save []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.loadLocked()
	bucket := now.Truncate(HistBucket).UnixMilli()
	if h.bucket != 0 && bucket != h.bucket {
		cutoff := now.Add(-24 * time.Hour).UnixMilli()
		for name, p := range h.open {
			pts := append(h.series[name], *p)
			for len(pts) > HistPoints || len(pts) > 0 && pts[0].T < cutoff {
				pts = pts[1:]
			}
			h.series[name] = pts
		}
		for name, pts := range h.series {
			if len(pts) == 0 || pts[len(pts)-1].T < cutoff {
				delete(h.series, name)
				delete(h.lastNet, name)
			}
		}
		h.open = map[string]*HistPoint{}
		if h.path != "" {
			save, _ = json.Marshal(map[string]any{"v": 1, "series": h.series})
		}
	}
	h.bucket = bucket
	for id, st := range stats {
		if st.Name == "" || !st.Sampled || h.open[st.Name] == nil && len(h.open) >= 64 {
			continue
		}
		p := h.open[st.Name]
		if p == nil {
			p = &HistPoint{T: bucket}
			h.open[st.Name] = p
		}
		p.n++
		p.CPU += (st.CPUPct - p.CPU) / float64(p.n)
		p.Mem += (st.MemMB - p.Mem) / float64(p.n)
		if !st.HasNet {
			delete(h.lastNet, st.Name)
			continue
		}
		prev, ok := h.lastNet[st.Name]
		if ok && prev.id == id && st.NetRx >= prev.rx && st.NetTx >= prev.tx && now.Sub(prev.at) >= 0 && now.Sub(prev.at) <= HistBucket {
			if p.Rx == nil {
				p.Rx, p.Tx = new(int64), new(int64)
			}
			*p.Rx += int64(st.NetRx - prev.rx)
			*p.Tx += int64(st.NetTx - prev.tx)
		}
		h.lastNet[st.Name] = dockerNetBase{id: id, rx: st.NetRx, tx: st.NetTx, at: now}
	}
	return save
}

// Points returns a deep copy of all closed buckets plus the open bucket for name.
func (h *History) Points(name string) []HistPoint {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.loadLocked()
	out := make([]HistPoint, 0, len(h.series[name])+1)
	for _, p := range h.series[name] {
		out = append(out, p.clone())
	}
	if p := h.open[name]; p != nil {
		out = append(out, p.clone())
	}
	for i := range out {
		out[i].CPU, out[i].Mem = sysx.Round1(out[i].CPU), sysx.Round1(out[i].Mem)
	}
	return out
}

// ObserveAndPersist folds stats, writes closed buckets asynchronously, and audits unexpected stops/starts.
func (h *History) ObserveAndPersist(now time.Time, stats map[string]StatSample, recordAudit AuditFunc) {
	if save := h.Observe(now, stats); save != nil && h.saving.CompareAndSwap(false, true) {
		h.mu.Lock()
		path := h.path
		h.mu.Unlock()
		go func() {
			defer sysx.RecoverTask("docker_history")
			defer h.saving.Store(false)
			if err := sysx.Replace(path, save, 0o600, false); err != nil {
				log.Printf("docker history persist failed (%s): %v", path, err)
			}
		}()
	}
	h.AuditContainerChanges(now, stats, recordAudit)
}

// AuditContainerChanges emits audit lines when containers leave or enter the running set unexpectedly.
func (h *History) AuditContainerChanges(now time.Time, stats map[string]StatSample, recordAudit AuditFunc) {
	running := make(map[string]bool, len(stats))
	for _, st := range stats {
		if st.Name != "" {
			running[st.Name] = true
		}
	}
	h.mu.Lock()
	prev := h.running
	h.running = running
	var stopped, started []string
	if prev != nil {
		for name := range prev {
			if !running[name] && now.Sub(h.byUser[name]) > 2*time.Minute {
				stopped = append(stopped, name)
			}
		}
		for name := range running {
			if !prev[name] && now.Sub(h.byUser[name]) > 2*time.Minute {
				started = append(started, name)
			}
		}
	}
	h.mu.Unlock()
	if recordAudit == nil {
		return
	}
	sort.Strings(stopped)
	sort.Strings(started)
	for _, name := range stopped {
		level := "warn"
		if Protection(name) != "" {
			level = "critical"
		}
		recordAudit("container", level, "容器 "+name+" 已停止运行", map[string]string{"container": name})
	}
	for _, name := range started {
		recordAudit("container", "info", "容器 "+name+" 开始运行", map[string]string{"container": name})
	}
}

// AuditContainerHealth emits one warning per container transitioning into unhealthy/restarting state.
func (h *History) AuditContainerHealth(list []model.DockerTelemetry, recordAudit AuditFunc) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.unwell == nil {
		h.unwell = map[string]bool{}
	}
	seen := map[string]bool{}
	for _, c := range list {
		low := strings.ToLower(c.Uptime)
		bad := strings.Contains(low, "unhealthy") || strings.HasPrefix(low, "restarting")
		seen[c.Name] = true
		if bad && !h.unwell[c.Name] && recordAudit != nil {
			recordAudit("container", "warn", "容器 "+c.Name+" 状态异常", map[string]string{"container": c.Name, "status": c.Uptime})
		}
		if bad {
			h.unwell[c.Name] = true
		} else {
			delete(h.unwell, c.Name)
		}
	}
	for name := range h.unwell {
		if !seen[name] {
			delete(h.unwell, name)
		}
	}
}

// NoteAction records an administrator-initiated container action to suppress duplicate stop/start audits.
func (h *History) NoteAction(name string) {
	h.mu.Lock()
	if h.byUser == nil {
		h.byUser = map[string]time.Time{}
	}
	if len(h.byUser) > 64 {
		clear(h.byUser)
	}
	h.byUser[name] = time.Now()
	h.mu.Unlock()
}

// ObserveAndPersistAt configures path if unset, persists closed buckets, and audits changes.
func (h *History) ObserveAndPersistAt(path string, now time.Time, stats map[string]StatSample, recordAudit AuditFunc) {
	h.SetPath(path)
	h.ObserveAndPersist(now, stats, recordAudit)
}

// HandleHistoryAt configures path if unset and serves the history endpoint.
func (h *History) HandleHistoryAt(w http.ResponseWriter, r *http.Request, path string) {
	h.SetPath(path)
	h.HandleHistory(w, r)
}

// HandleHistory serves the 24h folded resource history for a validated container name.
func (h *History) HandleHistory(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		httpx.WriteAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	name := r.URL.Query().Get("name")
	if !ContainerNameRE.MatchString(name) {
		httpx.WriteAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid container name")
		return
	}
	httpx.WriteJSON(w, map[string]any{"name": name, "bucketSec": int(HistBucket / time.Second), "points": h.Points(name)})
}
