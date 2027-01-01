#!/usr/bin/env python3
"""Z3 SMT formal verifier for Wave 6: Fleet Hardware Tuning Safety & Zero-Copy Media Routing.

Follows verification-first v2.0.0:
  - Explicit solver timeout: s.set("timeout", 10000)
  - Strict verdict taxonomy: PROVED_UNSAT ONLY when res == unsat; unknown -> SOLVER_UNKNOWN
  - --mode v1 reproduces unsafe role/HDD/routing counterexamples ([WITN])
  - --mode v2 proves every fleet safety & zero-copy routing invariant (PROVED_UNSAT)
"""

from __future__ import annotations

import argparse
import sys
from z3 import And, Bool, If, Int, Not, Or, Real, RealVal, Solver, sat, unsat


def check_fleet_tuning_safety(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    # Roles: 0=all_flash, 1=hdd_eco, 2=gateway, 3=portable_laptop, 4=readonly_vendor
    role = Int("role")
    is_rotational = Bool("is_rotational")
    allow_mutate = Bool("allow_mutate")
    swappiness = Int("swappiness")
    dirty_wb = Int("dirty_wb")
    laptop_mode = Int("laptop_mode")
    rmem_max = Int("rmem_max")
    hdparm_code = Int("hdparm_code")
    bat_thresh = Int("bat_thresh")

    s.add(role >= 0, role <= 4)
    # Role -> rotational disk relationship
    s.add(If(role == 0, Not(is_rotational), True))
    s.add(If(role == 1, is_rotational, True))

    if mode == "v1":
        # Buggy v1 (unoptimized defaults observed across flash/ha500/xiaobao/n100):
        # dirty_wb=500, laptop_mode=0 on HDD NAS, swappiness=60 on all-flash & gateway!
        s.add(swappiness == If(role == 0, 60, If(role == 2, 60, 10)))
        s.add(dirty_wb == 500)
        s.add(laptop_mode == 0)
        s.add(rmem_max == 212992)
        s.add(hdparm_code == If(role == 1, 12, 0))  # 12 = 60s aggressive head-parking wear!
        s.add(allow_mutate == True)
        s.add(bat_thresh == 100)
    else:
        # Verified v2 (exact mirror of ROLE_PROFILES in scripts/homelab_fleet_tune.py)
        s.add(allow_mutate == Or(role == 0, role == 1, role == 2))
        s.add(swappiness == If(role == 0, 10, If(role == 1, 60, If(role == 2, 10, If(role == 3, 100, 1)))))
        s.add(dirty_wb == If(role == 1, 6000, If(role == 4, 500, 1500)))
        s.add(laptop_mode == If(role == 1, 5, 0))
        s.add(rmem_max == If(role == 4, 4194304, 16777216))
        s.add(hdparm_code == If(role == 1, 120, 0))
        s.add(bat_thresh == If(role == 3, 80, 0))

    # Negation of Fleet Safety Invariants:
    violation = Or(
        # I1: all_flash must have low swappiness (<= 15) and NEVER apply hdparm standby to NVMe
        And(role == 0, Or(swappiness > 15, hdparm_code != 0)),
        # I2: hdd_eco must coalesce dirty writeback (>= 3000cs), enable laptop_mode, and use safe hdparm [60, 240]
        And(role == 1, Or(dirty_wb < 3000, laptop_mode < 1, hdparm_code < 60, hdparm_code > 240)),
        # I3: gateway must keep swappiness <= 20 and socket buffers in [4MB, 32MB]
        And(role == 2, Or(swappiness > 20, rmem_max < 4194304, rmem_max > 33554432)),
        # I4: portable_laptop must guard battery charge threshold in [60, 85] and not mutate kernel blindly
        And(role == 3, Or(bat_thresh < 60, bat_thresh > 85, allow_mutate)),
        # I5: readonly_vendor (Q2C / Xiaoma unstable) must NEVER allow kernel mutation
        And(role == 4, allow_mutate),
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "all 5 hardware roles satisfy endurance, HDD eco, gateway buffer, battery & readonly guards"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", (
            f"Unsafe tuning counterexample: role={m[role]} swap={m[swappiness]} "
            f"dirty_wb={m[dirty_wb]} laptop={m[laptop_mode]} hdparm={m[hdparm_code]} mutate={m[allow_mutate]}"
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def check_zerocopy_media_router(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    on_flash_vol1 = Bool("on_flash_vol1")
    flash_online = Bool("flash_online")
    nucbox_online = Bool("nucbox_online")
    size_mb = Real("size_mb")
    s.add(size_mb >= RealVal("0.0"), size_mb <= RealVal("10000.0"))

    # Target: 0=flash-qsv (zero-copy), 1=nucbox-qsv (inline <=24MB), 2=m5-videotoolbox (local)
    if mode == "v1":
        # Buggy v1: blindly sends everything to nucbox when online, causing wire transfer for /vol1 files & >24MB OOM!
        target = If(nucbox_online, 1, 2)
        wire_mb = If(target == 1, size_mb, RealVal("0.0"))
    else:
        # Verified v2: exact mirror of select_media_worker()
        target = If(
            And(on_flash_vol1, flash_online),
            0,
            If(And(nucbox_online, size_mb <= RealVal("24.0")), 1, 2),
        )
        wire_mb = If(target == 1, size_mb, RealVal("0.0"))

    violation = Or(
        # Z1: /vol1 file with flash QSV online must route zero-copy (target==0, wire_mb==0)
        And(on_flash_vol1, flash_online, Or(target != 0, wire_mb > RealVal("0.0"))),
        # Z2: inline remote QSV upload must NEVER exceed 24MB limit
        And(target == 1, Or(wire_mb > RealVal("24.0"), Not(nucbox_online))),
        # Z3: wire transfer is always non-negative
        wire_mb < RealVal("0.0"),
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "/vol1 routes zero-copy to flash-qsv (0MB wire); nucbox-qsv strictly <= 24MB; large falls back to M5 VideoToolbox"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", f"Media routing violation: vol1={m[on_flash_vol1]} flash={m[flash_online]} nuc={m[nucbox_online]} size={m[size_mb]}MB target={m.eval(target)}"
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = parser.parse_args()

    checks = [
        ("fleet_tuning_safety", check_fleet_tuning_safety(args.mode)),
        ("zerocopy_media_router", check_zerocopy_media_router(args.mode)),
    ]
    failed = False
    for name, (tier, detail) in checks:
        print(f"[{tier}] {name} ({args.mode}): {detail}")
        if tier != "PROVED_UNSAT":
            failed = True
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
