"""Hypothesis property-based tests directly executing live ~/bin/homelab-cooler run_auto_tick."""

from __future__ import annotations

import importlib.machinery
import importlib.util
from pathlib import Path
from unittest import mock

from hypothesis import given, settings, strategies as st


def _load_cooler_module():
    path = Path.home() / "bin/homelab-cooler"
    loader = importlib.machinery.SourceFileLoader("homelab_cooler_mod", str(path))
    spec = importlib.util.spec_from_loader(loader.name, loader)
    mod = importlib.util.module_from_spec(spec)
    loader.exec_module(mod)
    return mod


COOLER = _load_cooler_module()


def _eval_tick(
    peak_temp: float,
    dew_delta: float,
    cur_preset: str,
    cur_fan: str,
    auto_enabled: bool,
    manual_hold: bool,
    fan_rem: int = 1800,
    cpu_load: float = 2.0,
    active_heavy: int = 0,
):
    pol = dict(COOLER.DEFAULT_POLICY)
    pol["autoEnabled"] = auto_enabled
    pol["fanLinkEnabled"] = True
    ast = {
        "state": "manual_hold" if manual_hold else "idle_conservative",
        "hotStreak": 2,
        "coolSince": 0,
        "manualHoldUntil": 9_999_999_999 if manual_hold else 0,
        "lastSwitchAt": 0,
        "accessibilityRequired": False,
    }
    st_mock = {
        "connected": True,
        "preset": cur_preset,
        "presetLabel": cur_preset,
        "cpuTempC": peak_temp,
        "cpuHottestC": peak_temp,
        "gpuTempC": peak_temp,
        "gpuHottestC": peak_temp,
        "dewDeltaC": dew_delta,
    }
    fan_mock = {
        "available": True,
        "policy": cur_fan,
        "remainingSec": fan_rem,
        "cpuMaxC": peak_temp,
        "fans": [],
    }
    with (
        mock.patch.object(COOLER, "load_policy", return_value=pol),
        mock.patch.object(COOLER, "load_auto_state", return_value=ast),
        mock.patch.object(COOLER, "read_status", return_value=st_mock),
        mock.patch.object(COOLER, "read_smc_fan_status", return_value=fan_mock),
        mock.patch.object(COOLER, "read_recent_history", return_value=[]),
    ):
        return COOLER.run_auto_tick(
            cpu_load=cpu_load,
            active_heavy=active_heavy,
            override_temp_c=peak_temp,
            override_dew_delta=dew_delta,
            dry_run=True,
        )


@settings(max_examples=200)
@given(
    dew_delta=st.floats(min_value=7.0, max_value=15.0, allow_nan=False, allow_infinity=False),
    peak_temp=st.floats(min_value=30.0, max_value=95.0, allow_nan=False, allow_infinity=False),
    cur_preset=st.sampled_from(["conservative", "strong", "weak", "const"]),
    cur_fan=st.sampled_from(["auto", "boost", "max"]),
    auto_enabled=st.booleans(),
    manual_hold=st.booleans(),
)
def test_dew_guard_always_forces_zero_tec_const(dew_delta, peak_temp, cur_preset, cur_fan, auto_enabled, manual_hold):
    res = _eval_tick(peak_temp, dew_delta, cur_preset, cur_fan, auto_enabled, manual_hold)
    assert res["state"] == "dew_guard"
    if cur_preset != "const":
        assert res["desiredMode"] == "const"
    if peak_temp >= 78.0 and cur_fan != "max":
        assert res["desiredFan"] == "max"


@settings(max_examples=200)
@given(
    peak_temp=st.floats(min_value=86.0, max_value=105.0, allow_nan=False, allow_infinity=False),
    dew_delta=st.floats(min_value=0.0, max_value=6.9, allow_nan=False, allow_infinity=False),
    cur_preset=st.sampled_from(["conservative", "strong", "const"]),
    cur_fan=st.sampled_from(["auto", "boost", "max"]),
    auto_enabled=st.booleans(),
    manual_hold=st.booleans(),
)
def test_emergency_overheat_preempts_manual_hold_and_disabled(peak_temp, dew_delta, cur_preset, cur_fan, auto_enabled, manual_hold):
    res = _eval_tick(peak_temp, dew_delta, cur_preset, cur_fan, auto_enabled, manual_hold)
    assert res["state"] == "max_cooling"
    if cur_fan != "max":
        assert res["desiredFan"] == "max"


@settings(max_examples=150)
@given(
    peak_temp=st.floats(min_value=55.0, max_value=74.0, allow_nan=False, allow_infinity=False),
    dew_delta=st.floats(min_value=0.0, max_value=6.9, allow_nan=False, allow_infinity=False),
    cpu_load=st.floats(min_value=0.0, max_value=20.0, allow_nan=False, allow_infinity=False),
)
def test_max_fan_steps_down_below_hysteresis_release(peak_temp, dew_delta, cpu_load):
    res = _eval_tick(peak_temp, dew_delta, "strong", "max", auto_enabled=True, manual_hold=False, cpu_load=cpu_load)
    assert res["desiredFan"] == "boost"


@settings(max_examples=100)
@given(
    peak_temp=st.floats(min_value=40.0, max_value=74.0, allow_nan=False, allow_infinity=False),
    dew_delta=st.floats(min_value=0.0, max_value=6.9, allow_nan=False, allow_infinity=False),
    auto_enabled=st.booleans(),
    manual_hold=st.booleans(),
)
def test_emergency_max_fan_cleans_up_when_cooled_even_under_manual_or_disabled(peak_temp, dew_delta, auto_enabled, manual_hold):
    pol = dict(COOLER.DEFAULT_POLICY)
    pol["autoEnabled"] = auto_enabled
    pol["fanLinkEnabled"] = True
    ast = {
        "state": "max_cooling",
        "hotStreak": 1,
        "coolSince": 0,
        "manualHoldUntil": 9_999_999_999 if manual_hold else 0,
        "emergencyActive": True,
        "lastSwitchAt": 0,
        "accessibilityRequired": False,
    }
    st_mock = {"connected": True, "preset": "strong", "presetLabel": "strong", "cpuHottestC": peak_temp, "dewDeltaC": dew_delta}
    fan_mock = {"available": True, "policy": "max", "remainingSec": 1800, "cpuMaxC": peak_temp, "fans": []}
    with (
        mock.patch.object(COOLER, "load_policy", return_value=pol),
        mock.patch.object(COOLER, "load_auto_state", return_value=ast),
        mock.patch.object(COOLER, "read_status", return_value=st_mock),
        mock.patch.object(COOLER, "read_smc_fan_status", return_value=fan_mock),
        mock.patch.object(COOLER, "read_recent_history", return_value=[]),
    ):
        res = COOLER.run_auto_tick(cpu_load=2.0, active_heavy=0, override_temp_c=peak_temp, override_dew_delta=dew_delta, dry_run=True)
    assert res["desiredFan"] in ("auto", "boost")
