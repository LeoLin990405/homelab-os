package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRecallAIAssetsHybridAndLexicalFallback(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	store := &AIAssetsStore{nodes: make(map[string]AIAssetsNodeSnapshot)}
	_, err := store.Ingest(dir, AIAssetsNodeSnapshot{
		NodeID: "m5", HostName: "MacBook Pro M5", OS: "macos",
		MCPs: []AIAssetMCPEntry{
			{Name: "ocr", Client: "claude", Transport: "stdio", Enabled: true, BinaryOK: true},
			{Name: "memfw", Client: "claude", Transport: "stdio", Enabled: true, BinaryOK: true},
			{Name: "crossdesk", Client: "claude", Transport: "stdio", Enabled: true, BinaryOK: true},
		},
		Skills: []AIAssetSkillEntry{
			{Name: "homelab-compute-offload", Description: "把重型编译和测试分流到全网空闲机 flash/m4a，防止 M5 过载", SHA256: "1111", Canonical: true, Clients: []string{"claude", "gemini"}},
			{Name: "ego-browser", Description: "使用 Ego-lite 浏览器抓取网页、填写表单和登录态操作", SHA256: "2222", Canonical: true, Clients: []string{"claude", "gemini"}},
			{Name: "empty-skill", Description: "", SHA256: "3333", Canonical: true, Clients: []string{"claude"}},
		},
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	snap := store.Snapshot(dir, now.Add(time.Second))

	// 1. Mock bge-m3 embedder returning orthogonal semantic vectors by topic.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		vecs := make([][]float32, len(body.Input))
		for i, txt := range body.Input {
			low := strings.ToLower(txt)
			switch {
			case strings.Contains(low, "ocr") || strings.Contains(low, "pdf") || strings.Contains(low, "扫描"):
				vecs[i] = []float32{0.95, 0.1, 0.05, 0.0}
			case strings.Contains(low, "编译") || strings.Contains(low, "分流") || strings.Contains(low, "offload"):
				vecs[i] = []float32{0.05, 0.95, 0.1, 0.0}
			case strings.Contains(low, "网页") || strings.Contains(low, "browser") || strings.Contains(low, "ego"):
				vecs[i] = []float32{0.0, 0.1, 0.95, 0.05}
			default:
				vecs[i] = []float32{0.1, 0.1, 0.1, 0.9}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": vecs})
	}))
	defer srv.Close()

	// Reset global cache cleanly for test isolation.
	globalAIRecallCache.mu.Lock()
	globalAIRecallCache.loaded = ""
	globalAIRecallCache.entries = make(map[string]cachedEmbedEntry)
	globalAIRecallCache.mu.Unlock()

	res, err := RecallAIAssets(context.Background(), dir, snap, AIAssetsRecallRequest{
		Query: "帮我解析一份扫描版 PDF 文档识别成文字",
		Kind:  "all",
		TopK:  3,
	}, srv.URL)
	if err != nil {
		t.Fatalf("RecallAIAssets hybrid failed: %v", err)
	}
	if res.Mode != "hybrid_bge_m3" || len(res.Hits) == 0 || res.Hits[0].Name != "ocr" || res.Hits[0].Kind != "mcp" {
		t.Fatalf("expected top hit ocr (mcp) in hybrid mode, got mode=%s hits=%+v", res.Mode, res.Hits)
	}
	if len(res.WeakDescSkills) != 1 || res.WeakDescSkills[0] != "empty-skill" {
		t.Fatalf("expected empty-skill flagged in WeakDescSkills, got %v", res.WeakDescSkills)
	}

	// 2. Verify lexical fallback when embedder is unreachable.
	resLex, err := RecallAIAssets(context.Background(), dir, snap, AIAssetsRecallRequest{
		Query: "把编译和测试分流到空闲机器",
		Kind:  "skill",
		TopK:  3,
	}, "http://127.0.0.1:1")
	if err != nil {
		t.Fatalf("RecallAIAssets fallback failed: %v", err)
	}
	if resLex.Mode != "lexical_fallback" || len(resLex.Hits) == 0 || resLex.Hits[0].Name != "homelab-compute-offload" {
		t.Fatalf("expected homelab-compute-offload in lexical fallback, got mode=%s hits=%+v", resLex.Mode, resLex.Hits)
	}
}
