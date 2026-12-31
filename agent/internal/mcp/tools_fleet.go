package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/registry"
)

func (s *Server) handleFleetReadToolCall(ctx context.Context, reqID json.RawMessage, name string, args json.RawMessage, tok *auth.TokenInfo, actor registry.Actor, modern bool) rpcResponse {
	if !tok.HasScope(auth.ScopeRead) {
		return toolTextResult(reqID, map[string]any{"error": "insufficient scope: read required"}, true, modern)
	}
	switch name {
	case "homelab_fleet_status":
		var in FleetStatusRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		return toolTextResult(reqID, s.Backend.FleetStatus(ctx, in), false, modern)
	case "homelab_fleet_node":
		var in FleetNodeRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.FleetNode(ctx, in, actor)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_fleet_alerts":
		return toolTextResult(reqID, s.Backend.FleetAlerts(ctx), false, modern)
	case "homelab_proxy_status":
		return toolTextResult(reqID, s.Backend.ProxyStatus(ctx), false, modern)
	case "homelab_gateway_services":
		return toolTextResult(reqID, s.Backend.GatewayServices(ctx), false, modern)
	case "homelab_egress_audit":
		var in struct {
			Refresh bool `json:"refresh"`
		}
		if len(args) > 0 {
			if err := json.Unmarshal(args, &in); err != nil {
				return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
			}
		}
		return toolTextResult(reqID, s.Backend.EgressAudit(ctx, in.Refresh), false, modern)
	case "homelab_compute_capacity":
		var in ComputeCapacityRequest
		if len(args) > 0 {
			if err := json.Unmarshal(args, &in); err != nil {
				return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
			}
		}
		res, err := s.Backend.ComputeCapacity(ctx, in)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_task_queue":
		res, err := s.Backend.TaskQueue(ctx)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_jobs_list":
		res, err := s.Backend.JobsList(ctx)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_jobs_get":
		var in struct {
			JobID string `json:"jobId"`
		}
		if err := json.Unmarshal(args, &in); err != nil || strings.TrimSpace(in.JobID) == "" {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.JobsGet(ctx, strings.TrimSpace(in.JobID))
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	default:
		return s.handleFleetReadModelsAndAssets(ctx, reqID, name, args, tok, modern)
	}
}

func (s *Server) handleFleetReadModelsAndAssets(ctx context.Context, reqID json.RawMessage, name string, args json.RawMessage, tok *auth.TokenInfo, modern bool) rpcResponse {
	switch name {
	case "homelab_topology_home":
		res, err := s.Backend.TopologyHome(ctx)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_updates_status":
		var in struct {
			Refresh bool `json:"refresh"`
		}
		if len(args) > 0 {
			if err := json.Unmarshal(args, &in); err != nil {
				return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
			}
		}
		res, err := s.Backend.UpdatesStatus(ctx, in.Refresh)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_energy_status":
		var in struct {
			Refresh bool `json:"refresh"`
		}
		if len(args) > 0 {
			if err := json.Unmarshal(args, &in); err != nil {
				return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
			}
		}
		res, err := s.Backend.EnergyStatus(ctx, in.Refresh)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_power_mode_status":
		var in struct {
			Refresh bool `json:"refresh"`
		}
		if len(args) > 0 {
			if err := json.Unmarshal(args, &in); err != nil {
				return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
			}
		}
		res, err := s.Backend.PowerModeStatus(ctx, in.Refresh)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_incidents_list":
		var in struct {
			Status string `json:"status"`
		}
		if len(args) > 0 {
			if err := json.Unmarshal(args, &in); err != nil {
				return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
			}
		}
		res, err := s.Backend.IncidentsList(ctx, in.Status)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_aps_status":
		res, err := s.Backend.APsStatus(ctx)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_switches_status":
		res, err := s.Backend.SwitchesStatus(ctx)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_models_status":
		res, err := s.Backend.ModelsStatus(ctx)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_models_route":
		var in ModelRouteToolRequest
		if len(args) > 0 && string(args) != "null" {
			if err := json.Unmarshal(args, &in); err != nil {
				return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
			}
		}
		res, err := s.Backend.ModelsRoute(ctx, in)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_models_policy":
		res, err := s.Backend.ModelsPolicy(ctx)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_ai_assets_status":
		res, err := s.Backend.AIAssetsStatus(ctx)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	case "homelab_ai_assets_recall":
		var in AIAssetsRecallRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		if in.Reindex && !tok.HasScope(auth.ScopeOps) {
			s.emitAudit(AuditEvent{
				Category: "security", Level: "warn", Summary: "MCP AI 资产强制重建索引权限不足",
				TokenID: tok.ID, Source: "mcp", Tool: name, Result: "rejected", ErrorKind: "scope_denied",
			})
			return toolTextResult(reqID, map[string]any{"error": "insufficient scope: ops required for reindex"}, true, modern)
		}
		res, err := s.Backend.AIAssetsRecall(ctx, in)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)
	default:
		return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "unknown tool"}}
	}
}

func (s *Server) handleOpsToolCall(ctx context.Context, reqID json.RawMessage, name string, args json.RawMessage, tok *auth.TokenInfo, actor registry.Actor, modern bool) rpcResponse {
	if !tok.HasScope(auth.ScopeOps) {
		s.emitAudit(AuditEvent{
			Category: "security", Level: "warn", Summary: "MCP 运维权限不足",
			TokenID: tok.ID, Source: "mcp", Tool: name, Result: "rejected", ErrorKind: "scope_denied",
		})
		return toolTextResult(reqID, map[string]any{"error": "insufficient scope: ops required"}, true, modern)
	}
	switch name {
	case "homelab_proxy_select":
		var in ProxySelectRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.SelectProxy(ctx, in.Group, in.Node, actor)
		if err != nil {
			s.emitAudit(AuditEvent{
				Category: "operation", Level: "info", Summary: "MCP 切换代理节点未执行",
				TokenID: tok.ID, Source: "mcp", Tool: name, Host: registry.HostKindGateway, Result: "rejected", ErrorKind: ClassifyServiceErr(err),
			})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{
			Category: "operation", Level: "notice",
			Summary: fmt.Sprintf("MCP 切换代理策略组 %s 至 %s", res.Group, res.Node),
			TokenID: tok.ID, Source: "mcp", Tool: name, Host: registry.HostKindGateway, Result: "ok",
		})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_wake_device":
		var in WakeDeviceRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.WakeDevice(ctx, in, actor)
		if err != nil {
			s.emitAudit(AuditEvent{
				Category: "operation", Level: "info", Summary: "MCP 远程唤醒未执行",
				TokenID: tok.ID, Source: "mcp", Tool: name, Result: "rejected", ErrorKind: ClassifyServiceErr(err),
			})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{
			Category: "operation", Level: "notice",
			Summary: fmt.Sprintf("MCP 远程唤醒设备 %s", res.MAC),
			TokenID: tok.ID, Source: "mcp", Tool: name, Host: "device:" + res.MAC, Result: "ok",
		})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_jobs_run":
		var in JobsRunRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.JobsRun(ctx, in, actor)
		if err != nil {
			s.emitAudit(AuditEvent{
				Category: "operation", Level: "info", Summary: "MCP remote job rejected",
				TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.Host, Result: "rejected", ErrorKind: "validation_error",
			})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{
			Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP started managed job on %s", in.Host),
			TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.Host, Result: "ok",
		})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_jobs_cancel":
		var in struct {
			JobID string `json:"jobId"`
		}
		if err := json.Unmarshal(args, &in); err != nil || strings.TrimSpace(in.JobID) == "" {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.JobsCancel(ctx, strings.TrimSpace(in.JobID), actor)
		if err != nil {
			s.emitAudit(AuditEvent{
				Category: "operation", Level: "info", Summary: "MCP job cancel failed",
				TokenID: tok.ID, Source: "mcp", Tool: name, Result: "rejected", ErrorKind: "not_found",
			})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{
			Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP cancelled managed job %s", strings.TrimSpace(in.JobID)),
			TokenID: tok.ID, Source: "mcp", Tool: name, Result: "ok",
		})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_task_submit", "homelab_task_claim", "homelab_task_heartbeat", "homelab_task_complete":
		return s.handleTaskOpsToolCall(ctx, reqID, name, args, tok, actor, modern)

	case "homelab_incident_report", "homelab_incident_claim", "homelab_incident_update", "homelab_incident_resolve":
		return s.handleIncidentOpsToolCall(ctx, reqID, name, args, tok, actor, modern)

	default:
		return s.handleOpsModelsAndAssets(ctx, reqID, name, args, tok, actor, modern)
	}
}

func (s *Server) handleOpsModelsAndAssets(ctx context.Context, reqID json.RawMessage, name string, args json.RawMessage, tok *auth.TokenInfo, actor registry.Actor, modern bool) rpcResponse {
	switch name {
	case "homelab_ap_action":
		var in APActionRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.APAction(ctx, in, actor)
		if err != nil {
			s.emitAudit(AuditEvent{Category: "operation", Level: "info", Summary: "MCP AP action rejected", TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.APID, Result: "rejected", ErrorKind: "validation_error"})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP AP %s action=%s", in.APID, in.Action), TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.APID, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_switch_action":
		var in SwitchActionRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.SwitchAction(ctx, in, actor)
		if err != nil {
			s.emitAudit(AuditEvent{Category: "operation", Level: "info", Summary: "MCP switch action rejected", TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.SwitchID, Result: "rejected", ErrorKind: "validation_error"})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP switch %s action=%s", in.SwitchID, in.Action), TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.SwitchID, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_machine_upgrade":
		var in MachineUpgradeRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.MachineUpgrade(ctx, in, actor)
		if err != nil {
			s.emitAudit(AuditEvent{Category: "operation", Level: "info", Summary: "MCP machine upgrade rejected", TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.Host, Result: "rejected", ErrorKind: "validation_error"})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP triggered upgrade (host=%s allReady=%v)", in.Host, in.AllReady), TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.Host, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_power_mode_switch":
		var in struct {
			Mode    string `json:"mode"`
			Confirm bool   `json:"confirm"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.PowerModeSwitch(ctx, in.Mode, in.Confirm, actor)
		if err != nil {
			s.emitAudit(AuditEvent{Category: "operation", Level: "info", Summary: "MCP power mode switch rejected", TokenID: tok.ID, Source: "mcp", Tool: name, Result: "rejected", ErrorKind: "validation_error"})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP switched Homelab power mode to %s", in.Mode), TokenID: tok.ID, Source: "mcp", Tool: name, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_models_action":
		var in ModelActionToolRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.ModelsAction(ctx, in, actor)
		if err != nil {
			s.emitAudit(AuditEvent{Category: "operation", Level: "info", Summary: "MCP models action rejected", TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.NodeID, Result: "rejected", ErrorKind: "validation_error"})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP models action %s (%s)", in.Action, in.Model), TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.NodeID, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)
	case "homelab_ai_assets_action":
		var in AIAssetsActionRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.AIAssetsAction(ctx, in, actor)
		if err != nil {
			s.emitAudit(AuditEvent{Category: "operation", Level: "info", Summary: "MCP ai-assets action rejected", TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.Host, Result: "rejected", ErrorKind: "validation_error"})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP ai-assets action %s (%s)", in.Action, in.Name), TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.Host, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)

	default:
		return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "unknown tool"}}
	}
}
