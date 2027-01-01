"""Hypothesis live-code property tests for Wave 12: Flash CPU Reranker Cache & NucBox CPU Micro-LLM."""

from __future__ import annotations

import math
import sys
from pathlib import Path

from hypothesis import given, settings
from hypothesis import strategies as st

SCRIPTS_DIR = Path(__file__).resolve().parent.parent / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

from homelab_cpu_micro import MAX_MICRO_TOKENS, MAX_OCR_IMAGE_BYTES, clamp_micro_params  # noqa: E402
from homelab_cpu_rerank import BoundedRamCache, normalize_rerank_results  # noqa: E402


@given(
    ops=st.lists(
        st.tuples(
            st.text(min_size=1, max_size=24),
            st.text(min_size=0, max_size=600),
            st.integers(min_value=1, max_value=100),
        ),
        min_size=1,
        max_size=40,
    )
)
@settings(max_examples=150)
def test_bounded_ram_cache_never_exceeds_caps(ops):
    cache = BoundedRamCache(max_entries=8, max_bytes=2048, default_ttl_sec=60)
    t = 1000.0
    for k, v, ttl in ops:
        t += 1.0
        res = cache.put(k, v, ttl_sec=ttl, now=t)
        st_snap = cache.stats()
        assert st_snap["entries"] <= 8
        assert st_snap["usedBytes"] <= 2048
        if res["stored"]:
            hit, got = cache.get(k, now=t + 0.5)
            assert hit is True and got == v


@given(
    docs=st.lists(st.text(min_size=1, max_size=40), min_size=1, max_size=12),
    scores=st.lists(
        st.one_of(
            st.floats(min_value=-100.0, max_value=100.0, allow_nan=False, allow_infinity=False),
            st.just(float("nan")),
            st.just(float("inf")),
            st.just(float("-inf")),
        ),
        min_size=1,
        max_size=12,
    ),
    top_n=st.one_of(st.none(), st.integers(min_value=-5, max_value=20)),
)
@settings(max_examples=150)
def test_rerank_normalization_monotonic_and_finite(docs, scores, top_n):
    raw = [{"index": i, "relevance_score": scores[i % len(scores)]} for i in range(len(docs))]
    out = normalize_rerank_results(raw, docs, top_n=top_n)
    assert len(out) <= len(docs)
    if top_n is not None:
        assert len(out) <= max(1, min(len(docs), top_n))
    for i, item in enumerate(out):
        assert 0 <= item["index"] < len(docs)
        assert math.isfinite(item["relevance_score"])
        if i > 0:
            assert out[i - 1]["relevance_score"] >= item["relevance_score"]


@given(
    mt=st.one_of(st.integers(min_value=-1000, max_value=100000), st.none(), st.text(max_size=8)),
    temp=st.one_of(st.floats(allow_nan=True, allow_infinity=True), st.none()),
    img_sz=st.integers(min_value=0, max_value=30 * 1024 * 1024),
)
@settings(max_examples=200)
def test_clamp_micro_params_strict_bounds(mt, temp, img_sz):
    res = clamp_micro_params(mt, temp, image_bytes=img_sz)
    assert 1 <= res["maxTokens"] <= MAX_MICRO_TOKENS
    assert 0.0 <= res["temperature"] <= 1.5
    assert math.isfinite(res["temperature"])
    assert res["imageAllowed"] is (img_sz <= MAX_OCR_IMAGE_BYTES)
