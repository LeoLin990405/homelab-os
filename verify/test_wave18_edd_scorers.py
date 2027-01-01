"""Wave 18 Guard (HL-21, HL-22, HL-23): Malformed EDD outputs must NEVER score PASS."""
from __future__ import annotations

import importlib.util
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
spec = importlib.util.spec_from_file_location("edd_benchmark", ROOT / "verify" / "edd_benchmark.py")
assert spec and spec.loader
edd = importlib.util.module_from_spec(spec)
spec.loader.exec_module(edd)


def test_hl21_duplicate_rerank_indices_fail_strict_scorer():
    gt = [3, 2, 1, 0]
    ok, hit, ndcg = edd.score_rerank_results(
        [{"index": 0}, {"index": 0}, {"index": 0}],
        gt,
        k=3,
    )
    assert ok is False and hit == 0 and ndcg == 0.0

    # Valid permutation scores 1.0
    ok2, hit2, ndcg2 = edd.score_rerank_results(
        [{"index": 0}, {"index": 1}, {"index": 2}, {"index": 3}],
        gt,
        k=3,
    )
    assert ok2 is True and hit2 == 1 and ndcg2 == 1.0

    # Truncated to only 1 item fails
    ok3, hit3, ndcg3 = edd.score_rerank_results([{"index": 0}], gt, k=3)
    assert ok3 is False and ndcg3 == 0.0


def test_hl22_micro_llm_rejects_prose_missing_reason_and_prefix_enum():
    # Prose + missing reason + prefix enum "critical-ish" MUST fail
    valid, match, _ = edd.validate_micro_triage_output(
        'Sure! {"severity": "critical-ish"} hope that helps',
        ["crit"],
    )
    assert valid is False and match is False

    # Missing reason MUST fail
    valid2, match2, _ = edd.validate_micro_triage_output('{"severity":"crit"}', ["crit"])
    assert valid2 is False and match2 is False

    # Exact valid JSON with exact enum and non-empty reason passes
    valid3, match3, sev3 = edd.validate_micro_triage_output(
        '{"severity":"crit","reason":"disk failure"}',
        ["crit"],
    )
    assert valid3 is True and match3 is True and sev3 == "crit"


def test_hl23_workqueue_five_empty_objects_rejected():
    assert edd.validate_workqueue_lanes([{}, {}, {}, {}, {}]) is False
    # Duplicate lane IDs rejected
    dup = [{"lane": "L0_realtime", "priority": 0, "queued": 0, "running": 0, "completed": 0}] * 5
    assert edd.validate_workqueue_lanes(dup) is False
    # Exact 5 canonical lanes pass
    good = [
        {"lane": l, "priority": i, "queued": 0, "running": 0, "completed": 0}
        for i, l in enumerate(["L0_realtime", "L1_video", "L2_interactive", "L3_batch", "L4_background"])
    ]
    assert edd.validate_workqueue_lanes(good) is True
