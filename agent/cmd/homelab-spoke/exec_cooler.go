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
