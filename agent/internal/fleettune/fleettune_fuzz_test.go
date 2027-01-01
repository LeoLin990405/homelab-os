package fleettune

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"
)

func FuzzSelectMediaWorker(f *testing.F) {
	f.Add("/vol1/media/clip.mp4", 100.0, true, true)
	f.Add("/tmp/small.mp4", 24.0, false, true)
	f.Add("/tmp/big.mp4", 24.1, true, true)
	f.Add("/tmp/nan.mp4", math.NaN(), true, true)
	f.Add("/tmp/inf.mp4", math.Inf(1), false, true)
	f.Add("/vol1/inf.mp4", math.Inf(-1), true, false)

	f.Fuzz(func(t *testing.T, path string, sizeMB float64, flashOn, nucboxOn bool) {
		dec := SelectMediaWorker(path, sizeMB, flashOn, nucboxOn)
		if !isFinite(dec.WireTransferMB) || dec.WireTransferMB < 0 {
			t.Fatalf("invalid wire transfer: %+v", dec)
		}
		norm := strings.TrimSpace(path)
		if strings.HasPrefix(norm, "/vol1/") && flashOn {
			if dec.Target != "flash-qsv" || dec.WireTransferMB != 0 {
				t.Fatalf("Z1 violated for %q: %+v", path, dec)
			}
		}
		if dec.Target == "nucbox-qsv" {
			if !nucboxOn || dec.WireTransferMB > InlineQSVLimitMB+1e-6 {
				t.Fatalf("Z2 violated: nucboxOn=%v size=%v dec=%+v", nucboxOn, sizeMB, dec)
			}
		}
		if !flashOn && !nucboxOn && dec.Target != "m5-videotoolbox" {
			t.Fatalf("offline fallback violated: %+v", dec)
		}
		if _, err := json.Marshal(dec); err != nil {
			t.Fatalf("json marshal failed: %v", err)
		}
	})
}

func FuzzEvaluateTidalGate(f *testing.F) {
	f.Add(true, 900.0, 52.0, 1.2, false, false)
	f.Add(false, 900.0, 52.0, 1.2, true, true)
	f.Add(true, 599.9, 68.0, 4.0, true, false)
	f.Add(true, 600.0, 72.0, 0.5, false, true)
	f.Add(true, math.NaN(), 50.0, 1.0, true, false)
	f.Add(true, 900.0, math.Inf(1), math.Inf(-1), true, true)

	f.Fuzz(func(t *testing.T, ac bool, idle, temp, load float64, hddWin, running bool) {
		v := HostVitals{
			ACPower:              ac,
			IdleSec:              idle,
			TempC:                temp,
			Load1:                load,
			HDDMaintenanceWindow: hddWin,
		}
		dec := EvaluateTidalGate(v, running)

		if !ac && dec.Admit {
			t.Fatalf("T1 violated: admitted on battery: %+v", dec)
		}
		if (!isFinite(idle) || idle < MinIdleSec) && dec.Admit {
			t.Fatalf("T2 violated: admitted with idle=%v: %+v", idle, dec)
		}
		if !isFinite(temp) && dec.Admit {
			t.Fatalf("T3 violated: admitted with non-finite temp=%v: %+v", temp, dec)
		}
		if isFinite(temp) && running && temp >= AbortTempC {
			if dec.Admit || dec.Action != "preempt" {
				t.Fatalf("T3 running abort violated for temp=%v: %+v", temp, dec)
			}
		}
		if isFinite(temp) && !running && temp >= MaxStartTempC && dec.Admit {
			t.Fatalf("T3 start ceiling violated for temp=%v: %+v", temp, dec)
		}
		if !running && (!isFinite(load) || load >= MaxStartLoad1) && dec.Admit {
			t.Fatalf("T4 start load ceiling violated for load=%v: %+v", load, dec)
		}
		if !hddWin && slices.Contains(dec.AllowedTasks, "hdd_archive_sweep") {
			t.Fatalf("T5 violated: hdd_archive_sweep allowed outside window: %+v", dec)
		}
		if dec.Admit && (dec.Action != "run" || len(dec.AllowedTasks) == 0) {
			t.Fatalf("admitted decision malformed: %+v", dec)
		}
		if !dec.Admit && len(dec.AllowedTasks) != 0 {
			t.Fatalf("denied decision must not allow tasks: %+v", dec)
		}
	})
}

func FuzzRouterDataplanePlan(f *testing.F) {
	f.Add(true, 4, 1, 2048)
	f.Add(false, 4, 4, 8192)
	f.Add(true, 1, 8, 256)
	f.Add(true, -5, -1, 0)

	f.Fuzz(func(t *testing.T, hasProxy bool, cores, rss, ramMB int) {
		plan := RouterDataplanePlan(hasProxy, cores, rss, ramMB)
		effCores := max(1, cores)
		effRSS := max(1, min(effCores, rss))
		effRAM := max(256, ramMB)

		if hasProxy && plan.FlowOffloading {
			t.Fatalf("R1 violated: flowOffloading enabled with transparent proxy")
		}
		if plan.PacketSteering != (effRSS < effCores) {
			t.Fatalf("R2 violated: cores=%d rss=%d steering=%v", effCores, effRSS, plan.PacketSteering)
		}
		if plan.DNSCacheSize > 10000 || float64(plan.DNSCacheSize*256) > float64(effRAM)*1024*1024*0.01 {
			t.Fatalf("R3 violated: ram=%d dnsCache=%d", effRAM, plan.DNSCacheSize)
		}
		if plan.NetdevMaxBacklog < 4096 {
			t.Fatalf("R4 violated: backlog=%d", plan.NetdevMaxBacklog)
		}
	})
}

func FuzzWifiAPRadioPlan(f *testing.F) {
	f.Add(true, false, false, 1, 6)
	f.Add(true, true, true, 11, 6)
	f.Add(false, false, true, 1, 11)

	f.Fuzz(func(t *testing.T, sup160, dfs, wpadWnm bool, sibA, sibB int) {
		plan := WifiAPRadioPlan(WifiAPInput{
			Supports160MHz:    sup160,
			DFSRequired:       dfs,
			WpadWnmSupported:  wpadWnm,
			Sibling2GChannels: []int{sibA, sibB},
		})
		if plan.Radio0HtMode != "HE20" {
			t.Fatalf("W1 violated: radio0HtMode=%q", plan.Radio0HtMode)
		}
		if plan.Radio0Channel != 1 && plan.Radio0Channel != 6 && plan.Radio0Channel != 11 {
			t.Fatalf("W1 violated: invalid 2.4GHz channel %d", plan.Radio0Channel)
		}
		if plan.Radio1HtMode == "HE160" && (!sup160 || dfs) {
			t.Fatalf("W2 violated: HE160 emitted with sup160=%v dfs=%v", sup160, dfs)
		}
		if !plan.IEEE80211k {
			t.Fatalf("W3 violated: ieee80211k must be true")
		}
		if plan.BSSTransition != wpadWnm || plan.WNMSleepMode != wpadWnm {
			t.Fatalf("W3 WNM capability gate violated: wpadWnm=%v plan=%+v", wpadWnm, plan)
		}
	})
}

func FuzzSleepAfterCandidates(f *testing.F) {
	f.Add("leo-01,nucbox,flash,n305,m5,ap-main")
	f.Add("LEO-02,leo-03,ha500,gen8,r4s")
	f.Add("")

	f.Fuzz(func(t *testing.T, raw string) {
		hosts := strings.Split(raw, ",")
		selected := SleepAfterCandidates(hosts)
		for _, h := range selected {
			if !elasticSleepAllowlist[h] {
				t.Fatalf("non-allowlisted host %q selected", h)
			}
			if alwaysOnProtectedNodes[h] {
				t.Fatalf("P1 violated: always-on host %q selected for sleep", h)
			}
		}
		if !slices.IsSorted(selected) {
			t.Fatalf("SleepAfterCandidates output not sorted: %v", selected)
		}
	})
}

func FuzzValidateOMLXKvAndEnvelope(f *testing.F) {
	f.Add("affine8", 8.0, 16.0, 128.0, 20.0, 22.5, 24.0, 600)
	f.Add("turboquant", 2.5, 16.0, 128.0, 20.0, 22.5, 24.0, 300)
	f.Add("affine4", 4.0, 0.0, 128.0, 20.0, 22.5, 24.0, 0)
	f.Add("affine8", math.NaN(), math.Inf(1), 128.0, 20.0, 22.5, 24.0, 600)

	f.Fuzz(func(t *testing.T, scheme string, bits, hotGB, totalRAM, pinned, omni, osRes float64, ttl int) {
		res := ValidateOMLXKvAndEnvelope(OMLXEnvelopeInput{
			Scheme:          scheme,
			Bits:            bits,
			HotCacheGB:      hotGB,
			TotalRAMGB:      totalRAM,
			PinnedGB:        pinned,
			OmniGB:          omni,
			OSReserveGB:     osRes,
			SecondaryTTLSec: ttl,
		})
		if res.OK {
			sc := strings.ToLower(strings.TrimSpace(scheme))
			kvMatch := (sc == "affine8" && bits == 8.0) ||
				(sc == "affine4" && bits == 4.0) ||
				(sc == "turboquant" && validTurboQuantBits[bits])
			if !kvMatch {
				t.Fatalf("I2 violated: scheme=%q bits=%v accepted", scheme, bits)
			}
			if !isFinite(totalRAM) || totalRAM <= 0 || hotGB <= 0 || hotGB > 0.25*totalRAM {
				t.Fatalf("I3 hotCache violated: hot=%v total=%v", hotGB, totalRAM)
			}
			if pinned+omni+hotGB+osRes > 0.75*totalRAM+1e-9 {
				t.Fatalf("I3 resident envelope violated: res=%+v", res)
			}
			if ttl <= 0 {
				t.Fatalf("I3 TTL violated: ttl=%d", ttl)
			}
		}
		if _, err := json.Marshal(res); err != nil {
			t.Fatalf("json marshal failed: %v", err)
		}
	})
}

func FuzzPlanElasticMediaBurst(f *testing.F) {
	f.Add(0.0, 590.0, 327.0, true)
	f.Add(20.0, 590.0, 327.0, true)
	f.Add(45.0, 590.0, 327.0, true)
	f.Add(120.0, 590.0, 327.0, false)
	f.Add(math.NaN(), math.Inf(1), math.Inf(-1), true)

	f.Fuzz(func(t *testing.T, mins, alwaysOnFPS, m5FPS float64, allowWake bool) {
		plan := PlanElasticMediaBurst(ElasticBurstInput{
			VideoMinutes:      mins,
			AlwaysOnQSVFPS:    alwaysOnFPS,
			M5VideoToolboxFPS: m5FPS,
			AllowWakeElastic:  allowWake,
		})
		effMins := 0.0
		if isFinite(mins) && mins > 0 {
			effMins = mins
		}
		if effMins <= ElasticBurstMinVideoMinutes || !allowWake {
			if plan.WakeElastic || len(plan.WokenNodes) != 0 || len(plan.SleepAfterNodes) != 0 {
				t.Fatalf("B2 violated: woke elastic pool unexpectedly: %+v", plan)
			}
		} else {
			if !plan.WakeElastic || !slices.Equal(plan.WokenNodes, plan.SleepAfterNodes) {
				t.Fatalf("B2 violated: woken != sleepAfter: %+v", plan)
			}
		}
		for _, h := range plan.SleepAfterNodes {
			if alwaysOnProtectedNodes[h] || !elasticSleepAllowlist[h] {
				t.Fatalf("B2 violated: protected node %q in sleepAfterNodes", h)
			}
		}
		if _, err := json.Marshal(plan); err != nil {
			t.Fatalf("json marshal failed: %v", err)
		}
	})
}
