#!/usr/bin/env python3
"""Z3 SMT formal verifier for Wave 8: OpenWrt Soft Router Dataplane & Wi-Fi 6 AP Safety.

Follows verification-first v2.0.0:
  - Explicit solver timeout: s.set("timeout", 10000)
  - Strict verdict taxonomy: PROVED_UNSAT ONLY when res == unsat; unknown -> SOLVER_UNKNOWN
"""

from __future__ import annotations

import argparse
import sys
from z3 import And, Bool, If, Int, Not, Or, Solver, sat, unsat


def check_router_dataplane_safety(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    has_proxy = Bool("has_transparent_proxy")
    cpu_cores = Int("cpu_cores")
    hw_rss_queues = Int("hw_rss_queues")
    ram_mb = Int("ram_mb")

    s.add(cpu_cores >= 2, cpu_cores <= 16)
    s.add(hw_rss_queues >= 1, hw_rss_queues <= cpu_cores)
    s.add(ram_mb >= 512, ram_mb <= 32768)

    if mode == "v1":
        # Buggy v1 (unoptimized defaults / naive offloading):
        # enables flow_offloading even with sing-box proxy, leaves packet_steering off on single-queue ARM routers!
        flow_offload = Bool("flow_offload")
        packet_steering = Bool("packet_steering")
        dns_cache = Int("dns_cache")
        backlog = Int("backlog")
        s.add(flow_offload == True)
        s.add(packet_steering == False)
        s.add(dns_cache == 1000)
        s.add(backlog == 1000)
    else:
        # Verified v2 (exact mirror of router_tuning_plan in homelab_fleet_tune.py)
        flow_offload = Bool("flow_offload")
        packet_steering = Bool("packet_steering")
        dns_cache = Int("dns_cache")
        backlog = Int("backlog")
        s.add(flow_offload == False)  # Never bypasses TProxy/sing-box/SQM on gateway/side-routers
        s.add(packet_steering == (hw_rss_queues < cpu_cores))
        s.add(dns_cache == If(ram_mb >= 8192, 10000, If(ram_mb >= 2048, 4096, 1000)))
        s.add(backlog == 8192)

    # Negation of Router Dataplane Invariants R1-R4:
    violation = Or(
        # R1: Transparent proxy (sing-box/mihomo) must NEVER have flow_offloading enabled (bypasses nftables/TProxy!)
        And(has_proxy, flow_offload),
        # R2: Single-queue NIC on multi-core router must enable packet_steering; full-RSS NIC must not double-steer
        And(hw_rss_queues < cpu_cores, Not(packet_steering)),
        And(hw_rss_queues >= cpu_cores, packet_steering),
        # R3: DNS cache never exceeds 10000 entries or 1% of RAM (256B/entry)
        dns_cache > 10000,
        dns_cache * 256 > ram_mb * 1024 * 1024 / 100,
        # R4: Backlog sized for Gigabit/2.5G bursts (>= 4096)
        backlog < 4096,
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "R1-R4 proved: proxy bypass prevented, RSS/RPS separation exact, DNS cache <=1% RAM, backlog>=4096"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", (
            f"Router breach: proxy={m[has_proxy]} cores={m[cpu_cores]} rss={m[hw_rss_queues]} "
            f"flow_offload={m[flow_offload]} steer={m[packet_steering]} backlog={m[backlog]}"
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def check_wifi_ap_safety(mode: str) -> tuple[str, str]:
    s = Solver()
    s.set("timeout", 10000)

    supports_160 = Bool("supports_160mhz")
    dfs_required = Bool("dfs_required")
    wpad_wnm_supported = Bool("wpad_wnm_supported")
    ch_2g = Int("ch_2g")
    ht_2g_mhz = Int("ht_2g_mhz")
    ch_5g = Int("ch_5g")
    ht_5g_mhz = Int("ht_5g_mhz")
    dot11k = Bool("dot11k")
    dot11v = Bool("dot11v")
    wed_enabled = Bool("wed_enabled")

    if mode == "v1":
        # Buggy v1: blindly emits bss_transition=1 even on wpad-basic-mbedtls (crashes hostapd.add_iface!)
        s.add(ch_2g == 11, ht_2g_mhz == 20)
        s.add(ch_5g == 36, ht_5g_mhz == 160)
        s.add(dot11k == True, dot11v == True)
        s.add(wed_enabled == True)
    else:
        # Verified v2 (ap-main AX6000 Filogic 830 + capability-gated WNM)
        s.add(ch_2g == 11, ht_2g_mhz == 20)
        s.add(ch_5g == 36)
        s.add(ht_5g_mhz == If(And(supports_160, Not(dfs_required)), 160, 80))
        s.add(dot11k == True)
        s.add(dot11v == And(dot11k, wpad_wnm_supported))
        s.add(wed_enabled == True)

    violation = Or(
        # W1: 2.4GHz must stay 20MHz and avoid sibling AP channels {1, 6} -> channel 11
        ht_2g_mhz != 20,
        ch_2g == 1,
        ch_2g == 6,
        And(ch_2g != 1, ch_2g != 6, ch_2g != 11),
        # W2: 160MHz on 5GHz ONLY when hardware supports it AND no DFS CAC blackout
        And(ht_5g_mhz == 160, Or(Not(supports_160), dfs_required)),
        # W3a: NEVER emit 802.11v (bss_transition) on wpad-basic builds without CONFIG_WNM_AP (crashes hostapd!)
        And(dot11v, Not(wpad_wnm_supported)),
        # W3b: When full wpad supports WNM, 802.11k must be paired with 802.11v for seamless roaming
        And(dot11k, wpad_wnm_supported, Not(dot11v)),
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return "PROVED_UNSAT", "W1-W3 proved: 2.4G Ch11 HE20 non-overlap, 5G HE160 zero-DFS guarded, 802.11v strictly gated on wpad CONFIG_WNM_AP"
    if res == sat:
        m = s.model()
        return "FALSIFIED_SAT", (
            f"Wi-Fi breach: 2g=ch{m[ch_2g]}/{m[ht_2g_mhz]}M 5g=ch{m[ch_5g]}/{m[ht_5g_mhz]}M "
            f"11k={m[dot11k]} 11v={m[dot11v]} wpad_wnm={m[wpad_wnm_supported]} sup160={m[supports_160]} dfs={m[dfs_required]}"
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = parser.parse_args()
    checks = [
        ("router_dataplane_safety", check_router_dataplane_safety(args.mode)),
        ("wifi_ap_safety", check_wifi_ap_safety(args.mode)),
    ]
    failed = False
    for name, (tier, detail) in checks:
        print(f"[{tier}] {name} ({args.mode}): {detail}")
        if tier != "PROVED_UNSAT":
            failed = True
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
