package main

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"homelab-agent/internal/fleettune"
)

type fleetSleepFilterResponse struct {
	Input              []string `json:"input"`
	SleepAfterNodes    []string `json:"sleepAfterNodes"`
	ProtectedOrSkipped []string `json:"protectedOrSkipped"`
}

type fleetTidalEvalResponse struct {
	CurrentlyRunning bool                    `json:"currentlyRunning"`
	Vitals           fleettune.HostVitals    `json:"vitals"`
	Decision         fleettune.TidalDecision `json:"decision"`
	Policy           fleettune.TidalPolicy   `json:"policy"`
}

func (a *appContext) cmdFleet(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: hl fleet <profiles|burst-plan|sleep-filter|tidal-eval> [args...]")
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]
	switch sub {
	case "profiles":
		return a.cmdFleetProfiles(rest)
	case "burst-plan":
		return a.cmdFleetBurstPlan(rest)
	case "sleep-filter":
		return a.cmdFleetSleepFilter(rest)
	case "tidal-eval":
		return a.cmdFleetTidalEval(rest)
	default:
		return fmt.Errorf("unknown fleet subcommand %q (expected profiles|burst-plan|sleep-filter|tidal-eval)", sub)
	}
}

func (a *appContext) cmdFleetProfiles(args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{
		"node":   true,
		"sysctl": false,
	}, map[string]string{"n": "node"})
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return fmt.Errorf("fleet profiles accepts at most one node argument (got %d)", len(pos))
	}
	nodeID := strings.TrimSpace(flags["node"])
	if nodeID == "" && len(pos) == 1 {
		nodeID = strings.TrimSpace(pos[0])
	}
	if nodeID == "" {
		if flags["sysctl"] == "true" {
			return errors.New("--sysctl requires --node <node-id>")
		}
		return writeJSONVal(a.out, fleettune.RoleProfiles())
	}
	prof := fleettune.ProfileForNode(nodeID)
	if flags["sysctl"] == "true" {
		conf, err := fleettune.RenderSysctlConf(prof)
		if err != nil {
			return err
		}
		if a.json {
			return writeJSONVal(a.out, map[string]any{
				"nodeId": nodeID,
				"role":   prof.Role,
				"sysctl": conf,
			})
		}
		_, err = fmt.Fprint(a.out, conf)
		return err
	}
	return writeJSONVal(a.out, prof)
}

func (a *appContext) cmdFleetBurstPlan(args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{
		"minutes":       true,
		"always-on-fps": true,
		"m5-fps":        true,
		"allow-wake":    false,
		"no-wake":       false,
	}, map[string]string{"m": "minutes"})
	if err != nil {
		return err
	}

	rawMin := strings.TrimSpace(flags["minutes"])
	if rawMin == "" && len(pos) == 1 {
		rawMin = strings.TrimSpace(pos[0])
	} else if len(pos) > 1 || (rawMin != "" && len(pos) > 0) {
		return errors.New("usage: hl fleet burst-plan --minutes <N> [--always-on-fps <F>] [--m5-fps <F>] [--allow-wake=true|false]")
	}
	if rawMin == "" {
		return errors.New("fleet burst-plan requires --minutes <N>")
	}
	mins, err := strconv.ParseFloat(rawMin, 64)
	if err != nil {
		return fmt.Errorf("invalid --minutes %q: %w", rawMin, err)
	}

	alwaysOnFPS := fleettune.DefaultAlwaysOnQSVFPS
	if v, ok := flags["always-on-fps"]; ok {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return fmt.Errorf("invalid --always-on-fps %q: %w", v, err)
		}
		alwaysOnFPS = parsed
	}

	m5FPS := fleettune.DefaultM5VideoToolboxFPS
	if v, ok := flags["m5-fps"]; ok {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return fmt.Errorf("invalid --m5-fps %q: %w", v, err)
		}
		m5FPS = parsed
	}

	allowWake := true
	if v, ok := flags["allow-wake"]; ok {
		allowWake = v == "true"
	}
	if flags["no-wake"] == "true" {
		allowWake = false
	}

	plan := fleettune.PlanElasticMediaBurst(fleettune.ElasticBurstInput{
		VideoMinutes:      mins,
		AlwaysOnQSVFPS:    alwaysOnFPS,
		M5VideoToolboxFPS: m5FPS,
		AllowWakeElastic:  allowWake,
	})
	return writeJSONVal(a.out, plan)
}

func (a *appContext) cmdFleetSleepFilter(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: hl fleet sleep-filter <host1,host2,...>")
	}
	rawHosts := make([]string, 0, len(args))
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			return fmt.Errorf("unknown flag: %s", arg)
		}
		for _, tok := range strings.Split(arg, ",") {
			if h := strings.TrimSpace(tok); h != "" {
				rawHosts = append(rawHosts, h)
			}
		}
	}
	allowed := fleettune.SleepAfterCandidates(rawHosts)
	allowedSet := make(map[string]bool, len(allowed))
	for _, h := range allowed {
		allowedSet[h] = true
	}
	skipped := make([]string, 0)
	seenSkipped := make(map[string]bool)
	for _, h := range rawHosts {
		hl := strings.ToLower(strings.TrimSpace(h))
		if hl == "" || allowedSet[hl] || seenSkipped[hl] {
			continue
		}
		seenSkipped[hl] = true
		skipped = append(skipped, hl)
	}
	return writeJSONVal(a.out, fleetSleepFilterResponse{
		Input:              rawHosts,
		SleepAfterNodes:    allowed,
		ProtectedOrSkipped: skipped,
	})
}

func (a *appContext) cmdFleetTidalEval(args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{
		"ac-power":   false,
		"idle-sec":   true,
		"temp-c":     true,
		"load1":      true,
		"hdd-window": false,
		"running":    false,
	}, map[string]string{
		"ac":                     "ac-power",
		"idle":                   "idle-sec",
		"temp":                   "temp-c",
		"load":                   "load1",
		"hdd-maintenance-window": "hdd-window",
		"currently-running":      "running",
	})
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("fleet tidal-eval takes no positional arguments (got %q)", pos[0])
	}

	vitals := fleettune.HostVitals{
		ACPower:              true,
		IdleSec:              0.0,
		TempC:                50.0,
		Load1:                0.0,
		HDDMaintenanceWindow: false,
	}
	if v, ok := flags["ac-power"]; ok {
		vitals.ACPower = v == "true"
	}
	if v, ok := flags["idle-sec"]; ok {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return fmt.Errorf("invalid --idle-sec %q: %w", v, err)
		}
		vitals.IdleSec = parsed
	}
	if v, ok := flags["temp-c"]; ok {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return fmt.Errorf("invalid --temp-c %q: %w", v, err)
		}
		vitals.TempC = parsed
	}
	if v, ok := flags["load1"]; ok {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil {
			return fmt.Errorf("invalid --load1 %q: %w", v, err)
		}
		vitals.Load1 = parsed
	}
	if v, ok := flags["hdd-window"]; ok {
		vitals.HDDMaintenanceWindow = v == "true"
	}
	running := flags["running"] == "true"

	dec := fleettune.EvaluateTidalGate(vitals, running)
	return writeJSONVal(a.out, fleetTidalEvalResponse{
		CurrentlyRunning: running,
		Vitals:           fleettune.SanitizeVitals(vitals),
		Decision:         dec,
		Policy:           fleettune.DefaultTidalPolicy(),
	})
}
