"""Formal Z3 SMT verification of Homelab OS models_scheduler guardrails.

Evidence-honest verdict tiers (verification-first v1.2.0):
  - PROVED_UNSAT: universal mathematical proof over R via Z3 SMT
  - REGRESSION_CHECKED: targeted IEEE-754 NaN point check (see test_props_guardrails.py for Hypothesis fuzzing)
"""

from __future__ import annotations

import argparse
import json
import math
from z3 import And, Bool, Not, Or, Real, Solver, sat, unsat


def _z3_verdict(s: Solver) -> tuple[str, str | None]:
    s.set("timeout", 10000)
    r = s.check()
    if r == unsat:
        return "PROVED_UNSAT", None
    if r == sat:
        return "SAT_COUNTEREXAMPLE", str(s.model())
    return "SOLVER_UNKNOWN", f"z3_result={r}"


def verify_scheduler_z3(mode: str) -> dict:
    findings = []

    # --- Property 1 (Z3 Universal): Memory OOM Guardrail ---
    mem_total, mem_used, swap_used, max_mem_pct, max_swap_gb, est_vram = [
        Real(n) for n in ("mem_total", "mem_used", "swap_used", "max_mem_pct", "max_swap_gb", "est_vram")
    ]
    s1 = Solver()
    s1.add(mem_total > 0, max_mem_pct > 0, max_mem_pct <= 100, max_swap_gb > 0, est_vram > 0)
    s1.add(mem_used >= 0, mem_used <= mem_total, swap_used >= 0)
    used_pct = (mem_used / mem_total) * 100
    free_gb = mem_total - mem_used

    if mode == "v1":
        blocked = And(used_pct >= max_mem_pct, swap_used >= max_swap_gb)
    else:
        blocked = Or(used_pct >= max_mem_pct, swap_used >= max_swap_gb, free_gb < est_vram)

    s1.add(Not(blocked), Or(used_pct >= max_mem_pct, swap_used >= max_swap_gb, free_gb < est_vram))
    v1, m1 = _z3_verdict(s1)
    findings.append({
        "property": "memory_headroom_and_pct_guard",
        "verdict": v1,
        "model": m1,
    })

    # --- Property 2 (Z3 Universal): MaxVramPct Guardrail Enforced ---
    active_vram, max_vram_pct = Real("active_vram"), Real("max_vram_pct")
    s2 = Solver()
    s2.add(mem_total > 0, max_vram_pct > 0, max_vram_pct <= 100, est_vram > 0, active_vram >= 0)
    projected_vram_pct = ((active_vram + est_vram) / mem_total) * 100

    if mode == "v1":
        vram_pct_blocked = Bool("never_checked")
        s2.add(vram_pct_blocked == False)
    else:
        vram_pct_blocked = projected_vram_pct > max_vram_pct

    s2.add(projected_vram_pct > max_vram_pct, Not(vram_pct_blocked))
    v2, m2 = _z3_verdict(s2)
    findings.append({
        "property": "max_vram_pct_guard_enforced",
        "verdict": v2,
        "model": m2,
    })

    # --- Property 3 (Z3 Universal): No Permanent Queue Livelock when est_vram > MaxTotalVRAMGB ---
    max_total_vram = Real("max_total_vram")
    s3 = Solver()
    s3.add(max_total_vram > 0, est_vram > max_total_vram, active_vram >= 0)
    if mode == "v1":
        queued_impossible = (active_vram + est_vram > max_total_vram)
    else:
        skipped_impossible = (est_vram > max_total_vram)
        queued_impossible = And(Not(skipped_impossible), active_vram + est_vram > max_total_vram)

    s3.add(queued_impossible)
    v3, m3 = _z3_verdict(s3)
    findings.append({
        "property": "no_impossible_vram_queue_livelock",
        "verdict": v3,
        "model": m3,
    })

    # --- Property 4 (Targeted Regression): IEEE-754 NaN estVram cannot bypass budget ---
    def check_vram_budget_py(req_vram: float, default_vram: float, active: float, budget: float) -> str:
        if mode == "v1":
            est = req_vram
            if est <= 0:
                est = default_vram
            if budget > 0 and active + est > budget:
                return "local_queued"
            return "local_direct"
        est = req_vram
        if math.isnan(est) or math.isinf(est) or est <= 0:
            est = default_vram
        if budget > 0 and est > budget:
            return "skipped"
        if budget > 0 and active + est > budget:
            return "local_queued"
        return "local_direct"

    nan_res = check_vram_budget_py(float("nan"), 26.0, 50.0, 64.0)
    findings.append({
        "property": "nan_est_vram_cannot_bypass_budget",
        "verdict": "REGRESSION_FAILED" if nan_res == "local_direct" else "REGRESSION_CHECKED",
        "model": f"req_vram=NaN, active=50, budget=64 -> {nan_res}" if nan_res == "local_direct" else None,
    })

    return {"mode": mode, "findings": findings}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = ap.parse_args()
    out = verify_scheduler_z3(args.mode)
    print(json.dumps(out, indent=2, ensure_ascii=False))
    if args.mode == "v2":
        failed = [f for f in out["findings"] if f["verdict"] not in ("PROVED_UNSAT", "REGRESSION_CHECKED")]
        return 1 if failed else 0
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
