package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/model"
	"homelab-agent/internal/sysx"
)

const (
	terminalMaxCmdLen     = 512
	terminalMaxCwdLen     = 256
	terminalMaxOutBytes   = 32 << 10
	terminalLocalTimeout  = 15 * time.Second
)

type terminalHostItem struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Role           string `json:"role,omitempty"`
	Group          string `json:"group,omitempty"`
	OS             string `json:"os,omitempty"`
	PowerMode      string `json:"powerMode,omitempty"`
	Online         bool   `json:"online"`
	SSHAlias       string `json:"sshAlias,omitempty"`
	CrossDeskID    string `json:"crossdeskId,omitempty"`
	HasDesktop     bool   `json:"hasDesktop"`
	IsOpenWrt      bool   `json:"isOpenWrt"`
	IsLocalGateway bool   `json:"isLocalGateway"`
}

type desktopHostItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Role        string `json:"role,omitempty"`
	Group       string `json:"group,omitempty"`
	OS          string `json:"os,omitempty"`
	PowerMode   string `json:"powerMode,omitempty"`
	CrossDeskID string `json:"crossdeskId,omitempty"`
	Online      bool   `json:"online"`
	SSHOk       bool   `json:"sshOk"`
	CrossDeskOk bool   `json:"crossdeskOk"`
	EgoOk       *bool  `json:"egoOk,omitempty"`
	Locked      *bool  `json:"locked,omitempty"`
	OpsDetail   string `json:"opsDetail,omitempty"`
}

type terminalExecResponse struct {
	OK         bool   `json:"ok"`
	Host       string `json:"host"`
	ExitCode   int    `json:"exitCode"`
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	DurationMs int64  `json:"durationMs"`
	Cwd        string `json:"cwd,omitempty"`
}

type terminalCappedBuf struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (c *terminalCappedBuf) Write(p []byte) (int, error) {
	origLen := len(p)
	if c.limit > 0 {
		rem := c.limit - c.buf.Len()
		if rem <= 0 {
			c.truncated = true
			return origLen, nil
		}
		if len(p) > rem {
			p = p[:rem]
			c.truncated = true
		}
	}
	_, _ = c.buf.Write(p)
	return origLen, nil
}

func (c *terminalCappedBuf) String() string {
	if c.truncated {
		return c.buf.String() + "\n...[truncated at 32KB]"
	}
	return c.buf.String()
}

func isSiteHostBlocked(site *config.SiteConfig, host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if cp.IsBlockedHost(h) {
		return true
	}
	if site != nil && site.ControlPlane != nil {
		for _, b := range site.ControlPlane.BlockedHosts {
			if strings.EqualFold(strings.TrimSpace(b), h) {
				return true
			}
		}
	}
	return false
}

func nodeHasTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(strings.TrimSpace(t), want) {
			return true
		}
	}
	return false
}

func trailingHostSegment(name string) string {
	s := strings.ToLower(strings.TrimSpace(strings.Split(name, ".")[0]))
	if idx := strings.LastIndexByte(s, '-'); idx >= 0 {
		seg := strings.TrimSpace(s[idx+1:])
		if len(seg) >= 2 {
			return seg
		}
	}
	return s
}

func isLocalGatewayHostID(site *config.SiteConfig, host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if h == "gateway" || h == "local" {
		return true
	}
	if site != nil {
		if sn := strings.ToLower(strings.TrimSpace(site.HostName)); sn != "" {
			if h == sn || (len(h) >= 2 && h == trailingHostSegment(sn)) {
				return true
			}
		}
	}
	if hn, err := os.Hostname(); err == nil {
		low := strings.ToLower(strings.TrimSpace(strings.Split(hn, ".")[0]))
		if low != "" && (h == low || (len(h) >= 2 && h == trailingHostSegment(low))) {
			return true
		}
	}
	return false
}

func isLocalGatewayNode(site *config.SiteConfig, fn config.FleetNodeConfig) bool {
	id := strings.ToLower(strings.TrimSpace(fn.ID))
	if isLocalGatewayHostID(site, id) || nodeHasTag(fn.Tags, "gateway") || nodeHasTag(fn.Tags, "hub") {
		return true
	}
	host := strings.TrimSpace(fn.Host)
	if host == "127.0.0.1" || strings.EqualFold(host, "localhost") {
		return true
	}
	if site != nil && site.GatewayIP != "" && strings.EqualFold(host, strings.TrimSpace(site.GatewayIP)) {
		return true
	}
	return false
}

func normalizeTerminalOS(cfgOS, spokeOS string) string {
	s := strings.ToLower(strings.TrimSpace(cfgOS))
	if s == "" {
		s = strings.ToLower(strings.TrimSpace(spokeOS))
	}
	switch {
	case strings.Contains(s, "openwrt") || strings.Contains(s, "istoreos"):
		return "openwrt"
	case strings.Contains(s, "macos") || strings.Contains(s, "darwin"):
		return "macos"
	case strings.Contains(s, "win"):
		return "windows"
	case s != "":
		return "linux"
	default:
		return ""
	}
}

func isNonSSHHardwareNode(fn config.FleetNodeConfig, isLocalGw bool) bool {
	if isLocalGw || fn.SSHAlias != "" || fn.Sweep || fn.Port == 22 {
		return false
	}
	osLow := strings.ToLower(strings.TrimSpace(fn.OS))
	if osLow == "ios" || osLow == "android" || nodeHasTag(fn.Tags, "phone") || nodeHasTag(fn.Tags, "mobile") {
		return true
	}
	if fn.OS != "" || fn.CrossDeskID != "" {
		return false
	}
	for _, t := range []string{
		"modem", "switch", "camera", "printer", "iot",
		"ap", "service", "monitor", "ilo", "oob", "auto-discovered",
	} {
		if nodeHasTag(fn.Tags, t) {
			return true
		}
	}
	return false
}

func snapshotRawFleetOnline(a *Agent) map[string]bool {
	a.cache.mu.RLock()
	rawFleet := append([]FleetNodeTelemetry(nil), a.cache.fleetNodes...)
	a.cache.mu.RUnlock()
	out := make(map[string]bool, len(rawFleet))
	for _, f := range rawFleet {
		if id := strings.ToLower(strings.TrimSpace(f.ID)); id != "" {
			out[id] = f.Online
		}
	}
	return out
}

func snapshotTerminalMaps(a *Agent) (map[string]FleetNodeTelemetry, map[string]model.SpokeHostDetail, map[string]model.SpokeOpsHost) {
	a.cache.mu.RLock()
	rawFleet := append([]FleetNodeTelemetry(nil), a.cache.fleetNodes...)
	spoke := a.cache.spoke.WithFreshness(time.Now())
	a.cache.mu.RUnlock()

	fleetMap := make(map[string]FleetNodeTelemetry, len(rawFleet))
	for _, f := range enrichFleetNodesFromSpoke(rawFleet, spoke) {
		fleetMap[strings.ToLower(strings.TrimSpace(f.ID))] = f
	}
	hostMap := make(map[string]model.SpokeHostDetail)
	opsMap := make(map[string]model.SpokeOpsHost)
	if spoke != nil {
		for _, hd := range spoke.Hosts {
			if k := strings.ToLower(strings.TrimSpace(hd.HostID)); k != "" {
				hostMap[k] = hd
			}
		}
		for _, op := range spoke.Ops {
			if k := strings.ToLower(strings.TrimSpace(op.Host)); k != "" {
				opsMap[k] = op
			}
		}
	}
	return fleetMap, hostMap, opsMap
}

func (h servicesRoutes) handleV2TerminalHosts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	site := h.a.siteConfig()
	fleetMap, hostMap, opsMap := snapshotTerminalMaps(h.a)

	hosts := make([]terminalHostItem, 0, len(site.FleetNodes)+1)
	hasLocalGw := false
	for _, fn := range site.FleetNodes {
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		if id == "" || isSiteHostBlocked(site, id) {
			continue
		}
		localGw := isLocalGatewayNode(site, fn)
		if isNonSSHHardwareNode(fn, localGw) {
			continue
		}
		if localGw {
			hasLocalGw = true
		}
		hd := hostMap[id]
		ft, hasFleet := fleetMap[id]
		op, hasOp := opsMap[id]
		osName := normalizeTerminalOS(fn.OS, hd.OS)
		online := localGw || (hasFleet && ft.Online) || (hasOp && op.SSHOk)
		alias := strings.TrimSpace(fn.SSHAlias)
		if alias == "" {
			alias = id
		}
		name := strings.TrimSpace(fn.Name)
		if name == "" {
			name = id
		}
		isOpenWrt := osName == "openwrt" || nodeHasTag(fn.Tags, "openwrt") || (nodeHasTag(fn.Tags, "router") && (localGw || fn.SSHAlias != "" || fn.Port == 22))
		hasDesktop := osName == "macos" || osName == "windows" || strings.TrimSpace(fn.CrossDeskID) != ""
		pm := strings.TrimSpace(fn.PowerMode)
		if pm == "" && strings.TrimSpace(fn.SleepMethod) != "" {
			pm = "on-demand"
		}
		hosts = append(hosts, terminalHostItem{
			ID:             id,
			Name:           name,
			Role:           strings.TrimSpace(fn.Role),
			Group:          strings.TrimSpace(fn.Group),
			OS:             osName,
			PowerMode:      pm,
			Online:         online,
			SSHAlias:       alias,
			CrossDeskID:    strings.TrimSpace(fn.CrossDeskID),
			HasDesktop:     hasDesktop,
			IsOpenWrt:      isOpenWrt,
			IsLocalGateway: localGw,
		})
	}
	if !hasLocalGw {
		gwID := "gateway"
		label := "Gateway"
		if site != nil {
			if seg := trailingHostSegment(site.HostName); seg != "" {
				gwID = seg
			}
			if strings.TrimSpace(site.RouterLabel) != "" {
				label = strings.TrimSpace(site.RouterLabel)
			}
		}
		if !isSiteHostBlocked(site, gwID) {
			hosts = append([]terminalHostItem{{
				ID:             gwID,
				Name:           label,
				Role:           "Gateway",
				Group:          "Router",
				OS:             "openwrt",
				Online:         true,
				SSHAlias:       gwID,
				IsOpenWrt:      true,
				IsLocalGateway: true,
			}}, hosts...)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"hosts": hosts})
}

func (h servicesRoutes) handleV2DesktopHosts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	site := h.a.siteConfig()
	fleetMap, hostMap, opsMap := snapshotTerminalMaps(h.a)

	hosts := make([]desktopHostItem, 0, 8)
	for _, fn := range site.FleetNodes {
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		if id == "" || isSiteHostBlocked(site, id) {
			continue
		}
		osName := normalizeTerminalOS(fn.OS, hostMap[id].OS)
		cdID := strings.TrimSpace(fn.CrossDeskID)
		if cdID == "" && osName != "macos" && osName != "windows" {
			continue
		}
		ft, hasFleet := fleetMap[id]
		op, hasOp := opsMap[id]
		name := strings.TrimSpace(fn.Name)
		if name == "" {
			name = id
		}
		pm := strings.TrimSpace(fn.PowerMode)
		if pm == "" && strings.TrimSpace(fn.SleepMethod) != "" {
			pm = "on-demand"
		}
		hosts = append(hosts, desktopHostItem{
			ID:          id,
			Name:        name,
			Role:        strings.TrimSpace(fn.Role),
			Group:       strings.TrimSpace(fn.Group),
			OS:          osName,
			PowerMode:   pm,
			CrossDeskID: cdID,
			Online:      (hasFleet && ft.Online) || (hasOp && (op.SSHOk || op.CrossDeskOk)),
			SSHOk:       hasOp && op.SSHOk,
			CrossDeskOk: hasOp && op.CrossDeskOk,
			EgoOk:       op.EgoOk,
			Locked:      op.Locked,
			OpsDetail:   op.Detail,
		})
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, map[string]any{"hosts": hosts})
}

func resolveTerminalHostTarget(site *config.SiteConfig, spokes []cp.SpokeInfo, host string) (known bool, localGw bool) {
	if isLocalGatewayHostID(site, host) {
		return true, true
	}
	if site != nil {
		for _, fn := range site.FleetNodes {
			if strings.EqualFold(strings.TrimSpace(fn.ID), host) {
				return true, isLocalGatewayNode(site, fn)
			}
		}
	}
	for _, sp := range spokes {
		if strings.EqualFold(strings.TrimSpace(sp.ID), host) {
			return true, false
		}
	}
	return false, false
}

func runLocalGatewayShell(ctx context.Context, command, cwd string) terminalExecResponse {
	start := time.Now()
	tctx, cancel := context.WithTimeout(ctx, terminalLocalTimeout)
	defer cancel()

	cmd := sysx.Command(tctx, "/bin/sh", "-s")
	cmd.Stdin = strings.NewReader(command + "\n")
	if cwd != "" {
		cmd.Dir = cwd
	}
	stdout := &terminalCappedBuf{limit: terminalMaxOutBytes}
	stderr := &terminalCappedBuf{limit: terminalMaxOutBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr

	err := cmd.Run()
	exitCode := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.Is(tctx.Err(), context.DeadlineExceeded) {
			exitCode = 124
		} else if errors.As(err, &exitErr) {
			exitCode = exitErr.ExitCode()
		} else {
			exitCode = -1
			if stderr.buf.Len() == 0 {
				_, _ = stderr.Write([]byte(err.Error()))
			}
		}
	}
	return terminalExecResponse{
		OK:         exitCode == 0,
		ExitCode:   exitCode,
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		DurationMs: time.Since(start).Milliseconds(),
		Cwd:        cwd,
	}
}

func (h servicesRoutes) handleV2TerminalExec(w http.ResponseWriter, r *http.Request) {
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
		Host string `json:"host"`
		Cmd  string `json:"cmd"`
		Cwd  string `json:"cwd"`
	}
	if err := decodeJSONBody(w, r, &req, 8<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid terminal request JSON")
		return
	}
	host := strings.ToLower(strings.TrimSpace(req.Host))
	cmdStr := strings.TrimSpace(req.Cmd)
	cwd := strings.TrimSpace(req.Cwd)
	if host == "" {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "host is required")
		return
	}
	site := h.a.siteConfig()
	if isSiteHostBlocked(site, host) {
		h.a.recordAudit("controlplane", "warn", "terminal exec blocked by isolation policy", map[string]string{
			"host": host, "actor": actor.Label, "status": "blocked",
		})
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "host is blocked by Homelab isolation policy")
		return
	}
	if cmdStr == "" || len(cmdStr) > terminalMaxCmdLen || strings.ContainsAny(cmdStr, "\r\n") {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "single-line cmd (1-512 chars) is required")
		return
	}
	if cwd != "" && (len(cwd) > terminalMaxCwdLen || strings.ContainsAny(cwd, "\r\n\x00") || slices.Contains(strings.Split(cwd, "/"), "..")) {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid cwd path")
		return
	}
	known, localGw := resolveTerminalHostTarget(site, h.a.actionBus().Spokes(), host)
	if !known {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "unknown terminal host")
		return
	}

	if localGw {
		res := runLocalGatewayShell(r.Context(), cmdStr, cwd)
		res.Host = host
		h.a.recordAudit("controlplane", "info", "terminal command executed", map[string]string{
			"host": host, "actor": actor.Label, "mode": "local", "exitCode": strconv.Itoa(res.ExitCode),
		})
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, res)
		return
	}

	args := map[string]any{"host": host, "cmd": cmdStr}
	if cwd != "" {
		args["cwd"] = cwd
	}
	rec, err := h.a.actionBus().Dispatch(r.Context(), "terminal.exec", args, actor.Label)
	lvl := "info"
	if err != nil {
		lvl = "warn"
	}
	h.a.recordAudit("controlplane", lvl, "terminal command executed", map[string]string{
		"host": host, "actor": actor.Label, "mode": "spoke", "status": rec.Status,
	})
	if err != nil {
		status := http.StatusBadGateway
		code := httpx.CodeInternalError
		if errors.Is(err, cp.ErrInvalidArguments) || errors.Is(err, cp.ErrUnknownAction) {
			status = http.StatusBadRequest
			code = httpx.CodeBadRequest
		} else if errors.Is(err, cp.ErrNoOnlineSpoke) {
			status = http.StatusServiceUnavailable
			code = httpx.CodeServiceUnavailable
		} else if errors.Is(err, cp.ErrActionTimedOut) {
			status = http.StatusGatewayTimeout
			code = httpx.CodeGatewayTimeout
		}
		writeAPIError(w, status, code, err.Error())
		return
	}
	var out terminalExecResponse
	if len(rec.Result) > 0 {
		if uErr := json.Unmarshal(rec.Result, &out); uErr != nil {
			out = terminalExecResponse{OK: true, Host: host, Stdout: string(rec.Result), DurationMs: rec.DurationMs, Cwd: cwd}
		}
	}
	if out.Host == "" {
		out.Host = host
	}
	if out.DurationMs == 0 {
		out.DurationMs = rec.DurationMs
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, out)
}
