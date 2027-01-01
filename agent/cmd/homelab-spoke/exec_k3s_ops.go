package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"homelab-agent/internal/model"
)

var multiSpaceRe = regexp.MustCompile(`\s{2,}`)

func findKubectl() string {
	if p, err := exec.LookPath("kubectl"); err == nil {
		return p
	}
	if _, err := os.Stat("/opt/homebrew/bin/kubectl"); err == nil {
		return "/opt/homebrew/bin/kubectl"
	}
	return ""
}

func runCmd(ctx context.Context, bin string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 360 {
			msg = msg[:360]
		}
		if msg == "" {
			msg = err.Error()
		}
		return out, errors.New(msg)
	}
	return out, nil
}

func parseDevURLs(ctx context.Context) []model.SpokeDevURL {
	bin := findHomeTool("bin/homelab-dev")
	if bin == "" {
		return nil
	}
	raw, err := runCmd(ctx, bin, "urls")
	if err != nil {
		return nil
	}
	var out []model.SpokeDevURL
	for _, line := range strings.Split(string(raw), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "=") || strings.HasPrefix(s, "#") || !strings.Contains(s, ":") {
			continue
		}
		parts := multiSpaceRe.Split(s, 2)
		if len(parts) == 2 {
			out = append(out, model.SpokeDevURL{Name: strings.TrimSpace(parts[0]), URL: strings.TrimSpace(parts[1])})
		}
	}
	if len(out) > 30 {
		out = out[:30]
	}
	return out
}

func collectK3sOverview(ctx context.Context) *model.SpokeK3sSnapshot {
	kb := findKubectl()
	if kb == "" {
		return nil
	}
	nodesRaw, err := runCmd(ctx, kb, "get", "nodes", "-o", "json")
	if err != nil {
		return &model.SpokeK3sSnapshot{Online: false, Error: err.Error()}
	}
	podsRaw, err := runCmd(ctx, kb, "get", "pods", "-A", "-o", "json")
	if err != nil {
		return &model.SpokeK3sSnapshot{Online: false, Error: err.Error()}
	}
	var nDoc, pDoc struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(nodesRaw, &nDoc); err != nil {
		return &model.SpokeK3sSnapshot{Online: false, Error: "invalid nodes json: " + err.Error()}
	}
	if err := json.Unmarshal(podsRaw, &pDoc); err != nil {
		return &model.SpokeK3sSnapshot{Online: false, Error: "invalid pods json: " + err.Error()}
	}

	snap := &model.SpokeK3sSnapshot{Online: true, DevURLs: parseDevURLs(ctx)}
	for _, it := range nDoc.Items {
		meta, _ := it["metadata"].(map[string]any)
		st, _ := it["status"].(map[string]any)
		ready := false
		if conds, ok := st["conditions"].([]any); ok {
			for _, ci := range conds {
				if cm, ok := ci.(map[string]any); ok && strField(cm, "type") == "Ready" && strField(cm, "status") == "True" {
					ready = true
				}
			}
		}
		if ready {
			snap.ReadyNodes++
		}
		var ip string
		if addrs, ok := st["addresses"].([]any); ok {
			for _, ai := range addrs {
				if am, ok := ai.(map[string]any); ok && strField(am, "type") == "InternalIP" {
					ip = strField(am, "address")
				}
			}
		}
		var roles []string
		if labels, ok := meta["labels"].(map[string]any); ok {
			for k := range labels {
				if r, ok := strings.CutPrefix(k, "node-role.kubernetes.io/"); ok {
					roles = append(roles, r)
				}
			}
		}
		sort.Strings(roles)
		info, _ := st["nodeInfo"].(map[string]any)
		snap.Nodes = append(snap.Nodes, model.SpokeK3sNode{
			Name: strField(meta, "name"), Ready: ready, Roles: roles, IP: ip,
			Version: strField(info, "kubeletVersion"), OS: strField(info, "osImage"),
		})
	}
	snap.NodeCount = len(snap.Nodes)

	nsMap := make(map[string]*model.SpokeK3sNamespace)
	for _, it := range pDoc.Items {
		snap.TotalPods++
		meta, _ := it["metadata"].(map[string]any)
		st, _ := it["status"].(map[string]any)
		spec, _ := it["spec"].(map[string]any)
		ns := firstNonEmpty(strField(meta, "namespace"), "default")
		phase := firstNonEmpty(strField(st, "phase"), "Unknown")
		b := nsMap[ns]
		if b == nil {
			b = &model.SpokeK3sNamespace{Name: ns}
			nsMap[ns] = b
		}
		b.Total++
		reason, restarts := phase, 0
		if csList, ok := st["containerStatuses"].([]any); ok {
			for _, ci := range csList {
				cm, ok := ci.(map[string]any)
				if !ok {
					continue
				}
				restarts += int(numField(cm, "restartCount"))
				state, _ := cm["state"].(map[string]any)
				if w, ok := state["waiting"].(map[string]any); ok && strField(w, "reason") != "" {
					reason = strField(w, "reason")
				} else if t, ok := state["terminated"].(map[string]any); ok && strField(t, "reason") != "" && int(numField(t, "exitCode")) != 0 {
					reason = strField(t, "reason")
				}
			}
		}
		switch phase {
		case "Running":
			b.Running++
			snap.RunningPods++
		case "Succeeded":
			b.Succeeded++
		default:
			b.Unhealthy++
			snap.UnhealthyCount++
			if len(snap.UnhealthyPods) < 40 {
				snap.UnhealthyPods = append(snap.UnhealthyPods, model.SpokeK3sPod{
					Namespace: ns, Name: strField(meta, "name"), Phase: phase,
					Reason: reason, Restarts: restarts, Node: strField(spec, "nodeName"),
				})
			}
		}
	}
	nsNames := make([]string, 0, len(nsMap))
	for k := range nsMap {
		nsNames = append(nsNames, k)
	}
	sort.Strings(nsNames)
	for _, k := range nsNames {
		snap.Namespaces = append(snap.Namespaces, *nsMap[k])
	}
	snap.Longhorn = collectLonghornVolumes(ctx, kb)
	snap.Velero = collectVeleroStatus(ctx, kb)
	snap.Workloads = collectK3sWorkloads(ctx, kb, "")
	return snap
}

func collectThermal(ctx context.Context, fallbackHost string) []model.SpokeThermalHost {
	bin := findHomeTool(".local/bin/fleet-thermal")
	if bin == "" {
		return nil
	}
	raw, err := runCmd(ctx, bin, "fleet-status", "--json")
	if err != nil {
		targetHost := spokePolicy.thermalDefault(fallbackHost)
		if targetHost == "" {
			return nil
		}
		raw, err = runCmd(ctx, bin, "status", "--host", targetHost, "--json")
		if err != nil {
			return nil
		}
	}
	var items []map[string]any
	if json.Unmarshal(raw, &items) != nil {
		var wrap map[string]any
		if json.Unmarshal(raw, &wrap) == nil {
			for _, k := range []string{"hosts", "results"} {
				if l, ok := wrap[k].([]any); ok {
					for _, x := range l {
						if m, ok := x.(map[string]any); ok {
							items = append(items, m)
						}
					}
					break
				}
			}
			if len(items) == 0 && wrap["telemetry"] != nil {
				items = append(items, wrap)
			}
		}
	}
	var out []model.SpokeThermalHost
	for _, it := range items {
		tel, _ := it["telemetry"].(map[string]any)
		if tel == nil {
			tel = it
		}
		host := strings.ToLower(firstNonEmpty(strField(tel, "host_id"), strField(tel, "host"), strField(it, "host")))
		if host == "" || spokePolicy.isBlocked(host) {
			continue
		}
		temps, _ := tel["temperatures"].(map[string]any)
		h := model.SpokeThermalHost{
			Host: host, Driver: strField(tel, "driver"), Quality: strField(tel, "sensor_quality"), HardGuard: "clear",
		}
		if v := numField(temps, "cpu_max"); v > 0 {
			h.CPUMaxC = ptrF(round1(v))
		}
		if v := numField(temps, "cpu_avg"); v > 0 {
			h.CPUAvgC = ptrF(round1(v))
		}
		if v := numField(temps, "gpu_max"); v > 0 {
			h.GPUMaxC = ptrF(round1(v))
		}
		if v := numField(temps, "board_max"); v > 0 {
			h.BoardMaxC = ptrF(round1(v))
		}
		if v := numField(temps, "battery_max"); v > 0 {
			h.BatteryMaxC = ptrF(round1(v))
		}
		if v := numField(temps, "airflow_left"); v > 0 {
			h.AirflowC = ptrF(round1(v))
		}
		if v := numField(temps, "storage_max"); v > 0 {
			h.StorageMaxC = ptrF(round1(v))
		}
		if fans, ok := tel["fans"].([]any); ok {
			for _, fi := range fans {
				if fm, ok := fi.(map[string]any); ok && numField(fm, "rpm") > 0 {
					rpm := int(numField(fm, "rpm"))
					if h.FanRPM == nil {
						h.FanRPM = &rpm
					} else if h.Fan2RPM == nil {
						h.Fan2RPM = &rpm
						break
					}
				}
			}
		}
		if bat, ok := tel["battery"].(map[string]any); ok {
			for _, k := range []string{"percent", "level", "charge_pct"} {
				if v := numField(bat, k); v > 0 {
					bp := int(v)
					h.BatteryPct = &bp
					break
				}
			}
		}
		if pol, ok := it["policy"].(map[string]any); ok {
			h.Policy = firstNonEmpty(strField(pol, "thermal_profile"), strField(pol, "thermal_mode"), strField(pol, "thermal"))
		}
		if g, ok := it["guard"].(map[string]any); ok {
			trig, _ := g["hard_guard_triggered"].(bool)
			if !trig {
				trig, _ = g["triggered"].(bool)
			}
			if trig {
				h.HardGuard = "triggered"
			} else if st := strField(g, "status"); st != "" {
				h.HardGuard = st
			}
			if rs, ok := g["guard_reasons"].([]any); ok {
				for _, r := range rs {
					if s, ok := r.(string); ok && strings.TrimSpace(s) != "" {
						h.GuardReasons = append(h.GuardReasons, strings.TrimSpace(s))
					}
				}
			}
		}
		out = append(out, h)
	}
	return out
}

func collectOps(ctx context.Context) []model.SpokeOpsHost {
	bin := findHomeTool("bin/homelab-status")
	if bin == "" {
		return nil
	}
	raw, err := runCmd(ctx, bin, "--json")
	if err != nil {
		return nil
	}
	var doc struct {
		Hosts []struct {
			Name      string `json:"name"`
			SSH       string `json:"ssh"`
			CrossDesk string `json:"crossdesk"`
			Ego       string `json:"ego"`
		} `json:"hosts"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return nil
	}
	var out []model.SpokeOpsHost
	for _, h := range doc.Hosts {
		name := strings.ToLower(strings.TrimSpace(h.Name))
		if name == "" || spokePolicy.isBlocked(name) {
			continue
		}
		item := model.SpokeOpsHost{
			Host:        name,
			SSHOk:       h.SSH == "local" || strings.HasPrefix(h.SSH, "OK"),
			CrossDeskOk: strings.HasPrefix(h.CrossDesk, "UP"),
			Detail:      strings.Trim(strings.Join([]string{h.SSH, h.CrossDesk, h.Ego}, " · "), " ·-"),
		}
		if h.Ego != "" && h.Ego != "-" && !strings.HasPrefix(strings.ToUpper(h.Ego), "N/A") {
			ok := strings.Contains(h.Ego, "RUN") || strings.Contains(h.Ego, "OK") || strings.Contains(h.Ego, "CLI")
			item.EgoOk = &ok
			locked := strings.Contains(strings.ToUpper(h.Ego), "LOCK")
			item.Locked = &locked
		}
		out = append(out, item)
	}
	return out
}

func (c spokeConfig) executeAction(ctx context.Context, action string, args map[string]any) (any, error) {
	switch {
	case action == "nas.spindown":
		return c.execNASSpindown(ctx, args)
	case strings.HasPrefix(action, "nas."):
		return c.execNASAction(ctx, action, args)
	case strings.HasPrefix(action, "compute."):
		return c.execComputeAction(ctx, action, args)
	case strings.HasPrefix(action, "thermal."):
		return c.execThermalAction(ctx, action, args)
	case action == "cooler.control":
		return c.execCoolerControl(ctx, args)
	case action == "display.control":
		return c.execDisplayControl(ctx, args)
	case strings.HasPrefix(action, "pipeline."):
		return c.execPipelineAction(ctx, action, args)
	case strings.HasPrefix(action, "mobile."):
		return c.execMobileAction(ctx, action, args)
	case strings.HasPrefix(action, "silicon."):
		return c.execSiliconAction(ctx, action, args)
	case strings.HasPrefix(action, "ops."):
		return c.execOpsAction(ctx, action, args)
	case action == "machine.services":
		return c.execMachineServices(ctx, args)
	case action == "machine.service_logs":
		return c.execMachineServiceLogs(ctx, args)
	case action == "machine.service_control":
		return c.execMachineServiceControl(ctx, args)
	case action == "machine.os_inspect":
		return c.execMachineOSInspect(ctx, args)
	case action == "machine.power":
		return c.execMachinePower(ctx, args)
	case action == "machine.upgrade":
		return c.execMachineUpgrade(ctx, args)
	case action == "machine.memory_inspect":
		return c.execMachineMemoryInspect(ctx, args)
	case action == "machine.storage_inspect":
		return c.execMachineStorageInspect(ctx, args)
	case action == "machine.ollama_unload":
		return c.execMachineOllamaUnload(ctx, args)
	case action == "machine.cache_clean":
		return c.execMachineCacheClean(ctx, args)
	case action == "machine.process_kill":
		return c.execMachineProcessKill(ctx, args)
	case action == "router.overview":
		return c.execRouterOverview(ctx, args)
	case action == "router.service_restart":
		return c.execRouterServiceRestart(ctx, args)
	case action == "terminal.exec":
		return c.execTerminalExec(ctx, args)
	case action == "desktop.launch":
		return c.execDesktopLaunch(ctx, args)
	case action == "desktop.screenshot":
		return c.execDesktopScreenshot(ctx, args)
	case action == "knowledge.status":
		return c.collectKnowledge(ctx), nil
	case action == "knowledge.vector_run":
		return c.execKnowledgeVectorRun(ctx, args)
	case strings.HasPrefix(action, "memfw."):
		return c.execMemfwAction(ctx, action, args)
	default:
		return nil, fmt.Errorf("unsupported action: %s", action)
	}
}

func (c spokeConfig) execNASAction(ctx context.Context, action string, args map[string]any) (any, error) {
	profile := strField(args, "profile")
	profiles := c.effectiveNASProfiles()
	switch action {
	case "nas.status":
		return collectSingleNAS(ctx, profile, profiles, c.NASProbes), nil
	case "nas.storage":
		if disk := strField(args, "disk"); disk != "" {
			sub := "health"
			if sm, _ := args["smart"].(bool); sm {
				sub = "smart"
			}
			raw, err := runFnosJSON(ctx, profile, profiles, "storage", sub, disk)
			if err != nil {
				return nil, err
			}
			return map[string]any{"profile": profile, "disk": disk, "data": jsonOrRaw(raw)}, nil
		}
		raw, err := runFnosJSON(ctx, profile, profiles, "storage", "overview")
		if err != nil {
			return nil, err
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("invalid storage overview json: %w", err)
		}
		arrs, disks := parseFnosStorageRaw(doc)
		return map[string]any{"profile": profile, "arrays": arrs, "disks": disks}, nil
	case "nas.docker_ls":
		return execFnosDockerLs(ctx, profile, profiles)
	case "nas.docker_action":
		act := strings.ToLower(strField(args, "action"))
		if !slices.Contains([]string{"start", "stop", "restart"}, act) {
			return nil, errors.New("disallowed docker action")
		}
		cid := strField(args, "container")
		raw, err := runFnosJSON(ctx, profile, profiles, "docker", "container", act, cid)
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true, "profile": profile, "container": cid, "action": act, "result": jsonOrRaw(raw)}, nil
	case "nas.apps":
		raw, err := runFnosJSON(ctx, profile, profiles, "app", "list")
		if err != nil {
			return nil, err
		}
		return map[string]any{"profile": profile, "data": jsonOrRaw(raw)}, nil
	case "nas.files":
		if q := strField(args, "query"); q != "" {
			raw, err := runFnosJSON(ctx, profile, profiles, "+search", q)
			if err != nil {
				return nil, err
			}
			return map[string]any{"profile": profile, "query": q, "data": jsonOrRaw(raw)}, nil
		}
		p := firstNonEmpty(strField(args, "path"), "/")
		raw, err := runFnosJSON(ctx, profile, profiles, "+ls", p)
		if err != nil {
			return nil, err
		}
		return map[string]any{"profile": profile, "path": p, "data": jsonOrRaw(raw)}, nil
	case "nas.downloads":
		tasks, err := runFnosJSON(ctx, profile, profiles, "download", "ls")
		if err != nil {
			return map[string]any{"profile": profile, "available": false, "reason": err.Error()}, nil
		}
		stat, _ := runFnosJSON(ctx, profile, profiles, "download", "stat")
		return map[string]any{"profile": profile, "available": true, "stat": jsonOrRaw(stat), "tasks": jsonOrRaw(tasks)}, nil
	}
	return nil, errors.New("unknown nas action")
}

func (c spokeConfig) execComputeAction(ctx context.Context, action string, args map[string]any) (any, error) {
	kb := findKubectl()
	if kb == "" {
		return nil, errors.New("kubectl not found")
	}
	switch action {
	case "compute.k3s_overview":
		return collectK3sOverview(ctx), nil
	case "compute.k3s_pods":
		cmdArgs := []string{"get", "pods", "-o", "json"}
		if ns := strField(args, "namespace"); ns != "" {
			cmdArgs = append(cmdArgs, "-n", ns)
		} else {
			cmdArgs = append(cmdArgs, "-A")
		}
		raw, err := runCmd(ctx, kb, cmdArgs...)
		if err != nil {
			return nil, err
		}
		unhealthyOnly, _ := args["unhealthyOnly"].(bool)
		var doc struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("invalid pods json: %w", err)
		}
		var pods []model.SpokeK3sPod
		for _, it := range doc.Items {
			meta, _ := it["metadata"].(map[string]any)
			st, _ := it["status"].(map[string]any)
			spec, _ := it["spec"].(map[string]any)
			phase := strField(st, "phase")
			if unhealthyOnly && (phase == "Running" || phase == "Succeeded") {
				continue
			}
			pods = append(pods, model.SpokeK3sPod{
				Namespace: strField(meta, "namespace"), Name: strField(meta, "name"),
				Phase: phase, Node: strField(spec, "nodeName"),
			})
			if len(pods) >= 80 {
				break
			}
		}
		return map[string]any{"total": len(pods), "pods": pods}, nil
	case "compute.k3s_pod_logs":
		ns, pod := strField(args, "namespace"), strField(args, "pod")
		tail := int(numField(args, "tailLines"))
		if tail <= 0 || tail > 200 {
			tail = 80
		}
		cmdArgs := []string{"logs", "-n", ns, pod, fmt.Sprintf("--tail=%d", tail)}
		if ct := strField(args, "container"); ct != "" {
			cmdArgs = append(cmdArgs, "-c", ct)
		}
		raw, err := runCmd(ctx, kb, cmdArgs...)
		if err != nil {
			return nil, err
		}
		s := string(raw)
		if len(s) > 12000 {
			s = s[len(s)-12000:]
		}
		return map[string]any{"namespace": ns, "pod": pod, "tailLines": tail, "logs": s}, nil
	case "compute.k3s_events":
		cmdArgs := []string{"get", "events", "--sort-by=.lastTimestamp", "-o", "json"}
		if ns := strField(args, "namespace"); ns != "" {
			cmdArgs = append(cmdArgs, "-n", ns)
		} else {
			cmdArgs = append(cmdArgs, "-A")
		}
		raw, err := runCmd(ctx, kb, cmdArgs...)
		if err != nil {
			return nil, err
		}
		warnOnly := true
		if v, ok := args["warningsOnly"].(bool); ok {
			warnOnly = v
		}
		var doc struct {
			Items []map[string]any `json:"items"`
		}
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("invalid pods json: %w", err)
		}
		var evs []map[string]any
		for i := len(doc.Items) - 1; i >= 0 && len(evs) < 40; i-- {
			it := doc.Items[i]
			tp := strField(it, "type")
			if warnOnly && tp != "Warning" {
				continue
			}
			meta, _ := it["metadata"].(map[string]any)
			inv, _ := it["involvedObject"].(map[string]any)
			msg := strField(it, "message")
			if len(msg) > 240 {
				msg = msg[:240]
			}
			evs = append(evs, map[string]any{
				"namespace": strField(meta, "namespace"), "type": tp, "reason": strField(it, "reason"),
				"object": strField(inv, "kind") + "/" + strField(inv, "name"), "message": msg,
			})
		}
		return map[string]any{"total": len(evs), "events": evs}, nil
	case "compute.k3s_rollout_restart", "compute.longhorn_status", "compute.velero_status", "compute.workloads":
		res, _, err := execK3sExtraAction(ctx, kb, action, args)
		return res, err
	}
	return nil, errors.New("unknown compute action")
}

func (c spokeConfig) execThermalAction(ctx context.Context, action string, args map[string]any) (any, error) {
	host := strings.ToLower(strField(args, "host"))
	if spokePolicy.isBlocked(host) {
		return nil, fmt.Errorf("host %q is blocked by Homelab isolation policy", host)
	}
	if action == "thermal.fan_control" {
		return c.execFanControl(ctx, host, args)
	}
	bin := findHomeTool(".local/bin/fleet-thermal")
	if bin == "" {
		return nil, errors.New("fleet-thermal not found")
	}
	switch action {
	case "thermal.status":
		if host == "" || host == "all" {
			raw, err := runCmd(ctx, bin, "fleet-status", "--json")
			return jsonOrRaw(raw), err
		}
		raw, err := runCmd(ctx, bin, "status", "--host", host, "--json")
		return jsonOrRaw(raw), err
	case "thermal.diagnose":
		cmdArgs := []string{"diagnose", "--json"}
		if host != "" {
			cmdArgs = append(cmdArgs, "--host", host)
		}
		raw, err := runCmd(ctx, bin, cmdArgs...)
		return jsonOrRaw(raw), err
	case "thermal.set_policy":
		cmdArgs := []string{"policy", "set", "--host", host, "--json", "--source", "homelab-controlplane"}
		if t := strField(args, "thermal"); t != "" {
			cmdArgs = append(cmdArgs, "--thermal", t)
		}
		if b := strField(args, "battery"); b != "" {
			cmdArgs = append(cmdArgs, "--battery", b)
		}
		if lim := int(numField(args, "limit")); lim >= 50 && lim <= 100 {
			cmdArgs = append(cmdArgs, "--limit", strconv.Itoa(lim))
		}
		if ttl := int(numField(args, "ttl")); ttl >= 5 && ttl <= 1440 {
			cmdArgs = append(cmdArgs, "--ttl", strconv.Itoa(ttl))
		}
		if r := strField(args, "reason"); r != "" {
			cmdArgs = append(cmdArgs, "--reason", r)
		}
		raw, err := runCmd(ctx, bin, cmdArgs...)
		return jsonOrRaw(raw), err
	}
	return nil, errors.New("unknown thermal action")
}

func (c spokeConfig) execFanControl(ctx context.Context, host string, args map[string]any) (any, error) {
	if host != "" && spokePolicy.isBlocked(host) {
		return nil, fmt.Errorf("host %q is blocked by Homelab isolation policy", host)
	}
	mode := strings.ToLower(strings.TrimSpace(strField(args, "mode")))
	if mode == "" {
		mode = "status"
	}
	ttl := int(numField(args, "ttlMin"))
	if ttl < 5 || ttl > 120 {
		ttl = 30
	}

	fanctlArgs := []string{"status"}
	if ag, hasAG := args["autoGuard"].(bool); hasAG {
		if ag {
			fanctlArgs = []string{"auto-guard", "on"}
		} else {
			fanctlArgs = []string{"auto-guard", "off"}
		}
	} else if mode == "auto" || mode == "boost" || mode == "max" {
		fanctlArgs = []string{"set", mode, strconv.Itoa(ttl)}
	}

	const fanctlBin = "/usr/local/libexec/homelab-fanctl"
	const smcBin = "/usr/local/libexec/macos-smc-fanctl"
	isLocal := host == "" || strings.EqualFold(host, c.SpokeID)

	if isLocal {
		if _, err := os.Stat(fanctlBin); err == nil {
			raw, runErr := runCmd(ctx, fanctlBin, fanctlArgs...)
			if runErr == nil {
				return jsonOrRaw(raw), nil
			}
			// Socket offline -> fall through to read-only hint below
		}
		// Graceful read-only fallback when LaunchDaemon is not yet installed
		var smcData any
		if _, err := os.Stat(smcBin); err == nil {
			if raw, err := runCmd(ctx, smcBin, "status"); err == nil {
				smcData = jsonOrRaw(raw)
			}
		}
		if mode == "status" && smcData != nil {
			return map[string]any{
				"ok":          true,
				"daemon":      false,
				"smc":         smcData,
				"installHint": "sudo bash deploy/macos-fanctl/install-macos-fanctl.sh",
			}, nil
		}
		return map[string]any{
			"ok":          false,
			"daemon":      false,
			"smc":         smcData,
			"error":       "homelab-fanctl LaunchDaemon 尚未在本机安装，请先在终端执行一次 sudo 安装脚本授权硬件写入",
			"installHint": "sudo bash deploy/macos-fanctl/install-macos-fanctl.sh",
		}, nil
	}

	// Remote macOS host over authorized SSH alias
	target, _ := spokePolicy.hostTarget(host)
	remoteCmd := fanctlBin + " " + strings.Join(fanctlArgs, " ")
	raw, err := runCmd(ctx, "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", target, remoteCmd)
	if err != nil {
		return map[string]any{
			"ok":          false,
			"daemon":      false,
			"host":        host,
			"error":       strings.TrimSpace(string(raw)),
			"installHint": "sudo bash deploy/macos-fanctl/install-macos-fanctl.sh",
		}, nil
	}
	return jsonOrRaw(raw), nil
}

func (c spokeConfig) execOpsAction(ctx context.Context, action string, args map[string]any) (any, error) {
	switch action {
	case "ops.tri_layer_status":
		bin := findHomeTool("bin/homelab-status")
		if bin == "" {
			return nil, errors.New("homelab-status not found")
		}
		cmdArgs := []string{"--json"}
		if only := strField(args, "only"); only != "" {
			for _, h := range strings.Split(only, ",") {
				if spokePolicy.isBlocked(h) {
					return nil, fmt.Errorf("host %q is blocked by Homelab isolation policy", strings.TrimSpace(h))
				}
			}
			cmdArgs = append(cmdArgs, "--only", only)
		}
		raw, err := runCmd(ctx, bin, cmdArgs...)
		return jsonOrRaw(raw), err
	case "ops.ego_route":
		bin := findHomeTool("bin/fleet-ego")
		if bin == "" {
			return nil, errors.New("fleet-ego not found")
		}
		raw, err := runCmd(ctx, bin, "route")
		return map[string]any{"route": strings.TrimSpace(string(raw))}, err
	case "ops.ego_check":
		bin := findHomeTool("bin/fleet-ego")
		if bin == "" {
			return nil, errors.New("fleet-ego not found")
		}
		node := strings.ToLower(strField(args, "node"))
		if !spokePolicy.isEgoAllowed(node) {
			return nil, errors.New("invalid or unauthorized ego node")
		}
		raw, err := runCmd(ctx, bin, "check", node)
		return map[string]any{"node": node, "ready": err == nil, "output": strings.TrimSpace(string(raw))}, nil
	}
	return nil, errors.New("unknown ops action")
}

func jsonOrRaw(raw []byte) any {
	var v any
	if json.Unmarshal(raw, &v) == nil {
		return v
	}
	s := strings.TrimSpace(string(raw))
	if len(s) > 4000 {
		s = s[:4000]
	}
	return map[string]any{"raw": s}
}
