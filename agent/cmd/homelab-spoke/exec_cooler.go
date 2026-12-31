package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

var allowedCoolerModes = []string{
	"conservative",
	"strong",
	"const",
	"weak",
	"3stage-conservative",
	"3stage-strong",
}

func coolerFloatField(args map[string]any, key string) (float64, bool) {
	if args == nil {
		return 0, false
	}
	switch v := args[key].(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	default:
		return 0, false
	}
}

func (c spokeConfig) execCoolerControl(ctx context.Context, args map[string]any) (any, error) {
	bin := findHomeTool("bin/homelab-cooler")
	if bin == "" {
		return nil, errors.New("homelab-cooler CLI not installed on this spoke")
	}
	op := strings.ToLower(strings.TrimSpace(strField(args, "op")))
	if op == "" {
		op = "status"
	}

	var cmdArgs []string
	switch op {
	case "status":
		cmdArgs = []string{"status", "--json"}
	case "ensure":
		cmdArgs = []string{"ensure", "--json"}
	case "restart":
		cmdArgs = []string{"restart", "--json"}
	case "mode":
		mode := strings.ToLower(strings.TrimSpace(strField(args, "mode")))
		if !slices.Contains(allowedCoolerModes, mode) {
			return nil, fmt.Errorf("unsupported cooler mode: %q", mode)
		}
		cmdArgs = []string{"mode", mode, "--json"}
	case "synergy":
		preset := strings.ToLower(strings.TrimSpace(strField(args, "mode")))
		if !slices.Contains([]string{"eco", "boost", "max", "auto"}, preset) {
			return nil, fmt.Errorf("unsupported cooler synergy preset: %q", preset)
		}
		cmdArgs = []string{"synergy", preset, "--json"}
		if ttl, ok := coolerFloatField(args, "ttlMin"); ok && ttl >= 5 && ttl <= 120 {
			cmdArgs = append(cmdArgs, "--ttl", fmt.Sprintf("%d", int(ttl)))
		}
	case "policy":
		cmdArgs = []string{"policy", "--json"}
		if v, ok := args["autoEnabled"].(bool); ok {
			if v {
				cmdArgs = append(cmdArgs, "--auto", "on")
			} else {
				cmdArgs = append(cmdArgs, "--auto", "off")
			}
		}
		if v, ok := args["fanLinkEnabled"].(bool); ok {
			if v {
				cmdArgs = append(cmdArgs, "--fan-link", "on")
			} else {
				cmdArgs = append(cmdArgs, "--fan-link", "off")
			}
		}
		if v, ok := coolerFloatField(args, "boostTempC"); ok && v >= 52 && v <= 90 {
			cmdArgs = append(cmdArgs, "--boost-temp", fmt.Sprintf("%.1f", v))
		}
		if v, ok := coolerFloatField(args, "maxTempC"); ok && v >= 60 && v <= 96 {
			cmdArgs = append(cmdArgs, "--max-temp", fmt.Sprintf("%.1f", v))
		}
		if v, ok := coolerFloatField(args, "cooldownTempC"); ok && v >= 38 && v <= 85 {
			cmdArgs = append(cmdArgs, "--cooldown-temp", fmt.Sprintf("%.1f", v))
		}
		if v, ok := coolerFloatField(args, "boostLoad1"); ok && v >= 2 && v <= 32 {
			cmdArgs = append(cmdArgs, "--boost-load", fmt.Sprintf("%.1f", v))
		}
		if v, ok := coolerFloatField(args, "dewGuardDeltaC"); ok && v >= 4 && v <= 12 {
			cmdArgs = append(cmdArgs, "--dew-delta", fmt.Sprintf("%.1f", v))
		}
		if v, ok := args["clearHold"].(bool); ok && v {
			cmdArgs = append(cmdArgs, "--clear-hold")
		}
	default:
		return nil, fmt.Errorf("unsupported cooler op: %q", op)
	}

	out, err := nativeCmdRunner(ctx, bin, cmdArgs...)
	var parsed map[string]any
	if len(out) > 0 && json.Unmarshal(out, &parsed) == nil {
		if err != nil {
			if msg, ok := parsed["error"].(string); ok && strings.TrimSpace(msg) != "" {
				return parsed, errors.New(msg)
			}
			if msg, ok := parsed["message"].(string); ok && strings.TrimSpace(msg) != "" {
				return parsed, errors.New(msg)
			}
			return parsed, err
		}
		return parsed, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "raw": trimBound(string(out), 512)}, nil
}

func (c spokeConfig) execDisplayControl(ctx context.Context, args map[string]any) (any, error) {
	bin := findHomeTool("bin/m5-screen")
	if bin == "" {
		return nil, errors.New("m5-screen CLI not installed on this spoke")
	}
	op := strings.ToLower(strings.TrimSpace(strField(args, "op")))
	if op == "" {
		op = "status"
	}
	if !slices.Contains([]string{"status", "sleep", "wake", "toggle"}, op) {
		return nil, fmt.Errorf("unsupported display op: %q", op)
	}
	out, err := nativeCmdRunner(ctx, bin, op, "--json")
	var parsed map[string]any
	if len(out) > 0 && json.Unmarshal(out, &parsed) == nil {
		if err != nil {
			return parsed, err
		}
		return parsed, nil
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "raw": trimBound(string(out), 512)}, nil
}
