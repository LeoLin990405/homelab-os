package model

import "time"

type SpokeNASMD struct {
	Name       string `json:"name"`
	Level      string `json:"level,omitempty"`
	State      string `json:"state,omitempty"`
	RaidDisks  int    `json:"raidDisks,omitempty"`
	SyncAction string `json:"syncAction,omitempty"`
}

type SpokeNASArray struct {
	Name       string       `json:"name"`
	Comment    string       `json:"comment,omitempty"`
	Level      string       `json:"level,omitempty"`
	Mountpoint string       `json:"mountpoint,omitempty"`
	UsedGB     float64      `json:"usedGb"`
	TotalGB    float64      `json:"totalGb"`
	UsedPct    float64      `json:"usedPct"`
	MD         []SpokeNASMD `json:"md,omitempty"`
}

type SpokeNASDisk struct {
	Name         string   `json:"name"`
	Model        string   `json:"model,omitempty"`
	Group        string   `json:"group,omitempty"`
	Firmware     string   `json:"firmware,omitempty"`
	SizeGB       *float64 `json:"sizeGb,omitempty"`
	TempC        *float64 `json:"tempC,omitempty"`
	Health       string   `json:"health,omitempty"`
	PowerState   string   `json:"powerState,omitempty"` // "standby" | "active/idle" | "nvme"
	PowerOnHours *int     `json:"powerOnHours,omitempty"`
	PowerCycles  *int     `json:"powerCycles,omitempty"`
	ReadMBs      *float64 `json:"readMBs,omitempty"`
	WriteMBs     *float64 `json:"writeMBs,omitempty"`
}

type SpokeServiceProbe struct {
	Name      string   `json:"name"`
	Target    string   `json:"target,omitempty"`
	Kind      string   `json:"kind,omitempty"`
	Online    bool     `json:"online"`
	Status    string   `json:"status,omitempty"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
}

type SpokeNASContainer struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Image   string   `json:"image,omitempty"`
	State   string   `json:"state"`
	Status  string   `json:"status,omitempty"`
	Project string   `json:"project,omitempty"`
	Ports   []string `json:"ports,omitempty"`
}

type SpokeNASSnapshot struct {
	Profile         string              `json:"profile"`
	Name            string              `json:"name,omitempty"`
	Kind            string              `json:"kind,omitempty"` // "fnos" | "ssh"
	Online          bool                `json:"online"`
	Error           string              `json:"error,omitempty"`
	CPUModel        string              `json:"cpuModel,omitempty"`
	CPUBusyPct      *float64            `json:"cpuBusyPct,omitempty"`
	Load1           *float64            `json:"load1,omitempty"`
	TempC           *float64            `json:"tempC,omitempty"`
	MemUsedGB       *float64            `json:"memUsedGb,omitempty"`
	MemTotalGB      *float64            `json:"memTotalGb,omitempty"`
	SwapUsedGB      *float64            `json:"swapUsedGb,omitempty"`
	SwapTotalGB     *float64            `json:"swapTotalGb,omitempty"`
	Arrays          []SpokeNASArray     `json:"arrays,omitempty"`
	Disks           []SpokeNASDisk      `json:"disks,omitempty"`
	DockerAvailable bool                `json:"dockerAvailable"`
	DockerRunning   int                 `json:"dockerRunning,omitempty"`
	DockerTotal     int                 `json:"dockerTotal,omitempty"`
	Containers      []SpokeNASContainer `json:"containers,omitempty"`
	Services        []SpokeServiceProbe `json:"services,omitempty"`
	AppsTotal       int                 `json:"appsTotal,omitempty"`
	AppsUpgradeable int                 `json:"appsUpgradeable,omitempty"`
}

type SpokeK3sNode struct {
	Name    string   `json:"name"`
	Ready   bool     `json:"ready"`
	Roles   []string `json:"roles,omitempty"`
	IP      string   `json:"ip,omitempty"`
	Version string   `json:"version,omitempty"`
	OS      string   `json:"os,omitempty"`
}

type SpokeK3sNamespace struct {
	Name      string `json:"name"`
	Total     int    `json:"total"`
	Running   int    `json:"running"`
	Succeeded int    `json:"succeeded"`
	Unhealthy int    `json:"unhealthy"`
}

type SpokeK3sPod struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Phase     string `json:"phase"`
	Reason    string `json:"reason,omitempty"`
	Restarts  int    `json:"restarts,omitempty"`
	Node      string `json:"node,omitempty"`
}

type SpokeDevURL struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type SpokeLonghornVolume struct {
	Name       string  `json:"name"`
	PVC        string  `json:"pvc,omitempty"`
	Namespace  string  `json:"namespace,omitempty"`
	State      string  `json:"state"`
	Robustness string  `json:"robustness"`
	Node       string  `json:"node,omitempty"`
	SizeGB     float64 `json:"sizeGb,omitempty"`
	ActualGB   float64 `json:"actualGb,omitempty"`
}

type SpokeVeleroBSL struct {
	Name    string `json:"name"`
	Phase   string `json:"phase"`
	Bucket  string `json:"bucket,omitempty"`
	Message string `json:"message,omitempty"`
}

type SpokeVeleroBackup struct {
	Name      string `json:"name"`
	Phase     string `json:"phase"`
	Errors    int    `json:"errors,omitempty"`
	Warnings  int    `json:"warnings,omitempty"`
	StartedAt string `json:"startedAt,omitempty"`
}

type SpokeVeleroStatus struct {
	HealthyBSLs   int                 `json:"healthyBsls"`
	TotalBSLs     int                 `json:"totalBsls"`
	BSLs          []SpokeVeleroBSL    `json:"bsls,omitempty"`
	RecentBackups []SpokeVeleroBackup `json:"recentBackups,omitempty"`
}

type SpokeK3sWorkload struct {
	Kind      string `json:"kind"` // Deployment | StatefulSet
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	Ready     int    `json:"ready"`
	Desired   int    `json:"desired"`
	Protected bool   `json:"protected,omitempty"`
}

type SpokeK3sSnapshot struct {
	Online         bool                    `json:"online"`
	Error          string                  `json:"error,omitempty"`
	NodeCount      int                     `json:"nodeCount"`
	ReadyNodes     int                     `json:"readyNodes"`
	TotalPods      int                     `json:"totalPods"`
	RunningPods    int                     `json:"runningPods"`
	UnhealthyCount int                     `json:"unhealthyCount"`
	Nodes          []SpokeK3sNode          `json:"nodes,omitempty"`
	Namespaces     []SpokeK3sNamespace     `json:"namespaces,omitempty"`
	UnhealthyPods  []SpokeK3sPod           `json:"unhealthyPods,omitempty"`
	DevURLs        []SpokeDevURL           `json:"devUrls,omitempty"`
	Longhorn       []SpokeLonghornVolume   `json:"longhorn,omitempty"`
	Velero         *SpokeVeleroStatus      `json:"velero,omitempty"`
	Workloads      []SpokeK3sWorkload      `json:"workloads,omitempty"`
}

type SpokeThermalHost struct {
	Host         string   `json:"host"`
	Driver       string   `json:"driver,omitempty"`
	Quality      string   `json:"quality,omitempty"`
	CPUMaxC      *float64 `json:"cpuMaxC,omitempty"`
	CPUAvgC      *float64 `json:"cpuAvgC,omitempty"`
	GPUMaxC      *float64 `json:"gpuMaxC,omitempty"`
	BoardMaxC    *float64 `json:"boardMaxC,omitempty"`
	BatteryMaxC  *float64 `json:"batteryMaxC,omitempty"`
	AirflowC     *float64 `json:"airflowC,omitempty"`
	StorageMaxC  *float64 `json:"storageMaxC,omitempty"`
	FanRPM       *int     `json:"fanRpm,omitempty"`
	Fan2RPM      *int     `json:"fan2Rpm,omitempty"`
	BatteryPct   *int     `json:"batteryPct,omitempty"`
	Policy       string   `json:"policy,omitempty"`
	HardGuard    string   `json:"hardGuard,omitempty"`
	GuardReasons []string `json:"guardReasons,omitempty"`
}

type SpokeOpsHost struct {
	Host        string `json:"host"`
	SSHOk       bool   `json:"sshOk"`
	CrossDeskOk bool   `json:"crossdeskOk"`
	EgoOk       *bool  `json:"egoOk,omitempty"`
	Locked      *bool  `json:"locked,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

type SpokeMemfwStatus struct {
	Available         bool    `json:"available"`
	State             string  `json:"state,omitempty"`
	Memories          int     `json:"memories"`
	MemoryDocs        int     `json:"memoryDocs,omitempty"`
	ChangeEvents      int     `json:"changeEvents,omitempty"`
	PendingCandidates int     `json:"pendingCandidates"`
	ConflictsOpen     int     `json:"conflictsOpen"`
	Sessions          int     `json:"sessions,omitempty"`
	Turns             int     `json:"turns,omitempty"`
	EpisodesDone      int     `json:"episodesDone,omitempty"`
	EpisodesPending   int     `json:"episodesPending,omitempty"`
	Summaries24h      int     `json:"summaries24h,omitempty"`
	VaultDiskMB       float64 `json:"vaultDiskMb,omitempty"`
	ConversationsMB   float64 `json:"conversationsMb,omitempty"`
	LastRunStatus     string  `json:"lastRunStatus,omitempty"`
	AuthoritativeRows int     `json:"authoritativeRows,omitempty"`
	Error             string  `json:"error,omitempty"`
}

type SpokeQMDStatus struct {
	Available      bool    `json:"available"`
	Generation     string  `json:"generation,omitempty"`
	BuiltAt        string  `json:"builtAt,omitempty"`
	BuiltOn        string  `json:"builtOn,omitempty"`
	ActiveDocs     int     `json:"activeDocs"`
	VectorDocs     int     `json:"vectorDocs"`
	MissingVectors int     `json:"missingVectors"`
	CoveragePct    float64 `json:"coveragePct"`
	IndexSizeMB    float64 `json:"indexSizeMb,omitempty"`
	Collections    int     `json:"collections,omitempty"`
	Error          string  `json:"error,omitempty"`
}

type SpokeQdrantStatus struct {
	Online      bool   `json:"online"`
	Status      string `json:"status,omitempty"`
	Collection  string `json:"collection,omitempty"`
	Points      int    `json:"points"`
	Collections int    `json:"collections,omitempty"`
	Error       string `json:"error,omitempty"`
}

type SpokeLanceDBStatus struct {
	Online     bool    `json:"online"`
	Version    string  `json:"version,omitempty"`
	EmbedModel string  `json:"embedModel,omitempty"`
	OllamaOK   bool    `json:"ollamaOk"`
	DiskMB     float64 `json:"diskMb,omitempty"`
	Sources    int     `json:"sources"`
	Chunks     int     `json:"chunks"`
	Links      int     `json:"links"`
	Error      string  `json:"error,omitempty"`
}

type SpokeVectorEmbedderStatus struct {
	ID            string   `json:"id,omitempty"`
	Label         string   `json:"label,omitempty"`
	Role          string   `json:"role,omitempty"`
	Weight        int      `json:"weight,omitempty"`
	Model         string   `json:"model,omitempty"`
	Online        bool     `json:"online"`
	LatencyMs     *float64 `json:"latencyMs,omitempty"`
	TunnelUnit    string   `json:"tunnelUnit,omitempty"`
	TunnelActive  *bool    `json:"tunnelActive,omitempty"`
	ChunksLastRun int      `json:"chunksLastRun,omitempty"`
	Error         string   `json:"error,omitempty"`
}

type SpokeVectorSourceProgress struct {
	ID              string `json:"id"`
	Domain          string `json:"domain,omitempty"`
	Total           int    `json:"total"`
	Indexed         int    `json:"indexed"`
	Pending         int    `json:"pending"`
	UpsertedLastRun int    `json:"upsertedLastRun,omitempty"`
	ChunksLastRun   int    `json:"chunksLastRun,omitempty"`
	Error           string `json:"error,omitempty"`
}

type SpokeMemfwAdapterStatus struct {
	OK          bool   `json:"ok"`
	Admitted    int    `json:"admitted"`
	Synced      int    `json:"synced"`
	FinishedAt  string `json:"finishedAt,omitempty"`
	DurationMs  int64  `json:"durationMs,omitempty"`
	TimerActive bool   `json:"timerActive"`
}

type SpokeVectorWorkflowStatus struct {
	NodeID       string                      `json:"nodeId,omitempty"`
	Status       string                      `json:"status,omitempty"` // ok | running | failed | idle
	OK           bool                        `json:"ok"`
	Running      bool                        `json:"running"`
	Trigger      string                      `json:"trigger,omitempty"`
	Scope        string                      `json:"scope,omitempty"`
	StartedAt    string                      `json:"startedAt,omitempty"`
	FinishedAt   string                      `json:"finishedAt,omitempty"`
	DurationMs   int64                       `json:"durationMs,omitempty"`
	TimerActive  bool                        `json:"timerActive"`
	NextRun      string                      `json:"nextRun,omitempty"`
	Embedder     *SpokeVectorEmbedderStatus  `json:"embedder,omitempty"`
	Embedders    []SpokeVectorEmbedderStatus `json:"embedders,omitempty"`
	Sources      []SpokeVectorSourceProgress `json:"sources,omitempty"`
	MemfwAdapter *SpokeMemfwAdapterStatus    `json:"memfwAdapter,omitempty"`
	Errors       []string                    `json:"errors,omitempty"`
}

type SpokeKnowledgeSnapshot struct {
	UpdatedAt      int64                      `json:"updatedAt,omitempty"`
	Memfw          *SpokeMemfwStatus          `json:"memfw,omitempty"`
	QMD            *SpokeQMDStatus            `json:"qmd,omitempty"`
	Qdrant         *SpokeQdrantStatus         `json:"qdrant,omitempty"`
	LanceDB        *SpokeLanceDBStatus        `json:"lancedb,omitempty"`
	VectorWorkflow *SpokeVectorWorkflowStatus `json:"vectorWorkflow,omitempty"`
}

type SpokeHostService struct {
	Name     string `json:"name"`
	Label    string `json:"label,omitempty"`
	State    string `json:"state"` // running | scheduled | stopped | error
	Kind     string `json:"kind,omitempty"`
	PID      int    `json:"pid,omitempty"`
	ExitCode int    `json:"exitCode,omitempty"`
	Port     int    `json:"port,omitempty"`
}

type SpokeHostPort struct {
	Port    int    `json:"port"`
	Process string `json:"process"`
	Addr    string `json:"addr,omitempty"`
	PID     int    `json:"pid,omitempty"`
}

type SpokeHostProc struct {
	PID    int     `json:"pid"`
	Name   string  `json:"name"`
	CPUPct float64 `json:"cpuPct"`
	MemPct float64 `json:"memPct"`
}

type SpokeHostDisk struct {
	Name       string   `json:"name"`
	Model      string   `json:"model,omitempty"`
	Kind       string   `json:"kind,omitempty"` // "nvme" | "ssd" | "hdd"
	SizeGB     *float64 `json:"sizeGb,omitempty"`
	UsedGB     *float64 `json:"usedGb,omitempty"`
	TempC      *float64 `json:"tempC,omitempty"`
	ReadMBs    *float64 `json:"readMBs,omitempty"`
	WriteMBs   *float64 `json:"writeMBs,omitempty"`
	PowerState string   `json:"powerState,omitempty"`
}

type SpokeHostDetail struct {
	HostID          string             `json:"hostId"`
	Hostname        string             `json:"hostname,omitempty"`
	OS              string             `json:"os,omitempty"`
	Arch            string             `json:"arch,omitempty"`
	CPUModel        string             `json:"cpuModel,omitempty"`
	Cores           int                `json:"cores,omitempty"`
	Load1           float64            `json:"load1,omitempty"`
	Load5           float64            `json:"load5,omitempty"`
	Load15          float64            `json:"load15,omitempty"`
	MemUsedGB       float64            `json:"memUsedGb,omitempty"`
	MemTotalGB      float64            `json:"memTotalGb,omitempty"`
	MemWiredGB      float64            `json:"memWiredGb,omitempty"`
	MemCompressedGB float64            `json:"memCompressedGb,omitempty"`
	DiskUsedGB      float64            `json:"diskUsedGb,omitempty"`
	DiskTotalGB     float64            `json:"diskTotalGb,omitempty"`
	DiskPct         float64            `json:"diskPct,omitempty"`
	BatteryPct      *int               `json:"batteryPct,omitempty"`
	Charging        *bool              `json:"charging,omitempty"`
	UptimeSec       int64              `json:"uptimeSec,omitempty"`
	LocalIP         string             `json:"localIp,omitempty"`
	TailscaleIP     string             `json:"tailscaleIp,omitempty"`
	UpdatedAt       int64              `json:"updatedAt,omitempty"`
	Services        []SpokeHostService `json:"services,omitempty"`
	Ports           []SpokeHostPort    `json:"ports,omitempty"`
	TopProcs        []SpokeHostProc    `json:"topProcs,omitempty"`
	Disks           []SpokeHostDisk    `json:"disks,omitempty"`
	Tools           []string           `json:"tools,omitempty"`
}

type SpokeHostTarget struct {
	SSHTarget string `json:"sshTarget,omitempty"`
	OS        string `json:"os,omitempty"`
}

type SpokeRouterClient struct {
	IP       string `json:"ip"`
	MAC      string `json:"mac,omitempty"`
	Hostname string `json:"hostname,omitempty"`
	Online   bool   `json:"online"`
	Source   string `json:"source,omitempty"` // "dhcp" | "arp"
}

type SpokePolicy struct {
	BlockedHosts        []string                   `json:"blockedHosts,omitempty"`
	AllowedEgoNodes     []string                   `json:"allowedEgoNodes,omitempty"`
	NASProfiles         []string                   `json:"nasProfiles,omitempty"`
	SSHNASHosts         []string                   `json:"sshNasHosts,omitempty"`
	SweepHosts          []string                   `json:"sweepHosts,omitempty"`
	SecondaryRouters    []string                   `json:"secondaryRouters,omitempty"`
	KnowledgeHost       string                     `json:"knowledgeHost,omitempty"`
	ThermalDefault      string                     `json:"thermalDefault,omitempty"`
	PowerMode           string                     `json:"powerMode,omitempty"`
	LowPowerIntervalSec int                        `json:"lowPowerIntervalSec,omitempty"`
	HostTargets         map[string]SpokeHostTarget `json:"hostTargets,omitempty"`
}

type SpokeStorageTier struct {
	ID           string   `json:"id"`
	Name         string   `json:"name,omitempty"`
	Tier         int      `json:"tier"`
	Roles        []string `json:"roles,omitempty"`
	BasePath     string   `json:"basePath,omitempty"`
	WaterlinePct int      `json:"waterlinePct"`
	MinFreeGB    int      `json:"minFreeGb"`
	Writable     bool     `json:"writable"`
	Online       bool     `json:"online"`
	TotalGB      int      `json:"totalGb,omitempty"`
	UsedGB       int      `json:"usedGb,omitempty"`
	AvailGB      int      `json:"availGb,omitempty"`
	UsedPct      int      `json:"usedPct,omitempty"`
	State        string   `json:"state,omitempty"` // active_intake | accepting | overflow | readonly | offline
}

type SpokeSnapshot struct {
	Source        string                         `json:"source"`
	UpdatedAt     int64                          `json:"updatedAt"`
	StaleAfterSec int                            `json:"staleAfterSec"`
	AgeSec        int64                          `json:"ageSec,omitempty"`
	Stale         bool                           `json:"stale"`
	NAS           []SpokeNASSnapshot             `json:"nas,omitempty"`
	K3s           *SpokeK3sSnapshot              `json:"k3s,omitempty"`
	Thermal       []SpokeThermalHost             `json:"thermal,omitempty"`
	Ops           []SpokeOpsHost                 `json:"ops,omitempty"`
	Hosts         []SpokeHostDetail              `json:"hosts,omitempty"`
	RouterClients map[string][]SpokeRouterClient `json:"routerClients,omitempty"`
	Knowledge     *SpokeKnowledgeSnapshot        `json:"knowledge,omitempty"`
	StorageTiers  []SpokeStorageTier             `json:"storageTiers,omitempty"`
}

func (s *SpokeSnapshot) WithFreshness(now time.Time) *SpokeSnapshot {
	if s == nil {
		return nil
	}
	cp := *s
	if cp.StaleAfterSec <= 0 {
		cp.StaleAfterSec = 180
	}
	ageMs := now.UnixMilli() - cp.UpdatedAt
	if ageMs < 0 {
		ageMs = 0
	}
	cp.AgeSec = ageMs / 1000
	cp.Stale = cp.AgeSec > int64(cp.StaleAfterSec)
	return &cp
}
