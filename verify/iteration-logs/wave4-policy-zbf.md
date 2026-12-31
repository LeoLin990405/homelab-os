# Wave 4 Formal Verification Iteration Log — Policy & ZBF (`wf-policy-zbf`)

**Worktree / Branch**: `/private/tmp/homelab-vf-wt/vf-policy-zbf` (`vf-policy-zbf`)
**Scope**: `agent/internal/policy/` (`device_kernel.go`, `device_plan.go`, `device_rescue.go`, `zbf_apply.go`, `ctl_nft.go`, `ctl_state.go`, `ctl_state_journal.go`, `ctl_state_ops.go`, `policy_vf_test.go`)
**Methodology**: SDD + Verification-First v1.2.0/v1.3.0 + TDD + CEGIS

---

## 1. Real Production Bugs Found & Exact v1 Counterexamples

Every bug below was reproduced first by an executable v1 falsifier (Z3 SMT / Quint / regression corpus) before editing production Go code, then fixed minimally and welded into native Go tests (`agent/internal/policy/policy_vf_test.go`).

### Bug 1 — Two-Subsystem Partial-Failure Ghost Enforcement (`device_kernel.go:ApplyDevicePlan`, `device_rescue.go:ApplyPlanFor`)
- **Defect**: `ApplyDevicePlan` enforces two independent kernel subsystems: Uplink (`nftables` `homelab_devices`) and Download (`tc` `6a10:` HTB). On partial failure (e.g., Uplink succeeds, Download fails) or write-then-readback failure (`nft -f -` succeeds, `CheckUplink` fails), v1 returned `(prev, err)` and `ApplyPlanFor` only updated `*applied` when `err == nil`. A subsequent revert to `p2 == prev` (empty) with `force=false` saw `maps.Equal(p2.Up, prev.Up) == true` and skipped Uplink entirely, returning `err == nil` while the kernel stayed throttled forever.
- **Raw Quint v1 Counterexample** (`quint run --invariant=invNoGhostEnforcement verify/policy_zbf_v1.qnt`, seed `0x4ddcc671cc45a7fc`, 21ms):
  ```text
  [State 0] appliedUp: 0, kernelUp: 0, lastApplyOK: true
  [State 1] desiredUp: 1, appliedUp: 0, kernelUp: 1, lastApplyOK: false  (Uplink applied, Download/check failed)
  [State 3] desiredUp: 0, appliedUp: 0, kernelUp: 1, lastApplyOK: true   (Reverted to 0 -> skipped Uplink, ghost cap!)
  [violation] Found an issue (21ms at 5333 traces/second). ❌ invNoGhostEnforcement
  ```
- **Fix**: Added unexported `upDirty`, `downDirty` fields on `DevicePlan`; `ApplyDevicePlan` commits per-subsystem confirmed state and sets dirty bits on failure; `ApplyPlanFor` always updates `*applied = next` when `cmd != nil`.

### Bug 2 — HTB Queue Self-Orphaning on Unconfirmed Delete (`device_kernel.go:Download`)
- **Defect**: When deleting an owned `6a10:` HTB root (`own == true`), v1 called `ForgetDeviceQueue(installedRouter)` (removing `/var/run/homelab-device-htb.owner`) **before** running `tc qdisc show dev br-lan` to verify deletion. If verification failed or `6a10:` persisted, the agent deleted its own ownership stamp and permanently disowned its own root qdisc until reboot (`br-lan 已有其他队列，保留原设置`).
- **Raw Quint v1 Counterexample** (`quint run --invariant=invNoOrphanedHTBQueue verify/policy_zbf_v1.qnt`, seed `0xfc6bd3dfc00641e`, 16ms):
  ```text
  [State 0] htbKernelId: 1, htbStampId: 1, htbDeleteUnconfirmed: false
  [State 1] htbKernelId: 1, htbStampId: 0, htbDeleteUnconfirmed: true
  [violation] Found an issue (16ms at 1313 traces/second). ❌ invNoOrphanedHTBQueue
  ```
- **Fix**: Verify `tc qdisc show dev br-lan` confirms `qdisc htb <handle> ` is absent **before** calling `ForgetDeviceQueue(installedRouter)` (protecting both clear and replace paths).

### Bug 3 — ZBF Reconciler Sticky `lastKey` Permanent Un-Isolation (`zbf_apply.go:ReconcileZBF`)
- **Defect**: `ReconcileZBF` unconditionally set `*lastKey = strings.Join(iotMACs, ",")` even when `applyFn` returned `applied == false` (transient `nft -f -` error or partial `inet`/`bridge` failure). `RunReconciler` compares `iotKey != *lastKey`, so it never retried until IoT membership changed again.
- **Raw Quint v1 Counterexample** (`quint run --invariant=invZbfRetryOnFailure verify/policy_zbf_v1.qnt`, seed `0x17a53d784d63856e`, 18ms):
  ```text
  [State 0] zbfIoTKey: 1, zbfKernelKey: 0, zbfLastKey: 0
  [State 1] zbfIoTKey: 1, zbfKernelKey: 0, zbfLastKey: 1
  [violation] Found an issue (18ms at 1667 traces/second). ❌ invZbfRetryOnFailure
  ```
- **Fix**: Advance `*lastKey = strings.Join(iotMACs, ",")` only when `applied || len(iotMACs) == 0`; otherwise reset `*lastKey = ""` so `RunReconciler` retries on the next 30s tick.

### Bug 4 — Multi-Actor ControlPlane `finishWrite` Dropped Rescue Clear & `beginApply` Stale Pending Journal (`ctl_state_journal.go`, `ctl_state_ops.go`)
- **Defect 4a**: `finishWrite(epoch)` used a single `if latest := c.clears.Load(); latest != epoch` check before `c.gate.Release()`. When a writer held `gate` (epoch 0), `Clear #1` bumped epoch to 1 and delegated save, then `Clear #2` bumped epoch to 2 while `finishWrite` was saving Clear #1: `noteSaved(1, nil)` saw `1 != 2`, did nothing, and `finishWrite` immediately released `gate` leaving disk stale (`epoch 1`) and `c.unsaved = UnsavedLift` permanently.
- **Defect 4b**: In `transact()`, when `adds == true`, `c.save(next)` overwrote `ctl.json` with a `PhasePending` entry (potentially dropping an existing confirmed limit for the same MAC via `dropMAC`). If `beginApply(ctx, epoch)` then timed out with `epoch == c.clears.Load()`, `transact` returned `ErrBusy` without restoring `prev` to disk, causing reboot to discard the confirmed limit.
- **Raw Quint v1 Counterexample** (`quint run --invariant=invNoDroppedRescueClear verify/policy_zbf_v1.qnt`, seed `0xf64bee48a095ab76`, 19ms):
  ```text
  [State 1] writerState: "holding_gate", writerObservedEpoch: 0, clearEpoch: 0, diskEpoch: 0
  [State 4] writerState: "holding_gate", clearEpoch: 1, diskEpoch: 0, unsaved: true   (Clear #1)
  [State 5] writerState: "saving_deferred", writerSnapshotEpoch: 1, clearEpoch: 1
  [State 6] writerState: "saving_deferred", writerSnapshotEpoch: 1, clearEpoch: 2     (Clear #2 during save)
  [State 7] writerState: "idle", clearEpoch: 2, diskEpoch: 1, unsaved: true           (Gate released with Clear #2 dropped!)
  [violation] Found an issue (19ms at 8632 traces/second). ❌ invNoDroppedRescueClear
  ```
- **Fix**: Loop in `finishWrite` under `c.Mu` (`for latest := c.clears.Load(); latest != epoch; latest = c.clears.Load()`) before `c.gate.Release()`; restore `prev` via `c.noteSaved(epoch, c.save(prev))` when `adds && epoch == c.clears.Load()` on `beginApply` failure.

### Bug 5 — Integer Bounds, Signed `int64` Overflow & Non-Whole-Hour Timezone Curfew Overshoot (`ctl_state_ops.go`, `ctl_state.go`, `device_kernel.go`, `device_plan.go`)
- **Raw Z3 v1 Counterexamples** (`verify/verify_policy_bounds.py --mode v1`):
  1. `emergency_for_seconds_bounds_and_no_int64_overflow`: `SAT_COUNTEREXAMPLE [now = 0, seconds = 18014398509481984]` — `EmergencyFor` lacked `1 <= seconds <= 86400` validation, accepting `<= 0` (silently revoking active exemptions while returning `nil`) and huge values that overflow `now + seconds*1e9` in `int64`.
  2. `left_ceil_div_no_int64_overflow`: `SAT_COUNTEREXAMPLE [now = -9223372036854775808, deadline = 9223372034854775809]` — `Left(deadline, now)` signed subtraction `deadline - now` wrapped negative for extreme `int64` pairs. Fixed using unsigned difference `diff := uint64(deadline) - uint64(now)`.
  3. `device_nft_rate_burst_bounds_no_overflow`: `SAT_COUNTEREXAMPLE [mbps = -9223224462902186132]` — `DeviceNFT` and `DeviceTCBatch` emitted `rate 0`, negative rates, or `int64`-overflowed byte rates when called with out-of-range `Mbps`. Fixed by enforcing `1 <= mbps <= 2500` and valid MACs.
  4. `curfew_end_respects_local_hour_and_midnight`: `SAT_COUNTEREXAMPLE [tz_offset_sec = 1, utc_sec = 0]` (e.g., UTC+5:30 IST at 23:45 local = 18:15 UTC) — `now.Truncate(time.Hour).Add(time.Hour)` truncates UTC rather than local wall clock, pushing curfew expiry past local midnight to 00:30 next day. Fixed with `time.Date(now.Year(), now.Month(), now.Day(), now.Hour()+1, 0, 0, 0, now.Location())`.

### Bug 6 — nftables Rule Injection / Syntax Corruption & Missing-Newline Table Clear False Negative (`ctl_nft.go`, `zbf_apply.go`, `device_kernel.go`)
- **Raw Regression Corpus Counterexamples** (`verify/verify_policy_bounds.py --mode v1`):
  1. `ctl_nft_immune_masks_injection_free`: `BuildCtlScript` interpolated raw `Topology.ImmuneMasks` without `NormalizeMAC` validation (even though `IsImmune` validated them), allowing `ff:ff:ff:ff:ff:00 == 00:00:00:00:00:00 return\n\t\taccept #` to inject `accept` into `chain restricted` and `chain mgmt`, plus unvalidated `LAN`/`Escape` and out-of-range `MgmtPorts`.
  2. `zbf_nft_site_config_injection_free`: `BuildZBFInetNFT` and `BuildZBFBridgeNFT` interpolated raw `site.GatewayIP`, `site.LANSubnet`, and `iotMACs` without IPv4 / IPv4-CIDR / MAC validation (injecting arbitrary nftables statements or invalid IPv6 syntax into `ip daddr`).
  3. `uplink_table_listed_without_trailing_newline`: `DeviceCommand.Uplink` checked `strings.Contains(tables, "table inet homelab_devices\n")`, missing `"table inet homelab_devices"` when `nft list tables` output had no trailing newline or had trailing spaces.

---

## 2. Secondary CEGIS Catches During Iteration

1. **CEGIS Catch #1 — HTB Replace Path Self-Orphaning (`device_kernel.go`)**:
   Our initial fix sketch moved `ForgetDeviceQueue` below `if len(down) == 0`, which still left the `len(down) > 0` replace path vulnerable (calling `ForgetDeviceQueue` + `ReserveDeviceQueue` with a new random ID before confirming the old `6a10:` was actually deleted). Modeling `DownloadInstall` + `DownloadClear` exposed this, leading to the cleaner fix: confirm `tc qdisc show` immediately after `tc qdisc del` inside `if own`, BEFORE `ForgetDeviceQueue`.
2. **CEGIS Catch #2 — Synthetic Boolean Trap in Quint v2 (`policy_zbf_v2.qnt`, seed `0x5195fcffd3c35d22`)**:
   Our first `policy_zbf_v2.qnt` tracked ZBF sync via a synthetic boolean `zbfKernelSynced`. Quint immediately falsified `invZbfRetryOnFailure` in 5 steps (`zbfIoTKey: 1 -> 0 -> 2 -> 1` before reconciliation) because the kernel STILL held set `1` when `zbfIoTKey` returned to `1`! Replacing the synthetic boolean with the mechanical state variable `zbfKernelKey` eliminated the false abstraction and strengthened anti-tautology compliance.
3. **CEGIS Catch #3 — Z3 64-bit `BitVec` `UDiv` Bit-Blasting Hang (`verify_policy_bounds.py`)**:
   Encoding `Left()` and `EmergencyFor()` with `BitVec(64)` `UDiv` + 128-bit multiplication solved `SAT` in milliseconds on v1, but hung >12 minutes bit-blasting a 64-bit divider circuit on `UNSAT` (v2). Replacing `BitVec` division with exact `Int` + explicit 64-bit two's-complement wraparound (`wrap_i64`) proved the exact same universal theorem over `[-2^63, 2^63-1]` in `<20ms`.

---

## 3. Verification Summary & Honest Evidence-Level Verdicts

| Artifact | Engine | v1 Result | v2 Result | Honest Verdict Tier |
|---|---|---|---|---|
| `verify/verify_policy_bounds.py` (Props 1–4) | Z3 SMT (`z3_int64` / `z3_int`) | 4 `SAT_COUNTEREXAMPLE` | 4 `PROVED_UNSAT` (exit 0) | `PROVED_UNSAT` |
| `verify/verify_policy_bounds.py` (Props 5–7) | Finite injection/edge-case corpus | 3 `REGRESSION_FAILED` | 3 `REGRESSION_CHECKED` (exit 0) | `REGRESSION_CHECKED` |
| `verify/test_props_policy.py` | Hypothesis + pytest (7 properties, 2,650 examples) | — | 7 passed, 0 violations | `FUZZED_ZERO_VIOLATIONS` |
| `verify/policy_zbf_v1.qnt` / `v2.qnt` | Quint 0.35.1 (5,000 samples × 20 steps) | All 4 invariants violated (`16–21ms`) | `invAll` 0 violations (`74ms`) | `FUZZED_ZERO_VIOLATIONS` |
| `verify/PolicyZbfV2.tla` + `.cfg` | TLA+ TLC (NO `-deadlock`, `MaxClearEpoch=2`) | — | 2,214,757 generated / 30,780 distinct states, depth 16, 0 errors, 0 deadlocks (`1s`) | `MODEL_CHECKED_EXHAUSTIVE` |
| `agent/internal/policy/policy_vf_test.go` + existing tests | `go test -race -count=1 ./internal/policy` & `-run TestArch .` | — | ALL PASS (`-race` clean, `TestArch` green) | `REGRESSION_CHECKED` (native Go weld) |

---

## 4. Explicit Assumptions & Unverified Boundaries

### Explicit Assumptions
1. **Monotonic uptime domain**: `ControlPlane.uptime()` returns monotonic nanoseconds in `[0, 100 years]` (`<= 3.1536e18 ns < 2^62`), matching Linux `CLOCK_MONOTONIC` on router hardware.
2. **IANA timezone offsets**: Local timezone offsets lie within `[-12h, +14h]` (`[-43200, +50400]` seconds); `time.Date(..., now.Hour()+1, 0, 0, 0, now.Location())` assumes Go's `time.Location` DST transition rules.
3. **ControlPlane lock discipline**: `Clear()` bumps `c.clears` and attempts `c.gate.TryAcquire()` under `c.Mu`, and `finishWrite()` checks `c.clears` and calls `c.gate.Release()` under `c.Mu`.
4. **Disk durability on non-fault path**: TLC `InvNoDroppedRescueClear` models non-failing deferred disk saves; when disk I/O fails, `finishWrite` intentionally leaves `c.unsaved = UnsavedLift` (verified separately by Go fault tests in `ctl_journal_fault_test.go`).
5. **Bounded TLC epoch**: `MaxClearEpoch = 2` covers 2 back-to-back concurrent rescue clears racing with a gate-holding writer (sufficient to trigger the v1 2-clear race and prove the v2 loop inductive step).

### Unverified Boundaries (Backed by Other Layers)
1. **Cross-language model-to-code equivalence**: Z3/Quint/TLC models are written in Python/Quint/TLA+, not directly executing Go binaries. Mitigated by welding every single counterexample into native Go `-race` tests (`agent/internal/policy/policy_vf_test.go`).
2. **Real Linux kernel `nft`/`tc` netlink atomicity & grammar**: Unit tests stub `nft` and `tc` commands; real netlink execution is backed by `TestDeviceLinuxQueues` (`HL_POLICY_ISOLATED=1`) on an isolated Linux netns and router staging drills.
3. **Filesystem crash / power-loss durability (`fsync`/`rename`)**: Directory sync ordering is tested via injected `syncConfirming` faults in Go (`ctl_journal_fault_test.go`), not hardware power-cut emulation.
4. **Go memory model / goroutine scheduling**: Verified empirically via `go test -race`, not a weak-memory-model proof.

---

## 5. Concrete Feedback & Friction Notes on `verification-first` v1.2.0 / v1.3.0 (for Skill-Iteration Agent)

1. **Add a Z3 `BitVec` Division / Multiplication Pitfall Warning to `references/patterns.md`**:
   - **What happened**: Using `BitVec(64)` `UDiv` + `ZeroExt(64, ...)` multiplication for `Left()` and `EmergencyFor()` produced instant `SAT` on v1 (5ms), then silently hung for >12 minutes bit-blasting a 64-bit divider on v2 (`UNSAT`).
   - **Recommendation**: Document explicitly in `SKILL.md` / `patterns.md`: *"For 64-bit integer overflow + division/modulo proofs in Z3, prefer `Int` with explicit modular two's-complement wraparound (`wrap_i64`) + `s.set('timeout', 10000)` over `BitVec(64)` `UDiv`/`SDiv`, and ALWAYS treat Z3 `unknown` (timeout) as a test failure, never as `UNSAT`."*
2. **Always Enforce Per-Solver Timeouts in Python Z3 Scripts**:
   - The skill warns not to treat `unknown`/timeout as `unsat`, which is great, *but* Z3's default timeout is **infinite**! Without `s.set("timeout", 10000)`, a solver hang stalls an entire CI or swarm worker. Recommend making `s.set("timeout", ...)` + explicit `assert r == unsat` (not `r != sat`!) a mandatory pattern in `SKILL.md`!
   - Notice an important bug in existing scripts too: `verdict = "SAT_COUNTEREXAMPLE" if r == sat else "PROVED_UNSAT"` silently mislabels `unknown` (timeout) as `PROVED_UNSAT`! Explicitly checking `if r == unsat: "PROVED_UNSAT" elif r == sat: "SAT_COUNTEREXAMPLE" else: "UNKNOWN_TIMEOUT"` enforces Evidence-Level Honesty even harder.
3. **Anti-Tautology Guidance on Synthetic Booleans (`*Synced`, `*Fixed`)**:
   - Even when you don't hardcode `bug' = false`, introducing a synthetic status boolean like `zbfKernelSynced: bool` instead of modeling the actual kernel value (`zbfKernelKey: int`) can cause BOTH false negatives and false positives on ABA transitions (`1 -> 0 -> 2 -> 1`). Recommend adding a one-liner under Anti-Tautology: *"Model concrete state values (kernel version/key/set), not derived sync booleans."*
4. **Go `TestArch` Interplay Reminder**:
   - In multi-language repos with architectural linters (e.g., forbidden RFC1918 / non-LAA MAC literals in tests, file/func line caps), welding formal counterexamples into native tests benefits from checking repo arch guards *before* writing test literals.
