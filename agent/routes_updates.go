package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/httpx"
	"homelab-agent/internal/mcp"
)

const (
	updatesCacheTTL       = 5 * time.Minute
	updatesSweepMaxConc   = 6
	updatesInspectTimeout = 20 * time.Second
	updatesUpgradeTimeout = 300 * time.Second
	updatesMaxOutBytes    = 32 << 10
)

var safeLinuxUserRe = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,64}$`)

type UpdatePackageItem struct {
	Name    string `json:"name"`
	Current string `json:"current"`
	Target  string `json:"target"`
}

type HostUpdateStatus struct {
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	Group           string              `json:"group,omitempty"`
	Role            string              `json:"role,omitempty"`
	OS              string              `json:"os,omitempty"`
	Online          bool                `json:"online"`
	Manager         string              `json:"manager"`
	Permission      string              `json:"permission"` // "ready" | "needs_sudo" | "advisory_only" | "readonly" | "offline"
	RiskTier        string              `json:"riskTier"`   // "safe_1click" | "guarded_confirm" | "advisory" | "readonly"
	CanUpgrade      bool                `json:"canUpgrade"`
	RequiresConfirm bool                `json:"requiresConfirm"`
	UpgradableCount int                 `json:"upgradableCount"`
	Packages        []UpdatePackageItem `json:"packages"`
	SSHUser         string              `json:"sshUser"`
	SudoSetupSteps  []string            `json:"sudoSetupSteps"`
	AdvisoryNote    string              `json:"advisoryNote"`
	CheckedAt       int64               `json:"checkedAt"`
	Error           string              `json:"error"`
	LastUpgradeJob  *ManagedJob         `json:"lastUpgradeJob"`
}

type FleetUpdatesSummary struct {
	TotalHosts      int `json:"totalHosts"`
	OnlineHosts     int `json:"onlineHosts"`
	UpgradableHosts int `json:"upgradableHosts"`
	TotalPackages   int `json:"totalPackages"`
	ReadyHosts      int `json:"readyHosts"`
	NeedsSudoHosts  int `json:"needsSudoHosts"`
	GuardedHosts    int `json:"guardedHosts"`
	AdvisoryHosts   int `json:"advisoryHosts"`
	ReadonlyHosts   int `json:"readonlyHosts"`
	RunningJobs     int `json:"runningJobs"`
}

type FleetUpdatesResponse struct {
	OK          bool                `json:"ok"`
	GeneratedAt int64               `json:"generatedAt"`
	Cached      bool                `json:"cached"`
	Summary     FleetUpdatesSummary `json:"summary"`
	Hosts       []HostUpdateStatus  `json:"hosts"`
}

type UpgradeSkippedHost struct {
	Host   string `json:"host"`
	Reason string `json:"reason"`
}

type UpgradeTriggerResponse struct {
	OK      bool                 `json:"ok"`
	Jobs    []ManagedJob         `json:"jobs"`
	Skipped []UpgradeSkippedHost `json:"skipped"`
}

type spokeUpdatesInspectPayload struct {
	Host            string              `json:"host"`
	OS              string              `json:"os"`
	Kind            string              `json:"kind"`
	Manager         string              `json:"manager"`
	Permission      string              `json:"permission"`
	User            string              `json:"user"`
	UpgradableCount int                 `json:"upgradableCount"`
	Summary         string              `json:"summary"`
	Items           []UpdatePackageItem `json:"items"`
	Raw             string              `json:"raw"`
}

type spokeUpgradeResultPayload struct {
	Host       string `json:"host"`
	OS         string `json:"os"`
	Manager    string `json:"manager"`
	OK         bool   `json:"ok"`
	Summary    string `json:"summary"`
	Output     string `json:"output"`
	DurationMs int64  `json:"durationMs"`
}

type cachedHostUpdate struct {
	entry     HostUpdateStatus
	expiresAt time.Time
}

type updatesCacheStore struct {
	mu      sync.Mutex
	entries map[string]cachedHostUpdate
}

var globalUpdatesCache = &updatesCacheStore{
	entries: make(map[string]cachedHostUpdate),
}

// dispatchUpdatesAction is a package-level seam over ActionBus for deterministic tests.
var dispatchUpdatesAction = func(ctx context.Context, a *Agent, action string, args map[string]any, actor string) (json.RawMessage, error) {
	rec, err := a.actionBus().Dispatch(ctx, action, args, actor)
	if err != nil {
		return nil, err
	}
	return rec.Result, nil
}

func (c *updatesCacheStore) get(host string, now time.Time) (HostUpdateStatus, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item, ok := c.entries[strings.ToLower(strings.TrimSpace(host))]
	if !ok || now.After(item.expiresAt) {
		return HostUpdateStatus{}, false
	}
	cpEntry := item.entry
	cpEntry.Packages = append([]UpdatePackageItem{}, item.entry.Packages...)
	cpEntry.SudoSetupSteps = append([]string{}, item.entry.SudoSetupSteps...)
	return cpEntry, true
}

func (c *updatesCacheStore) set(host string, entry HostUpdateStatus, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cpEntry := entry
	cpEntry.Packages = append([]UpdatePackageItem{}, entry.Packages...)
	cpEntry.SudoSetupSteps = append([]string{}, entry.SudoSetupSteps...)
	cpEntry.LastUpgradeJob = nil
	c.entries[strings.ToLower(strings.TrimSpace(host))] = cachedHostUpdate{
		entry:     cpEntry,
		expiresAt: now.Add(updatesCacheTTL),
	}
}

func (c *updatesCacheStore) invalidateHost(host string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, strings.ToLower(strings.TrimSpace(host)))
}

func (c *updatesCacheStore) clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]cachedHostUpdate)
}

func (s *managedJobStore) finishWithCap(dataDir, id, status string, exitCode int, stdout, stderr, errMsg string, maxBytes int) {
	capText := func(v string) string {
		if maxBytes > 0 && len(v) > maxBytes {
			return v[:maxBytes] + fmt.Sprintf("\n...[truncated at %dKB]", maxBytes>>10)
		}
		return v
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.cancels, id)
	now := time.Now().UnixMilli()
	for i := range s.jobs {
		if s.jobs[i].ID != id {
			continue
		}
		if s.jobs[i].Status == "cancelled" {
			status = "cancelled"
		}
		s.jobs[i].Status = status
		s.jobs[i].ExitCode = exitCode
		s.jobs[i].Stdout = capText(stdout)
		s.jobs[i].Stderr = capText(stderr)
		s.jobs[i].Error = strings.TrimSpace(errMsg)
		s.jobs[i].FinishedAt = now
		s.jobs[i].DurationMs = max(int64(0), now-s.jobs[i].StartedAt)
		break
	}
	s.persistLocked(dataDir)
}

func (s *managedJobStore) hasRunningUpgrade(dataDir, host string) bool {
	wantLabel := "upgrade:" + strings.ToLower(strings.TrimSpace(host))
	for _, j := range s.list(dataDir) {
		if j.Status == "running" && strings.EqualFold(j.Label, wantLabel) {
			return true
		}
	}
	return false
}

func isNASProfileNode(site *config.SiteConfig, id string) bool {
	if site == nil || site.ControlPlane == nil {
		return false
	}
	return slices.ContainsFunc(site.ControlPlane.NASProfiles, func(p string) bool {
		return strings.EqualFold(strings.TrimSpace(p), id)
	})
}

func isUpdateExcludedNode(site *config.SiteConfig, fn config.FleetNodeConfig, osName string, isLocalGw bool) bool {
	id := strings.ToLower(strings.TrimSpace(fn.ID))
	if id == "" || isSiteHostBlocked(site, id) || isTopologyExcludedFleetNode(fn) {
		return true
	}
	for _, t := range []string{"modem", "switch", "phone", "mobile", "iot", "camera", "printer"} {
		if nodeHasTag(fn.Tags, t) {
			return true
		}
	}
	if nodeHasTag(fn.Tags, "ap") && !isLocalGw && strings.TrimSpace(fn.SSHAlias) == "" && fn.Port != 22 && osName == "" {
		return true
	}
	isNAS := nodeHasTag(fn.Tags, "nas") || strings.Contains(strings.ToLower(fn.Role), "nas") || isNASProfileNode(site, id)
	if !isLocalGw && !isNAS && osName == "" && strings.TrimSpace(fn.SSHAlias) == "" && fn.Port != 22 && !fn.Sweep && fn.CrossDeskID == "" {
		return true
	}
	return false
}

func classifyUpdateRiskTier(site *config.SiteConfig, fn config.FleetNodeConfig, osName string, isLocalGw bool) (riskTier, advisoryNote string) {
	id := strings.ToLower(strings.TrimSpace(fn.ID))
	lowMeta := strings.ToLower(strings.TrimSpace(fn.Role + " " + fn.Name))
	isFnos := isNASProfileNode(site, id) || nodeHasTag(fn.Tags, "fnos") || nodeHasTag(fn.Tags, "advisory") || strings.Contains(lowMeta, "fnos")
	isNAS := nodeHasTag(fn.Tags, "nas") || strings.Contains(lowMeta, "nas")
	isReadonly := nodeHasTag(fn.Tags, "readonly") || nodeHasTag(fn.Tags, "zspace") ||
		strings.Contains(lowMeta, "zspace") || strings.Contains(strings.ToLower(fn.SSHAlias), "readonly") ||
		(isNAS && !isFnos && strings.TrimSpace(fn.SSHAlias) == "" && fn.Port != 22)
	if isReadonly {
		return "readonly", "Closed appliance without SSH package management; update via vendor app."
	}
	if isFnos {
		return "advisory", "Appliance OS managed via vendor Web UI; CLI apt upgrade is disabled to protect system packages."
	}
	if osName == "openwrt" || isLocalGw || nodeHasTag(fn.Tags, "router") || nodeHasTag(fn.Tags, "ap") {
		return "guarded_confirm", "Router or AP package upgrades may briefly interrupt network connectivity; confirmation required."
	}
	return "safe_1click", ""
}

func buildSudoSetupSteps(manager, user string) []string {
	u := strings.TrimSpace(user)
	if !safeLinuxUserRe.MatchString(u) {
		u = "$USER"
	}
	var rule, verify string
	switch strings.ToLower(strings.TrimSpace(manager)) {
	case "apt":
		rule = fmt.Sprintf("%s ALL=(root) NOPASSWD: /usr/bin/apt-get --version, /usr/bin/apt-get update, /usr/bin/apt-get -y upgrade", u)
		verify = "sudo -n /usr/bin/apt-get --version"
	case "pacman":
		rule = fmt.Sprintf("%s ALL=(root) NOPASSWD: /usr/bin/pacman -V, /usr/bin/pacman -Syu --noconfirm", u)
		verify = "sudo -n /usr/bin/pacman -V"
	case "dnf":
		rule = fmt.Sprintf("%s ALL=(root) NOPASSWD: /usr/bin/dnf --version, /usr/bin/dnf -y upgrade", u)
		verify = "sudo -n /usr/bin/dnf --version"
	default:
		return []string{}
	}
	return []string{
		fmt.Sprintf("printf '%%s\\n' '%s' | sudo tee /etc/sudoers.d/homelab-updates >/dev/null", rule),
		"sudo chmod 440 /etc/sudoers.d/homelab-updates && sudo visudo -cf /etc/sudoers.d/homelab-updates",
		verify,
	}
}

type updateManagedTarget struct {
	fn           config.FleetNodeConfig
	id           string
	name         string
	osName       string
	online       bool
	isLocalGw    bool
	riskTier     string
	advisoryNote string
}

func collectManagedUpdateTargets(a *Agent) []updateManagedTarget {
	site := a.siteConfig()
	fleetMap, hostMap, opsMap := snapshotTerminalMaps(a)
	rawOnlineMap := snapshotRawFleetOnline(a)
	if site == nil {
		return nil
	}
	targets := make([]updateManagedTarget, 0, len(site.FleetNodes))
	for _, fn := range site.FleetNodes {
		id := strings.ToLower(strings.TrimSpace(fn.ID))
		if id == "" {
			continue
		}
		localGw := isLocalGatewayNode(site, fn)
		hd := hostMap[id]
		osName := normalizeTerminalOS(fn.OS, hd.OS)
		if isUpdateExcludedNode(site, fn, osName, localGw) {
			continue
		}
		ft, hasFleet := fleetMap[id]
		rawOnline, hasRawFleet := rawOnlineMap[id]
		op, hasOp := opsMap[id]
		online := localGw
		if !online {
			if hasRawFleet {
				online = rawOnline
			} else {
				online = (hasFleet && ft.Online) || (hasOp && op.SSHOk)
			}
		}
		if !localGw && strings.EqualFold(strings.TrimSpace(fn.PowerMode), "on-demand") && strings.TrimSpace(fn.SSHAlias) == "" && !fn.Sweep && fn.Port != 22 {
			continue
		}
		name := strings.TrimSpace(fn.Name)
		if name == "" {
			name = id
		}
		riskTier, note := classifyUpdateRiskTier(site, fn, osName, localGw)
		targets = append(targets, updateManagedTarget{
			fn: fn, id: id, name: name, osName: osName, online: online,
			isLocalGw: localGw, riskTier: riskTier, advisoryNote: note,
		})
	}
	return targets
}

func inspectSingleHostUpdates(ctx context.Context, a *Agent, t updateManagedTarget) HostUpdateStatus {
	nowMs := time.Now().UnixMilli()
	st := HostUpdateStatus{
		ID:              t.id,
		Name:            t.name,
		Group:           strings.TrimSpace(t.fn.Group),
		Role:            strings.TrimSpace(t.fn.Role),
		OS:              t.osName,
		Online:          t.online,
		Manager:         "none",
		RiskTier:        t.riskTier,
		RequiresConfirm: t.riskTier == "guarded_confirm",
		Packages:        []UpdatePackageItem{},
		SudoSetupSteps:  []string{},
		AdvisoryNote:    t.advisoryNote,
		CheckedAt:       nowMs,
	}
	if t.riskTier == "readonly" {
		st.Permission = "readonly"
		return st
	}
	if !t.online {
		st.Permission = "offline"
		return st
	}
	if t.riskTier == "advisory" && strings.TrimSpace(t.fn.SSHAlias) == "" && t.fn.Port != 22 {
		st.Permission = "advisory_only"
		return st
	}
	iCtx, cancel := context.WithTimeout(ctx, updatesInspectTimeout)
	defer cancel()
	raw, err := dispatchUpdatesAction(iCtx, a, "machine.os_inspect", map[string]any{"host": t.id, "kind": "updates"}, "hub-updates")
	if err != nil {
		if t.riskTier == "advisory" {
			st.Permission = "advisory_only"
		} else {
			st.Permission = "offline"
		}
		st.Error = err.Error()
		return st
	}
	var payload spokeUpdatesInspectPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		st.Permission = "offline"
		st.Error = "invalid inspect response: " + err.Error()
		return st
	}
	if osVal := strings.ToLower(strings.TrimSpace(payload.OS)); osVal != "" {
		st.OS = osVal
	}
	if mgr := strings.ToLower(strings.TrimSpace(payload.Manager)); mgr != "" {
		st.Manager = mgr
	}
	st.SSHUser = strings.TrimSpace(payload.User)
	if len(payload.Items) > 0 {
		st.Packages = payload.Items
	}
	st.UpgradableCount = payload.UpgradableCount
	if st.UpgradableCount == 0 && len(st.Packages) > 0 {
		st.UpgradableCount = len(st.Packages)
	}
	if t.riskTier == "advisory" {
		st.Permission = "advisory_only"
		st.CanUpgrade = false
		return st
	}
	if strings.EqualFold(strings.TrimSpace(payload.Permission), "needs_sudo") {
		st.Permission = "needs_sudo"
		st.CanUpgrade = false
		st.SudoSetupSteps = buildSudoSetupSteps(st.Manager, st.SSHUser)
		return st
	}
	st.Permission = "ready"
	st.CanUpgrade = st.Manager != "none"
	return st
}

func attachUpdateJobsAndSummary(a *Agent, hosts []HostUpdateStatus) FleetUpdatesSummary {
	jobs := globalJobStore.list(a.life.cfg.DataDir)
	latestByHost := make(map[string]ManagedJob)
	runningJobs := 0
	for _, j := range jobs {
		if !strings.HasPrefix(strings.ToLower(j.Label), "upgrade:") {
			continue
		}
		if j.Status == "running" {
			runningJobs++
		}
		hk := strings.ToLower(strings.TrimSpace(j.Host))
		if _, exists := latestByHost[hk]; !exists {
			latestByHost[hk] = j
		}
	}
	summary := FleetUpdatesSummary{RunningJobs: runningJobs}
	for i := range hosts {
		h := &hosts[i]
		if j, ok := latestByHost[h.ID]; ok {
			cpJob := j
			h.LastUpgradeJob = &cpJob
		}
		summary.TotalHosts++
		if h.Online {
			summary.OnlineHosts++
		}
		if h.UpgradableCount > 0 {
			summary.UpgradableHosts++
			summary.TotalPackages += h.UpgradableCount
		}
		switch {
		case h.RiskTier == "readonly":
			summary.ReadonlyHosts++
		case h.RiskTier == "advisory":
			summary.AdvisoryHosts++
		case h.RiskTier == "guarded_confirm":
			summary.GuardedHosts++
		case h.Online && h.Permission == "needs_sudo":
			summary.NeedsSudoHosts++
		case h.Online && h.Permission == "ready":
			summary.ReadyHosts++
		}
	}
	return summary
}

func sortUpdateHosts(hosts []HostUpdateStatus) {
	tierOrder := map[string]int{"safe_1click": 0, "guarded_confirm": 1, "advisory": 2, "readonly": 3}
	sort.Slice(hosts, func(i, j int) bool {
		if (hosts[i].UpgradableCount > 0) != (hosts[j].UpgradableCount > 0) {
			return hosts[i].UpgradableCount > 0
		}
		if hosts[i].UpgradableCount != hosts[j].UpgradableCount {
			return hosts[i].UpgradableCount > hosts[j].UpgradableCount
		}
		if hosts[i].Online != hosts[j].Online {
			return hosts[i].Online
		}
		if tierOrder[hosts[i].RiskTier] != tierOrder[hosts[j].RiskTier] {
			return tierOrder[hosts[i].RiskTier] < tierOrder[hosts[j].RiskTier]
		}
		return hosts[i].ID < hosts[j].ID
	})
}

func buildFleetUpdatesPayload(ctx context.Context, a *Agent, refresh bool) FleetUpdatesResponse {
	targets := collectManagedUpdateTargets(a)
	now := time.Now()
	results := make([]HostUpdateStatus, len(targets))
	allCached := !refresh && len(targets) > 0

	var toProbe []int
	for i, t := range targets {
		if !refresh {
			if cached, ok := globalUpdatesCache.get(t.id, now); ok && cached.Online == t.online && cached.RiskTier == t.riskTier {
				results[i] = cached
				continue
			}
		}
		allCached = false
		toProbe = append(toProbe, i)
	}
	if len(toProbe) > 0 {
		sem := make(chan struct{}, updatesSweepMaxConc)
		var wg sync.WaitGroup
		for _, idx := range toProbe {
			wg.Add(1)
			go func(pos int, target updateManagedTarget) {
				defer recoverTask("updates.sweep")
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				st := inspectSingleHostUpdates(ctx, a, target)
				results[pos] = st
				globalUpdatesCache.set(target.id, st, time.Now())
			}(idx, targets[idx])
		}
		wg.Wait()
	}

	summary := attachUpdateJobsAndSummary(a, results)
	sortUpdateHosts(results)
	return FleetUpdatesResponse{
		OK:          true,
		GeneratedAt: time.Now().UnixMilli(),
		Cached:      allCached,
		Summary:     summary,
		Hosts:       results,
	}
}

func (h servicesRoutes) handleV2Updates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	q := r.URL.Query()
	refresh := q.Get("refresh") == "1" || strings.EqualFold(q.Get("refresh"), "true")
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, buildFleetUpdatesPayload(r.Context(), h.a, refresh))
}

func runUpgradeJobWorker(a *Agent, dataDir string, job ManagedJob, confirm bool, jobCtx context.Context, cancel context.CancelFunc) {
	defer recoverTask("updates.upgrade")
	defer cancel()
	defer globalUpdatesCache.invalidateHost(job.Host)

	args := map[string]any{"host": job.Host}
	if confirm {
		args["confirm"] = true
	}
	raw, err := dispatchUpdatesAction(jobCtx, a, "machine.upgrade", args, job.Actor)
	if err != nil {
		status := "error"
		if errors.Is(jobCtx.Err(), context.Canceled) {
			status = "cancelled"
		}
		globalJobStore.finishWithCap(dataDir, job.ID, status, -1, "", "", err.Error(), updatesMaxOutBytes)
		return
	}
	var out spokeUpgradeResultPayload
	if len(raw) > 0 {
		if uErr := json.Unmarshal(raw, &out); uErr != nil {
			globalJobStore.finishWithCap(dataDir, job.ID, "ok", 0, string(raw), "", "", updatesMaxOutBytes)
			return
		}
	}
	status, exitCode, errMsg := "ok", 0, ""
	if !out.OK {
		status, exitCode = "error", 1
		errMsg = firstNonEmptyStr(out.Summary, "upgrade command failed")
	}
	stdout := out.Output
	if strings.TrimSpace(stdout) == "" {
		stdout = out.Summary
	}
	globalJobStore.finishWithCap(dataDir, job.ID, status, exitCode, stdout, "", errMsg, updatesMaxOutBytes)
}

func launchUpgradeJob(a *Agent, target updateManagedTarget, confirm bool, actorLabel string) ManagedJob {
	cmd := "machine.upgrade " + target.id
	if confirm {
		cmd += " --confirm"
	}
	job := ManagedJob{
		ID:        newManagedJobID(),
		Host:      target.id,
		HostName:  target.name,
		Label:     "upgrade:" + target.id,
		Cmd:       cmd,
		Actor:     actorLabel,
		Status:    "running",
		StartedAt: time.Now().UnixMilli(),
	}
	jobCtx, cancel := context.WithTimeout(a.agentBaseContext(), updatesUpgradeTimeout)
	dataDir := a.life.cfg.DataDir
	globalJobStore.addRunning(dataDir, job, cancel)
	go runUpgradeJobWorker(a, dataDir, job, confirm, jobCtx, cancel)
	return job
}

func upgradeSkipReason(h HostUpdateStatus) string {
	switch {
	case !h.Online:
		return "offline"
	case h.RiskTier == "readonly":
		return "readonly"
	case h.RiskTier == "advisory":
		return "advisory_only"
	case h.RiskTier == "guarded_confirm":
		return "requires_confirm"
	case h.Permission == "needs_sudo":
		return "needs_sudo"
	case h.Error != "":
		return h.Error
	case h.UpgradableCount <= 0:
		return "up_to_date"
	default:
		return "not_ready"
	}
}

func triggerFleetUpgrade(ctx context.Context, a *Agent, req mcp.MachineUpgradeRequest, actorLabel string) (UpgradeTriggerResponse, int, string, error) {
	site := a.siteConfig()
	if req.AllReady {
		resp := buildFleetUpdatesPayload(ctx, a, false)
		targetByID := make(map[string]updateManagedTarget)
		for _, t := range collectManagedUpdateTargets(a) {
			targetByID[t.id] = t
		}
		jobs := []ManagedJob{}
		skipped := []UpgradeSkippedHost{}
		for _, h := range resp.Hosts {
			if !(h.Online && h.Permission == "ready" && h.RiskTier == "safe_1click" && h.UpgradableCount > 0) {
				skipped = append(skipped, UpgradeSkippedHost{Host: h.ID, Reason: upgradeSkipReason(h)})
				continue
			}
			if globalJobStore.hasRunningUpgrade(a.life.cfg.DataDir, h.ID) {
				skipped = append(skipped, UpgradeSkippedHost{Host: h.ID, Reason: "upgrade already running"})
				continue
			}
			t, ok := targetByID[h.ID]
			if !ok {
				skipped = append(skipped, UpgradeSkippedHost{Host: h.ID, Reason: "unknown target"})
				continue
			}
			jobs = append(jobs, launchUpgradeJob(a, t, false, actorLabel))
		}
		a.recordAudit("controlplane", "info", "fleet batch upgrade triggered", map[string]string{
			"actor": actorLabel, "started": strconv.Itoa(len(jobs)), "skipped": strconv.Itoa(len(skipped)),
		})
		return UpgradeTriggerResponse{OK: true, Jobs: jobs, Skipped: skipped}, http.StatusOK, "", nil
	}

	host := strings.ToLower(strings.TrimSpace(req.Host))
	if host == "" {
		return UpgradeTriggerResponse{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("host or allReady is required")
	}
	if isSiteHostBlocked(site, host) {
		a.recordAudit("controlplane", "warn", "upgrade blocked by isolation policy", map[string]string{"host": host, "actor": actorLabel})
		return UpgradeTriggerResponse{}, http.StatusForbidden, httpx.CodeForbidden, errors.New("host is blocked by Homelab isolation policy")
	}
	var target *updateManagedTarget
	for _, t := range collectManagedUpdateTargets(a) {
		if t.id == host {
			cpT := t
			target = &cpT
			break
		}
	}
	if target == nil {
		return UpgradeTriggerResponse{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("unknown or unmanaged update host")
	}
	if target.riskTier == "readonly" {
		a.recordAudit("controlplane", "warn", "upgrade rejected for readonly host", map[string]string{"host": host, "actor": actorLabel})
		return UpgradeTriggerResponse{}, http.StatusForbidden, httpx.CodeForbidden, errors.New("host is readonly and does not support remote upgrades")
	}
	if target.riskTier == "advisory" {
		a.recordAudit("controlplane", "warn", "upgrade rejected for advisory host", map[string]string{"host": host, "actor": actorLabel})
		return UpgradeTriggerResponse{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("host is advisory-only; upgrade via vendor Web UI")
	}
	if !target.online {
		a.recordAudit("controlplane", "warn", "upgrade rejected for offline host", map[string]string{"host": host, "actor": actorLabel})
		return UpgradeTriggerResponse{}, http.StatusConflict, httpx.CodeConflict, errors.New("host is offline")
	}
	if target.riskTier == "guarded_confirm" && !req.Confirm {
		a.recordAudit("controlplane", "warn", "upgrade rejected missing confirm", map[string]string{"host": host, "actor": actorLabel})
		return UpgradeTriggerResponse{}, http.StatusBadRequest, httpx.CodeBadRequest, errors.New("confirm=true is required for guarded router or AP upgrades")
	}
	status, cached := globalUpdatesCache.get(host, time.Now())
	if !cached {
		status = inspectSingleHostUpdates(ctx, a, *target)
		if status.Error == "" {
			globalUpdatesCache.set(host, status, time.Now())
		}
	}
	if status.Permission == "needs_sudo" {
		a.recordAudit("controlplane", "warn", "upgrade rejected needs_sudo", map[string]string{"host": host, "actor": actorLabel})
		return UpgradeTriggerResponse{}, http.StatusConflict, httpx.CodeConflict, errors.New("host requires scoped sudoers authorization before upgrade")
	}
	if globalJobStore.hasRunningUpgrade(a.life.cfg.DataDir, host) {
		return UpgradeTriggerResponse{}, http.StatusConflict, httpx.CodeConflict, errors.New("upgrade job already running for host")
	}
	job := launchUpgradeJob(a, *target, req.Confirm, actorLabel)
	a.recordAudit("controlplane", "info", "machine upgrade job started", map[string]string{
		"jobId": job.ID, "host": host, "actor": actorLabel, "confirm": strconv.FormatBool(req.Confirm),
	})
	return UpgradeTriggerResponse{OK: true, Jobs: []ManagedJob{job}, Skipped: []UpgradeSkippedHost{}}, http.StatusOK, "", nil
}

func (h servicesRoutes) handleV2UpdatesUpgrade(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeAPIError(w, http.StatusMethodNotAllowed, httpx.CodeMethodNotAllowed, "method not allowed")
		return
	}
	actor := actorFromRequest(r)
	if !actor.IsAdmin && !requestHasScope(r, auth.ScopeOps) {
		writeAPIError(w, http.StatusForbidden, httpx.CodeForbidden, "ops scope required")
		return
	}
	var req mcp.MachineUpgradeRequest
	if err := decodeJSONBody(w, r, &req, 8<<10); err != nil {
		writeAPIError(w, http.StatusBadRequest, httpx.CodeBadRequest, "invalid upgrade request JSON")
		return
	}
	res, status, code, err := triggerFleetUpgrade(r.Context(), h.a, req, actor.Label)
	if err != nil {
		writeAPIError(w, status, code, err.Error())
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, res)
}

// Keep unused-import guard clean if cp errors are referenced in future.
var _ = cp.ErrNoOnlineSpoke
