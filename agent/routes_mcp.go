package main

import (
	"net/http"

	"homelab-agent/internal/mcp"
)

type mcpRoutes struct{ a *Agent }

func (h mcpRoutes) register(mux *http.ServeMux) {
	mux.HandleFunc("/mcp", h.handleMCP)
}

func (h mcpRoutes) handleMCP(w http.ResponseWriter, r *http.Request) {
	srv := &mcp.Server{
		Version: AgentVersion,
		Backend: aiBackend(h),
		Audit: func(ev mcp.AuditEvent) {
			auditServiceOp(h.a, ev.Category, ev.Source, ev.Tool, ev.TokenID, clientIP(r), ev.Host, ev.ServiceID, ev.Result, ev.ErrorKind, ev.Summary, ev.Level)
		},
	}
	srv.ServeHTTP(w, r)
}
