package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	cp "homelab-agent/internal/controlplane"
)

var allowedCacheTargets = []string{
	"ollama_kv",
	"go_build",
	"pnpm",
	"npm",
	"brew",
	"docker_dangling",
	"journalctl",
}

func (a *appContext) cmdMem(ctx context.Context, args []string) error {
	_, pos, err := parseSubFlags(args, nil, nil)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: hl mem <host>")
	}
	host := strings.TrimSpace(pos[0])
	return a.runAction(ctx, "machine.memory_inspect", map[string]any{"host": host}, func(w io.Writer, rec cp.ActionRecord) error {
		var res MemoryInspectResult
		if len(rec.Result) > 0 {
			if err := json.Unmarshal(rec.Result, &res); err == nil && (res.Host != "" || res.TotalGB > 0 || len(res.TopMemProcs) > 0) {
				return renderMemoryInspect(w, host, res)
			}
		}
		return renderActionResult(w, rec)
	})
}

func (a *appContext) cmdDisk(ctx context.Context, args []string) error {
	_, pos, err := parseSubFlags(args, nil, nil)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return errors.New("usage: hl disk <host>")
	}
	host := strings.TrimSpace(pos[0])
	return a.runAction(ctx, "machine.storage_inspect", map[string]any{"host": host}, func(w io.Writer, rec cp.ActionRecord) error {
		var res StorageInspectResult
		if len(rec.Result) > 0 {
			if err := json.Unmarshal(rec.Result, &res); err == nil && (res.Host != "" || len(res.Mounts) > 0 || len(res.Caches) > 0) {
				return renderStorageInspect(w, host, res)
			}
		}
		return renderActionResult(w, rec)
	})
}

func (a *appContext) cmdUnload(ctx context.Context, args []string) error {
	_, pos, err := parseSubFlags(args, nil, nil)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return errors.New("usage: hl unload <host> <model>")
	}
	return a.runAction(ctx, "machine.ollama_unload", map[string]any{
		"host":  strings.TrimSpace(pos[0]),
		"model": strings.TrimSpace(pos[1]),
	}, nil)
}

func (a *appContext) cmdClean(ctx context.Context, args []string) error {
	_, pos, err := parseSubFlags(args, nil, nil)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return errors.New("usage: hl clean <host> <target>")
	}
	target := strings.ToLower(strings.TrimSpace(pos[1]))
	if !slices.Contains(allowedCacheTargets, target) {
		return fmt.Errorf("invalid cache target %q (allowed: %s)", target, strings.Join(allowedCacheTargets, ", "))
	}
	return a.runAction(ctx, "machine.cache_clean", map[string]any{
		"host":   strings.TrimSpace(pos[0]),
		"target": target,
	}, nil)
}

func (a *appContext) cmdKill(ctx context.Context, args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{"confirm": false}, nil)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		return errors.New("usage: hl kill <host> <pid> --confirm")
	}
	host := strings.TrimSpace(pos[0])
	pid, err := strconv.Atoi(strings.TrimSpace(pos[1]))
	if err != nil || pid <= 1 {
		return fmt.Errorf("invalid pid %q (must be integer > 1)", pos[1])
	}
	if flags["confirm"] != "true" {
		return fmt.Errorf("refusing L2 process kill on %q (pid %d) without --confirm flag", host, pid)
	}
	return a.runAction(ctx, "machine.process_kill", map[string]any{
		"host":    host,
		"pid":     pid,
		"confirm": true,
	}, nil)
}

func (a *appContext) cmdTriage(ctx context.Context, args []string) error {
	flags, pos, err := parseSubFlags(args, map[string]bool{"focus": true}, map[string]string{"f": "focus"})
	if err != nil {
		return err
	}
	if len(pos) > 1 {
		return errors.New("usage: hl triage [host] [--focus memory|storage|all]")
	}
	host := ""
	if len(pos) == 1 {
		host = strings.TrimSpace(pos[0])
	}
	focus := strings.ToLower(strings.TrimSpace(flags["focus"]))
	if focus == "" {
		focus = "all"
	}
	if !slices.Contains([]string{"memory", "storage", "all"}, focus) {
		return fmt.Errorf("invalid --focus %q (allowed: memory, storage, all)", focus)
	}
	res, raw, err := a.client.PostAITriage(ctx, host, focus)
	if err != nil {
		return err
	}
	if a.json {
		return writeJSONRaw(a.out, raw)
	}
	return renderAITriage(a.out, res)
}

func renderMemoryInspect(w io.Writer, fallbackHost string, res MemoryInspectResult) error {
	host := orDash(res.Host)
	if host == "-" {
		host = fallbackHost
	}
	fmt.Fprintf(w, "Memory: %s | OS: %s | Pressure: %s | OOM Events: %d\n",
		host, orDash(res.OS), orDash(res.Pressure), res.OOMEvents)
	fmt.Fprintf(w, "RAM: %.1f / %.1fG (avail %.1fG) | Wired: %.1fG | Compressed: %.1fG | Cache: %.1fG | Swap: %.1f / %.1fG\n",
		res.UsedGB, res.TotalGB, res.AvailGB, res.WiredGB, res.CompressedGB, res.CacheGB, res.SwapUsedGB, res.SwapTotalGB)

	if len(res.OllamaLoaded) > 0 {
		fmt.Fprintf(w, "\nOllama Loaded Models (%d):\n", len(res.OllamaLoaded))
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  MODEL\tSIZE\tPROCESSOR\tUNTIL")
		for _, m := range res.OllamaLoaded {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", m.Name, orDash(m.Size), orDash(m.Processor), orDash(m.Until))
		}
		_ = tw.Flush()
	}

	fmt.Fprintf(w, "\nTop Memory Processes (%d):\n", len(res.TopMemProcs))
	if len(res.TopMemProcs) == 0 {
		fmt.Fprintln(w, "  (none reported)")
		return nil
	}
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "  PID\tRSS_MB\tMEM%\tNAME\tCMD")
	for _, p := range res.TopMemProcs {
		fmt.Fprintf(tw, "  %d\t%.1f\t%.1f\t%s\t%s\n", p.PID, p.RSSMB, p.MemPct, p.Name, trunc(orDash(p.Cmd), 48))
	}
	return tw.Flush()
}

func renderStorageInspect(w io.Writer, fallbackHost string, res StorageInspectResult) error {
	host := orDash(res.Host)
	if host == "-" {
		host = fallbackHost
	}
	fmt.Fprintf(w, "Storage: %s | OS: %s\n", host, orDash(res.OS))

	fmt.Fprintf(w, "\nMounts (%d):\n", len(res.Mounts))
	if len(res.Mounts) == 0 {
		fmt.Fprintln(w, "  (none reported)")
	} else {
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  MOUNT\tFS\tUSED/TOTAL\tAVAIL\tPCT")
		for _, m := range res.Mounts {
			fmt.Fprintf(tw, "  %s\t%s\t%.1f/%.1fG\t%.1fG\t%.1f%%\n",
				m.Mount, orDash(m.FS), m.UsedGB, m.TotalGB, m.AvailGB, m.UsedPct)
		}
		_ = tw.Flush()
	}

	fmt.Fprintf(w, "\nSafe Regenerable Caches (%d):\n", len(res.Caches))
	if len(res.Caches) == 0 {
		fmt.Fprintln(w, "  (none detected)")
		return nil
	}
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "  TARGET\tLABEL\tSIZE_MB\tAUTO\tPATH\tNOTE")
	for _, c := range res.Caches {
		fmt.Fprintf(tw, "  %s\t%s\t%.1f\t%s\t%s\t%s\n",
			c.Target, trunc(orDash(c.Label), 22), c.SizeMB, yesNo(c.SafeAuto), trunc(orDash(c.Path), 30), trunc(orDash(c.Note), 32))
	}
	return tw.Flush()
}

func renderAITriage(w io.Writer, res AITriageResponse) error {
	host := orDash(res.Host)
	if host == "-" {
		host = "fleet"
	}
	fmt.Fprintf(w, "AI Triage: %s | Severity: %s | Engine: %s", host, strings.ToUpper(orDash(res.Severity)), orDash(res.Engine))
	if res.Model != "" {
		fmt.Fprintf(w, " (%s)", res.Model)
	}
	fmt.Fprintln(w)
	if res.Summary != "" {
		fmt.Fprintf(w, "Summary:   %s\n", res.Summary)
	}

	fmt.Fprintf(w, "\nFindings (%d):\n", len(res.Findings))
	if len(res.Findings) == 0 {
		fmt.Fprintln(w, "  (no issues found)")
	} else {
		tw := newTabWriter(w)
		fmt.Fprintln(tw, "  SEV\tCATEGORY\tTITLE\tDETAIL")
		for _, f := range res.Findings {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n",
				strings.ToUpper(f.Severity), f.Category, trunc(f.Title, 32), trunc(f.Detail, 56))
		}
		_ = tw.Flush()
	}

	fmt.Fprintf(w, "\nRecommendations (%d):\n", len(res.Recommendations))
	if len(res.Recommendations) == 0 {
		fmt.Fprintln(w, "  (no actions recommended)")
		return nil
	}
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "  TIER\tTITLE\tACTION\tRECLAIM\tREASON")
	for _, r := range res.Recommendations {
		fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\t%s\n",
			orDash(r.Tier), trunc(r.Title, 28), r.Action, orDash(r.EstimatedReclaim), trunc(r.Reason, 44))
	}
	return tw.Flush()
}

func (a *appContext) cmdRouter(ctx context.Context, args []string) error {
	_, pos, err := parseSubFlags(args, nil, nil)
	if err != nil {
		return err
	}
	switch len(pos) {
	case 1:
		return a.runAction(ctx, "router.overview", map[string]any{"host": strings.TrimSpace(pos[0])}, nil)
	case 3:
		if strings.ToLower(strings.TrimSpace(pos[1])) != "restart" {
			return errors.New("usage: hl router <host> [restart <service>]")
		}
		return a.runAction(ctx, "router.service_restart", map[string]any{
			"host":    strings.TrimSpace(pos[0]),
			"service": strings.TrimSpace(pos[2]),
		}, nil)
	default:
		return errors.New("usage: hl router <host> [restart <service>]")
	}
}

func (a *appContext) cmdExec(ctx context.Context, args []string) error {
	var host, cwd string
	var cmdParts []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if len(cmdParts) > 0 {
			cmdParts = append(cmdParts, arg)
			continue
		}
		if arg == "--" {
			cmdParts = append(cmdParts, args[i+1:]...)
			break
		}
		if arg == "--cwd" {
			if i+1 >= len(args) {
				return errors.New("flag --cwd requires a value")
			}
			i++
			cwd = strings.TrimSpace(args[i])
			continue
		}
		if strings.HasPrefix(arg, "--cwd=") {
			cwd = strings.TrimSpace(strings.TrimPrefix(arg, "--cwd="))
			continue
		}
		if host == "" {
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("unknown flag: %s", arg)
			}
			host = strings.TrimSpace(arg)
			continue
		}
		cmdParts = append(cmdParts, arg)
	}
	if host == "" || len(cmdParts) == 0 {
		return errors.New("usage: hl exec <host> [--cwd <dir>] <cmd...>")
	}
	actArgs := map[string]any{
		"host": host,
		"cmd":  strings.Join(cmdParts, " "),
	}
	if cwd != "" {
		actArgs["cwd"] = cwd
	}
	return a.runAction(ctx, "terminal.exec", actArgs, nil)
}

func (a *appContext) cmdCompute(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: hl compute idle [--os linux|macos|windows] [--min-mem 4]")
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	if sub != "idle" {
		return fmt.Errorf("unknown compute subcommand %q (allowed: idle)", sub)
	}
	flags, pos, err := parseSubFlags(args[1:], map[string]bool{
		"os":      true,
		"min-mem": true,
	}, map[string]string{"min-mem-gb": "min-mem"})
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("compute idle takes no positional arguments (got %q)", pos[0])
	}
	osFilter := strings.ToLower(strings.TrimSpace(flags["os"]))
	if osFilter != "" && !slices.Contains([]string{"linux", "macos", "windows"}, osFilter) {
		return fmt.Errorf("invalid --os %q (allowed: linux, macos, windows)", osFilter)
	}
	var minMem float64
	if raw := strings.TrimSpace(flags["min-mem"]); raw != "" {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || v < 0 {
			return fmt.Errorf("invalid --min-mem %q (must be non-negative number)", raw)
		}
		minMem = v
	}
	res, raw, err := a.client.GetComputeCapacity(ctx, osFilter, minMem)
	if err != nil {
		return err
	}
	if a.json {
		return writeJSONRaw(a.out, raw)
	}
	return renderComputeIdle(a.out, res)
}

func (a *appContext) cmdJob(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return errors.New("usage: hl job <ls|run|cancel> [args...]")
	}
	sub, rest := strings.ToLower(strings.TrimSpace(args[0])), args[1:]
	switch sub {
	case "ls", "list":
		if _, pos, err := parseSubFlags(rest, nil, nil); err != nil {
			return err
		} else if len(pos) > 0 {
			return fmt.Errorf("job ls takes no positional arguments (got %q)", pos[0])
		}
		res, raw, err := a.client.GetJobs(ctx)
		if err != nil {
			return err
		}
		if a.json {
			return writeJSONRaw(a.out, raw)
		}
		return renderJobsList(a.out, res.Jobs)

	case "run":
		host, label, cwd, cmdStr, err := parseJobRunArgs(rest)
		if err != nil {
			return err
		}
		res, raw, err := a.client.RunJob(ctx, host, cmdStr, label, cwd)
		if err != nil {
			return err
		}
		if a.json {
			return writeJSONRaw(a.out, raw)
		}
		return renderJobSummary(a.out, res.Job)

	case "cancel":
		_, pos, err := parseSubFlags(rest, nil, nil)
		if err != nil {
			return err
		}
		if len(pos) != 1 {
			return errors.New("usage: hl job cancel <jobId>")
		}
		res, raw, err := a.client.CancelJob(ctx, pos[0])
		if err != nil {
			return err
		}
		if a.json {
			return writeJSONRaw(a.out, raw)
		}
		return renderJobSummary(a.out, res.Job)

	default:
		return fmt.Errorf("unknown job subcommand %q (allowed: ls, run, cancel)", sub)
	}
}

func parseJobRunArgs(args []string) (host, label, cwd, cmdStr string, err error) {
	var cmdParts []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if len(cmdParts) > 0 {
			cmdParts = append(cmdParts, arg)
			continue
		}
		if arg == "--" {
			cmdParts = append(cmdParts, args[i+1:]...)
			break
		}
		switch {
		case arg == "--label":
			if i+1 >= len(args) {
				return "", "", "", "", errors.New("flag --label requires a value")
			}
			i++
			label = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--label="):
			label = strings.TrimSpace(strings.TrimPrefix(arg, "--label="))
		case arg == "--cwd":
			if i+1 >= len(args) {
				return "", "", "", "", errors.New("flag --cwd requires a value")
			}
			i++
			cwd = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--cwd="):
			cwd = strings.TrimSpace(strings.TrimPrefix(arg, "--cwd="))
		case host == "":
			if strings.HasPrefix(arg, "-") {
				return "", "", "", "", fmt.Errorf("unknown flag: %s", arg)
			}
			host = strings.TrimSpace(arg)
		default:
			cmdParts = append(cmdParts, arg)
		}
	}
	if host == "" || len(cmdParts) == 0 {
		return "", "", "", "", errors.New("usage: hl job run <host> [--label <name>] [--cwd <dir>] <cmd...>")
	}
	return host, label, cwd, strings.Join(cmdParts, " "), nil
}

func renderComputeIdle(w io.Writer, res ComputeCapacityResponse) error {
	s := res.Summary
	fmt.Fprintf(w, "Compute Capacity: %d/%d online | idle=%d busy=%d hot=%d standby=%d\n",
		s.Online, s.Total, s.Idle, s.Busy, s.Hot, s.Standby)
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "ID\tNAME\tOS\tSTATUS\tSCORE\tLOAD_RATIO\tFREE_RAM\tTEMP\tACTIVE_PROCS")
	for _, n := range res.Nodes {
		loadStr := "-"
		if n.Online && n.Cores > 0 {
			loadStr = fmt.Sprintf("%.2f (%dc)", n.LoadRatio, n.Cores)
		}
		memStr := "-"
		if n.MemTotalGB > 0 {
			memStr = fmt.Sprintf("%.1f/%.0fG", n.MemAvailGB, n.MemTotalGB)
		}
		tempStr := "-"
		if n.TempC > 0 {
			tempStr = fmt.Sprintf("%.1fC", n.TempC)
		}
		procs := make([]string, 0, len(n.ActiveProcs))
		for _, p := range n.ActiveProcs {
			procs = append(procs, fmt.Sprintf("%s(%.0f%%)", p.Name, p.CPUPct))
		}
		procStr := "-"
		if len(procs) > 0 {
			procStr = trunc(strings.Join(procs, ","), 36)
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%s\t%s\t%s\t%s\n",
			n.ID, trunc(orDash(n.Name), 18), orDash(n.OS), strings.ToUpper(orDash(n.Status)),
			n.IdleScore, loadStr, memStr, tempStr, procStr)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if len(res.ActiveJobs) > 0 {
		fmt.Fprintf(w, "\nDetected Active Workloads (%d):\n", len(res.ActiveJobs))
		tw2 := newTabWriter(w)
		fmt.Fprintln(tw2, "  HOST\tPID\tCAT\tCPU%\tMEM%\tPROCESS")
		for _, j := range res.ActiveJobs {
			fmt.Fprintf(tw2, "  %s\t%d\t%s\t%.1f\t%.1f\t%s\n",
				orDash(j.HostID), j.PID, orDash(j.Category), j.CPUPct, j.MemPct, j.Name)
		}
		_ = tw2.Flush()
	}
	return nil
}

func renderJobsList(w io.Writer, jobs []ManagedJob) error {
	fmt.Fprintf(w, "Managed Jobs (%d):\n", len(jobs))
	if len(jobs) == 0 {
		fmt.Fprintln(w, "  (no managed jobs)")
		return nil
	}
	tw := newTabWriter(w)
	fmt.Fprintln(tw, "ID\tHOST\tSTATUS\tDURATION\tLABEL/CMD")
	for _, j := range jobs {
		dur := "-"
		if j.DurationMs > 0 {
			dur = fmt.Sprintf("%dms", j.DurationMs)
		}
		desc := j.Cmd
		if j.Label != "" {
			desc = j.Label + ": " + j.Cmd
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n",
			j.ID, j.Host, strings.ToUpper(orDash(j.Status)), dur, trunc(desc, 52))
	}
	return tw.Flush()
}

func renderJobSummary(w io.Writer, j ManagedJob) error {
	fmt.Fprintf(w, "Job: %s | Host: %s | Status: %s", j.ID, j.Host, strings.ToUpper(orDash(j.Status)))
	if j.Label != "" {
		fmt.Fprintf(w, " | Label: %s", j.Label)
	}
	if j.DurationMs > 0 {
		fmt.Fprintf(w, " | Duration: %dms", j.DurationMs)
	}
	fmt.Fprintln(w)
	if j.Cmd != "" {
		fmt.Fprintf(w, "Cmd: %s\n", j.Cmd)
	}
	return nil
}
