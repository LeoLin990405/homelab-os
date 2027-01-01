"""Hypothesis live-code property tests for Wave 8: Router Dataplane & Wi-Fi 6 AP Plans."""

from __future__ import annotations

import sys
from pathlib import Path

from hypothesis import given, settings
from hypothesis import strategies as st

SCRIPTS_DIR = Path(__file__).resolve().parent.parent / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

from homelab_fleet_tune import router_dataplane_plan, wifi_ap_radio_plan  # noqa: E402


@given(
    has_proxy=st.booleans(),
    cores=st.integers(min_value=2, max_value=16),
    rss=st.integers(min_value=1, max_value=16),
    ram_mb=st.integers(min_value=512, max_value=32768),
)
@settings(max_examples=300)
def test_router_dataplane_plan_invariants(has_proxy, cores, rss, ram_mb):
    eff_rss = min(rss, cores)
    plan = router_dataplane_plan(
        has_transparent_proxy=has_proxy,
        cpu_cores=cores,
        hw_rss_queues=eff_rss,
        ram_mb=ram_mb,
    )
    if has_proxy:
        assert plan["flowOffloading"] is False
    assert plan["packetSteering"] == (eff_rss < cores)
    assert plan["dnsCacheSize"] <= 10000
    assert plan["dnsCacheSize"] * 256 <= ram_mb * 1024 * 1024 * 0.01
    assert plan["netdevMaxBacklog"] >= 4096


@given(
    sup160=st.booleans(),
    dfs=st.booleans(),
    wpad_wnm=st.booleans(),
)
@settings(max_examples=80)
def test_wifi_ap_radio_plan_invariants(sup160, dfs, wpad_wnm):
    plan = wifi_ap_radio_plan(
        supports_160mhz=sup160,
        dfs_required=dfs,
        wpad_wnm_supported=wpad_wnm,
        sibling_2g_channels=(1, 6),
    )
    assert plan["radio0Channel"] == 11
    assert plan["radio0HtMode"] == "HE20"
    if plan["radio1HtMode"] == "HE160":
        assert sup160 and not dfs
    assert plan["ieee80211k"] is True
    assert plan["bssTransition"] is wpad_wnm
    assert plan["wnmSleepMode"] is wpad_wnm
