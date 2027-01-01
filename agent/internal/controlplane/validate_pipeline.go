package controlplane

import (
	"errors"
	"regexp"
	"strings"

	"homelab-agent/internal/auth"
)

var (
	safePipelineStagesRe = regexp.MustCompile(`^[a-zA-Z0-9._,-]{1,128}$`)
	safePipelineRunIDRe  = regexp.MustCompile(`^pipe_[a-zA-Z0-9_-]{6,64}$`)
)

func optionalBoolArg(args map[string]any, key string) error {
	if args == nil {
		return nil
	}
	v, ok := args[key]
	if !ok || v == nil {
		return nil
	}
	if _, isBool := v.(bool); !isBool {
		return errors.New(key + " must be a boolean")
	}
	return nil
}

func validatePipelineDir(raw string) error {
	d := strings.TrimSpace(raw)
	if d == "" {
		return errors.New("dir is required")
	}
	if len(d) > 256 {
		return errors.New("dir exceeds 256 characters")
	}
	if !strings.HasPrefix(d, "/") && !strings.HasPrefix(d, "~/") {
		return errors.New("dir must be an absolute path or start with ~/")
	}
	if strings.Contains(d, "..") || strings.ContainsAny(d, "\x00\n\r;&|$`") {
		return errors.New("dir contains forbidden path traversal or shell characters")
	}
	if !safeCwdRe.MatchString(d) {
		return errors.New("dir contains unsupported characters")
	}
	return nil
}

func pipelineSpecs() []ActionSpec {
	return []ActionSpec{
		{
			Name:        "pipeline.run",
			Tier:        "L1",
			Scope:       auth.ScopeOps,
			Capability:  "pipeline",
			Description: "Run parallel multi-node compile & local CI/CD pipeline across N100-scheduled Linux nodes (leo-03/leo-01/leo-02/flash)",
			TimeoutSec:  300,
			validate: func(args map[string]any) error {
				if err := validatePipelineDir(strArg(args, "dir")); err != nil {
					return err
				}
				if repo := strArg(args, "repo"); repo != "" && !safeIDRe.MatchString(repo) {
					return errors.New("invalid repo identifier")
				}
				if stages := strArg(args, "stages"); stages != "" && !safePipelineStagesRe.MatchString(stages) {
					return errors.New("invalid stages list")
				}
				if mp, ok := intArg(args, "maxParallel"); ok && (mp < 1 || mp > 4) {
					return errors.New("maxParallel must be between 1 and 4")
				}
				for _, k := range []string{"wake", "sleepAfter", "push", "dryRun", "async"} {
					if err := optionalBoolArg(args, k); err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			Name:        "pipeline.status",
			Tier:        "L0",
			Scope:       auth.ScopeRead,
			Capability:  "pipeline",
			Description: "Inspect recent or in-flight HomeLab parallel CI/CD pipeline runs and per-node stage results",
			TimeoutSec:  15,
			validate: func(args map[string]any) error {
				if rid := strArg(args, "runId"); rid != "" && !safePipelineRunIDRe.MatchString(rid) {
					return errors.New("invalid runId format")
				}
				if lim, ok := intArg(args, "limit"); ok && (lim < 1 || lim > 30) {
					return errors.New("limit must be between 1 and 30")
				}
				return nil
			},
		},
		{
			Name:        "pipeline.flash",
			Tier:        "L1",
			Scope:       auth.ScopeOps,
			Capability:  "pipeline",
			Description: "Dispatch a prompt or check status across Leo's 4 Omarchy domestic Flash AI workers (a1706/qwen, a1398/kimi, a1278/dsh, nucbox/mcode)",
			TimeoutSec:  180,
			validate: func(args map[string]any) error {
				op := strings.ToLower(strArg(args, "op"))
				if op == "" {
					op = "status"
				}
				if op != "status" && op != "run" {
					return errors.New("op must be status or run")
				}
				if node := strings.ToLower(strArg(args, "node")); node != "" {
					for _, part := range strings.Split(node, ",") {
						switch strings.TrimSpace(part) {
						case "all", "a1706", "a1398", "a1278", "nucbox":
						default:
							return errors.New("invalid flash node (allowed: all, a1706, a1398, a1278, nucbox)")
						}
					}
				}
				if op == "run" {
					p := strArg(args, "prompt")
					if p == "" || len(p) > 4000 {
						return errors.New("prompt is required (1..4000 chars) when op=run")
					}
				}
				if err := optionalBoolArg(args, "exec"); err != nil {
					return err
				}
				if ts, ok := intArg(args, "timeoutSec"); ok && (ts < 10 || ts > 150) {
					return errors.New("timeoutSec must be between 10 and 150")
				}
				return nil
			},
		},
	}
}
