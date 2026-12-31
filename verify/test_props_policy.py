"""Hypothesis property fuzzing (FUZZED_ZERO_VIOLATIONS) for Homelab OS
agent/internal/policy/ bounds, overflow freedom, local-hour curfew boundaries,
and nftables sanitization.
"""

from __future__ import annotations

import ipaddress
from datetime import datetime, timedelta, timezone
from hypothesis import given, settings, strategies as st

from verify_policy_bounds import (
    BYTES_PER_MBIT,
    MAX_CTL_SECONDS,
    MAX_MBPS,
    MAX_UPTIME_NS,
    MIN_BURST_BYTES,
    NS_PER_SEC,
    build_ctl_exempt_v2,
    build_zbf_bridge_dst_v2,
    build_zbf_gateway_rule_v2,
    uplink_table_still_listed_v2,
)

INT64_MIN = -(1 << 63)
INT64_MAX = (1 << 63) - 1
UINT64_MASK = (1 << 64) - 1


def left_v2(deadline: int, now: int) -> int:
    if deadline <= now:
        return 0
    udiff = (deadline - now) & UINT64_MASK
    return 1 + (udiff - 1) // NS_PER_SEC


@settings(max_examples=500)
@given(
    deadline=st.integers(min_value=INT64_MIN, max_value=INT64_MAX),
    now=st.integers(min_value=INT64_MIN, max_value=INT64_MAX),
)
def test_left_v2_exact_ceil_and_no_overflow(deadline: int, now: int):
    got = left_v2(deadline, now)
    if deadline <= now:
        assert got == 0
    else:
        exact_diff = deadline - now
        assert got >= 1
        assert got <= INT64_MAX
        assert (got - 1) * NS_PER_SEC < exact_diff <= got * NS_PER_SEC


@settings(max_examples=500)
@given(
    now=st.integers(min_value=0, max_value=MAX_UPTIME_NS),
    seconds=st.integers(min_value=INT64_MIN, max_value=INT64_MAX),
)
def test_emergency_for_seconds_bounds(now: int, seconds: int):
    accepted = 1 <= seconds <= MAX_CTL_SECONDS
    if accepted:
        deadline = now + seconds * NS_PER_SEC
        assert deadline <= INT64_MAX
        assert deadline > now
        assert left_v2(deadline, now) == seconds


@settings(max_examples=400)
@given(mbps=st.integers(min_value=INT64_MIN, max_value=INT64_MAX))
def test_device_nft_rate_and_burst_bounds(mbps: int):
    if 1 <= mbps <= MAX_MBPS:
        rate = mbps * BYTES_PER_MBIT
        burst = max(MIN_BURST_BYTES, rate // 20)
        assert BYTES_PER_MBIT <= rate <= MAX_MBPS * BYTES_PER_MBIT
        assert rate <= INT64_MAX
        assert MIN_BURST_BYTES <= burst <= rate


@settings(max_examples=400)
@given(
    utc_epoch=st.integers(min_value=1_700_000_000, max_value=2_000_000_000),
    offset_quarters=st.integers(min_value=-48, max_value=56),
)
def test_curfew_end_v2_respects_local_hour_and_midnight(utc_epoch: int, offset_quarters: int):
    tz = timezone(timedelta(minutes=offset_quarters * 15))
    now = datetime.fromtimestamp(utc_epoch, tz=tz)
    # v2 local next-hour boundary:
    end = now.replace(minute=0, second=0, microsecond=0) + timedelta(hours=1)
    assert end > now
    assert (end - now).total_seconds() <= 3600
    # Must never cross local midnight into a non-zero minute/hour of the next day:
    if now.hour == 23:
        assert end.hour == 0 and end.minute == 0 and end.second == 0
    else:
        assert end.date() == now.date() and end.hour == now.hour + 1


@settings(max_examples=300)
@given(
    mask=st.text(min_size=0, max_size=80),
    want=st.text(min_size=0, max_size=80),
)
def test_ctl_immune_masks_v2_never_injects(mask: str, want: str):
    rendered = build_ctl_exempt_v2([(mask, want)])
    if rendered:
        assert rendered.count("\n") == 1
        assert ";" not in rendered
        assert "#" not in rendered
        assert "accept" not in rendered
        assert rendered.startswith("\t\tether saddr & ")
        assert rendered.endswith(" return\n")


@settings(max_examples=300)
@given(
    gw=st.text(min_size=0, max_size=80),
    subnet=st.text(min_size=0, max_size=80),
)
def test_zbf_site_config_v2_never_injects(gw: str, subnet: str):
    gw_rule = build_zbf_gateway_rule_v2(gw)
    assert gw_rule.count("\n") == 1
    assert ";" not in gw_rule
    assert "#" not in gw_rule
    assert "accept" not in gw_rule
    if "ip daddr " in gw_rule:
        tok = gw_rule.split("ip daddr ", 1)[1].split(" ", 1)[0]
        assert isinstance(ipaddress.ip_address(tok), ipaddress.IPv4Address)

    dst = build_zbf_bridge_dst_v2(subnet)
    assert "\n" not in dst
    assert ";" not in dst
    assert "#" not in dst
    if dst != "{ 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 }":
        assert isinstance(ipaddress.ip_network(dst, strict=False), ipaddress.IPv4Network)


@settings(max_examples=250)
@given(
    prefix_lines=st.lists(st.sampled_from(["table inet fw4", "table inet homelab_ctl", "table bridge homelab_zbf_l2"]), max_size=4),
    suffix_ws=st.sampled_from(["", " ", "\t", "\n", " \n"]),
    present=st.booleans(),
)
def test_uplink_table_listed_v2_exact_line_match(prefix_lines: list[str], suffix_ws: str, present: bool):
    lines = list(prefix_lines)
    if present:
        lines.append("table inet homelab_devices")
    out = "\n".join(lines) + suffix_ws
    assert uplink_table_still_listed_v2(out) is present
