"""Hypothesis live-code property tests for Wave 7: Autonomous Tidal Nightly Scheduler."""

from __future__ import annotations

import math
import sys
from pathlib import Path

from hypothesis import given, settings
from hypothesis import strategies as st

SCRIPTS_DIR = Path(__file__).resolve().parent.parent / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

from homelab_tidal_night import (  # noqa: E402
    ABORT_TEMP_C,
    MAX_START_LOAD1,
    MAX_START_TEMP_C,
    MIN_IDLE_SEC,
    HostVitals,
    evaluate_tidal_gate,
)

safe_float = st.one_of(
    st.floats(min_value=-50.0, max_value=2000.0, allow_nan=False, allow_infinity=False),
    st.just(float("nan")),
    st.just(float("inf")),
    st.just(float("-inf")),
)


@given(
    ac=st.booleans(),
    idle=safe_float,
    temp=safe_float,
    load=safe_float,
    hdd_win=st.booleans(),
    running=st.booleans(),
)
@settings(max_examples=400)
def test_tidal_gate_live_invariants(ac, idle, temp, load, hdd_win, running):
    v = HostVitals(ac_power=ac, idle_sec=idle, temp_c=temp, load1=load, hdd_maintenance_window=hdd_win)
    dec = evaluate_tidal_gate(v, currently_running=running)

    if not ac:
        assert dec.admit is False
    if not math.isfinite(idle) or idle < MIN_IDLE_SEC:
        assert dec.admit is False
    if not math.isfinite(temp):
        assert dec.admit is False
    elif running and temp >= ABORT_TEMP_C:
        assert dec.admit is False and dec.action == "preempt"
    elif (not running) and temp >= MAX_START_TEMP_C:
        assert dec.admit is False
    if (not running) and ((not math.isfinite(load)) or load >= MAX_START_LOAD1):
        assert dec.admit is False
    if not hdd_win:
        assert "hdd_archive_sweep" not in dec.allowed_tasks
    if dec.admit:
        assert dec.action == "run" and len(dec.allowed_tasks) >= 1
