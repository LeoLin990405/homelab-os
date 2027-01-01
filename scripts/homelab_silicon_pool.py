#!/usr/bin/env python3
"""Formally verified Silicon Pool Admission, Chunk Timestamp Merger & Multimodal Index Core.

Every core invariant in this module is backed by:
  - Z3 SMT proofs:       verify/verify_silicon_budget.py
  - Quint & TLA+ TLC:    verify/silicon_pool_v2.qnt, verify/SiliconPoolV2.tla
  - Hypothesis fuzzing:  verify/test_props_silicon_pipeline.py
"""

from __future__ import annotations

import hashlib
import json
import math
import sqlite3
import threading
import time
from dataclasses import dataclass
from pathlib import Path
from typing import Any


@dataclass
class ColdWorkerSpec:
    name: str
    est_mem_mb: int
    idle_ttl_sec: float


@dataclass
class WorkerRuntime:
    spec: ColdWorkerSpec
    state: str = "unloaded"  # "unloaded" | "ready"
    refs: int = 0
    last_used_mono: float = 0.0
    load_count: int = 0
    evict_count: int = 0


class MemoryBudgetedPool:
    """Refcount-guarded, atomic-reservation Hot/Cold Silicon Memory Pool.

    Invariants (proved by Z3 & TLC SiliconPoolV2):
      I1 (Budget Safety): hot_mem_mb + hot_cache_mb + os_reserve_mb + sum(loaded cold mem) <= hard_ceiling_mb
      I2 (Pin Safety):    refs[w] > 0  ==>  state[w] == "ready" (TTL reaper NEVER evicts in-use worker)
      I3 (Hot Immutability): hot_mem_mb is never evicted by cold bursts
      I4 (Accounting):    reserved_cold_mb == sum(w.spec.est_mem_mb for w in workers if w.state == "ready")
    """

    def __init__(
        self,
        *,
        hard_ceiling_mb: int,
        hot_mem_mb: int,
        hot_cache_mb: int,
        os_reserve_mb: int,
    ) -> None:
        if hard_ceiling_mb <= 0:
            raise ValueError("hard_ceiling_mb must be positive")
        if hot_mem_mb < 0 or hot_cache_mb < 0 or os_reserve_mb < 0:
            raise ValueError("memory components must be non-negative")
        base = hot_mem_mb + hot_cache_mb + os_reserve_mb
        if base > hard_ceiling_mb:
            raise ValueError(f"base hot+cache+os ({base}MB) exceeds hard_ceiling ({hard_ceiling_mb}MB)")
        self.hard_ceiling_mb = hard_ceiling_mb
        self.hot_mem_mb = hot_mem_mb
        self.hot_cache_mb = hot_cache_mb
        self.os_reserve_mb = os_reserve_mb
        self._lock = threading.Lock()
        self._workers: dict[str, WorkerRuntime] = {}

    def register(self, spec: ColdWorkerSpec) -> None:
        if spec.est_mem_mb <= 0:
            raise ValueError("est_mem_mb must be positive")
        with self._lock:
            self._workers[spec.name] = WorkerRuntime(spec=spec)

    @property
    def cold_budget_mb(self) -> int:
        return self.hard_ceiling_mb - (self.hot_mem_mb + self.hot_cache_mb + self.os_reserve_mb)

    def _loaded_cold_mb_locked(self) -> int:
        return sum(w.spec.est_mem_mb for w in self._workers.values() if w.state == "ready")

    def total_committed_mb(self) -> int:
        with self._lock:
            return self.hot_mem_mb + self.hot_cache_mb + self.os_reserve_mb + self._loaded_cold_mb_locked()

    def acquire(self, name: str, now_mono: float | None = None) -> tuple[bool, str, list[str]]:
        """Atomically pin worker `name`, evicting unpinned LRU cold workers if needed to fit budget.

        Returns (admitted, reason, evicted_worker_names).
        """
        now = time.monotonic() if now_mono is None else now_mono
        evicted: list[str] = []
        with self._lock:
            w = self._workers.get(name)
            if w is None:
                return False, f"unknown worker: {name}", evicted
            if w.state == "ready":
                w.refs += 1
                w.last_used_mono = now
                return True, "hit_ready", evicted

            if w.spec.est_mem_mb > self.cold_budget_mb:
                return False, "exceeds_total_cold_budget", evicted

            needed = self._loaded_cold_mb_locked() + w.spec.est_mem_mb - self.cold_budget_mb
            if needed > 0:
                # Candidate victims: loaded, refs == 0 (unpinned!), oldest last_used first.
                victims = sorted(
                    (v for v in self._workers.values() if v.spec.name != name and v.state == "ready" and v.refs == 0),
                    key=lambda v: v.last_used_mono,
                )
                reclaimable = sum(v.spec.est_mem_mb for v in victims)
                if reclaimable < needed:
                    return False, "insufficient_unpinned_memory", evicted
                freed = 0
                for v in victims:
                    if freed >= needed:
                        break
                    v.state = "unloaded"
                    v.evict_count += 1
                    freed += v.spec.est_mem_mb
                    evicted.append(v.spec.name)

            # Final invariant check before admitting
            if self._loaded_cold_mb_locked() + w.spec.est_mem_mb > self.cold_budget_mb:
                return False, "budget_guard_rejected", evicted
            w.state = "ready"
            w.refs = 1
            w.last_used_mono = now
            w.load_count += 1
            return True, "loaded", evicted

    def release(self, name: str, now_mono: float | None = None) -> None:
        now = time.monotonic() if now_mono is None else now_mono
        with self._lock:
            w = self._workers.get(name)
            if w is None:
                return
            if w.refs > 0:
                w.refs -= 1
            w.last_used_mono = now

    def reap_idle(self, now_mono: float | None = None) -> list[str]:
        """Evict only unpinned (refs == 0) ready workers whose idle duration >= idle_ttl_sec."""
        now = time.monotonic() if now_mono is None else now_mono
        evicted: list[str] = []
        with self._lock:
            for w in self._workers.values():
                if w.state == "ready" and w.refs == 0 and (now - w.last_used_mono) >= w.spec.idle_ttl_sec:
                    w.state = "unloaded"
                    w.evict_count += 1
                    evicted.append(w.spec.name)
        return evicted

    def snapshot(self) -> dict[str, Any]:
        with self._lock:
            cold_used = self._loaded_cold_mb_locked()
            return {
                "hardCeilingMb": self.hard_ceiling_mb,
                "hotMemMb": self.hot_mem_mb,
                "hotCacheMb": self.hot_cache_mb,
                "osReserveMb": self.os_reserve_mb,
                "coldBudgetMb": self.cold_budget_mb,
                "coldUsedMb": cold_used,
                "totalCommittedMb": self.hot_mem_mb + self.hot_cache_mb + self.os_reserve_mb + cold_used,
                "workers": {
                    k: {
                        "state": v.state,
                        "refs": v.refs,
                        "estMemMb": v.spec.est_mem_mb,
                        "idleTtlSec": v.spec.idle_ttl_sec,
                        "loadCount": v.load_count,
                        "evictCount": v.evict_count,
                    }
                    for k, v in self._workers.items()
                },
            }


def merge_chunk_timestamps(
    chunks: list[dict[str, Any]],
    total_duration_sec: float,
) -> list[dict[str, Any]]:
    """Merge chunk-local forced-alignment / ASR segments into global monotonic timeline.

    Invariants (proved by Z3 verify_silicon_budget.py & Hypothesis):
      - Every output segment satisfies 0.0 <= start_sec <= end_sec <= total_duration_sec
      - Output segments are strictly non-decreasing: prev.start_sec <= cur.start_sec and prev.end_sec <= cur.end_sec
      - NaN / Inf / negative / inverted local offsets are sanitized cleanly (never corrupt timeline)
    """
    if not math.isfinite(total_duration_sec) or total_duration_sec < 0.0:
        total_duration_sec = 0.0
    raw_items: list[tuple[float, float, str]] = []
    for ch in chunks:
        c_off = float(ch.get("chunk_start_sec", 0.0))
        if not math.isfinite(c_off) or c_off < 0.0:
            c_off = 0.0
        for seg in ch.get("segments") or []:
            text = str(seg.get("text") or "").strip()
            if not text:
                continue
            ls = float(seg.get("start_sec", 0.0))
            le = float(seg.get("end_sec", ls))
            if not math.isfinite(ls) or ls < 0.0:
                ls = 0.0
            if not math.isfinite(le) or le < ls:
                le = ls
            gs = min(total_duration_sec, max(0.0, c_off + ls))
            ge = min(total_duration_sec, max(gs, c_off + le))
            raw_items.append((round(gs, 3), round(ge, 3), text))

    raw_items.sort(key=lambda x: (x[0], x[1]))
    out: list[dict[str, Any]] = []
    last_start = 0.0
    last_end = 0.0
    for gs, ge, text in raw_items:
        adj_start = max(gs, last_start)
        if adj_start < last_end and ge <= last_end:
            adj_start = last_end
        adj_end = max(adj_start, ge, last_end)
        adj_start = min(adj_start, total_duration_sec)
        adj_end = min(adj_end, total_duration_sec)
        if adj_start > adj_end:
            adj_start = adj_end
        out.append({
            "startSec": round(adj_start, 3),
            "endSec": round(adj_end, 3),
            "text": text,
        })
        last_start = adj_start
        last_end = adj_end
    return out


class MultimodalIndexStore:
    """SQLite FTS5 + incremental SHA-256 multimodal media segment index."""

    def __init__(self, db_path: Path) -> None:
        self.db_path = Path(db_path)
        self.db_path.parent.mkdir(parents=True, exist_ok=True)
        self._init_schema()

    def _connect(self) -> sqlite3.Connection:
        conn = sqlite3.connect(str(self.db_path), timeout=15.0)
        conn.row_factory = sqlite3.Row
        conn.execute("PRAGMA journal_mode=WAL")
        conn.execute("PRAGMA foreign_keys=ON")
        return conn

    def _init_schema(self) -> None:
        with self._connect() as conn:
            conn.executescript(
                """
                CREATE TABLE IF NOT EXISTS media_assets (
                    asset_id TEXT PRIMARY KEY,
                    path TEXT NOT NULL UNIQUE,
                    media_type TEXT NOT NULL,
                    sha256 TEXT NOT NULL,
                    duration_sec REAL NOT NULL DEFAULT 0,
                    keyframe_count INTEGER NOT NULL DEFAULT 0,
                    source_node TEXT NOT NULL DEFAULT 'm5',
                    indexed_at INTEGER NOT NULL
                );
                CREATE TABLE IF NOT EXISTS media_segments (
                    id INTEGER PRIMARY KEY AUTOINCREMENT,
                    asset_id TEXT NOT NULL REFERENCES media_assets(asset_id) ON DELETE CASCADE,
                    start_sec REAL NOT NULL,
                    end_sec REAL NOT NULL,
                    modality TEXT NOT NULL,
                    text TEXT NOT NULL
                );
                CREATE VIRTUAL TABLE IF NOT EXISTS media_segments_fts USING fts5(
                    text,
                    content='media_segments',
                    content_rowid='id',
                    tokenize='unicode61'
                );
                CREATE TRIGGER IF NOT EXISTS seg_ai AFTER INSERT ON media_segments BEGIN
                    INSERT INTO media_segments_fts(rowid, text) VALUES (new.id, new.text);
                END;
                CREATE TRIGGER IF NOT EXISTS seg_ad AFTER DELETE ON media_segments BEGIN
                    INSERT INTO media_segments_fts(media_segments_fts, rowid, text) VALUES('delete', old.id, old.text);
                END;
                """
            )

    def upsert_asset(
        self,
        *,
        path: str,
        media_type: str,
        sha256: str,
        duration_sec: float,
        segments: list[dict[str, Any]],
        keyframe_count: int = 0,
        source_node: str = "m5",
    ) -> dict[str, Any]:
        norm_path = str(path).strip()
        if not norm_path:
            raise ValueError("path is required")
        asset_id = hashlib.sha256(norm_path.encode("utf-8")).hexdigest()[:16]
        now_ms = int(time.time() * 1000)
        with self._connect() as conn:
            row = conn.execute("SELECT sha256 FROM media_assets WHERE asset_id = ?", (asset_id,)).fetchone()
            if row and row["sha256"] == sha256:
                cnt = conn.execute("SELECT COUNT(*) AS c FROM media_segments WHERE asset_id = ?", (asset_id,)).fetchone()["c"]
                return {"assetId": asset_id, "skipped": True, "segmentCount": int(cnt)}
            conn.execute("DELETE FROM media_assets WHERE asset_id = ?", (asset_id,))
            conn.execute(
                """
                INSERT INTO media_assets(asset_id, path, media_type, sha256, duration_sec, keyframe_count, source_node, indexed_at)
                VALUES (?, ?, ?, ?, ?, ?, ?, ?)
                """,
                (asset_id, norm_path, media_type, sha256, max(0.0, float(duration_sec)), max(0, int(keyframe_count)), source_node, now_ms),
            )
            inserted = 0
            for seg in segments:
                txt = str(seg.get("text") or "").strip()
                if not txt:
                    continue
                s = max(0.0, float(seg.get("startSec", seg.get("start_sec", 0.0))))
                e = max(s, float(seg.get("endSec", seg.get("end_sec", s))))
                mod = str(seg.get("modality") or "audio")
                conn.execute(
                    "INSERT INTO media_segments(asset_id, start_sec, end_sec, modality, text) VALUES (?, ?, ?, ?, ?)",
                    (asset_id, round(s, 3), round(e, 3), mod, txt),
                )
                inserted += 1
        return {"assetId": asset_id, "skipped": False, "segmentCount": inserted}

    def search(self, query: str, limit: int = 12) -> list[dict[str, Any]]:
        q = (query or "").strip()
        if not q:
            return []
        lim = max(1, min(50, int(limit)))
        # Tokenize safely for both CJK and Latin queries (FTS5 + LIKE fallback for CJK bigrams)
        safe_terms = [t for t in q.replace('"', " ").replace("'", " ").split() if t]
        with self._connect() as conn:
            hits: list[dict[str, Any]] = []
            seen_ids: set[int] = set()
            if safe_terms:
                fts_q = " OR ".join(f'"{t}"' for t in safe_terms[:8])
                try:
                    rows = conn.execute(
                        """
                        SELECT s.id, a.path, a.media_type, a.source_node, a.duration_sec,
                               s.start_sec, s.end_sec, s.modality, s.text, bm25(media_segments_fts) AS rank
                        FROM media_segments_fts
                        JOIN media_segments s ON s.id = media_segments_fts.rowid
                        JOIN media_assets a ON a.asset_id = s.asset_id
                        WHERE media_segments_fts MATCH ?
                        ORDER BY rank ASC
                        LIMIT ?
                        """,
                        (fts_q, lim),
                    ).fetchall()
                    for r in rows:
                        seen_ids.add(int(r["id"]))
                        hits.append({
                            "path": r["path"],
                            "mediaType": r["media_type"],
                            "sourceNode": r["source_node"],
                            "durationSec": r["duration_sec"],
                            "startSec": r["start_sec"],
                            "endSec": r["end_sec"],
                            "modality": r["modality"],
                            "text": r["text"],
                            "score": round(-float(r["rank"]), 4),
                        })
                except sqlite3.OperationalError:
                    pass
            if len(hits) < lim:
                like_pat = f"%{q}%"
                rows = conn.execute(
                    """
                    SELECT s.id, a.path, a.media_type, a.source_node, a.duration_sec,
                           s.start_sec, s.end_sec, s.modality, s.text
                    FROM media_segments s
                    JOIN media_assets a ON a.asset_id = s.asset_id
                    WHERE s.text LIKE ? OR a.path LIKE ?
                    ORDER BY a.indexed_at DESC, s.start_sec ASC
                    LIMIT ?
                    """,
                    (like_pat, like_pat, lim - len(hits)),
                ).fetchall()
                for r in rows:
                    if int(r["id"]) in seen_ids:
                        continue
                    hits.append({
                        "path": r["path"],
                        "mediaType": r["media_type"],
                        "sourceNode": r["source_node"],
                        "durationSec": r["duration_sec"],
                        "startSec": r["start_sec"],
                        "endSec": r["end_sec"],
                        "modality": r["modality"],
                        "text": r["text"],
                        "score": 1.0,
                    })
            return hits

    def stats(self) -> dict[str, Any]:
        with self._connect() as conn:
            a_cnt = conn.execute("SELECT COUNT(*) AS c FROM media_assets").fetchone()["c"]
            s_cnt = conn.execute("SELECT COUNT(*) AS c FROM media_segments").fetchone()["c"]
            tot_dur = conn.execute("SELECT COALESCE(SUM(duration_sec), 0) AS d FROM media_assets").fetchone()["d"]
            recent = conn.execute(
                "SELECT path, media_type, duration_sec, keyframe_count, source_node, indexed_at FROM media_assets ORDER BY indexed_at DESC LIMIT 6"
            ).fetchall()
        return {
            "dbPath": str(self.db_path),
            "assetCount": int(a_cnt),
            "segmentCount": int(s_cnt),
            "totalDurationSec": round(float(tot_dur), 1),
            "recentAssets": [dict(r) for r in recent],
        }
