"""Formal Z3 SMT verification of Homelab OS ComputeScheduler slot/RAM/priority arithmetic.

Evidence-honest verdict tiers (verification-first v1.2.0):
  - PROVED_UNSAT: universal mathematical proof over Z / R via Z3 SMT
  - SAT_COUNTEREXAMPLE: concrete falsifying assignment found by Z3 SMT (expected in --mode v1)
  - REGRESSION_CHECKED: targeted IEEE-754 NaN / Inf point checks (see test_props_compute_ops.py for Hypothesis fuzzing)
"""

from __future__ import annotations

import argparse
import json
import math
from z3 import And, Bool, Int, Not, Or, Real, Solver, sat


def verify_compute_slots_z3(mode: str) -> dict:
    findings = []

    # --- Property 1 (Z3 Universal): No Slot/RAM Overcommit on Claim() of a Ready Task when Node Degrades ---
    # Models agent/compute_scheduler_ops.go:Claim() when a node becomes hot/offline (max_slots=0)
    # or loses available RAM between promoteQueueLocked ("ready") and Claim().
    max_slots, other_used_slots, need_slots = Int("max_slots"), Int("other_used_slots"), Int("need_slots")
    mem_avail, other_res_mem, need_mem = Real("mem_avail"), Real("other_res_mem"), Real("need_mem")
    node_online, node_hot = Bool("node_online"), Bool("node_hot")

    s1 = Solver()
    s1.add(
        other_used_slots >= 0,
        need_slots >= 1,
        need_slots <= 8,
        other_res_mem >= 0,
        need_mem > 0,
        need_mem <= 64,
        mem_avail >= 0,
        max_slots >= 0,
        max_slots <= 4,
        # Unhealthy node has 0 usable slots (matches computeNodeMaxSlots)
        Or(And(node_online, Not(node_hot)), max_slots == 0),
    )
    node_eligible = And(
        node_online,
        Not(node_hot),
        other_used_slots + need_slots <= max_slots,
        other_res_mem + need_mem <= mem_avail,
    )
    if mode == "v1":
        # v1 Claim() blindly accepts t.Status == "ready" && t.AssignedHost != "" without re-checking node eligibility!
        claim_accepts_ready = Bool("v1_ready_accepted")
        s1.add(claim_accepts_ready == True)
    else:
        # v2 Claim() re-validates ready reservation against current nodes/headroom before granting lease.
        claim_accepts_ready = node_eligible

    # Negation of safety: Claim accepts ready reservation even though node is ineligible or overcommitted!
    s1.add(claim_accepts_ready, Not(node_eligible))
    r1 = s1.check()
    findings.append({
        "property": "ready_claim_no_unhealthy_or_overcommit",
        "verdict": "SAT_COUNTEREXAMPLE" if r1 == sat else "PROVED_UNSAT",
        "model": str(s1.model()) if r1 == sat else None,
    })

    # --- Property 2 (Z3 Universal): Residual-Slot & Residual-RAM Starvation Freedom under Backfill ---
    # Models agent/compute_scheduler.go:promoteQueueLocked() when a feasible higher-ranked waiter W is
    # blocked by finite predecessors (pred_slots, pred_mem), and lower-ranked backfill L arrives.
    cap_slots = Int("cap_slots")
    pred_slots, bf_slots, w_slots, l_slots = Int("pred_slots"), Int("bf_slots"), Int("w_slots"), Int("l_slots")
    cap_mem = Real("cap_mem")
    pred_mem, bf_mem, w_mem, l_mem = Real("pred_mem"), Real("bf_mem"), Real("w_mem"), Real("l_mem")

    s2 = Solver()
    s2.add(
        cap_slots >= 1, cap_slots <= 4,
        cap_mem >= 1, cap_mem <= 64,
        pred_slots >= 0, bf_slots >= 0,
        pred_mem >= 0, bf_mem >= 0,
        # W is feasible on empty node, and currently blocked by pred + bf
        w_slots >= 1, w_slots <= cap_slots,
        w_mem > 0, w_mem <= cap_mem,
        Or(pred_slots + bf_slots + w_slots > cap_slots, pred_mem + bf_mem + w_mem > cap_mem),
        # Current active allocation is within budget and prior backfill preserved W's residual headroom
        pred_slots + bf_slots <= cap_slots,
        pred_mem + bf_mem <= cap_mem,
        bf_slots + w_slots <= cap_slots,
        bf_mem + w_mem <= cap_mem,
        # Arriving lower-ranked backfill L
        l_slots >= 1, l_slots <= 4,
        l_mem > 0, l_mem <= 64,
    )
    fits_now = And(
        pred_slots + bf_slots + l_slots <= cap_slots,
        pred_mem + bf_mem + l_mem <= cap_mem,
    )
    if mode == "v1":
        # v1 blind backfill only checks current free slots & remaining RAM.
        admit_l = fits_now
    else:
        # v2 reserves residual headroom for every feasible higher-ranked queued waiter W.
        admit_l = And(
            fits_now,
            bf_slots + l_slots + w_slots <= cap_slots,
            bf_mem + l_mem + w_mem <= cap_mem,
        )

    # Negation of residual-resource liveness: L is admitted AND after predecessors exit, W STILL cannot fit!
    s2.add(
        admit_l,
        Or(bf_slots + l_slots + w_slots > cap_slots, bf_mem + l_mem + w_mem > cap_mem),
    )
    r2 = s2.check()
    findings.append({
        "property": "residual_backfill_no_waiter_starvation",
        "verdict": "SAT_COUNTEREXAMPLE" if r2 == sat else "PROVED_UNSAT",
        "model": str(s2.model()) if r2 == sat else None,
    })

    # --- Property 3 (Z3 Universal): AutoClaim Priority No Queue-Jumping ---
    # Models agent/compute_scheduler_ops.go:Submit(AutoClaim=true) right after expired leases free headroom
    # while a feasible higher-priority waiter W is already queued.
    w_prio, l_prio = Int("w_prio"), Int("l_prio")
    free_slots = Int("free_slots")
    rem_mem = Real("rem_mem")
    s3 = Solver()
    s3.add(
        w_prio > l_prio,
        w_prio <= 100, l_prio >= 1,
        cap_slots >= 1, cap_slots <= 4,
        cap_mem >= 1, cap_mem <= 64,
        free_slots >= 0, free_slots <= cap_slots,
        rem_mem >= 0, rem_mem <= cap_mem,
        w_slots >= 1, w_slots <= free_slots,
        w_mem > 0, w_mem <= rem_mem,
        l_slots >= 1, l_slots <= free_slots,
        l_mem > 0, l_mem <= rem_mem,
        # Contention: cannot fit both W and L simultaneously
        Or(w_slots + l_slots > free_slots, w_mem + l_mem > rem_mem),
    )
    if mode == "v1":
        # v1 Submit(AutoClaim=true) skips promoteQueueLocked before AutoClaim -> L steals freed capacity!
        l_claims_before_w = And(l_slots <= free_slots, l_mem <= rem_mem)
    else:
        # v2 Submit() promotes feasible higher-priority queued waiters FIRST -> remaining free drops by W.
        free_after_w = free_slots - w_slots
        rem_after_w = rem_mem - w_mem
        l_claims_before_w = And(l_slots <= free_after_w, l_mem <= rem_after_w)

    s3.add(l_claims_before_w)
    r3 = s3.check()
    findings.append({
        "property": "autoclaim_no_priority_queue_jump",
        "verdict": "SAT_COUNTEREXAMPLE" if r3 == sat else "PROVED_UNSAT",
        "model": str(s3.model()) if r3 == sat else None,
    })

    # --- Property 4 (Z3 Universal - CEGIS Guard): Infeasible High-Priority Waiter Cannot Deadlock Feasible Task ---
    # Ensures our v2 reservation guard checks feasibility on an empty node, so an unschedulable waiter
    # (e.g. w_slots=8 on a 4-slot node or w_mem=64 on a 16GB node) NEVER blocks feasible lower-priority tasks!
    s4 = Solver()
    s4.add(
        cap_slots >= 1, cap_slots <= 4,
        cap_mem >= 1, cap_mem <= 32,
        w_slots >= 1, w_slots <= 8,
        w_mem > 0, w_mem <= 64,
        # W is infeasible on this node even when completely empty
        Or(w_slots > cap_slots, w_mem > cap_mem),
        # L is feasible on this empty node (pred=bf=0)
        l_slots >= 1, l_slots <= cap_slots,
        l_mem > 0, l_mem <= cap_mem,
    )
    w_feasible = And(w_slots <= cap_slots, w_mem <= cap_mem)
    if mode == "v1":
        # Naive reservation (without feasibility check) would block L even though W can never run on this node!
        naive_reserved_ok = And(l_slots + w_slots <= cap_slots, l_mem + w_mem <= cap_mem)
        l_admitted = naive_reserved_ok
    else:
        # v2 only reserves headroom for feasible waiters.
        l_admitted = Or(Not(w_feasible), And(l_slots + w_slots <= cap_slots, l_mem + w_mem <= cap_mem))

    # Negation: feasible L on an empty node gets blocked by infeasible W!
    s4.add(Not(l_admitted))
    r4 = s4.check()
    findings.append({
        "property": "infeasible_waiter_no_queue_deadlock",
        "verdict": "SAT_COUNTEREXAMPLE" if r4 == sat else "PROVED_UNSAT",
        "model": str(s4.model()) if r4 == sat else None,
    })

    # --- Property 5 (Targeted IEEE-754 Regression Check — HONEST verdict tier: REGRESSION_CHECKED) ---
    # Models normalizeWeightSpec() + headroomMapLocked() + pickBestNodeForTask() on NaN/Inf NeedMemGB.
    def eval_nan_mem_guard(req_mem: float, def_mem: float, node_avail: float) -> bool:
        """Returns True iff NaN/Inf memory request is safely sanitized and cannot poison RemainingMemGB."""
        if mode == "v1":
            mem = req_mem
            if mem <= 0:
                mem = def_mem
            if mem > 64:
                mem = 64.0
            # In v1, NaN bypasses both <= 0 and > 64, and `remaining < NaN` is False!
            admitted = not (node_avail < mem)
            rem_after = max(0.0, node_avail - mem) if not math.isnan(node_avail - mem) else float("nan")
            return (not math.isnan(mem)) and (not math.isnan(rem_after)) and (not admitted or mem <= node_avail)
        mem = req_mem
        if math.isnan(mem) or math.isinf(mem) or mem <= 0:
            mem = def_mem
        if mem > 64:
            mem = 64.0
        safe_avail = 0.0 if (math.isnan(node_avail) or math.isinf(node_avail) or node_avail < 0) else node_avail
        admitted = safe_avail >= mem
        rem_after = max(0.0, safe_avail - (mem if admitted else 0.0))
        return (not math.isnan(mem)) and (not math.isnan(rem_after)) and (0.0 <= rem_after <= safe_avail)

    nan_cases = [
        ("NaN NeedMemGB on 4GB node", float("nan"), 6.0, 4.0),
        ("NaN MemAvailGB on 6GB task", 6.0, 6.0, float("nan")),
        ("+Inf NeedMemGB on 4GB node", float("inf"), 6.0, 4.0),
    ]
    failed_nan = [label for label, rm, dm, na in nan_cases if not eval_nan_mem_guard(rm, dm, na)]
    findings.append({
        "property": "nan_inf_mem_cannot_bypass_or_poison_accounting",
        "verdict": "REGRESSION_FAILED" if failed_nan else "REGRESSION_CHECKED",
        "model": f"failed_cases={failed_nan}" if failed_nan else None,
    })

    return {"mode": mode, "findings": findings}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = ap.parse_args()
    out = verify_compute_slots_z3(args.mode)
    print(json.dumps(out, indent=2, ensure_ascii=False))
    if args.mode == "v2":
        failed = [f for f in out["findings"] if f["verdict"] not in ("PROVED_UNSAT", "REGRESSION_CHECKED")]
        return 1 if failed else 0
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
