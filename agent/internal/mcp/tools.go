package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/registry"
)

const (
	defaultServicesPageLimit = 30
	maxServicesPageLimit     = 50
)

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

func tokenCanUseScope(tok *auth.TokenInfo, scope string) bool {
	if tok == nil {
		return false
	}
	if scope == "any" {
		return tok.HasScope(auth.ScopeRead) || tok.HasScope(auth.ScopeRegistryWrite)
	}
	return tok.HasScope(scope)
}

func listToolsForToken(tok *auth.TokenInfo) []toolDef {
	out := make([]toolDef, 0, len(allTools)+len(spokeTools))
	for _, entry := range allTools {
		if tokenCanUseScope(tok, entry.scope) {
			out = append(out, entry.def)
		}
	}
	for _, entry := range spokeTools {
		if tokenCanUseScope(tok, entry.scope) {
			out = append(out, entry.def)
		}
	}
	return out
}

func toolTextResult(id json.RawMessage, payload any, isErr, modern bool) rpcResponse {
	b, err := json.Marshal(payload)
	if err != nil {
		return rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Error:   &rpcError{Code: errCodeInternal, Message: "marshal tool output failed"},
		}
	}
	res := map[string]any{
		"content": []map[string]any{
			{"type": "text", "text": string(b)},
		},
	}
	if modern {
		res["resultType"] = "complete"
	}
	if isErr {
		res["isError"] = true
	}
	return rpcResponse{JSONRPC: "2.0", ID: id, Result: res}
}

func tokenActor(tok *auth.TokenInfo) registry.Actor {
	return registry.Actor{
		IsAdmin:      false,
		TokenID:      tok.ID,
		Label:        tok.Name,
		AllowedHosts: tok.AllowedHosts,
	}
}

func ClassifyServiceErr(err error) string {
	switch {
	case errors.Is(err, registry.ErrHostForbidden):
		return "host_forbidden"
	case errors.Is(err, registry.ErrOwnershipConflict):
		return "ownership_conflict"
	case errors.Is(err, registry.ErrHostIdentityLocked):
		return "host_identity_locked"
	case errors.Is(err, registry.ErrRevisionConflict):
		return "revision_conflict"
	case errors.Is(err, registry.ErrHostConflict):
		return "host_conflict"
	case errors.Is(err, registry.ErrLimitReached), errors.Is(err, registry.ErrHostLimitReached):
		return "limit_reached"
	case errors.Is(err, registry.ErrNotFound):
		return "not_found"
	case errors.Is(err, registry.ErrStoreCorrupt):
		return "store_corrupt"
	default:
		return "validation_error"
	}
}

func buildServicesPage(list []registry.ResolvedService, offset, limit, take int) map[string]any {
	total := len(list)
	end := min(offset+take, total)
	page := list[offset:end]
	out := map[string]any{
		"total":    total,
		"offset":   offset,
		"limit":    limit,
		"count":    len(page),
		"hasMore":  end < total,
		"services": page,
	}
	if end < total {
		out["nextOffset"] = end
	}
	return out
}

func paginateServicesWithinBudget(reqID json.RawMessage, list []registry.ResolvedService, limit, offset int, modern bool) rpcResponse {
	if limit <= 0 {
		limit = defaultServicesPageLimit
	}
	if limit > maxServicesPageLimit {
		limit = maxServicesPageLimit
	}
	if offset < 0 {
		offset = 0
	}
	total := len(list)
	if offset > total {
		offset = total
	}
	maxTake := min(limit, total-offset)
	resp := toolTextResult(reqID, buildServicesPage(list, offset, limit, maxTake), false, modern)
	if maxTake <= 1 {
		return resp
	}
	if raw, err := json.Marshal(resp); err == nil && len(raw) <= MaxResponseBytes {
		return resp
	}
	lo, hi := 1, maxTake-1
	best := toolTextResult(reqID, buildServicesPage(list, offset, limit, 1), false, modern)
	for lo <= hi {
		mid := lo + (hi-lo)/2
		cand := toolTextResult(reqID, buildServicesPage(list, offset, limit, mid), false, modern)
		raw, err := json.Marshal(cand)
		if err == nil && len(raw) <= MaxResponseBytes {
			best = cand
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return best
}

func deviceDetailWithinBudget(reqID json.RawMessage, res DeviceDetailResult, modern bool) rpcResponse {
	res.ServicesTotal = len(res.Services)
	res.ServicesTruncated = false
	resp := toolTextResult(reqID, res, false, modern)
	if len(res.Services) == 0 {
		return resp
	}
	if raw, err := json.Marshal(resp); err == nil && len(raw) <= MaxResponseBytes {
		return resp
	}
	lo, hi := 0, len(res.Services)-1
	bestRes := res
	bestRes.Services = []registry.ResolvedService{}
	bestRes.ServicesTruncated = true
	best := toolTextResult(reqID, bestRes, false, modern)
	for lo <= hi {
		mid := lo + (hi-lo)/2
		candRes := res
		candRes.Services = res.Services[:mid]
		candRes.ServicesTruncated = mid < len(res.Services)
		cand := toolTextResult(reqID, candRes, false, modern)
		raw, err := json.Marshal(cand)
		if err == nil && len(raw) <= MaxResponseBytes {
			best = cand
			lo = mid + 1
		} else {
			hi = mid - 1
		}
	}
	return best
}

func (s *Server) handleToolCall(ctx context.Context, req rpcRequest, tok *auth.TokenInfo, modern bool) rpcResponse {
	if tok == nil {
		return toolTextResult(req.ID, map[string]any{"error": "unauthorized"}, true, modern)
	}
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid tools/call params"}}
	}
	args := params.Arguments
	if trimmedArgs := strings.TrimSpace(string(args)); trimmedArgs == "" || trimmedArgs == "null" {
		args = json.RawMessage("{}")
	}
	actor := tokenActor(tok)

	switch params.Name {
	case "homelab_overview":
		if !tok.HasScope(auth.ScopeRead) {
			return toolTextResult(req.ID, map[string]any{"error": "insufficient scope: read required"}, true, modern)
		}
		return toolTextResult(req.ID, s.Backend.Overview(ctx), false, modern)

	case "homelab_list_devices":
		if !tok.HasScope(auth.ScopeRead) {
			return toolTextResult(req.ID, map[string]any{"error": "insufficient scope: read required"}, true, modern)
		}
		var in DeviceListRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		return toolTextResult(req.ID, s.Backend.ListDevices(ctx, in, actor), false, modern)

	case "homelab_get_device":
		if !tok.HasScope(auth.ScopeRead) {
			return toolTextResult(req.ID, map[string]any{"error": "insufficient scope: read required"}, true, modern)
		}
		var in DeviceGetRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.GetDevice(ctx, in, actor)
		if err != nil {
			return toolTextResult(req.ID, map[string]any{"error": err.Error(), "code": ClassifyServiceErr(err)}, true, modern)
		}
		return deviceDetailWithinBudget(req.ID, res, modern)

	case "homelab_list_services":
		if !tokenCanUseScope(tok, "any") {
			return toolTextResult(req.ID, map[string]any{"error": "insufficient scope"}, true, modern)
		}
		var in struct {
			HostKind string `json:"hostKind"`
			MAC      string `json:"mac"`
			IP       string `json:"ip"`
			Query    string `json:"query"`
			Limit    int    `json:"limit"`
			Offset   int    `json:"offset"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		list, err := s.Backend.ListServices(ctx, registry.ListFilter{
			HostKind: in.HostKind,
			MAC:      in.MAC,
			IP:       in.IP,
			Query:    in.Query,
		}, actor)
		if err != nil {
			return toolTextResult(req.ID, map[string]any{"error": err.Error()}, true, modern)
		}
		return paginateServicesWithinBudget(req.ID, list, in.Limit, in.Offset, modern)

	case "homelab_upsert_service":
		if !tok.HasScope(auth.ScopeRegistryWrite) {
			s.emitAudit(AuditEvent{
				Category: "security", Level: "warn", Summary: "MCP 服务登记权限不足",
				TokenID: tok.ID, Source: "mcp", Tool: params.Name, Result: "rejected", ErrorKind: "scope_denied",
			})
			return toolTextResult(req.ID, map[string]any{"error": "insufficient scope: registry:write required"}, true, modern)
		}
		var in registry.UpsertInput
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		svc, outcome, err := s.Backend.UpsertService(ctx, in, actor)
		if err != nil {
			kind := ClassifyServiceErr(err)
			s.emitAudit(AuditEvent{
				Category: "operation", Level: "info", Summary: "MCP 登记宿主机服务未执行",
				TokenID: tok.ID, Source: "mcp", Tool: params.Name,
				Host: in.HostKind, Result: "rejected", ErrorKind: kind,
			})
			return toolTextResult(req.ID, map[string]any{"error": err.Error(), "code": kind}, true, modern)
		}
		s.emitAudit(AuditEvent{
			Category: "operation", Level: "info",
			Summary: fmt.Sprintf("MCP 登记宿主机服务 %s (%s/%d)", svc.Name, svc.Proto, svc.Port),
			TokenID: tok.ID, Source: "mcp", Tool: params.Name,
			Host: svc.Host.Key(), ServiceID: svc.ID, Result: outcome,
		})
		return toolTextResult(req.ID, map[string]any{
			"ok":        true,
			"outcome":   outcome,
			"unchanged": outcome == registry.OutcomeUnchanged,
			"service":   svc,
		}, false, modern)

	case "homelab_fleet_status", "homelab_fleet_node", "homelab_fleet_alerts", "homelab_proxy_status", "homelab_gateway_services", "homelab_egress_audit", "homelab_compute_capacity", "homelab_task_queue", "homelab_jobs_list", "homelab_jobs_get", "homelab_topology_home", "homelab_updates_status", "homelab_energy_status", "homelab_power_mode_status", "homelab_incidents_list", "homelab_aps_status", "homelab_switches_status", "homelab_models_status", "homelab_models_route", "homelab_models_policy", "homelab_ai_assets_status", "homelab_ai_assets_recall":
		return s.handleFleetReadToolCall(ctx, req.ID, params.Name, args, tok, actor, modern)

	case "homelab_proxy_select", "homelab_wake_device", "homelab_jobs_run", "homelab_jobs_cancel", "homelab_task_submit", "homelab_task_claim", "homelab_task_heartbeat", "homelab_task_complete", "homelab_machine_upgrade", "homelab_power_mode_switch", "homelab_incident_report", "homelab_incident_claim", "homelab_incident_update", "homelab_incident_resolve", "homelab_ap_action", "homelab_switch_action", "homelab_models_action", "homelab_ai_assets_action":
		return s.handleOpsToolCall(ctx, req.ID, params.Name, args, tok, actor, modern)

	default:
		if st, ok := findSpokeTool(params.Name); ok {
			return s.handleSpokeToolCall(ctx, req.ID, st, args, tok, actor, modern)
		}
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: errCodeInvalidArg, Message: "unknown tool"}}
	}
}

func (s *Server) emitAudit(ev AuditEvent) {
	if s.Audit != nil {
		s.Audit(ev)
	}
}
