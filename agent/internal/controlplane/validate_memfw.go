package controlplane

import (
	"errors"
	"strings"

	"homelab-agent/internal/auth"
)

func validateCandidateRelPath(raw string) error {
	p := strings.TrimSpace(raw)
	if p == "" || len(p) > 300 {
		return errors.New("relativePath (1-300 chars) is required")
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, "\\") || strings.Contains(p, "\x00") || strings.Contains(p, "..") {
		return errors.New("invalid candidate relativePath")
	}
	if !strings.HasPrefix(p, "_candidates/") || !strings.HasSuffix(strings.ToLower(p), ".md") {
		return errors.New("relativePath must be a .md file under _candidates/")
	}
	return nil
}

func validateCandidateRelPathsArg(args map[string]any) error {
	if rawList, hasList := args["relativePaths"]; hasList {
		arr, ok := rawList.([]any)
		if !ok || len(arr) == 0 || len(arr) > 50 {
			return errors.New("relativePaths must be a list of 1-50 candidate paths")
		}
		for _, item := range arr {
			s, ok := item.(string)
			if !ok {
				return errors.New("relativePaths must contain strings")
			}
			if err := validateCandidateRelPath(s); err != nil {
				return err
			}
		}
		return nil
	}
	return validateCandidateRelPath(strArg(args, "relativePath"))
}

func memfwSpecs() []ActionSpec {
	return []ActionSpec{
		{
			Name: "memfw.overview", Tier: "L0", Scope: auth.ScopeRead, Capability: "memfw",
			Description: "Inspect memfw vault summary, layer/tier counts, candidate queues (remember/nightly/approved/rejected), and conversation store metrics",
			TimeoutSec:  40,
		},
		{
			Name: "memfw.candidates_list", Tier: "L0", Scope: auth.ScopeRead, Capability: "memfw",
			Description: "List memfw staged candidates by category (remember, nightly, approved, rejected) with conflict suggestions and signal counts",
			TimeoutSec:  25,
			validate: func(args map[string]any) error {
				cat := strings.ToLower(strArg(args, "category"))
				if cat != "" && cat != "remember" && cat != "nightly" && cat != "approved" && cat != "rejected" {
					return errors.New("category must be one of remember, nightly, approved, rejected")
				}
				return nil
			},
		},
		{
			Name: "memfw.candidate_preview", Tier: "L0", Scope: auth.ScopeRead, Capability: "memfw",
			Description: "Preview a staged memfw candidate via dry-run apply or bounded Markdown inspection",
			TimeoutSec:  30,
			validate: func(args map[string]any) error {
				return validateCandidateRelPath(strArg(args, "relativePath"))
			},
		},
		{
			Name: "memfw.candidate_apply", Tier: "L1", Scope: auth.ScopeOps, Capability: "memfw",
			Description: "Human-confirm and apply one or a batch of staged memfw candidates into the authoritative vault",
			TimeoutSec:  120,
			validate: func(args map[string]any) error {
				return validateCandidateRelPathsArg(args)
			},
		},
		{
			Name: "memfw.candidate_reject", Tier: "L1", Scope: auth.ScopeOps, Capability: "memfw",
			Description: "Losslessly archive one, a batch of staged candidates, or all 0-signal empty nightly digests to _candidates/rejected/",
			TimeoutSec:  40,
			validate: func(args map[string]any) error {
				bulk, _ := args["bulkEmptyNightly"].(bool)
				if bulk {
					return nil
				}
				return validateCandidateRelPathsArg(args)
			},
		},
		{
			Name: "memfw.search", Tier: "L0", Scope: auth.ScopeRead, Capability: "memfw",
			Description: "Search or browse authoritative memfw memories by query and layer",
			TimeoutSec:  40,
			validate: func(args map[string]any) error {
				if len(strArg(args, "query")) > 160 {
					return errors.New("query too long")
				}
				layer := strings.ToLower(strArg(args, "layer"))
				if layer != "" && layer != "all" && layer != "current" && layer != "consolidated" && layer != "anchor" {
					return errors.New("layer must be all, current, consolidated, or anchor")
				}
				return nil
			},
		},
		{
			Name: "memfw.show", Tier: "L0", Scope: auth.ScopeRead, Capability: "memfw",
			Description: "Read a single authoritative memfw memory by ID with full Markdown body and metadata",
			TimeoutSec:  30,
			validate: func(args map[string]any) error {
				id := strArg(args, "memoryId")
				if id == "" || len(id) > 80 || !safeTokenRe.MatchString(id) {
					return errors.New("valid memoryId is required")
				}
				return nil
			},
		},
		{
			Name: "memfw.add", Tier: "L1", Scope: auth.ScopeOps, Capability: "memfw",
			Description: "Create a new human-authored memory directly in the authoritative memfw vault",
			TimeoutSec:  35,
			validate: func(args map[string]any) error {
				title := strArg(args, "title")
				body := strArg(args, "body")
				if title == "" || len(title) > 160 {
					return errors.New("title (1-160 chars) is required")
				}
				if body == "" || len(body) > 12000 {
					return errors.New("body (1-12000 chars) is required")
				}
				layer := strings.ToLower(strArg(args, "layer"))
				if layer != "" && layer != "current" && layer != "consolidated" && layer != "anchor" {
					return errors.New("layer must be current, consolidated, or anchor")
				}
				return nil
			},
		},
		{
			Name: "memfw.layer_set", Tier: "L1", Scope: auth.ScopeOps, Capability: "memfw",
			Description: "Move an authoritative memfw memory between current, consolidated, and anchor layers",
			TimeoutSec:  35,
			validate: func(args map[string]any) error {
				id := strArg(args, "memoryId")
				if id == "" || len(id) > 80 || !safeTokenRe.MatchString(id) {
					return errors.New("valid memoryId is required")
				}
				layer := strings.ToLower(strArg(args, "layer"))
				if layer != "current" && layer != "consolidated" && layer != "anchor" {
					return errors.New("layer must be current, consolidated, or anchor")
				}
				return nil
			},
		},
		{
			Name: "memfw.dream_run", Tier: "L1", Scope: auth.ScopeOps, Capability: "memfw",
			Description: "Trigger memfw offline consolidation (dream) or expire >30d staged candidates",
			TimeoutSec:  90,
			validate: func(args map[string]any) error {
				mode := strings.ToLower(strArg(args, "mode"))
				if mode != "" && mode != "dream" && mode != "expire" {
					return errors.New("mode must be dream or expire")
				}
				return nil
			},
		},
	}
}
