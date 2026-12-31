# Wave 4 Iteration Log — DNS Rewrite, Bridge, Registry & Incidents

- **Branch / Worktree**: `vf-dns-bridge-store` (`/private/tmp/homelab-vf-wt/vf-dns-bridge-store`)
- **Packages Audited**:
  - `agent/internal/dnsrewrite/` (`validate.go`, `store.go`, `mixin.go`, `router_exec.go`)
  - `agent/internal/incidents/` (`incidents.go`, `helpers.go`)
  - `agent/internal/registry/` (`resolve.go`, `store.go`)
  - `agent/internal/bridge/` (`sync.go`, `migrate.go`, `hydrate.go`, `helpers.go`)
- **Formal Specs Produced**:
  - `verify/dns_incidents_v1.qnt` (v1 bug witness — intentionally fails on real bugs)
  - `verify/dns_incidents_v2.qnt` (mechanical v2 model — same state variables & safety invariants as v1, plus paired trigger + recovery invariants and reachability witness)
  - `verify/verify_dns_registry.py` (Z3 SMT universal proofs + honestly separated finite regression corpus, `--mode v1|v2`)
  - `verify/test_props_dns_incidents.py` (Hypothesis property-based & stateful fuzzing)

---

## 1. Real Production Bugs Found & Exact Counterexamples (v1 Falsifiers)

Every bug below was reproduced **first** via formal falsifier (Z3 / Quint / regression harness) **and** a failing Go test against unmodified production code before any fix was written.

### 1.1 `dnsrewrite` — Hosts-File Injection, Unvalidated State Reload, Numeric-TLD/IPv4 Literal, & `address=` Subdomain Shadowing

1. **Bug D1 (`validate.go`, `store.go`) — Hosts-file injection & duplicate domains via unvalidated `Store.load()` / `RenderHosts()`**:
   - `Store.load()` checked only JSON syntax, file size, `len <= MaxEntries`, and `Attempts >= 0`, never validating domain syntax, IP syntax, or duplicate domains in `state.json` / `.pending` / `.verify`. `RenderHosts()` wrote raw `fmt.Fprintf(&b, "%s %s\n", e.A, e.Domain)`.
   - **Raw v1 Go TDD-red failure**:
     ```text
     dnsrewrite_vf_test.go:51: RenderHosts leaked injected/invalid entries:
         # HomeLab local rewrites. Edited by homelab-agent.
         192.0.2.10 ok.example
         1.2.3.4 evil.test
         192.0.2.11 evil.test space.example
         192.0.2.12 192.0.2.1
         192.0.2.20 valid.example
         192.0.2.21 valid.example
     ```
   - **Fix**: Added `validatePersistedEntries` enforced in `Store.load()` (on `Entries` & `*Previous`) and `LoadVerifyFrom()`, plus defensive validation & deduplication in `RenderHosts()`.

2. **Bug D2 (`validate.go:IsProtected`) — Subdomain shadowing bypass for dnsmasq `address=` reserved rules**:
   - `dnsmasq`'s `address=/nas.example.test/<ip>` matches `nas.example.test` **and** every subdomain `*.nas.example.test` (shadowing `addn-hosts`). `IsProtected` gated `strings.HasSuffix(domain, "."+p)` with `&& !strings.Contains(p, ".")`, which skipped multi-label `reserved` entries.
   - **Raw v1 counterexample**:
     `IsProtected("sub.nas.example.test", nil, []string{"nas.example.test"}) == false`
     `IsProtected("a.b.nas.example.test", nil, []string{"nas.example.test"}) == false`
   - **Fix**: For `reserved` (dnsmasq `address=` directives), block exact match, parent match, and any subdomain `strings.HasSuffix(domain, "."+p)` regardless of dot count, while preserving existing single-label subdomain semantics for site domains.

3. **Bug D3 (`validate.go:NormalizeDomain`) — Raw IPv4 literals & all-numeric TLDs accepted as hostnames**:
   - **Raw v1 counterexample**: `NormalizeDomain("192.0.2.1")` returned `"192.0.2.1", nil`; `NormalizeDomain("foo.123")` returned `"foo.123", nil`.
   - **Fix**: Enforce RFC 1123/3696 non-all-numeric TLD label check in `NormalizeDomain`.

---

### 1.2 `incidents` — Stale `clearStreaks` Premature Auto-Resolve, Terminal-State Resurrection, & Unbounded In-Memory History

4. **Bug I1 (`incidents.go:SyncFromInsights`, `Update`, `Resolve`, `Report`) — Premature 1-scan auto-resolve via stale `clearStreaks`**:
   - `SyncFromInsights` incremented `b.clearStreaks[fp]` even while an incident was `open`/`triaging`/`escalated`. Neither `Update(status="verifying")`, `Resolve(stillActive=true)` (which flips to `verifying`), `Report()`, nor resolution cleared `b.clearStreaks[fp]`.
   - **Raw Z3 v1 counterexample**:
     ```json
     {
       "property": "z3_incident_auto_resolve_requires_2_verifying_clears",
       "verdict": "SAT_COUNTEREXAMPLE",
       "counterexample": { "open_clears": 2, "verifying_clears": 0, "clear_streak": 2 }
     }
     ```
   - **Raw Quint v1 counterexample trace (`dns_incidents_v1.qnt`, 17ms)**:
     - State 0: `incStatus="open", clearStreak=0, verifyingClearScans=0`
     - State 1 (`syncClearScanV1`): `incStatus="open", clearStreak=1, verifyingClearScans=0`
     - State 2 (`moveToVerifyingV1`): `incStatus="verifying", clearStreak=1, verifyingClearScans=0`
     - State 4 (`syncClearScanV1`): `incStatus="resolved", clearStreak=2, clearsAtAutoResolve=1, resolvedByAutoVerify=true` -> **VIOLATION `invAutoResolveRequiresTwoVerifyingClears`!**
   - **Raw v1 Go TDD-red failure**:
     `incidents_vf_test.go:47: premature auto-resolve after only 1 verifying clear scan: status=resolved`
   - **Fix**: Count `clearStreaks` exclusively while `inc.Status == "verifying"`, delete `b.clearStreaks[fp]` on live sightings, status transitions, `Report`, `Resolve`, and inside `pruneLocked()`.

5. **Bug I2 (`incidents.go:Update`, `Resolve`) — Terminal-state resurrection creating duplicate active incidents per fingerprint**:
   - `Update()` allowed transitioning a `resolved`/`dismissed` incident back to `open`/`verifying`, and `Resolve()` on an already-closed incident flipped it back to `verifying` if the live alert reappeared — violating 1-active-incident-per-fingerprint and causing `SyncFromInsights` to double-increment `clearStreaks[fp]` in a single scan.
   - **Raw v1 Go TDD-red failure**:
     `incidents_vf_test.go:108: Update() unexpectedly reopened terminal resolved incident inc_ace453cef437`
   - **Fix**: Make terminal states (`resolved`, `dismissed`) immutable: `Update()` rejects closed incidents with an error; `Resolve()` treats already-closed incidents as idempotent no-ops (`already_<status>`).

6. **Bug I3 (`incidents.go:persistLocked`, `SyncFromInsights`) — Unbounded in-memory `incidents` history & leaked `clearStreaks` map**:
   - `persistLocked` returned early when `dataDir == ""` **before** enforcing `incidentMaxHistory`, and `clearStreaks` never deleted resolved fingerprints. Also normalized `liveItem.Severity`/`Summary`/`Cause` on active incident updates.
   - **Raw v1 Go TDD-red failure**:
     `incidents_vf_test.go:189: in-memory history unbounded: got 254 > 200`
   - **Fix**: Extracted `pruneLocked()` invoked unconditionally in `persistLocked()` before the `dir == ""` check, pruning both closed history above `incidentMaxHistory` and dead `clearStreaks` keys.

---

### 1.3 `registry` — Two-Step Ownership/Duplicate Bypass, IPv6 Zone-ID Leak, Unicode Whitespace Path, HostKind Mismatch, & Weak Corrupt-Store Load

7. **Bug R1 (`resolve.go:findUpsertTarget`, `store.go:Upsert`, `store.go:Bind`) — Two-step ownership & duplicate bypass**:
   - Updating an existing record by `ID` or `ExternalKey` returned early in `findUpsertTarget` without checking whether the new `(Host, Port, Proto, Path)` or `(Host, ExternalKey)` collided with another service on the same host (including one owned by Admin or another token). `Bind()` similarly lacked collision checks when moving a service onto a target host.
   - **Raw Z3 v1 counterexample**:
     ```json
     {
       "property": "z3_registry_two_step_collision_impossible",
       "verdict": "SAT_COUNTEREXAMPLE",
       "counterexample": {
         "s1": {"owner": 0, "host": 1, "port": 2, "proto": 1, "path": 0, "extKey": 2},
         "s2_before": {"owner": 1, "host": 1, "port": 1},
         "s2_after": {"host": 1, "port": 2, "proto": 1, "path": 0, "extKey": 1}
       }
     }
     ```
   - **Raw v1 Go TDD-red failure**:
     `registry_vf_test.go:58: expected ErrOwnershipConflict on 2-step ExternalKey hijack, got <nil>`
   - **Fix**: Added `checkTargetCollisions` called on `Upsert` updates and `Bind`, returning `ErrOwnershipConflict` when colliding with a non-modifiable owner's record and `ErrServiceDuplicate` on same-host `(ExternalKey)` or `(Port, Proto, Path)` duplicates.

8. **Bug R2 (`resolve.go`, `store.go`) — IPv6 zone-ID acceptance, Unicode whitespace in Path, `HostKind` silent downgrade/conflict, & unvalidated `Bind` IP**:
   - `isValidLANAddress` accepted `fd00::1%eth0` (producing invalid `OpenURL`), `cleanServicePath` missed Unicode whitespace (`\u00a0`, `\u3000`), `resolveInputHost` silently downgraded explicit `HostKind="device"` without MAC to `unassigned` and ignored `HostKind="unassigned"` when MAC was supplied, `Bind` skipped IP validation, and `loadLocked()` did not validate `Host.Kind`, `Name`, `Path`, `Note`, or `ExternalKey`.
   - **Raw v1 Go TDD-red failure**:
     `registry_vf_test.go:116: expected ErrInvalidIP for IPv6 zone ID, got <nil>`
   - **Fix**: Rejected `addr.Zone() != ""`, rejected `unicode.IsSpace(r)` in paths, enforced strict `HostKind` vs `MAC` semantics, validated `Bind` resolved IPs, and added `validateStoredService` in `loadLocked()`.

---

### 1.4 `bridge` — Corrupt Policy JSON Wipes SQLite & Silent Migration Write Errors Commit `legacy_v2_done`

9. **Bug B1 (`sync.go:SyncPolicy6`, `SyncPolicy6JSON`) — Corrupt/empty/null JSON wipes persisted policies & firewall zone rules**:
   - When `json.Unmarshal(devRaw, &devStore)` or `json.Unmarshal(zoneRaw, &zoneStore)` failed (or received empty/`null`), `SyncPolicy6JSON` logged and proceeded to call `ReplaceDevicePolicies([])`, `SetKV("policy6:anti_random_mac", false)`, and `ReplaceZoneRules([])` — erasing all persisted policies in SQLite.
   - **Raw v1 Go TDD-red failure**:
     `bridge_vf_test.go:40: corrupt SyncPolicy6JSON wiped persisted device_policies: got count=0, want 1`
   - **Fix**: Gate `ReplaceDevicePolicies`/`SetKV` and `ReplaceZoneRules` independently on non-empty, non-`null`, successfully unmarshaled JSON objects; check `json.Marshal` errors in `SyncPolicy6`.

10. **Bug B2 (`migrate.go:MigrateLegacyNow` & stage helpers) — Silent SQLite write failures still commit `legacy_v2_done = true` and `last_hourly_day_v2`**:
    - `homelab-metrics.db` and `homelab-config.db` are separate SQLite files. When writes to `homelab-metrics.db` failed (`UpsertTrafficBatch`, `InsertEventsBatch`, etc.), all 4 stage functions discarded errors, `migrateTrafficHourlyArchives` still advanced `last_hourly_day_v2`, and `MigrateLegacyNow` still wrote `migration:legacy_v2_done = true` into `homelab-config.db`, causing permanent partial data loss.
    - **Raw Z3 v1 counterexample**:
      ```json
      {
        "property": "z3_bridge_migration_done_implies_zero_write_errors",
        "verdict": "SAT_COUNTEREXAMPLE",
        "counterexample": {"ctx_ok": true, "err_events": false, "err_aux": true, "err_min": false, "err_hr": false, "done_flag": true}
      }
      ```
    - **Raw v1 Go TDD-red failure** (via SQLite `BEFORE INSERT` abort trigger on `client_traffic_series`):
      `bridge_vf_test.go:97: legacy_v2_done was marked true despite metrics DB write failure`
    - **Fix**: Propagated stage write errors out of all 4 migration helpers; guarded `last_hourly_day_v2` advancement behind `UpsertTrafficBatch == nil` and `legacy_v2_done = true` behind `ctx.Err() == nil && migErr == nil`.

---

## 2. Secondary CEGIS Catches (Self-Corrections During Loop)

1. **False-positive catch on `foldLiveMinuteIntoThroughput` (`StepSec == 0`)**:
   - During initial static review, we hypothesized `StepSec == 0` could trigger division-by-zero in `bridge/sync.go:473` and encoded it in Z3 v1.
   - When we welded the counterexample into a live Go test (`TestVF_FoldLiveMinuteGuardsZeroStepSec`), it **passed on unmodified v1 Go code**! Inspection showed `if curTs >= last.Ts && curTs < last.Ts+int64(resp.StepSec)` on line 467 mathematically implies `resp.StepSec > 0` whenever the branch executes.
   - Per Verification-First honesty rules, we immediately dropped the bogus claim and replaced Z3 check Z4 with the real, Go-reproduced `MigrateLegacyNow` checkpoint-on-error proof.
2. **Anti-Tautology self-catch in `dns_incidents_v2.qnt`**:
   - First draft of `autoClaimV2` set `claimedDuringStorm' = if (canClaim and inStorm) true ...` where `canClaim = not(inStorm) and not(inCooldown)` — algebraically tautological.
   - Refactored to pure mechanical state (`lastClaimedAt`, `stormAtLastClaim`, `cooldownAtLastClaim`, `everEnteredStorm`, `claimedAfterStormRecovered`) plus a reachability witness (`witnessNoRecovery` falsified in 22ms, proving storm recovery is reachable, not vacuous).
3. **`TestArch01` catch on synthetic IPv4 literals**:
   - `TestArch01_NoHardcodedHomeSecretsInProd` flagged RFC1918 literals (`192.168.1.1`, `10.0.0.1`, `192.168.10.20`) in new test fixtures and a comment. Replaced all with RFC 5737 documentation ranges (`192.0.2.x`, `198.51.100.x`), restoring 100% green `TestArch`.

---

## 3. Verification Results & Honest Verdict Tiers

| Check / Artifact | Property | Verdict Tier | Result |
|---|---|---|---|
| `verify/verify_dns_registry.py --mode v2` | Registry 2-step collision impossibility | `PROVED_UNSAT` | PASS (v1: `SAT_COUNTEREXAMPLE`) |
| `verify/verify_dns_registry.py --mode v2` | Registry capacity bounds (`<=256`, `<=32/host`) | `PROVED_UNSAT` | PASS |
| `verify/verify_dns_registry.py --mode v2` | Incident auto-resolve requires `>=2` verifying clears | `PROVED_UNSAT` | PASS (v1: `SAT_COUNTEREXAMPLE`) |
| `verify/verify_dns_registry.py --mode v2` | Incident storm + cooldown trigger & recovery unlatched | `PROVED_UNSAT` | PASS |
| `verify/verify_dns_registry.py --mode v2` | Bridge migration `legacy_v2_done` safety + recovery | `PROVED_UNSAT` | PASS (v1: `SAT_COUNTEREXAMPLE`) |
| `verify/verify_dns_registry.py --mode v2` | DNS injection / numeric-TLD / reserved subdomains / Registry zone-ID & Unicode space | `REGRESSION_CHECKED` | PASS (v1: `REGRESSION_FAILED`) |
| `verify/dns_incidents_v1.qnt` | v1 bug witness (`invAll`, 1000 samples) | `FALSIFIED_WITNESS` | FAIL as expected (17ms) |
| `verify/dns_incidents_v2.qnt` | v2 safety + trigger/recovery (`invAll`, 5000 samples, depth 25) | `FUZZED_ZERO_VIOLATIONS` | PASS (0 violations) |
| `verify/dns_incidents_v2.qnt` | Recovery reachability (`witnessNoRecovery`, 2000 samples) | `REACHABILITY_WITNESSED` | FALSIFIED as expected (22ms -> recovery reachable) |
| `verify/test_props_dns_incidents.py` | 7 Hypothesis properties (250–350 examples each) | `FUZZED_ZERO_VIOLATIONS` | 7 passed |
| Native Go tests (`dnsrewrite`, `bridge`, `registry`, `incidents`) | All existing + 10 new `TestVF_*` regression tests | `NATIVE_TEST_PASSED` | PASS |
| Root `TestArch` + integration tests | `TestArch01..13`, `TestDNSRewrite*`, `TestRewrite*`, `TestService*`, `TestMCP*`, `TestIncident*` | `NATIVE_TEST_PASSED` | PASS |

---

## 4. Explicit Assumptions & Unverified Boundaries

### Explicit Assumptions
- **Clock monotonicity**: Incident storm window (`5m`) and cooldown (`30m`) recovery proofs assume `now` advances monotonically and does not wrap `int64` Unix seconds.
- **SQLite atomicity & single-writer durability**: `bridge` migration and policy sync assume `store.Store`'s SQLite transactions are atomic per batch and `homelab-config.db` / `homelab-metrics.db` honor SQLite error propagation.
- **Single-process mutex serialization**: `dnsrewrite.Store`, `incidents.IncidentBus`, and `registry.Store` serialize concurrent goroutines via `sync.Mutex`; cross-process concurrent writers to the same JSON file are outside the mutex boundary.
- **dnsmasq semantics**: `dnsrewrite.IsProtected` assumes `reserved` contains domains extracted from dnsmasq `address=/<domain>/...` directives where dnsmasq matches `<domain>` and `*.<domain>`.

### Unverified Boundaries
- **Model-to-code equivalence (Go vs Python/Quint)**: Python Z3/Hypothesis models and Quint specs are cross-language abstractions of Go code, not directly compiled from Go AST; drift is mitigated (not formally proved absent) by welding every counterexample into native `*_vf_test.go` tests.
- **Live router / OS side effects**: `RouterExecutor` (`SIGHUP` to `/proc/*/comm`, live UDP/TCP `127.0.0.1:53` dnsmasq reloads, filesystem fsync power-loss durability) is mocked in Go tests and not verified against a live OpenWrt kernel.
- **Bounded Quint simulation**: Quint randomized simulation (5,000 traces, depth 25) is `FUZZED_ZERO_VIOLATIONS`, not exhaustive BFS (`MODEL_CHECKED_EXHAUSTIVE`).
- **Concurrency interleavings**: Go `-race` / multi-goroutine lock-order races across `bridge.Hydrate` + live `traffic.Collector` sealing were not exhaustively model-checked with TLC.

---

## 5. Concrete Feedback & Friction Notes on `verification-first` (v1.2.0 / v1.3.0) for Skill-Iteration Agent

1. **Cross-language false-positive guard works best when TDD-red is explicitly mandated BEFORE finalizing Z3 v1 models**:
   - Our `StepSec == 0` Z3 model returned `SAT_COUNTEREXAMPLE` because we abstracted away the surrounding `if curTs >= last.Ts && curTs < last.Ts+int64(resp.StepSec)` guard in Go. Welding the Z3 counterexample into a Go test immediately exposed the modeling omission.
   - **Recommendation**: Add a concrete rule in `SKILL.md`: *"For cross-language Go/C++ targets, every Z3/Quint v1 counterexample MUST be verified against live unmodified production code via a failing native test before declaring it a real bug; if the native test passes, treat it as a model-simplification bug and refine the spec."*
2. **Paired Trigger + Recovery invariants need a Reachability Witness pattern in Quint**:
   - Writing a safety invariant like `clock > stormWindowStart + 5 implies not(stormActive)` is easy, and writing a tautological `autoClaimBlockedAfterRecovery` flag is an easy trap.
   - **Recommendation**: Document the **Reachability Witness pattern** (`val witnessNoRecovery = not(recoveredFlag)` run via `quint run --invariant=witnessNoRecovery` expecting `[violation]`) in `references/patterns.md` so agents prove recovery is genuinely reachable without inventing tautological failure flags.
3. **Shared Python venv path discovery**:
   - `PATH="$HOME/.elan/bin:$HOME/.local/bin:/opt/homebrew/bin:$PATH"` does not put the `verify-lab/.venv/bin` `python`/`pytest` on `PATH`, so raw `pytest` failed with `pytest not found` until `verify-first doctor` revealed `/Users/leo/.gemini/antigravity/scratch/verify-lab/.venv/bin/python`.
   - **Recommendation**: Either document `$(verify-first python)` / symlink `vf-pytest` in `~/.local/bin`, or note the exact venv path right in the `CLI Quick Reference` section of `SKILL.md`.
4. **Subtlety with `verify/spec.md` & `vf.json` in multi-agent parallel waves**:
   - `SKILL.md` mandates updating `verify/spec.md`, `verify/verification_report.json`, and `verify-first log`, which conflicts when multiple parallel worktree agents own disjoint slices without touching shared `verify/vf.json` / `verify/spec.md`.
   - **Recommendation**: Add a brief "Parallel Multi-Agent Wave Mode" note clarifying that per-slice workers output isolated spec/falsifier files + an iteration log, and the final integrator/auditor merges `vf.json`, `spec.md`, and runs `verify-first run` + `verify-first log`.
