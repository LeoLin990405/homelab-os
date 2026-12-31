package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/auth"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/registry"
)

var (
	safeAssetHostRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)
	safeAssetNameRe   = regexp.MustCompile(`^[A-Za-z0-9._:@+-]{1,128}$`)
	allowedMCPClients = map[string]bool{
		"antigravity-config": true,
		"antigravity":        true,
		"claude":             true,
		"codex":              true,
		"gemini":             true,
		"cursor":             true,
		"opencode":           true,
	}
	allowedSkillClients = map[string]bool{
		"gemini": true,
		"claude": true,
		"codex":  true,
	}
)

func buildAIAssetsSnapshot(a *Agent) AIAssetsFleetSnapshot {
	return globalAIAssetsStore.Snapshot(a.life.cfg.DataDir, time.Now())
}

func buildAIAssetsCLIArgs(req mcp.AIAssetsActionRequest) (string, error) {
	act := strings.ToLower(strings.TrimSpace(req.Action))
	switch act {
	case "scan_fleet":
		if strings.TrimSpace(req.Host) != "" {
			h := strings.ToLower(strings.TrimSpace(req.Host))
			if !safeAssetHostRe.MatchString(h) {
				return "", errors.New("invalid host identifier")
			}
			return fmt.Sprintf("~/bin/homelab-ai-assets scan-fleet --hosts %s", h), nil
		}
		return "~/bin/homelab-ai-assets scan-fleet", nil

	case "toggle_mcp":
		h := strings.ToLower(strings.TrimSpace(req.Host))
		cl := strings.ToLower(strings.TrimSpace(req.Client))
		nm := strings.TrimSpace(req.Name)
		if !safeAssetHostRe.MatchString(h) {
			return "", errors.New("valid host is required")
		}
		if !allowedMCPClients[cl] {
			return "", errors.New("unsupported MCP client")
		}
		if !safeAssetNameRe.MatchString(nm) || strings.Contains(nm, "..") {
			return "", errors.New("invalid MCP name")
		}
		if req.Enabled == nil {
			return "", errors.New("enabled boolean is required")
		}
		en := "false"
		if *req.Enabled {
			en = "true"
		}
		return fmt.Sprintf("~/bin/homelab-ai-assets toggle-mcp --host %s --client %s --name %s --enabled %s", h, cl, nm, en), nil

	case "toggle_skill":
		h := strings.ToLower(strings.TrimSpace(req.Host))
		cl := strings.ToLower(strings.TrimSpace(req.Client))
		nm := strings.TrimSpace(req.Name)
		if !safeAssetHostRe.MatchString(h) {
			return "", errors.New("valid host is required")
		}
		if !allowedSkillClients[cl] {
			return "", errors.New("unsupported skill client (must be gemini, claude, or codex)")
		}
		if !safeAssetNameRe.MatchString(nm) || strings.Contains(nm, "..") {
			return "", errors.New("invalid skill name")
		}
		if req.Enabled == nil {
			return "", errors.New("enabled boolean is required")
		}
		en := "false"
		if *req.Enabled {
			en = "true"
		}
		return fmt.Sprintf("~/bin/homelab-ai-assets toggle-skill --host %s --client %s --name %s --enabled %s", h, cl, nm, en), nil

	case "sync_skill":
		tgt := strings.ToLower(strings.TrimSpace(req.TargetHost))
		if tgt == "" {
			tgt = strings.ToLower(strings.TrimSpace(req.Host))
		}
		nm := strings.TrimSpace(req.Name)
		if !safeAssetHostRe.MatchString(tgt) || tgt == aiAssetsBaselineNodeID {
			return "", errors.New("valid non-baseline targetHost is required")
		}
		if nm != "ALL_DRIFTED" && (!safeAssetNameRe.MatchString(nm) || strings.Contains(nm, "..")) {
			return "", errors.New("invalid skill name (use skill name or ALL_DRIFTED)")
		}
		clients := make([]string, 0, 3)
		for _, c := range req.Clients {
			lc := strings.ToLower(strings.TrimSpace(c))
			if allowedSkillClients[lc] {
				clients = append(clients, lc)
			}
		}
		if len(clients) == 0 {
			clients = []string{"gemini", "claude", "codex"}
		}
		return fmt.Sprintf("~/bin/homelab-ai-assets sync-skill --target %s --name %s --clients %s", tgt, nm, strings.Join(clients, ",")), nil

	case "sync_mcp":
		tgt := strings.ToLower(strings.TrimSpace(req.TargetHost))
		if tgt == "" {
			tgt = strings.ToLower(strings.TrimSpace(req.Host))
		}
		srcCl := strings.ToLower(strings.TrimSpace(req.SourceClient))
		tgtCl := strings.ToLower(strings.TrimSpace(req.TargetClient))
		if tgtCl == "" {
			tgtCl = strings.ToLower(strings.TrimSpace(req.Client))
		}
		if tgtCl == "" {
			tgtCl = srcCl
		}
		nm := strings.TrimSpace(req.Name)
		if !safeAssetHostRe.MatchString(tgt) {
			return "", errors.New("valid targetHost is required")
		}
		if !allowedMCPClients[srcCl] || !allowedMCPClients[tgtCl] {
			return "", errors.New("valid sourceClient and targetClient are required")
		}
		if !safeAssetNameRe.MatchString(nm) || strings.Contains(nm, "..") {
			return "", errors.New("invalid MCP name")
		}
		return fmt.Sprintf("~/bin/homelab-ai-assets sync-mcp --target %s --source-client %s --target-client %s --name %s", tgt, srcCl, tgtCl, nm), nil

	default:
		return "", errors.New("unsupported action (use scan_fleet, toggle_mcp, toggle_skill, sync_skill, or sync_mcp)")
	}
}

func runAIAssetsAction(ctx context.Context, a *Agent, req mcp.AIAssetsActionRequest, actorLabel string) (map[string]any, error) {
	cmdStr, err := buildAIAssetsCLIArgs(req)
	if err != nil {
		return nil, err
	}
	rec, err := a.actionBus().Dispatch(ctx, "terminal.exec", map[string]any{
		"host": aiAssetsBaselineNodeID,
		"cmd":  cmdStr,
	}, actorLabel)
	lvl := "info"
	if err != nil {
		lvl = "warn"
	}
	a.recordAudit("ai-assets", lvl, "AI 资产控制面操作", map[string]string{
		"action": req.Action,
		"host":   strings.TrimSpace(req.Host + req.TargetHost),
		"name":   strings.TrimSpace(req.Name),
		"actor":  actorLabel,
		"status": rec.Status,
	})
	if err != nil {
		return nil, err
	}
	var termOut terminalExecResponse
	if len(rec.Result) > 0 {
		if uErr := json.Unmarshal(rec.Result, &termOut); uErr != nil {
			termOut = terminalExecResponse{OK: true, Stdout: string(rec.Result), DurationMs: rec.DurationMs}
		}
	}
	var parsed any
	stdout := strings.TrimSpace(termOut.Stdout)
	if stdout != "" {
		var obj map[string]any
		if json.Unmarshal([]byte(stdout), &obj) == nil {
			parsed = obj
		}
	}
	if !termOut.OK && termOut.ExitCode != 0 {
		errMsg := strings.TrimSpace(termOut.Stderr)
		if errMsg == "" {
			errMsg = stdout
		}
		if errMsg == "" {
			errMsg = fmt.Sprintf("homelab-ai-assets exited with code %d", termOut.ExitCode)
		}
		return map[string]any{
			"ok":         false,
			"action":     req.Action,
			"exitCode":   termOut.ExitCode,
			"error":      errMsg,
			"result":     parsed,
			"durationMs": rec.DurationMs,
		}, errors.New(errMsg)
	}
	return map[string]any{
		"ok":         true,
		"action":     req.Action,
		"durationMs": rec.DurationMs,
		"result":     parsed,
		"stdout":     stdout,
		"snapshot":   buildAIAssetsSnapshot(a),
	}, nil
}

func (h servicesRoutes) handleV2AIAssets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, buildAIAssetsSnapshot(h.a))
}

func (h servicesRoutes) handleV2AIAssetsIngest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeSpoke) && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "spoke or ops scope required")
		return
	}
	var snap AIAssetsNodeSnapshot
	if err := decodeJSONBody(w, r, &snap, 1<<20); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid ai-assets snapshot JSON")
		return
	}
	res, err := globalAIAssetsStore.Ingest(h.a.life.cfg.DataDir, snap, time.Now())
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	if res.NewNode {
		h.a.recordAudit("ai-assets", "info", "纳管节点 AI 资产快照接入", map[string]string{
			"nodeId": res.NodeID,
			"mcps":   strconv.Itoa(res.MCPs),
			"skills": strconv.Itoa(res.Skills),
			"actor":  actor.Label,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}

func (h servicesRoutes) handleV2AIAssetsAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req mcp.AIAssetsActionRequest
	if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid ai-assets action JSON")
		return
	}
	res, err := runAIAssetsAction(r.Context(), h.a, req, actor.Label)
	if err != nil {
		code := http.StatusBadRequest
		if errors.Is(err, cp.ErrNoOnlineSpoke) {
			code = http.StatusServiceUnavailable
		} else if errors.Is(err, cp.ErrActionTimedOut) {
			code = http.StatusGatewayTimeout
		}
		writeAPIError(w, code, httpx.CodeInternalError, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}

func (b aiBackend) AIAssetsStatus(_ context.Context) (any, error) {
	snap := buildAIAssetsSnapshot(b.a)
	compactNodes := make([]map[string]any, 0, len(snap.Nodes))
	for _, n := range snap.Nodes {
		compactNodes = append(compactNodes, map[string]any{
			"nodeId":   n.NodeID,
			"hostName": n.HostName,
			"os":       n.OS,
			"stale":    n.Stale,
			"mcps":     len(n.MCPs),
			"skills":   len(n.Skills),
			"plugins":  len(n.Plugins),
		})
	}
	compactMCPs := make([]map[string]any, 0, len(snap.MCPCatalog))
	for _, m := range snap.MCPCatalog {
		stMap := make(map[string]string, len(m.Nodes))
		for nid, st := range m.Nodes {
			if !st.Installed {
				stMap[nid] = "absent"
			} else if !st.BinaryOK {
				stMap[nid] = fmt.Sprintf("broken(%d/%d)", st.EnabledCount, st.TotalCount)
			} else {
				stMap[nid] = fmt.Sprintf("ok(%d/%d)", st.EnabledCount, st.TotalCount)
			}
		}
		compactMCPs = append(compactMCPs, map[string]any{
			"name":            m.Name,
			"transport":       m.Transport,
			"envKeys":         m.EnvKeys,
			"baselineClients": m.BaselineClients,
			"brokenCount":     m.BrokenCount,
			"nodes":           stMap,
		})
	}
	driftedSkills := make([]map[string]any, 0)
	syncedSkills := 0
	for _, sk := range snap.SkillCatalog {
		if sk.DriftedNodes == 0 && sk.MissingNodes == 0 {
			syncedSkills++
			continue
		}
		stMap := make(map[string]string, len(sk.Nodes))
		for nid, st := range sk.Nodes {
			stMap[nid] = st.Status
		}
		driftedSkills = append(driftedSkills, map[string]any{
			"name":  sk.Name,
			"nodes": stMap,
		})
	}
	return map[string]any{
		"ok":               true,
		"generatedAt":      snap.GeneratedAt,
		"summary":          snap.Summary,
		"nodes":            compactNodes,
		"mcps":             compactMCPs,
		"syncedSkillCount": syncedSkills,
		"driftedSkills":    driftedSkills,
		"plugins":          snap.PluginCatalog,
	}, nil
}

func (h servicesRoutes) handleV2AIAssetsRecall(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	var req AIAssetsRecallRequest
	if err := decodeJSONBody(w, r, &req, 16<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid ai-assets recall JSON")
		return
	}
	snap := buildAIAssetsSnapshot(h.a)
	res, err := RecallAIAssets(r.Context(), h.a.life.cfg.DataDir, snap, req, "")
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	topName := ""
	if len(res.Hits) > 0 {
		topName = res.Hits[0].Kind + ":" + res.Hits[0].Name
	}
	h.a.recordAudit("ai-assets", "info", "AI 资产语义召回与排序", map[string]string{
		"mode":   res.Mode,
		"kind":   res.Kind,
		"topHit": topName,
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}

func (b aiBackend) AIAssetsAction(ctx context.Context, req mcp.AIAssetsActionRequest, actor registry.Actor) (any, error) {
	return runAIAssetsAction(ctx, b.a, req, actor.Label)
}

func (b aiBackend) AIAssetsRecall(ctx context.Context, req mcp.AIAssetsRecallRequest) (any, error) {
	snap := buildAIAssetsSnapshot(b.a)
	return RecallAIAssets(ctx, b.a.life.cfg.DataDir, snap, AIAssetsRecallRequest{
		Query:   req.Query,
		Kind:    req.Kind,
		NodeID:  req.NodeID,
		TopK:    req.TopK,
		Reindex: req.Reindex,
	}, "")
}
