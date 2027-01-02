package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ModelComputeGuardrails defines automatic safety thresholds for routing local inference.
type ModelComputeGuardrails struct {
	MaxMemoryUsedPct        float64 `json:"maxMemoryUsedPct"`
	MaxVramPct              float64 `json:"maxVramPct"`
	MaxSwapGB               float64 `json:"maxSwapGb"`
	BlockOnCriticalPressure bool    `json:"blockOnCriticalPressure"`
	BlockOnSeriousThermal   bool    `json:"blockOnSeriousThermal"`
}

// ModelRouteTarget describes one candidate node/engine/model in a lane's fallback chain.
type ModelRouteTarget struct {
	NodeID          string  `json:"nodeId"` // m5 | m4a | cloud
	EngineID        string  `json:"engineId"`
	Model           string  `json:"model"`
	Endpoint        string  `json:"endpoint"`
	Tier            string  `json:"tier"` // L0_resident | L1_heavy | L2_embed | L3_light | cloud
	RequireLease    bool    `json:"requireLease"`
	Workload        string  `json:"workload,omitempty"` // decision | interactive | embed | batch_distill
	EstimatedVRAMGB float64 `json:"estimatedVramGb,omitempty"`
	Note            string  `json:"note,omitempty"`
}

// ModelRouteLane maps one semantic AI workload lane to an ordered candidate chain.
type ModelRouteLane struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Priority    int                `json:"priority"`
	Apps        []string           `json:"apps"`
	Description string             `json:"description,omitempty"`
	Targets     []ModelRouteTarget `json:"targets"`
}

// ModelRoutingPolicy is the fleet-wide declarative model scheduling policy.
type ModelRoutingPolicy struct {
	Version    int                    `json:"version"`
	UpdatedAt  int64                  `json:"updatedAt"`
	Guardrails ModelComputeGuardrails `json:"guardrails"`
	Lanes      []ModelRouteLane       `json:"lanes"`
}

// ModelRouteRequest asks Homelab OS which node/engine/model should execute a workload now.
type ModelRouteRequest struct {
	Lane               string  `json:"lane"`
	CallerApp          string  `json:"callerApp,omitempty"`
	EstimatedVRAMGB    float64 `json:"estimatedVramGb,omitempty"`
	PreferNode         string  `json:"preferNode,omitempty"`
	AllowCloudFallback *bool   `json:"allowCloudFallback,omitempty"`
}

// ModelRouteCandidateEval records why a candidate target was selected, queued, or skipped.
type ModelRouteCandidateEval struct {
	Target   ModelRouteTarget `json:"target"`
	Status   string           `json:"status"` // selected | queued | skipped | fallback_ready
	Reason   string           `json:"reason,omitempty"`
	NodeFree float64          `json:"nodeFreePct,omitempty"`
}

// ModelRouteDecision is returned by POST /api/v2/models/route.
type ModelRouteDecision struct {
	OK           bool                      `json:"ok"`
	Lane         string                    `json:"lane"`
	LaneName     string                    `json:"laneName"`
	Priority     int                       `json:"priority"`
	Decision     string                    `json:"decision"` // local_direct | local_queued | cloud_fallback | blocked
	Selected     *ModelRouteTarget         `json:"selected,omitempty"`
	LeaseCommand string                    `json:"leaseCommand,omitempty"`
	Reason       string                    `json:"reason"`
	Candidates   []ModelRouteCandidateEval `json:"candidates"`
	EvaluatedAt  int64                     `json:"evaluatedAt"`
}

// ModelLaneLiveStatus is embedded in GET /api/v2/models for instant dashboard rendering.
type ModelLaneLiveStatus struct {
	LaneID       string            `json:"laneId"`
	Name         string            `json:"name"`
	Priority     int               `json:"priority"`
	Apps         []string          `json:"apps"`
	Description  string            `json:"description,omitempty"`
	Decision     string            `json:"decision"`
	ActiveTarget *ModelRouteTarget `json:"activeTarget,omitempty"`
	FallbackHint string            `json:"fallbackHint,omitempty"`
	Reason       string            `json:"reason"`
}

func defaultM5ResidentLanes() []ModelRouteLane {
	return []ModelRouteLane{
		{
			ID: "decision", Name: "极速决策门禁 (<200ms)", Priority: 100,
			Apps: []string{"Conductor", "Orca", "Blurt"}, Description: "高频意图判别与路由门禁，优先由 24x7 M4a Metal Q4 常驻承接，释放 M5 显存",
			Targets: []ModelRouteTarget{
				{NodeID: "m4a", EngineID: "sensenova-8095", Model: "SenseNova-Decision-4B-Q4_K_M", Endpoint: "http://100.94.112.1:8095/v1/systemone", Tier: "L0_resident", Workload: "decision", EstimatedVRAMGB: 3.5, Note: "M4a 24x7 Metal Q4 常驻决策门禁"},
				{NodeID: "m4a", EngineID: "ollama-11444", Model: "qwen3.5:4b", Endpoint: "http://100.94.112.1:11444", Tier: "L3_light", Workload: "decision", EstimatedVRAMGB: 3.5, Note: "M4a 24x7 兜底"},
				{NodeID: "m5", EngineID: "sensenova-8095", Model: "SenseNova-Decision-4B", Endpoint: "http://127.0.0.1:8095/v1/systemone", Tier: "L0_resident", Workload: "decision", EstimatedVRAMGB: 8, Note: "M5 本地备选"},
			},
		},
		{
			ID: "omni_realtime", Name: "多模态音视频常驻", Priority: 95,
			Apps: []string{"Blurt"}, Description: "MiniCPM-o-5_5 随时秒开，固定划入 M5 L0 22GB 底座",
			Targets: []ModelRouteTarget{
				{NodeID: "m5", EngineID: "llama-omni-19095", Model: "MiniCPM-o-5_5-Q4_K_M", Endpoint: "http://127.0.0.1:19095", Tier: "L0_resident", Workload: "interactive", EstimatedVRAMGB: 22, Note: "M5 L0 常驻 22GB 随时开"},
				{NodeID: "cloud", EngineID: "dashscope", Model: "qwen3.6-flash", Endpoint: "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Tier: "cloud", Note: "云端多模态回退"},
			},
		},
		{
			ID: "voice_dictation", Name: "语音听写与润色", Priority: 90,
			Apps: []string{"Blurt"}, Description: "Stage 1 双中文小 ASR 优先走 M4a 异构并行，释放 M5 显存；离线时自动回退 M5 本机",
			Targets: []ModelRouteTarget{
				{NodeID: "m4a", EngineID: "dual-asr-18090", Model: "Qwen3-ASR-1.7B-4bit + Fun-ASR-Nano-2512", Endpoint: "http://100.94.112.1:18090/v1/asr/dual", Tier: "L0_resident", Workload: "interactive", EstimatedVRAMGB: 4.6, Note: "M4a 24x7 双中文小 ASR (MLX GPU + ONNX CPU 并行)"},
				{NodeID: "m5", EngineID: "blurt-mlx-asr", Model: "qwen3-asr-1.7b-mlx + gemma4-e4b", Endpoint: "local://blurt-mlx", Tier: "L0_resident", Workload: "interactive", EstimatedVRAMGB: 4, Note: "脱离内网时回退 M5 本机"},
				{NodeID: "cloud", EngineID: "dashscope", Model: "qwen-audio-3.0-asr-flash", Endpoint: "https://token-plan.cn-beijing.maas.aliyuncs.com/compatible-mode/v1", Tier: "cloud", Note: "Stage 3 疑难句云端补强"},
			},
		},
	}
}

func defaultFleetScheduledLanes() []ModelRouteLane {
	return []ModelRouteLane{
		{
			ID: "heavy_reasoning", Name: "重推理与结构化蒸馏", Priority: 80,
			Apps: []string{"Conductor", "Orca", "本地 Agent"}, Description: "M5 唯一重槽（并发=1），经 sa-gpu-lease 排队防显存撞车",
			Targets: []ModelRouteTarget{
				{NodeID: "m5", EngineID: "splash-11455", Model: "Qwen4-35B-A3B-oQ4e-mtp", Endpoint: "http://127.0.0.1:11455/v1", Tier: "L1_heavy", RequireLease: true, Workload: "interactive", EstimatedVRAMGB: 20, Note: "Splash DFlash2 主力 (109-199 tok/s, ANE+SSD KV)"},
				{NodeID: "m5", EngineID: "omlx-11450", Model: "Qwen4-35B-A3B-oQ4e-mtp", Endpoint: "http://127.0.0.1:11450/v1", Tier: "L1_heavy", RequireLease: true, Workload: "interactive", EstimatedVRAMGB: 26, Note: "oMLX 主力 (65.4 tok/s, SSD KV 缓存)"},
				{NodeID: "m5", EngineID: "omlx-11450", Model: "Muse-Glimmer-1.5-30B-QAD-INT4-MLX-4bit", Endpoint: "http://127.0.0.1:11450/v1", Tier: "L1_heavy", RequireLease: true, Workload: "interactive", EstimatedVRAMGB: 20, Note: "oMLX 备选大模型"},
				{NodeID: "cloud", EngineID: "deepseek", Model: "deepseek-chat", Endpoint: "https://api.deepseek.com", Tier: "cloud", Note: "M5 过载或租约超时时自动降级云端"},
			},
		},
		{
			ID: "embedding", Name: "向量化与知识库检索", Priority: 50,
			Apps: []string{"全闪 NAS", "qmd", "memfw", "lance-corpus"}, Description: "优先由 24x7 常开的 M4a 承接，不打扰 M5 主算力",
			Targets: []ModelRouteTarget{
				{NodeID: "m4a", EngineID: "ollama-11444", Model: "bge-m3:latest", Endpoint: "http://100.94.112.1:11444", Tier: "L2_embed", Workload: "embed", EstimatedVRAMGB: 1.5, Note: "M4a 24x7 共享嵌入中心"},
				{NodeID: "m5", EngineID: "ollama-11434", Model: "bge-m3:latest", Endpoint: "http://127.0.0.1:11434", Tier: "L2_embed", RequireLease: true, Workload: "embed", EstimatedVRAMGB: 1.5, Note: "M4a 离线时由 M5 接管（走 embed 租约）"},
			},
		},
		{
			ID: "ocr_document", Name: "本地 OCR 视觉解析", Priority: 40,
			Apps: []string{"OCR MCP", "MinerU", "PaddleOCR"}, Description: "MinerU MPS 视觉大模型走 M5 重槽排队防撞车，高压时可降级 CPU PaddleOCR",
			Targets: []ModelRouteTarget{
				{NodeID: "m5", EngineID: "ocr-mineru", Model: "MinerU-4.5.2 (MPS)", Endpoint: "local://mineru-ocr", Tier: "L1_heavy", RequireLease: true, Workload: "batch_distill", EstimatedVRAMGB: 14, Note: "M5 本地 MinerU 视觉解析（走 sa-gpu-lease）"},
				{NodeID: "m5", EngineID: "ocr-paddle", Model: "PaddleOCR (CPU)", Endpoint: "local://paddleocr", Tier: "L3_light", RequireLease: false, Workload: "batch_distill", EstimatedVRAMGB: 2, Note: "GPU 繁忙或高压时降级 CPU 扫描"},
			},
		},
		{
			ID: "light_background", Name: "24x7 轻量巡检与定时摘要", Priority: 20,
			Apps: []string{"Homelab OS", "自动化脚本", "后台批处理"}, Description: "低功耗常驻任务优先走 M4a，不唤醒/不抢占 M5 重槽",
			Targets: []ModelRouteTarget{
				{NodeID: "m4a", EngineID: "ollama-11444", Model: "qwen3.5:4b", Endpoint: "http://100.94.112.1:11444", Tier: "L3_light", Workload: "batch_distill", EstimatedVRAMGB: 3.5, Note: "M4a 24x7 新一代轻量主力 (256K + 多模态)"},
				{NodeID: "cloud", EngineID: "deepseek", Model: "deepseek-chat", Endpoint: "https://api.deepseek.com", Tier: "cloud", Note: "M4a 离线时自动回退云端，不抢占 M5 重槽"},
			},
		},
	}
}

func defaultModelRoutingPolicy() ModelRoutingPolicy {
	lanes := append(defaultM5ResidentLanes(), defaultFleetScheduledLanes()...)
	return ModelRoutingPolicy{
		Version:   1,
		UpdatedAt: time.Now().UnixMilli(),
		Guardrails: ModelComputeGuardrails{
			MaxMemoryUsedPct:        88,
			MaxVramPct:              78,
			MaxSwapGB:               6.0,
			BlockOnCriticalPressure: true,
			BlockOnSeriousThermal:   true,
		},
		Lanes: lanes,
	}
}

type modelPolicyStore struct {
	mu        sync.RWMutex
	loadedDir string
	policy    ModelRoutingPolicy
	loaded    bool
}

var GlobalPolicy = &modelPolicyStore{}

func (p *modelPolicyStore) Load(dataDir string) ModelRoutingPolicy {
	p.mu.Lock()
	defer p.mu.Unlock()
	dir := strings.TrimSpace(dataDir)
	if p.loaded && p.loadedDir == dir {
		return p.policy
	}
	p.loadedDir = dir
	p.policy = defaultModelRoutingPolicy()
	p.loaded = true
	if dir == "" {
		return p.policy
	}
	raw, err := os.ReadFile(filepath.Join(dir, "models-routing-policy.json"))
	if err != nil || len(raw) == 0 {
		return p.policy
	}
	var saved ModelRoutingPolicy
	if err := json.Unmarshal(raw, &saved); err != nil {
		log.Printf("models-policy: parse failed, using default: %v", err)
		return p.policy
	}
	if len(saved.Lanes) > 0 {
		p.policy = saved
	}
	return p.policy
}

func (p *modelPolicyStore) Save(dataDir string, next ModelRoutingPolicy) (ModelRoutingPolicy, error) {
	if len(next.Lanes) == 0 {
		return ModelRoutingPolicy{}, errors.New("at least one routing lane is required")
	}
	if next.Guardrails.MaxMemoryUsedPct <= 0 {
		next.Guardrails.MaxMemoryUsedPct = 88
	}
	if next.Guardrails.MaxVramPct <= 0 {
		next.Guardrails.MaxVramPct = 78
	}
	if next.Guardrails.MaxSwapGB <= 0 {
		next.Guardrails.MaxSwapGB = 6.0
	}
	if next.Version <= 0 {
		next.Version = 1
	}
	next.UpdatedAt = time.Now().UnixMilli()

	p.mu.Lock()
	defer p.mu.Unlock()
	p.policy = next
	p.loaded = true
	dir := strings.TrimSpace(dataDir)
	p.loadedDir = dir
	if dir != "" {
		raw, err := json.MarshalIndent(next, "", "  ")
		if err != nil {
			return ModelRoutingPolicy{}, err
		}
		if err := atomicWriteFile(filepath.Join(dir, "models-routing-policy.json"), raw, 0o600); err != nil {
			return ModelRoutingPolicy{}, err
		}
	}
	return next, nil
}

func sanitizeLeaseToken(raw, fallback string, maxLen int, allowAt bool) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(raw) {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == ':' || r == '/' || r == '-' || (allowAt && r == '@') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
		if b.Len() >= maxLen {
			break
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return fallback
	}
	return out
}

func normalizeEstVRAM(reqVRAM, targetVRAM float64) float64 {
	if !math.IsNaN(reqVRAM) && !math.IsInf(reqVRAM, 0) && reqVRAM > 0 {
		return reqVRAM
	}
	if !math.IsNaN(targetVRAM) && !math.IsInf(targetVRAM, 0) && targetVRAM > 0 {
		return targetVRAM
	}
	return 0
}

func buildLeaseCommand(t ModelRouteTarget, callerApp string, estVram float64) string {
	if !t.RequireLease {
		return ""
	}
	owner := sanitizeLeaseToken(callerApp, "homelab-route", 64, true)
	wl := sanitizeLeaseToken(t.Workload, "interactive", 32, false)
	model := sanitizeLeaseToken(t.Model, "unknown", 128, false)
	vram := normalizeEstVRAM(estVram, t.EstimatedVRAMGB)
	if vram <= 0 {
		vram = 18
	}
	return fmt.Sprintf("sa-gpu-lease run --owner '%s' --workload %s --model '%s' --vram %.0f -- <cmd>", owner, wl, model, vram)
}

func findNodeSnapshot(fleet ModelFleetSnapshot, nodeID string) *ModelNodeSnapshot {
	want := strings.ToLower(strings.TrimSpace(nodeID))
	for i := range fleet.Nodes {
		if strings.ToLower(strings.TrimSpace(fleet.Nodes[i].NodeID)) == want {
			return &fleet.Nodes[i]
		}
	}
	return nil
}

func findEngineOnNode(node *ModelNodeSnapshot, engineID string) *ModelEngineInfo {
	if node == nil {
		return nil
	}
	want := strings.ToLower(strings.TrimSpace(engineID))
	for i := range node.Engines {
		if strings.ToLower(strings.TrimSpace(node.Engines[i].ID)) == want {
			return &node.Engines[i]
		}
	}
	return nil
}

func orderRouteTargets(targets []ModelRouteTarget, preferNode string) []ModelRouteTarget {
	prefer := strings.ToLower(strings.TrimSpace(preferNode))
	if prefer == "" {
		return append([]ModelRouteTarget(nil), targets...)
	}
	ordered := make([]ModelRouteTarget, 0, len(targets))
	for _, t := range targets {
		if strings.ToLower(strings.TrimSpace(t.NodeID)) == prefer {
			ordered = append(ordered, t)
		}
	}
	for _, t := range targets {
		if strings.ToLower(strings.TrimSpace(t.NodeID)) != prefer {
			ordered = append(ordered, t)
		}
	}
	return ordered
}

// checkLocalTargetHealth returns (decision, reason, freePct). decision is "" if skipped.
func checkLocalTargetHealth(t ModelRouteTarget, fleet ModelFleetSnapshot, g ModelComputeGuardrails, reqVRAM float64) (string, string, float64) {
	nodeKey := strings.ToLower(strings.TrimSpace(t.NodeID))
	node := findNodeSnapshot(fleet, nodeKey)
	if node == nil {
		return "", fmt.Sprintf("节点 %s 尚未上报遥测", nodeKey), 0
	}
	if node.Stale {
		return "", fmt.Sprintf("节点 %s 探针离线/超时", node.HostName), node.MemoryFreePct
	}
	eng := findEngineOnNode(node, t.EngineID)
	if eng == nil {
		return "", fmt.Sprintf("节点 %s 未发现引擎 %s", node.HostName, t.EngineID), node.MemoryFreePct
	}
	if strings.ToLower(eng.Status) != "online" {
		return "", fmt.Sprintf("引擎 %s 状态异常 (%s)", eng.Label, eng.Status), node.MemoryFreePct
	}
	estVram := normalizeEstVRAM(reqVRAM, t.EstimatedVRAMGB)
	if t.Tier != "L0_resident" {
		mp := strings.ToLower(strings.TrimSpace(node.MemoryPressure))
		th := strings.ToLower(strings.TrimSpace(node.ThermalState))
		if g.BlockOnCriticalPressure && mp == "critical" {
			return "", fmt.Sprintf("%s 统一内存处于严重高压 (free %.0f%%)", node.HostName, node.MemoryFreePct), node.MemoryFreePct
		}
		if g.BlockOnSeriousThermal && (th == "critical" || th == "serious") {
			return "", fmt.Sprintf("%s 触发热节流 (%s)", node.HostName, th), node.MemoryFreePct
		}
		if node.MemoryTotalGB > 0 {
			usedPct := (node.MemoryUsedGB / node.MemoryTotalGB) * 100
			freeGB := max(0.0, node.MemoryTotalGB-node.MemoryUsedGB)
			if g.MaxMemoryUsedPct > 0 && usedPct >= g.MaxMemoryUsedPct {
				return "", fmt.Sprintf("%s 内存占用 %.0f%% 达保护红线 (≥%.0f%%)", node.HostName, usedPct, g.MaxMemoryUsedPct), node.MemoryFreePct
			}
			if g.MaxSwapGB > 0 && node.SwapUsedGB >= g.MaxSwapGB {
				return "", fmt.Sprintf("%s Swap 已用 %.1fGB 达保护红线 (≥%.1fGB)", node.HostName, node.SwapUsedGB, g.MaxSwapGB), node.MemoryFreePct
			}
			if estVram > 0 && freeGB < estVram {
				return "", fmt.Sprintf("%s 可用内存 %.1fGB 不足以容纳 %.0fGB 模型", node.HostName, freeGB, estVram), node.MemoryFreePct
			}
			if g.MaxVramPct > 0 && estVram > 0 {
				activeVram := 0.0
				if node.GPUBudget != nil {
					activeVram = node.GPUBudget.ActiveVRAMGB
				}
				if (estVram/node.MemoryTotalGB)*100 > g.MaxVramPct {
					return "", fmt.Sprintf("%s 单模型显存 %.0fGB 超过显存占比红线 (%.0f%%)", node.HostName, estVram, g.MaxVramPct), node.MemoryFreePct
				}
				if ((activeVram+estVram)/node.MemoryTotalGB)*100 > g.MaxVramPct {
					if t.RequireLease {
						return "local_queued", fmt.Sprintf("%s 动态显存占比将超红线 (%.0f%%)，需等待租约释放", node.HostName, g.MaxVramPct), node.MemoryFreePct
					}
					return "", fmt.Sprintf("%s 动态显存占比将超红线 (%.0f%%)", node.HostName, g.MaxVramPct), node.MemoryFreePct
				}
			}
		}
	}
	if t.RequireLease && node.GPUBudget != nil {
		gb := node.GPUBudget
		if gb.MaxTotalVRAMGB > 0 && estVram > gb.MaxTotalVRAMGB {
			return "", fmt.Sprintf("%s 动态显存预算上限 %.0fGB 无法容纳 %.0fGB 模型", node.HostName, gb.MaxTotalVRAMGB, estVram), node.MemoryFreePct
		}
		if t.Tier == "L1_heavy" && gb.MaxConcurrentHeavyJobs > 0 && gb.ActiveHeavy >= gb.MaxConcurrentHeavyJobs {
			return "local_queued", fmt.Sprintf("%s 重算力槽占用中 (%d/%d)，需经 sa-gpu-lease 排队", node.HostName, gb.ActiveHeavy, gb.MaxConcurrentHeavyJobs), node.MemoryFreePct
		}
		if gb.MaxTotalVRAMGB > 0 && gb.ActiveVRAMGB+estVram > gb.MaxTotalVRAMGB {
			return "local_queued", fmt.Sprintf("%s 动态显存预算已用 %.1f/%.0f GB，需等待租约释放", node.HostName, gb.ActiveVRAMGB, gb.MaxTotalVRAMGB), node.MemoryFreePct
		}
	}
	return "local_direct", fmt.Sprintf("命中 %s · %s（内存空闲 %.0f%%）", node.HostName, eng.Label, node.MemoryFreePct), node.MemoryFreePct
}

// EvaluateModelRoute picks the optimal live node/engine/model for a workload lane.
func EvaluateModelRoute(req ModelRouteRequest, fleet ModelFleetSnapshot, policy ModelRoutingPolicy, now time.Time) ModelRouteDecision {
	laneKey := strings.ToLower(strings.TrimSpace(req.Lane))
	if laneKey == "" {
		laneKey = "heavy_reasoning"
	}
	var lane *ModelRouteLane
	for i := range policy.Lanes {
		if strings.ToLower(strings.TrimSpace(policy.Lanes[i].ID)) == laneKey {
			lane = &policy.Lanes[i]
			break
		}
	}
	if lane == nil {
		return ModelRouteDecision{OK: false, Lane: laneKey, Decision: "blocked", Reason: fmt.Sprintf("unknown routing lane: %s", laneKey), EvaluatedAt: now.UnixMilli()}
	}
	allowCloud := req.AllowCloudFallback == nil || *req.AllowCloudFallback
	targets := orderRouteTargets(lane.Targets, req.PreferNode)
	evals := make([]ModelRouteCandidateEval, 0, len(targets))
	var chosen *ModelRouteTarget
	chosenDecision, chosenReason := "blocked", "no healthy target available"

	for _, t := range targets {
		if strings.EqualFold(strings.TrimSpace(t.NodeID), "cloud") {
			if !allowCloud {
				evals = append(evals, ModelRouteCandidateEval{Target: t, Status: "skipped", Reason: "调用方禁用云端降级"})
				continue
			}
			if chosen == nil {
				tc := t
				chosen, chosenDecision, chosenReason = &tc, "cloud_fallback", "本地候选节点均繁忙或受限，已降级云端模型"
				evals = append(evals, ModelRouteCandidateEval{Target: t, Status: "selected", Reason: chosenReason})
			} else {
				evals = append(evals, ModelRouteCandidateEval{Target: t, Status: "fallback_ready", Reason: "云端兜底就绪"})
			}
			continue
		}
		dec, reason, freePct := checkLocalTargetHealth(t, fleet, policy.Guardrails, req.EstimatedVRAMGB)
		if dec == "" {
			evals = append(evals, ModelRouteCandidateEval{Target: t, Status: "skipped", Reason: reason, NodeFree: freePct})
			continue
		}
		if chosen == nil {
			tc := t
			chosen, chosenDecision, chosenReason = &tc, dec, reason
			st := "selected"
			if dec == "local_queued" {
				st = "queued"
			}
			evals = append(evals, ModelRouteCandidateEval{Target: t, Status: st, Reason: reason, NodeFree: freePct})
		} else {
			evals = append(evals, ModelRouteCandidateEval{Target: t, Status: "fallback_ready", Reason: fmt.Sprintf("备选就绪（空闲 %.0f%%）", freePct), NodeFree: freePct})
		}
	}

	leaseCmd := ""
	if chosen != nil {
		leaseCmd = buildLeaseCommand(*chosen, req.CallerApp, req.EstimatedVRAMGB)
	}
	return ModelRouteDecision{
		OK: chosen != nil, Lane: lane.ID, LaneName: lane.Name, Priority: lane.Priority,
		Decision: chosenDecision, Selected: chosen, LeaseCommand: leaseCmd, Reason: chosenReason,
		Candidates: evals, EvaluatedAt: now.UnixMilli(),
	}
}

func BuildLiveRoutingSummary(fleet ModelFleetSnapshot, policy ModelRoutingPolicy, now time.Time) []ModelLaneLiveStatus {
	out := make([]ModelLaneLiveStatus, 0, len(policy.Lanes))
	for _, lane := range policy.Lanes {
		dec := EvaluateModelRoute(ModelRouteRequest{Lane: lane.ID}, fleet, policy, now)
		fb := ""
		if len(lane.Targets) > 1 {
			t2 := lane.Targets[1]
			fb = fmt.Sprintf("%s · %s", strings.ToUpper(t2.NodeID), t2.Model)
		}
		out = append(out, ModelLaneLiveStatus{
			LaneID: lane.ID, Name: lane.Name, Priority: lane.Priority, Apps: lane.Apps,
			Description: lane.Description, Decision: dec.Decision, ActiveTarget: dec.Selected,
			FallbackHint: fb, Reason: dec.Reason,
		})
	}
	return out
}

const modelRouteHistoryLimit = 60

// ModelRouteEvent records one real routing call issued by an external app (Orca, Blurt, CLI, etc.).
type ModelRouteEvent struct {
	TS           int64  `json:"ts"`
	CallerApp    string `json:"callerApp"`
	Source       string `json:"source"` // mcp | http
	Lane         string `json:"lane"`
	LaneName     string `json:"laneName,omitempty"`
	Decision     string `json:"decision"`
	NodeID       string `json:"nodeId,omitempty"`
	EngineID     string `json:"engineId,omitempty"`
	Model        string `json:"model,omitempty"`
	RequireLease bool   `json:"requireLease"`
	Reason       string `json:"reason,omitempty"`
}

// ModelConnectedClient summarizes an integrated AI client's live MCP/HTTP routing activity.
type ModelConnectedClient struct {
	CallerApp       string   `json:"callerApp"`
	Label           string   `json:"label"`
	Sources         []string `json:"sources"`
	Lanes           []string `json:"lanes"`
	TotalCalls      int      `json:"totalCalls"`
	DirectCount     int      `json:"directCount"`
	QueuedCount     int      `json:"queuedCount"`
	CloudCount      int      `json:"cloudCount"`
	LastSeenAt      int64    `json:"lastSeenAt"`
	LastLane        string   `json:"lastLane,omitempty"`
	LastDecision    string   `json:"lastDecision,omitempty"`
	LastNodeID      string   `json:"lastNodeId,omitempty"`
	LastModel       string   `json:"lastModel,omitempty"`
	ActiveRecently  bool     `json:"activeRecently"`
}

type modelRouteHistoryStore struct {
	mu        sync.RWMutex
	loadedDir string
	loaded    bool
	events    []ModelRouteEvent
}

var GlobalRouteHistory = &modelRouteHistoryStore{}

func normalizeCallerAppKey(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return "unknown"
	}
	if strings.HasPrefix(s, "orca") || strings.Contains(s, "conductor") {
		return "orca"
	}
	if strings.HasPrefix(s, "blurt") {
		return "blurt"
	}
	if strings.HasPrefix(s, "ocr") || strings.Contains(s, "mineru") {
		return "ocr"
	}
	if strings.HasPrefix(s, "openclaw") {
		return "openclaw"
	}
	return s
}

func friendlyCallerClientLabel(key string) string {
	switch key {
	case "orca":
		return "Orca / Conductor"
	case "blurt":
		return "Blurt 口喷机"
	case "ocr":
		return "OCR MCP (MinerU/Paddle)"
	case "openclaw":
		return "OpenClaw"
	case "console-probe":
		return "Homelab OS 控制台"
	default:
		return key
	}
}

func (h *modelRouteHistoryStore) ensureLoadedLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if h.loaded && h.loadedDir == dir {
		return
	}
	h.loadedDir = dir
	h.loaded = true
	h.events = nil
	if dir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(dir, "models-route-history.json"))
	if err != nil || len(raw) == 0 {
		return
	}
	var saved []ModelRouteEvent
	if err := json.Unmarshal(raw, &saved); err == nil {
		if len(saved) > modelRouteHistoryLimit {
			saved = saved[:modelRouteHistoryLimit]
		}
		h.events = saved
	}
}

func (h *modelRouteHistoryStore) Record(dataDir, source, callerApp string, dec ModelRouteDecision, now time.Time) {
	caller := strings.TrimSpace(callerApp)
	if caller == "" {
		caller = "anonymous"
	}
	ev := ModelRouteEvent{
		TS:        now.UnixMilli(),
		CallerApp: caller,
		Source:    source,
		Lane:      dec.Lane,
		LaneName:  dec.LaneName,
		Decision:  dec.Decision,
		Reason:    dec.Reason,
	}
	if dec.Selected != nil {
		ev.NodeID = dec.Selected.NodeID
		ev.EngineID = dec.Selected.EngineID
		ev.Model = dec.Selected.Model
		ev.RequireLease = dec.Selected.RequireLease
	}

	h.mu.Lock()
	h.ensureLoadedLocked(dataDir)
	h.events = append([]ModelRouteEvent{ev}, h.events...)
	if len(h.events) > modelRouteHistoryLimit {
		h.events = h.events[:modelRouteHistoryLimit]
	}
	dir := strings.TrimSpace(dataDir)
	if dir != "" {
		if raw, err := json.Marshal(h.events); err == nil {
			if wErr := atomicWriteFile(filepath.Join(dir, "models-route-history.json"), raw, 0o600); wErr != nil {
				log.Printf("models-route-history: failed to persist event: %v", wErr)
			}
		}
	}
	h.mu.Unlock()
}

func (h *modelRouteHistoryStore) Snapshot(dataDir string, now time.Time) ([]ModelConnectedClient, []ModelRouteEvent) {
	h.mu.Lock()
	h.ensureLoadedLocked(dataDir)
	events := append([]ModelRouteEvent(nil), h.events...)
	h.mu.Unlock()

	nowMs := now.UnixMilli()
	byKey := make(map[string]*ModelConnectedClient)
	order := make([]string, 0, 8)
	srcSeen := make(map[string]map[string]bool)
	laneSeen := make(map[string]map[string]bool)

	for _, ev := range events {
		k := normalizeCallerAppKey(ev.CallerApp)
		c, ok := byKey[k]
		if !ok {
			c = &ModelConnectedClient{
				CallerApp:      k,
				Label:          friendlyCallerClientLabel(k),
				LastSeenAt:     ev.TS,
				LastLane:       ev.Lane,
				LastDecision:   ev.Decision,
				LastNodeID:     ev.NodeID,
				LastModel:      ev.Model,
				ActiveRecently: nowMs-ev.TS <= 30*60*1000,
			}
			byKey[k] = c
			order = append(order, k)
			srcSeen[k] = make(map[string]bool)
			laneSeen[k] = make(map[string]bool)
		}
		c.TotalCalls++
		switch ev.Decision {
		case "local_direct":
			c.DirectCount++
		case "local_queued":
			c.QueuedCount++
		case "cloud_fallback":
			c.CloudCount++
		}
		if ev.Source != "" && !srcSeen[k][ev.Source] {
			srcSeen[k][ev.Source] = true
			c.Sources = append(c.Sources, ev.Source)
		}
		if ev.Lane != "" && !laneSeen[k][ev.Lane] {
			laneSeen[k][ev.Lane] = true
			c.Lanes = append(c.Lanes, ev.Lane)
		}
	}

	clients := make([]ModelConnectedClient, 0, len(order))
	for _, k := range order {
		clients = append(clients, *byKey[k])
	}
	if len(events) > 25 {
		events = events[:25]
	}
	return clients, events
}
