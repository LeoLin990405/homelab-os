package fleettune

import (
	"fmt"
	"math"
)

const (
	// MaxStartTempC is the Wave-7 admission thermal ceiling (start requires temp_c < 68.0).
	MaxStartTempC = 68.0
	// AbortTempC is the Wave-7 running preemption thermal ceiling (running aborts at temp_c >= 72.0).
	AbortTempC = 72.0
	// MaxStartLoad1 is the Wave-7 admission 1-minute load ceiling (start requires load1 < 4.0).
	MaxStartLoad1 = 4.0
	// MinIdleSec is the Wave-7 minimum user idle time in seconds (requires idle_sec >= 600.0).
	MinIdleSec = 600.0
)

// HostVitals captures host power, user idle, thermal, load, and HDD window state
// evaluated by the Wave-7 Tidal nightly scheduler gate.
type HostVitals struct {
	ACPower              bool    `json:"ac_power"`
	IdleSec              float64 `json:"idle_sec"`
	TempC                float64 `json:"temp_c"`
	Load1                float64 `json:"load1"`
	HDDMaintenanceWindow bool    `json:"hdd_maintenance_window"`
}

// TidalDecision is the formally verified admission/preemption verdict from EvaluateTidalGate.
type TidalDecision struct {
	Admit        bool     `json:"admit"`
	Action       string   `json:"action"` // "run" | "defer" | "preempt"
	Reason       string   `json:"reason"`
	AllowedTasks []string `json:"allowed_tasks"`
}

// TidalPolicy exposes the canonical Wave-7 thresholds for CLI and audit JSON output.
type TidalPolicy struct {
	MaxStartTempC float64 `json:"maxStartTempC"`
	AbortTempC    float64 `json:"abortTempC"`
	MaxStartLoad1 float64 `json:"maxStartLoad1"`
	MinIdleSec    float64 `json:"minIdleSec"`
}

// DefaultTidalPolicy returns the canonical Wave-7 Tidal policy thresholds.
func DefaultTidalPolicy() TidalPolicy {
	return TidalPolicy{
		MaxStartTempC: MaxStartTempC,
		AbortTempC:    AbortTempC,
		MaxStartLoad1: MaxStartLoad1,
		MinIdleSec:    MinIdleSec,
	}
}

// SanitizeVitals normalizes non-finite float fields to fail-closed values matching
// EvaluateTidalGate (non-finite idle->0.0, temp->999.0, load->999.0) so JSON encoding
// is always safe.
func SanitizeVitals(v HostVitals) HostVitals {
	idle := 0.0
	if isFinite(v.IdleSec) {
		idle = v.IdleSec
	}
	temp := 999.0
	if isFinite(v.TempC) {
		temp = v.TempC
	}
	load := 999.0
	if isFinite(v.Load1) {
		load = v.Load1
	}
	return HostVitals{
		ACPower:              v.ACPower,
		IdleSec:              idle,
		TempC:                temp,
		Load1:                load,
		HDDMaintenanceWindow: v.HDDMaintenanceWindow,
	}
}

// EvaluateTidalGate enforces the Wave-7 Z3 & TLA+ TLC TidalSchedulerV2 invariants:
//   - T1 (Battery Safety):  !ACPower                        ==> Admit=false, Action!="run"
//   - T2 (User Priority):   IdleSec < 600 (or non-finite)   ==> Admit=false (preempt if running)
//   - T3 (Thermal Ceiling): TempC >= 68 (start) / >= 72 (running) / non-finite ==> Admit=false
//   - T4 (Load Ceiling):    Load1 >= 4.0 (start) / non-finite ==> Admit=false
//   - T5 (HDD Eco Guard):   !HDDMaintenanceWindow           ==> "hdd_archive_sweep" never allowed
func EvaluateTidalGate(v HostVitals, currentlyRunning bool) TidalDecision {
	sv := SanitizeVitals(v)
	idle := sv.IdleSec
	temp := sv.TempC
	load := sv.Load1

	denyAction := "defer"
	if currentlyRunning {
		denyAction = "preempt"
	}

	if !sv.ACPower {
		return TidalDecision{
			Admit:        false,
			Action:       denyAction,
			Reason:       "on_battery_power",
			AllowedTasks: []string{},
		}
	}
	if idle < MinIdleSec {
		return TidalDecision{
			Admit:        false,
			Action:       denyAction,
			Reason:       fmt.Sprintf("user_active_idle_%ds", safeTruncInt(idle)),
			AllowedTasks: []string{},
		}
	}
	if currentlyRunning {
		if temp >= AbortTempC {
			return TidalDecision{
				Admit:        false,
				Action:       "preempt",
				Reason:       fmt.Sprintf("thermal_abort_%.1fC", temp),
				AllowedTasks: []string{},
			}
		}
	} else {
		if temp >= MaxStartTempC {
			return TidalDecision{
				Admit:        false,
				Action:       "defer",
				Reason:       fmt.Sprintf("thermal_above_%.0fC", MaxStartTempC),
				AllowedTasks: []string{},
			}
		}
		if load >= MaxStartLoad1 {
			return TidalDecision{
				Admit:        false,
				Action:       "defer",
				Reason:       fmt.Sprintf("load_above_%.1f", MaxStartLoad1),
				AllowedTasks: []string{},
			}
		}
	}

	tasks := []string{"flash_qsv_inbox_index", "fleet_compliance_snapshot", "temp_cache_prune"}
	if sv.HDDMaintenanceWindow {
		tasks = append(tasks, "hdd_archive_sweep")
	}
	return TidalDecision{
		Admit:        true,
		Action:       "run",
		Reason:       "idle_ac_cool_admitted",
		AllowedTasks: tasks,
	}
}

func safeTruncInt(v float64) int64 {
	const limit = 1e12
	if v > limit {
		return int64(limit)
	}
	if v < -limit {
		return -int64(limit)
	}
	return int64(math.Trunc(v))
}
