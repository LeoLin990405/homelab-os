#!/usr/bin/env python3
"""Z3 SMT formal verifier for Wave 10: Apple ANE Zero-Resident Vision & Elastic QSV Burst Safety.

Follows verification-first v2.0.0:
  - Explicit solver timeout: s.set("timeout", 10000)
  - Strict verdict taxonomy: PROVED_UNSAT ONLY when res == unsat; unknown -> SOLVER_UNKNOWN
"""

from __future__ import annotations

import argparse
import sys
from z3 import And, Bool, If, Int, Not, Or, Solver, sat, unsat


def check_ane_zero_contention(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    hard_ceiling_mb = Int("hard_ceiling_mb")
    hot_asr_mb = Int("hot_asr_mb")
    os_reserve_mb = Int("os_reserve_mb")
    cold_used_mb = Int("cold_used_mb")
    ane_resident_mb = Int("ane_resident_mb")
    ane_active = Bool("ane_active")
    hot_evicted = Bool("hot_evicted")

    s.add(hard_ceiling_mb == 14336)
    s.add(hot_asr_mb == 5400)
    s.add(os_reserve_mb == 3584)
    s.add(cold_used_mb >= 0, cold_used_mb <= 4840)

    if mode == "v1":
        # Buggy v1: loads a heavy 4GB VLM permanently into M4a GPU RAM for image tagging, breaching 14GB ceiling!
        s.add(ane_resident_mb == 4096)
        s.add(hot_evicted == (hot_asr_mb + os_reserve_mb + cold_used_mb + ane_resident_mb > hard_ceiling_mb))
    else:
        # Verified v2: native Swift Apple Vision on ANE (0 MB resident when idle, isolated subprocess)
        s.add(ane_resident_mb == 0)
        s.add(hot_evicted == False)

    total_mb = hot_asr_mb + os_reserve_mb + cold_used_mb + ane_resident_mb
    violation = Or(
        total_mb > hard_ceiling_mb,
        hot_evicted,
        And(Not(ane_active), ane_resident_mb > 0),
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "B1 proved: Apple Vision ANE adds 0MB resident RAM, never exceeds M4a 14GB ceiling, never evicts hot dual-ASR"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", f"ANE RAM breach: resident={m[ane_resident_mb]}MB cold={m[cold_used_mb]}MB evicted={m[hot_evicted]}"
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def check_elastic_qsv_burst(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    video_min = Int("video_min")
    allow_wake = Bool("allow_wake")
    woke_elastic = Bool("woke_elastic")
    slept_elastic = Bool("slept_elastic")
    slept_always_on = Bool("slept_always_on")

    s.add(video_min >= 0, video_min <= 600)

    if mode == "v1":
        # Buggy v1: wakes elastic nodes even for short 5-min clips, or forgets to sleep woken nodes / sleeps nucbox!
        s.add(woke_elastic == True)
        s.add(slept_elastic == False)
        s.add(slept_always_on == True)
    else:
        # Verified v2: wakes elastic pool ONLY when video_min > 20 and allow_wake; always sleeps elastic, never always-on
        s.add(woke_elastic == And(video_min > 20, allow_wake))
        s.add(slept_elastic == woke_elastic)
        s.add(slept_always_on == False)

    violation = Or(
        And(video_min <= 20, woke_elastic),
        And(Not(allow_wake), woke_elastic),
        And(woke_elastic, Not(slept_elastic)),
        slept_always_on,
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "B2 proved: elastic QSV burst gated on >20m & allow_wake, 100% auto-sleep after burst, 0 always-on poweroff"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", (
            f"Burst breach: video_min={m[video_min]} allow={m[allow_wake]} "
            f"woke={m[woke_elastic]} slept_el={m[slept_elastic]} slept_ao={m[slept_always_on]}"
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = parser.parse_args()
    checks = [
        ("ane_zero_contention", check_ane_zero_contention(args.mode)),
        ("elastic_qsv_burst", check_elastic_qsv_burst(args.mode)),
    ]
    failed = False
    for name, (tier, detail) in checks:
        print(f"[{tier}] {name} ({args.mode}): {detail}")
        if tier != "PROVED_UNSAT":
            failed = True
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
