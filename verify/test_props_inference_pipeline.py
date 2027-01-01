"""Hypothesis live-code property tests for Wave 9: Inference Envelope & Pipeline SleepAfterGuard."""

from __future__ import annotations

import re
import sys
from pathlib import Path

from hypothesis import given, settings
from hypothesis import strategies as st

SCRIPTS_DIR = Path(__file__).resolve().parent.parent / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

from homelab_fleet_tune import (  # noqa: E402
    ALWAYS_ON_PROTECTED_NODES,
    ELASTIC_SLEEP_ALLOWLIST,
    sleep_after_candidates,
    validate_omlx_kv_and_envelope,
)


@given(
    hosts=st.lists(
        st.sampled_from([
            "leo-01", "leo-02", "leo-03", "n305",
            "flash", "nucbox", "m4a", "m5",
            "ha500", "gen8", "xiaobao", "q2c",
            "n100", "datang", "r4s", "r6s", "ap-main",
        ]),
        max_size=12,
    )
)
@settings(max_examples=250)
def test_sleep_after_never_touches_always_on(hosts):
    selected = sleep_after_candidates(hosts)
    for h in selected:
        assert h in ELASTIC_SLEEP_ALLOWLIST
        assert h not in ALWAYS_ON_PROTECTED_NODES


PROTECTED_S5_HOSTS = ("nucbox", "flash", "m4a", "m5", "ha500", "gen8", "n100")
ALLOWED_S5_LINUX_HOSTS = frozenset({"leo-01", "leo-02", "leo-03"})


def _assert_pipeline_sleep_guard(script_path: Path) -> None:
    src = script_path.read_text(encoding="utf-8", errors="ignore")
    m = re.search(r"if\s+hl\s+not\s+in\s+\(([^)]+)\):", src)
    assert m is not None, f"Expected elastic sleep allowlist in {script_path}"
    allowlist_expr = m.group(1)
    for protected in PROTECTED_S5_HOSTS:
        assert protected not in allowlist_expr, (
            f"Always-on node {protected!r} leaked into S5 sleep allowlist in {script_path}"
        )
    parsed_hosts = set(re.findall(r'["\']([^"\']+)["\']', allowlist_expr))
    assert parsed_hosts, f"Empty S5 sleep allowlist in {script_path}"
    assert parsed_hosts.issubset(ALLOWED_S5_LINUX_HOSTS), (
        f"Unexpected non-elastic host(s) {parsed_hosts - ALLOWED_S5_LINUX_HOSTS} in {script_path}"
    )


def test_repo_homelab_pipeline_script_excludes_always_on():
    """Direct in-repo source guard against regression in scripts/homelab_pipeline.py."""
    repo_script = SCRIPTS_DIR / "homelab_pipeline.py"
    assert repo_script.is_file(), f"Missing version-controlled pipeline script: {repo_script}"
    _assert_pipeline_sleep_guard(repo_script)


def test_live_homelab_pipeline_script_excludes_nucbox():
    """Direct source guard against regression in ~/bin/homelab-pipeline (and symlink parity)."""
    p = Path.home() / "bin" / "homelab-pipeline"
    if not p.exists():
        return
    _assert_pipeline_sleep_guard(p)
    repo_script = (SCRIPTS_DIR / "homelab_pipeline.py").resolve()
    if p.is_symlink():
        assert p.resolve() == repo_script, f"~/bin/homelab-pipeline points to {p.resolve()}, expected {repo_script}"


@given(
    scheme=st.sampled_from(["turboquant", "affine4", "affine8", "invalid"]),
    bits=st.sampled_from([2.0, 2.5, 3.0, 3.5, 4.0, 6.0, 8.0, 16.0]),
    hot_gb=st.floats(min_value=0.0, max_value=48.0, allow_nan=False, allow_infinity=False),
    pinned_gb=st.floats(min_value=10.0, max_value=30.0, allow_nan=False, allow_infinity=False),
    ttl=st.integers(min_value=0, max_value=3600),
)
@settings(max_examples=250)
def test_omlx_kv_and_envelope_invariants(scheme, bits, hot_gb, pinned_gb, ttl):
    res = validate_omlx_kv_and_envelope(
        scheme=scheme,
        bits=bits,
        hot_cache_gb=hot_gb,
        total_ram_gb=128.0,
        pinned_gb=pinned_gb,
        omni_gb=22.5,
        os_reserve_gb=24.0,
        secondary_ttl_sec=ttl,
    )
    if res["ok"]:
        assert (scheme == "affine8" and bits == 8.0) or (scheme == "affine4" and bits == 4.0) or (scheme == "turboquant" and bits in {2.0, 2.5, 3.0, 3.5, 4.0, 6.0, 8.0})
        assert 0.0 < hot_gb <= 32.0
        assert res["totalResidentGb"] <= 96.0
        assert ttl > 0
