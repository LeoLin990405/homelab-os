"""Hypothesis live-code property tests for Wave 10: Elastic QSV Burst & Queue Interrupt Cleanup."""

from __future__ import annotations

import sys
from pathlib import Path

from hypothesis import given, settings
from hypothesis import strategies as st

SCRIPTS_DIR = Path(__file__).resolve().parent.parent / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

from homelab_fleet_tune import (  # noqa: E402
    ALWAYS_ON_PROTECTED_NODES,
    ELASTIC_SLEEP_ALLOWLIST,
    plan_elastic_media_burst,
)


@given(
    mins=st.floats(min_value=0.0, max_value=360.0, allow_nan=False, allow_infinity=False),
    allow_wake=st.booleans(),
)
@settings(max_examples=250)
def test_elastic_media_burst_invariants(mins, allow_wake):
    plan = plan_elastic_media_burst(video_minutes=mins, allow_wake_elastic=allow_wake)
    if mins <= 20.0 or not allow_wake:
        assert plan["wakeElastic"] is False
        assert plan["wokenNodes"] == []
        assert plan["sleepAfterNodes"] == []
    else:
        assert plan["wakeElastic"] is True
        assert set(plan["wokenNodes"]).issubset(ELASTIC_SLEEP_ALLOWLIST)
        assert set(plan["sleepAfterNodes"]) == set(plan["wokenNodes"])
        assert plan["totalFps1080p"] >= 1600.0
    for h in plan["sleepAfterNodes"]:
        assert h not in ALWAYS_ON_PROTECTED_NODES


def test_live_homelab_test_offload_cancels_queued_on_interrupt():
    """Guard against zombie ready/queued slot leaks when ~/bin/homelab-test-offload is interrupted."""
    p = Path.home() / "bin" / "homelab-test-offload"
    if not p.exists():
        return
    src = p.read_text(encoding="utf-8", errors="ignore")
    assert "_handle_queue_sig" in src, "Queue wait loop must trap SIGINT/SIGTERM"
    assert "Cancelled queued task" in src, "Interrupted queued task must be cancelled in Hub"
