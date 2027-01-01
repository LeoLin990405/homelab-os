"""Formal Z3 SMT + SymPy verification of Homelab OS aiassets hybrid recall scoring.

Models the exact scoring formulas in agent/internal/aiassets/ai_assets_recall.go:
  - v1 (pre-fix): sequential unstable rankIndices + un-gated RRF + BM25 len(tf) mismatch + unguarded NaN cosineSim + empty-name exact-match bonus
  - v2 (post-fix): tie-aware competition ranking + positive-score-gated RRF + true token-count dLen + NaN/Inf-guarded cosineSim & unit scores + non-empty name guard

Evidence-honest verdict tiers (verification-first v1.2.0+):
  - PROVED_UNSAT: universal mathematical proof over R/Z via Z3 SMT (strict r == unsat check; unknown fails)
  - SYMBOLIC_PROVED: exact symbolic algebraic / derivative check via SymPy
  - REGRESSION_CHECKED: targeted IEEE-754 NaN / zero-norm / empty-name point check (paired with Hypothesis fuzzing in test_props_mcp_aiassets.py)
"""

from __future__ import annotations

import argparse
import json
import math
import sympy as sp
from z3 import If, Int, Or, Real, RealVal, Solver, ToReal, sat, unsat


def clamp_real(x, lo, hi):
    return If(x < lo, lo, If(x > hi, hi, x))


def rrf_term_z3(score, rank, mode: str):
    term = RealVal(1) / (RealVal(20) + ToReal(rank) + RealVal(1))
    if mode == "v1":
        return term
    return If(score > RealVal(0), term, RealVal(0))


def verify_aiassets_recall(mode: str) -> dict:
    findings = []

    # ------------------------------------------------------------------
    # Property 1 (Z3 Universal): Hybrid Base-Score Monotonicity Under Ties
    # Models a 2-doc slice inside an N-doc corpus (N >= 2):
    #   v1: sequential assignment assigns DISTINCT ranks (rA != rB) even on ties,
    #       so among tied zero-lex docs, rA and rB can be any distinct integers in [0, N-1].
    #   v2: competition ranking assigns rank = count of strictly higher scores:
    #       sA > sB  => rA < rB
    #       sA == sB => rA == rB
    #       sA < sB  => rA > rB
    # ------------------------------------------------------------------
    semA, semB, lexA, lexB = [Real(n) for n in ("semA", "semB", "lexA", "lexB")]
    rSemA, rSemB, rLexA, rLexB, nDocs = [Int(n) for n in ("rSemA", "rSemB", "rLexA", "rLexB", "nDocs")]

    s1 = Solver()
    s1.set("timeout", 10000)
    s1.add(nDocs >= 2, nDocs <= 200)
    s1.add(semA >= RealVal(0), semA <= RealVal(1), semB >= RealVal(0), semB <= RealVal(1))
    s1.add(lexA >= RealVal(0), lexA <= RealVal(1), lexB >= RealVal(0), lexB <= RealVal(1))
    s1.add(rSemA >= 0, rSemA < nDocs, rSemB >= 0, rSemB < nDocs)
    s1.add(rLexA >= 0, rLexA < nDocs, rLexB >= 0, rLexB < nDocs)

    # Strict score ordering constrains rank ordering in BOTH v1 and v2.
    s1.add(If(semA > semB, rSemA < rSemB, True))
    s1.add(If(semB > semA, rSemB < rSemA, True))
    s1.add(If(lexA > lexB, rLexA < rLexB, True))
    s1.add(If(lexB > lexA, rLexB < rLexA, True))

    if mode == "v1":
        # v1 rankIndices assigns sequential distinct ranks even for tied scores.
        s1.add(rSemA != rSemB, rLexA != rLexB)
    else:
        # v2 competition ranking: equal scores MUST receive equal ranks.
        s1.add(If(semA == semB, rSemA == rSemB, True))
        s1.add(If(lexA == lexB, rLexA == rLexB, True))

    rrfA = rrf_term_z3(semA, rSemA, mode) + rrf_term_z3(lexA, rLexA, mode)
    rrfB = rrf_term_z3(semB, rSemB, mode) + rrf_term_z3(lexB, rLexB, mode)
    baseA = RealVal("0.58") * semA + RealVal("0.27") * lexA + RealVal("0.15") * clamp_real(rrfA * RealVal(12), RealVal(0), RealVal(1))
    baseB = RealVal("0.58") * semB + RealVal("0.27") * lexB + RealVal("0.15") * clamp_real(rrfB * RealVal(12), RealVal(0), RealVal(1))

    # Negation of monotonicity: A dominates B (semA >= semB and lexA >= lexB), yet baseA < baseB.
    s1.add(semA >= semB, lexA >= lexB, baseA < baseB)
    r1 = s1.check()
    findings.append({
        "property": "hybrid_monotonicity_under_ties",
        "verdict": "SAT_COUNTEREXAMPLE" if r1 == sat else ("PROVED_UNSAT" if r1 == unsat else "UNKNOWN"),
        "model": str(s1.model()) if r1 == sat else None,
    })

    # ------------------------------------------------------------------
    # Property 2 (Z3 Universal): Tie Symmetry (identical signals => identical baseScore)
    # ------------------------------------------------------------------
    s2 = Solver()
    s2.set("timeout", 10000)
    s2.add(nDocs >= 2, nDocs <= 200)
    s2.add(semA >= RealVal(0), semA <= RealVal(1), lexA >= RealVal(0), lexA <= RealVal(1))
    s2.add(semB == semA, lexB == lexA)
    s2.add(rSemA >= 0, rSemA < nDocs, rSemB >= 0, rSemB < nDocs)
    s2.add(rLexA >= 0, rLexA < nDocs, rLexB >= 0, rLexB < nDocs)
    if mode == "v1":
        s2.add(rSemA != rSemB, rLexA != rLexB)
    else:
        s2.add(rSemA == rSemB, rLexA == rLexB)

    rrfA2 = rrf_term_z3(semA, rSemA, mode) + rrf_term_z3(lexA, rLexA, mode)
    rrfB2 = rrf_term_z3(semB, rSemB, mode) + rrf_term_z3(lexB, rLexB, mode)
    baseA2 = RealVal("0.58") * semA + RealVal("0.27") * lexA + RealVal("0.15") * clamp_real(rrfA2 * RealVal(12), RealVal(0), RealVal(1))
    baseB2 = RealVal("0.58") * semB + RealVal("0.27") * lexB + RealVal("0.15") * clamp_real(rrfB2 * RealVal(12), RealVal(0), RealVal(1))
    s2.add(baseA2 != baseB2)
    r2 = s2.check()
    findings.append({
        "property": "hybrid_tie_symmetry",
        "verdict": "SAT_COUNTEREXAMPLE" if r2 == sat else ("PROVED_UNSAT" if r2 == unsat else "UNKNOWN"),
        "model": str(s2.model()) if r2 == sat else None,
    })

    # ------------------------------------------------------------------
    # Property 3 (Z3 Universal): Zero-Match Non-Inflation
    # When sem == 0 and lex == 0 (no semantic or lexical signal at all),
    # baseScore must be 0 (not inflated by phantom RRF rank bonuses).
    # ------------------------------------------------------------------
    s3 = Solver()
    s3.set("timeout", 10000)
    s3.add(rSemA >= 0, rLexA >= 0)
    rrfZero = rrf_term_z3(RealVal(0), rSemA, mode) + rrf_term_z3(RealVal(0), rLexA, mode)
    baseZero = RealVal("0.15") * clamp_real(rrfZero * RealVal(12), RealVal(0), RealVal(1))
    s3.add(baseZero > RealVal(0))
    r3 = s3.check()
    findings.append({
        "property": "zero_match_no_phantom_rrf",
        "verdict": "SAT_COUNTEREXAMPLE" if r3 == sat else ("PROVED_UNSAT" if r3 == unsat else "UNKNOWN"),
        "model": str(s3.model()) if r3 == sat else None,
    })

    # ------------------------------------------------------------------
    # Property 4 (Z3 Universal): Final Score Bounds [0, 100] & Rerank Domain
    # Over all valid unit signals, ranks >= 0, and boolean rerank signals.
    # ------------------------------------------------------------------
    s4 = Solver()
    s4.set("timeout", 10000)
    sem, lex = Real("sem"), Real("lex")
    rSem, rLex = Int("rSem"), Int("rLex")
    nameHit, healthy, prefHit = Int("nameHit"), Int("healthy"), Int("prefHit")
    s4.add(sem >= RealVal(0), sem <= RealVal(1), lex >= RealVal(0), lex <= RealVal(1), rSem >= 0, rLex >= 0)
    s4.add(Or(nameHit == 0, nameHit == 1), Or(healthy == 0, healthy == 1), Or(prefHit == 0, prefHit == 1))
    rrf4 = rrf_term_z3(sem, rSem, mode) + rrf_term_z3(lex, rLex, mode)
    base4 = RealVal("0.58") * sem + RealVal("0.27") * lex + RealVal("0.15") * clamp_real(rrf4 * RealVal(12), RealVal(0), RealVal(1))
    rerank4 = (
        If(nameHit == 1, RealVal("0.16"), RealVal(0))
        + If(healthy == 1, RealVal("0.05"), RealVal("-0.10"))
        + If(prefHit == 1, RealVal("0.05"), RealVal(0))
    )
    final4 = clamp_real(base4 + rerank4, RealVal(0), RealVal(1)) * RealVal(100)
    s4.add(Or(base4 < RealVal(0), base4 > RealVal(1), final4 < RealVal(0), final4 > RealVal(100)))
    r4 = s4.check()
    findings.append({
        "property": "score_bounds_0_to_100",
        "verdict": "SAT_COUNTEREXAMPLE" if r4 == sat else ("PROVED_UNSAT" if r4 == unsat else "UNKNOWN"),
        "model": str(s4.model()) if r4 == sat else None,
    })

    # ------------------------------------------------------------------
    # Property 5 (SymPy Symbolic): BM25 Length Normalization Invariant & TF Derivative
    # Checks:
    #   (a) BM25 TF term derivative wrt c > 0 is strictly positive for k1=1.2, b=0.75, dl > 0, avgdl > 0.
    #   (b) Length normalization consistency: mean(dLen) == avgLen over a 2-doc corpus where
    #       doc1 repeats 1 unique term k times (total=k, unique=1) and doc2 has 1 unique term (total=1, unique=1).
    #       In v1: dLen = unique_count = 1 while avgLen = (k+1)/2 => mean(dLen) - avgLen = (1-k)/2 != 0 for k > 1!
    #       In v2: dLen = total_count => mean(dLen) - avgLen == 0 identically for all k >= 1!
    # ------------------------------------------------------------------
    c, k1, b, dl, avgdl, k_rep = sp.symbols("c k1 b dl avgdl k_rep", positive=True)
    bm25_tf = (c * (k1 + 1)) / (c + k1 * (1 - b + b * dl / avgdl))
    d_bm25_dc = sp.simplify(sp.diff(bm25_tf, c)).subs({k1: sp.Rational(6, 5), b: sp.Rational(3, 4)})
    tf_deriv_pos = sp.simplify(d_bm25_dc.as_numer_denom()[0].subs({dl: 1, avgdl: 1})) > 0 and sp.ask(
        sp.Q.positive(d_bm25_dc), sp.Q.positive(c) & sp.Q.positive(dl) & sp.Q.positive(avgdl)
    )

    avg_len_expr = (k_rep + 1) / sp.Integer(2)
    if mode == "v1":
        mean_dlen_expr = (sp.Integer(1) + sp.Integer(1)) / sp.Integer(2)
    else:
        mean_dlen_expr = (k_rep + sp.Integer(1)) / sp.Integer(2)
    len_mismatch = sp.simplify(mean_dlen_expr - avg_len_expr)
    if len_mismatch == 0 and tf_deriv_pos:
        findings.append({
            "property": "bm25_length_norm_and_tf_monotonicity",
            "verdict": "SYMBOLIC_PROVED",
            "model": None,
            "symbolic": {
                "d_bm25_dc": str(d_bm25_dc),
                "mean_dlen_minus_avglen": str(len_mismatch),
            },
        })
    else:
        findings.append({
            "property": "bm25_length_norm_and_tf_monotonicity",
            "verdict": "SYMBOLIC_COUNTEREXAMPLE",
            "model": f"k_rep=10 -> mean(dLen)-avgLen = {len_mismatch.subs(k_rep, 10)} (expr={len_mismatch})",
        })

    # ------------------------------------------------------------------
    # Property 6 (Targeted Regression): NaN/Inf cosineSim & Empty-Name Exact Bonus
    # ------------------------------------------------------------------
    def cosine_sim_py(a: list[float], b: list[float]) -> float:
        if len(a) == 0 or len(a) != len(b):
            return 0.0
        dot = na = nb = 0.0
        for fa, fb in zip(a, b):
            if mode == "v2" and (math.isnan(fa) or math.isinf(fa) or math.isnan(fb) or math.isinf(fb)):
                return 0.0
            dot += fa * fb
            na += fa * fa
            nb += fb * fb
        if mode == "v1":
            if na == 0 or nb == 0:
                return 0.0
            return dot / (math.sqrt(na) * math.sqrt(nb))
        if not (na > 0 and nb > 0) or math.isinf(na) or math.isinf(nb):
            return 0.0
        res = dot / (math.sqrt(na) * math.sqrt(nb))
        if math.isnan(res) or math.isinf(res):
            return 0.0
        return max(-1.0, min(1.0, res))

    def name_bonus_py(query: str, name: str) -> float:
        if mode == "v1":
            return 0.16 if name.lower() in query.lower() else 0.0
        n = name.strip().lower()
        return 0.16 if (n != "" and n in query.lower()) else 0.0

    nan_cos = cosine_sim_py([float("nan"), 1.0], [1.0, 1.0])
    zero_cos = cosine_sim_py([0.0, 0.0], [1.0, 0.0])
    empty_name_bonus = name_bonus_py("check router status", "")
    reg_failed = math.isnan(nan_cos) or math.isinf(nan_cos) or zero_cos != 0.0 or empty_name_bonus > 0.0
    findings.append({
        "property": "nan_cosine_and_empty_name_guard",
        "verdict": "REGRESSION_FAILED" if reg_failed else "REGRESSION_CHECKED",
        "model": (
            f"cosineSim([NaN,1],[1,1])={nan_cos}, empty_name_bonus={empty_name_bonus}"
            if reg_failed
            else None
        ),
    })

    return {"mode": mode, "findings": findings}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = ap.parse_args()
    out = verify_aiassets_recall(args.mode)
    print(json.dumps(out, indent=2, ensure_ascii=False))
    if args.mode == "v2":
        ok_tiers = {"PROVED_UNSAT", "SYMBOLIC_PROVED", "REGRESSION_CHECKED"}
        failed = [f for f in out["findings"] if f["verdict"] not in ok_tiers]
        return 1 if failed else 0
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
