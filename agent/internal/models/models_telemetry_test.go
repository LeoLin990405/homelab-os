package models

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/incidents"
)

func TestModelMonitorIngestSummaryAndIncidentAutoLifecycle(t *testing.T) {
	tmpDir := t.TempDir()
	store := newModelMonitorStore()
	origBus := incidents.GlobalBus
	incidents.GlobalBus = &incidents.IncidentBus{}
	defer func() { incidents.GlobalBus = origBus }()

	base := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	badSnap := ModelNodeSnapshot{
		NodeID:         "m5",
		HostName:       "MacBook Pro M5",
		OS:             "macos",
		Arch:           "arm64",
		TTLSec:         90,
		MemoryTotalGB:  64,
		MemoryUsedGB:   52,
		MemoryFreePct:  18,
		SwapUsedGB:     2.4,
		MemoryPressure: "normal",
		ThermalState:   "nominal",
		Engines: []ModelEngineInfo{
			{ID: "ollama-11434", Kind: "ollama", Label: "Ollama Local", Port: 11434, Status: "online", LatencyMs: 12, LoadedCount: 1, InstalledCount: 10},
			{ID: "ollama-11444", Kind: "ollama", Label: "Ollama Embed", Port: 11444, Status: "degraded", LatencyMs: 4200, Error: "HTTP 500 on /api/tags"},
		},
		LoadedModels: []LoadedModelInfo{
			{EngineID: "ollama-11434", EngineKind: "ollama", Name: "qwen3.5:9b", VRAMGB: 6.4, Processor: "100% GPU"},
		},
		ActiveCallers: []ModelCallerInfo{
			{AppName: "Blurt 语音听写", PID: 1234, EngineID: "mlx-asr", ModelName: "mlx-qwen3-asr", State: "preload"},
		},
		RecentCalls: []ModelCallEvent{
			{TS: "2026/12/29 - 05:57:13", EngineID: "ollama-11444", Method: "GET", Path: "/api/tags", StatusCode: 500, LatencyMs: 4560},
		},
		Anomalies: []ModelAnomaly{
			{Code: "call_errors", Severity: "warn", EngineID: "ollama-11444", Title: "M5 嵌入引擎连续 500 报错", Summary: "最近 3 次请求返回 HTTP 500"},
		},
	}

	// 1st sample: debounced, not yet promoted to incident.
	r1, err := store.Ingest(tmpDir, badSnap, base)
	if err != nil || !r1.NewNode || r1.ReportedIncidents != 0 {
		t.Fatalf("unexpected 1st ingest: %+v err=%v", r1, err)
	}
	// 2nd consecutive sample: promoted into IncidentBus.
	r2, err := store.Ingest(tmpDir, badSnap, base.Add(10*time.Second))
	if err != nil || r2.NewNode || r2.ReportedIncidents != 1 {
		t.Fatalf("expected 1 reported incident on 2nd confirm, got %+v err=%v", r2, err)
	}

	fleet := store.Snapshot(tmpDir, base.Add(20*time.Second))
	if !fleet.OK || fleet.Summary.OnlineNodes != 1 || fleet.Summary.LoadedModels != 1 || fleet.Summary.TotalVRAMGB != 6.4 || fleet.Summary.RecentErrors != 1 {
		t.Fatalf("unexpected fleet summary: %+v", fleet.Summary)
	}

	// Healthy snapshots: 2 consecutive clears auto-resolve incident.
	okSnap := badSnap
	okSnap.Engines[1].Status = "online"
	okSnap.Engines[1].Error = ""
	okSnap.RecentCalls = nil
	okSnap.Anomalies = nil
	r3, err := store.Ingest(tmpDir, okSnap, base.Add(30*time.Second))
	if err != nil || r3.ResolvedIncidents != 0 {
		t.Fatalf("expected 0 resolved on 1st clear, got %+v err=%v", r3, err)
	}
	r4, err := store.Ingest(tmpDir, okSnap, base.Add(40*time.Second))
	if err != nil || r4.ResolvedIncidents != 1 {
		t.Fatalf("expected 1 resolved on 2nd clear, got %+v err=%v", r4, err)
	}

	// Stale detection after TTL.
	staleSnap := store.Snapshot(tmpDir, base.Add(5*time.Minute))
	if !staleSnap.Nodes[0].Stale || staleSnap.Summary.OnlineNodes != 0 {
		t.Fatalf("expected node stale after TTL, got %+v", staleSnap)
	}
}

func TestEvaluateModelRouteCrossMachineAndFailover(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	policy := defaultModelRoutingPolicy()

	fleet := ModelFleetSnapshot{
		OK: true,
		Nodes: []ModelNodeSnapshot{
			{
				NodeID:         "m5",
				HostName:       "MacBook Pro M5",
				Stale:          false,
				MemoryTotalGB:  128,
				MemoryUsedGB:   62,
				MemoryFreePct:  51,
				SwapUsedGB:     0.5,
				MemoryPressure: "normal",
				ThermalState:   "nominal",
				Engines: []ModelEngineInfo{
					{ID: "omlx-11450", Kind: "omlx", Label: "oMLX 主力推理", Port: 11450, Status: "online"},
					{ID: "llama-omni-19095", Kind: "llamacpp", Label: "MiniCPM-o 多模态常驻", Port: 19095, Status: "online"},
					{ID: "sensenova-8095", Kind: "decision", Label: "SenseNova 决策门禁", Port: 8095, Status: "online"},
					{ID: "ollama-11444", Kind: "ollama", Label: "Ollama 嵌入专用", Port: 11444, Status: "online"},
					{ID: "ollama-11434", Kind: "ollama", Label: "Ollama 本地推理", Port: 11434, Status: "online"},
					{ID: "ocr-mineru", Kind: "ocr", Label: "OCR MinerU (MPS)", Status: "online"},
					{ID: "ocr-paddle", Kind: "ocr", Label: "OCR PaddleOCR (CPU)", Status: "online"},
				},
				GPUBudget: &ModelGPUBudget{
					MaxTotalVRAMGB:         48,
					MaxConcurrentHeavyJobs: 1,
					ReservedTotalGB:        34,
					ActiveVRAMGB:           0,
					AvailableVRAMGB:        48,
					ActiveHeavy:            0,
				},
			},
			{
				NodeID:         "m4a",
				HostName:       "Mac mini M4a",
				Stale:          false,
				MemoryTotalGB:  16,
				MemoryUsedGB:   2.4,
				MemoryFreePct:  85,
				SwapUsedGB:     0,
				MemoryPressure: "normal",
				ThermalState:   "nominal",
				Engines: []ModelEngineInfo{
					{ID: "ollama-11444", Kind: "ollama", Label: "Ollama 嵌入专用", Port: 11444, Status: "online"},
					{ID: "sensenova-8095", Kind: "decision", Label: "SenseNova 决策门禁", Port: 8095, Status: "online"},
				},
			},
		},
	}

	// 1. Embedding and Decision route to M4a 24x7 first, keeping M5 untouched.
	emb := EvaluateModelRoute(ModelRouteRequest{Lane: "embedding"}, fleet, policy, now)
	if !emb.OK || emb.Decision != "local_direct" || emb.Selected == nil || emb.Selected.NodeID != "m4a" {
		t.Fatalf("expected embedding on m4a, got %+v", emb)
	}
	dec := EvaluateModelRoute(ModelRouteRequest{Lane: "decision"}, fleet, policy, now)
	if !dec.OK || dec.Decision != "local_direct" || dec.Selected == nil || dec.Selected.NodeID != "m4a" || dec.Selected.EngineID != "sensenova-8095" {
		t.Fatalf("expected decision on m4a sensenova-8095, got %+v", dec)
	}

	// 2. Heavy reasoning routes to M5 oMLX with sa-gpu-lease command.
	heavy := EvaluateModelRoute(ModelRouteRequest{Lane: "heavy_reasoning", CallerApp: "conductor"}, fleet, policy, now)
	if !heavy.OK || heavy.Decision != "local_direct" || heavy.Selected == nil || heavy.Selected.EngineID != "omlx-11450" || heavy.LeaseCommand == "" {
		t.Fatalf("expected heavy_reasoning on m5 omlx with lease, got %+v", heavy)
	}

	// 3. When M5 heavy slot is busy, heavy_reasoning becomes local_queued.
	fleetBusy := fleet
	fleetBusy.Nodes = append([]ModelNodeSnapshot(nil), fleet.Nodes...)
	busyBudget := *fleet.Nodes[0].GPUBudget
	busyBudget.ActiveHeavy = 1
	busyBudget.ActiveVRAMGB = 26
	fleetBusy.Nodes[0].GPUBudget = &busyBudget
	queued := EvaluateModelRoute(ModelRouteRequest{Lane: "heavy_reasoning"}, fleetBusy, policy, now)
	if !queued.OK || queued.Decision != "local_queued" {
		t.Fatalf("expected local_queued when M5 heavy slot busy, got %+v", queued)
	}

	// 4. When M5 enters critical memory pressure, heavy_reasoning falls back to cloud, while L0 omni stays local.
	fleetCrit := fleet
	fleetCrit.Nodes = append([]ModelNodeSnapshot(nil), fleet.Nodes...)
	fleetCrit.Nodes[0].MemoryPressure = "critical"
	cloud := EvaluateModelRoute(ModelRouteRequest{Lane: "heavy_reasoning"}, fleetCrit, policy, now)
	if !cloud.OK || cloud.Decision != "cloud_fallback" || cloud.Selected == nil || cloud.Selected.NodeID != "cloud" {
		t.Fatalf("expected cloud_fallback under critical pressure, got %+v", cloud)
	}
	omni := EvaluateModelRoute(ModelRouteRequest{Lane: "omni_realtime"}, fleetCrit, policy, now)
	if !omni.OK || omni.Decision != "local_direct" || omni.Selected == nil || omni.Selected.EngineID != "llama-omni-19095" {
		t.Fatalf("expected L0 omni_realtime to stay local, got %+v", omni)
	}

	// 5. When M4a goes stale, embedding automatically fails over to M5.
	fleetM4Down := fleet
	fleetM4Down.Nodes = append([]ModelNodeSnapshot(nil), fleet.Nodes...)
	fleetM4Down.Nodes[1].Stale = true
	embFailover := EvaluateModelRoute(ModelRouteRequest{Lane: "embedding"}, fleetM4Down, policy, now)
	if !embFailover.OK || embFailover.Selected == nil || embFailover.Selected.NodeID != "m5" {
		t.Fatalf("expected embedding failover to m5 when m4a stale, got %+v", embFailover)
	}

	// 6. OCR document lane uses M5 MinerU (requireLease) when free, and queues when M5 heavy slot is busy.
	ocrFree := EvaluateModelRoute(ModelRouteRequest{Lane: "ocr_document", CallerApp: "ocr-mcp"}, fleet, policy, now)
	if !ocrFree.OK || ocrFree.Decision != "local_direct" || ocrFree.Selected == nil || ocrFree.Selected.EngineID != "ocr-mineru" || !ocrFree.Selected.RequireLease {
		t.Fatalf("expected ocr_document on m5 ocr-mineru with lease, got %+v", ocrFree)
	}
	ocrBusy := EvaluateModelRoute(ModelRouteRequest{Lane: "ocr_document", CallerApp: "ocr-mcp"}, fleetBusy, policy, now)
	if !ocrBusy.OK || ocrBusy.Decision != "local_queued" {
		t.Fatalf("expected ocr_document local_queued when M5 heavy slot busy, got %+v", ocrBusy)
	}

	// 7. Route history store persists MCP/HTTP calls and aggregates connected clients (Orca + Blurt + OCR).
	histDir := t.TempDir()
	hs := &modelRouteHistoryStore{}
	hs.Record(histDir, "mcp", "orca", heavy, now)
	hs.Record(histDir, "mcp", "blurt", omni, now.Add(2*time.Second))
	hs.Record(histDir, "mcp", "orca-audit", emb, now.Add(4*time.Second))
	hs.Record(histDir, "mcp", "ocr-mcp", ocrFree, now.Add(5*time.Second))

	hsReloaded := &modelRouteHistoryStore{}
	clients, events := hsReloaded.Snapshot(histDir, now.Add(6*time.Second))
	if len(events) != 4 || len(clients) != 3 {
		t.Fatalf("expected 3 clients (ocr, orca, blurt) and 4 events, got clients=%+v events=%d", clients, len(events))
	}
	if clients[0].CallerApp != "ocr" || clients[0].Label != "OCR MCP (MinerU/Paddle)" {
		t.Fatalf("unexpected ocr client aggregation: %+v", clients[0])
	}
}

func TestExecuteModelActionsSwapResetClearAndUnload(t *testing.T) {
	dir := t.TempDir()
	origPolicy := GlobalPolicy
	origHist := GlobalRouteHistory
	GlobalPolicy = &modelPolicyStore{}
	GlobalRouteHistory = &modelRouteHistoryStore{}
	defer func() {
		GlobalPolicy = origPolicy
		GlobalRouteHistory = origHist
	}()

	// 1. swap_lane_primary flips embedding from m4a -> m5 and persists.
	res, err := ExecuteModelAction(context.Background(), dir, ModelActionRequest{Action: "swap_lane_primary", LaneID: "embedding"}, "")
	if err != nil || !res.OK || res.NodeID != "m5" {
		t.Fatalf("expected embedding primary swapped to m5, got %+v err=%v", res, err)
	}
	// 2. reset_policy restores m4a as embedding primary.
	if _, err := ExecuteModelAction(context.Background(), dir, ModelActionRequest{Action: "reset_policy"}, ""); err != nil {
		t.Fatalf("reset_policy failed: %v", err)
	}
	pol := GlobalPolicy.Load(dir)
	for _, l := range pol.Lanes {
		if l.ID == "embedding" && l.Targets[0].NodeID != "m4a" {
			t.Fatalf("expected embedding primary restored to m4a, got %s", l.Targets[0].NodeID)
		}
	}
	// 3. clear_route_history wipes events.
	GlobalRouteHistory.Record(dir, "mcp", "orca", ModelRouteDecision{Lane: "embedding", Decision: "local_direct"}, time.Now())
	if _, err := ExecuteModelAction(context.Background(), dir, ModelActionRequest{Action: "clear_route_history"}, ""); err != nil {
		t.Fatalf("clear_route_history failed: %v", err)
	}
	if _, evs := GlobalRouteHistory.Snapshot(dir, time.Now()); len(evs) != 0 {
		t.Fatalf("expected 0 events after clear, got %d", len(evs))
	}
	// 4. unload_ollama posts keep_alive=0 to mock Ollama.
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/generate" {
			hit = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"done":true}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	ures, err := ExecuteModelAction(context.Background(), dir, ModelActionRequest{Action: "unload_ollama", NodeID: "m4a", Model: "qwen3.5:4b"}, srv.URL)
	if err != nil || !ures.OK || !hit {
		t.Fatalf("expected unload_ollama success, got %+v err=%v hit=%v", ures, err, hit)
	}
}

func TestExecuteCoolerModelAction(t *testing.T) {
	bus := cp.NewActionBus()
	bus.HeartbeatWithPriority("m5", []string{"cooler"}, 20)

	// Invalid mode must be rejected before hitting ActionBus.
	if _, err := ExecuteCoolerModelAction(context.Background(), bus, ModelActionRequest{
		Action: "set_cooler_mode", NodeID: "m5", Model: "turbo;rm -rf",
	}, "tester"); err == nil {
		t.Fatal("expected invalid cooler mode to be rejected")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	go func() {
		job := bus.PollWithPriority(ctx, "m5", []string{"cooler"}, 20, 2*time.Second)
		if job == nil {
			return
		}
		raw, _ := json.Marshal(map[string]any{
			"ok":                true,
			"mode":              "strong",
			"label":             "高级联控·强劲变温",
			"observedModeTitle": "联控模式",
			"message":           "已切换到 高级联控·强劲变温（BLE 回包：联控模式）",
		})
		_ = bus.Complete(job.ID, "m5", true, raw, "")
	}()

	res, err := ExecuteCoolerModelAction(ctx, bus, ModelActionRequest{
		Action: "set_cooler_mode", NodeID: "m5", Model: "strong",
	}, "admin")
	if err != nil || !res.OK || res.NodeID != "m5" || res.Model != "strong" {
		t.Fatalf("expected cooler mode switch success, got %+v err=%v", res, err)
	}

	// Verify set_cooler_policy round-trip.
	go func() {
		job := bus.PollWithPriority(ctx, "m5", []string{"cooler"}, 20, 2*time.Second)
		if job == nil {
			return
		}
		raw, _ := json.Marshal(map[string]any{
			"ok":      true,
			"message": "已更新 M5 智能温控策略",
			"policy":  map[string]any{"autoEnabled": true, "boostTempC": 70.0, "cooldownTempC": 55.0, "boostLoad1": 9.0, "dewGuardDeltaC": 7.0},
		})
		_ = bus.Complete(job.ID, "m5", true, raw, "")
	}()
	autoOn := true
	pres, err := ExecuteCoolerPolicyAction(ctx, bus, ModelActionRequest{
		Action: "set_cooler_policy", NodeID: "m5", AutoEnabled: &autoOn, BoostTempC: 70, CooldownTempC: 55,
	}, "admin")
	if err != nil || !pres.OK || pres.Action != "set_cooler_policy" {
		t.Fatalf("expected cooler policy update success, got %+v err=%v", pres, err)
	}
}

func TestFormalVerificationSchedulerGuardrailRegressions(t *testing.T) {
	now := time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	policy := defaultModelRoutingPolicy()

	baseFleet := func(memUsed, swapUsed, activeVram, maxBudget float64) ModelFleetSnapshot {
		return ModelFleetSnapshot{
			OK: true,
			Nodes: []ModelNodeSnapshot{
				{
					NodeID:         "m5",
					HostName:       "MacBook Pro M5",
					MemoryTotalGB:  128,
					MemoryUsedGB:   memUsed,
					MemoryFreePct:  ((128 - memUsed) / 128) * 100,
					SwapUsedGB:     swapUsed,
					MemoryPressure: "normal",
					ThermalState:   "nominal",
					Engines: []ModelEngineInfo{
						{ID: "omlx-11450", Kind: "omlx", Label: "oMLX", Port: 11450, Status: "online"},
					},
					GPUBudget: &ModelGPUBudget{
						MaxTotalVRAMGB:         maxBudget,
						MaxConcurrentHeavyJobs: 1,
						ActiveVRAMGB:           activeVram,
					},
				},
			},
		}
	}

	// CE-1 (Z3): 88.3% memory used with 0 GB Swap must NOT bypass MaxMemoryUsedPct and route 26 GB model onto 15 GB free!
	dec1 := EvaluateModelRoute(ModelRouteRequest{Lane: "heavy_reasoning"}, baseFleet(113, 0, 0, 64), policy, now)
	if dec1.Decision != "cloud_fallback" || dec1.Selected == nil || dec1.Selected.NodeID != "cloud" {
		t.Fatalf("CE-1 regression: high memory with 0 swap must fallback to cloud, got %+v", dec1)
	}

	// CE-2 (Z3): MaxVramPct (78%) must be enforced when active + est exceeds 78% of RAM.
	dec2 := EvaluateModelRoute(ModelRouteRequest{Lane: "heavy_reasoning"}, baseFleet(60, 0, 76, 120), policy, now)
	if dec2.Decision != "local_queued" {
		t.Fatalf("CE-2 regression: exceeding MaxVramPct must queue instead of local_direct, got %+v", dec2)
	}

	// CE-3 (Z3): estVram > MaxTotalVRAMGB (impossible fit) must skip to cloud, NEVER livelock in local_queued!
	dec3 := EvaluateModelRoute(ModelRouteRequest{Lane: "heavy_reasoning", EstimatedVRAMGB: 70}, baseFleet(40, 0, 0, 64), policy, now)
	if dec3.Decision != "cloud_fallback" || dec3.Selected == nil || dec3.Selected.NodeID != "cloud" {
		t.Fatalf("CE-3 regression: impossible VRAM request must fallback to cloud, got %+v", dec3)
	}

	// CE-4 (Z3/IEEE754): NaN EstimatedVRAMGB must normalize to target default (26 GB) and never bypass budget!
	dec4 := EvaluateModelRoute(ModelRouteRequest{Lane: "heavy_reasoning", EstimatedVRAMGB: math.NaN()}, baseFleet(40, 0, 50, 64), policy, now)
	if dec4.Decision != "local_queued" {
		t.Fatalf("CE-4 regression: NaN VRAM must not bypass budget to local_direct, got %+v", dec4)
	}

	// CE-11 (Hypothesis): Shell metacharacters in CallerApp must be neutralized in leaseCommand.
	dec5 := EvaluateModelRoute(ModelRouteRequest{Lane: "heavy_reasoning", CallerApp: "$(id); `whoami`\nreboot"}, baseFleet(40, 0, 0, 64), policy, now)
	for _, bad := range []string{"$(", "`", ";", "\n", "\""} {
		if strings.Contains(dec5.LeaseCommand, bad) {
			t.Fatalf("CE-11 regression: leaseCommand contains unsanitized %q: %s", bad, dec5.LeaseCommand)
		}
	}

	// CE-8 (Hypothesis): isSafeModelName must reject path traversal and flag prefixes.
	for _, badModel := range []string{"../../etc/passwd", "-rf", "--keep-alive=0", "qwen/../secret"} {
		if isSafeModelName(badModel) {
			t.Fatalf("CE-8 regression: isSafeModelName accepted unsafe %q", badModel)
		}
	}
}
