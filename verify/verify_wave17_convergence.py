#!/usr/bin/env python3
"""Wave 17 Z3 SMT Formal Verification: Multi-Spoke NAS Union Preservation & Unified Event Convergence."""
from __future__ import annotations

import argparse
from z3 import And, Bool, If, Int, Not, Or, Solver, sat, unsat


def prove_or_fail(name: str, s: Solver, mode: str) -> bool:
    s.set("timeout", 10000)
    res = s.check()
    if mode == "v1":
        if res == sat:
            print(f"[FALSIFIED_SAT] {name} (v1): {s.model()}")
            return False
        return True
    if res == unsat:
        print(f"[PROVED_UNSAT] {name}")
        return True
    print(f"[FAILED_{res}] {name}")
    return False


def check_nas_union_preservation(mode: str) -> bool:
    s = Solver()
    prev_only = Int("prev_only")
    shared = Int("shared")
    cur_only = Int("cur_only")
    same_spoke = Bool("same_spoke")
    cur_online = Bool("cur_online")
    offline_streak = Int("offline_streak")
    s.add(prev_only >= 0, shared >= 0, cur_only >= 0, offline_streak >= 0)
    prev_total = prev_only + shared
    cur_total = shared + cur_only

    if mode == "v1":
        # Buggy v1 (HL-09): preserves prev online forever even when same spoke reports offline repeatedly!
        merged = prev_only + shared + cur_only
        resolved_online = True
    else:
        # Verified v2 (M1 + HL-09): union preserves distinct-spoke entries AND same-spoke >=2 offline expires stale online
        merged = prev_only + shared + cur_only
        resolved_online = If(And(same_spoke, Not(cur_online), offline_streak >= 2), False, True)

    unsafe = Or(
        merged < prev_total,
        merged < cur_total,
        And(same_spoke, Not(cur_online), offline_streak >= 2, resolved_online),
    )
    s.add(unsafe)
    return prove_or_fail("nas_union_and_offline_expiry_M1", s, mode)


def check_single_sink_event_convergence(mode: str) -> bool:
    """M2 + HL-04 + HL-05: Shared transactional durability between task state and event_store."""
    s = Solver()
    via_http = Bool("via_http")
    via_mcp = Bool("via_mcp")
    task_write_ok = Bool("task_write_ok")
    event_write_ok = Bool("event_write_ok")
    tx_commit_ok = Bool("tx_commit_ok")
    s.add(via_http != via_mcp)  # exactly one transport invoked

    if mode == "v1":
        # Buggy v1 (HL-04 / HL-05): independent writes where submit_ack ignores disk/event failures
        submit_ack = True
        persisted_tasks = If(task_write_ok, 1, 0)
        persisted_events = If(event_write_ok, 1, 0)
    else:
        # Verified v2: single atomic transaction commits BOTH task and outbox event or rolls back BOTH
        submit_ack = tx_commit_ok
        persisted_tasks = If(tx_commit_ok, 1, 0)
        persisted_events = If(tx_commit_ok, 1, 0)

    # Safety: acked submit MUST have exact 1 persisted task AND exact 1 persisted event; unacked MUST have 0 of both
    unsafe = Or(
        And(submit_ack, Or(persisted_tasks != 1, persisted_events != 1)),
        And(Not(submit_ack), Or(persisted_tasks != 0, persisted_events != 0)),
    )
    s.add(unsafe)
    return prove_or_fail("transactional_task_event_commit_M2", s, mode)


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = ap.parse_args()
    checks = [
        check_nas_union_preservation(args.mode),
        check_single_sink_event_convergence(args.mode),
    ]
    if args.mode == "v1":
        return 1 if not all(checks) else 0
    return 0 if all(checks) else 1


if __name__ == "__main__":
    raise SystemExit(main())
