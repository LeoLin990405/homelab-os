package main

import (
	"context"
	"net/http"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/registry"
)

func buildAPsStatusSnapshot(ctx context.Context, a *Agent) map[string]any {
	site := a.siteConfig()
	dataDir := a.life.cfg.DataDir
	_, _, miwifiList := collectAllMiWiFiTelemetry(ctx, site, dataDir)
	byID := make(map[string]APDetailedStatus, len(miwifiList))
	for _, s := range miwifiList {
		byID[strings.ToLower(s.ID)] = s
	}
	_, _, openWrtByID := collectAllOpenWrtAPTelemetry(ctx, site)

	// Build unified AP list covering both OpenWrt SSH APs (e.g. ap-main) and MiWiFi HTTP APs.
	a.cache.mu.RLock()
	fleetByID := make(map[string]FleetNodeTelemetry, len(a.cache.fleetNodes))
	for _, fn := range a.cache.fleetNodes {
		fleetByID[strings.ToLower(fn.ID)] = fn
	}
	clientByMAC := make(map[string]ClientTelemetry, len(a.cache.cachedClients))
	for _, c := range a.cache.cachedClients {
		if m := strings.ToLower(strings.TrimSpace(c.MAC)); m != "" {
			clientByMAC[m] = c
		}
	}
	a.cache.mu.RUnlock()

	out := make([]APDetailedStatus, 0, len(site.APNodes))
	for _, ap := range site.APNodes {
		idKey := strings.ToLower(ap.ID)
		if st, ok := byID[idKey]; ok {
			out = append(out, st)
			continue
		}
		fn := fleetByID[idKey]
		authSt := "ssh"
		if !fn.Online {
			authSt = "unreachable"
		}
		st := APDetailedStatus{
			ID:         ap.ID,
			Name:       ap.Name,
			Model:      ap.Model,
			Location:   ap.Location,
			IP:         ap.IP,
			MAC:        strings.ToUpper(strings.TrimSpace(ap.MAC)),
			Driver:     "openwrt-ssh",
			Online:     fn.Online,
			AuthStatus: authSt,
			CheckedAt:  time.Now().UnixMilli(),
		}
		if ow, ok := openWrtByID[idKey]; ok {
			st.Online = true
			st.AuthStatus = "ssh"
			st.OnlineClients = ow.OnlineClients
			st.Radios = ow.Radios
			if len(ow.Clients) > 0 {
				enriched := make([]MiWiFiClientEntry, len(ow.Clients))
				for i, c := range ow.Clients {
					if known, ok := clientByMAC[strings.ToLower(c.MAC)]; ok {
						if c.IP == "" {
							c.IP = known.IP
						}
						if c.Name == "" {
							c.Name = strings.TrimSpace(known.Alias)
							if c.Name == "" {
								c.Name = strings.TrimSpace(known.Hostname)
							}
						}
					}
					enriched[i] = c
				}
				st.Clients = enriched
			}
			st.CheckedAt = ow.CheckedAt
		}
		if fn.Load1 != nil {
			st.CPULoad = *fn.Load1
		}
		if fn.MemUsedGB != nil && fn.MemTotalGB != nil && *fn.MemTotalGB > 0 {
			st.MemUsagePct = round1((*fn.MemUsedGB / *fn.MemTotalGB) * 100.0)
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return map[string]any{
		"ok":    true,
		"count": len(out),
		"aps":   out,
	}
}

func (h servicesRoutes) handleV2APs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	snap := buildAPsStatusSnapshot(r.Context(), h.a)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, snap)
}

func (h servicesRoutes) handleV2APAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req MiWiFiActionRequest
	if err := decodeJSONBody(w, r, &req, 8<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid AP action JSON")
		return
	}
	res, err := executeMiWiFiAction(r.Context(), h.a.siteConfig(), h.a.life.cfg.DataDir, req)
	if err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, err.Error())
		return
	}
	h.a.recordAudit("ap", "info", "AP official API action executed", map[string]string{
		"apId": req.APID, "action": req.Action, "actor": actor.Label,
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}

func (b aiBackend) APsStatus(ctx context.Context) (any, error) {
	return buildAPsStatusSnapshot(ctx, b.a), nil
}

func (b aiBackend) APAction(ctx context.Context, req mcp.APActionRequest, actor registry.Actor) (any, error) {
	res, err := executeMiWiFiAction(ctx, b.a.siteConfig(), b.a.life.cfg.DataDir, MiWiFiActionRequest{
		APID:      req.APID,
		Action:    req.Action,
		WifiIndex: req.WifiIndex,
		Channel:   req.Channel,
		TxPower:   req.TxPower,
		Bandwidth: req.Bandwidth,
		Enabled:   req.Enabled,
	})
	if err != nil {
		return nil, err
	}
	b.a.recordAudit("ap", "info", "MCP AP official API action executed", map[string]string{
		"apId": req.APID, "action": req.Action, "actor": actor.Label,
	})
	return res, nil
}
