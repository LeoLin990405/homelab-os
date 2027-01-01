#!/usr/bin/env python3
"""HomeLab Pro — Flash NAS Co-Located CPU Reranker (bge-reranker-v2-m3) + Bounded RAM Semantic Cache.

Runs on `flash` (:18120) right next to Qdrant/LanceDB so RAG reranking and exact/semantic
prompt caching incur ZERO cross-LAN transfer and ZERO NVMe write wear.
Core cache/scoring invariants are formally verified by Wave 12 (verify/verify_cpu_micro_tier.py).
"""

from __future__ import annotations

import argparse
import collections
import contextlib
import hashlib
import json
import math
import os
import subprocess
import threading
import time
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from typing import Any, Iterator

BOOST_TOOL = "/usr/local/bin/flash-cpu-boost"


@contextlib.contextmanager
def on_demand_boost(lease_id: str, pct: int = 90, ttl: int = 60) -> Iterator[None]:
    """Acquire thermal-guarded on-demand CPU turbo for the request, release immediately on exit."""
    acquired = False
    if os.path.exists(BOOST_TOOL):
        try:
            r = subprocess.run(
                ["sudo", "-n", BOOST_TOOL, "acquire", lease_id, "--ttl", str(ttl), "--pct", str(pct), "--reason", "cpu-rerank"],
                stdout=subprocess.DEVNULL,
                stderr=subprocess.DEVNULL,
                timeout=3.0,
                check=False,
            )
            acquired = r.returncode == 0
        except Exception:
            acquired = False
    try:
        yield
    finally:
        if acquired:
            try:
                subprocess.run(
                    ["sudo", "-n", BOOST_TOOL, "release", lease_id],
                    stdout=subprocess.DEVNULL,
                    stderr=subprocess.DEVNULL,
                    timeout=3.0,
                    check=False,
                )
            except Exception:
                pass


class BoundedRamCache:
    """Strictly bounded in-memory LRU + TTL cache (zero disk wear, Z3/Hypothesis proved)."""

    def __init__(self, max_entries: int = 10000, max_bytes: int = 512 * 1024 * 1024, default_ttl_sec: int = 3600) -> None:
        if max_entries < 1:
            raise ValueError("max_entries must be >= 1")
        if max_bytes < 1024:
            raise ValueError("max_bytes must be >= 1024")
        if default_ttl_sec < 1:
            raise ValueError("default_ttl_sec must be >= 1")
        self.max_entries = int(max_entries)
        self.max_bytes = int(max_bytes)
        self.default_ttl_sec = int(default_ttl_sec)
        self._lock = threading.Lock()
        self._items: collections.OrderedDict[str, tuple[float, int, str]] = collections.OrderedDict()
        self._used_bytes = 0
        self.hits = 0
        self.misses = 0
        self.evictions = 0

    @staticmethod
    def make_key(namespace: str, prompt: str) -> str:
        raw = f"{namespace.strip().lower()}::{prompt.strip()}".encode("utf-8", errors="ignore")
        return hashlib.sha256(raw).hexdigest()

    def _evict_expired_locked(self, now: float) -> None:
        expired = [k for k, (exp, _, _) in self._items.items() if exp <= now]
        for k in expired:
            _, sz, _ = self._items.pop(k)
            self._used_bytes = max(0, self._used_bytes - sz)

    def put(self, key: str, value: str, ttl_sec: int | None = None, now: float | None = None) -> dict[str, Any]:
        ts = time.time() if now is None else float(now)
        ttl = self.default_ttl_sec if ttl_sec is None else max(1, min(86400, int(ttl_sec)))
        val_str = str(value)
        sz = len(key.encode("utf-8")) + len(val_str.encode("utf-8"))
        if sz > self.max_bytes:
            return {"stored": False, "reason": "entry_exceeds_max_bytes", "sizeBytes": sz}
        with self._lock:
            self._evict_expired_locked(ts)
            if key in self._items:
                _, old_sz, _ = self._items.pop(key)
                self._used_bytes = max(0, self._used_bytes - old_sz)
            while self._items and (len(self._items) >= self.max_entries or self._used_bytes + sz > self.max_bytes):
                _, (_, ev_sz, _) = self._items.popitem(last=False)
                self._used_bytes = max(0, self._used_bytes - ev_sz)
                self.evictions += 1
            self._items[key] = (ts + ttl, sz, val_str)
            self._used_bytes += sz
            return {"stored": True, "sizeBytes": sz, "entries": len(self._items), "usedBytes": self._used_bytes}

    def get(self, key: str, now: float | None = None) -> tuple[bool, str | None]:
        ts = time.time() if now is None else float(now)
        with self._lock:
            ent = self._items.get(key)
            if ent is None:
                self.misses += 1
                return False, None
            exp, sz, val = ent
            if exp <= ts:
                self._items.pop(key, None)
                self._used_bytes = max(0, self._used_bytes - sz)
                self.misses += 1
                return False, None
            self._items.move_to_end(key)
            self.hits += 1
            return True, val

    def stats(self) -> dict[str, Any]:
        with self._lock:
            total = self.hits + self.misses
            return {
                "entries": len(self._items),
                "maxEntries": self.max_entries,
                "usedBytes": self._used_bytes,
                "maxBytes": self.max_bytes,
                "hits": self.hits,
                "misses": self.misses,
                "hitRate": round(self.hits / total, 4) if total > 0 else 0.0,
                "evictions": self.evictions,
            }


def normalize_rerank_results(raw_results: list[dict[str, Any]], documents: list[str], top_n: int | None = None) -> list[dict[str, Any]]:
    """Sanitize NaN/Inf scores, validate document indices, and return deterministic descending order."""
    n_docs = len(documents)
    cleaned: list[dict[str, Any]] = []
    seen: set[int] = set()
    for item in raw_results or []:
        try:
            idx = int(item.get("index", -1))
            sc = float(item.get("relevance_score", item.get("score", 0.0)))
        except (TypeError, ValueError):
            continue
        if not (0 <= idx < n_docs) or idx in seen:
            continue
        if not math.isfinite(sc):
            sc = -1e9
        seen.add(idx)
        cleaned.append({"index": idx, "relevance_score": round(sc, 6), "document": documents[idx]})
    cleaned.sort(key=lambda r: (-r["relevance_score"], r["index"]))
    limit = n_docs if top_n is None else max(1, min(n_docs, int(top_n)))
    return cleaned[:limit]


def _lexical_fallback_rerank(query: str, documents: list[str], top_n: int | None = None) -> list[dict[str, Any]]:
    q_terms = {t for t in query.lower().split() if t}
    raw = []
    for idx, doc in enumerate(documents):
        dl = doc.lower()
        score = sum(1.0 for t in q_terms if t in dl) / max(1, len(q_terms))
        raw.append({"index": idx, "relevance_score": score})
    return normalize_rerank_results(raw, documents, top_n=top_n)


def main() -> None:
    parser = argparse.ArgumentParser(description="HomeLab Flash Co-Located CPU Reranker + RAM Semantic Cache")
    parser.add_argument("--host", default="0.0.0.0")
    parser.add_argument("--port", type=int, default=18120)
    parser.add_argument("--llama-url", default=os.environ.get("HOMELAB_RERANK_BACKEND", "http://127.0.0.1:18121"))
    parser.add_argument("--max-entries", type=int, default=10000)
    parser.add_argument("--max-mb", type=int, default=512)
    args = parser.parse_args()

    cache = BoundedRamCache(max_entries=args.max_entries, max_bytes=args.max_mb * 1024 * 1024)
    llama_url = args.llama_url.rstrip("/")
    metrics = {"rerank_calls": 0, "last_rerank_ms": 0.0, "backend_online": False, "model": "bge-reranker-v2-m3-Q8_0"}

    def probe_backend() -> bool:
        try:
            with urllib.request.urlopen(f"{llama_url}/health", timeout=2.0) as r:
                ok = r.status == 200
                metrics["backend_online"] = ok
                return ok
        except Exception:
            metrics["backend_online"] = False
            return False

    class Handler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, fmt: str, *a: Any) -> None:
            return

        def _send(self, code: int, obj: dict[str, Any]) -> None:
            raw = json.dumps(obj, ensure_ascii=False).encode("utf-8")
            self.send_response(code)
            self.send_header("Content-Type", "application/json; charset=utf-8")
            self.send_header("Content-Length", str(len(raw)))
            self.send_header("Connection", "close")
            self.end_headers()
            self.wfile.write(raw)

        def _read_json(self) -> dict[str, Any]:
            n = int(self.headers.get("Content-Length", "0") or 0)
            body = self.rfile.read(min(n, 4 * 1024 * 1024)) if n > 0 else b"{}"
            return json.loads(body.decode("utf-8") or "{}")

        def do_GET(self) -> None:
            if self.path.split("?", 1)[0] == "/health":
                probe_backend()
                self._send(200, {
                    "ok": True,
                    "service": "homelab-cpu-rerank",
                    "node": "flash",
                    "model": metrics["model"],
                    "backendOnline": metrics["backend_online"],
                    "rerankCalls": metrics["rerank_calls"],
                    "lastRerankMs": metrics["last_rerank_ms"],
                    "cache": cache.stats(),
                })
                return
            self._send(404, {"ok": False, "error": "not found"})

        def do_POST(self) -> None:
            path = self.path.split("?", 1)[0]
            try:
                body = self._read_json()
            except Exception as exc:
                self._send(400, {"ok": False, "error": f"invalid json: {exc}"})
                return

            if path == "/v1/rerank":
                query = str(body.get("query") or "").strip()
                docs = [str(d) for d in (body.get("documents") or [])][:64]
                top_n = body.get("top_n")
                if not query or not docs:
                    self._send(400, {"ok": False, "error": "query and documents required"})
                    return
                t0 = time.perf_counter()
                engine = "llama.cpp-cpu-avx2"
                lease_id = f"rerank-{threading.get_ident()}-{int(time.time() * 1000) % 100000}"
                try:
                    with on_demand_boost(lease_id, pct=90, ttl=60):
                        req = urllib.request.Request(
                            f"{llama_url}/v1/rerank",
                            data=json.dumps({"model": metrics["model"], "query": query, "documents": docs, "top_n": top_n}).encode("utf-8"),
                            headers={"Content-Type": "application/json"},
                            method="POST",
                        )
                        with urllib.request.urlopen(req, timeout=30.0) as r:
                            resp = json.loads(r.read().decode("utf-8"))
                    results = normalize_rerank_results(resp.get("results") or [], docs, top_n=top_n)
                    metrics["backend_online"] = True
                except Exception:
                    engine = "lexical-fallback"
                    results = _lexical_fallback_rerank(query, docs, top_n=top_n)
                ms = round((time.perf_counter() - t0) * 1000, 1)
                metrics["rerank_calls"] += 1
                metrics["last_rerank_ms"] = ms
                self._send(200, {"ok": True, "engine": engine, "model": metrics["model"], "wallMs": ms, "results": results})
                return

            if path == "/v1/cache/get":
                key = str(body.get("key") or "") or BoundedRamCache.make_key(str(body.get("namespace") or "default"), str(body.get("prompt") or ""))
                hit, val = cache.get(key)
                self._send(200, {"ok": True, "hit": hit, "key": key, "value": val})
                return

            if path == "/v1/cache/put":
                key = str(body.get("key") or "") or BoundedRamCache.make_key(str(body.get("namespace") or "default"), str(body.get("prompt") or ""))
                val = str(body.get("value") or "")
                ttl = body.get("ttl_sec")
                res = cache.put(key, val, ttl_sec=int(ttl) if ttl is not None else None)
                self._send(200, {"ok": res["stored"], "key": key, **res})
                return

            self._send(404, {"ok": False, "error": "not found"})

    srv = ThreadingHTTPServer((args.host, args.port), Handler)
    print(f"[homelab-cpu-rerank] listening on {args.host}:{args.port} -> {llama_url}", flush=True)
    srv.serve_forever()


if __name__ == "__main__":
    main()
