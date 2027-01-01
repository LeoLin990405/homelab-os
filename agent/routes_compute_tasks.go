package main

import (
	"net/http"
	"strings"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/workqueue"
)

func (h servicesRoutes) handleV2ComputeTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	rawNodes, _ := collectComputeNodesRaw(h.a)
	nodes, schedSnap := globalComputeScheduler.EnrichNodesAndSnapshot(h.a.life.cfg.DataDir, rawNodes)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{
		"ok":        true,
		"scheduler": schedSnap,
		"nodes":     nodes,
	})
}

func (h servicesRoutes) handleV2ComputeTaskSubmit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req TaskSubmitInput
	if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid task submit JSON")
		return
	}
	if strings.TrimSpace(req.SubmittedBy) == "" {
		req.SubmittedBy = actor.Label
	}
	rawNodes, _ := collectComputeNodesRaw(h.a)
	task, meta, err := globalComputeScheduler.Submit(h.a.life.cfg.DataDir, req, rawNodes)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	h.a.recordAudit("controlplane", "info", "compute task submitted", map[string]string{
		"taskId": task.ID, "status": task.Status, "host": task.AssignedHost, "actor": actor.Label,
	})
	emitWorkQueueEventBestEffort(r.Context(), h.a, workqueue.Event{
		Lane: workqueue.LaneBatch, App: firstNonEmptyStr(req.SubmittedBy, "ci-offload"), Kind: "job.enqueued",
		NodeID: task.AssignedHost, JobID: task.ID, OK: true,
		Summary: "算力作业入队 " + firstNonEmptyStr(task.Title, task.ID) + " → " + firstNonEmptyStr(task.AssignedHost, "queued"),
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "task": task, "meta": meta})
}

func (h servicesRoutes) handleV2ComputeTaskClaim(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req TaskClaimInput
	if err := decodeJSONBody(w, r, &req, 8<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid task claim JSON")
		return
	}
	if strings.TrimSpace(req.AgentID) == "" {
		req.AgentID = actor.Label
	}
	rawNodes, _ := collectComputeNodesRaw(h.a)
	task, claimed, reason, err := globalComputeScheduler.Claim(h.a.life.cfg.DataDir, req, rawNodes)
	if err != nil {
		writeAPIError(w, http.StatusNotFound, httpx.CodeNotFound, err.Error())
		return
	}
	if claimed {
		h.a.recordAudit("controlplane", "info", "compute task claimed", map[string]string{
			"taskId": task.ID, "host": task.AssignedHost, "agent": req.AgentID, "actor": actor.Label,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "claimed": claimed, "reason": reason, "task": task})
}

func (h servicesRoutes) handleV2ComputeTaskHeartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req TaskHeartbeatInput
	if err := decodeJSONBody(w, r, &req, 8<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid task heartbeat JSON")
		return
	}
	task, err := globalComputeScheduler.Heartbeat(h.a.life.cfg.DataDir, req)
	if err != nil {
		writeAPIError(w, http.StatusConflict, httpx.CodeBadRequest, err.Error())
		return
	}
	h.a.recordAudit("controlplane", "info", "compute task lease renewed", map[string]string{
		"taskId": task.ID, "host": task.AssignedHost, "actor": actor.Label,
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "task": task})
}

func (h servicesRoutes) handleV2ComputeTaskComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req TaskCompleteInput
	if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid task complete JSON")
		return
	}
	if actor.IsAdmin {
		req.Force = true
	}
	rawNodes, _ := collectComputeNodesRaw(h.a)
	task, err := globalComputeScheduler.Complete(h.a.life.cfg.DataDir, req, rawNodes)
	if err != nil {
		writeAPIError(w, http.StatusConflict, httpx.CodeBadRequest, err.Error())
		return
	}
	h.a.recordAudit("controlplane", "info", "compute task completed", map[string]string{
		"taskId": task.ID, "status": task.Status, "host": task.AssignedHost, "actor": actor.Label,
	})
	emitWorkQueueEventBestEffort(r.Context(), h.a, workqueue.Event{
		Lane: workqueue.LaneBatch, App: firstNonEmptyStr(task.SubmittedBy, "ci-offload"), Kind: "job.completed",
		NodeID: task.AssignedHost, JobID: task.ID, OK: task.Status == "done",
		Summary: "算力作业结束 " + firstNonEmptyStr(task.Title, task.ID) + " [" + task.Status + "]",
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "task": task})
}
