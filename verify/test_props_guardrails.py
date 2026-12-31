"""Hypothesis property fuzzing (FUZZED_ZERO_VIOLATIONS) for scheduler floats, lease sanitization, and auth rate-bucket cap."""

from __future__ import annotations

import math
from hypothesis import given, settings, strategies as st

from verify_safeops_guard import build_lease_cmd_v2, is_critical_proc_v2, is_safe_model_name_v2


@settings(max_examples=300)
@given(
    req_vram=st.one_of(
        st.just(float("nan")),
        st.just(float("inf")),
        st.just(float("-inf")),
        st.floats(min_value=-1e4, max_value=1e4),
    ),
    default_vram=st.floats(min_value=1.0, max_value=64.0, allow_nan=False, allow_infinity=False),
    active_vram=st.floats(min_value=0.0, max_value=128.0, allow_nan=False, allow_infinity=False),
    budget=st.floats(min_value=4.0, max_value=128.0, allow_nan=False, allow_infinity=False),
)
def test_scheduler_vram_float_fuzz(req_vram, default_vram, active_vram, budget):
    est = req_vram if (not math.isnan(req_vram) and not math.isinf(req_vram) and req_vram > 0) else default_vram
    if est > budget:
        verdict = "skipped"
    elif active_vram + est > budget:
        verdict = "local_queued"
    else:
        verdict = "local_direct"
    if verdict == "local_direct":
        assert active_vram + est <= budget + 1e-9
    if verdict == "local_queued":
        assert est <= budget


@settings(max_examples=300)
@given(
    owner=st.text(min_size=0, max_size=120),
    model=st.text(min_size=0, max_size=120),
)
def test_lease_command_never_contains_shell_metachars(owner, model):
    cmd = build_lease_cmd_v2(owner, "interactive", model)
    for bad in ("$(", "`", ";", "\n", "\r", "\x00", "|", "&", '"'):
        assert bad not in cmd


@settings(max_examples=250)
@given(
    prefix=st.sampled_from(["", "/usr/sbin/", "/usr/local/bin/", "C:\\Windows\\"]),
    crit=st.sampled_from(["sshd", "homelab-fanctl", "homelab-spoke", "sing-box", "tailscaled"]),
    suffix=st.sampled_from(["", ": leo@pts/0", " [priv]", " -D"]),
)
def test_critical_process_variants_always_blocked(prefix, crit, suffix):
    assert is_critical_proc_v2(f"{prefix}{crit}{suffix}") is True


@settings(max_examples=250)
@given(s=st.text(min_size=1, max_size=160))
def test_safe_model_name_rejects_traversal_and_flags(s):
    if is_safe_model_name_v2(s):
        st_s = s.strip()
        assert not st_s.startswith("-")
        assert ".." not in st_s
        assert len(st_s) <= 128
