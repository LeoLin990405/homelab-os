package models

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"homelab-agent/internal/incidents"
)

const (
	modelMonitorDefaultTTLSec    = 90
	modelMonitorMaxNodes         = 32
	modelMonitorMaxRecentCalls   = 30
	modelMonitorConfirmThreshold = 2
	modelMonitorClearThreshold   = 2
)

// ModelEngineInfo describes one local model inference server/runtime running on a host.
type ModelEngineInfo struct {
	ID              string   `json:"id"`
	Kind            string   `json:"kind"` // ollama | mlx | lmstudio | llamacpp | vllm | gateway | custom
	Label           string   `json:"label"`
	Endpoint        string   `json:"endpoint,omitempty"`
	Port            int      `json:"port,omitempty"`
	PID             int      `json:"pid,omitempty"`
	Status          string   `json:"status"` // online | degraded | offline
	LatencyMs       int      `json:"latencyMs,omitempty"`
	RSSMB           float64  `json:"rssMb,omitempty"`
	CPUPct          float64  `json:"cpuPct,omitempty"`
	LoadedCount     int      `json:"loadedCount"`
	InstalledCount  int      `json:"installedCount"`
	InstalledModels []string `json:"installedModels,omitempty"`
	Error           string   `json:"error,omitempty"`
}

// LoadedModelInfo describes one model currently resident in VRAM / Apple Silicon Unified Memory.
type LoadedModelInfo struct {
	EngineID      string  `json:"engineId"`
	EngineKind    string  `json:"engineKind"`
	Name          string  `json:"name"`
	Family        string  `json:"family,omitempty"`
	ParameterSize string  `json:"parameterSize,omitempty"`
	Quantization  string  `json:"quantization,omitempty"`
	VRAMGB        float64 `json:"vramGb"`
	RAMGB         float64 `json:"ramGb,omitempty"`
	ContextLen    int     `json:"contextLen,omitempty"`
	Processor     string  `json:"processor,omitempty"` // e.g. "100% GPU" | "CPU/GPU" | "MLX"
	ExpiresAt     string  `json:"expiresAt,omitempty"`
	CallerHint    string  `json:"callerHint,omitempty"`
}

// ModelCallerInfo maps a live App / process / remote host to the local engine and model it is using.
type ModelCallerInfo struct {
	AppName    string  `json:"appName"`
	PID        int     `json:"pid,omitempty"`
	ProcessCmd string  `json:"processCmd,omitempty"`
	RemoteHost string  `json:"remoteHost,omitempty"`
	EngineID   string  `json:"engineId"`
	Port       int     `json:"port,omitempty"`
	ModelName  string  `json:"modelName,omitempty"`
	State      string  `json:"state"` // active | preload | idle | tunnel
	RSSMB      float64 `json:"rssMb,omitempty"`
	CPUPct     float64 `json:"cpuPct,omitempty"`
}

// ModelCallEvent records a recent inference/embedding HTTP request parsed from engine logs.
type ModelCallEvent struct {
	TS         string  `json:"ts"`
	EngineID   string  `json:"engineId"`
	Method     string  `json:"method,omitempty"`
	Path       string  `json:"path,omitempty"`
	ModelName  string  `json:"modelName,omitempty"`
	CallerApp  string  `json:"callerApp,omitempty"`
	ClientIP   string  `json:"clientIp,omitempty"`
	StatusCode int     `json:"statusCode"`
	LatencyMs  float64 `json:"latencyMs"`
	Error      string  `json:"error,omitempty"`
}

// ModelAnomaly describes a detected model runtime or hardware-resource issue on a host.
type ModelAnomaly struct {
	Code      string `json:"code"`     // engine_down | engine_timeout | call_errors | memory_pressure | vram_overload | thermal_throttle
	Severity  string `json:"severity"` // critical | warn
	EngineID  string `json:"engineId,omitempty"`
	ModelName string `json:"modelName,omitempty"`
	Title     string `json:"title"`
	Summary   string `json:"summary"`
}

// ModelGPULease represents one active cross-process GPU compute lease (sa-gpu-lease).
type ModelGPULease struct {
	ID              string  `json:"id"`
	Owner           string  `json:"owner"`
	Workload        string  `json:"workload"`
	Model           string  `json:"model,omitempty"`
	Priority        int     `json:"priority"`
	EstimatedVRAMGB float64 `json:"estimatedVramGb"`
	Heavy           bool    `json:"heavy"`
	PID             int     `json:"pid,omitempty"`
	AcquiredAt      int64   `json:"acquiredAt,omitempty"`
	ExpiresAt       int64   `json:"expiresAt,omitempty"`
}

// ModelGPUWaiter represents a caller queued waiting for a GPU lease.
type ModelGPUWaiter struct {
	ID          string `json:"id"`
	Owner       string `json:"owner"`
	Workload    string `json:"workload"`
	Priority    int    `json:"priority"`
	PID         int    `json:"pid,omitempty"`
	RequestedAt int64  `json:"requestedAt,omitempty"`
}

// ModelGPUBudget captures a node's L0 resident reservation and dynamic GPU lease pool.
type ModelGPUBudget struct {
	MaxTotalVRAMGB         float64            `json:"maxTotalVramGb"`
	MaxConcurrentHeavyJobs int                `json:"maxConcurrentHeavyJobs"`
	ReservedVRAMGB         map[string]float64 `json:"reservedVramGb,omitempty"`
	ReservedTotalGB        float64            `json:"reservedTotalGb"`
	ActiveVRAMGB           float64            `json:"activeVramGb"`
	AvailableVRAMGB        float64            `json:"availableVramGb"`
	ActiveHeavy            int                `json:"activeHeavy"`
	Leases                 []ModelGPULease    `json:"leases"`
	Waiters                []ModelGPUWaiter   `json:"waiters"`
}

// ModelNodeCoolingPolicy captures thresholds for M5 dual-cooling (internal fan × liquid cooler) linkage.
type ModelNodeCoolingPolicy struct {
	AutoEnabled         bool    `json:"autoEnabled"`
	FanLinkEnabled      *bool   `json:"fanLinkEnabled,omitempty"`
	BoostTempC          float64 `json:"boostTempC"`
	MaxTempC            float64 `json:"maxTempC,omitempty"`
	CooldownTempC       float64 `json:"cooldownTempC"`
	BoostLoad1          float64 `json:"boostLoad1"`
	BoostLoadMinTempC   float64 `json:"boostLoadMinTempC,omitempty"`
	BoostSustainSamples int     `json:"boostSustainSamples,omitempty"`
	CooldownHoldSec     int     `json:"cooldownHoldSec,omitempty"`
	DewGuardDeltaC      float64 `json:"dewGuardDeltaC"`
	ManualHoldSec       int     `json:"manualHoldSec,omitempty"`
	UpdatedAt           int64   `json:"updatedAt,omitempty"`
}

// ModelNodeFanChannel describes one hardware fan channel reported by AppleSMC / homelab-fanctl.
type ModelNodeFanChannel struct {
	ID        int    `json:"id"`
	RPM       int    `json:"rpm"`
	MinRPM    int    `json:"minRpm"`
	MaxRPM    int    `json:"maxRpm"`
	TargetRPM int    `json:"targetRpm"`
	Mode      string `json:"mode"`
	Duty      int    `json:"duty"`
}

// ModelNodeInternalFan captures M5 internal dual-fan SMC status & homelab-fanctl daemon policy.
type ModelNodeInternalFan struct {
	Available    bool                  `json:"available"`
	Daemon       bool                  `json:"daemon,omitempty"`
	Policy       string                `json:"policy,omitempty"` // auto | boost | max
	Source       string                `json:"source,omitempty"`
	RemainingSec int                   `json:"remainingSec,omitempty"`
	AutoGuard    bool                  `json:"autoGuard,omitempty"`
	CPUAvgC      float64               `json:"cpuAvgC,omitempty"`
	CPUMaxC      float64               `json:"cpuMaxC,omitempty"`
	BatteryTempC float64               `json:"batteryTempC,omitempty"`
	Fans         []ModelNodeFanChannel `json:"fans,omitempty"`
	Error        string                `json:"error,omitempty"`
}

// ModelNodeMemoryDetail breaks down Apple Silicon unified memory pages from vm_stat.
type ModelNodeMemoryDetail struct {
	ActiveGB     float64 `json:"activeGb"`
	WiredGB      float64 `json:"wiredGb"`
	CompressedGB float64 `json:"compressedGb"`
	CachedGB     float64 `json:"cachedGb"`
	InactiveGB   float64 `json:"inactiveGb,omitempty"`
}

// ModelNodeTopProcess identifies one top memory-consuming process on a workstation node.
type ModelNodeTopProcess struct {
	Name   string  `json:"name"`
	PID    int     `json:"pid"`
	RSSGB  float64 `json:"rssGb"`
	CPUPct float64 `json:"cpuPct"`
}

// ModelNodeCoolingEvent records one auto or manual cooler mode transition.
type ModelNodeCoolingEvent struct {
	TS        int64   `json:"ts"`
	Source    string  `json:"source"`
	FromMode  string  `json:"fromMode,omitempty"`
	ToMode    string  `json:"toMode"`
	Label     string  `json:"label,omitempty"`
	Reason    string  `json:"reason,omitempty"`
	CPUPeakC  float64 `json:"cpuPeakC,omitempty"`
	DewDeltaC float64 `json:"dewDeltaC,omitempty"`
	OK        bool    `json:"ok"`
	Error     string  `json:"error,omitempty"`
}

// ModelNodeCoolingAuto captures live state-machine status of the M5 auto-cooling governor.
type ModelNodeCoolingAuto struct {
	Enabled                bool                    `json:"enabled"`
	State                  string                  `json:"state"` // idle_conservative | load_boost | dew_guard | manual_hold | disabled | disconnected | permission_needed
	Reason                 string                  `json:"reason,omitempty"`
	ManualHoldRemainingSec int                     `json:"manualHoldRemainingSec,omitempty"`
	AccessibilityRequired  bool                    `json:"accessibilityRequired,omitempty"`
	LastSwitchAt           int64                   `json:"lastSwitchAt,omitempty"`
	LastSwitchMode         string                  `json:"lastSwitchMode,omitempty"`
	LastSwitchReason       string                  `json:"lastSwitchReason,omitempty"`
	Policy                 *ModelNodeCoolingPolicy `json:"policy,omitempty"`
	RecentEvents           []ModelNodeCoolingEvent `json:"recentEvents,omitempty"`
}

// ModelNodeCoolingTelemetry captures live chip temperatures and external water-cooler status (e.g. TempMonitor).
type ModelNodeCoolingTelemetry struct {
	Source      string                `json:"source,omitempty"`
	DeviceName  string                `json:"deviceName,omitempty"`
	Connected   bool                  `json:"connected"`
	ModeTitle   string                `json:"modeTitle,omitempty"`
	Preset      string                `json:"preset,omitempty"`
	PresetLabel string                `json:"presetLabel,omitempty"`
	CPUTempC    float64               `json:"cpuTempC,omitempty"`
	CPUHottestC float64               `json:"cpuHottestC,omitempty"`
	GPUTempC    float64               `json:"gpuTempC,omitempty"`
	GPUHottestC float64               `json:"gpuHottestC,omitempty"`
	EnvTempC    float64               `json:"envTempC,omitempty"`
	WaterTempC  float64               `json:"waterTempC,omitempty"`
	LeftPlateC  float64               `json:"leftPlateC,omitempty"`
	RightPlateC float64               `json:"rightPlateC,omitempty"`
	FanPct      int                   `json:"fanPct,omitempty"`
	PumpPct     int                   `json:"pumpPct,omitempty"`
	PowerPct    int                   `json:"powerPct,omitempty"`
	DewDeltaC   float64               `json:"dewDeltaC,omitempty"`
	SampledAt   int64                 `json:"sampledAt,omitempty"`
	InternalFan *ModelNodeInternalFan `json:"internalFan,omitempty"`
	Auto        *ModelNodeCoolingAuto `json:"auto,omitempty"`
}

// ModelNodeSnapshot is pushed periodically by each model-capable machine (M5, M4a, etc.).
type ModelNodeSnapshot struct {
	NodeID         string            `json:"nodeId"`
	HostName       string            `json:"hostName"`
	OS             string            `json:"os,omitempty"`
	Arch           string            `json:"arch,omitempty"`
	CollectedAt    int64             `json:"collectedAt"` // Unix ms
	ReceivedAt     int64             `json:"receivedAt"`  // Unix ms (server-side)
	TTLSec         int               `json:"ttlSec,omitempty"`
	Stale          bool              `json:"stale"`
	MemoryTotalGB  float64           `json:"memoryTotalGb"`
	MemoryUsedGB   float64           `json:"memoryUsedGb"`
	MemoryFreePct  float64           `json:"memoryFreePct"`
	SwapUsedGB     float64           `json:"swapUsedGb"`
	MemoryPressure string            `json:"memoryPressure,omitempty"` // normal | warn | critical
	ThermalState   string            `json:"thermalState,omitempty"`   // nominal | fair | serious | critical
	CPULoad1       float64           `json:"cpuLoad1,omitempty"`
	Engines        []ModelEngineInfo `json:"engines"`
	LoadedModels   []LoadedModelInfo `json:"loadedModels"`
	ActiveCallers  []ModelCallerInfo `json:"activeCallers"`
	RecentCalls    []ModelCallEvent  `json:"recentCalls"`
	Anomalies      []ModelAnomaly             `json:"anomalies"`
	GPUBudget      *ModelGPUBudget            `json:"gpuBudget,omitempty"`
	Cooling        *ModelNodeCoolingTelemetry `json:"cooling,omitempty"`
	MemoryDetail   *ModelNodeMemoryDetail     `json:"memoryDetail,omitempty"`
	TopProcesses   []ModelNodeTopProcess      `json:"topProcesses,omitempty"`
}

// ModelFleetSummary aggregates fleet-wide local model health metrics.
type ModelFleetSummary struct {
	TotalNodes      int     `json:"totalNodes"`
	OnlineNodes     int     `json:"onlineNodes"`
	TotalEngines    int     `json:"totalEngines"`
	OnlineEngines   int     `json:"onlineEngines"`
	DegradedEngines int     `json:"degradedEngines"`
	LoadedModels    int     `json:"loadedModels"`
	TotalVRAMGB     float64 `json:"totalVramGb"`
	ActiveCallers   int     `json:"activeCallers"`
	AnomalyCount    int     `json:"anomalyCount"`
	RecentErrors    int     `json:"recentErrors"`
}

// ModelFleetSnapshot is returned by GET /api/v2/models and MCP homelab_models_status.
type ModelFleetSnapshot struct {
	OK               bool                   `json:"ok"`
	GeneratedAt      int64                  `json:"generatedAt"`
	Summary          ModelFleetSummary      `json:"summary"`
	Nodes            []ModelNodeSnapshot    `json:"nodes"`
	Routing          []ModelLaneLiveStatus  `json:"routing,omitempty"`
	Policy           *ModelRoutingPolicy    `json:"policy,omitempty"`
	ConnectedClients []ModelConnectedClient `json:"connectedClients,omitempty"`
	RecentRoutes     []ModelRouteEvent      `json:"recentRoutes,omitempty"`
}

// ModelIngestResult summarizes side effects of ingesting a node snapshot.
type ModelIngestResult struct {
	OK                bool `json:"ok"`
	NewNode           bool `json:"newNode"`
	ReportedIncidents int  `json:"reportedIncidents"`
	ResolvedIncidents int  `json:"resolvedIncidents"`
	AnomalyCount      int  `json:"anomalyCount"`
}

// ModelMonitorStore holds per-node local model snapshots and coordinates anomaly incident sync.
type ModelMonitorStore struct {
	mu              sync.RWMutex
	loadedDir       string
	nodes           map[string]*ModelNodeSnapshot
	anomalyStreaks  map[string]int    // fingerprint -> consecutive seen count
	clearStreaks    map[string]int    // fingerprint -> consecutive absent count
	activeIncidents map[string]string // fingerprint -> incidentID
}

func newModelMonitorStore() *ModelMonitorStore {
	return &ModelMonitorStore{
		nodes:           make(map[string]*ModelNodeSnapshot),
		anomalyStreaks:  make(map[string]int),
		clearStreaks:    make(map[string]int),
		activeIncidents: make(map[string]string),
	}
}

var GlobalMonitor = newModelMonitorStore()

func (s *ModelMonitorStore) ensureLoadedLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" || s.loadedDir == dir {
		return
	}
	s.loadedDir = dir
	raw, err := os.ReadFile(filepath.Join(dir, "models-telemetry.json"))
	if err != nil || len(raw) == 0 {
		return
	}
	var saved map[string]*ModelNodeSnapshot
	if err := json.Unmarshal(raw, &saved); err != nil {
		log.Printf("models-monitor: failed to parse models-telemetry.json: %v", err)
		return
	}
	for k, v := range saved {
		if v != nil && strings.TrimSpace(v.NodeID) != "" {
			s.nodes[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}
}

func (s *ModelMonitorStore) persistLocked(dataDir string) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return
	}
	raw, err := json.Marshal(s.nodes)
	if err != nil {
		log.Printf("models-monitor: marshal failed: %v", err)
		return
	}
	if err := atomicWriteFile(filepath.Join(dir, "models-telemetry.json"), raw, 0o600); err != nil {
		log.Printf("models-monitor: persist failed: %v", err)
	}
}

func modelAnomalyFingerprint(nodeID string, a ModelAnomaly) string {
	parts := []string{"model", strings.ToLower(strings.TrimSpace(nodeID)), strings.ToLower(strings.TrimSpace(a.Code))}
	if eid := strings.ToLower(strings.TrimSpace(a.EngineID)); eid != "" {
		parts = append(parts, eid)
	}
	return strings.Join(parts, ":")
}

// augmentServerAnomalies adds host-level guardrails even if a probe didn't explicitly flag them.
func augmentServerAnomalies(snap *ModelNodeSnapshot) {
	have := make(map[string]bool, len(snap.Anomalies))
	for _, a := range snap.Anomalies {
		have[modelAnomalyFingerprint(snap.NodeID, a)] = true
	}
	addIfNew := func(a ModelAnomaly) {
		fp := modelAnomalyFingerprint(snap.NodeID, a)
		if !have[fp] {
			snap.Anomalies = append(snap.Anomalies, a)
			have[fp] = true
		}
	}

	if snap.MemoryTotalGB > 0 {
		var totalVRAM float64
		for _, m := range snap.LoadedModels {
			totalVRAM += m.VRAMGB
		}
		if totalVRAM/snap.MemoryTotalGB >= 0.78 {
			addIfNew(ModelAnomaly{
				Code:     "vram_overload",
				Severity: "warn",
				Title:    fmt.Sprintf("%s 本地模型显存占用过高", snap.HostName),
				Summary:  fmt.Sprintf("已加载模型占用 %.1f GB / %.0f GB 统一内存（%.0f%%），建议卸载闲置大模型或分流到 M4a", totalVRAM, snap.MemoryTotalGB, (totalVRAM/snap.MemoryTotalGB)*100),
			})
		}
	}
	mp := strings.ToLower(strings.TrimSpace(snap.MemoryPressure))
	if mp == "critical" {
		addIfNew(ModelAnomaly{
			Code:     "memory_pressure",
			Severity: "critical",
			Title:    fmt.Sprintf("%s 统一内存压力告警（严重）", snap.HostName),
			Summary:  fmt.Sprintf("空闲内存 %.0f%%，Swap %.1f GB，本地模型可能触发 OOM 或剧烈卡顿", snap.MemoryFreePct, snap.SwapUsedGB),
		})
	} else if mp == "warn" && snap.SwapUsedGB >= 4.0 {
		addIfNew(ModelAnomaly{
			Code:     "memory_pressure",
			Severity: "warn",
			Title:    fmt.Sprintf("%s 内存压力升高且 Swap 偏大", snap.HostName),
			Summary:  fmt.Sprintf("空闲内存 %.0f%%，Swap 已用 %.1f GB，建议关注正在驻留的本地模型", snap.MemoryFreePct, snap.SwapUsedGB),
		})
	}
	th := strings.ToLower(strings.TrimSpace(snap.ThermalState))
	if th == "critical" || th == "serious" {
		sev := "warn"
		if th == "critical" {
			sev = "critical"
		}
		addIfNew(ModelAnomaly{
			Code:     "thermal_throttle",
			Severity: sev,
			Title:    fmt.Sprintf("%s 触发热节流（%s）", snap.HostName, th),
			Summary:  "连续本地推理导致设备温度偏高，算力已受限，建议降载或迁移推理任务",
		})
	}
}

// Ingest validates and stores a node snapshot, then syncs confirmed anomalies into the IncidentBus.
func (s *ModelMonitorStore) Ingest(dataDir string, snap ModelNodeSnapshot, now time.Time) (ModelIngestResult, error) {
	nodeID := strings.ToLower(strings.TrimSpace(snap.NodeID))
	if nodeID == "" || len(nodeID) > 64 {
		return ModelIngestResult{}, errors.New("nodeId is required (1-64 chars)")
	}
	snap.NodeID = nodeID
	if strings.TrimSpace(snap.HostName) == "" {
		snap.HostName = nodeID
	}
	if snap.CollectedAt <= 0 {
		snap.CollectedAt = now.UnixMilli()
	}
	snap.ReceivedAt = now.UnixMilli()
	if snap.TTLSec <= 0 {
		snap.TTLSec = modelMonitorDefaultTTLSec
	}
	if len(snap.RecentCalls) > modelMonitorMaxRecentCalls {
		snap.RecentCalls = snap.RecentCalls[:modelMonitorMaxRecentCalls]
	}
	if snap.Engines == nil {
		snap.Engines = []ModelEngineInfo{}
	}
	if snap.LoadedModels == nil {
		snap.LoadedModels = []LoadedModelInfo{}
	}
	if snap.ActiveCallers == nil {
		snap.ActiveCallers = []ModelCallerInfo{}
	}
	if snap.RecentCalls == nil {
		snap.RecentCalls = []ModelCallEvent{}
	}
	if snap.Anomalies == nil {
		snap.Anomalies = []ModelAnomaly{}
	}
	augmentServerAnomalies(&snap)

	var toReport []incidents.IncidentReportInput
	var toResolve []string

	s.mu.Lock()
	s.ensureLoadedLocked(dataDir)
	_, existed := s.nodes[nodeID]
	if !existed && len(s.nodes) >= modelMonitorMaxNodes {
		s.mu.Unlock()
		return ModelIngestResult{}, errors.New("model monitor node capacity reached")
	}
	cp := snap
	s.nodes[nodeID] = &cp

	// Sync anomalies with 2-sample confirmation & 2-sample recovery debounce.
	prefix := "model:" + nodeID + ":"
	liveByFP := make(map[string]ModelAnomaly, len(snap.Anomalies))
	for _, a := range snap.Anomalies {
		sev := strings.ToLower(strings.TrimSpace(a.Severity))
		if sev != "critical" && sev != "warn" {
			sev = "warn"
		}
		a.Severity = sev
		fp := modelAnomalyFingerprint(nodeID, a)
		liveByFP[fp] = a
		s.clearStreaks[fp] = 0
		s.anomalyStreaks[fp]++
		if s.anomalyStreaks[fp] >= modelMonitorConfirmThreshold {
			toReport = append(toReport, incidents.IncidentReportInput{
				Fingerprint: fp,
				Severity:    a.Severity,
				Category:    "local-model",
				NodeID:      nodeID,
				Title:       a.Title,
				Summary:     a.Summary,
				Cause:       a.Code,
			})
		}
	}

	for fp := range s.anomalyStreaks {
		if !strings.HasPrefix(fp, prefix) {
			continue
		}
		if _, alive := liveByFP[fp]; !alive {
			delete(s.anomalyStreaks, fp)
		}
	}
	for fp, incID := range s.activeIncidents {
		if !strings.HasPrefix(fp, prefix) {
			continue
		}
		if _, alive := liveByFP[fp]; !alive {
			s.clearStreaks[fp]++
			if s.clearStreaks[fp] >= modelMonitorClearThreshold {
				toResolve = append(toResolve, incID)
				delete(s.activeIncidents, fp)
				delete(s.clearStreaks, fp)
			}
		}
	}
	s.persistLocked(dataDir)
	s.mu.Unlock()

	res := ModelIngestResult{
		OK:           true,
		NewNode:      !existed,
		AnomalyCount: len(snap.Anomalies),
	}
	for _, rep := range toReport {
		inc, created, err := incidents.GlobalBus.Report(dataDir, rep, now)
		if err == nil && inc.ID != "" {
			s.mu.Lock()
			s.activeIncidents[rep.Fingerprint] = inc.ID
			s.mu.Unlock()
			if created {
				res.ReportedIncidents++
			}
		}
	}
	for _, incID := range toResolve {
		if _, _, _, err := incidents.GlobalBus.Resolve(dataDir, incidents.IncidentResolveInput{
			IncidentID: incID,
			VerifyNote: "auto-resolved: local model probe healthy for 2 consecutive scans",
			Force:      true,
		}, nil, now); err == nil {
			res.ResolvedIncidents++
		}
	}
	return res, nil
}

func modelNodeSortRank(nodeID string) int {
	switch strings.ToLower(strings.TrimSpace(nodeID)) {
	case "m5":
		return 0
	case "m4a":
		return 1
	case "m2":
		return 2
	case "flash":
		return 3
	default:
		return 10
	}
}

// Snapshot returns the current fleet-wide local model telemetry view.
func (s *ModelMonitorStore) Snapshot(dataDir string, now time.Time) ModelFleetSnapshot {
	s.mu.Lock()
	s.ensureLoadedLocked(dataDir)
	nodes := make([]ModelNodeSnapshot, 0, len(s.nodes))
	nowMs := now.UnixMilli()
	var sum ModelFleetSummary
	for _, n := range s.nodes {
		if n == nil {
			continue
		}
		item := *n
		ttlSec := item.TTLSec
		if ttlSec <= 0 {
			ttlSec = modelMonitorDefaultTTLSec
		}
		item.Stale = nowMs-item.ReceivedAt > int64(ttlSec)*1000
		nodes = append(nodes, item)

		sum.TotalNodes++
		if !item.Stale {
			sum.OnlineNodes++
		}
		for _, eng := range item.Engines {
			sum.TotalEngines++
			if !item.Stale {
				if eng.Status == "online" {
					sum.OnlineEngines++
				} else {
					sum.DegradedEngines++
				}
			}
		}
		if !item.Stale {
			sum.LoadedModels += len(item.LoadedModels)
			for _, m := range item.LoadedModels {
				sum.TotalVRAMGB += m.VRAMGB
			}
			sum.ActiveCallers += len(item.ActiveCallers)
			sum.AnomalyCount += len(item.Anomalies)
			for _, ev := range item.RecentCalls {
				if ev.StatusCode >= 500 || ev.Error != "" {
					sum.RecentErrors++
				}
			}
		}
	}
	s.mu.Unlock()

	sum.TotalVRAMGB = round2(sum.TotalVRAMGB)
	sort.Slice(nodes, func(i, j int) bool {
		ri, rj := modelNodeSortRank(nodes[i].NodeID), modelNodeSortRank(nodes[j].NodeID)
		if ri != rj {
			return ri < rj
		}
		return nodes[i].NodeID < nodes[j].NodeID
	})
	return ModelFleetSnapshot{
		OK:          true,
		GeneratedAt: nowMs,
		Summary:     sum,
		Nodes:       nodes,
	}
}

// UpdateNodeCoolingMode optimistically updates the cached cooler preset after a verified switch.
func (s *ModelMonitorStore) UpdateNodeCoolingMode(nodeID, modeTitle, preset, presetLabel string) {
	key := strings.ToLower(strings.TrimSpace(nodeID))
	if key == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, ok := s.nodes[key]; ok && n != nil && n.Cooling != nil {
		if strings.TrimSpace(modeTitle) != "" {
			n.Cooling.ModeTitle = strings.TrimSpace(modeTitle)
		}
		if strings.TrimSpace(preset) != "" {
			n.Cooling.Preset = strings.TrimSpace(preset)
		}
		if strings.TrimSpace(presetLabel) != "" {
			n.Cooling.PresetLabel = strings.TrimSpace(presetLabel)
		}
	}
}

// UpdateNodeCoolingPolicy optimistically refreshes cached auto-cooling policy after update.
func (s *ModelMonitorStore) UpdateNodeCoolingPolicy(nodeID string, pol *ModelNodeCoolingPolicy, clearHold bool) {
	key := strings.ToLower(strings.TrimSpace(nodeID))
	if key == "" || pol == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if n, ok := s.nodes[key]; ok && n != nil && n.Cooling != nil {
		if n.Cooling.Auto == nil {
			n.Cooling.Auto = &ModelNodeCoolingAuto{}
		}
		cpPol := *pol
		n.Cooling.Auto.Enabled = pol.AutoEnabled
		n.Cooling.Auto.Policy = &cpPol
		if clearHold {
			n.Cooling.Auto.ManualHoldRemainingSec = 0
			if n.Cooling.Auto.State == "manual_hold" {
				n.Cooling.Auto.State = "idle_conservative"
			}
		}
		if !pol.AutoEnabled {
			n.Cooling.Auto.State = "disabled"
		}
	}
}
