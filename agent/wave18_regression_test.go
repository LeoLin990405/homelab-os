package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"homelab-agent/internal/config"
	"homelab-agent/internal/fleettune"
	"homelab-agent/internal/model"
	"homelab-agent/internal/workqueue"
)

func TestHL01AlwaysOnNodeWithSleepMethodNeverScheduledForSleep(t *testing.T) {
	dir := t.TempDir()
	load := 0.05
	a := &Agent{
		life: agentLifecycle{cfg: Config{DataDir: dir}},
	}
	a.life.site = &config.SiteConfig{
		FleetNodes: []config.FleetNodeConfig{
			{ID: "fixture-a", Name: "AlwaysOn", OS: "linux", PowerMode: "always-on", SleepMethod: "linux-s5"},
			{ID: "fixture-b", Name: "OnDemand", OS: "linux", PowerMode: "on-demand", SleepMethod: "linux-s5"},
		},
	}
	a.cache.fleetNodes = []FleetNodeTelemetry{
		{ID: "fixture-a", Name: "AlwaysOn", Online: true, Load1: &load, UptimeSec: 3600},
		{ID: "fixture-b", Name: "OnDemand", Online: true, Load1: &load, UptimeSec: 3600},
	}
	g := &elasticGovernorStore{
		loaded: map[string]fleettune.ElasticPolicy{dir: fleettune.DefaultElasticPolicy()},
		tracks: make(map[string]*elasticNodeTrack),
	}
	t0 := time.Unix(1_800_000_000, 0)
	_, _, _ = g.buildInputs(a, t0)
	nodes, queue, _ := g.buildInputs(a, t0.Add(901*time.Second))
	plan := fleettune.EvaluateElasticGovernor(nodes, queue, g.getPolicy(dir))
	for _, id := range plan.SleepNodes {
		if id == "fixture-a" {
			t.Fatalf("HL-01 violated: always-on fixture-a scheduled for auto-sleep: %v", plan.SleepNodes)
		}
	}
	if len(plan.SleepNodes) != 1 || plan.SleepNodes[0] != "fixture-b" {
		t.Fatalf("expected only fixture-b in SleepNodes, got %v", plan.SleepNodes)
	}
}

func TestHL10ElasticGovernorHardThermalCeilingCannotBeRaised(t *testing.T) {
	pol := fleettune.DefaultElasticPolicy()
	pol.ThermalAbortC = 95.0
	pol.NvmeAbortC = 82.0
	san := fleettune.SanitizeElasticPolicy(pol)
	if san.ThermalAbortC > fleettune.DefaultBoostThermalCapC || san.NvmeAbortC > fleettune.DefaultBoostNvmeCapC {
		t.Fatalf("SanitizeElasticPolicy allowed ceiling above E4 hard cap: %+v", san)
	}
	plan := fleettune.EvaluateElasticGovernor([]fleettune.ElasticNodeState{
		{ID: "flash", OS: "linux", Online: true, Protected24x7: true, AlwaysOn: true, ActiveLeases: 1, TempC: 82.0, NvmeTempC: 72.0},
	}, fleettune.ElasticQueuePressure{}, pol)
	if got := plan.ClockTargets["flash"]; got != "eco_throttle" {
		t.Fatalf("HL-10 violated: expected eco_throttle at 82C/72C, got %q", got)
	}
}

func TestHL11AndHL12PolicyAndPowerModeSaveFailureDoesNotPublishMemory(t *testing.T) {
	badDir := filepath.Join(t.TempDir(), "missing-parent", "sub")
	g := &elasticGovernorStore{loaded: make(map[string]fleettune.ElasticPolicy), tracks: make(map[string]*elasticNodeTrack)}
	orig := fleettune.DefaultElasticPolicy()
	g.loaded[badDir] = orig
	next := orig
	next.Enabled = false
	if _, err := g.savePolicy(badDir, next); err == nil {
		t.Fatalf("expected savePolicy error on missing parent dir")
	}
	if !g.getPolicy(badDir).Enabled {
		t.Fatalf("HL-11 violated: failed savePolicy mutated in-memory policy")
	}

	ps := &powerModeStateStore{loaded: make(map[string]persistedPowerModeState)}
	ps.loaded[badDir] = persistedPowerModeState{Mode: PowerModeFull}
	if err := ps.save(badDir, persistedPowerModeState{Mode: PowerModeLowPower}); err == nil {
		t.Fatalf("expected powerModeStateStore.save error on missing parent dir")
	}
	if got := ps.get(badDir, nil).Mode; got != PowerModeFull {
		t.Fatalf("HL-12 violated: failed powerMode save mutated memory to %q", got)
	}
}

func TestHL04AndHL05SchedulerDurabilityAndTransactionalEventCommit(t *testing.T) {
	// HL-04: Standalone file persistence failure must fail Submit and not retain task in memory.
	conflictDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(conflictDir, "compute-scheduler.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	sched := &ComputeScheduler{nowFn: func() time.Time { return time.Unix(1_800_000_000, 0) }}
	nodes := []computeNodeCapacity{{ID: "flash", Name: "Flash", OS: "linux", Online: true, Status: "idle", MaxSlots: 2, FreeSlots: 2, MemAvailGB: 20, IdleScore: 90}}
	if _, _, err := sched.Submit(conflictDir, TaskSubmitInput{Title: "must-fail", NeedOS: "linux"}, nodes); err == nil {
		t.Fatalf("HL-04 violated: Submit succeeded despite compute-scheduler.json persistence error")
	}

	// HL-05: Shared SQLite transactional commit persists BOTH task snapshot and L3_batch event atomically.
	okDir := t.TempDir()
	eng, err := workqueue.Open(okDir)
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()

	txSched := &ComputeScheduler{nowFn: func() time.Time { return time.Unix(1_800_000_000, 0) }}
	txSched.SetEventCommitter(
		func(_ string, tasksJSON []byte, kind string, task ScheduledTask) error {
			dk := ""
			if kind != "" {
				dk = "compute:" + task.ID + ":" + kind
			}
			_, err := eng.CommitComputeTaskSnapshot(context.Background(), tasksJSON, dk, workqueue.Event{
				Lane: workqueue.LaneBatch, App: "ci", Kind: kind, JobID: task.ID, OK: true, Summary: task.Title,
			})
			return err
		},
		func(_ string) ([]byte, error) { return eng.LoadComputeTaskSnapshot(context.Background()) },
	)
	task, _, err := txSched.Submit(okDir, TaskSubmitInput{Title: "tx-job", NeedOS: "linux", AutoClaim: true}, nodes)
	if err != nil {
		t.Fatalf("transactional Submit failed: %v", err)
	}
	evs, err := eng.ListEvents(context.Background(), workqueue.LaneBatch, "", 0, 10)
	if err != nil || len(evs) != 1 || evs[0].JobID != task.ID {
		t.Fatalf("HL-05: expected 1 committed L3_batch event for %s, got %+v (err=%v)", task.ID, evs, err)
	}
	// Close DB to force failure -> Submit MUST fail and roll back in-memory state!
	_ = eng.Close()
	if _, _, err := txSched.Submit(okDir, TaskSubmitInput{Title: "tx-fail", NeedOS: "linux"}, nodes); err == nil {
		t.Fatalf("HL-05 violated: Submit succeeded when SQLite event store was closed")
	}
}

func TestHL09SameSpokeRepeatedOfflineExpiresStaleOnline(t *testing.T) {
	track := map[string]nasProfileTrack{}
	cur := mergeNASSnapshotsWithTrack("m5", nil, []model.SpokeNASSnapshot{
		{Profile: "flash", Online: true},
		{Profile: "ha500", Online: true},
	}, track)
	// Different spoke (m4a) partial report MUST keep flash & ha500 online!
	cur = mergeNASSnapshotsWithTrack("m4a", cur, []model.SpokeNASSnapshot{
		{Profile: "xiaobao", Online: true},
	}, track)
	// Same spoke (m5) reports ha500 offline once -> transient grace (still online)
	cur = mergeNASSnapshotsWithTrack("m5", cur, []model.SpokeNASSnapshot{
		{Profile: "flash", Online: true},
		{Profile: "ha500", Online: false},
	}, track)
	// Same spoke (m5) reports ha500 offline a 2nd consecutive time -> MUST expire to offline!
	cur = mergeNASSnapshotsWithTrack("m5", cur, []model.SpokeNASSnapshot{
		{Profile: "flash", Online: true},
		{Profile: "ha500", Online: false},
	}, track)
	for _, n := range cur {
		if n.Profile == "ha500" && n.Online {
			t.Fatalf("HL-09 violated: ha500 remained online after 2 consecutive offline reports from same spoke m5")
		}
		if n.Profile == "flash" && !n.Online {
			t.Fatalf("flash should remain online")
		}
		if n.Profile == "xiaobao" && !n.Online {
			t.Fatalf("xiaobao from m4a should be preserved online")
		}
	}
}
