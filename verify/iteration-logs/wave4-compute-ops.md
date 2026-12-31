# Wave 4 Verification-First Iteration Log: Compute-Offload, ActionBus & Ops (`wf-compute-ops`)

- **Branch**: `vf-compute-ops`
- **Worktree**: `/private/tmp/homelab-vf-wt/vf-compute-ops`
- **Scope**:
  - `agent/compute_scheduler.go`, `agent/compute_scheduler_ops.go`, `agent/compute_scheduler_test.go`
  - `agent/internal/controlplane/actionbus.go`, `agent/internal/controlplane/actionbus_test.go`
  - `agent/internal/ops/audit_log.go`, `agent/internal/ops/tools_conntrack.go`, `agent/internal/ops/audit_conntrack_vf_test.go`
- **Formal Artifacts Added**:
  - `verify/compute_lease_v1.qnt` (real v1 bug witness — intentionally fails on all 4 safety/liveness invariants)
  - `verify/compute_lease_v2.qnt` (mechanical v2 model with >=2 concurrent workers `W1,W2` and >=2 spokes `S1,S2`)
  - `verify/ComputeLeaseV2.tla` + `verify/ComputeLeaseV2.cfg` (exhaustive TLC BFS, **NO `-deadlock`** flag)
  - `verify/verify_compute_slots.py` (Z3 SMT `--mode v1|v2` with honest verdict tiers)
  - `verify/test_props_compute_ops.py` (Hypothesis property fuzzing)

---

## 1. Real Production Bugs Proved via v1 Falsifiers (Before Code Fixes)

### Bug Group A — ComputeScheduler (`agent/compute_scheduler.go`, `agent/compute_scheduler_ops.go`)

1. **Residual-Slot / Residual-RAM Backfill Starvation (`compute_scheduler.go:promoteQueueLocked`, `compute_scheduler_ops.go:Submit`)**
   - **Root Cause**: `promoteQueueLocked` iterated queued tasks in priority order; when a high-priority heavy waiter `H2` could not fit right now, the loop continued and blindly admitted lower-priority tasks `L` into remaining headroom without reserving residual headroom for `H2`. Once currently running predecessor `H1` exited, residual `L` kept `H2` blocked indefinitely while new `L_i` tasks continued backfilling.
   - **Raw Z3 v1 Counterexample (`verify_compute_slots.py --mode v1`, `residual_backfill_no_waiter_starvation`)**:
     ```
     SAT_COUNTEREXAMPLE:
     [pred_mem = 1/8, l_slots = 1, pred_slots = 0, w_slots = 1, bf_slots = 0,
      w_mem = 1/4, cap_mem = 1, l_mem = 1/8, cap_slots = 1, bf_mem = 3/4]
     ```
   - **Raw Quint v1 Trace (`compute_lease_v1.qnt`, `invNoResidualMemStarvation`, 17ms, seed `0xb8cff2d907f1ea4d`)**:
     - State 0: `h1Status="running" (6GB)`, `h2Status="queued" (8GB)`, `lightCount=0`, `MAX_MEM=10`
     - State 1: `exitH1` -> `h1Status="done"`
     - State 2: `admitLightBlindV1` -> `lightCount=1 (3GB)` -> `3 + 8 = 11 > 10` -> `❌ invNoResidualMemStarvation`
   - **Fix**: Added `taskRanksBefore`, `taskNodeFeasible`, and `nodeBackfillAllowsLocked` reserving residual `(slots, mem)` for every feasible higher-ranked queued waiter while preserving work-conserving backfill when `bf + cand + waiter <= cap`. Welded into `TestComputeSchedulerResidualBackfillNoStarvationAndInfeasibleNoDeadlock`.

2. **AutoClaim Priority Queue-Jumping (`compute_scheduler_ops.go:Submit`)**
   - **Root Cause**: `Submit(AutoClaim=true)` ran `reapExpiredLocked(now)` and immediately called `pickBestNodeForTask` without promoting higher-priority queued waiters first. A newly submitted low-priority `AutoClaim=true` task stole slots freed by expired leases right from under a waiting high-priority task.
   - **Raw Z3 v1 Counterexample (`autoclaim_no_priority_queue_jump`)**:
     ```
     SAT_COUNTEREXAMPLE:
     [l_slots = 1, l_prio = 1, w_slots = 1, w_prio = 2, rem_mem = 1/4,
      free_slots = 1, cap_mem = 1, w_mem = 1/4, cap_slots = 1, l_mem = 1/4]
     ```
   - **Fix**: Before `AutoClaim`, if any queued task ranks before the incoming task (`taskRanksBefore`), run `promoteQueueLocked(now, nodes)` first and enforce `nodeBackfillAllowsLocked` against any remaining higher-ranked queued waiters. Welded into `TestComputeSchedulerAutoClaimNoPriorityQueueJump`.

3. **Stale `ready` Reservation Claimed on Overheated / Offline / Degraded Node (`compute_scheduler_ops.go:Claim`)**
   - **Root Cause**: `Claim()` blindly granted a lease whenever `t.Status == "ready" && t.AssignedHost != ""` without re-checking whether `AssignedHost` was still online, not `"hot"`, within `MaxSlots`, and had sufficient `MemAvailGB`.
   - **Raw Z3 v1 Counterexample (`ready_claim_no_unhealthy_or_overcommit`)**:
     ```
     SAT_COUNTEREXAMPLE:
     [other_used_slots = 0, need_slots = 1, other_res_mem = 0, need_mem = 1/2,
      mem_avail = 0, max_slots = 0, node_hot = True, v1_ready_accepted = True]
     ```
   - **Raw Quint v1 Trace (`compute_lease_v1.qnt`, `invNoClaimOnUnhealthyNode`, 17ms, seed `0x26fd7e22bb9d7ce5`)**:
     - State 0 -> State 1 (`promoteR`: `rStatus="ready"`) -> State 2 (`nodeGoesHot`: `nodeHealthy=false`) -> State 3 (`claimRBlindV1("W1")`: `rStatus="claimed"`, `nodeHealthy=false`) -> `❌ invNoClaimOnUnhealthyNode`
   - **Fix**: Added `reapUnhealthyReadyLocked` in `promoteQueueLocked` AND explicit node/headroom eligibility re-check in `Claim()`. Welded into `TestComputeSchedulerReadyClaimRejectsHotOfflineNode`.

4. **IEEE-754 `NaN` / `Inf` `NeedMemGB` & `MemAvailGB` Guardrail Bypass & Accounting Poisoning (`compute_scheduler.go:normalizeWeightSpec, headroomMapLocked`)**
   - **Root Cause**: `math.NaN() <= 0` and `math.NaN() > 64` are both `false`; `hr.RemainingMemGB < NaN` is `false`; `max(0.0, avail - NaN)` evaluates to `NaN` in Go, poisoning all subsequent memory checks on the node and breaking `json.Marshal` persistence. Also tiny positive values like `0.01` rounded down to `0.0`.
   - **Raw v1 Regression Check (`nan_inf_mem_cannot_bypass_or_poison_accounting`)**:
     ```
     REGRESSION_FAILED: failed_cases=['NaN NeedMemGB on 4GB node', 'NaN MemAvailGB on 6GB task']
     ```
   - **Fix**: Added `sanitizeMemGB` guarding `NaN`/`Inf`/`<= 0`, clamped positive `normalizeWeightSpec` memory to `>= 0.1`. Welded into `TestComputeSchedulerNaNInfMemorySanitized`.

5. **Unclaimed Non-Cancel Completion Bypass, Stale Expired-Lease Silent `nil`, & Unchecked `AgentID` (`compute_scheduler_ops.go:Complete, Heartbeat`)**
   - **Root Cause**: `Complete` skipped lease verification when `t.LeaseID == ""` (allowing `queued`/`ready` tasks to be marked `"done"` without a lease), returned `nil` error when a worker with an expired lease called `Complete(status="done")` on an `"expired"` task, and `Heartbeat` ignored `in.AgentID` mismatches.
   - **Fix**: Enforced active lease ownership (`claimed`/`running` + matching `LeaseID`) for non-force non-cancel `Complete`, rejected terminal status conflicts (while keeping idempotent same-status same-lease retries safe), and checked `in.AgentID` against `t.ClaimedBy` in `Heartbeat`. Welded into `TestComputeSchedulerCompleteAndHeartbeatOwnershipGuards`.

### Bug Group B — ActionBus (`agent/internal/controlplane/actionbus.go`)

6. **Unclaimed Queued Job Hijack via `Complete(jobID, "", ...)` Leaving Completed Job in `b.queue` (Double Execution!)**
   - **Root Cause**: `Dispatch` placed unclaimed jobs (`claimedBy == ""`) in both `b.queue` and `b.inflight`. Calling `Complete(jobID, "", ...)` passed `job.claimedBy != strings.TrimSpace("")` (`"" != ""` is `false`), closed `job.doneCh`, removed from `b.inflight`, and left the completed job in `b.queue` for a real spoke to poll and execute afterward.
   - **Raw Quint v1 Trace (`compute_lease_v1.qnt`, `invBusNoPostCompleteQueue`, 18ms, seed `0x66cef1a2091d3d91`)**:
     - State 0: `jInQueue=true, jInflight=true, jClaimedBy="none", jDone=false`
     - State 1: `busCompleteUnclaimedV1` -> `jDone=true, jInQueue=true, jInflight=false` -> `❌ invBusNoPostCompleteQueue`
   - **Fix**: `Complete` rejects empty `spokeID` or `job.claimedBy == ""` with `ErrSpokeMismatch`. Welded into `TestActionBusRejectsUnclaimedCompleteAndEmptySpokePoll`.

7. **Dispatch Timeout vs `Complete` Outcome Split-Brain (`actionbus.go:Dispatch`)**
   - **Root Cause**: When `Complete` won `b.mu` and closed `job.doneCh` concurrently with `timer.C` firing, Go's `select` could choose `<-timer.C`, recording `"timeout"` / returning `ErrActionTimedOut` even though `Complete` returned `nil` to the spoke.
   - **Raw Quint v1 Trace (`compute_lease_v1.qnt`, `invBusOutcomeAgreement`, 18ms, seed `0xc292f5cfee319f3d`)**:
     - State 0 -> State 1 (`busPollClaim("S1")`) -> State 2 (`busCompleteClaimed("S1")`: `jDone=true, jSpokeAck="ok"`) -> State 4 (`busDispatchTimeoutRaceV1`: `jOutcome="timeout", jSpokeAck="ok"`) -> `❌ invBusOutcomeAgreement`
   - **Fix**: `cancelJob` returns `bool` (`existedInInflight`); when `!b.cancelJob(job.ID)` in `case <-timer.C:`, `Dispatch` awaits `<-job.doneCh` and returns the completed result. Welded into `TestActionBusPurgesExpiredQueueAndAtomicCancelAgreement`.

8. **Empty/Padded `spokeID`, Unnormalized `caps` in `PollWithPriority`, Non-Deterministic Case-Sensitive `b.spokes`, and Expired-Queue `ErrQueueFull` Leak**
   - **Root Cause**: `PollWithPriority` accepted empty `spokeID` (claiming jobs with `claimedBy=""`), passed untrimmed `spokeID` and un-lowercased `caps` to `claimNextLocked` (causing missed jobs or permanent `ErrSpokeMismatch` deadlock in `Complete`), keyed `b.spokes` case-sensitively while `isSpokeOnlineLocked` iterated the map non-deterministically with `EqualFold`, and `Dispatch` checked `len(b.queue) >= maxQueuedJobs` without purging expired entries first.
   - **Fix**: Normalized `spokeID`/`caps` in `PollWithPriority` (returning `nil` on empty ID), keyed `b.spokes` by `strings.ToLower(id)`, made `isSpokeOnlineLocked` O(1) deterministic, and added `purgeExpiredQueueLocked` before `ErrQueueFull`. Welded into `TestActionBusRejectsUnclaimedCompleteAndEmptySpokePoll` and `TestActionBusPurgesExpiredQueueAndAtomicCancelAgreement`.

### Bug Group C — `agent/internal/ops/`

9. **Unbounded Loop / `int64` Underflow Risk in `AuditLog.Query()` (`agent/internal/ops/audit_log.go`)**
   - **Root Cause**: `for day := q.Until; AuditDay(day) >= first; day -= 86400_000` performed ~20,800 `os.Open` syscalls when `q.Since == 0` and risked `int64` underflow infinite looping for negative/extreme `q.Since` (e.g. `math.MinInt64`).
   - **Fix**: Short-circuit `q.Until < q.Since` and replaced the decrement loop with `diskDaysInWindow(sinceMs, untilMs)` scanning only actual `audit-YYYY-MM-DD.jsonl` files present on disk whose CST day overlaps `[sinceMs, untilMs]`. Welded into `TestAuditLogQueryBoundedOnExtremeRangeAndInvertedWindow`.

10. **Concurrent Data Race in `ConntrackSnapshot.SelectRows()` (`agent/internal/ops/tools_conntrack.go`)**
    - **Root Cause**: `ScanConntrack` publishes shared `*ConntrackSnapshot` pointers via `atomic.Pointer`, while `SelectRows` mutated `s.filter`/`s.matches` without synchronization.
    - **Fix**: Added `mu sync.Mutex` on `ConntrackSnapshot` guarding `filter`/`matches` cache access. Welded into `TestConntrackSnapshotSelectRowsConcurrentRaceFree` (verified under `go test -race`).

---

## 2. Secondary CEGIS Catches (Caught Inside v2 Design Before Shipping!)

1. **CEGIS Catch #1 — Multi-Wave Predecessor vs Backfill Classification (`Quint v2` in 34ms, seed `0xefb05f445f059e1d`)**:
   - Our first draft of `compute_lease_v2.qnt` tracked all light tasks in a single `lightCount` counter and allowed `restartH2` to queue a new `H2` wave while light tasks admitted *between* waves (when `H2` was `"expired"`, not `"queued"`) were still running.
   - Quint immediately caught a 9-step counterexample (`State 7` H2 expires -> `State 8` lightCount=2 admitted legitimately with no waiter -> `State 9` H2 re-queues -> `invNoResidualMemStarvation` tripped because pre-arrival light tasks were misclassified as post-arrival backfillers!).
   - **Resolution**: Split `preLightCount` (finite tasks already running before `H2` arrived) from `bfLightCount` / `rBackfill` (tasks admitted while `H2` is waiting). In Go (`compute_scheduler_ops.go`), this directly confirmed why `nodeBackfillAllowsLocked` counts active tasks ranked strictly *after* `w` (`taskRanksBefore(w, a)`), ensuring pre-existing peers drain in finite time while blocking unbounded new lower-priority backfill.

2. **CEGIS Catch #2 — Infeasible High-Priority Waiter Deadlock (`Z3 Property 4`)**:
   - Naive priority reservation (blocking lower-priority tasks whenever ANY higher-priority task is queued) would permanently deadlock an empty node if a high-priority task requested `NeedSlots=8` or `NeedMemGB=64` on a 4-slot / 12 GB node!
   - Encoded `infeasible_waiter_no_queue_deadlock` in Z3 (`SAT_COUNTEREXAMPLE` on naive reservation, `PROVED_UNSAT` with `taskNodeFeasible` guard) and welded it into `TestComputeSchedulerResidualBackfillNoStarvationAndInfeasibleNoDeadlock`.

---

## 3. Honest Verdict Tiers Summary

| Artifact / Check | Scope | Verdict Tier | Result |
|---|---|---|---|
| `verify/verify_compute_slots.py --mode v1` | 4 Z3 properties + 1 IEEE-754 check | `SAT_COUNTEREXAMPLE` (×4) + `REGRESSION_FAILED` (×1) | All 5 v1 bugs witnessed |
| `verify/verify_compute_slots.py --mode v2` | 4 Z3 properties over `Z`/`R` | **`PROVED_UNSAT`** (×4) | Exit 0 |
| `verify/verify_compute_slots.py --mode v2` | IEEE-754 NaN/+Inf check | **`REGRESSION_CHECKED`** (×1) | Exit 0 |
| `verify/compute_lease_v1.qnt` | 4 invariants (`invNoResidualMemStarvation`, `invNoClaimOnUnhealthyNode`, `invBusNoPostCompleteQueue`, `invBusOutcomeAgreement`) | Bug witness (`expect_fail`) | All 4 invariants violated in 16–18ms |
| `verify/compute_lease_v2.qnt` | `invAll` (7 mechanical invariants, 2 workers + 2 spokes, 1000 samples × 40 steps) | **`FUZZED_ZERO_VIOLATIONS`** | 0 violations in 83ms |
| `verify/ComputeLeaseV2.tla` | Exhaustive TLC BFS (**deadlock checking ENABLED**, NO `-deadlock`) | **`MODEL_CHECKED_EXHAUSTIVE`** | 421,113 states generated, 53,220 distinct states, depth 28, 0 errors, 0 deadlocks |
| `verify/test_props_compute_ops.py` | 4 Hypothesis property suites (1,400+ generated cases) | **`FUZZED_ZERO_VIOLATIONS`** | 4 passed |
| Native Go tests (`-race`) + `TestArch` | `./internal/ops`, `./internal/controlplane`, `TestComputeScheduler*`, `TestArch*` | Native TDD regression & architecture guards | PASS |

---

## 4. Explicit Assumptions & Unverified Boundaries

### Explicit Assumptions
- **Scheduler lease IDs**: `ComputeLeaseV2.tla` models unique random lease IDs (`newSchedulerID("lse")`, 48-bit CSPRNG hex) via a finite 3-value fresh-token allocator `FreshLease(w1Lease, w2Lease) \in {1,2,3}` (exact abstraction for 2 workers assuming zero 48-bit collision).
- **Single-node contention projection**: `ComputeLeaseV2` models one node (`MAX_SLOTS=4, MAX_MEM=12`) with fixed task footprints `(H1: 2/6, H2: 2/8, L: 1/2, R: 1/2)`; general integer/real capacities `(max_slots \in [1..4], cap_mem \in [1..64])` are proved universally by Z3 in `verify_compute_slots.py`.
- **Finite task duration**: Predecessor tasks (`H1`, pre-arrival `preLightCount`) are assumed to terminate or expire within bounded `TTLSec <= 3600s`.
- **Single-process mutex serialization**: `ComputeScheduler.mu` and `ActionBus.mu` serialize all in-memory state transitions within one agent process.

### Unverified Boundaries (Backed by Other Layers)
- **Cross-language model-to-code equivalence**: Z3/Quint/TLA+ models and Hypothesis tests are written in Python/Quint/TLA+, not directly executing Go binaries; drift is mitigated by welding every single counterexample into native `go test -race` suites.
- **Multi-node ranking heuristics & live telemetry**: Node `IdleScore`, battery/HDD penalties, and live OS memory reporting (`collectComputeNodesRaw`) are empirical/system-level behaviors outside formal invariants.
- **Wall-clock monotonic drift & disk I/O**: `time.Now()` jumps, disk-full failures in `atomicWriteFile`, and multi-process concurrent access to `compute-scheduler.json` are outside this single-process protocol proof.
- **Network transport & HTTP middleware**: HTTP JSON parsing, TLS/Tailscale transport, and spoke process crashes mid-action are covered by integration/ops layers rather than `ComputeLeaseV2.tla`.

---

## 5. Concrete Feedback & Friction Notes on `verification-first` v1.2.0 / v1.3.0 (for Skill-Iteration Agent)

1. **Cross-Language Subprocess Oracle Guidance Needed**:
   - Rule 4 (Prevent Spec-to-Code Drift) rightly notes that Python/TS/Rust Hypothesis tests must import live production code while Go/C++ models must weld counterexamples into native tests. In practice, writing a tiny Go test-harness binary (or JSON stdin/stdout oracle) vs native Go regression tests is a recurring trade-off: the skill could include a concise pattern for when a Go `testing.F` native fuzzer (`go test -fuzz`) should complement Python Hypothesis so Go production code itself gets randomized fuzzing without Python-mirror drift.
2. **File/Package Location Mismatch Between Briefs and Root Go Packages**:
   - Homelab OS keeps some core stateful subsystems (`compute_scheduler.go`, `routes_power_mode.go`) in root `package main` rather than `agent/internal/`. When coordinating multi-agent verification waves, checking actual symbol locations before assigning path ownership avoids mid-wave ownership clarification roundtrips.
3. **TLC State-Space Finite-Token Abstraction Pattern (`FreshLease`)**:
   - Modeling monotonic IDs/leases (`nextLease' = nextLease + 1`) in TLC with **deadlock checking enabled** (no `-deadlock`) immediately causes infinite state spaces unless you either bound cycles (causing artificial deadlocks) or abstract fresh IDs over `1..(N_actors + 1)` via `FreshLease(w1, w2)`. Adding this exact `N_actors + 1` fresh-token abstraction pattern to `references/patterns.md` would save future engineers significant TLC tuning time and prevent people from reaching for `-deadlock`!
4. **Multi-Wave Restart Catch in Residual-Resource Liveness Specs**:
   - Rule 3 ("Model Multi-Actor Races & Residual-Load Liveness") is hugely valuable — in our wave, Quint caught a real modeling subtlety on `restartH2` (distinguishing finite pre-arrival predecessors from post-arrival backfillers across waves). Documenting the `preCount` vs `backfillCount` split in `references/patterns.md` would sharpen future work-conserving scheduler proofs.
5. **Version Label Consistency**:
   - The skill file header says `version: 1.3.0` while section heading says `(v1.2.0)` and wave prompts refer to `v1.2.0`. Keeping section headings aligned with frontmatter `version` avoids minor audit confusion.
