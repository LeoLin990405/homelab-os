package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"homelab-agent/internal/auth"
	"homelab-agent/internal/config"
	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/triage"
)

func TestV2AITriageRulesFallbackAndLLMSanitization(t *testing.T) {
	site := config.Default()
	site.ControlPlane = &config.ControlPlaneConfig{BlockedHosts: []string{"isolated-host"}}
	site.Normalize()
	syncControlPlanePolicy(site)
	t.Cleanup(func() { cp.SetPolicy(nil, nil) })

	a := &Agent{}
	a.life.site = site
	h := servicesRoutes{a: a}

	// 1. Read-only token denied (requires admin or ScopeOps)
	readTok := &auth.TokenInfo{ID: "tok_r", Name: "Reader", Scopes: []string{auth.ScopeRead}}
	req := httptest.NewRequest(http.MethodPost, "/api/v2/ai/triage", bytes.NewBufferString(`{"host":"k3s-1"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Reader", Token: readTok}))
	rec := httptest.NewRecorder()
	h.handleV2AITriage(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read token want 403, got %d", rec.Code)
	}

	// 2. Blocked host rejected
	opsTok := &auth.TokenInfo{ID: "tok_o", Name: "Ops", Scopes: []string{auth.ScopeOps}}
	req = httptest.NewRequest(http.MethodPost, "/api/v2/ai/triage", bytes.NewBufferString(`{"host":"isolated-host"}`))
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	rec = httptest.NewRecorder()
	h.handleV2AITriage(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("blocked host want 400, got %d", rec.Code)
	}

	// 3. Spoke ActionBus roundtrip -> deterministic rules engine produces safe L1/L2 recommendations
	bus := a.actionBus()
	bus.Heartbeat("mac-1", []string{"ops"})
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()

	go func() {
		for i := 0; i < 2; i++ {
			job := bus.Poll(ctx, "mac-1", []string{"ops"}, 2*time.Second)
			if job == nil {
				return
			}
			switch job.Action {
			case "machine.memory_inspect":
				_ = bus.Complete(job.ID, "mac-1", true, json.RawMessage(`{"host":"k3s-1","os":"linux","totalGb":32,"usedGb":29.5,"availGb":2.5,"swapUsedGb":3.0,"swapTotalGb":4.0,"pressure":"high","oomEvents":1,"topMemProcs":[{"pid":9001,"name":"worker","rssMb":4096,"memPct":12.8,"cmd":"worker"}],"ollamaLoaded":[{"name":"qwen2.5:14b","size":"9.2 GB","processor":"100% GPU","until":"5m"}]}`), "")
			case "machine.storage_inspect":
				_ = bus.Complete(job.ID, "mac-1", true, json.RawMessage(`{"host":"k3s-1","os":"linux","mounts":[{"mount":"/","fs":"/dev/sda1","totalGb":100,"usedGb":92,"availGb":8,"usedPct":92}],"caches":[{"target":"go_build","label":"Go Build Cache","path":"/root/.cache/go-build","sizeMb":850,"safeAuto":true,"note":"Regenerable"}]}`), "")
			}
		}
	}()

	req = httptest.NewRequest(http.MethodPost, "/api/v2/ai/triage", bytes.NewBufferString(`{"host":"k3s-1","focus":"all"}`)).WithContext(ctx)
	req = req.WithContext(auth.WithDecision(req.Context(), auth.Decision{Authenticated: true, Method: "token", Label: "Ops", Token: opsTok}))
	rec = httptest.NewRecorder()
	h.handleV2AITriage(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("triage want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var out triage.Response
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode triage response: %v", err)
	}
	if out.Engine != "rules" || out.Severity != "critical" || len(out.Findings) < 3 || len(out.Recommendations) < 3 {
		t.Fatalf("unexpected rule triage output: %+v", out)
	}

	// 4. LLM enrichment sanitizes recommendations (drops disallowed action & arbitrary cache path)
	llmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		payload := map[string]any{
			"choices": []map[string]any{{
				"message": map[string]any{
					"content": `{"severity":"critical","summary":"LLM detected OOM pressure","findings":[{"category":"memory","severity":"critical","title":"OOM","detail":"RAM full"}],"recommendations":[{"id":"r1","title":"Unload","reason":"free RAM","tier":"L1","action":"machine.ollama_unload","args":{"host":"k3s-1","model":"qwen2.5:14b"},"estimatedReclaim":"9.2 GB"},{"id":"bad1","title":"Bad","reason":"x","tier":"L1","action":"machine.cache_clean","args":{"host":"k3s-1","target":"/etc/passwd"}},{"id":"bad2","title":"Bad2","reason":"x","tier":"L1","action":"shell.exec","args":{"cmd":"rm -rf /"}}]}`,
				},
			}},
		}
		_ = json.NewEncoder(w).Encode(payload)
	}))
	defer llmSrv.Close()

	enriched := triage.EnrichWithLLM(context.Background(), &config.AIConfig{
		Provider: "openai", BaseURL: llmSrv.URL, Model: "test-model", TimeoutSec: 5,
	}, out, llmSrv.Client())
	if enriched.Engine != "llm" || enriched.Model != "test-model" || len(enriched.Recommendations) != 1 || enriched.Recommendations[0].Action != "machine.ollama_unload" {
		t.Fatalf("unexpected sanitized LLM triage output: %+v", enriched)
	}
}
