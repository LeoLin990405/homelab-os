package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestResolveCandidatePathConfinement(t *testing.T) {
	vault := t.TempDir()
	remDir := filepath.Join(vault, "_candidates", "remember")
	if err := os.MkdirAll(remDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(remDir, "cand1.md")
	if err := os.WriteFile(f, []byte("# ok\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	abs, rel, err := resolveCandidatePath(vault, "_candidates/remember/cand1.md")
	if err != nil || abs != f || rel != "_candidates/remember/cand1.md" {
		t.Fatalf("expected valid path, got abs=%q rel=%q err=%v", abs, rel, err)
	}

	for _, bad := range []string{
		"",
		"../vault.yaml",
		"_candidates/../vault.yaml",
		"/etc/passwd",
		"_candidates/remember/not-md.txt",
		"memories/abc.md",
	} {
		if _, _, err := resolveCandidatePath(vault, bad); err == nil {
			t.Fatalf("expected rejection for %q", bad)
		}
	}
}

func TestMemfwCandidateRejectLosslessAndBulkEmptyNightly(t *testing.T) {
	vault := t.TempDir()
	remDir := filepath.Join(vault, "_candidates", "remember")
	nightlyDir := filepath.Join(vault, "_candidates", "nightly")
	_ = os.MkdirAll(remDir, 0o755)
	_ = os.MkdirAll(nightlyDir, 0o755)

	_ = os.WriteFile(filepath.Join(remDir, "c1.md"), []byte("---\ntitle: test\n---\nbody\n"), 0o644)
	_ = os.WriteFile(filepath.Join(nightlyDir, "empty.md"), []byte("# Nightly\n## preference signals (0)\n## goal signals (0)\n"), 0o644)
	_ = os.WriteFile(filepath.Join(nightlyDir, "has_signal.md"), []byte("# Nightly\n## preference signals (2)\n- item\n"), 0o644)

	res, err := execMemfwCandidateReject(context.Background(), vault, map[string]any{"relativePath": "_candidates/remember/c1.md"})
	if err != nil {
		t.Fatalf("reject single failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(vault, "_candidates", "rejected", "remember", "c1.md")); err != nil {
		t.Fatalf("expected archived file in rejected/remember: %v", err)
	}
	_ = res

	bulkRes, err := execMemfwCandidateReject(context.Background(), vault, map[string]any{"bulkEmptyNightly": true})
	if err != nil {
		t.Fatalf("bulk empty nightly failed: %v", err)
	}
	m := bulkRes.(map[string]any)
	if m["moved"].(int) != 1 {
		t.Fatalf("expected 1 empty nightly moved, got %v", m["moved"])
	}
	if _, err := os.Stat(filepath.Join(nightlyDir, "has_signal.md")); err != nil {
		t.Fatalf("expected non-empty nightly to remain untouched: %v", err)
	}
}

func TestRememberCandidateFastParserSeparatesApplied(t *testing.T) {
	vault := t.TempDir()
	remDir := filepath.Join(vault, "_candidates", "remember")
	_ = os.MkdirAll(remDir, 0o755)

	pendingMD := `---
title: "Pending Candidate"
tags:
- "homelab"
- "storage"
created_at: "2026-12-27T15:00:00+00:00"
suggestions:
- memory_id: "abc123"
  title: "existing doc"
  kind: "conflicts"
  score: 0.02
---

Pending body text.
`
	appliedMD := `---
title: "Applied Candidate"
tags:
- "memfw"
created_at: "2026-12-25T05:12:49+00:00"
applied: true
applied_memory_id: 7f31621a-8744-4631-b0b2-f264d8647155
status: applied
---

Already applied body.
`
	_ = os.WriteFile(filepath.Join(remDir, "p1.md"), []byte(pendingMD), 0o644)
	_ = os.WriteFile(filepath.Join(remDir, "a1.md"), []byte(appliedMD), 0o644)

	remRes, err := execMemfwCandidatesList(vault, map[string]any{"category": "remember"})
	if err != nil {
		t.Fatalf("remember list failed: %v", err)
	}
	remMap := remRes.(map[string]any)
	counts := remMap["counts"].(map[string]int)
	if counts["remember"] != 1 || counts["approved"] != 1 {
		t.Fatalf("expected counts remember=1 approved=1, got %+v", counts)
	}
	remItems := remMap["items"].([]map[string]any)
	if len(remItems) != 1 || remItems[0]["title"] != "Pending Candidate" {
		t.Fatalf("unexpected pending items: %+v", remItems)
	}
	sugs := remItems[0]["suggestions"].([]map[string]any)
	if len(sugs) != 1 || sugs[0]["memory_id"] != "abc123" {
		t.Fatalf("expected parsed suggestion, got %+v", sugs)
	}

	appRes, err := execMemfwCandidatesList(vault, map[string]any{"category": "approved"})
	if err != nil {
		t.Fatalf("approved list failed: %v", err)
	}
	appItems := appRes.(map[string]any)["items"].([]map[string]any)
	if len(appItems) != 1 || appItems[0]["applied_memory_id"] != "7f31621a-8744-4631-b0b2-f264d8647155" {
		t.Fatalf("expected applied candidate in approved list, got %+v", appItems)
	}
}

func TestMemfwCandidateBatchReject(t *testing.T) {
	vault := t.TempDir()
	remDir := filepath.Join(vault, "_candidates", "remember")
	_ = os.MkdirAll(remDir, 0o755)
	_ = os.WriteFile(filepath.Join(remDir, "b1.md"), []byte("---\ntitle: b1\n---\nbody1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(remDir, "b2.md"), []byte("---\ntitle: b2\n---\nbody2\n"), 0o644)

	res, err := execMemfwCandidateReject(context.Background(), vault, map[string]any{
		"relativePaths": []any{"_candidates/remember/b1.md", "_candidates/remember/b2.md"},
	})
	if err != nil {
		t.Fatalf("batch reject failed: %v", err)
	}
	m := res.(map[string]any)
	if m["moved"].(int) != 2 || m["failedCount"].(int) != 0 {
		t.Fatalf("expected moved=2 failedCount=0, got %+v", m)
	}
	for _, name := range []string{"b1.md", "b2.md"} {
		if _, err := os.Stat(filepath.Join(vault, "_candidates", "rejected", "remember", name)); err != nil {
			t.Fatalf("expected %s in rejected/remember: %v", name, err)
		}
	}
}
