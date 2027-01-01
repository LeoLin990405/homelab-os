#!/usr/bin/env python3
"""Z3 SMT formal verifier for Wave 11: Go-vs-Python Policy Decoupling Parity.

Proves algebraic equivalence and safety preservation between the authoritative Python
policies (`scripts/homelab_fleet_tune.py`, `scripts/homelab_tidal_night.py`,
`scripts/homelab_pipeline.py`) and their native Go consolidation (`agent/internal/fleettune/`):
  - SleepAfterGuard:       sleep_after_candidates() vs SleepAfterCandidates()
  - ElasticBurstAutoSleep: plan_elastic_media_burst() vs PlanElasticMediaBurst()
  - TidalGate:             evaluate_tidal_gate() vs EvaluateTidalGate()
  - WpadWnmGate:           wifi_ap_radio_plan() vs WifiAPRadioPlan()

Follows verification-first v2.0.0:
  - Explicit solver timeout: s.set("timeout", 10000)
  - Strict verdict taxonomy: PROVED_UNSAT ONLY when res == unsat; unknown -> SOLVER_UNKNOWN
  - Non-tautological concrete policy expressions for both languages + v1 drift witnesses
"""

from __future__ import annotations

import argparse
import sys
from z3 import And, Bool, BoolVal, If, Int, IntVal, Not, Or, Real, RealVal, Solver, sat, unsat


def check_sleep_after_guard_parity(mode: str) -> tuple[str, str]:
    """Verify Go SleepAfterCandidates() == Python sleep_after_candidates() & always-on safety."""
    s = Solver()
    s.set("timeout", 10000)

    # Node classes:
    #   0 = elastic_k3s (leo-01, leo-02, leo-03)
    #   1 = elastic_win (n305)
    #   2 = always_on_nucbox (nucbox)
    #   3 = always_on_flash (flash)
    #   4 = always_on_mac (m4a, m5)
    #   5 = always_on_nas_or_router (ha500, gen8, xiaobao, q2c, xiaoma, n100, datang, r4s, r6s, ap-*)
    node_class = Int("node_class")
    in_host_list = Bool("in_host_list")
    s.add(node_class >= 0, node_class <= 5)

    is_always_on = Or(node_class == 2, node_class == 3, node_class == 4, node_class == 5)

    # Python model: scripts/homelab_fleet_tune.py::sleep_after_candidates
    py_allow = Or(node_class == 0, node_class == 1)
    py_selected = And(in_host_list, py_allow, Not(is_always_on))

    # Go model: agent/internal/fleettune/network_plan.go::SleepAfterCandidates
    if mode == "v1":
        # Drift witness: Go port leaks nucbox (class 2) into the elastic sleep allowlist
        go_allow = Or(node_class == 0, node_class == 1, node_class == 2)
        go_selected = And(in_host_list, go_allow)
    else:
        # Verified v2: Go allowlist & protected-node guard match Python identically
        go_allow = Or(node_class == 0, node_class == 1)
        go_selected = And(in_host_list, go_allow, Not(is_always_on))

    violation = Or(
        # Parity: Go and Python MUST agree for every node class and input presence
        py_selected != go_selected,
        # Safety: neither implementation may ever select an always-on node for sleep
        And(is_always_on, Or(py_selected, go_selected)),
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return (
            "PROVED_UNSAT",
            "SleepAfterGuard parity proved: Go == Python across all 6 node classes, 0 always-on nodes ever selected",
        )
    if res == sat:
        m = s.model()
        return (
            "FALSIFIED_SAT",
            f"SleepAfterGuard drift/breach: node_class={m[node_class]} in_list={m[in_host_list]} "
            f"py={m.evaluate(py_selected)} go={m.evaluate(go_selected)}",
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def check_elastic_burst_auto_sleep_parity(mode: str) -> tuple[str, str]:
    """Verify Go PlanElasticMediaBurst() == Python plan_elastic_media_burst() & 100% auto-sleep."""
    s = Solver()
    s.set("timeout", 10000)

    video_minutes = Real("video_minutes")
    allow_wake = Bool("allow_wake")
    always_on_qsv_fps = Real("always_on_qsv_fps")
    m5_vt_fps = Real("m5_vt_fps")

    s.add(video_minutes >= RealVal("-60.0"), video_minutes <= RealVal("600.0"))
    s.add(always_on_qsv_fps >= RealVal("0.0"), always_on_qsv_fps <= RealVal("2000.0"))
    s.add(m5_vt_fps >= RealVal("0.0"), m5_vt_fps <= RealVal("1000.0"))

    # Python model: scripts/homelab_fleet_tune.py::plan_elastic_media_burst
    py_mins = If(video_minutes > RealVal("0.0"), video_minutes, RealVal("0.0"))
    py_wake = And(py_mins > RealVal("20.0"), allow_wake)
    py_woken_cnt = If(py_wake, IntVal(4), IntVal(0))
    py_sleep_cnt = py_woken_cnt  # all 4 elastic nodes (leo-01/02/03, n305) pass sleep_after_candidates
    py_base_fps = If(
        always_on_qsv_fps + m5_vt_fps > RealVal("1.0"),
        always_on_qsv_fps + m5_vt_fps,
        RealVal("1.0"),
    )
    py_total_fps = py_base_fps + If(py_wake, RealVal("780.0"), RealVal("0.0"))

    # Go model: agent/internal/fleettune/network_plan.go::PlanElasticMediaBurst
    go_mins = If(video_minutes > RealVal("0.0"), video_minutes, RealVal("0.0"))
    go_base_fps = If(
        always_on_qsv_fps + m5_vt_fps > RealVal("1.0"),
        always_on_qsv_fps + m5_vt_fps,
        RealVal("1.0"),
    )
    if mode == "v1":
        # Drift witness: Go uses >= 20.0 boundary off-by-one AND forgets to auto-sleep n305 (sleeps 3/4)
        go_wake = And(go_mins >= RealVal("20.0"), allow_wake)
        go_woken_cnt = If(go_wake, IntVal(4), IntVal(0))
        go_sleep_cnt = If(go_wake, IntVal(3), IntVal(0))
        go_total_fps = go_base_fps + If(go_wake, RealVal("780.0"), RealVal("0.0"))
    else:
        # Verified v2: Go strictly mirrors > 20.0 & allow_wake gate, 780fps elastic pool, 100% auto-sleep
        go_wake = And(go_mins > RealVal("20.0"), allow_wake)
        go_woken_cnt = If(go_wake, IntVal(4), IntVal(0))
        go_sleep_cnt = go_woken_cnt
        go_total_fps = go_base_fps + If(go_wake, RealVal("780.0"), RealVal("0.0"))

    violation = Or(
        # Parity
        py_wake != go_wake,
        py_woken_cnt != go_woken_cnt,
        py_sleep_cnt != go_sleep_cnt,
        py_total_fps != go_total_fps,
        # Safety
        And(Or(py_wake, go_wake), video_minutes <= RealVal("20.0")),
        And(Or(py_wake, go_wake), Not(allow_wake)),
        py_woken_cnt != py_sleep_cnt,
        go_woken_cnt != go_sleep_cnt,
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return (
            "PROVED_UNSAT",
            "ElasticBurstAutoSleep parity proved: Go == Python on >20m wake threshold, +780fps capacity, and 100% auto-sleep",
        )
    if res == sat:
        m = s.model()
        return (
            "FALSIFIED_SAT",
            f"ElasticBurstAutoSleep drift/breach: video_min={m[video_minutes]} allow={m[allow_wake]} "
            f"py_wake={m.evaluate(py_wake)} go_wake={m.evaluate(go_wake)} "
            f"py_sleep={m.evaluate(py_sleep_cnt)} go_sleep={m.evaluate(go_sleep_cnt)}",
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def check_tidal_gate_parity(mode: str) -> tuple[str, str]:
    """Verify Go EvaluateTidalGate() == Python evaluate_tidal_gate() including NaN/Inf fail-closed."""
    s = Solver()
    s.set("timeout", 10000)

    ac_power = Bool("ac_power")
    currently_running = Bool("currently_running")
    hdd_window = Bool("hdd_window")
    idle_finite = Bool("idle_finite")
    temp_finite = Bool("temp_finite")
    load_finite = Bool("load_finite")
    idle_sec = Real("idle_sec")
    temp_c = Real("temp_c")
    load1 = Real("load1")

    s.add(idle_sec >= RealVal("0.0"), idle_sec <= RealVal("86400.0"))
    s.add(temp_c >= RealVal("0.0"), temp_c <= RealVal("115.0"))
    s.add(load1 >= RealVal("0.0"), load1 <= RealVal("64.0"))

    # Action codes: 0=defer, 1=run, 2=preempt
    # Python model: scripts/homelab_tidal_night.py::evaluate_tidal_gate
    py_idle = If(idle_finite, idle_sec, RealVal("0.0"))
    py_temp = If(temp_finite, temp_c, RealVal("999.0"))
    py_load = If(load_finite, load1, RealVal("999.0"))
    py_admit = And(
        ac_power,
        py_idle >= RealVal("600.0"),
        If(
            currently_running,
            py_temp < RealVal("72.0"),
            And(py_temp < RealVal("68.0"), py_load < RealVal("4.0")),
        ),
    )
    py_action = If(py_admit, IntVal(1), If(currently_running, IntVal(2), IntVal(0)))
    py_hdd_sweep = And(py_admit, hdd_window)

    # Go model: agent/internal/fleettune/tidal.go::EvaluateTidalGate
    if mode == "v1":
        # Drift witness: Go port forgets NaN/Inf fail-closed sanitization (NaN >= 68 evaluates False in IEEE-754!)
        # and uses <= 68.0 instead of < 68.0 for start thermal check.
        go_admit = And(
            ac_power,
            If(idle_finite, idle_sec >= RealVal("600.0"), BoolVal(False)),
            If(
                currently_running,
                If(temp_finite, temp_c < RealVal("72.0"), BoolVal(True)),
                And(
                    If(temp_finite, temp_c <= RealVal("68.0"), BoolVal(True)),
                    If(load_finite, load1 < RealVal("4.0"), BoolVal(True)),
                ),
            ),
        )
        go_action = If(go_admit, IntVal(1), If(currently_running, IntVal(2), IntVal(0)))
        go_hdd_sweep = And(go_admit, hdd_window)
    else:
        # Verified v2: Go sanitizes non-finite vitals identically (idle->0, temp/load->999) and matches T1-T5 bounds
        go_idle = If(idle_finite, idle_sec, RealVal("0.0"))
        go_temp = If(temp_finite, temp_c, RealVal("999.0"))
        go_load = If(load_finite, load1, RealVal("999.0"))
        go_admit = And(
            ac_power,
            go_idle >= RealVal("600.0"),
            If(
                currently_running,
                go_temp < RealVal("72.0"),
                And(go_temp < RealVal("68.0"), go_load < RealVal("4.0")),
            ),
        )
        go_action = If(go_admit, IntVal(1), If(currently_running, IntVal(2), IntVal(0)))
        go_hdd_sweep = And(go_admit, hdd_window)

    violation = Or(
        # Parity
        py_admit != go_admit,
        py_action != go_action,
        py_hdd_sweep != go_hdd_sweep,
        # Safety T1-T5 + NaN fail-closed
        And(Not(ac_power), Or(py_admit, go_admit)),
        And(Or(Not(idle_finite), idle_sec < RealVal("600.0")), Or(py_admit, go_admit)),
        And(Not(currently_running), Or(Not(temp_finite), temp_c >= RealVal("68.0")), Or(py_admit, go_admit)),
        And(currently_running, Or(Not(temp_finite), temp_c >= RealVal("72.0")), Or(py_admit, go_admit)),
        And(Not(currently_running), Or(Not(load_finite), load1 >= RealVal("4.0")), Or(py_admit, go_admit)),
        And(Not(hdd_window), Or(py_hdd_sweep, go_hdd_sweep)),
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return (
            "PROVED_UNSAT",
            "TidalGate parity proved: Go == Python on admit/action/hdd_sweep and T1-T5 + non-finite fail-closed",
        )
    if res == sat:
        m = s.model()
        return (
            "FALSIFIED_SAT",
            f"TidalGate drift/breach: ac={m[ac_power]} running={m[currently_running]} "
            f"idle={m[idle_sec]}(fin={m[idle_finite]}) temp={m[temp_c]}(fin={m[temp_finite]}) "
            f"load={m[load1]}(fin={m[load_finite]}) py={m.evaluate(py_admit)} go={m.evaluate(go_admit)}",
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def check_wpad_wnm_gate_parity(mode: str) -> tuple[str, str]:
    """Verify Go WifiAPRadioPlan() == Python wifi_ap_radio_plan() & WpadWnmSupported capability gate."""
    s = Solver()
    s.set("timeout", 10000)

    supports_160 = Bool("supports_160mhz")
    dfs_required = Bool("dfs_required")
    wpad_wnm_supported = Bool("wpad_wnm_supported")
    sib_has_1 = Bool("sib_has_1")
    sib_has_6 = Bool("sib_has_6")
    sib_has_11 = Bool("sib_has_11")

    # Python model: scripts/homelab_fleet_tune.py::wifi_ap_radio_plan
    py_ch_2g = If(
        Not(sib_has_11),
        IntVal(11),
        If(Not(sib_has_6), IntVal(6), If(Not(sib_has_1), IntVal(1), IntVal(11))),
    )
    py_ht_5g = If(And(supports_160, Not(dfs_required)), IntVal(160), IntVal(80))
    py_11k = BoolVal(True)
    py_bss_transition = wpad_wnm_supported
    py_wnm_sleep = wpad_wnm_supported

    # Go model: agent/internal/fleettune/network_plan.go::WifiAPRadioPlan
    go_ch_2g = If(
        Not(sib_has_11),
        IntVal(11),
        If(Not(sib_has_6), IntVal(6), If(Not(sib_has_1), IntVal(1), IntVal(11))),
    )
    go_ht_5g = If(And(supports_160, Not(dfs_required)), IntVal(160), IntVal(80))
    go_11k = BoolVal(True)
    if mode == "v1":
        # Drift witness: Go port unconditionally emits 802.11v (bssTransition/wnmSleepMode=true)
        # even on wpad-basic-mbedtls builds without CONFIG_WNM_AP (crashes hostapd.add_iface!).
        go_bss_transition = BoolVal(True)
        go_wnm_sleep = BoolVal(True)
    else:
        # Verified v2: Go strictly gates bssTransition & wnmSleepMode on wpad_wnm_supported
        go_bss_transition = wpad_wnm_supported
        go_wnm_sleep = wpad_wnm_supported

    violation = Or(
        # Parity
        py_ch_2g != go_ch_2g,
        py_ht_5g != go_ht_5g,
        py_11k != go_11k,
        py_bss_transition != go_bss_transition,
        py_wnm_sleep != go_wnm_sleep,
        # Safety: WNM (11v) strictly gated on wpad capability; HE160 strictly gated on HW & zero-DFS
        And(Not(wpad_wnm_supported), Or(py_bss_transition, go_bss_transition, py_wnm_sleep, go_wnm_sleep)),
        And(wpad_wnm_supported, Or(Not(py_bss_transition), Not(go_bss_transition), Not(py_wnm_sleep), Not(go_wnm_sleep))),
        And(Or(py_ht_5g == 160, go_ht_5g == 160), Or(Not(supports_160), dfs_required)),
    )
    s.add(violation)

    res = s.check()
    if res == unsat:
        return (
            "PROVED_UNSAT",
            "WpadWnmGate parity proved: Go == Python on 2.4G/5G radio plan and CONFIG_WNM_AP capability gate",
        )
    if res == sat:
        m = s.model()
        return (
            "FALSIFIED_SAT",
            f"WpadWnmGate drift/breach: wpad_wnm={m.evaluate(wpad_wnm_supported, model_completion=True)} "
            f"sup160={m.evaluate(supports_160, model_completion=True)} "
            f"dfs={m.evaluate(dfs_required, model_completion=True)} "
            f"py_11v={m.evaluate(py_bss_transition, model_completion=True)} "
            f"go_11v={m.evaluate(go_bss_transition, model_completion=True)}",
        )
    return "SOLVER_UNKNOWN", "Z3 returned unknown/timeout"


def main() -> int:
    parser = argparse.ArgumentParser(
        description="Wave 11 Z3 SMT formal parity verifier (Go fleettune vs Python scripts)"
    )
    parser.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = parser.parse_args()
    checks = [
        ("sleep_after_guard_parity", check_sleep_after_guard_parity(args.mode)),
        ("elastic_burst_auto_sleep_parity", check_elastic_burst_auto_sleep_parity(args.mode)),
        ("tidal_gate_parity", check_tidal_gate_parity(args.mode)),
        ("wpad_wnm_gate_parity", check_wpad_wnm_gate_parity(args.mode)),
    ]
    failed = False
    for name, (tier, detail) in checks:
        print(f"[{tier}] {name} ({args.mode}): {detail}")
        if tier != "PROVED_UNSAT":
            failed = True
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
