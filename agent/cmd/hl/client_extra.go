package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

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
	TotalPowerW       float64 `json:"totalPowerW"`
	AvgVoltageV       float64 `json:"avgVoltageV"`
	TotalCurrentA     float64 `json:"totalCurrentA"`
	TotalEnergyKwh    float64 `json:"totalEnergyKwh"`
	TodayKwh          float64 `json:"todayKwh"`
	Last24hKwh        float64 `json:"last24hKwh"`
	EstDailyKwh       float64 `json:"estDailyKwh"`
	EstMonthlyKwh     float64 `json:"estMonthlyKwh"`
	EstDailyCost      float64 `json:"estDailyCost"`
	EstMonthlyCost    float64 `json:"estMonthlyCost"`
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
	Model             string   `json:"model,omitempty"`
	Vendor            string   `json:"vendor,omitempty"`
	State             string   `json:"state"`
	PowerW            float64  `json:"powerW"`
	VoltageV          float64  `json:"voltageV"`
	CurrentA          float64  `json:"currentA"`
	EnergyKwh         float64  `json:"energyKwh"`
	TodayKwh          float64  `json:"todayKwh"`
	EstDailyKwh       float64  `json:"estDailyKwh"`
	EstDailyCost      float64  `json:"estDailyCost"`
	TempC             *float64 `json:"tempC,omitempty"`
	LQI               *int     `json:"lqi,omitempty"`
	OutageCount       *int     `json:"outageCount,omitempty"`
	SharePct          float64  `json:"sharePct"`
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
