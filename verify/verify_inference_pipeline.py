#!/usr/bin/env python3
"""Z3 SMT formal verifier for Wave 9: Local Inference Envelope & Pipeline SleepAfterGuard.

Follows verification-first v2.0.0:
  - Explicit solver timeout: s.set("timeout", 10000)
  - Strict verdict taxonomy: PROVED_UNSAT ONLY when res == unsat; unknown -> SOLVER_UNKNOWN
"""

from __future__ import annotations

import argparse
import sys
from z3 import And, Bool, Int, Not, Or, Real, RealVal, Solver, sat, unsat


def check_sleep_after_guard(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    # Node classes: 0=elastic_k3s(leo-01..03), 1=elastic_win(n305), 2=always_on_nucbox,
    #               3=always_on_flash, 4=always_on_mac(m4a/m5), 5=nas_or_router
    node_class = Int("node_class")
    s.add(node_class >= 0, node_class <= 5)

    will_sleep = Bool("will_sleep")
    is_always_on = Or(node_class == 2, node_class == 3, node_class == 4, node_class == 5)

    if mode == "v1":
        # Buggy v1 (observed in homelab-pipeline before Wave 9): included nucbox (class 2) in S5 poweroff!
        s.add(will_sleep == Or(node_class == 0, node_class == 1, node_class == 2))
    else:
        # Verified v2: strictly elastic standby_wakeable nodes only (class 0 or 1)
        s.add(will_sleep == Or(node_class == 0, node_class == 1))

    # Negation of P1: an always-on node is scheduled for sleep
    s.add(And(is_always_on, will_sleep))

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "P1 proved: --sleep-after never powers off always-on nodes (nucbox/flash/m4a/m5/NAS/routers)"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", f"Always-on outage breach: node_class={m[node_class]} will_sleep={m[will_sleep]}"
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def check_omlx_kv_and_envelope(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    # scheme: 0=turboquant, 1=affine4, 2=affine8
    scheme = Int("scheme")
    bits2 = Int("bits_x2")  # bits * 2 so 2.5 -> 5, 4 -> 8, 8 -> 16
    total_ram_gb = Real("total_ram_gb")
    hot_cache_gb = Real("hot_cache_gb")
    pinned_gb = Real("pinned_gb")
    omni_gb = Real("omni_gb")
    os_reserve_gb = Real("os_reserve_gb")
    secondary_ttl = Int("secondary_ttl_sec")

    s.add(total_ram_gb == RealVal("128"))
    s.add(pinned_gb >= RealVal("16"), pinned_gb <= RealVal("22"))
    s.add(omni_gb >= RealVal("20"), omni_gb <= RealVal("24"))
    s.add(os_reserve_gb == RealVal("24"))

    if mode == "v1":
        # Buggy v1: affine8 with mismatched 4-bit depth, or secondary model with no TTL (0 = squats forever)
        s.add(scheme == 2, bits2 == 8)
        s.add(hot_cache_gb == RealVal("16"))
        s.add(secondary_ttl == 0)
    else:
        # Verified v2 (M5 Max Config E + affine8): scheme=affine8 & bits=8, hot_cache=16GB, secondary_ttl=600s
        s.add(scheme == 2, bits2 == 16)
        s.add(hot_cache_gb == RealVal("16"))
        s.add(secondary_ttl == 600)

    # Negation of I2 & I3:
    violation = Or(
        And(scheme == 2, bits2 != 16),
        And(scheme == 1, bits2 != 8),
        hot_cache_gb <= RealVal("0"),
        hot_cache_gb > total_ram_gb * RealVal("0.25"),
        pinned_gb + omni_gb + hot_cache_gb + os_reserve_gb > total_ram_gb * RealVal("0.75"),
        secondary_ttl <= 0,
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "I2-I3 proved: affine8=8bit exact, hot_cache<=25% RAM, resident envelope<=75% wired cap (96GB), secondary TTL>0"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", (
            f"Inference envelope breach: scheme={m[scheme]} bits_x2={m[bits2]} "
            f"hot={m[hot_cache_gb]} ttl={m[secondary_ttl]}"
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = parser.parse_args()
    checks = [
        ("sleep_after_guard", check_sleep_after_guard(args.mode)),
        ("omlx_kv_and_envelope", check_omlx_kv_and_envelope(args.mode)),
    ]
    failed = False
    for name, (tier, detail) in checks:
        print(f"[{tier}] {name} ({args.mode}): {detail}")
        if tier != "PROVED_UNSAT":
            failed = True
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
