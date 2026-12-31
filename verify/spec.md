# Homelab OS — Verification-First Specification (`verify/spec.md`)

> Follows `verification-first` v1.2.0: define the feasible solution space first, run machine falsification (Z3, Hypothesis, Quint, TLA+ TLC), weld counterexamples into native tests, and record explicit assumptions and unverified boundaries.

## 1. Hard Invariants (Non-Negotiable)

| Domain | Invariant | Verdict Tier | Falsifier / Proof |
|---|---|---|---|
| **Model Scheduler** (`models_scheduler.go`) | Non-L0 routes MUST skip a node whenever `usedPct >= maxMemoryUsedPct` OR `swapUsed >= maxSwapGb` OR `freeGb < estVram` (never `&&` bypass). | `PROVED_UNSAT` | `verify_models_scheduler.py` (Z3) + `models_telemetry_test.go` |
| **Model Scheduler** (`models_scheduler.go`) | `maxVramPct` guardrail MUST be enforced on projected `activeVram + estVram`. | `PROVED_UNSAT` | `verify_models_scheduler.py` (Z3) + `models_telemetry_test.go` |
| **Model Scheduler** (`models_scheduler.go`) | Requests with `estVram > maxTotalVramGb` MUST be skipped (never livelocked in `local_queued`). | `PROVED_UNSAT` | `verify_models_scheduler.py` (Z3) + `models_telemetry_test.go` |
| **Dual-Cooling Governor** (`~/bin/homelab-cooler`) | `dewDelta >= 7°C` MUST force bottom cooler to `"const"` (0% active TEC), even from `"conservative"`. | `MODEL_CHECKED_EXHAUSTIVE` + `FUZZED_ZERO_VIOLATIONS` | `CoolingGovernorV2.tla` (TLC 10,321 states) + `test_cooler_v2.py` (direct import) |
| **Dual-Cooling Governor** (`~/bin/homelab-cooler`) | Emergency overheat `peakTemp >= 86°C` MUST force internal SMC fans to `"max"`, preempting `manualHold` and `autoEnabled=false`. | `MODEL_CHECKED_EXHAUSTIVE` + `FUZZED_ZERO_VIOLATIONS` | `CoolingGovernorV2.tla` + `test_cooler_v2.py` |
| **Dual-Cooling Governor** (`~/bin/homelab-cooler`) | Auto/dew/emergency-escalated `"max"` fan MUST step down once `peakTemp <= 74°C` (even if `manualHold`/`disabled` is active). | `MODEL_CHECKED_EXHAUSTIVE` + `FUZZED_ZERO_VIOLATIONS` | `CoolingGovernorV2.tla` + `test_cooler_v2.py` |
| **GPU Lease Arbiter** (`sa-gpu-lease` / `gpu-arbiter.mjs`) | Mutual exclusion (`|csHolders| <= 1`) under **2 concurrent stale-lock breakers (B & C)** via atomic `.arbiter.break.lock` + inode re-check. | `MODEL_CHECKED_EXHAUSTIVE` | `GpuArbiterV2.tla` (TLC, deadlock check enabled) + `gpu_arbiter_v2.qnt` |
| **GPU Lease Arbiter** (`sa-gpu-lease` / `gpu-arbiter.mjs`) | Residual-VRAM reservation: repeated low-priority light arrivals MUST NEVER push residual light VRAM past `maxTotalVramGb - waitingHeavyVram`, guaranteeing high-priority heavy waiter H2 runs immediately when H1 exits. | `MODEL_CHECKED_EXHAUSTIVE` + `REGRESSION_CHECKED` | `GpuArbiterV2.tla` + `gpu_arbiter_v2.qnt` + `v205-gpu-arbiter.test.mjs` |
| **SafeOps / Guardian / Autopilot** | Failed `Store.Apply` leaves NO orphaned `pending.json` (subsequent `Apply` succeeds); probe-failure `Recover` enforces backoff; 1-host `Autopilot` unfreezes after WAN recovery. | `FUZZED_ZERO_VIOLATIONS` + `REGRESSION_CHECKED` | `safeops_guardian_v2.qnt` (mechanical model) + `journal_test.go`, `guardian_test.go`, `autopilot_coverage_test.go` |
| **Auth Rate Limiter** (`auth/session.go`) | `len(rateBuckets) <= 1024` under arbitrary distinct-IP login floods while preserving active lockouts. | `FUZZED_ZERO_VIOLATIONS` + `REGRESSION_CHECKED` | `test_props_guardrails.py` + `auth_test.go` |
| **Control-Plane Validators** (`validate.go`, `models_actions.go`) | Block path traversal/flag prefixes in model names, OpenSSH/control-plane process kill bypasses, control-plane `stop`, and shell metacharacters in `leaseCommand`. | `FUZZED_ZERO_VIOLATIONS` + `REGRESSION_CHECKED` | `test_props_guardrails.py` + `verify_safeops_guard.py` + `validate_test.go` |

## 2. Bounded Invariants

- Floating-point rounding tolerance in memory percentage and VRAM headroom checks: `<= 1e-6` GB; IEEE-754 `NaN` / `±Inf` / negative inputs normalize safely before comparison (`test_props_guardrails.py` + `models_telemetry_test.go`).
- Dual-cooling hysteresis bands: `maxReleaseTemp = max(boostTempC, maxTempC - 4.0)` prevents rapid `max <-> boost` oscillation; `cooldownHoldSec >= 30s` prevents `boost <-> auto` chatter.

## 3. Explicit Assumptions

- Telemetry readings (`mem_used`, `mem_total`, `dewDeltaC`, `peakTempC`) come from trusted local kernel/SMC/TempMonitor interfaces on the host.
- `withDirLock` assumes a single-host POSIX filesystem with monotonic inode reuse semantics across immediate unlink+create and that a process does not stall > `LOCK_STALE_MS` (5s) *mid-write* inside the critical section.
- `IsCriticalProcessName` assumes `ps -o comm=` / `Stop-Process` names follow standard Unix/macOS/Windows conventions without arbitrary binary renaming by an already-root attacker.

## 4. Unverified Boundaries (and Backing Defense Layers)

- **Model-to-code equivalence for Go/JS specs**: Z3/Quint/TLC models of Go (`models_scheduler.go`, `journal.go`, `guardian.go`, `cycle.go`) and JS (`gpu-arbiter.mjs`) are cross-language models; every counterexample is welded into native `go test` / `node --test` suites (while `~/bin/homelab-cooler` is directly imported and fuzzed in Python via `test_cooler_v2.py`).
- **Physical GUI / BLE actuation**: TLC proves `homelab-cooler` decision safety, not macOS Accessibility permissions or Bluetooth radio packet delivery (backed by independent root-daemon SMC internal fan control over Unix socket).
- **Concurrent multi-HTTP `/api/v2/models/route` race**: Single-request scheduler guardrails are proved; millisecond-level concurrent client execution is serialized downstream by `sa-gpu-lease` atomic filesystem locks.
- **Empirical model quality / latency**: Not proved formally; evaluated via live telemetry and real workload benchmarks.
