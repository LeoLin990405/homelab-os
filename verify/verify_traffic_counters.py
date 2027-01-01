"""Formal Z3 SMT verification of Homelab OS traffic counter deltas, rate bounds, and rollover safety.

Models the exact arithmetic and guard logic in:
  - agent/internal/traffic/traffic_record.go (RecordConnections dtSec/gapDetected, round3/round4)
  - agent/internal/traffic/traffic_record_dims.go (appendRate, reconcileMihomoTotalsLocked)
  - agent/internal/traffic/traffic_storage.go (migrateLegacy proportional split)

Evidence-honest verdict tiers (verification-first v1.2.0+):
  - PROVED_UNSAT: universal mathematical proof over R/Z/BitVec via Z3 SMT (strict r == unsat; unknown fails)
  - REGRESSION_CHECKED: targeted IEEE-754 NaN / float64 rounding witness check (paired with Hypothesis fuzzing in test_props_mcp_aiassets.py)
"""

from __future__ import annotations

import argparse
import json
from z3 import BitVec, BitVecVal, If, Int, Not, Or, Real, RealVal, Solver, ToReal, UGE, UGT, ULE, ULT, sat, unsat

MAX_INT64 = (1 << 63) - 1
MAX_UINT64 = (1 << 64) - 1
MAX_INT32 = (1 << 31) - 1


def verify_traffic_counters(mode: str) -> dict:
    findings = []

    # ------------------------------------------------------------------
    # Property 1 (Z3 Universal): appendRate int64 Overflow Safety
    # In Go:
    #   v1: rate = int64(float64(tx - prevTx)/dt + 0.5)
    #       When tx >= prevTx and 0.2 <= dt <= 6, (tx - prevTx)/dt + 0.5 can reach >= 2^63,
    #       causing Go's int64(...) conversion to wrap to math.MinInt64 (< 0)!
    #   v2: safeRateInt64 clamps any rate >= 2^63 to MAX_INT64, ensuring 0 <= rate <= MAX_INT64.
    # ------------------------------------------------------------------
    tx, prev_tx = Int("tx"), Int("prev_tx")
    dt = Real("dt")
    s1 = Solver()
    s1.set("timeout", 10000)
    s1.add(tx >= 0, tx <= MAX_UINT64, prev_tx >= 0, prev_tx <= MAX_UINT64)
    s1.add(tx >= prev_tx)
    s1.add(dt >= RealVal("0.2"), dt <= RealVal("6"))

    raw_rate = ToReal(tx - prev_tx) / dt + RealVal("0.5")
    if mode == "v1":
        rate = raw_rate
    else:
        rate = If(raw_rate >= RealVal(MAX_INT64 + 1), RealVal(MAX_INT64), raw_rate)

    # Negation of safety invariant: 0 <= rate <= MAX_INT64 (strictly below 2^63)
    s1.add(Or(rate < RealVal(0), rate >= RealVal(MAX_INT64 + 1)))
    r1 = s1.check()
    findings.append({
        "property": "append_rate_no_int64_overflow",
        "verdict": "SAT_COUNTEREXAMPLE" if r1 == sat else ("PROVED_UNSAT" if r1 == unsat else "UNKNOWN"),
        "model": str(s1.model()) if r1 == sat else None,
    })

    # ------------------------------------------------------------------
    # Property 2 (Z3 Universal): Counter Reset / Rollback Yields Zero Delta (BitVec 64)
    # Models RecordConnections counter delta guard over exact 64-bit unsigned arithmetic:
    #   delta = If(UGT(cur, prev), cur - prev, 0)
    # Proves: whenever cur < prev (counter reset), delta == 0 and appendRate rejects (not UGE(cur, prev)).
    # ------------------------------------------------------------------
    cur_bv = BitVec("cur", 64)
    prev_bv = BitVec("prev", 64)
    s2 = Solver()
    s2.set("timeout", 10000)
    s2.add(ULT(cur_bv, prev_bv))
    delta_bv = If(UGT(cur_bv, prev_bv), cur_bv - prev_bv, BitVecVal(0, 64))
    s2.add(Or(delta_bv != BitVecVal(0, 64), UGE(cur_bv, prev_bv)))
    r2 = s2.check()
    findings.append({
        "property": "counter_reset_zero_delta_bitvec64",
        "verdict": "SAT_COUNTEREXAMPLE" if r2 == sat else ("PROVED_UNSAT" if r2 == unsat else "UNKNOWN"),
        "model": str(s2.model()) if r2 == sat else None,
    })

    # ------------------------------------------------------------------
    # Property 3 (Z3 Universal): reconcileMihomoTotalsLocked uint64 Underflow Safety
    # In Go:
    #   v1: pShare = uint64(float64(excess) * (float64(proxyDown) / float64(sumConnDown)))
    #       directAdd = excess - pShare
    #       For excess > 2^53 (where float64 ULP >= 2), float64(excess) can round UP by +1,
    #       making pShare == excess + 1 when ratio == 1.0 -> uint64(excess - pShare) wraps to 2^64 - 1!
    #   v2: proportionalShare clamps pShare <= excess, guaranteeing directAdd <= excess & pShare + directAdd == excess.
    # ------------------------------------------------------------------
    excess = BitVec("excess", 64)
    p_share_raw = BitVec("p_share_raw", 64)
    s3 = Solver()
    s3.set("timeout", 10000)
    s3.add(UGT(excess, BitVecVal(1 << 53, 64)), ULT(excess, BitVecVal(1 << 63, 64)))
    s3.add(Or(ULE(p_share_raw, excess), p_share_raw == excess + BitVecVal(1, 64)))

    if mode == "v1":
        p_share = p_share_raw
    else:
        p_share = If(UGT(p_share_raw, excess), excess, p_share_raw)

    direct_add = excess - p_share
    s3.add(Or(UGT(direct_add, excess), UGT(p_share, excess), p_share + direct_add != excess))
    r3 = s3.check()
    findings.append({
        "property": "reconcile_share_no_uint64_underflow",
        "verdict": "SAT_COUNTEREXAMPLE" if r3 == sat else ("PROVED_UNSAT" if r3 == unsat else "UNKNOWN"),
        "model": str(s3.model()) if r3 == sat else None,
    })

    # ------------------------------------------------------------------
    # Property 4 (Z3 Universal): Backward Clock Jump (NTP Step-Back) Must Trigger gapDetected
    # In traffic_record.go:
    #   v1: gapDetected = (rawDt > 15) -> FALSE when rawDt < 0 (clock stepped backward)!
    #   v2: gapDetected = (rawDt < 0) || (rawDt > 15) (when !LastPoll.IsZero()).
    # ------------------------------------------------------------------
    raw_dt = Real("raw_dt")
    s4 = Solver()
    s4.set("timeout", 10000)
    s4.add(raw_dt < RealVal(0))
    if mode == "v1":
        gap_detected = raw_dt > RealVal(15)
    else:
        gap_detected = Or(raw_dt < RealVal(0), raw_dt > RealVal(15))
    s4.add(Not(gap_detected))
    r4 = s4.check()
    findings.append({
        "property": "backward_clock_step_sets_gap_detected",
        "verdict": "SAT_COUNTEREXAMPLE" if r4 == sat else ("PROVED_UNSAT" if r4 == unsat else "UNKNOWN"),
        "model": str(s4.model()) if r4 == sat else None,
    })

    # ------------------------------------------------------------------
    # Property 5 (Z3 Universal): round4 Non-Negativity / 32-bit OpenWrt int Overflow Safety
    # In traffic_record.go:
    #   v1: float64(int(v*10000+0.5)) / 10000 overflows signed 32-bit int on OpenWrt ARMv7/MIPS
    #       whenever v*10000 + 0.5 >= 2^31 (v >= 214748.36475 Mbps).
    #   v2: math.Round(v*10000) / 10000 operates purely in float64 (no int truncation overflow).
    # ------------------------------------------------------------------
    v_mbps = Real("v_mbps")
    s5 = Solver()
    s5.set("timeout", 10000)
    s5.add(v_mbps >= RealVal(0), v_mbps <= RealVal(1000000))  # up to 1 Tbps synthetic burst
    scaled = v_mbps * RealVal(10000) + RealVal("0.5")
    if mode == "v1":
        # Violation: scaled reaches >= 2^31 (signed 32-bit int overflow on 32-bit OpenWrt targets)
        s5.add(scaled >= RealVal(MAX_INT32 + 1))
    else:
        # In v2, math.Round operates in IEEE-754 float64 (max ~1.8e308); check scaled stays non-negative and finite < 2^53
        s5.add(Or(scaled < RealVal(0), scaled >= RealVal(1 << 53)))
    r5 = s5.check()
    findings.append({
        "property": "round4_no_signed_int_overflow",
        "verdict": "SAT_COUNTEREXAMPLE" if r5 == sat else ("PROVED_UNSAT" if r5 == unsat else "UNKNOWN"),
        "model": str(s5.model()) if r5 == sat else None,
    })

    # ------------------------------------------------------------------
    # Property 6 (Z3 Universal): Rate Division-by-Zero Safety (dtSec strictly > 0)
    # Verifies that in RecordConnections, dtSec is ALWAYS strictly positive (> 0.2)
    # for every finite real rawDt, preventing division-by-zero in live rate calculations.
    # ------------------------------------------------------------------
    raw_dt6 = Real("raw_dt6")
    s6 = Solver()
    s6.set("timeout", 10000)
    dt_sec6 = If(raw_dt6 <= RealVal("0.2"), RealVal("2.0"), raw_dt6)
    s6.add(dt_sec6 <= RealVal(0))
    r6 = s6.check()
    findings.append({
        "property": "live_rate_dt_strictly_positive",
        "verdict": "SAT_COUNTEREXAMPLE" if r6 == sat else ("PROVED_UNSAT" if r6 == unsat else "UNKNOWN"),
        "model": str(s6.model()) if r6 == sat else None,
    })

    # ------------------------------------------------------------------
    # Property 7 (Targeted Regression): IEEE-754 dt=NaN Bypass in appendRate & Float64 Rounding Underflow
    # ------------------------------------------------------------------
    def append_rate_accepts_py(dt_val: float, tx_v: int, rx_v: int, prev_tx_v: int, prev_rx_v: int) -> bool:
        if mode == "v1":
            if dt_val < 0.2 or dt_val > 6.0 or tx_v < prev_tx_v or rx_v < prev_rx_v:
                return False
            return True
        if not (0.2 <= dt_val <= 6.0) or tx_v < prev_tx_v or rx_v < prev_rx_v:
            return False
        return True

    def reconcile_direct_add_py(excess_v: int, proxy_down: int, sum_conn_down: int) -> int:
        if mode == "v1":
            p_share_v = int(float(excess_v) * (float(proxy_down) / float(sum_conn_down)))
            return (excess_v - p_share_v) & MAX_UINT64
        if sum_conn_down == 0 or proxy_down == 0:
            p_share_v = 0
        elif proxy_down >= sum_conn_down:
            p_share_v = excess_v
        else:
            p_share_v = int(float(excess_v) * (float(proxy_down) / float(sum_conn_down)))
            if p_share_v > excess_v:
                p_share_v = excess_v
        return (excess_v - p_share_v) & MAX_UINT64

    nan_accepted = append_rate_accepts_py(float("nan"), 100, 100, 50, 50)
    excess_witness = (1 << 53) + 3  # 9007199254740995 -> float64 rounds UP to 9007199254740996.0!
    direct_witness = reconcile_direct_add_py(excess_witness, 1, 1)
    reg_failed = nan_accepted or (direct_witness > excess_witness)
    findings.append({
        "property": "ieee754_nan_dt_and_reconcile_witness",
        "verdict": "REGRESSION_FAILED" if reg_failed else "REGRESSION_CHECKED",
        "model": (
            f"nan_dt_accepted={nan_accepted}, excess={excess_witness} -> uint64(excess-pShare)={direct_witness}"
            if reg_failed
            else None
        ),
    })

    return {"mode": mode, "findings": findings}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = ap.parse_args()
    out = verify_traffic_counters(args.mode)
    print(json.dumps(out, indent=2, ensure_ascii=False))
    if args.mode == "v2":
        failed = [f for f in out["findings"] if f["verdict"] not in ("PROVED_UNSAT", "REGRESSION_CHECKED")]
        return 1 if failed else 0
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
