package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strconv"
	"strings"

	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/model"
)

func (a *appContext) runAction(
	ctx context.Context,
	action string,
	args map[string]any,
	render func(io.Writer, cp.ActionRecord) error,
) error {
	rec, raw, err := a.client.RunAction(ctx, action, args)
	if err != nil {
		return err
	}
	if a.json {
		return writeJSONRaw(a.out, raw)
	}
	if render == nil {
		return renderActionResult(a.out, rec)
	}
	return render(a.out, rec)
}

func (a *appContext) cmdStatus(ctx context.Context, args []string) error {
	if _, pos, err := parseSubFlags(args, nil, nil); err != nil {
		return err
	} else if len(pos) > 0 {
		return fmt.Errorf("status takes no positional arguments (got %q)", pos[0])
	}

	insights, _, err := a.client.GetInsightsLive(ctx)
	if err != nil {
		return err
	}
	machines, _, mErr := a.client.GetMachines(ctx, MachinesQuery{})
	if mErr != nil {
		machines = MachinesResponse{}
	}

	if a.json {
		return writeJSONVal(a.out, map[string]any{
			"insights": insights,
			"spokes":   machines.Spokes,
			"alerts":   machines.Fleet.Alerts,
			"fleet": map[string]any{
				"total":      machines.Fleet.Total,
				"online":     machines.Fleet.Online,
				"alertCount": machines.Fleet.AlertCount,
			},
		})
	}
	return renderStatus(a.out, insights, machines)
}

func (a *appContext) cmdLs(ctx context.Context, args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{
		"group": true, "tag": true, "sort": true, "online": false, "alerts": false,
	}, map[string]string{"g": "group", "s": "sort"})
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("ls takes no positional arguments (got %q)", pos[0])
	}

	sortBy := strings.ToLower(strings.TrimSpace(flags["sort"]))
	if !slices.Contains([]string{"", "load", "mem", "disk", "temp", "latency", "services"}, sortBy) {
		return fmt.Errorf("invalid --sort %q (allowed: load, mem, disk, temp, latency, services)", sortBy)
	}

	wantGroup := strings.TrimSpace(flags["group"])
	res, raw, err := a.client.GetMachines(ctx, MachinesQuery{
		Tag:        flags["tag"],
		OnlineOnly: flags["online"] == "true",
		AlertsOnly: flags["alerts"] == "true",
	})
	if err != nil {
		return err
	}
	if wantGroup != "" {
		filterMachinesByGroup(&res, wantGroup)
	}
	svcCounts := buildServiceCountMap(res.Spoke)
	if sortBy != "" {
		sortNodes(res.Fleet.Nodes, sortBy, svcCounts)
	}
	if a.json {
		if sortBy == "" && wantGroup == "" {
			return writeJSONRaw(a.out, raw)
		}
		return writeJSONVal(a.out, res)
	}
	return renderMachineList(a.out, res.Fleet, svcCounts, sortBy)
}

var groupAliasSpec = map[string]struct {
	groupSubstrings []string
	seedTags        []string
}{
	"k3s":         {groupSubstrings: []string{"k3s"}, seedTags: []string{"k3s"}},
	"kube":        {groupSubstrings: []string{"k3s", "kube"}, seedTags: []string{"k3s"}},
	"cluster":     {groupSubstrings: []string{"k3s", "cluster"}, seedTags: []string{"k3s"}},
	"vps":         {groupSubstrings: []string{"vps"}, seedTags: []string{"vps"}},
	"cloud":       {groupSubstrings: []string{"vps", "cloud"}, seedTags: []string{"vps"}},
	"nas":         {groupSubstrings: []string{"nas"}, seedTags: []string{"nas"}},
	"storage":     {groupSubstrings: []string{"nas", "storage"}, seedTags: []string{"nas"}},
	"router":      {groupSubstrings: []string{"router", "net"}, seedTags: []string{"router", "ap"}},
	"net":         {groupSubstrings: []string{"router", "net"}, seedTags: []string{"router", "ap"}},
	"network":     {groupSubstrings: []string{"router", "net"}, seedTags: []string{"router", "ap"}},
	"desktop":     {groupSubstrings: []string{"desktop", "workstation"}, seedTags: []string{"macos", "windows", "ego"}},
	"workstation": {groupSubstrings: []string{"desktop", "workstation"}, seedTags: []string{"macos", "windows", "ego"}},
}

func nodeHasAnyTag(tags, want []string) bool {
	for _, t := range tags {
		lt := strings.ToLower(strings.TrimSpace(t))
		if slices.Contains(want, lt) {
			return true
		}
	}
	return false
}

func filterMachinesByGroup(res *MachinesResponse, groupQuery string) {
	q := strings.ToLower(strings.TrimSpace(groupQuery))
	if q == "" {
		return
	}
	spec, hasAlias := groupAliasSpec[q]

	// Discover full display group names whose members carry an alias seed tag
	// (e.g. localized router/network or desktop groups without hardcoding CJK literals).
	inferredGroups := make(map[string]bool)
	if hasAlias && len(spec.seedTags) > 0 {
		for _, n := range res.Fleet.Nodes {
			if n.Group != "" && nodeHasAnyTag(n.Tags, spec.seedTags) {
				inferredGroups[strings.ToLower(n.Group)] = true
			}
		}
	}

	matches := func(n mcp.FleetNodeSummary) bool {
		lg := strings.ToLower(strings.TrimSpace(n.Group))
		if lg != "" && strings.Contains(lg, q) {
			return true
		}
		if hasAlias {
			for _, sub := range spec.groupSubstrings {
				if lg != "" && strings.Contains(lg, sub) {
					return true
				}
			}
			if lg != "" && inferredGroups[lg] {
				return true
			}
			if len(spec.seedTags) > 0 && nodeHasAnyTag(n.Tags, spec.seedTags) {
				return true
			}
		}
		return false
	}

	filtered := make([]mcp.FleetNodeSummary, 0, len(res.Fleet.Nodes))
	alerts := make([]mcp.FleetAlert, 0)
	online := 0
	for _, n := range res.Fleet.Nodes {
		if !matches(n) {
			continue
		}
		filtered = append(filtered, n)
		if n.Online {
			online++
		}
		alerts = append(alerts, n.Alerts...)
	}
	res.Fleet.Nodes = filtered
	res.Fleet.Total = len(filtered)
	res.Fleet.Online = online
	res.Fleet.Alerts = alerts
	res.Fleet.AlertCount = len(alerts)
}

func buildServiceCountMap(spoke *model.SpokeSnapshot) map[string]int {
	counts := make(map[string]int)
	if spoke == nil {
		return counts
	}
	for _, h := range spoke.Hosts {
		if k := strings.ToLower(strings.TrimSpace(h.HostID)); k != "" {
			counts[k] = len(h.Services)
		}
	}
	for _, nas := range spoke.NAS {
		if k := strings.ToLower(strings.TrimSpace(nas.Profile)); k != "" && counts[k] == 0 {
			counts[k] = len(nas.Services) + nas.DockerRunning
		}
	}
	return counts
}

func sortNodes(nodes []mcp.FleetNodeSummary, sortBy string, svcCounts map[string]int) {
	metric := func(n mcp.FleetNodeSummary) (float64, bool) {
		switch sortBy {
		case "load":
			if n.Load1 != nil {
				return *n.Load1, true
			}
		case "mem":
			if n.MemUsedGB != nil && n.MemTotalGB != nil && *n.MemTotalGB > 0 {
				return (*n.MemUsedGB / *n.MemTotalGB) * 100, true
			}
		case "disk":
			return maxDiskPct(n)
		case "temp":
			if t := pickTemp(n); t != nil {
				return *t, true
			}
		case "latency":
			if n.LatencyMs != nil {
				return *n.LatencyMs, true
			}
		case "services":
			if c, ok := svcCounts[strings.ToLower(n.ID)]; ok {
				return float64(c), true
			}
		}
		return 0, false
	}

	sort.SliceStable(nodes, func(i, j int) bool {
		vi, oki := metric(nodes[i])
		vj, okj := metric(nodes[j])
		if oki != okj {
			return oki
		}
		if oki && vi != vj {
			return vi > vj
		}
		return nodes[i].ID < nodes[j].ID
	})
}

func (a *appContext) cmdPS(ctx context.Context, args []string) error {
	_, pos, err := parseSubFlags(args, nil, nil)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: hl ps <host>")
	}
	host := strings.TrimSpace(pos[0])
	return a.runAction(ctx, "machine.services", map[string]any{"host": host}, func(w io.Writer, rec cp.ActionRecord) error {
		var detail model.SpokeHostDetail
		if len(rec.Result) > 0 {
			if err := json.Unmarshal(rec.Result, &detail); err == nil {
				return renderHostPS(w, host, detail)
			}
		}
		return renderActionResult(w, rec)
	})
}

func (a *appContext) cmdLogs(ctx context.Context, args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{"lines": true}, map[string]string{"n": "lines"})
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return errors.New("usage: hl logs <host> <service> [-n 80]")
	}
	lines := 80
	if rawN := flags["lines"]; rawN != "" {
		n, err := parsePositiveInt(rawN, "-n")
		if err != nil {
			return err
		}
		lines = n
	}
	host, svc := strings.TrimSpace(pos[0]), strings.TrimSpace(pos[1])
	return a.runAction(ctx, "machine.service_logs", map[string]any{
		"host": host, "service": svc, "lines": lines,
	}, func(w io.Writer, rec cp.ActionRecord) error {
		return renderServiceLogs(w, host, svc, rec)
	})
}

func (a *appContext) cmdSvc(ctx context.Context, args []string) error {
	_, pos, err := parseSubFlags(args, nil, nil)
	if err != nil {
		return err
	}
	if len(pos) != 3 {
		return errors.New("usage: hl svc <host> <service> <restart|start|stop>")
	}
	act := strings.ToLower(strings.TrimSpace(pos[2]))
	if !slices.Contains([]string{"restart", "start", "stop"}, act) {
		return fmt.Errorf("invalid service action %q (allowed: restart, start, stop)", act)
	}
	return a.runAction(ctx, "machine.service_control", map[string]any{
		"host": strings.TrimSpace(pos[0]), "service": strings.TrimSpace(pos[1]), "action": act,
	}, nil)
}

func (a *appContext) cmdOS(ctx context.Context, args []string) error {
	_, pos, err := parseSubFlags(args, nil, nil)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return errors.New("usage: hl os <host> <updates|wsl|uci|pmset|info>")
	}
	kind := strings.ToLower(strings.TrimSpace(pos[1]))
	if !slices.Contains([]string{"updates", "wsl", "uci", "pmset", "info"}, kind) {
		return fmt.Errorf("invalid os inspect kind %q (allowed: updates, wsl, uci, pmset, info)", kind)
	}
	return a.runAction(ctx, "machine.os_inspect", map[string]any{
		"host": strings.TrimSpace(pos[0]), "kind": kind,
	}, nil)
}

func (a *appContext) cmdPower(ctx context.Context, args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{"confirm": false}, nil)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return errors.New("usage: hl power <host> <wake|reboot> [--confirm]")
	}
	host := strings.TrimSpace(pos[0])
	op := strings.ToLower(strings.TrimSpace(pos[1]))

	switch op {
	case "wake":
		machines, _, err := a.client.GetMachines(ctx, MachinesQuery{})
		if err != nil {
			return fmt.Errorf("resolve host MAC: %w", err)
		}
		var target *mcp.FleetNodeSummary
		for i := range machines.Fleet.Nodes {
			n := &machines.Fleet.Nodes[i]
			if strings.EqualFold(n.ID, host) || strings.EqualFold(n.Name, host) {
				target = n
				break
			}
		}
		if target == nil {
			return fmt.Errorf("host %q not found in Hub machine inventory", host)
		}
		if strings.TrimSpace(target.MAC) == "" {
			return fmt.Errorf("host %q has no MAC address configured for Wake-on-LAN", target.ID)
		}
		return a.runAction(ctx, "machine.wake", map[string]any{"mac": target.MAC, "nodeId": target.ID}, nil)

	case "reboot":
		if flags["confirm"] != "true" {
			return fmt.Errorf("refusing L2 reboot on %q without --confirm flag", host)
		}
		return a.runAction(ctx, "machine.power", map[string]any{
			"host": host, "action": "reboot", "confirm": true,
		}, nil)

	case "sleep", "poweroff", "k3s-s5", "win-s3":
		if flags["confirm"] != "true" {
			return fmt.Errorf("refusing L2 %s on %q without --confirm flag", op, host)
		}
		return a.runAction(ctx, "machine.power", map[string]any{
			"host": host, "action": op, "confirm": true,
		}, nil)

	default:
		return fmt.Errorf("invalid power operation %q (allowed: wake, reboot, sleep, poweroff, k3s-s5, win-s3)", op)
	}
}

func (a *appContext) cmdEgress(ctx context.Context, args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{"refresh": false}, map[string]string{"r": "refresh"})
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("egress takes no positional arguments (got %q)", pos[0])
	}
	res, raw, err := a.client.GetEgressAudit(ctx, flags["refresh"] == "true")
	if err != nil {
		return err
	}
	if a.json {
		return writeJSONRaw(a.out, raw)
	}
	return renderEgress(a.out, res)
}

func (a *appContext) cmdK3s(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: hl k3s <overview|pods|logs|restart|velero|longhorn> [args...]")
	}
	sub, rest := strings.ToLower(strings.TrimSpace(args[0])), args[1:]

	switch sub {
	case "overview":
		return a.runAction(ctx, "compute.k3s_overview", nil, renderK3sOverview)
	case "velero":
		return a.runAction(ctx, "compute.velero_status", nil, renderK3sVelero)
	case "longhorn":
		return a.runAction(ctx, "compute.longhorn_status", nil, renderK3sLonghorn)
	case "pods":
		flags, pos, err := parseSubFlags(rest, map[string]bool{
			"namespace": true, "unhealthy": false,
		}, map[string]string{"n": "namespace", "ns": "namespace"})
		if err != nil {
			return err
		}
		actArgs := map[string]any{}
		if ns := flags["namespace"]; ns != "" {
			actArgs["namespace"] = ns
		} else if len(pos) > 0 {
			actArgs["namespace"] = pos[0]
		}
		if flags["unhealthy"] == "true" {
			actArgs["unhealthyOnly"] = true
		}
		return a.runAction(ctx, "compute.k3s_pods", actArgs, renderK3sPods)
	case "logs":
		flags, pos, err := parseSubFlags(rest, map[string]bool{
			"container": true, "tail": true,
		}, map[string]string{"c": "container", "n": "tail"})
		if err != nil {
			return err
		}
		if len(pos) != 2 {
			return errors.New("usage: hl k3s logs <namespace> <pod> [-c container] [-n lines]")
		}
		actArgs := map[string]any{"namespace": pos[0], "pod": pos[1]}
		if c := flags["container"]; c != "" {
			actArgs["container"] = c
		}
		if rawN := flags["tail"]; rawN != "" {
			n, err := parsePositiveInt(rawN, "-n")
			if err != nil {
				return err
			}
			actArgs["tailLines"] = n
		}
		return a.runAction(ctx, "compute.k3s_pod_logs", actArgs, func(w io.Writer, rec cp.ActionRecord) error {
			return renderServiceLogs(w, pos[0], pos[1], rec)
		})
	case "restart":
		flags, pos, err := parseSubFlags(rest, map[string]bool{"kind": true}, map[string]string{"k": "kind"})
		if err != nil {
			return err
		}
		if len(pos) != 2 {
			return errors.New("usage: hl k3s restart <namespace> <deployment> [--kind deployment|statefulset]")
		}
		actArgs := map[string]any{"namespace": pos[0], "deployment": pos[1]}
		if k := flags["kind"]; k != "" {
			actArgs["kind"] = strings.ToLower(k)
		}
		return a.runAction(ctx, "compute.k3s_rollout_restart", actArgs, nil)
	default:
		return fmt.Errorf("unknown k3s subcommand %q (allowed: overview, pods, logs, restart, velero, longhorn)", sub)
	}
}

func (a *appContext) cmdNAS(ctx context.Context, args []string) error {
	if len(args) < 2 {
		return errors.New("usage: hl nas <profile> <status|storage|docker|files> [extra]")
	}
	profile := strings.ToLower(strings.TrimSpace(args[0]))
	sub := strings.ToLower(strings.TrimSpace(args[1]))
	rest := args[2:]

	switch sub {
	case "status":
		return a.runAction(ctx, "nas.status", map[string]any{"profile": profile}, renderNASStatus)
	case "docker":
		return a.runAction(ctx, "nas.docker_ls", map[string]any{"profile": profile}, renderNASDocker)
	case "storage":
		flags, pos, err := parseSubFlags(rest, map[string]bool{"smart": false}, nil)
		if err != nil {
			return err
		}
		actArgs := map[string]any{"profile": profile}
		if len(pos) > 0 {
			actArgs["disk"] = pos[0]
		}
		if flags["smart"] == "true" {
			actArgs["smart"] = true
		}
		return a.runAction(ctx, "nas.storage", actArgs, renderNASStorage)
	case "files":
		flags, pos, err := parseSubFlags(rest, map[string]bool{
			"query": true, "path": true,
		}, map[string]string{"q": "query", "p": "path"})
		if err != nil {
			return err
		}
		actArgs := map[string]any{"profile": profile}
		switch {
		case flags["query"] != "":
			actArgs["query"] = flags["query"]
		case flags["path"] != "":
			actArgs["path"] = flags["path"]
		case len(pos) > 0 && strings.HasPrefix(pos[0], "/"):
			actArgs["path"] = pos[0]
		case len(pos) > 0:
			actArgs["query"] = pos[0]
		default:
			actArgs["path"] = "/"
		}
		return a.runAction(ctx, "nas.files", actArgs, nil)
	default:
		return fmt.Errorf("unknown nas subcommand %q (allowed: status, storage, docker, files)", sub)
	}
}

func (a *appContext) cmdThermal(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: hl thermal <status|diagnose|policy> [host] [flags]")
	}
	sub, rest := strings.ToLower(strings.TrimSpace(args[0])), args[1:]

	switch sub {
	case "status":
		flags, pos, err := parseSubFlags(rest, map[string]bool{"host": true}, nil)
		if err != nil {
			return err
		}
		host := pickPosOrFlag(flags["host"], pos, "all")
		return a.runAction(ctx, "thermal.status", map[string]any{"host": host}, renderThermalStatus)
	case "diagnose":
		flags, pos, err := parseSubFlags(rest, map[string]bool{"host": true}, nil)
		if err != nil {
			return err
		}
		actArgs := map[string]any{}
		if host := pickPosOrFlag(flags["host"], pos, ""); host != "" {
			actArgs["host"] = host
		}
		return a.runAction(ctx, "thermal.diagnose", actArgs, nil)
	case "policy":
		flags, pos, err := parseSubFlags(rest, map[string]bool{
			"host": true, "thermal": true, "battery": true, "limit": true, "ttl": true, "reason": true,
		}, nil)
		if err != nil {
			return err
		}
		host := pickPosOrFlag(flags["host"], pos, "")
		if host == "" {
			return errors.New("usage: hl thermal policy <host> [--thermal <mode>] [--battery <mode>] [--limit 50-100] [--ttl 5-1440] [--reason <text>]")
		}
		actArgs := map[string]any{"host": host}
		for _, k := range []string{"thermal", "battery", "reason"} {
			if v := flags[k]; v != "" {
				actArgs[k] = v
			}
		}
		for _, k := range []string{"limit", "ttl"} {
			if v := flags[k]; v != "" {
				n, err := parsePositiveInt(v, "--"+k)
				if err != nil {
					return err
				}
				actArgs[k] = n
			}
		}
		return a.runAction(ctx, "thermal.set_policy", actArgs, nil)
	case "fan":
		flags, pos, err := parseSubFlags(rest, map[string]bool{
			"host": true, "ttl": true, "auto-guard": true,
		}, nil)
		if err != nil {
			return err
		}
		host := pickPosOrFlag(flags["host"], pos, "")
		if host == "" {
			return errors.New("usage: hl thermal fan <host> [status|auto|boost|max] [--ttl 5-120] [--auto-guard on|off]")
		}
		mode := "status"
		if len(pos) >= 2 {
			mode = strings.ToLower(strings.TrimSpace(pos[1]))
		} else if flags["host"] != "" && len(pos) >= 1 {
			mode = strings.ToLower(strings.TrimSpace(pos[0]))
		}
		actArgs := map[string]any{"host": host, "mode": mode}
		if v := flags["ttl"]; v != "" {
			n, err := parsePositiveInt(v, "--ttl")
			if err != nil {
				return err
			}
			actArgs["ttlMin"] = n
		}
		if v := strings.ToLower(strings.TrimSpace(flags["auto-guard"])); v != "" {
			actArgs["autoGuard"] = (v == "on" || v == "true" || v == "1")
		}
		return a.runAction(ctx, "thermal.fan_control", actArgs, nil)
	default:
		return fmt.Errorf("unknown thermal subcommand %q (allowed: status, diagnose, policy, fan)", sub)
	}
}

func (a *appContext) cmdAI(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: hl ai <spokes|audit|catalog>")
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	res, raw, err := a.client.GetActions(ctx)
	if err != nil {
		return err
	}
	switch sub {
	case "spokes":
		if a.json {
			return writeJSONVal(a.out, res.Spokes)
		}
		return renderAISpokes(a.out, res.Spokes)
	case "audit":
		if a.json {
			return writeJSONVal(a.out, res.Recent)
		}
		return renderAIAudit(a.out, res.Recent)
	case "catalog":
		if a.json {
			return writeJSONVal(a.out, res.Catalog)
		}
		return renderAICatalog(a.out, res.Catalog)
	case "all":
		if a.json {
			return writeJSONRaw(a.out, raw)
		}
		if err := renderAISpokes(a.out, res.Spokes); err != nil {
			return err
		}
		fmt.Fprintln(a.out)
		return renderAIAudit(a.out, res.Recent)
	default:
		return fmt.Errorf("unknown ai subcommand %q (allowed: spokes, audit, catalog)", sub)
	}
}

func (a *appContext) cmdRun(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: hl run <action> [key=value ...]")
	}
	actionArgs, err := parseKeyValueArgs(args[1:])
	if err != nil {
		return err
	}
	return a.runAction(ctx, strings.TrimSpace(args[0]), actionArgs, nil)
}

func (a *appContext) cmdHistory(ctx context.Context, args []string) error {
	_, pos, err := parseSubFlags(args, nil, nil)
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return errors.New("usage: hl history [nodeId]")
	}
	nodeID := ""
	if len(pos) == 1 {
		nodeID = pos[0]
	}
	res, raw, err := a.client.GetFleetHistory(ctx, nodeID)
	if err != nil {
		return err
	}
	if a.json {
		return writeJSONRaw(a.out, raw)
	}
	return renderHistory(a.out, res)
}

func pickPosOrFlag(flagVal string, pos []string, fallback string) string {
	if s := strings.TrimSpace(flagVal); s != "" {
		return s
	}
	if len(pos) > 0 && strings.TrimSpace(pos[0]) != "" {
		return strings.TrimSpace(pos[0])
	}
	return fallback
}

func parseKeyValueArgs(tokens []string) (map[string]any, error) {
	out := make(map[string]any, len(tokens))
	for _, tok := range tokens {
		k, v, ok := strings.Cut(tok, "=")
		k = strings.TrimSpace(k)
		if !ok || k == "" {
			return nil, fmt.Errorf("invalid argument %q: expected key=value", tok)
		}
		out[k] = coerceArgValue(v)
	}
	return out, nil
}

// coerceArgValue auto-coerces exact bools ("true"/"false") and base-10 integers
// without leading zeros (so numeric IDs like "0123" remain strings).
func coerceArgValue(raw string) any {
	switch raw {
	case "true":
		return true
	case "false":
		return false
	}
	if raw != "" {
		digits := strings.TrimPrefix(raw, "-")
		if len(digits) == 1 || (len(digits) > 1 && digits[0] != '0') {
			if n, err := strconv.ParseInt(raw, 10, 64); err == nil {
				return n
			}
		}
	}
	return raw
}
