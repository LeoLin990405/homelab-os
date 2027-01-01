package fleettune

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

// InlineQSVLimitMB is the formally verified upper bound (Wave 6 Z3 PROVED_UNSAT)
// for remote inline upload to nucbox-qsv.
const InlineQSVLimitMB = 24.0

// ErrReadOnlyProfile is returned when attempting to render mutating sysctl rules
// for a read-only or portable role profile.
var ErrReadOnlyProfile = errors.New("profile is read-only and must not generate mutating sysctl config")

// TuningProfile defines formally verified kernel, I/O, network, and power guardrails
// for a fleet hardware role (Wave 6 Z3 PROVED_UNSAT).
type TuningProfile struct {
	Role               string `json:"role"`
	AllowMutate        bool   `json:"allow_mutate"`
	Swappiness         int    `json:"swappiness"`
	VFSCachePressure   int    `json:"vfs_cache_pressure"`
	DirtyWritebackCS   int    `json:"dirty_writeback_cs"`
	DirtyExpireCS      int    `json:"dirty_expire_cs"`
	LaptopMode         int    `json:"laptop_mode"`
	RmemMax            int    `json:"rmem_max"`
	WmemMax            int    `json:"wmem_max"`
	NoTurboIdle        int    `json:"no_turbo_idle"`
	HdparmStandbyCode  int    `json:"hdparm_standby_code"`
	ChargeEndThreshold int    `json:"charge_end_threshold"`
	Description        string `json:"description"`
}

// MediaWorkerDecision is the formally verified zero-copy media routing result.
type MediaWorkerDecision struct {
	Target         string  `json:"target"`
	Mode           string  `json:"mode"`
	WireTransferMB float64 `json:"wireTransferMb"`
	Reason         string  `json:"reason"`
}

var roleProfiles = map[string]TuningProfile{
	"all_flash": {
		Role:               "all_flash",
		AllowMutate:        true,
		Swappiness:         10,
		VFSCachePressure:   50,
		DirtyWritebackCS:   1500,
		DirtyExpireCS:      3000,
		LaptopMode:         0,
		RmemMax:            16777216,
		WmemMax:            16777216,
		NoTurboIdle:        1,
		HdparmStandbyCode:  0,
		ChargeEndThreshold: 0,
		Description:        "All-flash NVMe NAS (low write amplification, hot metadata cache, idle turbo off, 16MB socket buffers, zero-copy QSV)",
	},
	"hdd_eco": {
		Role:               "hdd_eco",
		AllowMutate:        true,
		Swappiness:         10,
		VFSCachePressure:   50,
		DirtyWritebackCS:   6000,
		DirtyExpireCS:      12000,
		LaptopMode:         5,
		RmemMax:            16777216,
		WmemMax:            16777216,
		NoTurboIdle:        1,
		HdparmStandbyCode:  120,
		ChargeEndThreshold: 0,
		Description:        "Rotational HDD eco NAS (60s dirty writeback coalescing, laptop_mode=5, 10-min safe standby, hot dentry cache)",
	},
	"hdd_eco_arm4g": {
		Role:               "hdd_eco",
		AllowMutate:        true,
		Swappiness:         60,
		VFSCachePressure:   50,
		DirtyWritebackCS:   6000,
		DirtyExpireCS:      12000,
		LaptopMode:         5,
		RmemMax:            8388608,
		WmemMax:            8388608,
		NoTurboIdle:        -1,
		HdparmStandbyCode:  120,
		ChargeEndThreshold: 0,
		Description:        "ARM 4GB zram HDD eco NAS (zram-friendly swappiness=60, 60s dirty coalescing, 10-min HDD standby)",
	},
	"edge_compute": {
		Role:               "edge_compute",
		AllowMutate:        true,
		Swappiness:         60,
		VFSCachePressure:   50,
		DirtyWritebackCS:   1500,
		DirtyExpireCS:      3000,
		LaptopMode:         0,
		RmemMax:            16777216,
		WmemMax:            16777216,
		NoTurboIdle:        -1,
		HdparmStandbyCode:  0,
		ChargeEndThreshold: 0,
		Description:        "Intel N100 QSV media/CI node (hot VFS cache, 16MB media stream buffers, resident QSV/VAAPI)",
	},
	"gateway": {
		Role:               "gateway",
		AllowMutate:        true,
		Swappiness:         10,
		VFSCachePressure:   50,
		DirtyWritebackCS:   1500,
		DirtyExpireCS:      3000,
		LaptopMode:         0,
		RmemMax:            16777216,
		WmemMax:            16777216,
		NoTurboIdle:        -1,
		HdparmStandbyCode:  0,
		ChargeEndThreshold: 0,
		Description:        "OpenWrt soft-router gateway (16MB WireGuard/Tailscale/proxy buffers, low swap, stable forwarding)",
	},
	"portable_laptop": {
		Role:               "portable_laptop",
		AllowMutate:        false,
		Swappiness:         100,
		VFSCachePressure:   100,
		DirtyWritebackCS:   1500,
		DirtyExpireCS:      3000,
		LaptopMode:         0,
		RmemMax:            16777216,
		WmemMax:            16777216,
		NoTurboIdle:        -1,
		HdparmStandbyCode:  0,
		ChargeEndThreshold: 80,
		Description:        "Portable Linux laptop node (80% battery charge cap, zram, BBR, read-only kernel policy)",
	},
	"readonly_vendor": {
		Role:               "readonly_vendor",
		AllowMutate:        false,
		Swappiness:         1,
		VFSCachePressure:   100,
		DirtyWritebackCS:   500,
		DirtyExpireCS:      3000,
		LaptopMode:         0,
		RmemMax:            4194304,
		WmemMax:            4194304,
		NoTurboIdle:        -1,
		HdparmStandbyCode:  0,
		ChargeEndThreshold: 0,
		Description:        "Vendor-firmware read-only telemetry node (strictly forbids kernel mutation or OS upgrades)",
	},
}

var fleetRoleMap = map[string]string{
	"flash":   "all_flash",
	"ha500":   "hdd_eco",
	"gen8":    "hdd_eco",
	"xiaobao": "hdd_eco_arm4g",
	"q2c":     "readonly_vendor",
	"xiaoma":  "readonly_vendor",
	"nucbox":  "edge_compute",
	"n100":    "gateway",
	"datang":  "gateway",
	"r4s":     "gateway",
	"r6s":     "gateway",
	"ap-main": "gateway",
	"a1706":   "portable_laptop",
	"a1398":   "portable_laptop",
	"a1278":   "portable_laptop",
}

// RoleProfiles returns a copy of all formally verified fleet tuning profiles.
func RoleProfiles() map[string]TuningProfile {
	out := make(map[string]TuningProfile, len(roleProfiles))
	for k, v := range roleProfiles {
		out[k] = v
	}
	return out
}

// ProfileNames returns all role profile keys in sorted order.
func ProfileNames() []string {
	out := make([]string, 0, len(roleProfiles))
	for k := range roleProfiles {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// FleetRoleMap returns a copy of the registered node-ID to profile-key mapping.
func FleetRoleMap() map[string]string {
	out := make(map[string]string, len(fleetRoleMap))
	for k, v := range fleetRoleMap {
		out[k] = v
	}
	return out
}

// ProfileForNode returns the verified TuningProfile for nodeID, falling back to
// readonly_vendor for any unknown or empty node identifier.
func ProfileForNode(nodeID string) TuningProfile {
	key := strings.ToLower(strings.TrimSpace(nodeID))
	profName, ok := fleetRoleMap[key]
	if !ok {
		profName = "readonly_vendor"
	}
	return roleProfiles[profName]
}

// RenderSysctlConf renders a sysctl.d configuration for a mutating profile.
// It refuses read-only profiles with an error wrapping ErrReadOnlyProfile.
func RenderSysctlConf(prof TuningProfile) (string, error) {
	if !prof.AllowMutate {
		return "", fmt.Errorf("role %s: %w", prof.Role, ErrReadOnlyProfile)
	}
	lines := []string{
		fmt.Sprintf("# HomeLab Pro formally verified tuning profile (%s)", prof.Role),
		fmt.Sprintf("vm.swappiness = %d", prof.Swappiness),
		fmt.Sprintf("vm.vfs_cache_pressure = %d", prof.VFSCachePressure),
		fmt.Sprintf("vm.dirty_writeback_centisecs = %d", prof.DirtyWritebackCS),
		fmt.Sprintf("vm.dirty_expire_centisecs = %d", prof.DirtyExpireCS),
		fmt.Sprintf("net.core.rmem_max = %d", prof.RmemMax),
		fmt.Sprintf("net.core.wmem_max = %d", prof.WmemMax),
	}
	if prof.LaptopMode > 0 {
		lines = append(lines, fmt.Sprintf("vm.laptop_mode = %d", prof.LaptopMode))
	}
	if prof.Role == "all_flash" || prof.Role == "edge_compute" {
		lines = append(lines,
			"fs.inotify.max_user_watches = 524288",
			"net.ipv4.tcp_fastopen = 3",
		)
	}
	return strings.Join(lines, "\n") + "\n", nil
}

// SelectMediaWorker routes a media transcode/demux job according to Wave-6 Z3 invariants:
//   - Z1: /vol1/ paths route zero-copy to flash-qsv (0 MB wire transfer) when flashQSVOnline.
//   - Z2: remote uploads to nucbox-qsv strictly obey wireTransferMb <= 24.0 (never NaN/Inf).
//   - Z3: large, non-finite, or offline-QSV jobs fall back to local m5-videotoolbox (0 MB wire).
func SelectMediaWorker(path string, sizeMB float64, flashQSVOnline, nucboxQSVOnline bool) MediaWorkerDecision {
	norm := strings.TrimSpace(path)
	if strings.HasPrefix(norm, "/vol1/") && flashQSVOnline {
		return MediaWorkerDecision{
			Target:         "flash-qsv",
			Mode:           "zero-copy-local",
			WireTransferMB: 0.0,
			Reason:         "file resides on Flash NAS /vol1; hardware VAAPI/QSV runs zero-copy on UHD 630",
		}
	}

	szFinite := isFinite(sizeMB)
	sz := 0.0
	if szFinite && sizeMB > 0 {
		sz = sizeMB
	} else if math.IsInf(sizeMB, -1) {
		// Treat -Inf as 0.0 MB; NaN and +Inf are unknown/unbounded and never sent remotely.
		szFinite = true
		sz = 0.0
	}

	if nucboxQSVOnline && szFinite && sz <= InlineQSVLimitMB {
		return MediaWorkerDecision{
			Target:         "nucbox-qsv",
			Mode:           "remote-qsv-inline",
			WireTransferMB: roundTo(sz, 2),
			Reason:         "file <= 24MB offloaded to Intel N100 QSV/VAAPI (:18110)",
		}
	}

	return MediaWorkerDecision{
		Target:         "m5-videotoolbox",
		Mode:           "local-videotoolbox",
		WireTransferMB: 0.0,
		Reason:         "large local file or remote QSV offline; using M5 Max dual Media Engine VideoToolbox",
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func roundTo(v float64, decimals int) float64 {
	if !isFinite(v) {
		return 0.0
	}
	pow := math.Pow10(decimals)
	rounded := math.Round(v*pow) / pow
	if rounded == 0 {
		return 0.0 // normalize -0.0
	}
	return rounded
}
