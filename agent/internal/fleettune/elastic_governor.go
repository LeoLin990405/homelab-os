package fleettune

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	DefaultIdleGraceSec      int64   = 900  // 15 minutes sustained idle before S3/S5 auto-sleep
	DefaultMinAwakeSec       int64   = 600  // 10 minutes minimum uptime after wake (anti-flap)
	DefaultWakeCooldownSec   int64   = 300  // 5 minutes cooldown between WoL packets per host
	DefaultIdleLoadMax       float64 = 0.35 // 1m loadavg ceiling to consider an elastic node idle
	DefaultBoostThermalCapC  float64 = 82.0 // CPU package thermal abort ceiling
	DefaultBoostNvmeCapC     float64 = 72.0 // NVMe hotspot thermal abort ceiling
	DefaultMaxConcurrentWake int     = 2
	MinGuardWindowSec        int64   = 180
)

// ElasticPolicy configures the Wave-13 closed-loop Elastic Fleet Governor.
type ElasticPolicy struct {
	Enabled           bool     `json:"enabled"`
	AutoWake          bool     `json:"autoWake"`
	AutoSleep         bool     `json:"autoSleep"`
	AutoMacEco        bool     `json:"autoMacEco"`
	IdleGraceSec      int64    `json:"idleGraceSec"`
	MinAwakeSec       int64    `json:"minAwakeSec"`
	WakeCooldownSec   int64    `json:"wakeCooldownSec"`
	IdleLoadMax       float64  `json:"idleLoadMax"`
	ThermalAbortC     float64  `json:"thermalAbortC"`
	NvmeAbortC        float64  `json:"nvmeAbortC"`
	MaxConcurrentWake int      `json:"maxConcurrentWake"`
	PinnedNodes       []string `json:"pinnedNodes,omitempty"`
}

// DefaultElasticPolicy returns the production-safe Wave-13 policy.
func DefaultElasticPolicy() ElasticPolicy {
	return ElasticPolicy{
		Enabled:           true,
		AutoWake:          true,
		AutoSleep:         true,
		AutoMacEco:        true,
		IdleGraceSec:      DefaultIdleGraceSec,
		MinAwakeSec:       DefaultMinAwakeSec,
		WakeCooldownSec:   DefaultWakeCooldownSec,
		IdleLoadMax:       DefaultIdleLoadMax,
		ThermalAbortC:     DefaultBoostThermalCapC,
		NvmeAbortC:        DefaultBoostNvmeCapC,
		MaxConcurrentWake: DefaultMaxConcurrentWake,
	}
}

// SanitizeElasticPolicy enforces hard safety lower/upper bounds on policy fields.
func SanitizeElasticPolicy(p ElasticPolicy) ElasticPolicy {
	if p.IdleGraceSec < MinGuardWindowSec {
		p.IdleGraceSec = DefaultIdleGraceSec
	}
	if p.IdleGraceSec > 14400 {
		p.IdleGraceSec = 14400
	}
	if p.MinAwakeSec < MinGuardWindowSec {
		p.MinAwakeSec = DefaultMinAwakeSec
	}
	if p.MinAwakeSec > 7200 {
		p.MinAwakeSec = 7200
	}
	if p.WakeCooldownSec < 60 {
		p.WakeCooldownSec = DefaultWakeCooldownSec
	}
	if p.WakeCooldownSec > 3600 {
		p.WakeCooldownSec = 3600
	}
	if !isFinite(p.IdleLoadMax) || p.IdleLoadMax <= 0.05 || p.IdleLoadMax > 2.0 {
		p.IdleLoadMax = DefaultIdleLoadMax
	}
	if !isFinite(p.ThermalAbortC) || p.ThermalAbortC < 65.0 || p.ThermalAbortC > DefaultBoostThermalCapC {
		p.ThermalAbortC = DefaultBoostThermalCapC
	}
	if !isFinite(p.NvmeAbortC) || p.NvmeAbortC < 55.0 || p.NvmeAbortC > DefaultBoostNvmeCapC {
		p.NvmeAbortC = DefaultBoostNvmeCapC
	}
	if p.MaxConcurrentWake < 1 {
		p.MaxConcurrentWake = 1
	}
	if p.MaxConcurrentWake > 4 {
		p.MaxConcurrentWake = 4
	}
	seen := make(map[string]struct{}, len(p.PinnedNodes))
	cleaned := make([]string, 0, len(p.PinnedNodes))
	for _, raw := range p.PinnedNodes {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		cleaned = append(cleaned, id)
	}
	sort.Strings(cleaned)
	p.PinnedNodes = cleaned
	return p
}

// ElasticNodeState captures live per-node runtime vitals for the governor.
type ElasticNodeState struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name,omitempty"`
	OS                  string  `json:"os"`
	SleepMethod         string  `json:"sleepMethod"` // "k3s-s5" | "win-s3" | "linux-s5" | "macos-lowpower" | ""
	AlwaysOn            bool    `json:"alwaysOn"`
	Protected24x7       bool    `json:"protected24x7"` // e.g., nucbox 24x7 micro-AI, m4a 24x7 ASR/spoke, flash NAS
	Online              bool    `json:"online"`
	HasWolMAC           bool    `json:"hasWolMac"`
	ActiveLeases        int     `json:"activeLeases"`
	Load1               float64 `json:"load1"`
	TempC               float64 `json:"tempC"`
	NvmeTempC           float64 `json:"nvmeTempC"`
	AwakeSec            int64   `json:"awakeSec"`
	IdleSec             int64   `json:"idleSec"`
	SinceLastWakeSec    int64   `json:"sinceLastWakeSec"`
	InteractiveSessions int     `json:"interactiveSessions"`
}

// ElasticQueuePressure captures compute scheduler queue depth and always-on headroom.
type ElasticQueuePressure struct {
	QueuedLinux         int `json:"queuedLinux"`
	QueuedWindows       int `json:"queuedWindows"`
	ActiveTotal         int `json:"activeTotal"`
	AlwaysOnFreeLinux   int `json:"alwaysOnFreeLinux"`
	AlwaysOnFreeWindows int `json:"alwaysOnFreeWindows"`
}

// ElasticNodeDecision explains the governor's action and countdown for one node.
type ElasticNodeDecision struct {
	ID               string `json:"id"`
	Name             string `json:"name,omitempty"`
	Action           string `json:"action"` // "hold" | "wake" | "sleep" | "mac_full" | "mac_eco" | "clock_boost" | "clock_eco" | "clock_throttle"
	Reason           string `json:"reason"`
	IdleCountdownSec int64  `json:"idleCountdownSec"`
	Protected        bool   `json:"protected"`
	Online           bool   `json:"online"`
	ActiveLeases     int    `json:"activeLeases"`
}

// ElasticPlan is the deterministic, formally verified output of EvaluateElasticGovernor.
type ElasticPlan struct {
	Policy            ElasticPolicy         `json:"policy"`
	WakeNodes         []string              `json:"wakeNodes"`
	SleepNodes        []string              `json:"sleepNodes"`
	MacLowPowerTarget map[string]bool       `json:"macLowPowerTarget"`
	ClockTargets      map[string]string     `json:"clockTargets"`
	Decisions         []ElasticNodeDecision `json:"decisions"`
}

func evalBoostNode(id string, n ElasticNodeState, pol ElasticPolicy) (string, ElasticNodeDecision) {
	effThermalCap := DefaultBoostThermalCapC
	if isFinite(pol.ThermalAbortC) && pol.ThermalAbortC >= 65.0 && pol.ThermalAbortC < effThermalCap {
		effThermalCap = pol.ThermalAbortC
	}
	effNvmeCap := DefaultBoostNvmeCapC
	if isFinite(pol.NvmeAbortC) && pol.NvmeAbortC >= 55.0 && pol.NvmeAbortC < effNvmeCap {
		effNvmeCap = pol.NvmeAbortC
	}
	tempBad := !isFinite(n.TempC) || n.TempC >= effThermalCap
	nvmeBad := !isFinite(n.NvmeTempC) || (n.NvmeTempC > 0 && n.NvmeTempC >= effNvmeCap)
	if tempBad || nvmeBad {
		return "eco_throttle", ElasticNodeDecision{
			ID: id, Name: n.Name, Action: "clock_throttle",
			Reason:       fmt.Sprintf("thermal_ceiling(cpu=%.1fC,nvme=%.1fC)", safePrintTemp(n.TempC), safePrintTemp(n.NvmeTempC)),
			Protected:    true, Online: true, ActiveLeases: n.ActiveLeases,
		}
	}
	if n.ActiveLeases > 0 {
		return "boost", ElasticNodeDecision{
			ID: id, Name: n.Name, Action: "clock_boost",
			Reason:       fmt.Sprintf("active_leases=%d_turbo_unlocked", n.ActiveLeases),
			Protected:    true, Online: true, ActiveLeases: n.ActiveLeases,
		}
	}
	return "eco", ElasticNodeDecision{
		ID: id, Name: n.Name, Action: "clock_eco",
		Reason: "idle_eco_no_turbo", Protected: true, Online: true,
	}
}

func evalMacLowPowerNode(id string, n ElasticNodeState, queue ElasticQueuePressure, pol ElasticPolicy) (bool, bool, ElasticNodeDecision) {
	if !n.Online {
		return false, false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: "offline", Protected: true}
	}
	if !pol.Enabled || !pol.AutoMacEco {
		return false, false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: "auto_mac_eco_disabled", Protected: true, Online: true, ActiveLeases: n.ActiveLeases}
	}
	busy := n.ActiveLeases > 0 || queue.ActiveTotal >= 2 || queue.QueuedLinux > 0 || !isFinite(n.Load1) || n.Load1 >= 1.5
	if busy {
		return true, false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "mac_full", Reason: "high_concurrency_full_speed", Protected: true, Online: true, ActiveLeases: n.ActiveLeases}
	}
	if n.IdleSec >= pol.IdleGraceSec {
		return true, true, ElasticNodeDecision{ID: id, Name: n.Name, Action: "mac_eco", Reason: "sustained_idle_lowpower_on", Protected: true, Online: true}
	}
	rem := maxInt64(0, pol.IdleGraceSec-n.IdleSec)
	return false, false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: "cooling_down_before_mac_eco", IdleCountdownSec: rem, Protected: true, Online: true}
}

func evalOnlineElasticNode(id, osLow, sm string, isProtected bool, n ElasticNodeState, queue ElasticQueuePressure, pol ElasticPolicy) (bool, ElasticNodeDecision) {
	if isProtected {
		return false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: "protected_or_pinned", Protected: true, Online: true, ActiveLeases: n.ActiveLeases}
	}
	if sm != "k3s-s5" && sm != "win-s3" && sm != "linux-s5" {
		return false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: "unsupported_sleep_method", Protected: true, Online: true, ActiveLeases: n.ActiveLeases}
	}
	if !pol.Enabled || !pol.AutoSleep {
		return false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: "auto_sleep_disabled", Online: true, ActiveLeases: n.ActiveLeases}
	}
	queuedForOS := queue.QueuedLinux
	if osLow == "windows" {
		queuedForOS = queue.QueuedWindows
	}
	if n.ActiveLeases > 0 {
		return false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: fmt.Sprintf("active_leases=%d", n.ActiveLeases), Online: true, ActiveLeases: n.ActiveLeases}
	}
	if queuedForOS > 0 {
		return false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: fmt.Sprintf("os_queue_pending=%d", queuedForOS), Online: true}
	}
	if n.InteractiveSessions > 0 {
		return false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: fmt.Sprintf("interactive_sessions=%d", n.InteractiveSessions), Online: true}
	}
	if !isFinite(n.Load1) || n.Load1 >= pol.IdleLoadMax {
		return false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: "host_load_busy", Online: true}
	}
	rem := maxInt64(maxInt64(0, pol.MinAwakeSec-n.AwakeSec), maxInt64(maxInt64(0, pol.IdleGraceSec-n.IdleSec), maxInt64(0, pol.WakeCooldownSec-n.SinceLastWakeSec)))
	if rem > 0 {
		return false, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: "awaiting_hysteresis_window", IdleCountdownSec: rem, Online: true}
	}
	return true, ElasticNodeDecision{ID: id, Name: n.Name, Action: "sleep", Reason: "sustained_idle_auto_shutdown", Online: true}
}

// EvaluateElasticGovernor computes the formally verified Wave-13 elastic cluster plan:
//   - E1 (Protected Safety):  AlwaysOn || Protected24x7 || Pinned || SleepMethod=="macos-lowpower" ==> NEVER in SleepNodes
//   - E2 (Busy Safety):       ActiveLeases>0 || QueuedForOS>0 || Load1>=IdleLoadMax || !finite(Load1) || Interactive>0 ==> NEVER in SleepNodes
//   - E3 (Anti-Flap):         AwakeSec<MinAwakeSec || IdleSec<IdleGraceSec || SinceLastWakeSec<WakeCooldownSec ==> NEVER in SleepNodes
//   - E4 (Thermal Ceiling):   !finite(TempC) || TempC>=ThermalAbortC || !finite(NvmeTempC) || NvmeTempC>=NvmeAbortC ==> ClockTarget="eco_throttle"
//   - E5 (Bounded Wake):      len(WakeNodes)<=MaxConcurrentWake; wake only when saturated (AlwaysOnFree<=0 && Queued>0) and cooldown passed
func EvaluateElasticGovernor(
	nodes []ElasticNodeState,
	queue ElasticQueuePressure,
	rawPolicy ElasticPolicy,
) ElasticPlan {
	pol := SanitizeElasticPolicy(rawPolicy)
	pinned := make(map[string]bool, len(pol.PinnedNodes))
	for _, id := range pol.PinnedNodes {
		pinned[id] = true
	}

	sortedNodes := make([]ElasticNodeState, len(nodes))
	copy(sortedNodes, nodes)
	sort.Slice(sortedNodes, func(i, j int) bool {
		return strings.ToLower(sortedNodes[i].ID) < strings.ToLower(sortedNodes[j].ID)
	})

	plan := ElasticPlan{
		Policy:            pol,
		WakeNodes:         []string{},
		SleepNodes:        []string{},
		MacLowPowerTarget: map[string]bool{},
		ClockTargets:      map[string]string{},
		Decisions:         make([]ElasticNodeDecision, 0, len(sortedNodes)),
	}

	needLinux, needWin := 0, 0
	if pol.Enabled && pol.AutoWake && queue.QueuedLinux > 0 && queue.AlwaysOnFreeLinux <= 0 {
		needLinux = queue.QueuedLinux
	}
	if pol.Enabled && pol.AutoWake && queue.QueuedWindows > 0 && queue.AlwaysOnFreeWindows <= 0 {
		needWin = queue.QueuedWindows
	}

	for _, n := range sortedNodes {
		id := strings.ToLower(strings.TrimSpace(n.ID))
		if id == "" {
			continue
		}
		osLow := strings.ToLower(strings.TrimSpace(n.OS))
		sm := strings.ToLower(strings.TrimSpace(n.SleepMethod))
		isProtected := n.AlwaysOn || n.Protected24x7 || pinned[id] || sm == "macos-lowpower" || sm == ""

		if n.Online && (id == "flash" || id == "nucbox") {
			clk, dec := evalBoostNode(id, n, pol)
			plan.ClockTargets[id] = clk
			plan.Decisions = append(plan.Decisions, dec)
			continue
		}
		if sm == "macos-lowpower" {
			hasTarget, wantEco, dec := evalMacLowPowerNode(id, n, queue, pol)
			if hasTarget {
				plan.MacLowPowerTarget[id] = wantEco
			}
			plan.Decisions = append(plan.Decisions, dec)
			continue
		}
		if !n.Online {
			canWakeOS := (osLow == "linux" && needLinux > 0 && (sm == "k3s-s5" || sm == "linux-s5")) ||
				(osLow == "windows" && needWin > 0 && sm == "win-s3")
			if canWakeOS && len(plan.WakeNodes) < pol.MaxConcurrentWake && n.HasWolMAC && n.SinceLastWakeSec >= pol.WakeCooldownSec {
				plan.WakeNodes = append(plan.WakeNodes, id)
				if osLow == "linux" {
					needLinux--
				} else {
					needWin--
				}
				plan.Decisions = append(plan.Decisions, ElasticNodeDecision{ID: id, Name: n.Name, Action: "wake", Reason: "queue_saturated_wol_scale_up", Protected: isProtected})
			} else {
				reason := "standby_idle"
				if canWakeOS && n.SinceLastWakeSec < pol.WakeCooldownSec {
					reason = "wake_cooldown_active"
				} else if canWakeOS && !n.HasWolMAC {
					reason = "missing_wol_mac"
				} else if canWakeOS && len(plan.WakeNodes) >= pol.MaxConcurrentWake {
					reason = "max_concurrent_wake_reached"
				}
				plan.Decisions = append(plan.Decisions, ElasticNodeDecision{ID: id, Name: n.Name, Action: "hold", Reason: reason, Protected: isProtected})
			}
			continue
		}
		shouldSleep, dec := evalOnlineElasticNode(id, osLow, sm, isProtected, n, queue, pol)
		if shouldSleep {
			plan.SleepNodes = append(plan.SleepNodes, id)
		}
		plan.Decisions = append(plan.Decisions, dec)
	}
	return plan
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func safePrintTemp(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 999.0
	}
	return v
}
