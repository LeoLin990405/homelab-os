#!/usr/bin/env python3
"""Z3 SMT formal verifier for Wave 7: Autonomous Tidal Nightly Compute Gate.

Follows verification-first v2.0.0:
  - Explicit solver timeout: s.set("timeout", 10000)
  - Strict verdict taxonomy: PROVED_UNSAT ONLY when res == unsat; unknown -> SOLVER_UNKNOWN
"""

from __future__ import annotations

import argparse
import sys
from z3 import And, Bool, If, Not, Or, Real, RealVal, Solver, sat, unsat


def check_tidal_gate_safety(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    ac_power = Bool("ac_power")
    currently_running = Bool("currently_running")
    hdd_window = Bool("hdd_window")
    idle_sec = Real("idle_sec")
    temp_c = Real("temp_c")
    load1 = Real("load1")

    s.add(idle_sec >= RealVal("0.0"), idle_sec <= RealVal("86400.0"))
    s.add(temp_c >= RealVal("0.0"), temp_c <= RealVal("115.0"))
    s.add(load1 >= RealVal("0.0"), load1 <= RealVal("64.0"))

    if mode == "v1":
        # Buggy v1: starts batch work purely by idle time, ignoring battery, thermal ceiling & HDD eco window!
        admit = idle_sec >= RealVal("300.0")
        allow_hdd_sweep = admit
    else:
        # Verified v2: exact algebraic mirror of evaluate_tidal_gate()
        admit = And(
            ac_power,
            idle_sec >= RealVal("600.0"),
            If(
                currently_running,
                temp_c < RealVal("72.0"),
                And(temp_c < RealVal("68.0"), load1 < RealVal("4.0")),
            ),
        )
        allow_hdd_sweep = And(admit, hdd_window)

    violation = Or(
        # T1: Battery power must never admit heavy tidal work
        And(Not(ac_power), admit),
        # T2: Active user (idle < 600s) must never admit or continue tidal work
        And(idle_sec < RealVal("600.0"), admit),
        # T3: Overheated host must never start (>=68C) or continue (>=72C)
        And(Not(currently_running), temp_c >= RealVal("68.0"), admit),
        And(currently_running, temp_c >= RealVal("72.0"), admit),
        # T4: Busy host (load >= 4.0) must never start new tidal work
        And(Not(currently_running), load1 >= RealVal("4.0"), admit),
        # T5: HDD archive sweep forbidden outside maintenance window
        And(Not(hdd_window), allow_hdd_sweep),
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "T1-T5 proved: battery, user-idle, thermal (68C/72C), load (<4.0), and HDD-eco guards airtight"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", (
            f"Tidal safety breach: ac={m[ac_power]} idle={m[idle_sec]} temp={m[temp_c]} "
            f"load={m[load1]} running={m[currently_running]} hdd_win={m[hdd_window]}"
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = parser.parse_args()
    tier, detail = check_tidal_gate_safety(args.mode)
    print(f"[{tier}] tidal_gate_safety ({args.mode}): {detail}")
    return 0 if tier == "PROVED_UNSAT" else 1


if __name__ == "__main__":
    sys.exit(main())
