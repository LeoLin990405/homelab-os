package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"homelab-agent/internal/fleettune"
)

func TestFleetCommandsOfflineNoHubConfig(t *testing.T) {
	t.Setenv("HOMELAB_HUB_URL", "")
	t.Setenv("HOMELAB_MCP_URL", "")
	t.Setenv("HOMELAB_API_TOKEN", "")
	missingEnv := filepath.Join(t.TempDir(), "missing.env")

	// 1. hl fleet profiles
	t.Run("profiles", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := runCLI([]string{"fleet", "profiles"}, &out, &errOut, missingEnv)
		if code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, errOut.String())
		}
		var got map[string]fleettune.TuningProfile
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal profiles: %v\nraw=%s", err, out.String())
		}
		if len(got) != 7 || got["all_flash"].Swappiness != 10 || got["readonly_vendor"].AllowMutate {
			t.Fatalf("unexpected profiles payload: %+v", got)
		}
	})

	// 2. hl fleet profiles --node flash --sysctl & readonly rejection
	t.Run("profiles_node_sysctl", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := runCLI([]string{"fleet", "profiles", "--node", "flash", "--sysctl"}, &out, &errOut, missingEnv)
		if code != 0 || !strings.Contains(out.String(), "vm.swappiness = 10") {
			t.Fatalf("expected sysctl output, code=%d out=%q err=%q", code, out.String(), errOut.String())
		}
		out.Reset()
		errOut.Reset()
		code = runCLI([]string{"fleet", "profiles", "--node", "q2c", "--sysctl"}, &out, &errOut, missingEnv)
		if code == 0 {
			t.Fatalf("expected readonly node sysctl error, got code=0 out=%q", out.String())
		}
	})

	// 3. hl fleet burst-plan --minutes N
	t.Run("burst_plan", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := runCLI([]string{"fleet", "burst-plan", "--minutes", "45"}, &out, &errOut, missingEnv)
		if code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, errOut.String())
		}
		var got fleettune.ElasticBurstPlan
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal burst-plan: %v", err)
		}
		wantNodes := []string{"leo-01", "leo-02", "leo-03", "n305"}
		if !got.WakeElastic || !slices.Equal(got.WokenNodes, wantNodes) || !slices.Equal(got.SleepAfterNodes, wantNodes) ||
			got.TotalFPS1080p != 1697.0 {
			t.Fatalf("unexpected burst plan: %+v", got)
		}

		out.Reset()
		errOut.Reset()
		code = runCLI([]string{"fleet", "burst-plan", "--minutes", "15"}, &out, &errOut, missingEnv)
		if code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, errOut.String())
		}
		var short fleettune.ElasticBurstPlan
		if err := json.Unmarshal(out.Bytes(), &short); err != nil {
			t.Fatalf("unmarshal short burst-plan: %v", err)
		}
		if short.WakeElastic || len(short.WokenNodes) != 0 || len(short.SleepAfterNodes) != 0 {
			t.Fatalf("short job must not wake elastic pool: %+v", short)
		}
	})

	// 4. hl fleet sleep-filter host1,host2
	t.Run("sleep_filter", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := runCLI([]string{"fleet", "sleep-filter", "leo-01,nucbox,flash,n305,m5"}, &out, &errOut, missingEnv)
		if code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, errOut.String())
		}
		var got fleetSleepFilterResponse
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal sleep-filter: %v", err)
		}
		if !slices.Equal(got.SleepAfterNodes, []string{"leo-01", "n305"}) {
			t.Fatalf("sleepAfterNodes = %v, want [leo-01 n305]", got.SleepAfterNodes)
		}
		if !slices.Contains(got.ProtectedOrSkipped, "nucbox") || !slices.Contains(got.ProtectedOrSkipped, "flash") {
			t.Fatalf("expected protected nodes recorded in skipped: %v", got.ProtectedOrSkipped)
		}
	})

	// 5. hl fleet tidal-eval ...
	t.Run("tidal_eval", func(t *testing.T) {
		var out, errOut bytes.Buffer
		code := runCLI([]string{
			"fleet", "tidal-eval",
			"--ac-power=true", "--idle-sec", "900", "--temp-c", "55.5", "--load1", "1.2", "--hdd-window=true",
		}, &out, &errOut, missingEnv)
		if code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, errOut.String())
		}
		var got fleetTidalEvalResponse
		if err := json.Unmarshal(out.Bytes(), &got); err != nil {
			t.Fatalf("unmarshal tidal-eval: %v", err)
		}
		if !got.Decision.Admit || got.Decision.Action != "run" ||
			!slices.Contains(got.Decision.AllowedTasks, "hdd_archive_sweep") {
			t.Fatalf("expected admitted tidal decision with hdd sweep: %+v", got)
		}

		// Thermal abort while running + NaN fail-closed safety.
		out.Reset()
		errOut.Reset()
		code = runCLI([]string{
			"fleet", "tidal-eval",
			"--ac-power=true", "--idle-sec", "900", "--temp-c", "72.0", "--running=true",
		}, &out, &errOut, missingEnv)
		if code != 0 {
			t.Fatalf("exit=%d stderr=%s", code, errOut.String())
		}
		var abort fleetTidalEvalResponse
		if err := json.Unmarshal(out.Bytes(), &abort); err != nil {
			t.Fatalf("unmarshal abort tidal-eval: %v", err)
		}
		if abort.Decision.Admit || abort.Decision.Action != "preempt" {
			t.Fatalf("expected thermal preempt at 72C: %+v", abort)
		}

		out.Reset()
		errOut.Reset()
		code = runCLI([]string{
			"fleet", "tidal-eval", "--ac-power=true", "--idle-sec", "900", "--temp-c", "NaN",
		}, &out, &errOut, missingEnv)
		if code != 0 {
			t.Fatalf("NaN tidal-eval should succeed fail-closed: exit=%d err=%s", code, errOut.String())
		}
		var nanRes fleetTidalEvalResponse
		if err := json.Unmarshal(out.Bytes(), &nanRes); err != nil {
			t.Fatalf("unmarshal NaN tidal-eval: %v", err)
		}
		if nanRes.Decision.Admit {
			t.Fatalf("NaN temp must never admit: %+v", nanRes)
		}
	})
}
