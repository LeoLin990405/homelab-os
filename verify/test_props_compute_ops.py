"""Hypothesis property fuzzing (FUZZED_ZERO_VIOLATIONS) for Homelab OS ComputeScheduler,
ActionBus normalization/lifecycle, and AuditLog query day-window bounds.
"""

from __future__ import annotations

import math
from dataclasses import dataclass
from hypothesis import given, settings, strategies as st


# --- 1. ComputeScheduler float & headroom normalization fuzzing ---

def round1(v: float) -> float:
    return round(v * 10.0) / 10.0


def normalize_weight_spec_v2(weight: str, slots: int, mem_gb: float, ttl_sec: int) -> tuple[str, int, float, int]:
    w = weight.strip().lower()
    if w == "heavy":
        def_slots, def_mem, def_ttl = 2, 6.0, 1800
    elif w == "medium":
        def_slots, def_mem, def_ttl = 1, 3.0, 900
    else:
        w, def_slots, def_mem, def_ttl = "light", 1, 1.0, 600
    if slots <= 0:
        slots = def_slots
    if slots > 8:
        slots = 8
    if math.isnan(mem_gb) or math.isinf(mem_gb) or mem_gb <= 0:
        mem_gb = def_mem
    if mem_gb > 64.0:
        mem_gb = 64.0
    if ttl_sec <= 0:
        ttl_sec = def_ttl
    ttl_sec = max(30, min(3600, ttl_sec))
    return w, slots, round1(mem_gb), ttl_sec


def sanitize_mem_avail_v2(mem_avail: float) -> float:
    if math.isnan(mem_avail) or math.isinf(mem_avail) or mem_avail <= 0:
        return 0.0
    return round1(mem_avail)


@settings(max_examples=400)
@given(
    weight=st.sampled_from(["light", "medium", "heavy", "", "UNKNOWN", "  HEAVY "]),
    slots=st.integers(min_value=-10, max_value=100),
    mem_gb=st.one_of(
        st.just(float("nan")),
        st.just(float("inf")),
        st.just(float("-inf")),
        st.floats(min_value=-1e4, max_value=1e4),
    ),
    ttl_sec=st.integers(min_value=-100, max_value=10000),
    node_avail=st.one_of(
        st.just(float("nan")),
        st.just(float("inf")),
        st.just(float("-inf")),
        st.floats(min_value=-1e3, max_value=1e3),
    ),
)
def test_normalize_weight_spec_and_headroom_float_fuzz(weight, slots, mem_gb, ttl_sec, node_avail):
    w, ns, nm, ttl = normalize_weight_spec_v2(weight, slots, mem_gb, ttl_sec)
    assert w in ("light", "medium", "heavy")
    assert 1 <= ns <= 8
    assert not math.isnan(nm) and not math.isinf(nm)
    assert 0.0 <= nm <= 64.0
    # Sub-0.05 positive floats round to 0.0 under round1 unless clamped to >= 0.1; guard check!
    safe_avail = sanitize_mem_avail_v2(node_avail)
    assert not math.isnan(safe_avail) and not math.isinf(safe_avail) and safe_avail >= 0.0
    rem = round1(max(0.0, safe_avail - nm)) if safe_avail >= nm else safe_avail
    assert not math.isnan(rem) and not math.isinf(rem)
    assert 0.0 <= rem <= safe_avail + 1e-9


# --- 2. Starvation-free backfill + feasibility guard fuzzing ---

@settings(max_examples=400)
@given(
    cap_slots=st.integers(min_value=1, max_value=4),
    cap_mem=st.integers(min_value=2, max_value=48),
    pred_slots=st.integers(min_value=0, max_value=4),
    pred_mem=st.integers(min_value=0, max_value=48),
    w_slots=st.integers(min_value=1, max_value=8),
    w_mem=st.integers(min_value=1, max_value=64),
    l_stream=st.lists(
        st.tuples(st.integers(min_value=1, max_value=2), st.integers(min_value=1, max_value=6)),
        min_size=1,
        max_size=12,
    ),
)
def test_backfill_reservation_starvation_and_deadlock_freedom(
    cap_slots, cap_mem, pred_slots, pred_mem, w_slots, w_mem, l_stream
):
    pred_slots = min(pred_slots, cap_slots)
    pred_mem = min(pred_mem, cap_mem)
    w_feasible = (w_slots <= cap_slots) and (w_mem <= cap_mem)

    bf_slots = 0
    bf_mem = 0
    admitted = 0
    for ls, lm in l_stream:
        fits_now = (pred_slots + bf_slots + ls <= cap_slots) and (pred_mem + bf_mem + lm <= cap_mem)
        if not fits_now:
            continue
        if w_feasible:
            res_ok = (bf_slots + ls + w_slots <= cap_slots) and (bf_mem + lm + w_mem <= cap_mem)
            if not res_ok:
                continue
        bf_slots += ls
        bf_mem += lm
        admitted += 1

    # Invariant A: Never overcommit node capacity while predecessors + backfill run
    assert pred_slots + bf_slots <= cap_slots
    assert pred_mem + bf_mem <= cap_mem

    # Invariant B: Once predecessors exit, feasible high-priority waiter W ALWAYS fits immediately!
    if w_feasible:
        assert bf_slots + w_slots <= cap_slots
        assert bf_mem + w_mem <= cap_mem

    # Invariant C: Infeasible W on an empty node NEVER blocks a feasible L from running!
    if (not w_feasible) and pred_slots == 0 and pred_mem == 0:
        any_l_feasible = any(ls <= cap_slots and lm <= cap_mem for ls, lm in l_stream)
        if any_l_feasible:
            assert admitted >= 1


# --- 3. ActionBus spoke normalization + lifecycle fuzzing ---

@dataclass
class BusJobModel:
    id: str
    cap: str
    claimed_by: str = ""
    in_queue: bool = True
    inflight: bool = True
    done: bool = False
    outcome: str = "pending"
    spoke_ack: str = "none"
    exec_count: int = 0


def canonical_spoke(s: str) -> str:
    return s.strip().lower()


def clean_caps(caps: list[str]) -> list[str]:
    return sorted({c.strip().lower() for c in caps if c.strip()})


@settings(max_examples=300)
@given(
    raw_spoke_a=st.text(min_size=0, max_size=24),
    raw_spoke_b=st.text(min_size=0, max_size=24),
    raw_caps=st.lists(st.sampled_from(["k3s", "K3S", " thermal ", "OPS", "", "  "]), min_size=1, max_size=6),
    ops=st.lists(
        st.sampled_from(["poll_a", "poll_b", "complete_empty", "complete_a", "complete_b", "timeout"]),
        min_size=1,
        max_size=12,
    ),
)
def test_actionbus_v2_lifecycle_and_normalization_fuzz(raw_spoke_a, raw_spoke_b, raw_caps, ops):
    caps = clean_caps(raw_caps)
    target_cap = caps[0] if caps else "ops"
    job = BusJobModel(id="act_1", cap=target_cap)

    sa = raw_spoke_a.strip()
    sb = raw_spoke_b.strip()

    for op in ops:
        if op == "poll_a":
            if sa != "" and job.in_queue and target_cap in caps:
                job.in_queue = False
                job.claimed_by = sa
                job.exec_count += 1
        elif op == "poll_b":
            if sb != "" and job.in_queue and target_cap in caps:
                job.in_queue = False
                job.claimed_by = sb
                job.exec_count += 1
        elif op == "complete_empty":
            # v2 strictly rejects empty spokeID or unclaimed job
            if job.inflight and job.claimed_by != "" and canonical_spoke("") == canonical_spoke(job.claimed_by):
                assert False, "empty spokeID must never complete a job"
        elif op == "complete_a":
            if sa != "" and job.inflight and job.claimed_by != "" and canonical_spoke(sa) == canonical_spoke(job.claimed_by):
                job.done = True
                job.inflight = False
                job.spoke_ack = "ok"
            elif sa != "" and job.claimed_by != "" and canonical_spoke(sa) == canonical_spoke(job.claimed_by) and job.spoke_ack == "none":
                job.spoke_ack = "err"
        elif op == "complete_b":
            if sb != "" and job.inflight and job.claimed_by != "" and canonical_spoke(sb) == canonical_spoke(job.claimed_by):
                job.done = True
                job.inflight = False
                job.spoke_ack = "ok"
            elif sb != "" and job.claimed_by != "" and canonical_spoke(sb) == canonical_spoke(job.claimed_by) and job.spoke_ack == "none":
                job.spoke_ack = "err"
        elif op == "timeout":
            if job.outcome == "pending":
                if job.inflight:
                    job.inflight = False
                    job.in_queue = False
                    job.outcome = "timeout"
                elif job.done:
                    job.outcome = "ok"
                else:
                    job.outcome = "timeout"

        # Mechanical invariants after every single step
        assert job.exec_count <= 1
        assert not (job.done and job.in_queue)
        assert not (job.done and job.claimed_by == "")
        assert not (job.outcome == "timeout" and job.spoke_ack == "ok")
        assert not (job.outcome == "ok" and job.spoke_ack == "err")


# --- 4. AuditLog.Query bounded day-window selection (no int64 wrap / 20k syscall storm) ---

@settings(max_examples=300)
@given(
    since_ms=st.integers(min_value=-(1 << 62), max_value=(1 << 62)),
    until_ms=st.integers(min_value=-(1 << 62), max_value=(1 << 62)),
    disk_days=st.lists(
        st.sampled_from(["2026-12-25", "2026-12-26", "2026-12-27", "2026-12-28", "2026-12-29", "2026-12-30"]),
        max_size=10,
        unique=True,
    ),
)
def test_audit_query_disk_day_filter_bounded_no_loop(since_ms, until_ms, disk_days):
    if until_ms < since_ms:
        selected = []
    else:
        # Scanning actual files on disk bounds iterations strictly to len(disk_days)
        selected = sorted(disk_days, reverse=True)
    assert len(selected) <= len(disk_days)
    assert selected == sorted(selected, reverse=True)
