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
	"slices"
	"sort"
	"strings"
	"time"

	"homelab-agent/internal/httpx"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/registry"
)

const (
	fleetAlertDiskWarnPct = 85.0
	fleetAlertDiskCritPct = 92.0
	fleetAlertTempWarnC   = 70.0
	fleetAlertTempCritC   = 80.0
)

func computeNodeAlerts(fn FleetNodeTelemetry) []mcp.FleetAlert {
	var alerts []mcp.FleetAlert
	if !fn.Online {
		if strings.EqualFold(strings.TrimSpace(fn.PowerMode), "on-demand") {
			return alerts
		}
		alerts = append(alerts, mcp.FleetAlert{
			NodeID:   fn.ID,
			NodeName: fn.Name,
			Kind:     "offline",
			Severity: "critical",
			Detail:   fmt.Sprintf("%s unreachable", fn.Host),
		})
		return alerts
	}
	for _, v := range fn.Volumes {
		if v.UsedPct >= fleetAlertDiskCritPct {
			alerts = append(alerts, mcp.FleetAlert{
				NodeID:   fn.ID,
				NodeName: fn.Name,
				Kind:     "disk_high",
				Severity: "critical",
				Detail:   fmt.Sprintf("%s %.1f%% (%.1f/%.1f GB)", v.Mount, v.UsedPct, v.UsedGB, v.TotalGB),
			})
		} else if v.UsedPct >= fleetAlertDiskWarnPct {
			alerts = append(alerts, mcp.FleetAlert{
				NodeID:   fn.ID,
				NodeName: fn.Name,
				Kind:     "disk_high",
				Severity: "warn",
				Detail:   fmt.Sprintf("%s %.1f%% (%.1f/%.1f GB)", v.Mount, v.UsedPct, v.UsedGB, v.TotalGB),
			})
		}
	}
	hot := fn.MaxTempC
	if hot == nil {
		hot = fn.TempC
	}
	if hot != nil && *hot >= fleetAlertTempWarnC {
		sev := "warn"
		if *hot >= fleetAlertTempCritC {
			sev = "critical"
		}
		alerts = append(alerts, mcp.FleetAlert{
			NodeID:   fn.ID,
			NodeName: fn.Name,
			Kind:     "temp_high",
			Severity: sev,
			Detail:   fmt.Sprintf("sensor hotspot %.1fC", *hot),
		})
	}
	if fn.FailedUnits > 0 {
		alerts = append(alerts, mcp.FleetAlert{
			NodeID:   fn.ID,
			NodeName: fn.Name,
			Kind:     "failed_units",
			Severity: "warn",
			Detail:   fmt.Sprintf("%d failed systemd unit(s)", fn.FailedUnits),
		})
	}
	return alerts
}

func toFleetNodeSummary(fn FleetNodeTelemetry) mcp.FleetNodeSummary {
	var vols []mcp.FleetVolumeSummary
	for _, v := range fn.Volumes {
		vols = append(vols, mcp.FleetVolumeSummary{
			Mount:   v.Mount,
			UsedGB:  v.UsedGB,
			TotalGB: v.TotalGB,
			UsedPct: v.UsedPct,
		})
	}
	return mcp.FleetNodeSummary{
		ID:          fn.ID,
		Name:        fn.Name,
		Role:        fn.Role,
		Group:       fn.Group,
		Tags:        append([]string(nil), fn.Tags...),
		Host:        fn.Host,
		MAC:          fn.MAC,
		PowerMode:    fn.PowerMode,
		CrossDeskID:  fn.CrossDeskID,
		Provider:     fn.Provider,
		RenewalDate:  fn.RenewalDate,
		BillingCycle: fn.BillingCycle,
		WebURL:       fn.WebURL,
		Online:      fn.Online,
		LatencyMs:   fn.LatencyMs,
		Load1:       fn.Load1,
		MemUsedGB:   fn.MemUsedGB,
		MemTotalGB:  fn.MemTotalGB,
		DiskUsedGB:  fn.DiskUsedGB,
		DiskTotalGB: fn.DiskTotalGB,
		Volumes:     vols,
		TempC:       fn.TempC,
		MaxTempC:    fn.MaxTempC,
		FailedUnits: fn.FailedUnits,
		UptimeSec:   fn.UptimeSec,
		CheckedAt:   fn.CheckedAt,
		Alerts:      computeNodeAlerts(fn),
	}
}

func (h servicesRoutes) handleAIFleet(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	res := aiBackend(h).FleetStatus(r.Context(), mcp.FleetStatusRequest{
		Group:      strings.TrimSpace(q.Get("group")),
		Tag:        strings.TrimSpace(q.Get("tag")),
		OnlineOnly: q.Get("onlineOnly") == "1" || strings.EqualFold(q.Get("onlineOnly"), "true"),
		AlertsOnly: q.Get("alertsOnly") == "1" || strings.EqualFold(q.Get("alertsOnly"), "true"),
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
	wantTag := strings.ToLower(strings.TrimSpace(req.Tag))
	nodes := make([]mcp.FleetNodeSummary, 0, len(fleet))
	allAlerts := make([]mcp.FleetAlert, 0)
	online := 0
	for _, fn := range fleet {
		if wantGroup != "" && !strings.EqualFold(fn.Group, wantGroup) {
			continue
		}
		if wantTag != "" && !slices.ContainsFunc(fn.Tags, func(t string) bool { return strings.EqualFold(t, wantTag) }) {
			continue
		}
		if req.OnlineOnly && !fn.Online {
			continue
		}
		summary := toFleetNodeSummary(fn)
		if req.AlertsOnly && len(summary.Alerts) == 0 {
			continue
		}
		if summary.Online {
			online++
		}
		allAlerts = append(allAlerts, summary.Alerts...)
		nodes = append(nodes, summary)
	}
	return mcp.FleetStatusResult{
		Total:      len(nodes),
		Online:     online,
		AlertCount: len(allAlerts),
		Alerts:     allAlerts,
		Nodes:      nodes,
	}
}

func (b aiBackend) FleetNode(ctx context.Context, req mcp.FleetNodeRequest, actor registry.Actor) (mcp.FleetNodeDetailResult, error) {
	wantID := strings.TrimSpace(req.ID)
	wantName := strings.TrimSpace(req.Name)
	if wantID == "" && wantName == "" {
		return mcp.FleetNodeDetailResult{}, errors.New("id or name is required")
	}
	a := b.a
	a.cache.mu.RLock()
	fleet := append([]FleetNodeTelemetry(nil), a.cache.fleetNodes...)
	a.cache.mu.RUnlock()

	var matched *FleetNodeTelemetry
	for i := range fleet {
		fn := &fleet[i]
		if (wantID != "" && strings.EqualFold(fn.ID, wantID)) || (wantName != "" && strings.EqualFold(fn.Name, wantName)) {
			matched = fn
			break
		}
	}
	if matched == nil {
		return mcp.FleetNodeDetailResult{}, errors.New("fleet node not found")
	}

	res := mcp.FleetNodeDetailResult{
		Node:     toFleetNodeSummary(*matched),
		Services: []registry.ResolvedService{},
	}
	if matched.MAC != "" {
		if dev, err := b.GetDevice(ctx, mcp.DeviceGetRequest{MAC: matched.MAC}, actor); err == nil {
			res.Device = dev.Device
			res.Services = dev.Services
		}
	} else if ipHost, _, err := net.SplitHostPort(matched.Host); err == nil && ipHost != "" {
		if dev, err := b.GetDevice(ctx, mcp.DeviceGetRequest{IP: ipHost}, actor); err == nil {
			res.Device = dev.Device
			res.Services = dev.Services
		}
	} else if net.ParseIP(matched.Host) != nil {
		if dev, err := b.GetDevice(ctx, mcp.DeviceGetRequest{IP: matched.Host}, actor); err == nil {
			res.Device = dev.Device
			res.Services = dev.Services
		}
	}
	return res, nil
}

func (b aiBackend) FleetAlerts(ctx context.Context) mcp.FleetAlertsResult {
	st := b.FleetStatus(ctx, mcp.FleetStatusRequest{})
	alerts := append([]mcp.FleetAlert(nil), st.Alerts...)
	ov := b.Overview(ctx)
	if !ov.WANOnline {
		alerts = append(alerts, mcp.FleetAlert{
			NodeID: "gateway", NodeName: ov.Host, Kind: "gateway", Severity: "critical", Detail: "WAN offline",
		})
	}
	if !ov.MihomoOnline {
		alerts = append(alerts, mcp.FleetAlert{
			NodeID: "gateway", NodeName: ov.Host, Kind: "gateway", Severity: "critical", Detail: "proxy core offline",
		})
	}
	return mcp.FleetAlertsResult{
		TotalNodes:  st.Total,
		OnlineNodes: st.Online,
		AlertCount:  len(alerts),
		Alerts:      alerts,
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
				macRaw = strings.TrimSpace(fn.WolMAC)
				if macRaw == "" {
					macRaw = fn.MAC
				}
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

func (b aiBackend) EgressAudit(ctx context.Context, force bool) mcp.EgressAuditResult {
	return b.a.runEgressAudit(ctx, force)
}

func (b aiBackend) ComputeCapacity(_ context.Context, req mcp.ComputeCapacityRequest) (any, error) {
	return buildComputeCapacityPayload(b.a, req.OS, req.MinMemGB, req.Tools, req.NeedSlots), nil
}

func (b aiBackend) JobsList(_ context.Context) (any, error) {
	return map[string]any{"ok": true, "jobs": globalJobStore.list(b.a.life.cfg.DataDir)}, nil
}

func (b aiBackend) JobsGet(_ context.Context, jobID string) (any, error) {
	job, ok := globalJobStore.get(b.a.life.cfg.DataDir, jobID)
	if !ok {
		return nil, errors.New("job not found")
	}
	return map[string]any{"ok": true, "job": job}, nil
}

func (b aiBackend) JobsRun(_ context.Context, req mcp.JobsRunRequest, actor registry.Actor) (any, error) {
	job, _, _, err := startManagedJobWithOpts(b.a, req.Host, req.Cmd, req.Label, req.Cwd, actor.Label, req.TimeoutSec, req.TaskID, req.LeaseID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "job": job}, nil
}

func (b aiBackend) JobsCancel(_ context.Context, jobID string, actor registry.Actor) (any, error) {
	job, ok := cancelManagedJobByID(b.a, jobID, actor.Label)
	if !ok {
		return nil, errors.New("job not found")
	}
	return map[string]any{"ok": true, "job": job}, nil
}

func (b aiBackend) TaskQueue(_ context.Context) (any, error) {
	rawNodes, _ := collectComputeNodesRaw(b.a)
	nodes, schedSnap := globalComputeScheduler.EnrichNodesAndSnapshot(b.a.life.cfg.DataDir, rawNodes)
	return map[string]any{"ok": true, "scheduler": schedSnap, "nodes": nodes}, nil
}

func (b aiBackend) TaskSubmit(_ context.Context, req mcp.TaskSubmitRequest, actor registry.Actor) (any, error) {
	submittedBy := strings.TrimSpace(req.SubmittedBy)
	if submittedBy == "" {
		submittedBy = actor.Label
	}
	rawNodes, _ := collectComputeNodesRaw(b.a)
	task, meta, err := globalComputeScheduler.Submit(b.a.life.cfg.DataDir, TaskSubmitInput{
		Title: req.Title, Repo: req.Repo, Weight: req.Weight,
		NeedSlots: req.NeedSlots, NeedMemGB: req.NeedMemGB,
		NeedOS: req.NeedOS, NeedTools: req.NeedTools,
		PreferredHost: req.PreferredHost, Cmd: req.Cmd, Cwd: req.Cwd,
		Priority: req.Priority, TTLSec: req.TTLSec,
		SubmittedBy: submittedBy, AutoClaim: req.AutoClaim,
	}, rawNodes)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "task": task, "meta": meta}, nil
}

func (b aiBackend) TaskClaim(_ context.Context, req mcp.TaskClaimRequest, actor registry.Actor) (any, error) {
	agentID := strings.TrimSpace(req.AgentID)
	if agentID == "" {
		agentID = actor.Label
	}
	rawNodes, _ := collectComputeNodesRaw(b.a)
	task, claimed, reason, err := globalComputeScheduler.Claim(b.a.life.cfg.DataDir, TaskClaimInput{
		TaskID: req.TaskID, AgentID: agentID, Host: req.Host,
		OS: req.OS, Tools: req.Tools, Repo: req.Repo, TTLSec: req.TTLSec,
	}, rawNodes)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "claimed": claimed, "reason": reason, "task": task}, nil
}

func (b aiBackend) TaskHeartbeat(_ context.Context, req mcp.TaskHeartbeatRequest, _ registry.Actor) (any, error) {
	task, err := globalComputeScheduler.Heartbeat(b.a.life.cfg.DataDir, TaskHeartbeatInput{
		TaskID: req.TaskID, LeaseID: req.LeaseID, AgentID: req.AgentID,
		Progress: req.Progress, JobID: req.JobID, ExtendSec: req.ExtendSec,
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "task": task}, nil
}

func (b aiBackend) TaskComplete(_ context.Context, req mcp.TaskCompleteRequest, _ registry.Actor) (any, error) {
	var tr *TaskTestResult
	if req.TestResult != nil {
		tr = &TaskTestResult{
			Passed: req.TestResult.Passed, Failed: req.TestResult.Failed,
			Skipped: req.TestResult.Skipped, Reruns: req.TestResult.Reruns,
			Category: req.TestResult.Category, Commit: req.TestResult.Commit,
			Manifest: req.TestResult.Manifest, Failures: req.TestResult.Failures,
		}
	}
	rawNodes, _ := collectComputeNodesRaw(b.a)
	task, err := globalComputeScheduler.Complete(b.a.life.cfg.DataDir, TaskCompleteInput{
		TaskID: req.TaskID, LeaseID: req.LeaseID, Status: req.Status,
		ExitCode: req.ExitCode, Summary: req.Summary,
		TestResult: tr, EvidencePath: req.EvidencePath,
	}, rawNodes)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "task": task}, nil
}

func (b aiBackend) TopologyHome(_ context.Context) (any, error) {
	return buildHomeTopologyPayload(b.a), nil
}

func (b aiBackend) UpdatesStatus(ctx context.Context, refresh bool) (any, error) {
	return buildFleetUpdatesPayload(ctx, b.a, refresh), nil
}

func (b aiBackend) MachineUpgrade(ctx context.Context, req mcp.MachineUpgradeRequest, actor registry.Actor) (any, error) {
	res, _, _, err := triggerFleetUpgrade(ctx, b.a, req, actor.Label)
	if err != nil {
		return nil, err
	}
	return res, nil
}

func (b aiBackend) EnergyStatus(ctx context.Context, refresh bool) (any, error) {
	return buildEnergyPayload(ctx, b.a, refresh), nil
}

func (b aiBackend) PowerModeStatus(ctx context.Context, refresh bool) (any, error) {
	return buildPowerModePayload(ctx, b.a, refresh), nil
}

func (b aiBackend) PowerModeSwitch(ctx context.Context, mode string, confirm bool, actor registry.Actor) (any, error) {
	return applyPowerMode(ctx, b.a, PowerModeApplyRequest{Mode: mode, Confirm: confirm}, actor.Label)
}

func (b aiBackend) DispatchAction(ctx context.Context, action string, args map[string]any, actor registry.Actor) (json.RawMessage, error) {
	rec, err := b.a.actionBus().Dispatch(ctx, action, args, actor.Label)
	if err != nil {
		return nil, err
	}
	return rec.Result, nil
}
