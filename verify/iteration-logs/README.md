# Homelab OS — Verification-First Iteration Logs & Skill-Evolution Handoff

This directory is the structured handoff package prepared for the **Skills-Iteration Agent** (evolving `~/.agents/skills/verification-first` from `v1.2.0` -> `v1.3.0` / `v1.4.0` and aligning SDD + Verification-First + TDD + EDD + AIDD).

## 1. Key Artifact & Log Locations

| Artifact | Absolute Path | Purpose |
|---|---|---|
| **Cross-Project VF Ledger** | `/Users/leo/.local/share/verification-first/ledger.jsonl` | Append-only JSONL ledger read by `verify-first review` |
| **Machine Verification Report** | `/Users/leo/.gemini/antigravity/scratch/homelab-os/verify/verification_report.json` | Latest `verify-first run` JSON report (Z3, SymPy, Hypothesis, Quint v1 witnesses + v2, TLA+ TLC) |
| **Feasible Solution Space Spec** | `/Users/leo/.gemini/antigravity/scratch/homelab-os/verify/spec.md` | Unified Hard/Bounded Invariants, Assumptions & Unverified Boundaries across Waves 1–4 |
| **Runner Config** | `/Users/leo/.gemini/antigravity/scratch/homelab-os/verify/vf.json` | `expect_fail` v1 witnesses, explicit Quint invariant lists, and v2 script args |
| **Wave 4 Log — Policy & ZBF** | `/Users/leo/.gemini/antigravity/scratch/homelab-os/verify/iteration-logs/wave4-policy-zbf.md` | 9 real bugs; TLC 2.21M gen / 30,780 distinct states (no `-deadlock`) |
| **Wave 4 Log — Compute & ActionBus** | `/Users/leo/.gemini/antigravity/scratch/homelab-os/verify/iteration-logs/wave4-compute-ops.md` | 10 real bugs; TLC 421K gen / 53,220 distinct states (no `-deadlock`) |
| **Wave 4 Log — DNS, Bridge, Registry & Incidents** | `/Users/leo/.gemini/antigravity/scratch/homelab-os/verify/iteration-logs/wave4-dns-bridge-store.md` | 10 real bugs; Quint `witnessNoRecovery` reachability proof |
| **Wave 4 Log — AI-Assets, MCP & Traffic** | `/Users/leo/.gemini/antigravity/scratch/homelab-os/verify/iteration-logs/wave4-ai-mcp-traffic.md` | 11 real bugs; SymPy BM25 proof + live 84-tool Go MCP catalog fuzzing |

## 2. Cumulative Real-Bug Yield (Waves 1–4)

- **Wave 1** (`6d60235`): **11 real bugs** — `models_scheduler.go` (4), `~/bin/homelab-cooler` (3 + 2 mid-fix CEGIS catches), `validate.go` / `models_actions.go` (4 + 1 mid-fix `pts/0` slash catch).
- **Wave 2** (`12d32a7` + `Conductor-dev@8e9708cf5`): **7 real bugs** — `sa-gpu-lease`/`gpu-arbiter.mjs` (4), `safeops/journal.go` (1), `guardian/guardian.go` (1), `autopilot/cycle.go` (1).
- **Wave 3 (`v1.2.0` Self-Audit)** (`08b93e4` + `Conductor-dev@3841e21f2`): **4 real bugs** — `gpu-arbiter.mjs` 2-breaker TOCTOU + residual-VRAM starvation (2), `validate.go` Windows drive-letter colon truncation (1), `auth/session.go` unbounded `rateBuckets` DoS (1).
- **Wave 4 (6-Member Parallel Swarm)**: **40 real bugs** across `internal/policy` (9), `compute_scheduler` + `actionbus` + `internal/ops` (10), `dnsrewrite` + `bridge` + `registry` + `incidents` (10), and `aiassets` + `mcp` + `traffic` (11).
- **Total**: **62 real production bugs** found in codebases whose existing unit test suites were 100% green before formal verification!

## 3. Top Actionable Recommendations for `verification-first` Skill Iteration (`v1.3+`)

Synthesized directly from the 4 Wave 4 logs and `vf-auditor`'s cross-cutting audit:

1. **Z3 Python Soundness & Performance Guardrails**:
   - Require `s.set("timeout", 10000)` and explicit `if res == unsat: "PROVED_UNSAT" elif res == sat: "SAT_COUNTEREXAMPLE" else: "SOLVER_UNKNOWN"` — **ban** `else "PROVED_UNSAT"` (which silently turns `unknown` timeouts into fake proofs!).
   - Warn against `Real("0.58")` (creates an unconstrained symbolic variable named `"0.58"`!) vs `RealVal("0.58")` (true rational constant `58/100`).
   - Warn against `BitVec(64)` `UDiv` UNSAT bit-blasting hangs; recommend `Int` + explicit `wrap_i64` / `wrap_u64` modular helper for integer overflow/underflow proofs.
2. **Expanded Verdict Taxonomy & Anti-Tautology Patterns**:
   - Add `SYMBOLIC_PROVED` as an official verdict tier for SymPy algebraic/calculus proofs (distinct from `PROVED_UNSAT` / `PROVED_LEAN`).
   - Ban derived "synced" booleans (`*Synced`, `appliedOK`) in Quint/TLA+; require modeling concrete subsystem state values (`zbfKernelKey`, `preLightCount` vs `bfLightCount`).
   - Document **Quint Reachability Witnesses** (e.g., `val witnessNoRecovery = not(recovered)` expected to FAIL) so specs prove liveness/recovery is actually reachable and not vacuously satisfied by deadlocked transitions.
   - Document **TLC `N_actors + 1` Finite Fresh-Token (`FreshLease`)** pattern so lease/lock specs stay finite AND deadlock-free without passing `-deadlock`.
3. **Cross-Language Go/Rust/TS Welding & False-Positive Pruning**:
   - Require **TDD-Red verification on live unmodified source code** for every counterexample emitted by a cross-language Z3/Quint model before fixing (Wave 4 `wf-dns-bridge-store` proved this eliminated a false-positive `StepSec == 0` abstraction artifact!).
   - Document **Live Declarative Catalog Parsing** in Hypothesis (parsing Go source structs/maps like `mcp/tools_catalog.go`'s 84 tools directly from Python to prevent catalog drift).
4. **Parallel Multi-Agent Swarm Mode + CLI Ergonomics**:
   - Add a brief "Multi-Agent Swarm Wave Mode" section: authors write disjoint `verify/*` specs + `verify/iteration-logs/<slice>.md` in isolated worktrees without touching shared `verify/vf.json` or `verify/spec.md`; coordinator merges and updates shared files once `vf-auditor` approves.
   - Expose `verify-first python` / `verify-first pytest` (or document the shared venv path explicitly in `SKILL.md`), add support in `vf.py` for per-file `expect_fail_invariants` (so reachability witnesses like `witnessNoRecovery` can live alongside passing invariants cleanly), and align `SKILL.md` frontmatter `version` with section headings.
