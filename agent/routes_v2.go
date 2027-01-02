package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/auth"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/registry"
)

const maxActionResultBytes = 256 << 10

func (a *Agent) actionBus() *cp.ActionBus {
	a.sub.cpOnce.Do(func() {
		a.sub.cp = cp.NewActionBus()
	})
	return a.sub.cp
}

func (h servicesRoutes) registerV2(mux *http.ServeMux) {
	mux.HandleFunc("/api/v2/overview", h.handleV2Overview)
	mux.HandleFunc("/api/v2/machines", h.handleV2Machines)
	mux.HandleFunc("/api/v2/actions", h.handleV2Actions)
	mux.HandleFunc("/api/v2/actions/run", h.handleV2ActionRun)
	mux.HandleFunc("/api/v2/egress/audit", h.handleV2EgressAudit)
	mux.HandleFunc("/api/v2/egress/ping", h.handleV2EgressPing)
	mux.HandleFunc("/api/v2/mobile/shadowrocket", h.handleV2MobileShadowrocket)
	mux.HandleFunc("/api/v2/mobile/shadowrocket/action", h.handleV2MobileShadowrocketAction)
	mux.HandleFunc("/api/v2/silicon", h.handleV2Silicon)
	mux.HandleFunc("/api/v2/silicon/media/search", h.handleV2SiliconMediaSearch)
	mux.HandleFunc("/api/v2/portal/apps", h.handleV2PortalApps)
	mux.HandleFunc("/embed/", h.handleEmbedProxy)
	mux.HandleFunc("/api/v2/fleet/history", h.handleV2FleetHistory)
	mux.HandleFunc("/api/v2/fleet/discovered", h.handleV2FleetDiscovered)
	mux.HandleFunc("/api/v2/fleet/adopt", h.handleV2FleetAdopt)
	mux.HandleFunc("/api/v2/fleet/ignore", h.handleV2FleetIgnore)
	mux.HandleFunc("/api/v2/fleet/auto-register", h.handleV2FleetAutoRegister)
	mux.HandleFunc("/api/v2/insights/live", h.handleV2InsightsLive)
	mux.HandleFunc("/api/v2/ai/triage", h.handleV2AITriage)
	mux.HandleFunc("/api/v2/terminal/hosts", h.handleV2TerminalHosts)
	mux.HandleFunc("/api/v2/terminal/exec", h.handleV2TerminalExec)
	mux.HandleFunc("/api/v2/desktop/hosts", h.handleV2DesktopHosts)
	mux.HandleFunc("/api/v2/compute/capacity", h.handleV2ComputeCapacity)
	mux.HandleFunc("/api/v2/compute/tasks", h.handleV2ComputeTasks)
	mux.HandleFunc("/api/v2/compute/tasks/submit", h.handleV2ComputeTaskSubmit)
	mux.HandleFunc("/api/v2/compute/tasks/claim", h.handleV2ComputeTaskClaim)
	mux.HandleFunc("/api/v2/compute/tasks/heartbeat", h.handleV2ComputeTaskHeartbeat)
	mux.HandleFunc("/api/v2/compute/tasks/complete", h.handleV2ComputeTaskComplete)
	mux.HandleFunc("/api/v2/jobs", h.handleV2Jobs)
	mux.HandleFunc("/api/v2/jobs/get", h.handleV2JobsGet)
	mux.HandleFunc("/api/v2/jobs/run", h.handleV2JobsRun)
	mux.HandleFunc("/api/v2/jobs/cancel", h.handleV2JobsCancel)
	mux.HandleFunc("/api/v2/topology/home", h.handleV2TopologyHome)
	mux.HandleFunc("/api/v2/updates", h.handleV2Updates)
	mux.HandleFunc("/api/v2/updates/upgrade", h.handleV2UpdatesUpgrade)
	mux.HandleFunc("/api/v2/energy", h.handleV2Energy)
	mux.HandleFunc("/api/v2/energy/config", h.handleV2EnergyConfig)
	mux.HandleFunc("/api/v2/power-mode", h.handleV2PowerMode)
	mux.HandleFunc("/api/v2/power-mode/apply", h.handleV2PowerModeApply)
	mux.HandleFunc("/api/v2/elastic-governor", h.handleV2ElasticGovernor)
	mux.HandleFunc("/api/v2/elastic-governor/config", h.handleV2ElasticGovernorConfig)
	mux.HandleFunc("/api/v2/workqueue", h.handleV2WorkQueue)
	mux.HandleFunc("/api/v2/workqueue/events/stream", h.handleV2WorkQueueEventsStream)
	mux.HandleFunc("/api/v2/workqueue/events", h.handleV2WorkQueueEventIngest)
	mux.HandleFunc("/api/v2/workqueue/jobs/enqueue", h.handleV2WorkQueueEnqueue)
	mux.HandleFunc("/api/v2/workqueue/jobs/claim", h.handleV2WorkQueueClaim)
	mux.HandleFunc("/api/v2/workqueue/jobs/complete", h.handleV2WorkQueueComplete)
	mux.HandleFunc("/api/v2/workqueue/jobs/fail", h.handleV2WorkQueueFail)
	mux.HandleFunc("/api/v2/workqueue/jobs/replay", h.handleV2WorkQueueReplay)
	mux.HandleFunc("/api/v2/workqueue/video-mode", h.handleV2WorkQueueVideoMode)
	mux.HandleFunc("/api/v2/incidents", h.handleV2Incidents)
	mux.HandleFunc("/api/v2/incidents/report", h.handleV2IncidentReport)
	mux.HandleFunc("/api/v2/incidents/claim", h.handleV2IncidentClaim)
	mux.HandleFunc("/api/v2/incidents/update", h.handleV2IncidentUpdate)
	mux.HandleFunc("/api/v2/incidents/resolve", h.handleV2IncidentResolve)
	mux.HandleFunc("/api/v2/aps", h.handleV2APs)
	mux.HandleFunc("/api/v2/aps/action", h.handleV2APAction)
	mux.HandleFunc("/api/v2/switches", h.handleV2Switches)
	mux.HandleFunc("/api/v2/switches/action", h.handleV2SwitchAction)
	mux.HandleFunc("/api/v2/models", h.handleV2Models)
	mux.HandleFunc("/api/v2/models/ingest", h.handleV2ModelsIngest)
	mux.HandleFunc("/api/v2/models/policy", h.handleV2ModelsPolicy)
	mux.HandleFunc("/api/v2/models/route", h.handleV2ModelsRoute)
	mux.HandleFunc("/api/v2/models/action", h.handleV2ModelsAction)
	mux.HandleFunc("/api/v2/ai-assets", h.handleV2AIAssets)
	mux.HandleFunc("/api/v2/ai-assets/ingest", h.handleV2AIAssetsIngest)
	mux.HandleFunc("/api/v2/ai-assets/action", h.handleV2AIAssetsAction)
	mux.HandleFunc("/api/v2/ai-assets/recall", h.handleV2AIAssetsRecall)
	mux.HandleFunc("/api/v2/spokes/heartbeat", h.handleV2SpokeHeartbeat)
	mux.HandleFunc("/api/v2/spokes/poll", h.handleV2SpokePoll)
	mux.HandleFunc("/api/v2/spokes/result", h.handleV2SpokeResult)
}

func (h servicesRoutes) handleV2Overview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	b := aiBackend(h)
	ov := b.Overview(r.Context())
	alerts := b.FleetAlerts(r.Context())
	fleet := b.FleetStatus(r.Context(), mcp.FleetStatusRequest{})
	proxy := b.ProxyStatus(r.Context())
	h.a.cache.mu.RLock()
	spoke := h.a.cache.spoke.WithFreshness(time.Now())
	h.a.cache.mu.RUnlock()
	bus := h.a.actionBus()
	powerMode := globalPowerModeStore.get(h.a.life.cfg.DataDir, h.a.siteConfig()).Mode
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"gateway":       ov,
		"alerts":        alerts,
		"fleet":         fleet,
		"proxy":         proxy,
		"spoke":         spoke,
		"spokes":        bus.Spokes(),
		"recentActions": bus.RecentActions(15),
		"powerMode":     powerMode,
	})
}

func (h servicesRoutes) handleV2Machines(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	res := aiBackend(h).FleetStatus(r.Context(), mcp.FleetStatusRequest{
		Group:      strings.TrimSpace(q.Get("group")),
		Tag:        strings.TrimSpace(q.Get("tag")),
		OnlineOnly: q.Get("onlineOnly") == "1" || strings.EqualFold(q.Get("onlineOnly"), "true"),
		AlertsOnly: q.Get("alertsOnly") == "1" || strings.EqualFold(q.Get("alertsOnly"), "true"),
	})
	h.a.cache.mu.RLock()
	spoke := h.a.cache.spoke.WithFreshness(time.Now())
	h.a.cache.mu.RUnlock()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"fleet":  res,
		"spoke":  spoke,
		"spokes": h.a.actionBus().Spokes(),
	})
}

func (h servicesRoutes) handleV2Actions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	bus := h.a.actionBus()
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"spokes":  bus.Spokes(),
		"catalog": bus.Catalog(),
		"recent":  bus.RecentActions(40),
	})
}

func (h servicesRoutes) handleV2ActionRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		Action string         `json:"action"`
		Args   map[string]any `json:"args"`
	}
	if err := decodeJSONBody(w, r, &req, 32<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid action request JSON")
		return
	}
	action := strings.TrimSpace(req.Action)
	actor := actorFromRequest(r)

	// Built-in Hub-native L1 actions (executed directly on N100)
	if action == "network.proxy_select" || action == "machine.wake" {
		if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
			writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
			return
		}
		h.runHubAction(w, r, action, req.Args, actor)
		return
	}

	bus := h.a.actionBus()
	spec, ok := bus.Spec(action)
	if !ok {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "unknown action")
		return
	}
	if !actor.IsAdmin && !requestHasScope(r, spec.Scope) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "insufficient token scope for action")
		return
	}
	rec, err := bus.Dispatch(r.Context(), action, req.Args, actor.Label)
	if spec.Tier == "L1" || err != nil {
		lvl := "info"
		if err != nil {
			lvl = "warn"
		}
		h.a.recordAudit("controlplane", lvl, "控制面动作执行", map[string]string{
			"action": action, "actor": actor.Label, "status": rec.Status,
		})
	}
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, cp.ErrInvalidArguments) || errors.Is(err, cp.ErrUnknownAction) {
			code = http.StatusBadRequest
		} else if errors.Is(err, cp.ErrNoOnlineSpoke) {
			code = http.StatusServiceUnavailable
		} else if errors.Is(err, cp.ErrActionTimedOut) {
			code = http.StatusGatewayTimeout
		}
		writeAPIError(w, code, httpx.CodeInternalError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, rec)
}

func (h servicesRoutes) runHubAction(w http.ResponseWriter, r *http.Request, action string, args map[string]any, actor registry.Actor) {
	start := time.Now()
	b := aiBackend(h)
	var out any
	var err error
	switch action {
	case "network.proxy_select":
		group, _ := args["group"].(string)
		node, _ := args["node"].(string)
		out, err = b.SelectProxy(r.Context(), group, node, actor)
	case "machine.wake":
		mac, _ := args["mac"].(string)
		nodeID, _ := args["nodeId"].(string)
		out, err = b.WakeDevice(r.Context(), mcp.WakeDeviceRequest{MAC: mac, NodeID: nodeID}, actor)
	}
	rec := cp.ActionRecord{
		ID:         "hub_" + strconv.FormatInt(start.UnixNano(), 36),
		Action:     action,
		Tier:       "L1",
		Actor:      actor.Label,
		SpokeID:    "hub",
		Status:     "ok",
		DurationMs: time.Since(start).Milliseconds(),
		CreatedAt:  start.UnixMilli(),
		FinishedAt: time.Now().UnixMilli(),
	}
	if err != nil {
		rec.Status = "error"
		rec.Error = err.Error()
		h.a.actionBus().RecordExternal(rec)
		h.a.recordAudit("controlplane", "warn", "控制面动作执行", map[string]string{"action": action, "actor": actor.Label, "status": "error"})
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	raw, _ := json.Marshal(out)
	rec.Result = raw
	h.a.actionBus().RecordExternal(rec)
	h.a.recordAudit("controlplane", "info", "控制面动作执行", map[string]string{"action": action, "actor": actor.Label, "status": "ok"})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, rec)
}

func requestHasScope(r *http.Request, scope string) bool {
	dec, ok := auth.DecisionFromContext(r.Context())
	if !ok || dec.Token == nil {
		return false
	}
	return dec.Token.HasScope(scope) || (scope == auth.ScopeRead && dec.Token.HasScope(auth.ScopeOps))
}

func (h servicesRoutes) handleV2SpokeHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	if spokeID := strings.TrimSpace(q.Get("spokeId")); spokeID != "" && len(spokeID) <= 64 {
		var caps []string
		for _, c := range strings.Split(q.Get("caps"), ",") {
			if v := strings.TrimSpace(c); v != "" {
				caps = append(caps, v)
			}
		}
		priority, _ := strconv.Atoi(q.Get("priority"))
		h.a.actionBus().HeartbeatWithPriority(spokeID, caps, priority)
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"ok":     true,
		"policy": buildLiveSpokePolicy(h.a),
	})
}

func (h servicesRoutes) handleV2SpokePoll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	spokeID := strings.TrimSpace(q.Get("spokeId"))
	if spokeID == "" || len(spokeID) > 64 {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "spokeId required")
		return
	}
	var caps []string
	for _, c := range strings.Split(q.Get("caps"), ",") {
		if v := strings.TrimSpace(c); v != "" {
			caps = append(caps, v)
		}
	}
	waitSec, _ := strconv.Atoi(q.Get("wait"))
	if waitSec <= 0 || waitSec > 25 {
		waitSec = 20
	}
	priority, _ := strconv.Atoi(q.Get("priority"))
	job := h.a.actionBus().PollWithPriority(r.Context(), spokeID, caps, priority, time.Duration(waitSec)*time.Second)
	if job == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, job)
}

func (h servicesRoutes) handleV2SpokeResult(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var req struct {
		JobID   string          `json:"jobId"`
		SpokeID string          `json:"spokeId"`
		OK      bool            `json:"ok"`
		Result  json.RawMessage `json:"result"`
		Error   string          `json:"error"`
	}
	if err := decodeJSONBody(w, r, &req, maxActionResultBytes); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid spoke result JSON")
		return
	}
	if err := h.a.actionBus().Complete(req.JobID, req.SpokeID, req.OK, req.Result, req.Error); err != nil {
		h.a.recordAudit("spoke", "warn", "Spoke 动作回执异常", map[string]string{"jobId": req.JobID, "spokeId": req.SpokeID})
		writeAPIError(w, http.StatusConflict, httpx.CodeConflict, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true})
}
