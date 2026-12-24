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
	PowerOnHours *int     `json:"powerOnHours,omitempty"`
	PowerCycles  *int     `json:"powerCycles,omitempty"`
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
	Host        string   `json:"host"`
	Driver      string   `json:"driver,omitempty"`
	Quality     string   `json:"quality,omitempty"`
	CPUMaxC     *float64 `json:"cpuMaxC,omitempty"`
	GPUMaxC     *float64 `json:"gpuMaxC,omitempty"`
	StorageMaxC *float64 `json:"storageMaxC,omitempty"`
	FanRPM      *int     `json:"fanRpm,omitempty"`
	BatteryPct  *int     `json:"batteryPct,omitempty"`
	Policy      string   `json:"policy,omitempty"`
	HardGuard   string   `json:"hardGuard,omitempty"`
}

type SpokeOpsHost struct {
	Host        string `json:"host"`
	SSHOk       bool   `json:"sshOk"`
	CrossDeskOk bool   `json:"crossdeskOk"`
	EgoOk       *bool  `json:"egoOk,omitempty"`
	Locked      *bool  `json:"locked,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

type SpokeSnapshot struct {
	Source        string             `json:"source"`
	UpdatedAt     int64              `json:"updatedAt"`
	StaleAfterSec int                `json:"staleAfterSec"`
	AgeSec        int64              `json:"ageSec,omitempty"`
	Stale         bool               `json:"stale"`
	NAS           []SpokeNASSnapshot `json:"nas,omitempty"`
	K3s           *SpokeK3sSnapshot  `json:"k3s,omitempty"`
	Thermal       []SpokeThermalHost `json:"thermal,omitempty"`
	Ops           []SpokeOpsHost     `json:"ops,omitempty"`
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
