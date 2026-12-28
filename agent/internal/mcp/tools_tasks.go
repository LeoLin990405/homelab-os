package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/registry"
)

func (s *Server) handleTaskOpsToolCall(ctx context.Context, reqID json.RawMessage, name string, args json.RawMessage, tok *auth.TokenInfo, actor registry.Actor, modern bool) rpcResponse {
	switch name {
	case "homelab_task_submit":
		var in TaskSubmitRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.TaskSubmit(ctx, in, actor)
		if err != nil {
			s.emitAudit(AuditEvent{Category: "operation", Level: "info", Summary: "MCP task submit rejected", TokenID: tok.ID, Source: "mcp", Tool: name, Result: "rejected", ErrorKind: "validation_error"})
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP submitted task %q", in.Title), TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.PreferredHost, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_task_claim":
		var in TaskClaimRequest
		if len(args) > 0 {
			if err := json.Unmarshal(args, &in); err != nil {
				return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
			}
		}
		res, err := s.Backend.TaskClaim(ctx, in, actor)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)

	case "homelab_task_heartbeat":
		var in TaskHeartbeatRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.TaskHeartbeat(ctx, in, actor)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)

	case "homelab_task_complete":
		var in TaskCompleteRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.TaskComplete(ctx, in, actor)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP completed task %s (%s)", in.TaskID, in.Status), TokenID: tok.ID, Source: "mcp", Tool: name, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)

	default:
		return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "unknown tool"}}
	}
}
