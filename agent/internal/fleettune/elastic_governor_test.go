package fleettune

import (
	"math"
	"slices"
	"testing"
)

func TestEvaluateElasticGovernorSafetyAndCoordination(t *testing.T) {
	pol := DefaultElasticPolicy()
	pol.PinnedNodes = []string{"leo-03"}

	nodes := []ElasticNodeState{
		// Protected 24x7 boost hosts
		{ID: "flash", OS: "linux", AlwaysOn: true, Protected24x7: true, Online: true, ActiveLeases: 1, TempC: 62, NvmeTempC: 48},
		{ID: "nucbox", OS: "linux", SleepMethod: "linux-s5", Protected24x7: true, Online: true, ActiveLeases: 1, TempC: 55, NvmeTempC: 73.5}, // NVMe over 72C -> MUST throttle!
		// macOS lowpower 24x7
		{ID: "m4a", OS: "macos", SleepMethod: "macos-lowpower", Protected24x7: true, Online: true, ActiveLeases: 0, Load1: 0.4, IdleSec: 1200},
		// Elastic K3s nodes
		{ID: "leo-01", OS: "linux", SleepMethod: "k3s-s5", Online: true, ActiveLeases: 0, Load1: 0.12, AwakeSec: 1800, IdleSec: 1000, SinceLastWakeSec: 1800},
		{ID: "leo-02", OS: "linux", SleepMethod: "k3s-s5", Online: true, ActiveLeases: 0, Load1: 0.10, AwakeSec: 300, IdleSec: 1000, SinceLastWakeSec: 300}, // awake < 600s -> anti-flap HOLD
		{ID: "leo-03", OS: "linux", SleepMethod: "k3s-s5", Online: true, ActiveLeases: 0, Load1: 0.05, AwakeSec: 3600, IdleSec: 2000, SinceLastWakeSec: 3600}, // pinned -> HOLD
		// Elastic Windows node (idle with active interactive session -> HOLD)
		{ID: "n305", OS: "windows", SleepMethod: "win-s3", Online: true, ActiveLeases: 0, Load1: 0.08, AwakeSec: 2400, IdleSec: 1200, SinceLastWakeSec: 2400, InteractiveSessions: 1},
	}

	plan := EvaluateElasticGovernor(nodes, ElasticQueuePressure{}, pol)

	// E1 & E3: only leo-01 should auto-sleep
	if !slices.Equal(plan.SleepNodes, []string{"leo-01"}) {
		t.Fatalf("SleepNodes = %v, want [leo-01]", plan.SleepNodes)
	}
	// E4: flash boosts, nucbox throttles due to 73.5C NVMe hotspot
	if plan.ClockTargets["flash"] != "boost" {
		t.Fatalf("flash clock = %q, want boost", plan.ClockTargets["flash"])
	}
	if plan.ClockTargets["nucbox"] != "eco_throttle" {
		t.Fatalf("nucbox clock = %q, want eco_throttle", plan.ClockTargets["nucbox"])
	}
	// E6: m4a enters eco after 1200s idle
	if got, ok := plan.MacLowPowerTarget["m4a"]; !ok || !got {
		t.Fatalf("m4a MacLowPowerTarget = %v (ok=%v), want true", got, ok)
	}
}

func TestEvaluateElasticGovernorHighConcurrencyScaleUp(t *testing.T) {
	pol := DefaultElasticPolicy()
	pol.MaxConcurrentWake = 2
	nodes := []ElasticNodeState{
		{ID: "m4a", OS: "macos", SleepMethod: "macos-lowpower", Protected24x7: true, Online: true, Load1: 0.2, IdleSec: 1200},
		{ID: "leo-01", OS: "linux", SleepMethod: "k3s-s5", Online: false, HasWolMAC: true, SinceLastWakeSec: 900},
		{ID: "leo-02", OS: "linux", SleepMethod: "k3s-s5", Online: false, HasWolMAC: true, SinceLastWakeSec: 900},
		{ID: "leo-03", OS: "linux", SleepMethod: "k3s-s5", Online: false, HasWolMAC: true, SinceLastWakeSec: 120}, // cooldown < 300s
		{ID: "n305", OS: "windows", SleepMethod: "win-s3", Online: false, HasWolMAC: true, SinceLastWakeSec: 900},
	}
	plan := EvaluateElasticGovernor(nodes, ElasticQueuePressure{
		QueuedLinux:         3,
		QueuedWindows:       1,
		ActiveTotal:         4,
		AlwaysOnFreeLinux:   0,
		AlwaysOnFreeWindows: 0,
	}, pol)

	if len(plan.WakeNodes) != 2 || !slices.Equal(plan.WakeNodes, []string{"leo-01", "leo-02"}) {
		t.Fatalf("WakeNodes = %v, want bounded [leo-01 leo-02]", plan.WakeNodes)
	}
	if len(plan.SleepNodes) != 0 {
		t.Fatalf("must not sleep any node during saturation, got %v", plan.SleepNodes)
	}
	if got, ok := plan.MacLowPowerTarget["m4a"]; !ok || got {
		t.Fatalf("m4a must switch to full speed (lowpower=false) under burst, got %v (ok=%v)", got, ok)
	}
}

func TestEvaluateElasticGovernorNaNInfFailClosed(t *testing.T) {
	pol := DefaultElasticPolicy()
	nodes := []ElasticNodeState{
		{ID: "flash", OS: "linux", AlwaysOn: true, Protected24x7: true, Online: true, ActiveLeases: 2, TempC: math.NaN(), NvmeTempC: 40},
		{ID: "leo-01", OS: "linux", SleepMethod: "k3s-s5", Online: true, Load1: math.NaN(), AwakeSec: 3600, IdleSec: 3600, SinceLastWakeSec: 3600},
	}
	plan := EvaluateElasticGovernor(nodes, ElasticQueuePressure{}, pol)
	if plan.ClockTargets["flash"] != "eco_throttle" {
		t.Fatalf("NaN temp must throttle flash, got %q", plan.ClockTargets["flash"])
	}
	if len(plan.SleepNodes) != 0 {
		t.Fatalf("NaN load1 must hold leo-01 fail-closed, got SleepNodes=%v", plan.SleepNodes)
	}
}

func FuzzEvaluateElasticGovernor(f *testing.F) {
	f.Add(1, 0, 0.1, 55.0, 50.0, int64(900), int64(1000), int64(500), 2, 0)
	f.Add(0, 1, 0.9, 88.0, 75.0, int64(100), int64(100), int64(50), 0, 1)
	f.Fuzz(func(t *testing.T, leases, interactive int, load, temp, nvme float64, awake, idle, sinceWake int64, qLinux, freeLinux int) {
		pol := DefaultElasticPolicy()
		nodes := []ElasticNodeState{
			{ID: "nucbox", OS: "linux", SleepMethod: "linux-s5", Protected24x7: true, Online: true, ActiveLeases: max(0, leases), Load1: load, TempC: temp, NvmeTempC: nvme, AwakeSec: awake, IdleSec: idle, SinceLastWakeSec: sinceWake},
			{ID: "leo-01", OS: "linux", SleepMethod: "k3s-s5", Online: true, ActiveLeases: max(0, leases), InteractiveSessions: max(0, interactive), Load1: load, TempC: temp, AwakeSec: awake, IdleSec: idle, SinceLastWakeSec: sinceWake},
			{ID: "leo-02", OS: "linux", SleepMethod: "k3s-s5", Online: false, HasWolMAC: true, SinceLastWakeSec: sinceWake},
		}
		plan := EvaluateElasticGovernor(nodes, ElasticQueuePressure{QueuedLinux: max(0, qLinux), AlwaysOnFreeLinux: max(0, freeLinux)}, pol)
		// E1: nucbox (Protected24x7) NEVER in SleepNodes
		if slices.Contains(plan.SleepNodes, "nucbox") {
			t.Fatalf("E1 violated: protected24x7 nucbox in SleepNodes")
		}
		// E2 & E3: if leo-01 is in SleepNodes, all safety conditions must hold
		if slices.Contains(plan.SleepNodes, "leo-01") {
			if leases > 0 || interactive > 0 || qLinux > 0 || !isFinite(load) || load >= pol.IdleLoadMax || awake < pol.MinAwakeSec || idle < pol.IdleGraceSec || sinceWake < pol.WakeCooldownSec {
				t.Fatalf("E2/E3 violated: leo-01 slept unsafely (leases=%d inter=%d q=%d load=%v awake=%d idle=%d cool=%d)", leases, interactive, qLinux, load, awake, idle, sinceWake)
			}
		}
		// E4: nucbox over thermal ceiling or NaN/Inf must NEVER boost
		if (!isFinite(temp) || temp >= pol.ThermalAbortC || !isFinite(nvme) || nvme >= pol.NvmeAbortC) && plan.ClockTargets["nucbox"] == "boost" {
			t.Fatalf("E4 violated: nucbox boosted despite thermal ceiling (temp=%v nvme=%v)", temp, nvme)
		}
		// E5: wake count strictly bounded
		if len(plan.WakeNodes) > pol.MaxConcurrentWake {
			t.Fatalf("E5 violated: len(WakeNodes)=%d > %d", len(plan.WakeNodes), pol.MaxConcurrentWake)
		}
	})
}
