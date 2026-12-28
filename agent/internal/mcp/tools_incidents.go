package mcp

import (
	"context"
	"encoding/json"
	"fmt"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/registry"
)

type IncidentReportRequest struct {
	Fingerprint string `json:"fingerprint,omitempty"`
	Severity    string `json:"severity,omitempty"`
	Category    string `json:"category,omitempty"`
	NodeID      string `json:"nodeId,omitempty"`
	Title       string `json:"title"`
	Summary     string `json:"summary,omitempty"`
	Cause       string `json:"cause,omitempty"`
}

type IncidentClaimRequest struct {
	IncidentID string `json:"incidentId,omitempty"`
	AgentID    string `json:"agentId,omitempty"`
}

type IncidentUpdateRequest struct {
	IncidentID      string `json:"incidentId"`
	Status          string `json:"status,omitempty"`
	EvidenceSummary string `json:"evidenceSummary,omitempty"`
	EscalatedAgent  string `json:"escalatedAgent,omitempty"`
	EscalationMode  string `json:"escalationMode,omitempty"`
	PlanSummary     string `json:"planSummary,omitempty"`
	SessionRef      string `json:"sessionRef,omitempty"`
	CooldownMinutes int    `json:"cooldownMinutes,omitempty"`
}

type IncidentResolveRequest struct {
	IncidentID string `json:"incidentId"`
	VerifyNote string `json:"verifyNote,omitempty"`
	Dismiss    bool   `json:"dismiss,omitempty"`
	Force      bool   `json:"force,omitempty"`
}

func (s *Server) handleIncidentOpsToolCall(ctx context.Context, reqID json.RawMessage, name string, args json.RawMessage, tok *auth.TokenInfo, actor registry.Actor, modern bool) rpcResponse {
	switch name {
	case "homelab_incident_report":
		var in IncidentReportRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.IncidentReport(ctx, in, actor)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "warn", Summary: fmt.Sprintf("MCP reported incident %q", in.Title), TokenID: tok.ID, Source: "mcp", Tool: name, Host: in.NodeID, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_incident_claim":
		var in IncidentClaimRequest
		if len(args) > 0 {
			if err := json.Unmarshal(args, &in); err != nil {
				return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
			}
		}
		res, err := s.Backend.IncidentClaim(ctx, in, actor)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		return toolTextResult(reqID, res, false, modern)

	case "homelab_incident_update":
		var in IncidentUpdateRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.IncidentUpdate(ctx, in, actor)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP updated incident %s (%s)", in.IncidentID, in.Status), TokenID: tok.ID, Source: "mcp", Tool: name, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)

	case "homelab_incident_resolve":
		var in IncidentResolveRequest
		if err := json.Unmarshal(args, &in); err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "invalid arguments"}}
		}
		res, err := s.Backend.IncidentResolve(ctx, in, actor)
		if err != nil {
			return toolTextResult(reqID, map[string]any{"error": err.Error()}, true, modern)
		}
		s.emitAudit(AuditEvent{Category: "operation", Level: "notice", Summary: fmt.Sprintf("MCP resolved incident %s", in.IncidentID), TokenID: tok.ID, Source: "mcp", Tool: name, Result: "ok"})
		return toolTextResult(reqID, res, false, modern)

	default:
		return rpcResponse{JSONRPC: "2.0", ID: reqID, Error: &rpcError{Code: errCodeInvalidArg, Message: "unknown tool"}}
	}
}
