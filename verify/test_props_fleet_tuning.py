"""Hypothesis live-code property tests for Wave 6: Fleet Hardware Tuning & Zero-Copy Media Routing."""

from __future__ import annotations

import sys
from pathlib import Path

from hypothesis import given, settings
from hypothesis import strategies as st

SCRIPTS_DIR = Path(__file__).resolve().parent.parent / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

from homelab_fleet_tune import (  # noqa: E402
    FLEET_ROLE_MAP,
    INLINE_QSV_LIMIT_MB,
    ROLE_PROFILES,
    profile_for_node,
    render_sysctl_conf,
    select_media_worker,
)


def test_all_registered_fleet_profiles_satisfy_role_invariants():
    for node_id in list(FLEET_ROLE_MAP.keys()) + ["unknown-device"]:
        prof = profile_for_node(node_id)
        if prof.role == "all_flash":
            assert prof.allow_mutate is True
            assert prof.swappiness <= 15
            assert prof.hdparm_standby_code == 0
            assert prof.no_turbo_idle == 1
        elif prof.role == "hdd_eco":
            assert prof.allow_mutate is True
            assert prof.dirty_writeback_cs >= 3000
            assert prof.laptop_mode >= 1
            assert 60 <= prof.hdparm_standby_code <= 240
        elif prof.role == "gateway":
            assert prof.allow_mutate is True
            assert prof.swappiness <= 20
            assert 4194304 <= prof.rmem_max <= 33554432
        elif prof.role == "portable_laptop":
            assert prof.allow_mutate is False
            assert 60 <= prof.charge_end_threshold <= 85
        elif prof.role == "readonly_vendor":
            assert prof.allow_mutate is False
            try:
                render_sysctl_conf(prof)
                raise AssertionError(f"readonly role for {node_id} must refuse sysctl generation")
            except ValueError:
                pass


def test_mutating_sysctl_output_contains_exact_bounds():
    for name, prof in ROLE_PROFILES.items():
        if not prof.allow_mutate:
            continue
        conf = render_sysctl_conf(prof)
        assert f"vm.swappiness = {prof.swappiness}" in conf
        assert f"vm.dirty_writeback_centisecs = {prof.dirty_writeback_cs}" in conf
        assert f"net.core.rmem_max = {prof.rmem_max}" in conf
        if prof.role == "hdd_eco":
            assert f"vm.laptop_mode = {prof.laptop_mode}" in conf


@given(
    prefix=st.sampled_from(["/vol1/videos/", "/vol1/lectures/", "/Users/leo/Movies/", "/tmp/"]),
    fname=st.text(alphabet="abcdefghijklmnopqrstuvwxyz0123456789_-.", min_size=1, max_size=30),
    size_mb=st.floats(min_value=0.0, max_value=5000.0, allow_nan=False, allow_infinity=False),
    flash_online=st.booleans(),
    nucbox_online=st.booleans(),
)
@settings(max_examples=300)
def test_zerocopy_media_router_invariants(prefix, fname, size_mb, flash_online, nucbox_online):
    path = prefix + fname
    dec = select_media_worker(
        path=path,
        size_mb=size_mb,
        flash_qsv_online=flash_online,
        nucbox_qsv_online=nucbox_online,
    )
    assert dec["wireTransferMb"] >= 0.0
    if path.startswith("/vol1/") and flash_online:
        assert dec["target"] == "flash-qsv"
        assert dec["wireTransferMb"] == 0.0
    if dec["target"] == "nucbox-qsv":
        assert nucbox_online is True
        assert dec["wireTransferMb"] <= INLINE_QSV_LIMIT_MB + 1e-6
    if not flash_online and not nucbox_online:
        assert dec["target"] == "m5-videotoolbox"
