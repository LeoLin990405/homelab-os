# Homelab OS — Verification-First Specification (`verify/spec.md`)

> Follows `verification-first` v1.2.0 across **Waves 1–4** (14 core subsystems, **62 verified real production bugs fixed**, 6 v1 bug witnesses, 4 exhaustive TLA+ TLC models with deadlock checking enabled, 7 Z3/SymPy verifiers, 6 Hypothesis property fuzzers, and 9 native Go `-race` regression suites).

## 1. Hard Invariants (Non-Negotiable)

| Wave | Domain | Hard Invariant | Verdict Tier | Proof / Falsifier |
|---|---|---|---|---|
| **W1** | Model Scheduler (`models_scheduler.go`) | Non-L0 routes skip node if `usedPct >= maxMemoryUsedPct` OR `swapUsed >= maxSwapGb` OR `freeGb < estVram`; `maxVramPct` enforced; `estVram > maxTotalVramGb` skipped (never queued). | `PROVED_UNSAT` | `verify_models_scheduler.py` + `models_telemetry_test.go` |
| **W1** | Dual-Cooling Governor (`~/bin/homelab-cooler`) | `dewDelta >= 7°C => cooler == "const"`; `peakTemp >= 86°C => fan == "max"` (preempts manual/disabled); `peakTemp <= 74°C => fan != "max"` (cleans up escalated max fan). | `MODEL_CHECKED_EXHAUSTIVE` + `FUZZED_ZERO_VIOLATIONS` | `CoolingGovernorV2.tla` (10,321 states) + `test_cooler_v2.py` |
| **W1–3** | Control-Plane Validators (`validate.go`, `models_actions.go`) | Block traversal/flag prefixes in model names, OpenSSH/Windows-drive/control-plane process kill bypasses, control-plane `stop`, and shell metacharacters in `leaseCommand`. | `FUZZED_ZERO_VIOLATIONS` + `REGRESSION_CHECKED` | `verify_safeops_guard.py` + `test_props_guardrails.py` + `validate_test.go` |
| **W2–3** | GPU Lease Arbiter (`sa-gpu-lease` / `gpu-arbiter.mjs`) | `|csHolders| <= 1` under **2 concurrent stale-lock breakers (B+C)** via `.arbiter.break.lock` + inode re-check; residual-VRAM reservation prevents light streams starving waiting heavy jobs. | `MODEL_CHECKED_EXHAUSTIVE` + `REGRESSION_CHECKED` | `GpuArbiterV2.tla` (no `-deadlock`) + `v205-gpu-arbiter.test.mjs` |
| **W2–3** | SafeOps / Guardian / Autopilot | Failed `Store.Apply` leaves no orphaned `pending.json`; probe-failure `Recover` enforces backoff; 1-host `Autopilot` unfreezes on WAN recovery. | `FUZZED_ZERO_VIOLATIONS` + `REGRESSION_CHECKED` | `safeops_guardian_v2.qnt` + `journal_test.go`, `guardian_test.go`, `autopilot_coverage_test.go` |
| **W3** | Auth Rate Limiter (`auth/session.go`) | `len(rateBuckets) <= 1024` under distinct-IP login floods while never evicting active lockouts. | `FUZZED_ZERO_VIOLATIONS` + `REGRESSION_CHECKED` | `auth_test.go` |
| **W4** | Policy & ZBF (`internal/policy/`) | Per-subsystem `upDirty`/`downDirty` prevents ghost enforcement; `Download` confirms `tc qdisc show` before `ForgetDeviceQueue`; `ReconcileZBF` clears `lastKey` on apply error; `finishWrite` loops until `clears == epoch`; `EmergencyFor` clamps `[1,86400]`; unsigned `Left` diff; sanitized nftables rules. | `PROVED_UNSAT` + `MODEL_CHECKED_EXHAUSTIVE` + `FUZZED_ZERO_VIOLATIONS` | `PolicyZbfV2.tla` (2,214,757 gen / 30,780 distinct, no `-deadlock`) + `verify_policy_bounds.py` + `test_props_policy.py` + `policy_vf_test.go` |
| **W4** | Compute Scheduler & ActionBus (`compute_scheduler*.go`, `actionbus.go`, `internal/ops/`) | Feasibility-guarded residual-slot/RAM backfill prevents starvation without infeasible-waiter deadlock; no AutoClaim queue jump; ready-node revalidation; unclaimed/expired `Complete` rejected; `ActionBus` at-most-once execution & cancel/complete agreement; bounded `AuditLog.Query` day scan; race-free `ConntrackSnapshot.SelectRows`. | `PROVED_UNSAT` + `MODEL_CHECKED_EXHAUSTIVE` + `FUZZED_ZERO_VIOLATIONS` | `ComputeLeaseV2.tla` (421,113 gen / 53,220 distinct, no `-deadlock`) + `verify_compute_slots.py` + `test_props_compute_ops.py` + `compute_scheduler_test.go`, `actionbus_test.go`, `audit_conntrack_vf_test.go` |
| **W4** | DNS, Bridge, Registry & Incidents (`dnsrewrite/`, `bridge/`, `registry/`, `incidents/`) | Hosts-file & `address=` injection/shadowing blocked; `NormalizeDomain` rejects IPv4/numeric TLDs; incident auto-resolve requires 2 fresh `verifying` clears; terminal incidents cannot resurrect into duplicate active fingerprints; registry atomic `(Host,Port,Proto,Path)` uniqueness + IPv6 zone-ID rejection; corrupt `SyncPolicy6JSON` never wipes SQLite; `MigrateLegacyNow` never marks done on DB write error. | `PROVED_UNSAT` + `FUZZED_ZERO_VIOLATIONS` + `REGRESSION_CHECKED` | `dns_incidents_v2.qnt` + `verify_dns_registry.py` + `test_props_dns_incidents.py` + 4 `*_vf_test.go` suites |
| **W4** | AI-Assets, MCP & Traffic (`aiassets/`, `mcp/`, `traffic/`) | Tie-aware competition ranking + positive-score-gated RRF (no zero-match phantom RRF); true token-count BM25 `dLen` (`mean(dLen) - avgLen == 0`); NaN/Inf-safe `cosineSim`; MCP read-only token blocked from `reindex=true` (`ScopeOps` + audit); traffic `int64`/`uint64` overflow & underflow (18.4EB) prevented; NTP backward clock sets `gapDetected`. | `PROVED_UNSAT` + `SYMBOLIC_PROVED` + `FUZZED_ZERO_VIOLATIONS` | `verify_aiassets_recall.py` + `verify_traffic_counters.py` + `test_props_mcp_aiassets.py` + `ai_assets_recall_vf_test.go`, `vf_guards_test.go`, `traffic_vf_counters_test.go` |

## 2. Bounded Invariants

- Floating-point rounding tolerance in memory, VRAM, recall scores, and traffic rates: `<= 1e-6`; IEEE-754 `NaN` / `±Inf` / negative deltas sanitized before arithmetic or JSON serialization.
- Dual-cooling hysteresis: `maxReleaseTemp = max(boostTempC, maxTempC - 4.0)`, `cooldownHoldSec >= 30s`.
- Incident history & rate-limiter bounds: `maxRateBuckets = 1024`; incident store caps history and cleans stale `clearStreaks`.

## 3. Explicit Assumptions

- Local kernel/SMC/TempMonitor/Mihomo/nftables/tc readbacks come from trusted host interfaces.
- POSIX single-host inode semantics for `.arbiter.lock` / `.arbiter.break.lock` and atomic rename (`sysx.Replace`).
- Bounded finite state abstractions in TLC (`CoolingGovernorV2`, `GpuArbiterV2`, `PolicyZbfV2`, `ComputeLeaseV2`) faithfully capture the control-flow transitions of their corresponding Go/JS/Python modules.

## 4. Unverified Boundaries (and Backing Defense Layers)

- **Cross-language model-to-code equivalence**: Go/JS modules are modeled in Z3/Quint/TLC and welded via native `go test -race` / `node --test` regressions (only `~/bin/homelab-cooler` and the 84-tool Go MCP catalog are directly imported/parsed by Python Hypothesis).
- **Physical OS / BLE / network partition behavior**: TLC proves protocol logic, not Bluetooth packet loss, kernel OOM killer timing, or OpenWrt `tc`/`nft` binary bugs (backed by `guardian` watchdog and root `homelab-fanctl` daemon).
- **Empirical AI recall & UX quality**: Formal proofs guarantee scoring axioms (monotonicity, tie-symmetry, zero-match safety, finite bounds), NOT corpus-level NDCG/Recall@k — those belong to EDD frozen benchmarks and live visual Ego-lite checks.
