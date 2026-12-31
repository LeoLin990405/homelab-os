package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/httpx"
)

func runManagedJobWorker(a *Agent, dataDir string, job ManagedJob, localGw bool, jobCtx context.Context, cancel context.CancelFunc) {
	defer recoverTask("job.run")
	defer cancel()
	if localGw {
		res := runLocalGatewayShell(jobCtx, job.Cmd, job.Cwd)
		status := "ok"
		errMsg := ""
		if errors.Is(jobCtx.Err(), context.Canceled) {
			status = "cancelled"
		} else if !res.OK {
			status = "error"
		}
		globalJobStore.finish(dataDir, job.ID, status, res.ExitCode, res.Stdout, res.Stderr, errMsg)
		completeBoundTask(a, dataDir, job, status, res.ExitCode, errMsg)
		return
	}
	args := map[string]any{"host": job.Host, "cmd": job.Cmd}
	if job.Cwd != "" {
		args["cwd"] = job.Cwd
	}
	rec, err := a.actionBus().Dispatch(jobCtx, "terminal.exec", args, job.Actor)
	if err != nil {
		status := "error"
		if errors.Is(jobCtx.Err(), context.Canceled) {
			status = "cancelled"
		}
		globalJobStore.finish(dataDir, job.ID, status, -1, "", "", err.Error())
		completeBoundTask(a, dataDir, job, status, -1, err.Error())
		return
	}
	var out terminalExecResponse
	if len(rec.Result) > 0 {
		if uErr := json.Unmarshal(rec.Result, &out); uErr != nil {
			out = terminalExecResponse{OK: true, Stdout: string(rec.Result)}
		}
	}
	status := "ok"
	if !out.OK || out.ExitCode != 0 {
		status = "error"
	}
	globalJobStore.finish(dataDir, job.ID, status, out.ExitCode, out.Stdout, out.Stderr, "")
	completeBoundTask(a, dataDir, job, status, out.ExitCode, "")
}

func startManagedJob(a *Agent, rawHost, rawCmd, rawLabel, rawCwd, actorLabel string) (ManagedJob, int, string, error) {
	return startManagedJobWithOpts(a, rawHost, rawCmd, rawLabel, rawCwd, actorLabel, 0, "", "")
}

func startManagedJobWithOpts(a *Agent, rawHost, rawCmd, rawLabel, rawCwd, actorLabel string, timeoutSec int, taskID, leaseID string) (ManagedJob, int, string, error) {
	host := strings.ToLower(strings.TrimSpace(rawHost))
	cmdStr := strings.TrimSpace(rawCmd)
	cwd := strings.TrimSpace(rawCwd)
	label := strings.TrimSpace(rawLabel)
	if host == "" {
		return ManagedJob{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("host is required")
	}
	site := a.siteConfig()
	if isSiteHostBlocked(site, host) {
		a.recordAudit("controlplane", "warn", "managed job blocked by isolation policy", map[string]string{
			"host": host, "actor": actorLabel, "status": "blocked",
		})
		return ManagedJob{}, http.StatusForbidden, httpx.CodeForbidden, errors.New("host is blocked by Homelab isolation policy")
	}
	if cmdStr == "" || len(cmdStr) > terminalMaxCmdLen || strings.ContainsAny(cmdStr, "\r\n") {
		return ManagedJob{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("single-line cmd (1-512 chars) is required")
	}
	if cwd != "" && (len(cwd) > terminalMaxCwdLen || strings.ContainsAny(cwd, "\r\n\x00") || slices.Contains(strings.Split(cwd, "/"), "..")) {
		return ManagedJob{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("invalid cwd path")
	}
	known, localGw := resolveTerminalHostTarget(site, a.actionBus().Spokes(), host)
	if !known {
		return ManagedJob{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("unknown job host")
	}
	hostName := host
	if site != nil {
		for _, fn := range site.FleetNodes {
			if strings.EqualFold(strings.TrimSpace(fn.ID), host) && strings.TrimSpace(fn.Name) != "" {
				hostName = strings.TrimSpace(fn.Name)
				break
			}
		}
	}
	if len(label) > 80 {
		label = label[:80]
	}
	timeout := managedJobTimeout
	if timeoutSec >= 10 {
		timeout = time.Duration(timeoutSec) * time.Second
		if timeout > managedJobMaxTimeout {
			timeout = managedJobMaxTimeout
		}
	}
	effTimeoutSec := int(timeout.Seconds())
	job := ManagedJob{
		ID:         newManagedJobID(),
		Host:       host,
		HostName:   hostName,
		Label:      label,
		Cmd:        cmdStr,
		Cwd:        cwd,
		Actor:      actorLabel,
		TaskID:     strings.TrimSpace(taskID),
		LeaseID:    strings.TrimSpace(leaseID),
		TimeoutSec: effTimeoutSec,
		Status:     "running",
		StartedAt:  time.Now().UnixMilli(),
	}
	dataDir := a.life.cfg.DataDir
	if job.TaskID != "" && job.LeaseID != "" {
		if _, err := globalComputeScheduler.Heartbeat(dataDir, TaskHeartbeatInput{
			TaskID: job.TaskID, LeaseID: job.LeaseID, JobID: job.ID,
			Progress: "running managed job " + job.ID, ExtendSec: effTimeoutSec + 60,
		}); err != nil {
			return ManagedJob{}, http.StatusConflict, httpx.CodeBadRequest, fmt.Errorf("bind task lease failed: %w", err)
		}
	}
	jobCtx, cancel := context.WithTimeout(a.agentBaseContext(), timeout)
	globalJobStore.addRunning(dataDir, job, cancel)
	a.recordAudit("controlplane", "info", "managed remote job started", map[string]string{
		"jobId": job.ID, "host": host, "actor": actorLabel, "taskId": job.TaskID,
	})
	go runManagedJobWorker(a, dataDir, job, localGw, jobCtx, cancel)
	return job, http.StatusOK, "", nil
}

func (h servicesRoutes) handleV2JobsRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req struct {
		Host       string `json:"host"`
		Cmd        string `json:"cmd"`
		Label      string `json:"label"`
		Cwd        string `json:"cwd"`
		TimeoutSec int    `json:"timeoutSec"`
		TaskID     string `json:"taskId"`
		LeaseID    string `json:"leaseId"`
	}
	if err := decodeJSONBody(w, r, &req, 8<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid job request JSON")
		return
	}
	job, status, code, err := startManagedJobWithOpts(h.a, req.Host, req.Cmd, req.Label, req.Cwd, actor.Label, req.TimeoutSec, req.TaskID, req.LeaseID)
	if err != nil {
		writeAPIError(w, status, code, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "job": job})
}

func cancelManagedJobByID(a *Agent, id, actorLabel string) (ManagedJob, bool) {
	job, ok := globalJobStore.cancel(a.life.cfg.DataDir, id)
	a.recordAudit("controlplane", "info", "managed remote job cancel requested", map[string]string{
		"jobId": id, "actor": actorLabel, "found": strconv.FormatBool(ok),
	})
	return job, ok
}

func (h servicesRoutes) handleV2JobsCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req struct {
		ID string `json:"id"`
	}
	if err := decodeJSONBody(w, r, &req, 4<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid cancel request JSON")
		return
	}
	id := strings.TrimSpace(req.ID)
	if id == "" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "job id is required")
		return
	}
	job, ok := cancelManagedJobByID(h.a, id, actor.Label)
	if !ok {
		writeAPIError(w, http.StatusNotFound, httpx.CodeNotFound, "job not found")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"ok": true, "job": job})
}
