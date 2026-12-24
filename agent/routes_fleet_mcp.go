package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/registry"
)

func (h servicesRoutes) handleAIFleet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	res := aiBackend(h).FleetStatus(r.Context(), mcp.FleetStatusRequest{
		Group:      strings.TrimSpace(q.Get("group")),
		OnlineOnly: q.Get("onlineOnly") == "1" || strings.EqualFold(q.Get("onlineOnly"), "true"),
	})
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}

func (b aiBackend) FleetStatus(_ context.Context, req mcp.FleetStatusRequest) mcp.FleetStatusResult {
	a := b.a
	a.cache.mu.RLock()
	fleet := append([]FleetNodeTelemetry(nil), a.cache.fleetNodes...)
	a.cache.mu.RUnlock()

	wantGroup := strings.TrimSpace(req.Group)
	nodes := make([]mcp.FleetNodeSummary, 0, len(fleet))
	online := 0
	for _, fn := range fleet {
		if wantGroup != "" && !strings.EqualFold(fn.Group, wantGroup) {
			continue
		}
		if req.OnlineOnly && !fn.Online {
			continue
		}
		if fn.Online {
			online++
		}
		nodes = append(nodes, mcp.FleetNodeSummary{
			ID:          fn.ID,
			Name:        fn.Name,
			Role:        fn.Role,
			Group:       fn.Group,
			Host:        fn.Host,
			MAC:         fn.MAC,
			WebURL:      fn.WebURL,
			Online:      fn.Online,
			LatencyMs:   fn.LatencyMs,
			Load1:       fn.Load1,
			MemUsedGB:   fn.MemUsedGB,
			MemTotalGB:  fn.MemTotalGB,
			DiskUsedGB:  fn.DiskUsedGB,
			DiskTotalGB: fn.DiskTotalGB,
			TempC:       fn.TempC,
			UptimeSec:   fn.UptimeSec,
			CheckedAt:   fn.CheckedAt,
		})
	}
	return mcp.FleetStatusResult{
		Total:  len(nodes),
		Online: online,
		Nodes:  nodes,
	}
}

func (b aiBackend) ProxyStatus(_ context.Context) mcp.ProxyStatusResult {
	a := b.a
	mh := (opsBridge{a}).readMihomoCached()
	out := mcp.ProxyStatusResult{
		Online:         mh.Online,
		Version:        mh.Version,
		Mode:           mh.Mode,
		MemoryMB:       mh.MemoryMB,
		Connections:    mh.Connections,
		ProxyRateMbps:  round2(mh.ProxyRateMbps),
		DirectRateMbps: round2(mh.DirectRateMbps),
		Groups:         []mcp.ProxyGroupSummary{},
	}
	if a.sub.traffic != nil {
		if totals := a.sub.traffic.totals24h(time.Now()); totals != nil {
			tVal, pVal := totals.Total, totals.Proxy
			out.Traffic24hTotalBytes = &tVal
			out.Traffic24hProxyBytes = &pVal
		}
	}
	names := make([]string, 0, len(mh.Proxies))
	for name := range mh.Proxies {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		var p struct {
			Type string   `json:"type"`
			Now  string   `json:"now"`
			All  []string `json:"all"`
		}
		if json.Unmarshal(mh.Proxies[name], &p) != nil {
			continue
		}
		switch p.Type {
		case "Selector", "URLTest", "Fallback", "LoadBalance":
			out.Groups = append(out.Groups, mcp.ProxyGroupSummary{
				Name: name,
				Type: p.Type,
				Now:  p.Now,
				All:  p.All,
			})
		}
	}
	return out
}

func (b aiBackend) GatewayServices(_ context.Context) mcp.GatewayServicesResult {
	a := b.a
	a.cache.mu.RLock()
	sys := a.cache.cachedSystem
	wanProto := a.cache.wanProto
	ts := a.cache.tailscale
	svcs := append([]HostServiceTelemetry(nil), a.cache.hostServices...)
	ports := append([]PortTelemetry(nil), a.cache.cachedPorts...)
	a.cache.mu.RUnlock()

	portList := make([]mcp.GatewayPortSummary, 0, len(ports))
	for _, p := range ports {
		portList = append(portList, mcp.GatewayPortSummary{
			ID:        p.ID,
			Status:    p.Status,
			SpeedMbps: p.SpeedMbps,
			RxMbps:    p.RxMbps,
			TxMbps:    p.TxMbps,
			CRCErrors: p.CRCErrors,
		})
	}
	svcList := make([]mcp.GatewayServiceSummary, 0, len(svcs))
	for _, s := range svcs {
		svcList = append(svcList, mcp.GatewayServiceSummary{
			ID:      s.ID,
			Name:    s.Name,
			Running: s.Running,
			Enabled: s.Enabled,
		})
	}
	return mcp.GatewayServicesResult{
		Host:            sys.Host,
		RouterLabel:     sys.RouterLabel,
		WANProto:        wanProto,
		TailscaleOnline: ts.Online,
		TailscaleIP:     ts.IP,
		DirectPeers:     ts.DirectPeers,
		RelayPeers:      ts.RelayPeers,
		Ports:           portList,
		Services:        svcList,
	}
}

func (b aiBackend) SelectProxy(ctx context.Context, group, node string, actor registry.Actor) (mcp.ProxySelectResult, error) {
	if !actorAllowsHost(actor, registry.HostKindGateway, "") {
		return mcp.ProxySelectResult{}, registry.ErrHostForbidden
	}
	group = strings.TrimSpace(group)
	node = strings.TrimSpace(node)
	if group == "" || node == "" {
		return mcp.ProxySelectResult{}, errors.New("group and node are required")
	}
	payload, err := json.Marshal(map[string]string{"name": node})
	if err != nil {
		return mcp.ProxySelectResult{}, err
	}
	ob := opsBridge{b.a}
	resp, err := ob.mihomoReqCtx(ctx, http.MethodPut, "/proxies/"+url.PathEscape(group), bytes.NewReader(payload))
	if err != nil {
		return mcp.ProxySelectResult{}, fmt.Errorf("proxy api unreachable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return mcp.ProxySelectResult{}, fmt.Errorf("proxy api rejected selection (HTTP %d)", resp.StatusCode)
	}
	ob.refreshMihomoMeta(true)
	return mcp.ProxySelectResult{OK: true, Group: group, Node: node}, nil
}

func (b aiBackend) WakeDevice(_ context.Context, req mcp.WakeDeviceRequest, actor registry.Actor) (mcp.WakeDeviceResult, error) {
	a := b.a
	macRaw := strings.TrimSpace(req.MAC)
	targetName := strings.TrimSpace(req.NodeID)
	if macRaw == "" && targetName != "" {
		a.cache.mu.RLock()
		for _, fn := range a.cache.fleetNodes {
			if strings.EqualFold(fn.ID, targetName) || strings.EqualFold(fn.Name, targetName) {
				macRaw = fn.MAC
				targetName = fn.Name
				break
			}
		}
		a.cache.mu.RUnlock()
	}
	if macRaw == "" {
		return mcp.WakeDeviceResult{}, errors.New("mac or fleet nodeId with configured MAC is required")
	}
	hw, err := net.ParseMAC(macRaw)
	if err != nil || len(hw) != 6 || hw[0]&0x01 != 0 || hw.String() == "00:00:00:00:00:00" {
		return mcp.WakeDeviceResult{}, errors.New("invalid unicast MAC address")
	}
	macUpper := strings.ToUpper(hw.String())
	if !actorAllowsHost(actor, registry.HostKindDevice, macUpper) {
		return mcp.WakeDeviceResult{}, registry.ErrHostForbidden
	}
	p6 := a.sub.policy6
	if p6 != nil {
		p6.mu.Lock()
		if last, ok := p6.wolLast[macUpper]; ok && time.Since(last) < time.Second {
			p6.mu.Unlock()
			return mcp.WakeDeviceResult{}, errors.New("rate limited: retry after 1 second")
		}
		p6.wolLast[macUpper] = time.Now()
		p6.mu.Unlock()
	}
	sender := sendMagicPacketUDP
	if p6 != nil && p6.sendWOL != nil {
		sender = p6.sendWOL
	}
	if err := sender(hw); err != nil {
		return mcp.WakeDeviceResult{}, fmt.Errorf("send magic packet failed: %w", err)
	}
	return mcp.WakeDeviceResult{OK: true, MAC: macUpper, Target: targetName}, nil
}
