package fleettune

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
)

func TestRoleProfilesInvariantsWave6(t *testing.T) {
	profiles := RoleProfiles()
	wantKeys := []string{
		"all_flash",
		"edge_compute",
		"gateway",
		"hdd_eco",
		"hdd_eco_arm4g",
		"portable_laptop",
		"readonly_vendor",
	}
	if !slices.Equal(ProfileNames(), wantKeys) {
		t.Fatalf("ProfileNames() = %v, want %v", ProfileNames(), wantKeys)
	}
	if len(profiles) != len(wantKeys) {
		t.Fatalf("len(RoleProfiles()) = %d, want %d", len(profiles), len(wantKeys))
	}

	nodes := make([]string, 0, len(FleetRoleMap())+3)
	for node := range FleetRoleMap() {
		nodes = append(nodes, node)
	}
	nodes = append(nodes, "unknown-device", "", "  FLASH  ")

	for _, nodeID := range nodes {
		prof := ProfileForNode(nodeID)
		switch prof.Role {
		case "all_flash":
			if !prof.AllowMutate || prof.Swappiness > 15 || prof.HdparmStandbyCode != 0 || prof.NoTurboIdle != 1 {
				t.Fatalf("all_flash invariant violated for %q: %+v", nodeID, prof)
			}
		case "hdd_eco":
			if !prof.AllowMutate || prof.DirtyWritebackCS < 3000 || prof.LaptopMode < 1 ||
				prof.HdparmStandbyCode < 60 || prof.HdparmStandbyCode > 240 {
				t.Fatalf("hdd_eco invariant violated for %q: %+v", nodeID, prof)
			}
		case "gateway":
			if !prof.AllowMutate || prof.Swappiness > 20 || prof.RmemMax < 4194304 || prof.RmemMax > 33554432 {
				t.Fatalf("gateway invariant violated for %q: %+v", nodeID, prof)
			}
		case "edge_compute":
			if !prof.AllowMutate || prof.HdparmStandbyCode != 0 {
				t.Fatalf("edge_compute invariant violated for %q: %+v", nodeID, prof)
			}
		case "portable_laptop":
			if prof.AllowMutate || prof.ChargeEndThreshold < 60 || prof.ChargeEndThreshold > 85 {
				t.Fatalf("portable_laptop invariant violated for %q: %+v", nodeID, prof)
			}
			if _, err := RenderSysctlConf(prof); !errors.Is(err, ErrReadOnlyProfile) {
				t.Fatalf("portable_laptop must refuse sysctl generation, got err=%v", err)
			}
		case "readonly_vendor":
			if prof.AllowMutate {
				t.Fatalf("readonly_vendor must never allow mutate: %+v", prof)
			}
			if _, err := RenderSysctlConf(prof); !errors.Is(err, ErrReadOnlyProfile) {
				t.Fatalf("readonly_vendor must refuse sysctl generation, got err=%v", err)
			}
		default:
			t.Fatalf("unexpected role %q for node %q", prof.Role, nodeID)
		}
	}
}

func TestRenderSysctlConfExactBounds(t *testing.T) {
	for name, prof := range RoleProfiles() {
		conf, err := RenderSysctlConf(prof)
		if !prof.AllowMutate {
			if !errors.Is(err, ErrReadOnlyProfile) {
				t.Fatalf("profile %s expected ErrReadOnlyProfile, got %v", name, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("RenderSysctlConf(%s) unexpected error: %v", name, err)
		}
		for _, want := range []string{
			fmt.Sprintf("vm.swappiness = %d", prof.Swappiness),
			fmt.Sprintf("vm.vfs_cache_pressure = %d", prof.VFSCachePressure),
			fmt.Sprintf("vm.dirty_writeback_centisecs = %d", prof.DirtyWritebackCS),
			fmt.Sprintf("vm.dirty_expire_centisecs = %d", prof.DirtyExpireCS),
			fmt.Sprintf("net.core.rmem_max = %d", prof.RmemMax),
			fmt.Sprintf("net.core.wmem_max = %d", prof.WmemMax),
		} {
			if !strings.Contains(conf, want) {
				t.Fatalf("profile %s sysctl missing %q:\n%s", name, want, conf)
			}
		}
		if prof.Role == "hdd_eco" && !strings.Contains(conf, fmt.Sprintf("vm.laptop_mode = %d", prof.LaptopMode)) {
			t.Fatalf("hdd_eco profile %s missing vm.laptop_mode", name)
		}
		if (prof.Role == "all_flash" || prof.Role == "edge_compute") &&
			(!strings.Contains(conf, "fs.inotify.max_user_watches = 524288") || !strings.Contains(conf, "net.ipv4.tcp_fastopen = 3")) {
			t.Fatalf("profile %s missing inotify/tcp_fastopen tuning", name)
		}
	}
}

func TestSelectMediaWorkerBoundariesAndNonFinite(t *testing.T) {
	cases := []struct {
		name       string
		path       string
		sizeMB     float64
		flashOn    bool
		nucboxOn   bool
		wantTarget string
		wantWireMB float64
	}{
		{"vol1_zero_copy", "/vol1/media/clip.mp4", 1500.0, true, true, "flash-qsv", 0.0},
		{"vol1_zero_copy_nan_safe", "/vol1/media/clip.mp4", math.NaN(), true, true, "flash-qsv", 0.0},
		{"vol1_flash_offline_small", "/vol1/media/clip.mp4", 24.0, false, true, "nucbox-qsv", 24.0},
		{"vol1_flash_offline_large", "/vol1/media/clip.mp4", 24.01, false, true, "m5-videotoolbox", 0.0},
		{"local_inline_exact_limit", "/tmp/demo.mp4", 24.0, true, true, "nucbox-qsv", 24.0},
		{"local_inline_negative_clamped", "/tmp/demo.mp4", -5.0, false, true, "nucbox-qsv", 0.0},
		{"local_over_limit", "/tmp/demo.mp4", 24.001, true, true, "m5-videotoolbox", 0.0},
		{"local_nan_fails_safe", "/tmp/demo.mp4", math.NaN(), true, true, "m5-videotoolbox", 0.0},
		{"local_pos_inf_fails_safe", "/tmp/demo.mp4", math.Inf(1), true, true, "m5-videotoolbox", 0.0},
		{"local_neg_inf_clamped_zero", "/tmp/demo.mp4", math.Inf(-1), false, true, "nucbox-qsv", 0.0},
		{"both_offline", "/vol1/media/a.mp4", 1.0, false, false, "m5-videotoolbox", 0.0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SelectMediaWorker(tc.path, tc.sizeMB, tc.flashOn, tc.nucboxOn)
			if got.Target != tc.wantTarget || got.WireTransferMB != tc.wantWireMB {
				t.Fatalf("got %+v, want target=%s wire=%.2f", got, tc.wantTarget, tc.wantWireMB)
			}
			if _, err := json.Marshal(got); err != nil {
				t.Fatalf("JSON marshal failed: %v", err)
			}
		})
	}
}

func TestEvaluateTidalGateWave7Invariants(t *testing.T) {
	base := HostVitals{ACPower: true, IdleSec: 600, TempC: 67.9, Load1: 3.99, HDDMaintenanceWindow: false}
	dec := EvaluateTidalGate(base, false)
	if !dec.Admit || dec.Action != "run" || slices.Contains(dec.AllowedTasks, "hdd_archive_sweep") {
		t.Fatalf("expected admit without hdd sweep: %+v", dec)
	}

	// T5: HDD maintenance window unlocks hdd_archive_sweep.
	withWin := base
	withWin.HDDMaintenanceWindow = true
	dec = EvaluateTidalGate(withWin, false)
	if !dec.Admit || !slices.Contains(dec.AllowedTasks, "hdd_archive_sweep") {
		t.Fatalf("expected hdd_archive_sweep in maintenance window: %+v", dec)
	}

	// T1: Battery safety (defer when idle, preempt when running).
	batt := base
	batt.ACPower = false
	if d := EvaluateTidalGate(batt, false); d.Admit || d.Action != "defer" || d.Reason != "on_battery_power" {
		t.Fatalf("T1 defer failed: %+v", d)
	}
	if d := EvaluateTidalGate(batt, true); d.Admit || d.Action != "preempt" || d.Reason != "on_battery_power" {
		t.Fatalf("T1 preempt failed: %+v", d)
	}

	// T2: Idle boundary (599.9 denied, 600 admitted).
	active := base
	active.IdleSec = 599.9
	if d := EvaluateTidalGate(active, false); d.Admit || d.Action != "defer" {
		t.Fatalf("T2 defer failed: %+v", d)
	}
	if d := EvaluateTidalGate(active, true); d.Admit || d.Action != "preempt" {
		t.Fatalf("T2 preempt failed: %+v", d)
	}

	// T3: Thermal hysteresis (68C defers start, but running continues at 68..71.9C and aborts at 72.0C).
	warm := base
	warm.TempC = 68.0
	if d := EvaluateTidalGate(warm, false); d.Admit || d.Action != "defer" {
		t.Fatalf("T3 start at 68C must defer: %+v", d)
	}
	if d := EvaluateTidalGate(warm, true); !d.Admit || d.Action != "run" {
		t.Fatalf("T3 running at 68C should continue until 72C: %+v", d)
	}
	hot := base
	hot.TempC = 72.0
	if d := EvaluateTidalGate(hot, true); d.Admit || d.Action != "preempt" {
		t.Fatalf("T3 running at 72C must preempt: %+v", d)
	}

	// T4: Load ceiling on start (>= 4.0 defers; running ignores start load gate).
	busy := base
	busy.Load1 = 4.0
	if d := EvaluateTidalGate(busy, false); d.Admit || d.Action != "defer" {
		t.Fatalf("T4 load=4.0 start must defer: %+v", d)
	}
	if d := EvaluateTidalGate(busy, true); !d.Admit || d.Action != "run" {
		t.Fatalf("T4 running with load=4.0 and cool temp continues: %+v", d)
	}

	// Non-finite inputs fail closed.
	for _, bad := range []HostVitals{
		{ACPower: true, IdleSec: math.NaN(), TempC: 50, Load1: 1},
		{ACPower: true, IdleSec: math.Inf(1), TempC: 50, Load1: 1},
		{ACPower: true, IdleSec: 900, TempC: math.NaN(), Load1: 1},
		{ACPower: true, IdleSec: 900, TempC: math.Inf(-1), Load1: 1},
		{ACPower: true, IdleSec: 900, TempC: 50, Load1: math.NaN()},
		{ACPower: true, IdleSec: 900, TempC: 50, Load1: math.Inf(1)},
	} {
		if d := EvaluateTidalGate(bad, false); d.Admit {
			t.Fatalf("non-finite vitals %+v must never admit: %+v", bad, d)
		}
		if _, err := json.Marshal(SanitizeVitals(bad)); err != nil {
			t.Fatalf("SanitizeVitals JSON marshal failed: %v", err)
		}
	}
}

func TestRouterAndWifiAPPlansWave8(t *testing.T) {
	// Single-queue ARM router with 4 cores & 2GB RAM.
	p1 := RouterDataplanePlan(true, 4, 1, 2048)
	if p1.FlowOffloading || !p1.PacketSteering || p1.DNSCacheSize != 4096 || p1.NetdevMaxBacklog != 8192 {
		t.Fatalf("unexpected router plan p1: %+v", p1)
	}
	// Full-RSS x86 router with 4 cores, 4 queues & 8GB RAM.
	p2 := RouterDataplanePlan(true, 4, 4, 8192)
	if p2.FlowOffloading || p2.PacketSteering || p2.DNSCacheSize != 10000 {
		t.Fatalf("unexpected router plan p2: %+v", p2)
	}
	// Clamped low-RAM / zero-core edge case.
	p3 := RouterDataplanePlan(false, 0, 0, 128)
	if p3.FlowOffloading || p3.PacketSteering || p3.DNSCacheSize != 1000 {
		t.Fatalf("unexpected router plan p3: %+v", p3)
	}

	// WpadWnmSupported capability gate: wpad-basic must NEVER emit 802.11v.
	apBasic := WifiAPRadioPlan(WifiAPInput{Supports160MHz: true, DFSRequired: false, WpadWnmSupported: false})
	if apBasic.Radio0Channel != 11 || apBasic.Radio0HtMode != "HE20" || apBasic.Radio1HtMode != "HE160" ||
		!apBasic.IEEE80211k || apBasic.BSSTransition || apBasic.WNMSleepMode || !apBasic.WEDEnabled {
		t.Fatalf("unexpected apBasic plan: %+v", apBasic)
	}
	apFull := WifiAPRadioPlan(WifiAPInput{Supports160MHz: true, DFSRequired: true, WpadWnmSupported: true, Sibling2GChannels: []int{11, 1}})
	if apFull.Radio0Channel != 6 || apFull.Radio1HtMode != "HE80" || !apFull.BSSTransition || !apFull.WNMSleepMode {
		t.Fatalf("unexpected apFull plan: %+v", apFull)
	}
}

func TestSleepAfterAndOMLXEnvelopeWave9(t *testing.T) {
	got := SleepAfterCandidates([]string{"NUCBOX", "flash", "m5", "leo-03", "LEO-01", "leo-01", "n305", "ap-main", "unknown", ""})
	want := []string{"leo-01", "leo-03", "n305"}
	if !slices.Equal(got, want) {
		t.Fatalf("SleepAfterCandidates() = %v, want %v", got, want)
	}
	empty := SleepAfterCandidates([]string{"flash", "nucbox", "m4a"})
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected non-nil empty slice, got %#v", empty)
	}

	// Valid M5 Max Config E + affine8.
	okRes := ValidateOMLXKvAndEnvelope(OMLXEnvelopeInput{
		Scheme:          "affine8",
		Bits:            8.0,
		HotCacheGB:      16.0,
		TotalRAMGB:      128.0,
		PinnedGB:        20.0,
		OmniGB:          22.5,
		OSReserveGB:     24.0,
		SecondaryTTLSec: 600,
	})
	if !okRes.OK || !okRes.KVOK || !okRes.HotCacheOK || !okRes.EnvelopeOK || !okRes.TTLOK ||
		okRes.TotalResidentGB != 82.5 || okRes.WiredCapGB != 96.0 {
		t.Fatalf("expected valid oMLX envelope, got %+v", okRes)
	}

	// Reject mismatched bits, zero TTL, over-cap envelope, NaN, negative values.
	badCases := []OMLXEnvelopeInput{
		{Scheme: "affine8", Bits: 4.0, HotCacheGB: 16, TotalRAMGB: 128, PinnedGB: 20, OmniGB: 22.5, OSReserveGB: 24, SecondaryTTLSec: 600},
		{Scheme: "affine8", Bits: 8.0, HotCacheGB: 16, TotalRAMGB: 128, PinnedGB: 20, OmniGB: 22.5, OSReserveGB: 24, SecondaryTTLSec: 0},
		{Scheme: "turboquant", Bits: 2.5, HotCacheGB: 33, TotalRAMGB: 128, PinnedGB: 10, OmniGB: 10, OSReserveGB: 24, SecondaryTTLSec: 300},
		{Scheme: "affine4", Bits: 4.0, HotCacheGB: 16, TotalRAMGB: 128, PinnedGB: 40, OmniGB: 30, OSReserveGB: 24, SecondaryTTLSec: 300},
		{Scheme: "affine8", Bits: math.NaN(), HotCacheGB: 16, TotalRAMGB: 128, PinnedGB: 20, OmniGB: 22.5, OSReserveGB: 24, SecondaryTTLSec: 600},
		{Scheme: "affine8", Bits: 8.0, HotCacheGB: 16, TotalRAMGB: 128, PinnedGB: -5, OmniGB: 22.5, OSReserveGB: 24, SecondaryTTLSec: 600},
	}
	for i, tc := range badCases {
		res := ValidateOMLXKvAndEnvelope(tc)
		if res.OK {
			t.Fatalf("badCases[%d] unexpectedly passed: %+v", i, res)
		}
		if _, err := json.Marshal(res); err != nil {
			t.Fatalf("badCases[%d] JSON marshal failed: %v", i, err)
		}
	}
}

func TestPlanElasticMediaBurstWave10(t *testing.T) {
	short := PlanElasticMediaBurst(DefaultElasticBurstInput(20.0, true))
	if short.WakeElastic || len(short.WokenNodes) != 0 || len(short.SleepAfterNodes) != 0 || short.TotalFPS1080p != 917.0 {
		t.Fatalf("20.0m boundary must not wake elastic pool: %+v", short)
	}

	bulk := PlanElasticMediaBurst(DefaultElasticBurstInput(45.0, true))
	wantNodes := []string{"leo-01", "leo-02", "leo-03", "n305"}
	if !bulk.WakeElastic || !slices.Equal(bulk.WokenNodes, wantNodes) || !slices.Equal(bulk.SleepAfterNodes, wantNodes) ||
		bulk.BaseFPS1080p != 917.0 || bulk.TotalFPS1080p != 1697.0 {
		t.Fatalf("45.0m bulk burst plan mismatch: %+v", bulk)
	}

	disallowed := PlanElasticMediaBurst(DefaultElasticBurstInput(120.0, false))
	if disallowed.WakeElastic || len(disallowed.WokenNodes) != 0 || len(disallowed.SleepAfterNodes) != 0 {
		t.Fatalf("allowWake=false must never wake elastic nodes: %+v", disallowed)
	}

	nonFinite := PlanElasticMediaBurst(ElasticBurstInput{VideoMinutes: math.NaN(), AllowWakeElastic: true})
	if nonFinite.WakeElastic || nonFinite.VideoMinutes != 0 || nonFinite.EstWallSec != 0 {
		t.Fatalf("NaN minutes must clamp to 0 without waking: %+v", nonFinite)
	}
}
