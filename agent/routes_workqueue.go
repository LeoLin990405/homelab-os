package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/workqueue"
)

var (
	globalWQMu     sync.Mutex
	globalWQByDir  = map[string]*workqueue.Engine{}
)

func getWorkQueueEngine(a *Agent) (*workqueue.Engine, error) {
	dir := ""
	if a != nil {
		dir = strings.TrimSpace(a.life.cfg.DataDir)
	}
	if dir == "" {
		dir = defaultDataDir()
	}
	globalWQMu.Lock()
	defer globalWQMu.Unlock()
	if eng, ok := globalWQByDir[dir]; ok && eng != nil {
		return eng, nil
	}
	eng, err := workqueue.Open(dir)
	if err != nil {
		return nil, err
	}
	globalWQByDir[dir] = eng
	return eng, nil
}

func emitWorkQueueEventBestEffort(ctx context.Context, a *Agent, ev workqueue.Event) {
	if a == nil || strings.TrimSpace(a.life.cfg.DataDir) == "" {
		return
	}
	eng, err := getWorkQueueEngine(a)
	if err != nil || eng == nil {
		return
	}
	_, _ = eng.AppendEvent(ctx, ev)
}

func registerComputeWorkQueueSink(a *Agent) {
	globalComputeScheduler.SetEventCommitter(
		func(dataDir string, tasksJSON []byte, kind string, task ScheduledTask) error {
			eng, err := openWorkQueueForDir(dataDir, a)
			if err != nil {
				return err
			}
			dedupKey := ""
			var ev workqueue.Event
			if kind != "" {
				dedupKey = fmt.Sprintf("compute:%s:v%d:%s", task.ID, task.Version, kind)
				summary := "算力作业入队 " + firstNonEmptyStr(task.Title, task.ID) + " → " + firstNonEmptyStr(task.AssignedHost, "queued")
				okVal := true
				var latMs float64
				if kind == "job.completed" {
					okVal = task.Status == "done"
					if task.ClaimedAt > 0 && task.FinishedAt > task.ClaimedAt {
						latMs = float64(task.FinishedAt - task.ClaimedAt)
					}
					summary = fmt.Sprintf("算力作业结束 %s [%s] @ %s", firstNonEmptyStr(task.Title, task.ID), task.Status, firstNonEmptyStr(task.AssignedHost, "-"))
				}
				ev = workqueue.Event{
					Lane: workqueue.LaneBatch, App: firstNonEmptyStr(task.SubmittedBy, "ci-offload"),
					Kind: kind, NodeID: task.AssignedHost, JobID: task.ID, LatencyMs: latMs, OK: okVal,
					Summary: summary,
				}
			}
			_, err = eng.CommitComputeTaskSnapshot(context.Background(), tasksJSON, dedupKey, ev)
			return err
		},
		func(dataDir string) ([]byte, error) {
			eng, err := openWorkQueueForDir(dataDir, a)
			if err != nil {
				return nil, err
			}
			return eng.LoadComputeTaskSnapshot(context.Background())
		},
	)
}

func openWorkQueueForDir(dataDir string, a *Agent) (*workqueue.Engine, error) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" && a != nil {
		dir = strings.TrimSpace(a.life.cfg.DataDir)
	}
	if dir == "" {
		dir = defaultDataDir()
	}
	globalWQMu.Lock()
	defer globalWQMu.Unlock()
	if eng, ok := globalWQByDir[dir]; ok && eng != nil {
		return eng, nil
	}
	eng, err := workqueue.Open(dir)
	if err != nil {
		return nil, err
	}
	globalWQByDir[dir] = eng
	return eng, nil
}

type VideoRouteTelemetry struct {
	BulkGroup    string   `json:"bulkGroup"`
	BulkNode     string   `json:"bulkNode"`
	BulkRttMs    int      `json:"bulkRttMs"`
	UDPEnabled   bool     `json:"udpEnabled"`
	Candidates   []string `json:"candidates,omitempty"`
	DomesticMode string   `json:"domesticMode"`
	HWDecode     string   `json:"hwDecode"`
	QSVTranscode string   `json:"qsvTranscode"`
}

func probeLiveVideoRoute(ctx context.Context, a *Agent) VideoRouteTelemetry {
	out := VideoRouteTelemetry{
		BulkGroup:    "bulk",
		BulkNode:     "bwg-hy2",
		UDPEnabled:   true,
		DomesticMode: "DIRECT (Bilibili / iQiyi / Douyin 0-hop)",
		HWDecode:     "M5 Max Dual VideoToolbox (AV1/HEVC/ProRes)",
		QSVTranscode: "Flash UHD630 (211.8fps) + NucBox N100 AV1/HEVC (60.5fps)",
	}
	if a == nil || strings.TrimSpace(a.life.cfg.MihomoURL) == "" {
		return out
	}
	pCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	url := strings.TrimRight(a.life.cfg.MihomoURL, "/") + "/proxies/bulk"
	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, url, nil)
	if err != nil {
		return out
	}
	if sec := strings.TrimSpace(a.life.cfg.MihomoSecret); sec != "" {
		req.Header.Set("Authorization", "Bearer "+sec)
	}
	resp, err := (&http.Client{Timeout: 2 * time.Second}).Do(req)
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	var doc struct {
		Now     string   `json:"now"`
		UDP     bool     `json:"udp"`
		All     []string `json:"all"`
		History []struct {
			Delay int `json:"delay"`
		} `json:"history"`
	}
	if json.NewDecoder(resp.Body).Decode(&doc) == nil {
		if doc.Now != "" {
			out.BulkNode = doc.Now
		}
		out.UDPEnabled = doc.UDP
		out.Candidates = doc.All
		if len(doc.History) > 0 {
			out.BulkRttMs = doc.History[len(doc.History)-1].Delay
		}
	}
	return out
}

func (h servicesRoutes) handleV2WorkQueue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	eng, err := getWorkQueueEngine(h.a)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	lane := strings.TrimSpace(r.URL.Query().Get("lane"))
	app := strings.TrimSpace(r.URL.Query().Get("app"))
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 150 {
		limit = 40
	}

	lanes, _ := eng.LaneStats(r.Context())
	jobs, _ := eng.ListJobs(r.Context(), "all", 30)
	dlq, _ := eng.ListJobs(r.Context(), "dead_letter", 20)
	events, _ := eng.ListEvents(r.Context(), lane, app, 0, limit)
	vRoute := probeLiveVideoRoute(r.Context(), h.a)
	vBoost := eng.GetVideoBoost()
	if vBoost.BulkNode == "" {
		vBoost.BulkNode = vRoute.BulkNode
		vBoost.BulkRttMs = vRoute.BulkRttMs
	}

	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"ok":                true,
		"composedLibraries": workqueue.ComposedLibraries,
		"lanes":             lanes,
		"breakers":          eng.BreakersSnapshot(),
		"videoBoost":        vBoost,
		"videoRoute":        vRoute,
		"jobs":              jobs,
		"dlq":               dlq,
		"events":            events,
	})
}

func (h servicesRoutes) handleV2WorkQueueEventsStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, "streaming unsupported")
		return
	}
	eng, err := getWorkQueueEngine(h.a)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	laneFilter := strings.TrimSpace(r.URL.Query().Get("lane"))
	setSSEHeaders(w)
	ch := eng.Subscribe()
	defer eng.Unsubscribe(ch)

	_, _ = fmt.Fprintf(w, "event: ready\ndata: {\"ok\":true}\n\n")
	flusher.Flush()

	hb := time.NewTicker(15 * time.Second)
	defer hb.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-hb.C:
			_, _ = fmt.Fprintf(w, ": keepalive\n\n")
			flusher.Flush()
		case ev, open := <-ch:
			if !open {
				return
			}
			if laneFilter != "" && laneFilter != "all" && ev.Lane != laneFilter {
				continue
			}
			b, _ := json.Marshal(ev)
			_, _ = fmt.Fprintf(w, "event: workqueue\ndata: %s\n\n", b)
			flusher.Flush()
		}
	}
}

func (h servicesRoutes) handleV2WorkQueueEventIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	eng, err := getWorkQueueEngine(h.a)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	var req struct {
		Lane        string  `json:"lane"`
		App         string  `json:"app"`
		Kind        string  `json:"kind"`
		NodeID      string  `json:"nodeId"`
		Backend     string  `json:"backend"`
		LatencyMs   float64 `json:"latencyMs"`
		OK          *bool   `json:"ok"`
		Summary     string  `json:"summary"`
		ErrorMsg    string  `json:"error"`
		PayloadJSON string  `json:"payloadJson"`
	}
	if err := decodeJSONBody(w, r, &req, 32768); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON body")
		return
	}
	okVal := true
	if req.OK != nil {
		okVal = *req.OK
	}
	if strings.TrimSpace(req.Backend) != "" {
		eng.RecordBackendCall(req.Backend, okVal, req.LatencyMs, req.ErrorMsg)
	}
	ev, err := eng.AppendEvent(r.Context(), workqueue.Event{
		Lane: req.Lane, App: req.App, Kind: firstNonEmptyStr(req.Kind, "route.decision"),
		NodeID: req.NodeID, LatencyMs: req.LatencyMs, OK: okVal,
		Summary: req.Summary, PayloadJSON: req.PayloadJSON,
	})
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "event": ev})
}

func (h servicesRoutes) handleV2WorkQueueEnqueue(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	eng, err := getWorkQueueEngine(h.a)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	var in workqueue.EnqueueInput
	if err := decodeJSONBody(w, r, &in, 65536); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON body")
		return
	}
	j, dedup, err := eng.Enqueue(r.Context(), in)
	if err != nil {
		code := http.StatusInternalServerError
		if errors.Is(err, workqueue.ErrInvalidLane) {
			code = http.StatusBadRequest
		}
		writeAPIError(w, code, httpx.CodeBadRequest, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "deduplicated": dedup, "job": j})
}

func (h servicesRoutes) handleV2WorkQueueClaim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	eng, err := getWorkQueueEngine(h.a)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	var req struct {
		WorkerID     string   `json:"workerId"`
		LeaseTTLMs   int64    `json:"leaseTtlMs"`
		AllowedLanes []string `json:"allowedLanes"`
	}
	if err := decodeJSONBody(w, r, &req, 8192); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON body")
		return
	}
	j, claimed, err := eng.ClaimNext(r.Context(), req.WorkerID, req.LeaseTTLMs, req.AllowedLanes)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "claimed": claimed, "job": j})
}

func (h servicesRoutes) handleV2WorkQueueComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	eng, err := getWorkQueueEngine(h.a)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	var req struct {
		JobID      string  `json:"jobId"`
		FenceToken int64   `json:"fenceToken"`
		ResultJSON string  `json:"resultJson"`
		LatencyMs  float64 `json:"latencyMs"`
	}
	if err := decodeJSONBody(w, r, &req, 65536); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON body")
		return
	}
	j, err := eng.Complete(r.Context(), req.JobID, req.FenceToken, req.ResultJSON, req.LatencyMs)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, workqueue.ErrStaleFenceToken) {
			status = http.StatusConflict
		} else if errors.Is(err, workqueue.ErrJobNotFound) {
			status = http.StatusNotFound
		}
		writeAPIError(w, status, httpx.CodeConflict, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "job": j})
}

func (h servicesRoutes) handleV2WorkQueueFail(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	eng, err := getWorkQueueEngine(h.a)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	var req struct {
		JobID      string `json:"jobId"`
		FenceToken int64  `json:"fenceToken"`
		Error      string `json:"error"`
	}
	if err := decodeJSONBody(w, r, &req, 16384); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON body")
		return
	}
	j, err := eng.Fail(r.Context(), req.JobID, req.FenceToken, req.Error)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, workqueue.ErrStaleFenceToken) {
			status = http.StatusConflict
		} else if errors.Is(err, workqueue.ErrJobNotFound) {
			status = http.StatusNotFound
		}
		writeAPIError(w, status, httpx.CodeConflict, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "job": j})
}

func (h servicesRoutes) handleV2WorkQueueReplay(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "insufficient scope: ops required")
		return
	}
	eng, err := getWorkQueueEngine(h.a)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	var req struct {
		JobID string `json:"jobId"`
	}
	if err := decodeJSONBody(w, r, &req, 4096); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON body")
		return
	}
	j, err := eng.ReplayDLQ(r.Context(), req.JobID)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "job": j})
}

func (h servicesRoutes) handleV2WorkQueueVideoMode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "insufficient scope: ops required")
		return
	}
	eng, err := getWorkQueueEngine(h.a)
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, httpx.CodeInternalError, err.Error())
		return
	}
	var req struct {
		Active bool   `json:"active"`
		TTLSec int    `json:"ttlSec"`
		Reason string `json:"reason"`
	}
	if err := decodeJSONBody(w, r, &req, 4096); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid JSON body")
		return
	}
	vRoute := probeLiveVideoRoute(r.Context(), h.a)
	st := eng.SetVideoBoost(req.Active, req.TTLSec, firstNonEmptyStr(req.Reason, "online-video-playback"), vRoute.BulkNode, vRoute.BulkRttMs)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "videoBoost": st, "videoRoute": vRoute})
}
