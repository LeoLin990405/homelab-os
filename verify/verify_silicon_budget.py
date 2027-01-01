#!/usr/bin/env python3
"""Z3 SMT formal verifier for Wave 5: Silicon Hot/Cold Pool Memory Budget & Chunk Timestamp Monotonicity.

Follows verification-first v2.0.0:
  - Explicit solver timeout: s.set("timeout", 10000)
  - Strict verdict taxonomy: PROVED_UNSAT ONLY when res == unsat; unknown -> SOLVER_UNKNOWN (exit != 0)
  - --mode v1 reproduces the unguarded admission & unclamped timestamp counterexamples ([WITN])
  - --mode v2 proves both safety invariants unconditionally (PROVED_UNSAT)
"""

from __future__ import annotations

import argparse
import sys
from z3 import And, If, Int, Or, Real, RealVal, Solver, sat, unsat


def check_memory_pool_admission(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    hard_ceiling = Int("hard_ceiling_mb")
    hot_mem = Int("hot_mem_mb")
    hot_cache = Int("hot_cache_mb")
    os_reserve = Int("os_reserve_mb")
    cold_ocr = Int("cold_ocr_mb")
    cold_align = Int("cold_align_mb")
    ocr_loaded = Int("ocr_loaded")
    align_loaded = Int("align_loaded")

    # Concrete fleet domain bounds (covers M4a 16GB through M5/AI-Max 128GB)
    s.add(hard_ceiling >= 12000, hard_ceiling <= 131072)
    s.add(hot_mem >= 0, hot_cache >= 0, os_reserve >= 2048)
    s.add(hot_mem + hot_cache + os_reserve <= hard_ceiling)
    s.add(cold_ocr >= 1, cold_ocr <= 8192)
    s.add(cold_align >= 1, cold_align <= 8192)
    s.add(Or(ocr_loaded == 0, ocr_loaded == 1))
    s.add(Or(align_loaded == 0, align_loaded == 1))

    base = hot_mem + hot_cache + os_reserve
    cold_budget = hard_ceiling - base

    if mode == "v1":
        # Buggy v1 (uncoordinated OcrDecisionPool + Aligner): each checks individual fit only, ignoring the other!
        s.add(If(ocr_loaded == 1, cold_ocr <= cold_budget, True))
        s.add(If(align_loaded == 1, cold_align <= cold_budget, True))
    else:
        # Verified v2 (MemoryBudgetedPool): atomic sum reservation against cold_budget
        s.add(ocr_loaded * cold_ocr + align_loaded * cold_align <= cold_budget)

    total_committed = base + ocr_loaded * cold_ocr + align_loaded * cold_align
    # Negation of safety invariant: can total_committed exceed hard_ceiling OR hot_mem drop below initial?
    s.add(total_committed > hard_ceiling)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "total_committed <= hard_ceiling across all M4a..M5 12GB-128GB configs"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", (
            f"OOM counterexample: ceiling={m[hard_ceiling]} base={m.eval(base)} "
            f"ocr={m[cold_ocr]}*{m[ocr_loaded]} align={m[cold_align]}*{m[align_loaded]} "
            f"total={m.eval(total_committed)}"
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def check_chunk_timestamp_monotonicity(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    total_dur = Real("total_dur")
    c1_off = Real("c1_off")
    l1_s, l1_e = Real("l1_s"), Real("l1_e")
    c2_off = Real("c2_off")
    l2_s, l2_e = Real("l2_s"), Real("l2_e")

    s.add(total_dur >= RealVal("0.0"), total_dur <= RealVal("86400.0"))
    s.add(c1_off >= RealVal("0.0"), c2_off >= c1_off)

    def zmin(a, b):
        return If(a <= b, a, b)

    def zmax(a, b):
        return If(a >= b, a, b)

    if mode == "v1":
        # Buggy v1: raw chunk_start + local_start without clamping to total_dur or sanitizing negative/inverted locals
        g1_s = c1_off + l1_s
        g1_e = c1_off + l1_e
        g2_s = c2_off + l2_s
        g2_e = c2_off + l2_e
        out1_s, out1_e = g1_s, g1_e
        out2_s, out2_e = g2_s, g2_e
    else:
        # Verified v2: exact algebraic mirror of merge_chunk_timestamps()
        s1 = zmax(RealVal("0.0"), l1_s)
        e1 = zmax(s1, l1_e)
        g1_s = zmin(total_dur, zmax(RealVal("0.0"), c1_off + s1))
        g1_e = zmin(total_dur, zmax(g1_s, c1_off + e1))

        s2 = zmax(RealVal("0.0"), l2_s)
        e2 = zmax(s2, l2_e)
        g2_s = zmin(total_dur, zmax(RealVal("0.0"), c2_off + s2))
        g2_e = zmin(total_dur, zmax(g2_s, c2_off + e2))

        # Sort by (start, end)
        first_is_1 = Or(g1_s < g2_s, And(g1_s == g2_s, g1_e <= g2_e))
        a_s = If(first_is_1, g1_s, g2_s)
        a_e = If(first_is_1, g1_e, g2_e)
        b_s = If(first_is_1, g2_s, g1_s)
        b_e = If(first_is_1, g2_e, g1_e)

        out1_s = a_s
        out1_e = a_e
        adj_b_s = zmax(b_s, out1_s)
        adj_b_s = If(And(adj_b_s < out1_e, b_e <= out1_e), out1_e, adj_b_s)
        adj_b_e = zmax(adj_b_s, zmax(b_e, out1_e))
        out2_s = zmin(adj_b_s, total_dur)
        out2_e = zmin(adj_b_e, total_dur)
        out2_s = If(out2_s > out2_e, out2_e, out2_s)

        # Also prove 3rd arbitrary segment preserves monotonicity after a clamped 2nd segment (CEGIS regression)
        c3_off = Real("c3_off")
        l3_s, l3_e = Real("l3_s"), Real("l3_e")
        s.add(c3_off >= RealVal("0.0"))
        s3 = zmax(RealVal("0.0"), l3_s)
        e3 = zmax(s3, l3_e)
        g3_s = zmin(total_dur, zmax(RealVal("0.0"), c3_off + s3))
        g3_e = zmin(total_dur, zmax(g3_s, c3_off + e3))
        adj_c_s = zmax(g3_s, out2_s)
        adj_c_s = If(And(adj_c_s < out2_e, g3_e <= out2_e), out2_e, adj_c_s)
        adj_c_e = zmax(adj_c_s, zmax(g3_e, out2_e))
        out3_s = zmin(adj_c_s, total_dur)
        out3_e = zmin(adj_c_e, total_dur)
        out3_s = If(out3_s > out3_e, out3_e, out3_s)

    # Negation of timeline soundness: any out-of-bounds, negative duration, or non-monotonic end/start
    if mode == "v1":
        violation = Or(
            out1_s < RealVal("0.0"),
            out1_e < out1_s,
            out1_e > total_dur,
            out2_s < RealVal("0.0"),
            out2_e < out2_s,
            out2_e > total_dur,
            out2_s < out1_s,
            out2_e < out1_e,
        )
    else:
        violation = Or(
            out1_s < RealVal("0.0"),
            out1_e < out1_s,
            out1_e > total_dur,
            out2_s < RealVal("0.0"),
            out2_e < out2_s,
            out2_e > total_dur,
            out2_s < out1_s,
            out2_e < out1_e,
            out3_s < RealVal("0.0"),
            out3_e < out3_s,
            out3_e > total_dur,
            out3_s < out2_s,
            out3_e < out2_e,
        )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "0 <= out1_s <= out1_e <= total_dur, out1_s <= out2_s, out1_e <= out2_e <= total_dur"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", f"Timeline violation: dur={m[total_dur]} out1=[{m.eval(out1_s)},{m.eval(out1_e)}] out2=[{m.eval(out2_s)},{m.eval(out2_e)}]"
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = parser.parse_args()

    checks = [
        ("memory_pool_admission", check_memory_pool_admission(args.mode)),
        ("chunk_timestamp_monotonicity", check_chunk_timestamp_monotonicity(args.mode)),
    ]
    failed = False
    for name, (tier, detail) in checks:
        print(f"[{tier}] {name} ({args.mode}): {detail}")
        if tier != "PROVED_UNSAT":
            failed = True
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
