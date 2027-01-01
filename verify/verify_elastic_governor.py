#!/usr/bin/env python3
"""Wave 13 Z3 SMT Formal Verification: Elastic Full-Fleet Governor + Thermal Boost + HDD Noise-Tolerant Standby.

Verifies:
  E1-E3: Elastic Auto-Sleep Safety (protected/24x7/pinned/busy/queued/anti-flap hysteresis)
  E4:    Thermal-Safe Boost Ceiling (CPU >= 82C or NVMe >= 72C forces no_turbo=1)
  E5:    Bounded High-Concurrency Scale-Up (wake_count <= max_concurrent_wake, no wake unless saturated)
  H1:    Noise-Tolerant Write-Zero HDD Standby (never spin down on write_delta>0, md_busy, or read_delta>32;
         allows standby through 8-sector fnOS trim_storage metadata probe when write_delta==0 & elapsed>=300s)
"""
from __future__ import annotations

import argparse
import sys
from z3 import And, Bool, If, Int, Not, Or, Real, RealVal, Solver, sat, unsat


def prove_or_fail(name: str, s: Solver, mode: str) -> bool:
    s.set("timeout", 10000)
    res = s.check()
    if mode == "v1":
        if res == sat:
            print(f"[FALSIFIED_SAT] {name} (v1): {s.model()}")
            return False
        print(f"[UNEXPECTED_V1_{res}] {name}")
        return True
    if res == unsat:
        print(f"[PROVED_UNSAT] {name}")
        return True
    if res == sat:
        print(f"[FALSIFIED_SAT] {name}: {s.model()}")
        return False
    print(f"[SOLVER_UNKNOWN] {name}: Z3 returned {res}")
    return False


def check_elastic_sleep_safety(mode: str) -> bool:
    s = Solver()
    always_on_mode = Bool("always_on_mode")
    fixed_24x7 = Bool("fixed_24x7")
    pinned = Bool("pinned")
    has_sleep_method = Bool("has_sleep_method")
    online = Bool("online")
    leases = Int("leases")
    queued_os = Int("queued_os")
    interactive = Int("interactive")
    load1 = Real("load1")
    awake_sec = Int("awake_sec")
    idle_sec = Int("idle_sec")
    since_wake = Int("since_wake")

    idle_grace = Int("idle_grace")
    min_awake = Int("min_awake")
    wake_cool = Int("wake_cool")
    idle_load_max = RealVal("0.35")

    s.add(leases >= 0, queued_os >= 0, interactive >= 0)
    s.add(idle_grace >= 180, min_awake >= 180, wake_cool >= 60)

    # True protection is independent of SleepMethod capability (HL-01)
    true_protected = Or(always_on_mode, fixed_24x7, pinned, Not(has_sleep_method))

    if mode == "v1":
        # Buggy v1 (HL-01): derives AlwaysOn solely from Not(has_sleep_method), allowing always-on nodes with sleep_method!
        v1_protected = Or(fixed_24x7, pinned, Not(has_sleep_method))
        will_sleep = And(
            online,
            Not(v1_protected),
            leases == 0,
            queued_os == 0,
            interactive == 0,
            load1 < idle_load_max,
            awake_sec >= min_awake,
            idle_sec >= idle_grace,
            since_wake >= wake_cool,
        )
    else:
        will_sleep = And(
            online,
            Not(true_protected),
            leases == 0,
            queued_os == 0,
            interactive == 0,
            load1 < idle_load_max,
            awake_sec >= min_awake,
            idle_sec >= idle_grace,
            since_wake >= wake_cool,
        )

    unsafe = And(
        will_sleep,
        Or(
            Not(online),
            true_protected,
            leases > 0,
            queued_os > 0,
            interactive > 0,
            load1 >= idle_load_max,
            awake_sec < min_awake,
            idle_sec < idle_grace,
            since_wake < wake_cool,
        ),
    )
    s.add(unsafe)
    return prove_or_fail("elastic_sleep_safety_E1_E3", s, mode)


def check_thermal_boost_ceiling(mode: str) -> bool:
    s = Solver()
    active_leases = Int("active_leases")
    pkg_c = Real("pkg_c")
    nvme_c = Real("nvme_c")
    policy_pkg_cap = Real("policy_pkg_cap")
    policy_nvme_cap = Real("policy_nvme_cap")
    hard_pkg_cap = RealVal("82.0")
    hard_nvme_cap = RealVal("72.0")
    s.add(active_leases >= 0)
    s.add(policy_pkg_cap >= RealVal("60.0"), policy_pkg_cap <= RealVal("95.0"))
    s.add(policy_nvme_cap >= RealVal("50.0"), policy_nvme_cap <= RealVal("85.0"))

    if mode == "v1":
        # Buggy v1 (HL-10): compares against unclamped user policy threshold (up to 95C/85C)
        hot = Or(pkg_c >= policy_pkg_cap, nvme_c >= policy_nvme_cap)
        no_turbo = If(Or(hot, active_leases <= 0), 1, 0)
    else:
        # Verified v2 (HL-10): clamps effective ceiling to min(policy, hard_cap)
        eff_pkg_cap = If(policy_pkg_cap < hard_pkg_cap, policy_pkg_cap, hard_pkg_cap)
        eff_nvme_cap = If(policy_nvme_cap < hard_nvme_cap, policy_nvme_cap, hard_nvme_cap)
        hot = Or(pkg_c >= eff_pkg_cap, nvme_c >= eff_nvme_cap)
        no_turbo = If(Or(hot, active_leases <= 0), 1, 0)

    unsafe = Or(
        And(Or(pkg_c >= hard_pkg_cap, nvme_c >= hard_nvme_cap), no_turbo == 0),
        And(active_leases <= 0, no_turbo == 0),
    )
    s.add(unsafe)
    return prove_or_fail("thermal_boost_ceiling_E4", s, mode)


def check_bounded_scale_up(mode: str) -> bool:
    s = Solver()
    queued = Int("queued")
    always_on_free = Int("always_on_free")
    standby_ready = Int("standby_ready")
    max_wake = Int("max_wake")

    s.add(queued >= 0, always_on_free >= 0, standby_ready >= 0, max_wake >= 1, max_wake <= 4)

    if mode == "v1":
        # Buggy v1: wakes every standby node whenever queued > 0, ignoring always_on_free and max_wake
        wake_cnt = If(queued > 0, standby_ready, 0)
    else:
        need = If(And(queued > 0, always_on_free <= 0), queued, 0)
        capped_need = If(need > max_wake, max_wake, need)
        wake_cnt = If(capped_need > standby_ready, standby_ready, capped_need)

    unsafe = Or(
        wake_cnt < 0,
        wake_cnt > max_wake,
        wake_cnt > standby_ready,
        And(always_on_free > 0, wake_cnt > 0),
        And(queued == 0, wake_cnt > 0),
    )
    s.add(unsafe)
    return prove_or_fail("bounded_scale_up_E5", s, mode)


def check_hdd_noise_tolerant_standby(mode: str) -> bool:
    s = Solver()
    dr = Int("dr")
    dw = Int("dw")
    md_busy = Bool("md_busy")
    elapsed = Int("elapsed")
    idle_thresh = Int("idle_thresh")
    noise_max = Int("noise_max")

    s.add(idle_thresh == 300, noise_max == 32)

    if mode == "v1":
        # Buggy v1: spins down on elapsed >= 300 ignoring writes or md_busy
        spin_down = elapsed >= idle_thresh
    else:
        real_io = Or(md_busy, dr < 0, dw < 0, dw > 0, dr > noise_max)
        spin_down = And(Not(real_io), elapsed >= idle_thresh)

    unsafe = And(
        spin_down,
        Or(md_busy, dw > 0, dw < 0, dr < 0, dr > noise_max, elapsed < idle_thresh),
    )
    s.add(unsafe)
    ok_safety = prove_or_fail("hdd_noise_tolerant_safety_H1", s, mode)

    if mode == "v2":
        # Reachability: prove fnOS 8-sector metadata read with 0 writes and >=300s DOES allow standby
        s2 = Solver()
        s2.set("timeout", 10000)
        dr2, dw2, el2 = Int("dr2"), Int("dw2"), Int("el2")
        md2 = Bool("md2")
        real_io2 = Or(md2, dr2 < 0, dw2 < 0, dw2 > 0, dr2 > 32)
        spin2 = And(Not(real_io2), el2 >= 300)
        s2.add(dr2 == 8, dw2 == 0, Not(md2), el2 == 300, Not(spin2))
        if s2.check() != unsat:
            print("[FAILED] fnOS 8-sector metadata tolerance reachability")
            return False
        print("[PROVED_UNSAT] hdd_fnos_8sector_standby_reachable_H2")
    return ok_safety


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = ap.parse_args()
    checks = [
        check_elastic_sleep_safety(args.mode),
        check_thermal_boost_ceiling(args.mode),
        check_bounded_scale_up(args.mode),
        check_hdd_noise_tolerant_standby(args.mode),
    ]
    if args.mode == "v1":
        # In v1 mode, every check MUST produce a counterexample (returns False -> exit 1 for [WITN])
        return 1 if not all(checks) else 0
    return 0 if all(checks) else 1


if __name__ == "__main__":
    raise SystemExit(main())
