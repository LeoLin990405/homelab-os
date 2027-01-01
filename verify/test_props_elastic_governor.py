#!/usr/bin/env python3
"""Wave 13 Hypothesis Property-Based Tests directly against live production Python scripts."""
from __future__ import annotations

import importlib.util
import math
from pathlib import Path
from hypothesis import given, settings, strategies as st

ROOT = Path(__file__).resolve().parent.parent


def _load(name: str, rel: str):
    spec = importlib.util.spec_from_file_location(name, ROOT / rel)
    mod = importlib.util.module_from_spec(spec)
    assert spec and spec.loader
    spec.loader.exec_module(mod)
    return mod


flash_boost = _load("flash_cpu_boost", "scripts/flash_cpu_boost.py")
nucbox_boost = _load("nucbox_cpu_boost", "scripts/nucbox_cpu_boost.py")
hdd_standby = _load("fleet_hdd_idle_standby", "scripts/fleet_hdd_idle_standby.py")

temps = st.one_of(
    st.none(),
    st.floats(min_value=-10.0, max_value=130.0, allow_nan=False, allow_infinity=False),
    st.just(float("nan")),
    st.just(float("inf")),
    st.just(float("-inf")),
)


@settings(max_examples=500, deadline=None)
@given(
    leases=st.integers(min_value=-2, max_value=16),
    pct=st.integers(min_value=0, max_value=120),
    pkg_c=temps,
    nvme_c=temps,
)
def test_flash_and_nucbox_boost_thermal_ceiling(leases, pct, pkg_c, nvme_c):
    pkg_hot = pkg_c is not None and (not math.isfinite(pkg_c) or pkg_c >= 82.0)
    nvme_hot = nvme_c is not None and (not math.isfinite(nvme_c) or nvme_c >= 72.0)

    mode_f, nt_f, eff_pct_f, thr_f = flash_boost.evaluate_boost_policy(leases, pct, pkg_c, nvme_c)
    if pkg_hot or nvme_hot:
        assert nt_f == 1 and thr_f is True and "THERMAL" in mode_f
    elif leases <= 0:
        assert nt_f == 1 and thr_f is False
    else:
        assert nt_f == 0 and 60 <= eff_pct_f <= 95 and thr_f is False

    mode_n, prof_n, nt_n, eff_pct_n, thr_n = nucbox_boost.evaluate_nucbox_boost(leases, pct, pkg_c, nvme_c)
    if pkg_hot or nvme_hot:
        assert nt_n == 1 and prof_n == "power-saver" and thr_n is True and mode_n == "eco_throttle"
    elif leases <= 0:
        assert nt_n == 1 and prof_n == "power-saver" and thr_n is False and mode_n == "idle"
    else:
        assert nt_n == 0 and 70 <= eff_pct_n <= 95 and prof_n in ("balanced", "performance") and thr_n is False


@settings(max_examples=500, deadline=None)
@given(
    prev_r=st.integers(min_value=0, max_value=10**9),
    prev_w=st.integers(min_value=0, max_value=10**9),
    dr=st.integers(min_value=-10, max_value=200),
    dw=st.integers(min_value=-10, max_value=200),
    elapsed=st.integers(min_value=0, max_value=2000),
    prev_flag=st.sampled_from(["active", "standby"]),
    md_busy=st.booleans(),
)
def test_hdd_noise_tolerant_standby_invariants(prev_r, prev_w, dr, dw, elapsed, prev_flag, md_busy):
    cur_r = max(0, prev_r + dr)
    cur_w = max(0, prev_w + dw)
    now = 1_800_000_000
    prev_since = now - elapsed
    prev_reissue = now - elapsed

    action, next_flag, next_since, next_reissue = hdd_standby.evaluate_hdd_idle_step(
        prev_r, prev_w, cur_r, cur_w, prev_since, prev_flag, prev_reissue, now, md_busy
    )
    actual_dr = cur_r - prev_r
    actual_dw = cur_w - prev_w
    real_io = md_busy or actual_dr < 0 or actual_dw < 0 or actual_dw > 0 or actual_dr > 32

    if real_io:
        assert action == "none" and next_flag == "active" and next_since == now
    elif prev_flag != "standby" and elapsed >= 300:
        assert action == "standby" and next_flag == "standby"
    elif prev_flag == "standby" and elapsed >= 600:
        assert action == "reissue" and next_flag == "standby"


def test_hdd_fnos_8_sector_probe_enters_standby():
    # Concrete regression witness for the exact fnOS trim_storage 8-sector/4-min probe bug on HA500 & Gen8
    action, flag, _, _ = hdd_standby.evaluate_hdd_idle_step(
        prev_r=1000, prev_w=500, cur_r=1008, cur_w=500,
        prev_since=1000, prev_flag="active", prev_reissue=0,
        now=1300, md_busy=False,
    )
    assert action == "standby" and flag == "standby"
