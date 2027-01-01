#!/usr/bin/env python3
"""HomeLab Pro — NucBox 24x7 CPU Micro-LLM (0.6B/0.5B) + RapidOCR Workshop (:18125).

Offloads lightweight classification, JSON extraction, log triage, PII checks, and printed/screenshot
OCR to Intel N100 CPU + 13 GB idle RAM so M5 Max and M4a stay 100% focused on primary AI inference.
"""

from __future__ import annotations

import argparse
import base64
import contextlib
import json
import math
import os
import subprocess
import tempfile
import threading
import time
import urllib.request
from pathlib import Path
from typing import Any, Iterator

MAX_MICRO_TOKENS = 512
MAX_OCR_IMAGE_BYTES = 12 * 1024 * 1024
BOOST_TOOL = "/usr/local/bin/nucbox-cpu-boost"


@contextlib.contextmanager
def on_demand_boost(lease_id: str, pct: int = 95, ttl: int = 90) -> Iterator[None]:
    """Unlock N100 3.4GHz turbo during active micro-LLM / OCR requests, return to 800MHz ECO on exit."""
    acquired = False
    if os.path.exists(BOOST_TOOL):
        try:
            r = subprocess.run(
                ["sudo", "-n", BOOST_TOOL, "acquire", lease_id, "--ttl", str(ttl), "--pct", str(pct), "--reason", "cpu-micro"],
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


def clamp_micro_params(max_tokens: Any, temperature: Any, image_bytes: int = 0) -> dict[str, Any]:
    """Formally verified Wave-12 CPU Micro-Model safety bounds (prevents N100 CPU stalls / OOM)."""
    try:
        mt = int(max_tokens)
    except (TypeError, ValueError):
        mt = 128
    mt = max(1, min(MAX_MICRO_TOKENS, mt))
    try:
        temp = float(temperature)
    except (TypeError, ValueError):
        temp = 0.1
    if not math.isfinite(temp):
        temp = 0.1
    temp = max(0.0, min(1.5, temp))
    img_ok = 0 <= int(image_bytes) <= MAX_OCR_IMAGE_BYTES
    return {"maxTokens": mt, "temperature": round(temp, 3), "imageAllowed": img_ok}


def run_server(host: str, port: int, ollama_url: str, default_model: str) -> None:
    from fastapi import FastAPI, File, HTTPException, UploadFile
    from rapidocr_onnxruntime import RapidOCR
    import uvicorn

    app = FastAPI(title="HomeLab NucBox CPU Micro-LLM + RapidOCR")
    ocr_lock = threading.Lock()
    ocr_engine = RapidOCR()
    stats: dict[str, Any] = {
        "ocr_calls": 0,
        "last_ocr_ms": 0.0,
        "llm_calls": 0,
        "last_llm_tps": 0.0,
        "last_llm_ms": 0.0,
        "default_model": default_model,
    }
    base_ollama = ollama_url.rstrip("/")

    def ollama_models() -> list[str]:
        try:
            with urllib.request.urlopen(f"{base_ollama}/api/tags", timeout=2.0) as r:
                d = json.loads(r.read().decode("utf-8"))
                return [str(m.get("name")) for m in (d.get("models") or []) if m.get("name")]
        except Exception:
            return []

    @app.get("/health")
    def health() -> dict[str, Any]:
        mods = ollama_models()
        return {
            "ok": True,
            "service": "homelab-cpu-micro",
            "node": "nucbox",
            "ocrEngine": "rapidocr-onnxruntime-cpu",
            "llmOnline": bool(mods),
            "llmModels": mods,
            "defaultModel": default_model,
            "stats": stats,
        }

    @app.post("/v1/ocr")
    async def ocr_endpoint(file: Any = File(...)) -> dict[str, Any]:
        raw = await file.read()
        bounds = clamp_micro_params(128, 0.1, image_bytes=len(raw))
        if not bounds["imageAllowed"] or len(raw) == 0:
            raise HTTPException(status_code=413, detail="image empty or exceeds 12MB cap")
        suffix = Path(file.filename or "img.png").suffix or ".png"
        with tempfile.NamedTemporaryFile(suffix=suffix, delete=False) as tf:
            tf.write(raw)
            p = Path(tf.name)
        t0 = time.perf_counter()
        lease_id = f"ocr-{threading.get_ident()}-{int(time.time() * 1000) % 100000}"
        try:
            with on_demand_boost(lease_id, pct=95, ttl=120), ocr_lock:
                res, _ = ocr_engine(str(p))
            lines = [str(item[1]).strip() for item in (res or []) if len(item) >= 2 and str(item[1]).strip()]
            ms = round((time.perf_counter() - t0) * 1000, 1)
            stats["ocr_calls"] += 1
            stats["last_ocr_ms"] = ms
            return {
                "ok": True,
                "node": "nucbox",
                "engine": "rapidocr-onnxruntime-cpu",
                "wallMs": ms,
                "lineCount": len(lines),
                "text": "\n".join(lines),
                "lines": lines,
            }
        finally:
            p.unlink(missing_ok=True)

    @app.post("/v1/chat/completions")
    async def chat_completions(body: dict[str, Any]) -> dict[str, Any]:
        bounds = clamp_micro_params(body.get("max_tokens", 128), body.get("temperature", 0.1))
        model = str(body.get("model") or default_model).strip() or default_model
        payload = {
            "model": model,
            "messages": body.get("messages") or [],
            "max_tokens": bounds["maxTokens"],
            "temperature": bounds["temperature"],
            "stream": False,
        }
        t0 = time.perf_counter()
        lease_id = f"llm-{threading.get_ident()}-{int(time.time() * 1000) % 100000}"
        req = urllib.request.Request(
            f"{base_ollama}/v1/chat/completions",
            data=json.dumps(payload).encode("utf-8"),
            headers={"Content-Type": "application/json"},
            method="POST",
        )
        try:
            with on_demand_boost(lease_id, pct=95, ttl=90):
                with urllib.request.urlopen(req, timeout=60.0) as r:
                    out = json.loads(r.read().decode("utf-8"))
        except Exception as exc:
            raise HTTPException(status_code=502, detail=f"local cpu llm backend error: {exc}") from exc
        wall_s = max(0.001, time.perf_counter() - t0)
        ct = int(((out.get("usage") or {}).get("completion_tokens")) or 0)
        stats["llm_calls"] += 1
        stats["last_llm_ms"] = round(wall_s * 1000, 1)
        if ct > 0:
            stats["last_llm_tps"] = round(ct / wall_s, 1)
        return out

    uvicorn.run(app, host=host, port=port, log_level="warning")


def main() -> None:
    parser = argparse.ArgumentParser(description="HomeLab NucBox CPU Micro-LLM + RapidOCR")
    parser.add_argument("--host", default="0.0.0.0")
    parser.add_argument("--port", type=int, default=18125)
    parser.add_argument("--ollama-url", default=os.environ.get("HOMELAB_NUCBOX_OLLAMA", "http://127.0.0.1:11434"))
    parser.add_argument("--model", default=os.environ.get("HOMELAB_MICRO_MODEL", "qwen2.5:0.5b"))
    args = parser.parse_args()
    run_server(args.host, args.port, args.ollama_url, args.model)


if __name__ == "__main__":
    main()
