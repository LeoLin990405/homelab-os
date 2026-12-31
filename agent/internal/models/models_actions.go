package models

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	cp "homelab-agent/internal/controlplane"
)

// ModelActionRequest describes a whitelisted safe control action on fleet local models.
type ModelActionRequest struct {
	Action         string  `json:"action"` // unload_ollama | swap_lane_primary | reset_policy | clear_route_history | set_cooler_mode | set_cooler_policy | set_cooling_synergy | set_fan_mode
	NodeID         string  `json:"nodeId,omitempty"`
	Port           int     `json:"port,omitempty"`
	Model          string  `json:"model,omitempty"`
	LaneID         string  `json:"laneId,omitempty"`
	AutoEnabled    *bool   `json:"autoEnabled,omitempty"`
	FanLinkEnabled *bool   `json:"fanLinkEnabled,omitempty"`
	BoostTempC     float64 `json:"boostTempC,omitempty"`
	MaxTempC       float64 `json:"maxTempC,omitempty"`
	CooldownTempC  float64 `json:"cooldownTempC,omitempty"`
	BoostLoad1     float64 `json:"boostLoad1,omitempty"`
	DewGuardDeltaC float64 `json:"dewGuardDeltaC,omitempty"`
	TTLMin         int     `json:"ttlMin,omitempty"`
	ClearHold      bool    `json:"clearHold,omitempty"`
}

// ModelActionResult summarizes the outcome of a local model control action.
type ModelActionResult struct {
	OK      bool   `json:"ok"`
	Action  string `json:"action"`
	NodeID  string `json:"nodeId,omitempty"`
	LaneID  string `json:"laneId,omitempty"`
	Model   string `json:"model,omitempty"`
	Message string `json:"message"`
}

var knownModelNodeTailscaleIP = map[string]string{
	"m5":  "100.97.22.64",
	"m4a": "100.94.112.1",
}

func isSafeModelName(s string) bool {
	return cp.ValidateModelName(s) == nil
}

func unloadOllamaOverHTTP(ctx context.Context, baseURL, model string) error {
	client := &http.Client{Timeout: 6 * time.Second}
	payload := map[string]any{"model": model, "keep_alive": 0}
	raw, _ := json.Marshal(payload)

	// Try /api/generate first (standard LLM models), then /api/embed (embedding-only models like bge-m3).
	var lastErr error
	for _, ep := range []string{"/api/generate", "/api/embed"} {
		body := raw
		if ep == "/api/embed" {
			body, _ = json.Marshal(map[string]any{"model": model, "input": "", "keep_alive": 0})
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+ep, bytes.NewReader(body))
		if err != nil {
			lastErr = err
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		lastErr = fmt.Errorf("HTTP %d from %s", resp.StatusCode, ep)
	}
	if lastErr == nil {
		lastErr = errors.New("unload failed")
	}
	return lastErr
}

func (h *modelRouteHistoryStore) Clear(dataDir string) {
	h.mu.Lock()
	h.events = nil
	h.loaded = true
	dir := strings.TrimSpace(dataDir)
	h.loadedDir = dir
	if dir != "" {
		if err := atomicWriteFile(filepathJoin(dir, "models-route-history.json"), []byte("[]"), 0o600); err != nil {
			log.Printf("models-route-history: failed to persist clear: %v", err)
		}
	}
	h.mu.Unlock()
}

func filepathJoin(dir, name string) string {
	return strings.TrimRight(dir, "/") + "/" + name
}

// ExecuteModelAction executes one whitelisted safe model management action.
func ExecuteModelAction(ctx context.Context, dataDir string, req ModelActionRequest, ollamaBaseOverride string) (ModelActionResult, error) {
	act := strings.ToLower(strings.TrimSpace(req.Action))
	switch act {
	case "unload_ollama":
		nodeKey := strings.ToLower(strings.TrimSpace(req.NodeID))
		model := strings.TrimSpace(req.Model)
		if !isSafeModelName(model) {
			return ModelActionResult{}, errors.New("invalid model name")
		}
		baseURL := strings.TrimSpace(ollamaBaseOverride)
		if baseURL == "" {
			ip, ok := knownModelNodeTailscaleIP[nodeKey]
			if !ok {
				return ModelActionResult{}, fmt.Errorf("unsupported nodeId for direct Ollama unload: %s", nodeKey)
			}
			port := req.Port
			if port == 0 {
				port = 11444
			}
			if port != 11444 && port != 11434 {
				return ModelActionResult{}, fmt.Errorf("unsupported Ollama port: %d", port)
			}
			baseURL = fmt.Sprintf("http://%s:%d", ip, port)
		}
		if err := unloadOllamaOverHTTP(ctx, baseURL, model); err != nil {
			return ModelActionResult{}, fmt.Errorf("failed to unload %s on %s: %w", model, nodeKey, err)
		}
		return ModelActionResult{
			OK:      true,
			Action:  act,
			NodeID:  nodeKey,
			Model:   model,
			Message: fmt.Sprintf("已通知 %s 卸载驻留模型 %s (keep_alive=0)", strings.ToUpper(nodeKey), model),
		}, nil

	case "swap_lane_primary":
		laneKey := strings.ToLower(strings.TrimSpace(req.LaneID))
		pol := GlobalPolicy.Load(dataDir)
		idx := -1
		for i := range pol.Lanes {
			if strings.ToLower(strings.TrimSpace(pol.Lanes[i].ID)) == laneKey {
				idx = i
				break
			}
		}
		if idx < 0 {
			return ModelActionResult{}, fmt.Errorf("unknown laneId: %s", laneKey)
		}
		if len(pol.Lanes[idx].Targets) < 2 {
			return ModelActionResult{}, fmt.Errorf("lane %s has fewer than 2 targets to swap", laneKey)
		}
		pol.Lanes[idx].Targets[0], pol.Lanes[idx].Targets[1] = pol.Lanes[idx].Targets[1], pol.Lanes[idx].Targets[0]
		saved, err := GlobalPolicy.Save(dataDir, pol)
		if err != nil {
			return ModelActionResult{}, err
		}
		newPrimary := saved.Lanes[idx].Targets[0]
		return ModelActionResult{
			OK:      true,
			Action:  act,
			LaneID:  laneKey,
			NodeID:  newPrimary.NodeID,
			Model:   newPrimary.Model,
			Message: fmt.Sprintf("泳道 %s 首选已切换为 %s · %s", saved.Lanes[idx].Name, strings.ToUpper(newPrimary.NodeID), newPrimary.Model),
		}, nil

	case "reset_policy":
		def := defaultModelRoutingPolicy()
		if _, err := GlobalPolicy.Save(dataDir, def); err != nil {
			return ModelActionResult{}, err
		}
		return ModelActionResult{
			OK:      true,
			Action:  act,
			Message: "已恢复 7 条默认跨机模型调度策略与算力红线",
		}, nil

	case "clear_route_history":
		GlobalRouteHistory.Clear(dataDir)
		return ModelActionResult{
			OK:      true,
			Action:  act,
			Message: "已清空历史跨 App 调度流水记录",
		}, nil

	default:
		return ModelActionResult{}, fmt.Errorf("unsupported model action: %s", act)
	}
}

var allowedModelCoolerModes = []string{"conservative", "strong", "const", "weak", "3stage-conservative", "3stage-strong"}

// ExecuteCoolerModelAction dispatches a whitelisted external liquid-cooler mode switch via ActionBus.
func ExecuteCoolerModelAction(ctx context.Context, bus *cp.ActionBus, req ModelActionRequest, actorLabel string) (ModelActionResult, error) {
	if bus == nil {
		return ModelActionResult{}, errors.New("action bus unavailable")
	}
	nodeKey := strings.ToLower(strings.TrimSpace(req.NodeID))
	if nodeKey == "" {
		nodeKey = "m5"
	}
	mode := strings.ToLower(strings.TrimSpace(req.Model))
	op := "mode"
	if mode == "ensure" || mode == "restart" || mode == "status" {
		op = mode
		mode = ""
	} else if !slices.Contains(allowedModelCoolerModes, mode) {
		return ModelActionResult{}, fmt.Errorf("unsupported cooler mode %q (allowed: conservative, strong, const, weak)", req.Model)
	}
	args := map[string]any{"host": nodeKey, "op": op}
	if mode != "" {
		args["mode"] = mode
	}
	rec, err := bus.Dispatch(ctx, "cooler.control", args, actorLabel)
	if err != nil {
		return ModelActionResult{}, fmt.Errorf("水冷控温调度失败: %w", err)
	}
	msg := fmt.Sprintf("已下发 %s 水冷切档 (%s)", strings.ToUpper(nodeKey), req.Model)
	var payload struct {
		Message           string `json:"message"`
		Label             string `json:"label"`
		ObservedModeTitle string `json:"observedModeTitle"`
		Mode              string `json:"mode"`
	}
	if len(rec.Result) > 0 && json.Unmarshal(rec.Result, &payload) == nil {
		if strings.TrimSpace(payload.Message) != "" {
			msg = payload.Message
		}
		if payload.Mode != "" {
			GlobalMonitor.UpdateNodeCoolingMode(nodeKey, payload.ObservedModeTitle, payload.Mode, payload.Label)
		}
	}
	return ModelActionResult{
		OK:      true,
		Action:  "set_cooler_mode",
		NodeID:  nodeKey,
		Model:   req.Model,
		Message: msg,
	}, nil
}

// ExecuteCoolerPolicyAction updates M5 load×temperature auto-cooling thresholds or toggle via ActionBus.
func ExecuteCoolerPolicyAction(ctx context.Context, bus *cp.ActionBus, req ModelActionRequest, actorLabel string) (ModelActionResult, error) {
	if bus == nil {
		return ModelActionResult{}, errors.New("action bus unavailable")
	}
	nodeKey := strings.ToLower(strings.TrimSpace(req.NodeID))
	if nodeKey == "" {
		nodeKey = "m5"
	}
	args := map[string]any{"host": nodeKey, "op": "policy"}
	if req.AutoEnabled != nil {
		args["autoEnabled"] = *req.AutoEnabled
	}
	if req.FanLinkEnabled != nil {
		args["fanLinkEnabled"] = *req.FanLinkEnabled
	}
	if req.BoostTempC > 0 {
		args["boostTempC"] = req.BoostTempC
	}
	if req.MaxTempC > 0 {
		args["maxTempC"] = req.MaxTempC
	}
	if req.CooldownTempC > 0 {
		args["cooldownTempC"] = req.CooldownTempC
	}
	if req.BoostLoad1 > 0 {
		args["boostLoad1"] = req.BoostLoad1
	}
	if req.DewGuardDeltaC > 0 {
		args["dewGuardDeltaC"] = req.DewGuardDeltaC
	}
	if req.ClearHold {
		args["clearHold"] = true
	}
	rec, err := bus.Dispatch(ctx, "cooler.control", args, actorLabel)
	if err != nil {
		return ModelActionResult{}, fmt.Errorf("水冷智能策略更新失败: %w", err)
	}
	msg := "已更新 M5 负载×温度智能温控策略"
	var payload struct {
		Message string                  `json:"message"`
		Policy  *ModelNodeCoolingPolicy `json:"policy"`
	}
	if len(rec.Result) > 0 && json.Unmarshal(rec.Result, &payload) == nil {
		if strings.TrimSpace(payload.Message) != "" {
			msg = payload.Message
		}
		if payload.Policy != nil {
			GlobalMonitor.UpdateNodeCoolingPolicy(nodeKey, payload.Policy, req.ClearHold)
		}
	}
	return ModelActionResult{
		OK:      true,
		Action:  "set_cooler_policy",
		NodeID:  nodeKey,
		Message: msg,
	}, nil
}

// ExecuteCoolingSynergyAction switches M5 internal dual fans + external liquid cooler together.
func ExecuteCoolingSynergyAction(ctx context.Context, bus *cp.ActionBus, req ModelActionRequest, actorLabel string) (ModelActionResult, error) {
	if bus == nil {
		return ModelActionResult{}, errors.New("action bus unavailable")
	}
	nodeKey := strings.ToLower(strings.TrimSpace(req.NodeID))
	if nodeKey == "" {
		nodeKey = "m5"
	}
	preset := strings.ToLower(strings.TrimSpace(req.Model))
	if !slices.Contains([]string{"eco", "boost", "max", "auto"}, preset) {
		return ModelActionResult{}, fmt.Errorf("unsupported synergy preset %q (allowed: eco, boost, max, auto)", req.Model)
	}
	args := map[string]any{"host": nodeKey, "op": "synergy", "mode": preset}
	if req.TTLMin >= 5 && req.TTLMin <= 120 {
		args["ttlMin"] = req.TTLMin
	}
	rec, err := bus.Dispatch(ctx, "cooler.control", args, actorLabel)
	if err != nil {
		return ModelActionResult{}, fmt.Errorf("双冷协同切档失败: %w", err)
	}
	msg := fmt.Sprintf("已下发 %s 双冷协同场景 (%s)", strings.ToUpper(nodeKey), preset)
	var payload struct {
		Message string `json:"message"`
	}
	if len(rec.Result) > 0 && json.Unmarshal(rec.Result, &payload) == nil && strings.TrimSpace(payload.Message) != "" {
		msg = payload.Message
	}
	return ModelActionResult{OK: true, Action: "set_cooling_synergy", NodeID: nodeKey, Model: preset, Message: msg}, nil
}

// ExecuteInternalFanAction controls M5 internal AppleSMC dual fans via thermal.fan_control.
func ExecuteInternalFanAction(ctx context.Context, bus *cp.ActionBus, req ModelActionRequest, actorLabel string) (ModelActionResult, error) {
	if bus == nil {
		return ModelActionResult{}, errors.New("action bus unavailable")
	}
	nodeKey := strings.ToLower(strings.TrimSpace(req.NodeID))
	if nodeKey == "" {
		nodeKey = "m5"
	}
	mode := strings.ToLower(strings.TrimSpace(req.Model))
	if !slices.Contains([]string{"auto", "boost", "max"}, mode) {
		return ModelActionResult{}, fmt.Errorf("unsupported fan mode %q (allowed: auto, boost, max)", req.Model)
	}
	args := map[string]any{"host": nodeKey, "mode": mode}
	if req.TTLMin >= 5 && req.TTLMin <= 120 {
		args["ttlMin"] = req.TTLMin
	} else if mode != "auto" {
		args["ttlMin"] = 45
	}
	if _, err := bus.Dispatch(ctx, "thermal.fan_control", args, actorLabel); err != nil {
		return ModelActionResult{}, fmt.Errorf("本机风扇控制失败: %w", err)
	}
	label := map[string]string{"auto": "自动静音", "boost": "增压排风", "max": "满速 7826 RPM"}[mode]
	return ModelActionResult{
		OK:      true,
		Action:  "set_fan_mode",
		NodeID:  nodeKey,
		Model:   mode,
		Message: fmt.Sprintf("已切换 %s 本机双风扇为 %s (%s)", strings.ToUpper(nodeKey), label, strings.ToUpper(mode)),
	}, nil
}

// ExecuteDisplaySleepAction sleeps or wakes all displays on a macOS workstation (e.g. M5) while keeping the host awake.
func ExecuteDisplaySleepAction(ctx context.Context, bus *cp.ActionBus, req ModelActionRequest, actorLabel string) (ModelActionResult, error) {
	if bus == nil {
		return ModelActionResult{}, errors.New("action bus unavailable")
	}
	nodeKey := strings.ToLower(strings.TrimSpace(req.NodeID))
	if nodeKey == "" {
		nodeKey = "m5"
	}
	op := strings.ToLower(strings.TrimSpace(req.Model))
	if op == "" {
		op = "sleep"
	}
	if !slices.Contains([]string{"sleep", "wake", "toggle", "status"}, op) {
		return ModelActionResult{}, fmt.Errorf("unsupported display op %q (allowed: sleep, wake, toggle, status)", req.Model)
	}
	rec, err := bus.Dispatch(ctx, "display.control", map[string]any{"host": nodeKey, "op": op}, actorLabel)
	if err != nil {
		return ModelActionResult{}, fmt.Errorf("屏幕控制下发失败: %w", err)
	}
	msg := map[string]string{
		"sleep":  "已熄屏休眠全部显示器（本机算力与服务保持在线）",
		"wake":   "已唤醒全部显示器",
		"toggle": "已切换显示器休眠/唤醒状态",
		"status": "已刷新显示器状态",
	}[op]
	var payload struct {
		Message string `json:"message"`
	}
	if len(rec.Result) > 0 && json.Unmarshal(rec.Result, &payload) == nil && strings.TrimSpace(payload.Message) != "" {
		msg = payload.Message
	}
	return ModelActionResult{
		OK:      true,
		Action:  "set_display_sleep",
		NodeID:  nodeKey,
		Model:   op,
		Message: msg,
	}, nil
}
