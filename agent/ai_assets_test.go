package main

import (
	"testing"
	"time"

	"homelab-agent/internal/mcp"
)

func TestAIAssetsStoreIngestAndDriftMatrix(t *testing.T) {
	dir := t.TempDir()
	store := &AIAssetsStore{nodes: make(map[string]AIAssetsNodeSnapshot)}
	now := time.Now()

	// Ingest M5 baseline
	_, err := store.Ingest(dir, AIAssetsNodeSnapshot{
		NodeID:   "m5",
		HostName: "MacBook Pro M5",
		OS:       "macos",
		MCPs: []AIAssetMCPEntry{
			{Name: "memfw", Client: "claude", Transport: "stdio", Enabled: true, BinaryOK: true, EnvKeys: []string{"MEMFW_APP"}, HasSecrets: true},
			{Name: "remote-api", Client: "claude", Transport: "http", Enabled: true, BinaryOK: true, URL: "https://example.com/mcp?token=secret123"},
		},
		Skills: []AIAssetSkillEntry{
			{Name: "homelab-ops", Description: "ops guide", SHA256: "aaaa1111", Canonical: true, Clients: []string{"claude", "gemini"}},
			{Name: "remote-shell-safety", Description: "shell safety", SHA256: "bbbb2222", Canonical: true, Clients: []string{"claude"}},
		},
		Plugins: []AIAssetPluginEntry{
			{Name: "cloudflare", SkillCount: 5, HasMCP: true},
		},
	}, now)
	if err != nil {
		t.Fatalf("ingest m5 failed: %v", err)
	}

	// Ingest M4a with one drifted skill, one missing skill, one extra skill, one broken MCP
	_, err = store.Ingest(dir, AIAssetsNodeSnapshot{
		NodeID:   "m4a",
		HostName: "Mac mini M4a",
		OS:       "macos",
		MCPs: []AIAssetMCPEntry{
			{Name: "node_repl", Client: "codex", Transport: "stdio", Enabled: true, BinaryOK: false},
		},
		Skills: []AIAssetSkillEntry{
			{Name: "homelab-ops", SHA256: "cccc3333", Canonical: true, Clients: []string{"claude"}},
			{Name: "m4a-only-skill", SHA256: "dddd4444", Canonical: true, Clients: []string{"claude"}},
		},
	}, now)
	if err != nil {
		t.Fatalf("ingest m4a failed: %v", err)
	}

	snap := store.Snapshot(dir, now.Add(5*time.Second))
	if !snap.OK || snap.Summary.TotalNodes != 2 || snap.Summary.OnlineNodes != 2 {
		t.Fatalf("unexpected summary: %+v", snap.Summary)
	}
	if snap.Summary.BaselineNodeID != "m5" {
		t.Fatalf("expected baseline m5, got %s", snap.Summary.BaselineNodeID)
	}
	if snap.Summary.BrokenMCPs != 1 || snap.Summary.DriftedSkills != 1 || snap.Summary.MissingSkills != 1 {
		t.Fatalf("unexpected drift/broken counts: %+v", snap.Summary)
	}

	// Verify defensive URL query stripping
	for _, n := range snap.Nodes {
		if n.NodeID == "m5" {
			for _, m := range n.MCPs {
				if m.Name == "remote-api" && m.URL != "https://example.com/mcp?***" {
					t.Fatalf("expected URL query stripped, got %q", m.URL)
				}
			}
		}
	}

	// Verify skill statuses
	bySkill := make(map[string]AISkillCatalogRow)
	for _, r := range snap.SkillCatalog {
		bySkill[r.Name] = r
	}
	if bySkill["homelab-ops"].Nodes["m4a"].Status != "drifted" {
		t.Fatalf("expected homelab-ops drifted on m4a, got %+v", bySkill["homelab-ops"].Nodes["m4a"])
	}
	if bySkill["remote-shell-safety"].Nodes["m4a"].Status != "missing" {
		t.Fatalf("expected remote-shell-safety missing on m4a, got %+v", bySkill["remote-shell-safety"].Nodes["m4a"])
	}
	if bySkill["m4a-only-skill"].Nodes["m4a"].Status != "extra" {
		t.Fatalf("expected m4a-only-skill extra on m4a, got %+v", bySkill["m4a-only-skill"].Nodes["m4a"])
	}

	// Offline/stale nodes with broken MCPs and non-AI online nodes (0 MCPs & 0 skills)
	// must not inflate the live summary error/drift/missing counts.
	_, _ = store.Ingest(dir, AIAssetsNodeSnapshot{
		NodeID: "leo-03", HostName: "leo-03", TTLSec: 60,
		MCPs: []AIAssetMCPEntry{{Name: "old_broken", Client: "codex", Enabled: true, BinaryOK: false}},
	}, now.Add(-10*time.Minute))
	_, _ = store.Ingest(dir, AIAssetsNodeSnapshot{
		NodeID: "n305", HostName: "Win11 N305", TTLSec: 600,
	}, now)
	snap2 := store.Snapshot(dir, now.Add(5*time.Second))
	if snap2.Summary.BrokenMCPs != 1 || snap2.Summary.DriftedSkills != 1 || snap2.Summary.MissingSkills != 1 {
		t.Fatalf("expected stale/non-AI nodes excluded from live summary, got %+v", snap2.Summary)
	}
}

func TestBuildAIAssetsCLIArgsValidation(t *testing.T) {
	tr := true
	cmd, err := buildAIAssetsCLIArgs(mcp.AIAssetsActionRequest{
		Action:  "toggle_mcp",
		Host:    "m5",
		Client:  "claude",
		Name:    "homelab-os",
		Enabled: &tr,
	})
	if err != nil || cmd != "~/bin/homelab-ai-assets toggle-mcp --host m5 --client claude --name homelab-os --enabled true" {
		t.Fatalf("unexpected toggle_mcp cmd: %q err=%v", cmd, err)
	}

	// Reject shell injection attempts
	for _, bad := range []mcp.AIAssetsActionRequest{
		{Action: "toggle_mcp", Host: "m5;rm -rf /", Client: "claude", Name: "memfw", Enabled: &tr},
		{Action: "toggle_mcp", Host: "m5", Client: "claude", Name: "memfw;id", Enabled: &tr},
		{Action: "sync_skill", TargetHost: "m5", Name: "homelab-ops"},
		{Action: "sync_skill", TargetHost: "m4a", Name: "../etc/passwd"},
		{Action: "toggle_skill", Host: "m4a", Client: "canonical", Name: "homelab-ops", Enabled: &tr},
	} {
		if got, err := buildAIAssetsCLIArgs(bad); err == nil {
			t.Fatalf("expected error for invalid request %+v, got cmd %q", bad, got)
		}
	}
}
