package mcp

import "homelab-agent/internal/registry"

type AuditEvent struct {
	Category  string
	Level     string
	Summary   string
	TokenID   string
	Source    string
	Tool      string
	Host      string
	ServiceID string
	Result    string
	ErrorKind string
}

type OverviewSummary struct {
	Host            string   `json:"host"`
	RouterLabel     string   `json:"routerLabel,omitempty"`
	CPUModel        string   `json:"cpuModel,omitempty"`
	OSVersion       string   `json:"osVersion,omitempty"`
	UptimeSec       int64    `json:"uptimeSec"`
	CPUPct          *float64 `json:"cpuPct,omitempty"`
	TempC           *float64 `json:"tempC,omitempty"`
	MemUsedGB       *float64 `json:"memUsedGb,omitempty"`
	MemTotalGB      *float64 `json:"memTotalGb,omitempty"`
	FanRPM          *int     `json:"fanRpm,omitempty"`
	WANOnline       bool     `json:"wanOnline"`
	WANProto        string   `json:"wanProto,omitempty"`
	WANLatencyMs    *float64 `json:"wanLatencyMs,omitempty"`
	WANUpMbps       *float64 `json:"wanUpMbps,omitempty"`
	WANDownMbps     *float64 `json:"wanDownMbps,omitempty"`
	Traffic24hTotal *uint64  `json:"traffic24hTotalBytes,omitempty"`
	Traffic24hProxy *uint64  `json:"traffic24hProxyBytes,omitempty"`
	OnlineDevices   int      `json:"onlineDevices"`
	TotalDevices    int      `json:"totalDevices"`
	FleetOnline     int      `json:"fleetOnline,omitempty"`
	FleetTotal      int      `json:"fleetTotal,omitempty"`
	ActiveControls  int      `json:"activeControls"`
	ServiceCount    int      `json:"registeredServices"`
	DockerRunning   int      `json:"dockerRunning"`
	DockerTotal     int      `json:"dockerTotal"`
	TailscaleOnline bool     `json:"tailscaleOnline"`
	TailscalePeers  int      `json:"tailscalePeers"`
	MihomoOnline    bool     `json:"mihomoOnline"`
	MihomoVersion   string   `json:"mihomoVersion,omitempty"`
	MihomoMode      string   `json:"mihomoMode,omitempty"`
	PortsUp         int      `json:"portsUp"`
	PortsTotal      int      `json:"portsTotal"`
	DiskCount       int      `json:"diskCount"`
}

type DeviceListRequest struct {
	OnlineOnly bool   `json:"onlineOnly,omitempty"`
	Band       string `json:"band,omitempty"`
	Query      string `json:"query,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	Offset     int    `json:"offset,omitempty"`
}

type DeviceSummary struct {
	MAC          string  `json:"mac"`
	IP           string  `json:"ip"`
	Name         string  `json:"name"`
	Alias        string  `json:"alias,omitempty"`
	Model        string  `json:"model,omitempty"`
	Online       bool    `json:"online"`
	FixedIP      bool    `json:"fixedIp"`
	Band         string  `json:"band"`
	Uplink       string  `json:"uplink,omitempty"`
	SignalDbm    int     `json:"signalDbm,omitempty"`
	RxMbps       float64 `json:"rxMbps,omitempty"`
	TxMbps       float64 `json:"txMbps,omitempty"`
	ServiceCount int     `json:"serviceCount,omitempty"`
}

type DeviceListResult struct {
	Total   int             `json:"total"`
	Offset  int             `json:"offset"`
	Limit   int             `json:"limit"`
	Devices []DeviceSummary `json:"devices"`
}

type DeviceGetRequest struct {
	Gateway bool   `json:"gateway,omitempty"`
	MAC     string `json:"mac,omitempty"`
	IP      string `json:"ip,omitempty"`
}

type DeviceDetailResult struct {
	Kind              string                     `json:"kind"`
	Device            *DeviceSummary             `json:"device,omitempty"`
	Gateway           *GatewaySummary            `json:"gateway,omitempty"`
	ServicesTotal     int                        `json:"servicesTotal"`
	ServicesTruncated bool                       `json:"servicesTruncated,omitempty"`
	Services          []registry.ResolvedService `json:"services"`
}

type GatewaySummary struct {
	Name      string `json:"name"`
	LanIP     string `json:"lanIp,omitempty"`
	OSVersion string `json:"osVersion,omitempty"`
	UptimeSec int64  `json:"uptimeSec"`
	WANOnline bool   `json:"wanOnline"`
}

type FleetStatusRequest struct {
	Group      string `json:"group,omitempty"`
	Tag        string `json:"tag,omitempty"`
	OnlineOnly bool   `json:"onlineOnly,omitempty"`
	AlertsOnly bool   `json:"alertsOnly,omitempty"`
}

type FleetVolumeSummary struct {
	Mount   string  `json:"mount"`
	UsedGB  float64 `json:"usedGb"`
	TotalGB float64 `json:"totalGb"`
	UsedPct float64 `json:"usedPct"`
}

type FleetAlert struct {
	NodeID   string `json:"nodeId"`
	NodeName string `json:"nodeName"`
	Kind     string `json:"kind"`     // offline | disk_high | temp_high | failed_units | gateway
	Severity string `json:"severity"` // critical | warn
	Detail   string `json:"detail"`
}

type FleetNodeSummary struct {
	ID           string               `json:"id"`
	Name         string               `json:"name"`
	Role         string               `json:"role,omitempty"`
	Group        string               `json:"group,omitempty"`
	Tags         []string             `json:"tags,omitempty"`
	Host         string               `json:"host"`
	MAC          string               `json:"mac,omitempty"`
	PowerMode    string               `json:"powerMode,omitempty"`
	CrossDeskID  string               `json:"crossdeskId,omitempty"`
	Provider     string               `json:"provider,omitempty"`
	RenewalDate  string               `json:"renewalDate,omitempty"`
	BillingCycle string               `json:"billingCycle,omitempty"`
	WebURL       string               `json:"webUrl,omitempty"`
	Online       bool                 `json:"online"`
	LatencyMs    *float64             `json:"latencyMs,omitempty"`
	Load1        *float64             `json:"load1,omitempty"`
	MemUsedGB    *float64             `json:"memUsedGb,omitempty"`
	MemTotalGB   *float64             `json:"memTotalGb,omitempty"`
	DiskUsedGB   *float64             `json:"diskUsedGb,omitempty"`
	DiskTotalGB  *float64             `json:"diskTotalGb,omitempty"`
	Volumes      []FleetVolumeSummary `json:"volumes,omitempty"`
	TempC        *float64             `json:"tempC,omitempty"`
	MaxTempC     *float64             `json:"maxTempC,omitempty"`
	FailedUnits  int                  `json:"failedUnits,omitempty"`
	UptimeSec    int64                `json:"uptimeSec,omitempty"`
	CheckedAt    int64                `json:"checkedAt,omitempty"`
	Alerts       []FleetAlert         `json:"alerts,omitempty"`
}

type FleetStatusResult struct {
	Total      int                `json:"total"`
	Online     int                `json:"online"`
	AlertCount int                `json:"alertCount"`
	Alerts     []FleetAlert       `json:"alerts"`
	Nodes      []FleetNodeSummary `json:"nodes"`
}

type FleetNodeRequest struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
}

type FleetNodeDetailResult struct {
	Node     FleetNodeSummary           `json:"node"`
	Device   *DeviceSummary             `json:"device,omitempty"`
	Services []registry.ResolvedService `json:"services"`
}

type FleetAlertsResult struct {
	TotalNodes  int          `json:"totalNodes"`
	OnlineNodes int          `json:"onlineNodes"`
	AlertCount  int          `json:"alertCount"`
	Alerts      []FleetAlert `json:"alerts"`
}

type ProxyGroupSummary struct {
	Name string   `json:"name"`
	Type string   `json:"type"`
	Now  string   `json:"now,omitempty"`
	All  []string `json:"all,omitempty"`
}

type ProxyStatusResult struct {
	Online               bool                `json:"online"`
	Version              string              `json:"version,omitempty"`
	Mode                 string              `json:"mode,omitempty"`
	MemoryMB             float64             `json:"memoryMb,omitempty"`
	Connections          int                 `json:"connections"`
	ProxyRateMbps        float64             `json:"proxyRateMbps"`
	DirectRateMbps       float64             `json:"directRateMbps"`
	Traffic24hTotalBytes *uint64             `json:"traffic24hTotalBytes,omitempty"`
	Traffic24hProxyBytes *uint64             `json:"traffic24hProxyBytes,omitempty"`
	Groups               []ProxyGroupSummary `json:"groups"`
}

type GatewayPortSummary struct {
	ID        string   `json:"id"`
	Status    string   `json:"status"`
	SpeedMbps *int     `json:"speedMbps,omitempty"`
	RxMbps    *float64 `json:"rxMbps,omitempty"`
	TxMbps    *float64 `json:"txMbps,omitempty"`
	CRCErrors uint64   `json:"crcErrors"`
}

type GatewayServiceSummary struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Running bool   `json:"running"`
	Enabled bool   `json:"enabled"`
}

type GatewayServicesResult struct {
	Host            string                  `json:"host"`
	RouterLabel     string                  `json:"routerLabel,omitempty"`
	WANProto        string                  `json:"wanProto,omitempty"`
	TailscaleOnline bool                    `json:"tailscaleOnline"`
	TailscaleIP     string                  `json:"tailscaleIp,omitempty"`
	DirectPeers     int                     `json:"directPeers"`
	RelayPeers      int                     `json:"relayPeers"`
	Ports           []GatewayPortSummary    `json:"ports"`
	Services        []GatewayServiceSummary `json:"services"`
}

type ProxySelectRequest struct {
	Group string `json:"group"`
	Node  string `json:"node"`
}

type ProxySelectResult struct {
	OK    bool   `json:"ok"`
	Group string `json:"group"`
	Node  string `json:"node"`
}

type WakeDeviceRequest struct {
	MAC    string `json:"mac,omitempty"`
	NodeID string `json:"nodeId,omitempty"`
}

type WakeDeviceResult struct {
	OK     bool   `json:"ok"`
	MAC    string `json:"mac"`
	Target string `json:"target,omitempty"`
}

type EgressLaneResult struct {
	ID          string  `json:"id"`
	Label       string  `json:"label"`
	Online      bool    `json:"online"`
	IP          string  `json:"ip,omitempty"`
	Country     string  `json:"country,omitempty"`
	CountryCode string  `json:"countryCode,omitempty"`
	City        string  `json:"city,omitempty"`
	ASN         int     `json:"asn,omitempty"`
	Org         string  `json:"org,omitempty"`
	ISP         string  `json:"isp,omitempty"`
	IPType      string  `json:"ipType,omitempty"`
	PurityScore int     `json:"purityScore,omitempty"`
	Grade       string  `json:"grade,omitempty"`
	Colo        string  `json:"colo,omitempty"`
	LatencyMs   float64 `json:"latencyMs,omitempty"`
	Error       string  `json:"error,omitempty"`
}

type EgressTargetResult struct {
	Name       string  `json:"name"`
	Category   string  `json:"category,omitempty"`
	Lane       string  `json:"lane"`
	URL        string  `json:"url"`
	Reachable  bool    `json:"reachable"`
	HTTPStatus int     `json:"httpStatus,omitempty"`
	LatencyMs  float64 `json:"latencyMs,omitempty"`
	RiskFlag   string  `json:"riskFlag,omitempty"`
	ExitHint   string  `json:"exitHint,omitempty"`
	Error      string  `json:"error,omitempty"`
}

type ClaudeTrustFactor struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"` // "pass" | "warn" | "fail"
	Detail string `json:"detail"`
	Delta  int    `json:"delta"`
}

type ClaudeTrustReport struct {
	Score   int                 `json:"score"`
	Grade   string              `json:"grade"`
	Verdict string              `json:"verdict"`
	LaneID  string              `json:"laneId,omitempty"`
	ExitIP  string              `json:"exitIp,omitempty"`
	Factors []ClaudeTrustFactor `json:"factors"`
}

type DNSResolverCheck struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	Scope   string `json:"scope"` // "local" | "direct" | "proxy"
	Status  string `json:"status"`
	Detail  string `json:"detail,omitempty"`
}

type DNSLeakReport struct {
	Leaking       bool               `json:"leaking"`
	Summary       string             `json:"summary"`
	DirectCountry string             `json:"directCountry,omitempty"`
	ProxyCountry  string             `json:"proxyCountry,omitempty"`
	Resolvers     []DNSResolverCheck `json:"resolvers"`
}

type EgressPingLane struct {
	ID         string  `json:"id"`
	Label      string  `json:"label"`
	Reachable  bool    `json:"reachable"`
	TCPMs      float64 `json:"tcpMs,omitempty"`
	HTTPMs     float64 `json:"httpMs,omitempty"`
	HTTPStatus int     `json:"httpStatus,omitempty"`
	Error      string  `json:"error,omitempty"`
}

type EgressPingResult struct {
	Target    string           `json:"target"`
	CheckedAt int64            `json:"checkedAt"`
	Lanes     []EgressPingLane `json:"lanes"`
}

type EgressGuardrails struct {
	StunReject         bool `json:"stunReject"`
	ResiConfigured     bool `json:"resiConfigured"`
	ResiProxyListening bool `json:"resiProxyListening"`
	FailoverCronActive bool `json:"failoverCronActive"`
	PeerWatchActive    bool `json:"peerWatchActive"`
	WeeklyAuditActive  bool `json:"weeklyAuditActive"`
}

type EgressAuditResult struct {
	CheckedAt   int64                `json:"checkedAt"`
	Lanes       []EgressLaneResult   `json:"lanes"`
	Targets     []EgressTargetResult `json:"targets"`
	Guardrails  EgressGuardrails     `json:"guardrails"`
	ClaudeTrust *ClaudeTrustReport   `json:"claudeTrust,omitempty"`
	DNSLeak     *DNSLeakReport       `json:"dnsLeak,omitempty"`
}

type ComputeCapacityRequest struct {
	OS        string   `json:"os,omitempty"`
	MinMemGB  float64  `json:"minMemGb,omitempty"`
	Tools     []string `json:"tools,omitempty"`
	NeedSlots int      `json:"needSlots,omitempty"`
}

type JobsRunRequest struct {
	Host       string `json:"host"`
	Cmd        string `json:"cmd"`
	Cwd        string `json:"cwd,omitempty"`
	Label      string `json:"label,omitempty"`
	TimeoutSec int    `json:"timeoutSec,omitempty"`
	TaskID     string `json:"taskId,omitempty"`
	LeaseID    string `json:"leaseId,omitempty"`
}

type MachineUpgradeRequest struct {
	Host     string `json:"host,omitempty"`
	Confirm  bool   `json:"confirm,omitempty"`
	AllReady bool   `json:"allReady,omitempty"`
}

type ModelRouteToolRequest struct {
	Lane               string  `json:"lane"`
	CallerApp          string  `json:"callerApp,omitempty"`
	EstimatedVRAMGB    float64 `json:"estimatedVramGb,omitempty"`
	PreferNode         string  `json:"preferNode,omitempty"`
	AllowCloudFallback *bool   `json:"allowCloudFallback,omitempty"`
}

type ModelActionToolRequest struct {
	Action string `json:"action"` // unload_ollama | swap_lane_primary | reset_policy | clear_route_history
	NodeID string `json:"nodeId,omitempty"`
	Port   int    `json:"port,omitempty"`
	Model  string `json:"model,omitempty"`
	LaneID string `json:"laneId,omitempty"`
}

type AIAssetsRecallRequest struct {
	Query   string `json:"query"`
	Kind    string `json:"kind,omitempty"`
	NodeID  string `json:"nodeId,omitempty"`
	TopK    int    `json:"topK,omitempty"`
	Reindex bool   `json:"reindex,omitempty"`
}

type AIAssetsActionRequest struct {
	Action       string   `json:"action"` // scan_fleet | toggle_mcp | toggle_skill | sync_skill | sync_mcp
	Host         string   `json:"host,omitempty"`
	TargetHost   string   `json:"targetHost,omitempty"`
	Client       string   `json:"client,omitempty"`
	SourceClient string   `json:"sourceClient,omitempty"`
	TargetClient string   `json:"targetClient,omitempty"`
	Name         string   `json:"name,omitempty"`
	Enabled      *bool    `json:"enabled,omitempty"`
	Clients      []string `json:"clients,omitempty"`
}

type APActionRequest struct {
	APID      string `json:"apId"`
	Action    string `json:"action"`
	WifiIndex int    `json:"wifiIndex,omitempty"`
	Channel   int    `json:"channel,omitempty"`
	TxPower   string `json:"txPower,omitempty"`
	Bandwidth string `json:"bandwidth,omitempty"`
	Enabled   *bool  `json:"enabled,omitempty"`
}

type SwitchActionRequest struct {
	SwitchID    string `json:"switchId"`
	Action      string `json:"action"`
	Port        int    `json:"port,omitempty"`
	Enabled     *bool  `json:"enabled,omitempty"`
	SpeedMode   *int   `json:"speedMode,omitempty"`
	FlowControl *bool  `json:"flowControl,omitempty"`
}
