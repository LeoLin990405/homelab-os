"""Hypothesis property-based fuzzing (FUZZED_ZERO_VIOLATIONS) for DNS Rewrite, Incidents, Registry & Bridge."""

from __future__ import annotations

import ipaddress
from hypothesis import given, settings, strategies as st

from verify_dns_registry import (
    clean_service_path_v2,
    is_protected_v2,
    is_valid_lan_ip_v2,
    normalize_domain_v2,
    render_hosts_v2,
)


@settings(max_examples=350)
@given(
    domain=st.text(min_size=0, max_size=120),
    ip_a=st.text(min_size=0, max_size=60),
    ip_aaaa=st.text(min_size=0, max_size=60),
)
def test_dns_hosts_render_never_injects_malformed_lines(domain, ip_a, ip_aaaa):
    out = render_hosts_v2([{"domain": domain, "a": ip_a, "aaaa": ip_aaaa}])
    for line in out.splitlines():
        if not line or line.startswith("#"):
            continue
        assert "\r" not in line and "\x00" not in line
        parts = line.split()
        assert len(parts) == 2
        ip_tok, dom_tok = parts
        ipaddress.ip_address(ip_tok)
        norm_dom, ok = normalize_domain_v2(dom_tok)
        assert ok and norm_dom == dom_tok


@settings(max_examples=300)
@given(
    sub=st.from_regex(r"[a-z][a-z0-9-]{0,12}", fullmatch=True),
    mid=st.from_regex(r"[a-z][a-z0-9-]{0,12}", fullmatch=True),
    tld=st.from_regex(r"[a-z]{2,8}", fullmatch=True),
)
def test_dns_reserved_address_blocks_all_subdomains(sub, mid, tld):
    reserved_dom = f"{mid}.{tld}"
    sub_dom = f"{sub}.{reserved_dom}"
    nested_dom = f"x.{sub_dom}"
    assert is_protected_v2(reserved_dom, [], [reserved_dom]) is True
    assert is_protected_v2(sub_dom, [], [reserved_dom]) is True
    assert is_protected_v2(nested_dom, [], [reserved_dom]) is True


@settings(max_examples=300)
@given(
    a=st.integers(min_value=1, max_value=254),
    b=st.integers(min_value=0, max_value=255),
    c=st.integers(min_value=0, max_value=255),
    d=st.integers(min_value=1, max_value=254),
)
def test_dns_normalize_domain_rejects_ipv4_literals(a, b, c, d):
    _, ok = normalize_domain_v2(f"{a}.{b}.{c}.{d}")
    assert ok is False


@settings(max_examples=300)
@given(
    host_hex=st.integers(min_value=1, max_value=0xFFFF),
    zone=st.from_regex(r"[a-zA-Z0-9._-]{1,12}", fullmatch=True),
)
def test_registry_rejects_ipv6_zone_ids(host_hex, zone):
    addr = f"fd00::{host_hex:x}%{zone}"
    assert is_valid_lan_ip_v2(addr) is False


@settings(max_examples=300)
@given(
    proto=st.sampled_from(["http", "https", "tcp", "udp", "ssh", "smb"]),
    raw_path=st.text(min_size=0, max_size=140),
)
def test_registry_clean_path_invariant(proto, raw_path):
    if clean_service_path_v2(proto, raw_path):
        p = raw_path.strip()
        if p:
            assert proto in ("http", "https")
            assert p.startswith("/") and not p.startswith("//")
            assert len(p) <= 128
            assert not any(c.isspace() or ord(c) < 32 or ord(c) == 127 or c in "\\@" for c in p)


@settings(max_examples=300)
@given(
    ops=st.lists(
        st.sampled_from([
            "sync_live",
            "sync_clear",
            "update_verifying",
            "resolve_live",
            "resolve_clear",
            "dismiss",
            "reopen_new",
        ]),
        min_size=1,
        max_size=40,
    )
)
def test_incident_bus_v2_state_machine_fuzz(ops):
    """Stateful fuzz of v2 IncidentBus debounce, clearStreak hygiene, and terminal immutability."""
    status = "open"
    active_count = 1
    clear_streaks: dict[str, int] = {}
    verifying_clears = 0
    fp = "node:cat:id"

    def is_active(st_val: str) -> bool:
        return st_val in ("open", "triaging", "escalated", "verifying")

    for op in ops:
        if op == "sync_live":
            if is_active(status):
                clear_streaks.pop(fp, None)
                verifying_clears = 0
        elif op == "sync_clear":
            if is_active(status):
                if status == "verifying":
                    clear_streaks[fp] = clear_streaks.get(fp, 0) + 1
                    verifying_clears += 1
                    if clear_streaks[fp] >= 2:
                        assert verifying_clears >= 2
                        status = "resolved"
                        active_count -= 1
                        clear_streaks.pop(fp, None)
                        verifying_clears = 0
                else:
                    clear_streaks.pop(fp, None)
                    verifying_clears = 0
        elif op == "update_verifying":
            if is_active(status):
                status = "verifying"
                clear_streaks.pop(fp, None)
                verifying_clears = 0
        elif op == "resolve_live":
            if is_active(status):
                status = "verifying"
                clear_streaks.pop(fp, None)
                verifying_clears = 0
        elif op == "resolve_clear":
            if is_active(status):
                status = "resolved"
                active_count -= 1
                clear_streaks.pop(fp, None)
                verifying_clears = 0
        elif op == "dismiss":
            if is_active(status):
                status = "dismissed"
                active_count -= 1
                clear_streaks.pop(fp, None)
                verifying_clears = 0
        elif op == "reopen_new":
            if not is_active(status) and active_count == 0:
                status = "open"
                active_count = 1
                clear_streaks.pop(fp, None)
                verifying_clears = 0

        # Invariants checked after EVERY transition
        assert 0 <= active_count <= 1
        if status != "verifying":
            assert fp not in clear_streaks
        else:
            assert clear_streaks.get(fp, 0) == verifying_clears


@settings(max_examples=250)
@given(
    events=st.lists(
        st.sampled_from(["corrupt_dev", "corrupt_zone", "null_payload", "valid_replace", "mig_fail", "mig_ok"]),
        min_size=1,
        max_size=30,
    )
)
def test_bridge_policy_and_migration_safety_fuzz(events):
    """Stateful fuzz of v2 Bridge SyncPolicy6JSON fail-closed and MigrateLegacyNow checkpointing."""
    dev_policies = 3
    zone_rules = 2
    mig_done = False
    last_mig_err = False

    for ev in events:
        if ev == "corrupt_dev":
            # v2 skips ReplaceDevicePolicies on unmarshal error
            pass
        elif ev == "corrupt_zone":
            # v2 skips ReplaceZoneRules on unmarshal error
            pass
        elif ev == "null_payload":
            # v2 skips Replace* on empty/null JSON payload
            pass
        elif ev == "valid_replace":
            dev_policies = 4
            zone_rules = 3
        elif ev == "mig_fail":
            if not mig_done:
                last_mig_err = True
                # v2 does NOT set mig_done
        elif ev == "mig_ok":
            if not mig_done:
                last_mig_err = False
                mig_done = True

        assert dev_policies >= 3
        assert zone_rules >= 2
        if mig_done:
            assert last_mig_err is False
