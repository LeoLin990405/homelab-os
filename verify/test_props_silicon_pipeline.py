"""Hypothesis live-code property tests for Wave 5: Silicon Pool, Chunk Timeline, QSV Media & Index."""

from __future__ import annotations

import math
import sys
import tempfile
from pathlib import Path

from hypothesis import given, settings
from hypothesis import strategies as st

SCRIPTS_DIR = Path(__file__).resolve().parent.parent / "scripts"
sys.path.insert(0, str(SCRIPTS_DIR))

from homelab_qsv_media import (  # noqa: E402
    build_extract_audio_cmd,
    build_keyframes_cmd,
    build_qsv_proxy_cmd,
    confine_path,
    sanitize_output_name,
)
from homelab_silicon_pool import (  # noqa: E402
    ColdWorkerSpec,
    MemoryBudgetedPool,
    MultimodalIndexStore,
    merge_chunk_timestamps,
)


@given(
    ops=st.lists(
        st.tuples(
            st.sampled_from(["acq_ocr", "rel_ocr", "acq_align", "rel_align", "reap"]),
            st.floats(min_value=0.0, max_value=500.0, allow_nan=False, allow_infinity=False),
        ),
        min_size=1,
        max_size=60,
    )
)
@settings(max_examples=250)
def test_memory_budgeted_pool_live_invariants(ops):
    pool = MemoryBudgetedPool(
        hard_ceiling_mb=14336,
        hot_mem_mb=5400,
        hot_cache_mb=512,
        os_reserve_mb=3584,
    )
    # Deliberately size workers so both cannot fit simultaneously (3000 + 2400 = 5400 > 4840 cold_budget)
    pool.register(ColdWorkerSpec(name="ocr", est_mem_mb=3000, idle_ttl_sec=180.0))
    pool.register(ColdWorkerSpec(name="align", est_mem_mb=2400, idle_ttl_sec=120.0))

    now = 0.0
    held = {"ocr": 0, "align": 0}
    for op, dt in ops:
        now += dt
        if op == "acq_ocr":
            ok, _, _ = pool.acquire("ocr", now_mono=now)
            if ok:
                held["ocr"] += 1
        elif op == "rel_ocr" and held["ocr"] > 0:
            pool.release("ocr", now_mono=now)
            held["ocr"] -= 1
        elif op == "acq_align":
            ok, _, _ = pool.acquire("align", now_mono=now)
            if ok:
                held["align"] += 1
        elif op == "rel_align" and held["align"] > 0:
            pool.release("align", now_mono=now)
            held["align"] -= 1
        elif op == "reap":
            pool.reap_idle(now_mono=now)

        snap = pool.snapshot()
        # I1: Total committed memory NEVER exceeds hard ceiling
        assert snap["totalCommittedMb"] <= snap["hardCeilingMb"]
        # I2: Any held worker is pinned in ready state with exact refcount
        for name in ("ocr", "align"):
            w = snap["workers"][name]
            assert w["refs"] == held[name]
            if held[name] > 0:
                assert w["state"] == "ready"
        # I4: Cold used equals exact sum of ready workers
        expected_cold = sum(w["estMemMb"] for w in snap["workers"].values() if w["state"] == "ready")
        assert snap["coldUsedMb"] == expected_cold


@given(
    total_dur=st.floats(min_value=0.0, max_value=36000.0, allow_nan=False, allow_infinity=False),
    chunks=st.lists(
        st.fixed_dictionaries({
            "chunk_start_sec": st.floats(min_value=-10.0, max_value=40000.0, allow_nan=False, allow_infinity=False),
            "segments": st.lists(
                st.fixed_dictionaries({
                    "start_sec": st.floats(min_value=-5.0, max_value=120.0, allow_nan=False, allow_infinity=False),
                    "end_sec": st.floats(min_value=-5.0, max_value=120.0, allow_nan=False, allow_infinity=False),
                    "text": st.text(min_size=1, max_size=24).filter(lambda s: s.strip() != ""),
                }),
                max_size=5,
            ),
        }),
        max_size=10,
    ),
)
@settings(max_examples=250)
def test_merge_chunk_timestamps_monotonic_and_bounded(total_dur, chunks):
    merged = merge_chunk_timestamps(chunks, total_dur)
    prev_s = 0.0
    prev_e = 0.0
    for seg in merged:
        s, e = seg["startSec"], seg["endSec"]
        assert math.isfinite(s) and math.isfinite(e)
        assert 0.0 <= s <= e <= round(total_dur, 3) + 1e-3
        assert s >= prev_s - 1e-6
        assert e >= prev_e - 1e-6
        prev_s, prev_e = s, e


@given(
    raw_name=st.text(min_size=0, max_size=200),
    codec=st.text(min_size=0, max_size=32),
    height=st.integers(min_value=-1000, max_value=9999),
    bitrate=st.integers(min_value=-100, max_value=999999),
    interval=st.one_of(
        st.floats(min_value=-10.0, max_value=500.0, allow_nan=False, allow_infinity=False),
        st.just(float("nan")),
        st.just(float("inf")),
        st.just(float("-inf")),
    ),
)
@settings(max_examples=200)
def test_qsv_command_builders_sanitize_and_bound(raw_name, codec, height, bitrate, interval):
    clean = sanitize_output_name(raw_name, ".mp4")
    assert "/" not in clean and "\\" not in clean and ".." not in clean
    assert len(clean) <= 128

    src = Path("/tmp/demo_in.mp4")
    dst = Path("/tmp") / clean
    cmd_proxy = build_qsv_proxy_cmd(src, dst, codec=codec, max_height=height, bitrate_kbps=bitrate)
    assert cmd_proxy[0] == "ffmpeg"
    assert "-c:v" in cmd_proxy
    cv = cmd_proxy[cmd_proxy.index("-c:v") + 1]
    assert cv in {"h264_vaapi", "hevc_vaapi", "h264_qsv", "hevc_qsv", "av1_qsv", "av1_vaapi", "libx264"}

    cmd_audio = build_extract_audio_cmd(src, dst, sample_rate=height)
    sr = int(cmd_audio[cmd_audio.index("-ar") + 1])
    assert 8000 <= sr <= 48000

    cmd_kf = build_keyframes_cmd(src, Path("/tmp/kf_%04d.jpg"), interval_sec=interval, max_width=height, max_frames=bitrate)
    mf = int(cmd_kf[cmd_kf.index("-frames:v") + 1])
    assert 1 <= mf <= 240


def test_qsv_confine_path_rejects_traversal():
    with tempfile.TemporaryDirectory() as td:
        root = Path(td)
        good = root / "clip.mp4"
        good.write_bytes(b"0")
        assert confine_path(str(good), [root]) == good.resolve()
        for bad in [str(root / ".." / "etc" / "passwd"), "/etc/passwd", "bad\x00path"]:
            try:
                confine_path(bad, [root])
                raise AssertionError(f"expected ValueError for {bad}")
            except ValueError:
                pass


def test_multimodal_index_idempotent_upsert_and_cjk_search():
    with tempfile.TemporaryDirectory() as td:
        store = MultimodalIndexStore(Path(td) / "idx.sqlite3")
        r1 = store.upsert_asset(
            path="/vol1/lectures/week1.mp4",
            media_type="video",
            sha256="abc123",
            duration_sec=120.5,
            segments=[
                {"startSec": 10.0, "endSec": 18.5, "text": "家庭服务器多模态硅片加速测试"},
                {"startSec": 45.2, "endSec": 53.0, "text": "Intel N100 QSV hardware video proxy"},
            ],
            keyframe_count=24,
            source_node="nucbox-qsv+m4a",
        )
        assert not r1["skipped"] and r1["segmentCount"] == 2
        # Same sha256 -> incremental skip
        r2 = store.upsert_asset(
            path="/vol1/lectures/week1.mp4",
            media_type="video",
            sha256="abc123",
            duration_sec=120.5,
            segments=[],
        )
        assert r2["skipped"] and r2["segmentCount"] == 2

        hits_zh = store.search("硅片加速")
        assert len(hits_zh) == 1 and hits_zh[0]["startSec"] == 10.0
        hits_en = store.search("QSV proxy")
        assert len(hits_en) == 1 and hits_en[0]["startSec"] == 45.2
