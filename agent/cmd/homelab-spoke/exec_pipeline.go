package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func resolveConfinedHomeDir(raw string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return "", errors.New("unable to resolve spoke home directory")
	}
	homeClean := filepath.Clean(home)
	p := strings.TrimSpace(raw)
	if strings.HasPrefix(p, "~/") {
		p = filepath.Join(homeClean, strings.TrimPrefix(p, "~/"))
	}
	cleaned := filepath.Clean(p)
	if cleaned != homeClean && !strings.HasPrefix(cleaned, homeClean+string(os.PathSeparator)) {
		return "", errors.New("pipeline dir must reside under the spoke user's home directory")
	}
	resolved, err := filepath.EvalSymlinks(cleaned)
	if err != nil {
		return "", fmt.Errorf("pipeline dir not accessible: %w", err)
	}
	homeResolved, err := filepath.EvalSymlinks(homeClean)
	if err == nil && resolved != homeResolved && !strings.HasPrefix(resolved, homeResolved+string(os.PathSeparator)) {
		return "", errors.New("pipeline dir symlink escapes home directory")
	}
	st, err := os.Stat(resolved)
	if err != nil || !st.IsDir() {
		return "", errors.New("pipeline dir is not an existing directory")
	}
	return resolved, nil
}

func (c spokeConfig) execFlashDispatch(ctx context.Context, args map[string]any) (any, error) {
	bin := findHomeTool("bin/homelab-flash")
	if bin == "" {
		return nil, errors.New("homelab-flash CLI not installed on this spoke")
	}
	op := strings.ToLower(strField(args, "op"))
	if op == "" {
		op = "status"
	}
	var cmdArgs []string
	switch op {
	case "status":
		cmdArgs = []string{"status", "--json"}
	case "run":
		node := strings.ToLower(strField(args, "node"))
		if node == "" {
			node = "all"
		}
		prompt := strField(args, "prompt")
		if prompt == "" {
			return nil, errors.New("prompt is required for flash run")
		}
		cmdArgs = []string{"run", "--node", node, "--json"}
		if allowExec, ok := args["exec"].(bool); ok && allowExec {
			cmdArgs = append(cmdArgs, "--exec")
		}
		if ts := int(numField(args, "timeoutSec")); ts >= 10 && ts <= 150 {
			cmdArgs = append(cmdArgs, "--timeout", strconv.Itoa(ts))
		}
		cmdArgs = append(cmdArgs, "--", prompt)
	default:
		return nil, fmt.Errorf("unsupported flash op: %s", op)
	}
	out, runErr := nativeCmdRunner(ctx, bin, cmdArgs...)
	var parsed map[string]any
	if len(out) > 0 && json.Unmarshal(out, &parsed) == nil {
		return parsed, nil
	}
	if runErr != nil {
		return nil, runErr
	}
	return jsonOrRaw(out), nil
}

func (c spokeConfig) execPipelineAction(ctx context.Context, action string, args map[string]any) (any, error) {
	if action == "pipeline.flash" {
		return c.execFlashDispatch(ctx, args)
	}
	bin := findHomeTool("bin/homelab-pipeline")
	if bin == "" {
		return nil, errors.New("homelab-pipeline CLI not installed on this spoke")
	}
	switch action {
	case "pipeline.status":
		cmdArgs := []string{"status", "--json"}
		if rid := strField(args, "runId"); rid != "" {
			cmdArgs = append(cmdArgs, "--run-id", rid)
		}
		if lim := int(numField(args, "limit")); lim >= 1 && lim <= 30 {
			cmdArgs = append(cmdArgs, "--limit", strconv.Itoa(lim))
		}
		out, err := nativeCmdRunner(ctx, bin, cmdArgs...)
		var parsed map[string]any
		if len(out) > 0 && json.Unmarshal(out, &parsed) == nil {
			return parsed, nil
		}
		if err != nil {
			return nil, err
		}
		return jsonOrRaw(out), nil

	case "pipeline.run":
		dir, err := resolveConfinedHomeDir(strField(args, "dir"))
		if err != nil {
			return nil, err
		}
		cmdArgs := []string{"run", "--dir", dir, "--json", "--agent", "mcp-pipeline"}
		if repo := strField(args, "repo"); repo != "" {
			cmdArgs = append(cmdArgs, "--repo", repo)
		}
		if stages := strField(args, "stages"); stages != "" {
			cmdArgs = append(cmdArgs, "--stages", stages)
		}
		if mp := int(numField(args, "maxParallel")); mp >= 1 && mp <= 4 {
			cmdArgs = append(cmdArgs, "--max-parallel", strconv.Itoa(mp))
		}
		if wake, ok := args["wake"].(bool); ok {
			if wake {
				cmdArgs = append(cmdArgs, "--wake")
			} else {
				cmdArgs = append(cmdArgs, "--no-wake")
			}
		}
		if sleepAfter, ok := args["sleepAfter"].(bool); ok && sleepAfter {
			cmdArgs = append(cmdArgs, "--sleep-after")
		}
		if push, ok := args["push"].(bool); ok && push {
			cmdArgs = append(cmdArgs, "--push")
		}
		if dryRun, ok := args["dryRun"].(bool); ok && dryRun {
			cmdArgs = append(cmdArgs, "--dry-run")
		}
		if asyncMode, ok := args["async"].(bool); ok && asyncMode {
			cmdArgs = append(cmdArgs, "--async")
		}
		out, runErr := nativeCmdRunner(ctx, bin, cmdArgs...)
		var parsed map[string]any
		if len(out) > 0 && json.Unmarshal(out, &parsed) == nil {
			// Return structured JSON report even when a CI stage fails so MCP callers get stage details.
			if _, hasRun := parsed["runId"]; hasRun {
				return parsed, nil
			}
			if _, hasStages := parsed["stages"]; hasStages {
				return parsed, nil
			}
			if runErr != nil {
				if msg, ok := parsed["error"].(string); ok && strings.TrimSpace(msg) != "" {
					return parsed, errors.New(msg)
				}
				return parsed, runErr
			}
			return parsed, nil
		}
		if runErr != nil {
			return nil, runErr
		}
		return jsonOrRaw(out), nil
	default:
		return nil, fmt.Errorf("unsupported pipeline action: %s", action)
	}
}
