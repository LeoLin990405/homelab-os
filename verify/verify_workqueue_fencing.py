#!/usr/bin/env python3
"""Wave 14 Z3 SMT Formal Verification: Big-Tech WorkQueue Fencing, Backoff/DLQ, Video Boost Preemption, Circuit Breaker."""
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


def check_kleppmann_fencing_and_dlq(mode: str) -> bool:
    s = Solver()
    cur_fence = Int("cur_fence")
    worker_fence = Int("worker_fence")
    attempt = Int("attempt")
    max_attempts = Int("max_attempts")
    s.add(cur_fence >= 1, worker_fence >= 0, attempt >= 1, max_attempts >= 1, max_attempts <= 10)

    if mode == "v1":
        # Buggy v1: accepts completion without checking worker_fence == cur_fence
        accepted = Bool("accepted")
        s.add(accepted == True)
        # And retries forever even when attempt >= max_attempts
        next_dlq = False
    else:
        accepted = (worker_fence == cur_fence)
        next_dlq = (attempt >= max_attempts)

    unsafe = Or(
        And(worker_fence != cur_fence, accepted),
        And(attempt >= max_attempts, Not(next_dlq)),
    )
    s.add(unsafe)
    return prove_or_fail("workqueue_fencing_and_dlq_WQ2_WQ3", s, mode)


def check_video_boost_preemption(mode: str) -> bool:
    s = Solver()
    video_boost = Bool("video_boost")
    hi_active = Int("hi_active")
    batch_running = Int("batch_running")
    job_prio = Int("job_prio")
    s.add(hi_active >= 0, batch_running >= 0, job_prio >= 0, job_prio <= 4)

    if mode == "v1":
        # Buggy v1: only throttles L3 when video_boost is manually on, ignoring active L0/L1 hi_active
        max_prio = If(Or(video_boost, hi_active > 0), 3, 4)
        batch_ok = If(And(video_boost, job_prio == 3), batch_running < 1, True)
        admitted = And(job_prio <= max_prio, batch_ok)
    else:
        # Verified v2 (HL-07): BOTH video_boost AND hi_active > 0 yield L4 and cap L3_batch <= 1
        hi_pressure = Or(video_boost, hi_active > 0)
        max_prio = If(hi_pressure, 3, 4)
        batch_ok = If(And(hi_pressure, job_prio == 3), batch_running < 1, True)
        admitted = And(job_prio <= max_prio, batch_ok)

    unsafe = Or(
        And(video_boost, job_prio == 4, admitted),
        And(hi_active > 0, job_prio == 4, admitted),
        And(video_boost, job_prio == 3, batch_running >= 1, admitted),
        And(hi_active > 0, job_prio == 3, batch_running >= 1, admitted),
    )
    s.add(unsafe)
    return prove_or_fail("video_boost_preemption_WQ4", s, mode)


def check_circuit_breaker(mode: str) -> bool:
    s = Solver()
    consec_fails = Int("consec_fails")
    threshold = Int("threshold")
    now_ms = Int("now_ms")
    open_until_ms = Int("open_until_ms")
    s.add(consec_fails >= 0, threshold == 3, now_ms >= 0, open_until_ms >= 0)

    if mode == "v1":
        # Buggy v1: never routes to fallback even when open and within cooldown
        use_fallback = False
    else:
        is_open = consec_fails >= threshold
        use_fallback = And(is_open, now_ms < open_until_ms)

    unsafe = And(consec_fails >= threshold, now_ms < open_until_ms, Not(use_fallback))
    s.add(unsafe)
    return prove_or_fail("circuit_breaker_fallback_WQ5", s, mode)


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = ap.parse_args()
    checks = [
        check_kleppmann_fencing_and_dlq(args.mode),
        check_video_boost_preemption(args.mode),
        check_circuit_breaker(args.mode),
    ]
    if args.mode == "v1":
        return 1 if not all(checks) else 0
    return 0 if all(checks) else 1


if __name__ == "__main__":
    raise SystemExit(main())
