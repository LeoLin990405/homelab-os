package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	cp "homelab-agent/internal/controlplane"
	"homelab-agent/internal/mcp"
	"homelab-agent/internal/model"
)

const (
	defaultTimeoutSec = 30
	maxResponseBytes  = 4 << 20
)

// Config holds runtime settings for the hl CLI.
type Config struct {
	HubURL  string
	Token   string
	JSONOut bool
	Timeout time.Duration
}

// SmartInsightAction mirrors the Hub live insight suggested action.
type SmartInsightAction struct {
	Label  string         `json:"label"`
	Action string         `json:"action"`
	Args   map[string]any `json:"args,omitempty"`
}

// SmartInsightItem mirrors one item from /api/v2/insights/live.
type SmartInsightItem struct {
	ID       string              `json:"id"`
	Severity string              `json:"severity"`
	Category string              `json:"category"`
	NodeID   string              `json:"nodeId,omitempty"`
	Title    string              `json:"title"`
	Summary  string              `json:"summary"`
	Cause    string              `json:"cause,omitempty"`
	Action   *SmartInsightAction `json:"action,omitempty"`
}

// LiveInsightsResponse mirrors GET /api/v2/insights/live.
type LiveInsightsResponse struct {
	GeneratedAt int64              `json:"generatedAt"`
	HealthScore int                `json:"healthScore"`
	StatusLabel string             `json:"statusLabel"`
	Summary     string             `json:"summary"`
	Items       []SmartInsightItem `json:"items"`
}

// MachinesResponse mirrors GET /api/v2/machines.
type MachinesResponse struct {
	Fleet  mcp.FleetStatusResult `json:"fleet"`
	Spoke  *model.SpokeSnapshot  `json:"spoke,omitempty"`
	Spokes []cp.SpokeInfo        `json:"spokes,omitempty"`
}

// MachinesQuery holds optional filters for GET /api/v2/machines.
type MachinesQuery struct {
	Group      string
	Tag        string
	OnlineOnly bool
	AlertsOnly bool
}

// ActionsResponse mirrors GET /api/v2/actions.
type ActionsResponse struct {
	Spokes  []cp.SpokeInfo    `json:"spokes"`
	Catalog []cp.ActionSpec   `json:"catalog"`
	Recent  []cp.ActionRecord `json:"recent"`
}

// FleetHistorySample mirrors one sample from /api/v2/fleet/history.
type FleetHistorySample struct {
	At        int64    `json:"at"`
	Online    bool     `json:"online"`
	TempC     *float64 `json:"tempC,omitempty"`
	Load1     *float64 `json:"load1,omitempty"`
	MemPct    *float64 `json:"memPct,omitempty"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
}

// FleetHistoryResponse mirrors GET /api/v2/fleet/history.
type FleetHistoryResponse struct {
	WindowHours int                             `json:"windowHours"`
	StepSec     int                             `json:"stepSec"`
	Nodes       map[string][]FleetHistorySample `json:"nodes"`
}

// MemoryProcEntry mirrors one process row in machine.memory_inspect.
type MemoryProcEntry struct {
	PID    int     `json:"pid"`
	Name   string  `json:"name"`
	RSSMB  float64 `json:"rssMb"`
	MemPct float64 `json:"memPct"`
	Cmd    string  `json:"cmd,omitempty"`
}

// OllamaLoadedModel mirrors one loaded Ollama model in machine.memory_inspect.
type OllamaLoadedModel struct {
	Name      string `json:"name"`
	Size      string `json:"size,omitempty"`
	Processor string `json:"processor,omitempty"`
	Until     string `json:"until,omitempty"`
}

// MemoryInspectResult mirrors the machine.memory_inspect action result.
type MemoryInspectResult struct {
	Host         string              `json:"host"`
	OS           string              `json:"os,omitempty"`
	TotalGB      float64             `json:"totalGb"`
	UsedGB       float64             `json:"usedGb"`
	AvailGB      float64             `json:"availGb"`
	WiredGB      float64             `json:"wiredGb,omitempty"`
	CompressedGB float64             `json:"compressedGb,omitempty"`
	CacheGB      float64             `json:"cacheGb,omitempty"`
	SwapUsedGB   float64             `json:"swapUsedGb,omitempty"`
	SwapTotalGB  float64             `json:"swapTotalGb,omitempty"`
	Pressure     string              `json:"pressure,omitempty"`
	OOMEvents    int                 `json:"oomEvents,omitempty"`
	TopMemProcs  []MemoryProcEntry   `json:"topMemProcs,omitempty"`
	OllamaLoaded []OllamaLoadedModel `json:"ollamaLoaded,omitempty"`
}

// StorageMountEntry mirrors one mount row in machine.storage_inspect.
type StorageMountEntry struct {
	Mount   string  `json:"mount"`
	FS      string  `json:"fs,omitempty"`
	TotalGB float64 `json:"totalGb"`
	UsedGB  float64 `json:"usedGb"`
	AvailGB float64 `json:"availGb"`
	UsedPct float64 `json:"usedPct"`
}

// StorageCacheEntry mirrors one regenerable cache entry in machine.storage_inspect.
type StorageCacheEntry struct {
	Target   string  `json:"target"`
	Label    string  `json:"label,omitempty"`
	Path     string  `json:"path,omitempty"`
	SizeMB   float64 `json:"sizeMb"`
	SafeAuto bool    `json:"safeAuto"`
	Note     string  `json:"note,omitempty"`
}

// StorageInspectResult mirrors the machine.storage_inspect action result.
type StorageInspectResult struct {
	Host   string              `json:"host"`
	OS     string              `json:"os,omitempty"`
	Mounts []StorageMountEntry `json:"mounts,omitempty"`
	Caches []StorageCacheEntry `json:"caches,omitempty"`
}

// AITriageFinding mirrors one finding from POST /api/v2/ai/triage.
type AITriageFinding struct {
	Category string `json:"category"`
	Severity string `json:"severity"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
}

// AITriageRecommendation mirrors one remediation recommendation from POST /api/v2/ai/triage.
type AITriageRecommendation struct {
	ID               string         `json:"id"`
	Title            string         `json:"title"`
	Reason           string         `json:"reason"`
	Tier             string         `json:"tier"`
	Action           string         `json:"action"`
	Args             map[string]any `json:"args,omitempty"`
	EstimatedReclaim string         `json:"estimatedReclaim,omitempty"`
}

// AITriageResponse mirrors POST /api/v2/ai/triage.
type AITriageResponse struct {
	Host            string                   `json:"host"`
	Engine          string                   `json:"engine"`
	Model           string                   `json:"model,omitempty"`
	GeneratedAt     int64                    `json:"generatedAt"`
	Severity        string                   `json:"severity"`
	Summary         string                   `json:"summary"`
	Findings        []AITriageFinding        `json:"findings,omitempty"`
	Recommendations []AITriageRecommendation `json:"recommendations,omitempty"`
	Memory          json.RawMessage          `json:"memory,omitempty"`
	Storage         json.RawMessage          `json:"storage,omitempty"`
}

// ComputeCapacitySummary mirrors summary counters from GET /api/v2/compute/capacity.
type ComputeCapacitySummary struct {
	Total   int `json:"total"`
	Online  int `json:"online"`
	Idle    int `json:"idle"`
	Busy    int `json:"busy"`
	Hot     int `json:"hot"`
	Standby int `json:"standby"`
}

// ComputeActiveProc mirrors a detected active workload process on a compute node.
type ComputeActiveProc struct {
	HostID   string   `json:"hostId,omitempty"`
	HostName string   `json:"hostName,omitempty"`
	PID      int      `json:"pid"`
	Name     string   `json:"name"`
	Category string   `json:"category,omitempty"`
	CPUPct   float64  `json:"cpuPct"`
	MemPct   float64  `json:"memPct"`
	TempC    *float64 `json:"tempC,omitempty"`
}

// ComputeCapacityNode mirrors one node row from GET /api/v2/compute/capacity.
type ComputeCapacityNode struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Role        string              `json:"role,omitempty"`
	Group       string              `json:"group,omitempty"`
	OS          string              `json:"os,omitempty"`
	Online      bool                `json:"online"`
	PowerMode   string              `json:"powerMode,omitempty"`
	Cores       int                 `json:"cores,omitempty"`
	Load1       float64             `json:"load1,omitempty"`
	LoadRatio   float64             `json:"loadRatio,omitempty"`
	MemTotalGB  float64             `json:"memTotalGb,omitempty"`
	MemUsedGB   float64             `json:"memUsedGb,omitempty"`
	MemAvailGB  float64             `json:"memAvailGb,omitempty"`
	TempC       float64             `json:"tempC,omitempty"`
	MaxTempC    float64             `json:"maxTempC,omitempty"`
	Locked      *bool               `json:"locked,omitempty"`
	Status      string              `json:"status"`
	IdleScore   int                 `json:"idleScore"`
	Reasons     []string            `json:"reasons,omitempty"`
	ActiveProcs []ComputeActiveProc `json:"activeProcs,omitempty"`
}

// ManagedJob mirrors one managed remote job from /api/v2/jobs*.
type ManagedJob struct {
	ID         string `json:"id"`
	Host       string `json:"host"`
	Label      string `json:"label,omitempty"`
	Cmd        string `json:"cmd"`
	Cwd        string `json:"cwd,omitempty"`
	Status     string `json:"status"`
	Actor      string `json:"actor,omitempty"`
	ExitCode   int    `json:"exitCode,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	StartedAt  int64  `json:"startedAt,omitempty"`
	FinishedAt int64  `json:"finishedAt,omitempty"`
	Stdout     string `json:"stdout,omitempty"`
	Stderr     string `json:"stderr,omitempty"`
}

// ComputeCapacityResponse mirrors GET /api/v2/compute/capacity.
type ComputeCapacityResponse struct {
	OK          bool                   `json:"ok"`
	GeneratedAt int64                  `json:"generatedAt"`
	Summary     ComputeCapacitySummary `json:"summary"`
	Recommended []ComputeCapacityNode  `json:"recommended,omitempty"`
	Nodes       []ComputeCapacityNode  `json:"nodes"`
	ActiveJobs  []ComputeActiveProc    `json:"activeJobs,omitempty"`
	ManagedJobs []ManagedJob           `json:"managedJobs,omitempty"`
}

// JobsListResponse mirrors GET /api/v2/jobs.
type JobsListResponse struct {
	OK   bool         `json:"ok"`
	Jobs []ManagedJob `json:"jobs"`
}

// JobActionResponse mirrors POST /api/v2/jobs/run and /api/v2/jobs/cancel.
type JobActionResponse struct {
	OK  bool       `json:"ok"`
	Job ManagedJob `json:"job"`
}

// HomeTopoInterface mirrors one NIC entry on a HomeTopoNode.
type HomeTopoInterface struct {
	IP     string `json:"ip,omitempty"`
	MAC    string `json:"mac,omitempty"`
	Band   string `json:"band,omitempty"`
	Online bool   `json:"online"`
}

// HomeTopoNode mirrors one node in GET /api/v2/topology/home.
type HomeTopoNode struct {
	ID             string              `json:"id"`
	Name           string              `json:"name"`
	Role           string              `json:"role,omitempty"`
	Kind           string              `json:"kind"`
	Host           string              `json:"host,omitempty"`
	Group          string              `json:"group,omitempty"`
	Online         bool                `json:"online"`
	Standby        bool                `json:"standby,omitempty"`
	LatencyMs      *float64            `json:"latencyMs,omitempty"`
	TempC          *float64            `json:"tempC,omitempty"`
	Load1          *float64            `json:"load1,omitempty"`
	MemPct         *float64            `json:"memPct,omitempty"`
	InterfaceCount int                 `json:"interfaceCount,omitempty"`
	Interfaces     []HomeTopoInterface `json:"interfaces,omitempty"`
	MachineID      string              `json:"machineId,omitempty"`
	HasTerminal    bool                `json:"hasTerminal,omitempty"`
	Detail         string              `json:"detail,omitempty"`
	Children       []HomeTopoNode      `json:"children,omitempty"`
}

// HomeTopologySummary mirrors summary counters from GET /api/v2/topology/home.
type HomeTopologySummary struct {
	Routers          int `json:"routers"`
	APs              int `json:"aps"`
	Wired            int `json:"wired"`
	VPS              int `json:"vps"`
	SecondaryClients int `json:"secondaryClients"`
}

// HomeTopologyResponse mirrors GET /api/v2/topology/home.
type HomeTopologyResponse struct {
	OK          bool                `json:"ok"`
	GeneratedAt int64               `json:"generatedAt"`
	Summary     HomeTopologySummary `json:"summary"`
	Tree        HomeTopoNode        `json:"tree"`
}

// UpdatePackageItem mirrors one upgradable package row from GET /api/v2/updates.
type UpdatePackageItem struct {
	Name    string `json:"name"`
	Current string `json:"current,omitempty"`
	Target  string `json:"target,omitempty"`
}

// FleetUpdatesSummary mirrors summary counters from GET /api/v2/updates.
type FleetUpdatesSummary struct {
	TotalHosts      int `json:"totalHosts"`
	OnlineHosts     int `json:"onlineHosts"`
	UpgradableHosts int `json:"upgradableHosts"`
	TotalPackages   int `json:"totalPackages"`
	ReadyHosts      int `json:"readyHosts"`
	NeedsSudoHosts  int `json:"needsSudoHosts"`
	GuardedHosts    int `json:"guardedHosts"`
	AdvisoryHosts   int `json:"advisoryHosts"`
	ReadonlyHosts   int `json:"readonlyHosts"`
	RunningJobs     int `json:"runningJobs"`
}

// HostUpdateStatus mirrors one host row from GET /api/v2/updates.
type HostUpdateStatus struct {
	ID              string              `json:"id"`
	Name            string              `json:"name"`
	Group           string              `json:"group,omitempty"`
	Role            string              `json:"role,omitempty"`
	OS              string              `json:"os,omitempty"`
	Online          bool                `json:"online"`
	Manager         string              `json:"manager,omitempty"`
	Permission      string              `json:"permission,omitempty"`
	RiskTier        string              `json:"riskTier,omitempty"`
	CanUpgrade      bool                `json:"canUpgrade"`
	RequiresConfirm bool                `json:"requiresConfirm"`
	UpgradableCount int                 `json:"upgradableCount"`
	Packages        []UpdatePackageItem `json:"packages,omitempty"`
	SSHUser         string              `json:"sshUser,omitempty"`
	SudoSetupSteps  []string            `json:"sudoSetupSteps,omitempty"`
	AdvisoryNote    string              `json:"advisoryNote,omitempty"`
	CheckedAt       int64               `json:"checkedAt,omitempty"`
	Error           string              `json:"error,omitempty"`
	LastUpgradeJob  *ManagedJob         `json:"lastUpgradeJob,omitempty"`
}

// FleetUpdatesResponse mirrors GET /api/v2/updates.
type FleetUpdatesResponse struct {
	GeneratedAt int64               `json:"generatedAt"`
	Cached      bool                `json:"cached"`
	Summary     FleetUpdatesSummary `json:"summary"`
	Hosts       []HostUpdateStatus  `json:"hosts"`
}

// UpgradeSkippedEntry mirrors one skipped host from POST /api/v2/updates/upgrade.
type UpgradeSkippedEntry struct {
	Host   string `json:"host"`
	Reason string `json:"reason"`
}

// UpgradeTriggerResponse mirrors POST /api/v2/updates/upgrade.
type UpgradeTriggerResponse struct {
	OK      bool                  `json:"ok"`
	Jobs    []ManagedJob          `json:"jobs"`
	Skipped []UpgradeSkippedEntry `json:"skipped,omitempty"`
}

// EnergySummary mirrors summary in GET /api/v2/energy.
type EnergySummary struct {
	TotalPowerW    float64 `json:"totalPowerW"`
	AvgVoltageV    float64 `json:"avgVoltageV"`
	TotalCurrentA  float64 `json:"totalCurrentA"`
	TotalEnergyKwh float64 `json:"totalEnergyKwh"`
	TodayKwh       float64 `json:"todayKwh"`
	Last24hKwh     float64 `json:"last24hKwh"`
	EstDailyKwh    float64 `json:"estDailyKwh"`
	EstMonthlyKwh  float64 `json:"estMonthlyKwh"`
	EstDailyCost   float64 `json:"estDailyCost"`
	EstMonthlyCost float64 `json:"estMonthlyCost"`
	PeakPower24hW     float64 `json:"peakPower24hW"`
	PlugCount         int     `json:"plugCount"`
	OnlinePlugs       int     `json:"onlinePlugs"`
	RootPlugCount     int     `json:"rootPlugCount,omitempty"`
	ExcludedPlugCount int     `json:"excludedPlugCount,omitempty"`
}

// EnergyPlugItem mirrors one smart plug row in GET /api/v2/energy.
type EnergyPlugItem struct {
	ID                string   `json:"id"`
	Alias             string   `json:"alias"`
	ParentID          string   `json:"parentId,omitempty"`
	ParentAlias       string   `json:"parentAlias,omitempty"`
	ExcludedFromTotal bool     `json:"excludedFromTotal,omitempty"`
	IEEEAddr          string   `json:"ieeeAddr,omitempty"`
	Model        string   `json:"model,omitempty"`
	Vendor       string   `json:"vendor,omitempty"`
	State        string   `json:"state"`
	PowerW       float64  `json:"powerW"`
	VoltageV     float64  `json:"voltageV"`
	CurrentA     float64  `json:"currentA"`
	EnergyKwh    float64  `json:"energyKwh"`
	TodayKwh     float64  `json:"todayKwh"`
	EstDailyKwh  float64  `json:"estDailyKwh"`
	EstDailyCost float64  `json:"estDailyCost"`
	TempC        *float64 `json:"tempC,omitempty"`
	LQI          *int     `json:"lqi,omitempty"`
	OutageCount  *int     `json:"outageCount,omitempty"`
	SharePct     float64  `json:"sharePct"`
}

// EnergyHistoryPoint mirrors one sample in GET /api/v2/energy history.
type EnergyHistoryPoint struct {
	At             int64   `json:"at"`
	TotalPowerW    float64 `json:"totalPowerW"`
	TotalEnergyKwh float64 `json:"totalEnergyKwh"`
}

// FleetEnergyResponse mirrors GET /api/v2/energy.
type FleetEnergyResponse struct {
	Configured      bool                 `json:"configured"`
	Online          bool                 `json:"online"`
	BridgeState     string               `json:"bridgeState"`
	UpdatedAt       int64                `json:"updatedAt"`
	TariffRmbPerKwh float64              `json:"tariffRmbPerKwh"`
	Currency        string               `json:"currency"`
	Error           string               `json:"error,omitempty"`
	Summary         EnergySummary        `json:"summary"`
	Plugs           []EnergyPlugItem     `json:"plugs"`
	History         []EnergyHistoryPoint `json:"history"`
}

func defaultEnvFilePath() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".config", "homelab-os", "mcp.env")
}

func readEnvFileValue(path, key string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	prefix := key + "="
	for _, line := range strings.Split(string(raw), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if strings.HasPrefix(s, "export ") {
			s = strings.TrimSpace(strings.TrimPrefix(s, "export "))
		}
		if strings.HasPrefix(s, prefix) {
			val := strings.TrimSpace(strings.TrimPrefix(s, prefix))
			return strings.Trim(val, `"'`)
		}
	}
	return ""
}

func stripMCPSuffix(raw string) string {
	s := strings.TrimRight(strings.TrimSpace(raw), "/")
	s = strings.TrimSuffix(s, "/mcp")
	return strings.TrimRight(s, "/")
}

func loadConfig(hubFlag string, timeoutSec int, jsonOut bool, envFile string) (Config, error) {
	if strings.TrimSpace(envFile) == "" {
		envFile = defaultEnvFilePath()
	}

	hub := strings.TrimSpace(hubFlag)
	if hub == "" {
		hub = strings.TrimSpace(os.Getenv("HOMELAB_HUB_URL"))
	}
	if hub == "" {
		hub = readEnvFileValue(envFile, "HOMELAB_HUB_URL")
	}
	if hub == "" {
		mcpURL := strings.TrimSpace(os.Getenv("HOMELAB_MCP_URL"))
		if mcpURL == "" {
			mcpURL = readEnvFileValue(envFile, "HOMELAB_MCP_URL")
		}
		hub = stripMCPSuffix(mcpURL)
	}
	hub = strings.TrimRight(hub, "/")

	tok := strings.TrimSpace(os.Getenv("HOMELAB_API_TOKEN"))
	if tok == "" {
		tok = readEnvFileValue(envFile, "HOMELAB_API_TOKEN")
	}

	if hub == "" {
		return Config{}, errors.New("missing Hub URL: set --hub, HOMELAB_HUB_URL, or HOMELAB_MCP_URL (env or ~/.config/homelab-os/mcp.env)")
	}
	if tok == "" {
		return Config{}, errors.New("missing API token: set HOMELAB_API_TOKEN (env or ~/.config/homelab-os/mcp.env)")
	}

	if timeoutSec <= 0 {
		timeoutSec = defaultTimeoutSec
	}
	return Config{
		HubURL:  hub,
		Token:   tok,
		JSONOut: jsonOut,
		Timeout: time.Duration(timeoutSec) * time.Second,
	}, nil
}

// Client talks exclusively to the HomelabOS Hub REST APIs.
type Client struct {
	cfg  Config
	http *http.Client
}

// NewClient constructs an authenticated Hub REST client.
func NewClient(cfg Config) *Client {
	return &Client{
		cfg: cfg,
		http: &http.Client{
			Timeout: cfg.Timeout,
		},
	}
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody any, out any) (json.RawMessage, error) {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return nil, fmt.Errorf("encode request: %w", err)
		}
		bodyReader = bytes.NewReader(raw)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.cfg.HubURL+path, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.cfg.Token)
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("hub request failed: %w", err)
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read hub response: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("hub HTTP %d: %s", resp.StatusCode, extractAPIError(raw))
	}
	if out != nil && len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return nil, fmt.Errorf("decode hub response: %w", err)
		}
	}
	return json.RawMessage(raw), nil
}

func extractAPIError(raw []byte) string {
	var doc struct {
		Error   string `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(raw, &doc); err == nil {
		if strings.TrimSpace(doc.Message) != "" {
			return strings.TrimSpace(doc.Message)
		}
		if strings.TrimSpace(doc.Error) != "" {
			return strings.TrimSpace(doc.Error)
		}
	}
	msg := strings.TrimSpace(string(raw))
	if len(msg) > 240 {
		msg = msg[:240]
	}
	if msg == "" {
		return "unknown error"
	}
	return msg
}

func (c *Client) GetInsightsLive(ctx context.Context) (LiveInsightsResponse, json.RawMessage, error) {
	var res LiveInsightsResponse
	raw, err := c.doJSON(ctx, http.MethodGet, "/api/v2/insights/live", nil, &res)
	return res, raw, err
}

func (c *Client) GetMachines(ctx context.Context, q MachinesQuery) (MachinesResponse, json.RawMessage, error) {
	params := url.Values{}
	if strings.TrimSpace(q.Group) != "" {
		params.Set("group", strings.TrimSpace(q.Group))
	}
	if strings.TrimSpace(q.Tag) != "" {
		params.Set("tag", strings.TrimSpace(q.Tag))
	}
	if q.OnlineOnly {
		params.Set("onlineOnly", "1")
	}
	if q.AlertsOnly {
		params.Set("alertsOnly", "1")
	}
	path := "/api/v2/machines"
	if encoded := params.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var res MachinesResponse
	raw, err := c.doJSON(ctx, http.MethodGet, path, nil, &res)
	return res, raw, err
}

func (c *Client) GetActions(ctx context.Context) (ActionsResponse, json.RawMessage, error) {
	var res ActionsResponse
	raw, err := c.doJSON(ctx, http.MethodGet, "/api/v2/actions", nil, &res)
	return res, raw, err
}

func (c *Client) RunAction(ctx context.Context, action string, args map[string]any) (cp.ActionRecord, json.RawMessage, error) {
	if args == nil {
		args = map[string]any{}
	}
	body := map[string]any{
		"action": action,
		"args":   args,
	}
	var res cp.ActionRecord
	raw, err := c.doJSON(ctx, http.MethodPost, "/api/v2/actions/run", body, &res)
	return res, raw, err
}

func (c *Client) GetEgressAudit(ctx context.Context, refresh bool) (mcp.EgressAuditResult, json.RawMessage, error) {
	path := "/api/v2/egress/audit"
	if refresh {
		path += "?refresh=1"
	}
	var res mcp.EgressAuditResult
	raw, err := c.doJSON(ctx, http.MethodGet, path, nil, &res)
	return res, raw, err
}

func (c *Client) GetFleetHistory(ctx context.Context, nodeID string) (FleetHistoryResponse, json.RawMessage, error) {
	path := "/api/v2/fleet/history"
	if id := strings.TrimSpace(nodeID); id != "" {
		path += "?nodeId=" + url.QueryEscape(id)
	}
	var res FleetHistoryResponse
	raw, err := c.doJSON(ctx, http.MethodGet, path, nil, &res)
	return res, raw, err
}

func (c *Client) PostAITriage(ctx context.Context, host, focus string) (AITriageResponse, json.RawMessage, error) {
	body := map[string]any{}
	if h := strings.TrimSpace(host); h != "" {
		body["host"] = h
	}
	if f := strings.TrimSpace(focus); f != "" {
		body["focus"] = f
	}
	var res AITriageResponse
	raw, err := c.doJSON(ctx, http.MethodPost, "/api/v2/ai/triage", body, &res)
	return res, raw, err
}

func (c *Client) GetComputeCapacity(ctx context.Context, osFilter string, minMemGB float64) (ComputeCapacityResponse, json.RawMessage, error) {
	params := url.Values{}
	if v := strings.TrimSpace(osFilter); v != "" {
		params.Set("os", v)
	}
	if minMemGB > 0 {
		params.Set("minMemGb", fmt.Sprintf("%g", minMemGB))
	}
	path := "/api/v2/compute/capacity"
	if enc := params.Encode(); enc != "" {
		path += "?" + enc
	}
	var res ComputeCapacityResponse
	raw, err := c.doJSON(ctx, http.MethodGet, path, nil, &res)
	return res, raw, err
}

func (c *Client) GetJobs(ctx context.Context) (JobsListResponse, json.RawMessage, error) {
	var res JobsListResponse
	raw, err := c.doJSON(ctx, http.MethodGet, "/api/v2/jobs", nil, &res)
	return res, raw, err
}

func (c *Client) RunJob(ctx context.Context, host, cmd, label, cwd string) (JobActionResponse, json.RawMessage, error) {
	body := map[string]any{"host": host, "cmd": cmd}
	if strings.TrimSpace(label) != "" {
		body["label"] = strings.TrimSpace(label)
	}
	if strings.TrimSpace(cwd) != "" {
		body["cwd"] = strings.TrimSpace(cwd)
	}
	var res JobActionResponse
	raw, err := c.doJSON(ctx, http.MethodPost, "/api/v2/jobs/run", body, &res)
	return res, raw, err
}

func (c *Client) CancelJob(ctx context.Context, id string) (JobActionResponse, json.RawMessage, error) {
	var res JobActionResponse
	raw, err := c.doJSON(ctx, http.MethodPost, "/api/v2/jobs/cancel", map[string]any{"id": strings.TrimSpace(id)}, &res)
	return res, raw, err
}

func (c *Client) GetHomeTopology(ctx context.Context) (HomeTopologyResponse, json.RawMessage, error) {
	var res HomeTopologyResponse
	raw, err := c.doJSON(ctx, http.MethodGet, "/api/v2/topology/home", nil, &res)
	return res, raw, err
}

func (c *Client) GetUpdates(ctx context.Context, refresh bool) (FleetUpdatesResponse, json.RawMessage, error) {
	path := "/api/v2/updates"
	if refresh {
		path += "?refresh=1"
	}
	var res FleetUpdatesResponse
	raw, err := c.doJSON(ctx, http.MethodGet, path, nil, &res)
	return res, raw, err
}

func (c *Client) PostUpgrade(ctx context.Context, host string, confirm, allReady bool) (UpgradeTriggerResponse, json.RawMessage, error) {
	body := map[string]any{
		"host":     strings.TrimSpace(host),
		"confirm":  confirm,
		"allReady": allReady,
	}
	var res UpgradeTriggerResponse
	raw, err := c.doJSON(ctx, http.MethodPost, "/api/v2/updates/upgrade", body, &res)
	return res, raw, err
}

func (c *Client) GetEnergy(ctx context.Context, refresh bool) (FleetEnergyResponse, json.RawMessage, error) {
	path := "/api/v2/energy"
	if refresh {
		path += "?refresh=1"
	}
	var res FleetEnergyResponse
	raw, err := c.doJSON(ctx, http.MethodGet, path, nil, &res)
	return res, raw, err
}

type PowerModeStepItem struct {
	Step       string `json:"step"`
	Target     string `json:"target"`
	Status     string `json:"status"`
	Detail     string `json:"detail,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
}

type PowerModeElasticItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Group       string `json:"group,omitempty"`
	OS          string `json:"os,omitempty"`
	SleepMethod string `json:"sleepMethod"`
	WolMAC      string `json:"wolMac,omitempty"`
	Online      bool   `json:"online"`
	Standby     bool   `json:"standby"`
}

type PowerModeNASDiskItem struct {
	Name       string `json:"name"`
	Model      string `json:"model,omitempty"`
	PowerState string `json:"powerState,omitempty"`
}

type PowerModeNASItem struct {
	Host         string                 `json:"host"`
	Name         string                 `json:"name"`
	Online       bool                   `json:"online"`
	AllFlash     bool                   `json:"allFlash"`
	ActiveDisks  int                    `json:"activeDisks"`
	StandbyDisks int                    `json:"standbyDisks"`
	TotalDisks   int                    `json:"totalDisks"`
	Disks        []PowerModeNASDiskItem `json:"disks,omitempty"`
}

type PowerModeResponse struct {
	OK             bool                   `json:"ok"`
	Mode           string                 `json:"mode"`
	SwitchedAt     int64                  `json:"switchedAt,omitempty"`
	SwitchedBy     string                 `json:"switchedBy,omitempty"`
	CurrentWatts   *float64               `json:"currentWatts,omitempty"`
	BaselineWatts  *float64               `json:"baselineWatts,omitempty"`
	DeltaWatts     *float64               `json:"deltaWatts,omitempty"`
	EssentialCount int                    `json:"essentialCount"`
	ElasticOnline  int                    `json:"elasticOnline"`
	ElasticTotal   int                    `json:"elasticTotal"`
	HDDActive      int                    `json:"hddActive"`
	HDDStandby     int                    `json:"hddStandby"`
	HDDTotal       int                    `json:"hddTotal"`
	ElasticNodes   []PowerModeElasticItem `json:"elasticNodes"`
	NASStorage     []PowerModeNASItem     `json:"nasStorage"`
	LastRun        []PowerModeStepItem    `json:"lastRun,omitempty"`
}

func (c *Client) GetPowerMode(ctx context.Context, refresh bool) (PowerModeResponse, json.RawMessage, error) {
	path := "/api/v2/power-mode"
	if refresh {
		path += "?refresh=1"
	}
	var res PowerModeResponse
	raw, err := c.doJSON(ctx, http.MethodGet, path, nil, &res)
	return res, raw, err
}

func (c *Client) ApplyPowerMode(ctx context.Context, mode string, confirm bool) (PowerModeResponse, json.RawMessage, error) {
	var res PowerModeResponse
	raw, err := c.doJSON(ctx, http.MethodPost, "/api/v2/power-mode/apply", map[string]any{
		"mode":    strings.TrimSpace(mode),
		"confirm": confirm,
	}, &res)
	return res, raw, err
}
