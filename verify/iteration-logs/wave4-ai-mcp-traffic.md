# Wave 4 Formal Verification Iteration Log — AI-Assets, MCP & Traffic

- **Worktree / Branch**: `/private/tmp/homelab-vf-wt/vf-ai-mcp-traffic` (`vf-ai-mcp-traffic`)
- **Packages Audited**:
  - `agent/internal/aiassets/` (`ai_assets_recall.go`, `ai_assets.go`)
  - `agent/internal/mcp/` (`protocol.go`, `tools.go`, `tools_fleet.go`, `tools_catalog.go`, `spoke_tools.go`)
  - `agent/internal/traffic/` (`traffic_record.go`, `traffic_record_dims.go`, `traffic_storage.go`)
- **New Formal Specs**:
  - `verify/verify_aiassets_recall.py` (Z3 SMT + SymPy, `--mode v1|v2`)
  - `verify/verify_traffic_counters.py` (Z3 SMT + BitVec(64), `--mode v1|v2`)
  - `verify/test_props_mcp_aiassets.py` (Hypothesis + pytest across live Go MCP catalog + float/uint64/scoring properties)

---

## 1. Exact Counterexamples Found (Real v1 Production Bugs)

### A. `agent/internal/aiassets/ai_assets_recall.go`

1. **AI-BUG-1 — Hybrid Recall Monotonicity Violation, Tie Asymmetry & Zero-Match Phantom RRF (`rankIndices` + `scoreAndRankRecallHits`)**
   - **Root cause**: `rankIndices` used unstable `sort.Slice` and assigned sequential distinct ranks `0, 1, ..., n-1` even for tied scores (especially `lexScore == 0.0`). In addition, `rrf = 1/(20+semRank+1) + 1/(20+lexRank+1)` awarded up to `+15.0` points of RRF bonus even when `semScore == 0` and `lexScore == 0`.
   - **Raw Z3 v1 witnesses (`verify_aiassets_recall.py --mode v1`)**:
     - `hybrid_monotonicity_under_ties` (`SAT_COUNTEREXAMPLE`):
       ```text
       [rSemA = 12, nDocs = 46, rSemB = 10, lexB = 0, rLexA = 44, semB = 0, lexA = 0, semA = 0, rLexB = 1]
       ```
       A strictly dominating document (`semA = 0.05 > semB = 0.04, lexA = lexB = 0`) scored lower than a dominated doc when sequential tie assignment placed it later in `lexRank`.
     - `hybrid_tie_symmetry` (`SAT_COUNTEREXAMPLE`):
       ```text
       [rLexB = 8, rSemA = 2, nDocs = 10, rLexA = 6, rSemB = 0, lexA = 0, semA = 0, semB = 0, lexB = 0]
       ```
     - `zero_match_no_phantom_rrf` (`SAT_COUNTEREXAMPLE`):
       ```text
       [rSemA = 0, rLexA = 0, /0 = [else -> 1/21]]
       ```
       Zero-signal docs received `baseScore = 0.15` (+15 points) instead of `0.0`.
   - **v2 Fix**: Tie-aware competition ranking (`rank[i] = count of strictly higher scores`, deterministic `(score desc, idx asc)` sort) + positive-score gating on each RRF term (`if semVal > 0`, `if lexVal > 0`).
   - **Go regression weld**: `TestRecallVFCounterexample_HybridMonotonicityAndTieSymmetry`.

2. **AI-BUG-2 — BM25 Document Length Normalization Mismatch (`computeLexicalScores`)**
   - **Root cause**: `totalLen += len(tks)` accumulated total token occurrences (with multiplicity), whereas `dLen := float64(len(tf))` used unique token count, violating `mean(dLen) == avgLen`.
   - **Raw SymPy v1 witness (`verify_aiassets_recall.py --mode v1`)**:
     ```text
     k_rep=10 -> mean(dLen)-avgLen = -9/2 (expr=1/2 - k_rep/2)
     ```
   - **v2 Fix**: Track `docLens[i] = len(tks)` and pass `math.Max(1, float64(docLens[i]))` to `scoreTerm`.
   - **v2 SymPy symbolic proof**: `mean(dLen) - avgLen = 0` identically, and `d(BM25_tf)/dc = 66*avgdl*(avgdl/4 + 3*dl/4)/(25*(avgdl*c + 3*avgdl/10 + 9*dl/10)**2) > 0`.
   - **Go regression weld**: `TestRecallVFCounterexample_BM25LengthNormAndSameNameTieBreak`.

3. **AI-BUG-3 — NaN/Inf Poisoning in `cosineSim` & `scoreAndRankRecallHits` Breaking `json.Marshal`**
   - **Root cause**: `cosineSim` only checked `na == 0 || nb == 0`. For `NaN` inputs, `na == 0` evaluates to `false`, propagating `NaN` through `math.Max(0, math.Min(1, ...))` into `AIAssetsRecallHit.Score`, causing `json.Marshal` to fail (`json: unsupported value: NaN`).
   - **Raw v1 witness**: `cosineSim([NaN,1],[1,1])=nan`.
   - **v2 Fix**: Reject `NaN`/`Inf` elements in `cosineSim`, clamp cosine to `[-1, 1]`, and sanitize all semantic/lexical/final unit scores via `sanitizeUnitScore`.
   - **Go regression weld**: `TestRecallVFCounterexample_NaNInfCosineAndJSONMarshal`.

4. **AI-BUG-4 — Empty Document Name Exact-Match Bonus & Non-Deterministic Same-Name Skill/MCP Tie-Break**
   - **Root cause**: `strings.Contains(qLower, strings.ToLower(d.Name))` is `true` for `d.Name == ""`, awarding `+16.0` exact-name points to unnamed entries. Final hit sort broke ties only on `Name`, leaving same-name Skill+MCP pairs (`skill:blurt` vs `mcp:blurt`) order-dependent.
   - **Raw v1 witness**: `empty_name_bonus=0.16`.
   - **v2 Fix**: Require `strings.TrimSpace(d.Name) != ""` before exact-name bonus and sort ties by `(Score desc, Name asc, Kind asc)`.

---

### B. `agent/internal/mcp/`

1. **MCP-BUG-1 — Read-Only Token Scope Escalation on `homelab_ai_assets_recall` (`reindex=true`)**
   - **Root cause**: `homelab_ai_assets_recall` is declared `ScopeRead` + `readOnlyHint: true`, yet `handleFleetReadModelsAndAssets` forwarded `in.Reindex = true` without requiring `ScopeOps`, allowing read-only tokens to invalidate `GlobalRecallCache`, overwrite `ai-assets-embeddings.json` on disk, and trigger full remote GPU re-embedding.
   - **v2 Fix**: Reject `in.Reindex && !tok.HasScope(auth.ScopeOps)` with `scope_denied` security audit event and `isError: true`.
   - **Go regression weld**: `TestMCPVF_ReadOnlyTokenDeniedAllMutatingToolsAndReindex` (also exhaustively tests all 84 tools in `allTools` + `spokeTools`).

2. **MCP-BUG-2 — Missing MCP Audit Trail on `homelab_models_action`**
   - **Root cause**: Every other ops tool in `handleOpsModelsAndAssets` emitted `s.emitAudit(...)` on both rejection and execution; `homelab_models_action` (cooler/fan modes, Ollama unload, routing policy mutation) emitted neither.
   - **v2 Fix**: Emit structured `AuditEvent` on both rejection and success in `homelab_models_action`.
   - **Go regression weld**: `TestMCPVF_ModelsActionAuditedOnSuccessAndRejection`.

3. **MCP-BUG-3 — Percent-Encoded Invalid UTF-8 in `Mcp-Name`, Header/Body Whitespace Mismatch, and `arguments: null`**
   - **Root cause**:
     - `decodeMcpNameHeader` checked `utf8.Valid` on `=?base64?` but skipped `utf8.ValidString` on `url.PathUnescape` (allowing `%FF%FE`).
     - `extractToolName` trimmed whitespace while `handleToolCall` dispatched on untrimmed `params.Name`.
     - `handleToolCall` normalized empty `params.Arguments` to `{}` but left explicit JSON `null` unnormalized; `tok == nil` was unguarded on direct `handleToolCall` calls.
   - **v2 Fix**: Validate `utf8.ValidString` on percent-decoded `Mcp-Name`, return exact `p.Name` in `extractToolName`, normalize empty/`"null"` arguments to `"{}"`, and guard `tok == nil`.
   - **Go regression weld**: `TestMCPVF_HeaderUTF8NullArgsAndExactNameMatch`.

---

### C. `agent/internal/traffic/`

1. **TRAFFIC-BUG-1 — `appendRate` `int64` Overflow to `math.MinInt64` & `dt=NaN` Guard Bypass (`traffic_record_dims.go`)**
   - **Root cause**:
     - `if dt < 0.2 || dt > 6` evaluates to `false` when `dt == math.NaN()`, letting `int64(NaN)` produce `-9223372036854775808`.
     - For valid `0.2 <= dt <= 6` and valid `uint64` counters, `float64(tx-prevTx)/dt + 0.5 >= 2^63` overflows Go `int64(...)` to `math.MinInt64` (negative).
   - **Raw Z3 v1 witness (`verify_traffic_counters.py --mode v1`)**:
     ```text
     [tx = 1844674407370955162, prev_tx = 0, dt = 3689348814741910324/18446744073709551615]
     ```
     (e.g. `tx = 1844674407370955162, prev_tx = 0, dt = 0.2` -> `rate = 9223372036854775810.5 >= 2^63` -> `math.MinInt64`!)
     Plus IEEE-754 witness: `nan_dt_accepted=True`.
   - **v2 Fix**: Inverted positive check `!(dt >= 0.2 && dt <= 6)` + `safeRateInt64` clamping `v >= float64(uint64(1)<<63)` to `math.MaxInt64`.
   - **Go regression weld**: `TestTrafficVF_AppendRateInt64OverflowAndNaN`.

2. **TRAFFIC-BUG-2 — `reconcileMihomoTotalsLocked` & `migrateLegacy` `uint64` Underflow to 18.4 Exabytes**
   - **Root cause**: `pShare := uint64(float64(excess) * (float64(proxyDown) / float64(sumConnDown)))` followed by `bk.DirectDown += excess - pShare`. For any `excess > 2^53` that rounds UP in IEEE-754 float64 (e.g. `(1<<53)+3 = 9007199254740995 -> 9007199254740996.0`) with `proxyDown == sumConnDown`, `pShare = excess + 1`, so `excess - pShare` underflows `uint64` to `math.MaxUint64 = 18,446,744,073,709,551,615`. Identical bug in `traffic_storage.go` `migrateLegacy`.
   - **Raw Z3 BitVec(64) + IEEE-754 v1 witness**:
     ```text
     [excess = 4611686018427387903, p_share_raw = 4611686018427387904]
     excess=9007199254740995 -> uint64(excess-pShare)=18446744073709551615
     ```
   - **v2 Fix**: `proportionalShare(total, num, den uint64) uint64` with exact shortcuts (`num == 0 -> 0`, `num >= den -> total`) and strict clamp `if share > total { share = total }`.
   - **Go regression weld**: `TestTrafficVF_ReconcileProportionalShareNoUint64Underflow`.

3. **TRAFFIC-BUG-3 — NTP Backward Clock Step (`rawDt < 0`) Bypassing `gapDetected` (`traffic_record.go`)**
   - **Root cause**: `gapDetected := rawDt > 15` stayed `false` when `now < tc.LastPoll` (`rawDt < 0`), while `dtSec <= 0.2` fabricated `dtSec = 2.0`, blending EWMA live rates and notifying autopilot with `gap = false`.
   - **Raw Z3 v1 witness**: `[raw_dt = -1]`.
   - **v2 Fix**: `gapDetected := !tc.LastPoll.IsZero() && (rawDt < 0 || rawDt > 15)`.
   - **Go regression weld**: `TestTrafficVF_BackwardClockStepTriggersGapAndRoundOverflowSafety`.

4. **TRAFFIC-BUG-4 — `round3` / `round4` Signed `int` Truncation Overflow (`traffic_record.go`)**
   - **Root cause**: `float64(int(v*10000+0.5)) / 10000` overflows signed 32-bit `int` on OpenWrt ARMv7/MIPS at `v >= 214748.36475` (and 64-bit `int` at `9.223e14`), producing negative rates, and does not guard `NaN`/`Inf`.
   - **Raw Z3 v1 witness**: `[v_mbps = 858993459/4000]` (`214748.36475`).
   - **v2 Fix**: Guard `NaN`/`Inf` -> `0` and use `math.Round(v*1000)/1000`, `math.Round(v*10000)/10000`.

---

## 2. Secondary CEGIS Catches During Verification

1. **Z3 Python API Constant Trap (`Real("0.58")` vs `RealVal("0.58")`)**:
   - In the first draft of `verify_aiassets_recall.py` and `verify_traffic_counters.py`, `Real("0.58")` and `Real(1)` were mistakenly used instead of `RealVal("0.58")` and `RealVal(1)`.
   - Because `Real("0.58")` creates an unconstrained symbolic variable named `"0.58"`, running `--mode v2` immediately caught the modeling bug with witnesses like `0.58 = -1, 0.15 = -1, 0.2 = 0` instead of silently passing! Replacing every literal with `RealVal(...)` and `ToReal(...)` yielded clean, mathematically sound v1 counterexamples and v2 `PROVED_UNSAT` proofs.
2. **IEEE-754 `float64(math.MaxInt64)` Upward Rounding Trap**:
   - While designing `safeRateInt64`, note that `float64(math.MaxInt64)` rounds **up** to `2^63` (`9223372036854775808.0`), which itself overflows `int64` if converted back via `int64(v)`! Checking `v >= float64(uint64(1)<<63)` guarantees `v` is strictly `< 2^63` (at most `(1<<63) - 1024`, the largest representable float64 below `2^63`), so `int64(v)` can never wrap to `math.MinInt64`.

---

## 3. Honest Verdict Tiers Summary

| Script / Suite | Property | v1 Verdict | v2 Verdict | Tool |
|---|---|---|---|---|
| `verify_aiassets_recall.py` | `hybrid_monotonicity_under_ties` | `SAT_COUNTEREXAMPLE` | `PROVED_UNSAT` | Z3 SMT |
| `verify_aiassets_recall.py` | `hybrid_tie_symmetry` | `SAT_COUNTEREXAMPLE` | `PROVED_UNSAT` | Z3 SMT |
| `verify_aiassets_recall.py` | `zero_match_no_phantom_rrf` | `SAT_COUNTEREXAMPLE` | `PROVED_UNSAT` | Z3 SMT |
| `verify_aiassets_recall.py` | `score_bounds_0_to_100` | `PROVED_UNSAT` | `PROVED_UNSAT` | Z3 SMT |
| `verify_aiassets_recall.py` | `bm25_length_norm_and_tf_monotonicity` | `SYMBOLIC_COUNTEREXAMPLE` | `SYMBOLIC_PROVED` | SymPy |
| `verify_aiassets_recall.py` | `nan_cosine_and_empty_name_guard` | `REGRESSION_FAILED` | `REGRESSION_CHECKED` | Python IEEE-754 point check |
| `verify_traffic_counters.py` | `append_rate_no_int64_overflow` | `SAT_COUNTEREXAMPLE` | `PROVED_UNSAT` | Z3 SMT |
| `verify_traffic_counters.py` | `counter_reset_zero_delta_bitvec64` | `PROVED_UNSAT` | `PROVED_UNSAT` | Z3 BitVec(64) |
| `verify_traffic_counters.py` | `reconcile_share_no_uint64_underflow` | `SAT_COUNTEREXAMPLE` | `PROVED_UNSAT` | Z3 BitVec(64) |
| `verify_traffic_counters.py` | `backward_clock_step_sets_gap_detected` | `SAT_COUNTEREXAMPLE` | `PROVED_UNSAT` | Z3 SMT |
| `verify_traffic_counters.py` | `round4_no_signed_int_overflow` | `SAT_COUNTEREXAMPLE` | `PROVED_UNSAT` | Z3 SMT |
| `verify_traffic_counters.py` | `live_rate_dt_strictly_positive` | `PROVED_UNSAT` | `PROVED_UNSAT` | Z3 SMT |
| `verify_traffic_counters.py` | `ieee754_nan_dt_and_reconcile_witness` | `REGRESSION_FAILED` | `REGRESSION_CHECKED` | Python IEEE-754 point check |
| `test_props_mcp_aiassets.py` | 8 property tests (MCP live catalog + float/uint64/recall) | N/A | `FUZZED_ZERO_VIOLATIONS` (8/8 passed) | Hypothesis + pytest |
| Native Go tests | `internal/aiassets`, `internal/mcp`, `internal/traffic`, `TestArch` | N/A | PASS | `go test -count=1` |

---

## 4. Explicit Assumptions & Unverified Boundaries

### Explicit Assumptions
- **AI-Assets Recall**:
  - `semScores` and `lexScores` are unit-clamped to `[0, 1]` via `sanitizeUnitScore` before ranking and fusion; RRF constant `k = 20`, hybrid weights `(0.58, 0.27, 0.15)`, rerank deltas `(+0.16, +0.05/-0.10, +0.05)`.
  - SymPy BM25 proof assumes positive parameters `c > 0`, `dl > 0`, `avgdl > 0`, `k1 = 1.2`, `b = 0.75`.
- **Traffic Counters**:
  - `tx, prev_tx, rx, prev_rx` are 64-bit unsigned integers (`uint64`); `dt` is finite IEEE-754 `float64`.
  - `appendRate` returning `nil` on gap (`dt > 6` or `dt < 0.2`) or counter rollback (`cur < prev`) is an intentional contract verified by `agent/monitor_test.go`.
  - `round4` Z3 proof bounds `v_mbps <= 1,000,000` (1 Tbps); IEEE-754 `float64` avoids overflow up to `~1.8e304`.
- **MCP Scope & Dispatch**:
  - Authentication middleware (`auth.DecisionFromContext`) enforces valid token lookup and non-revoked tokens before `mcp.Server.ServeHTTP` executes.

### Unverified Boundaries
- **Cross-Language Model-to-Code Equivalence**: Z3/SymPy/Hypothesis formulas are written in Python mirroring Go production code (except `test_props_mcp_aiassets.py`, which parses `tools_catalog.go` and `spoke_tools.go` directly). Semantic equivalence is backed by welding every discovered counterexample into native Go tests (`ai_assets_recall_vf_test.go`, `vf_guards_test.go`, `traffic_vf_counters_test.go`), not by a Go-to-SMT transpiler.
- **Empirical Recall Quality**: Semantic relevance (`Recall@k`, `NDCG`) of `bge-m3` embeddings and bilingual synonym clusters on real user queries is empirical (EDD layer, not provable by Z3).
- **Concurrency & Persistence**: Go data races under high concurrent `RecallAIAssets` / `RecordConnections` / `ServeHTTP` load require `go test -race`; disk durability (`fsync`, SQLite WAL) and OS network timeouts are outside SMT scope.
- **Backend Enforcement Beyond MCP Dispatch**: Host-level ACLs (`AllowedHosts`), command allowlists, and tier-0 hardware guards inside `aiBackend` / `registry` / Spoke daemons are verified by their own packages/waves rather than inside `agent/internal/mcp`.

---

## 5. Feedback & Friction Notes on `verification-first` (v1.2.0 / v1.3.0) for the Skill-Iteration Agent

1. **Add a Z3 Python Pitfall Warning (`Real("0.58")` vs `RealVal("0.58")`) to `references/patterns.md`**:
   - This is the single easiest silent bug when writing Z3 Python specs: `Real("0.58")` creates a free variable named `"0.58"`, not the constant `0.58`! When checking v1 (expecting `SAT`), a free `"0.58"` produces a bogus `SAT` model and can trick an engineer who only inspects `verdict == "SAT_COUNTEREXAMPLE"` without reading the model. Suggest adding a 2-line lint/pitfall rule: *"Always use `RealVal(...)` / `IntVal(...)` / `BitVecVal(...)` for numeric constants, and always inspect the printed Z3 model variables to confirm no literal string leaked as a free variable."*
2. **Add `SYMBOLIC_PROVED` (SymPy) to the Official Verdict Tier Enum in `SKILL.md`**:
   - `SKILL.md` lists SymPy in the Tool-Selection Matrix, yet the Evidence-Level Honesty section only defines `PROVED_UNSAT`, `PROVED_LEAN`, `MODEL_CHECKED_EXHAUSTIVE`, `FUZZED_ZERO_VIOLATIONS`, and `REGRESSION_CHECKED`. Adding an explicit `SYMBOLIC_PROVED` tier (with requirement to print the simplified symbolic expression / derivative + assumptions) avoids ad-hoc naming across agents.
3. **Cross-Language Go + Hypothesis Friction (Live Source Parsing Pattern)**:
   - For Go repos, `SKILL.md` says Hypothesis can't directly import Go functions and advises welding counterexamples into `go test`. A great middle-ground pattern we discovered here is **parsing declarative Go registries directly in Python** (e.g., `tools_catalog.go` + `spoke_tools.go` in `test_props_mcp_aiassets.py`) so Hypothesis tests the **live** 84-tool Go catalog rather than a stale hardcoded list. Worth documenting in `SKILL.md` under "Prevent Spec-to-Code Drift"!
4. **Shared Venv Discovery When Running `pytest` Directly**:
   - Even with `PATH="$HOME/.elan/bin:$HOME/.local/bin:/opt/homebrew/bin:$PATH"`, bare `pytest` is not on `PATH` because it lives inside `~/.gemini/antigravity/scratch/verify-lab/.venv/bin/pytest`. Either adding a `verify-first python` / `verify-first pytest` subcommand or symlinking/documenting the shared venv path in `SKILL.md` CLI Quick Reference saves every agent from hunting for the venv path.
