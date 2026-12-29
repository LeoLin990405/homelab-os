package main

import (
	"testing"
	"time"
)

func TestModelMonitorIngestSummaryAndIncidentAutoLifecycle(t *testing.T) {
	tmpDir := t.TempDir()
	store := newModelMonitorStore()
	origBus := globalIncidentBus
	globalIncidentBus = &IncidentBus{}
	defer func() { globalIncidentBus = origBus }()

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
