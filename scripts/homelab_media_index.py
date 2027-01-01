#!/usr/bin/env python3
"""HomeLab Pro — Cross-Node Multimodal Media Indexer (NucBox QSV -> M4a ASR/Align -> Flash/Local SQLite FTS5)."""

from __future__ import annotations

import argparse
import base64
import hashlib
import json
import os
import subprocess
import sys
import tempfile
import time
import urllib.request
from pathlib import Path
from typing import Any

SCRIPT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPT_DIR))
from homelab_fleet_tune import select_media_worker  # noqa: E402
from homelab_silicon_pool import MultimodalIndexStore  # noqa: E402

DEFAULT_DB = Path(os.environ.get("HOMELAB_MEDIA_INDEX_DB", str(Path.home() / ".local/state/homelab-media-index/index.sqlite3")))
IMAGE_EXTS = {".png", ".jpg", ".jpeg", ".webp", ".heic", ".bmp", ".tiff"}
MEDIA_EXTS = {".mp4", ".mov", ".mkv", ".webm", ".m4v", ".wav", ".mp3", ".m4a", ".flac", ".ogg", ".aac"} | IMAGE_EXTS
VIDEO_EXTS = {".mp4", ".mov", ".mkv", ".webm", ".m4v"}
ANE_TAGGER_BIN = Path(os.environ.get("HOMELAB_ANE_TAGGER", str(Path.home() / "bin" / "ane-vision-tagger")))


def resolve_tailscale_ip(needle: str) -> str:
    try:
        r = subprocess.run(["tailscale", "status", "--json"], capture_output=True, text=True, timeout=4)
        if r.returncode != 0:
            return ""
        doc = json.loads(r.stdout)
        for peer in (doc.get("Peer") or {}).values():
            hn = (peer.get("HostName") or "").lower()
            dns = (peer.get("DNSName") or "").lower()
            if needle in hn or needle in dns:
                ips = peer.get("TailscaleIPs") or []
                if ips:
                    return str(ips[0])
    except Exception:
        pass
    return ""


def qsv_base_url() -> str:
    env = os.environ.get("HOMELAB_QSV_URL", "").strip()
    if env:
        return env.rstrip("/")
    ip = resolve_tailscale_ip("nucbox")
    return f"http://{ip}:18110" if ip else ""


def m4a_base_url() -> str:
    env = os.environ.get("HOMELAB_M4A_HUB_URL", "").strip()
    if env:
        return env.rstrip("/")
    ip = resolve_tailscale_ip("m4a")
    return f"http://{ip}:18090" if ip else ""


def http_json(url: str, payload: dict[str, Any] | None = None, timeout: float = 30.0) -> dict[str, Any]:
    data = json.dumps(payload).encode("utf-8") if payload is not None else None
    headers = {"Content-Type": "application/json"} if data is not None else {}
    req = urllib.request.Request(url, data=data, headers=headers, method="POST" if data is not None else "GET")
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with opener.open(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode("utf-8"))


def post_multipart_wav(url: str, wav_bytes: bytes, filename: str, language: str = "Chinese", timeout: float = 120.0) -> dict[str, Any]:
    boundary = f"----HomeLabBoundary{int(time.time() * 1000)}"
    parts = [
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"language\"\r\n\r\n{language}\r\n".encode("utf-8"),
        f"--{boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{filename}\"\r\nContent-Type: audio/wav\r\n\r\n".encode("utf-8"),
        wav_bytes,
        f"\r\n--{boundary}--\r\n".encode("utf-8"),
    ]
    body = b"".join(parts)
    req = urllib.request.Request(
        url,
        data=body,
        headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
        method="POST",
    )
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with opener.open(req, timeout=timeout) as resp:
        return json.loads(resp.read().decode("utf-8"))


def flash_qsv_base_url() -> str:
    env = os.environ.get("HOMELAB_FLASH_QSV_URL", "").strip()
    if env:
        return env.rstrip("/")
    ip = resolve_tailscale_ip("flash")
    return f"http://{ip}:18110" if ip else ""


def extract_audio_via_qsv_or_local(src: Path, qsv_url: str) -> tuple[bytes, float, int, str]:
    is_video = src.suffix.lower() in VIDEO_EXTS
    keyframe_count = 0
    flash_url = flash_qsv_base_url()
    size_mb = src.stat().st_size / (1024 * 1024) if src.exists() else 0.0
    route = select_media_worker(
        path=str(src),
        size_mb=size_mb,
        flash_qsv_online=bool(flash_url),
        nucbox_qsv_online=bool(qsv_url),
    )

    if route["target"] == "flash-qsv" and flash_url:
        try:
            res = http_json(
                f"{flash_url}/v1/media/extract-audio",
                {"source_path": str(src), "sample_rate": 16000, "return_b64": True},
                timeout=120.0,
            )
            if res.get("ok") and res.get("wav_b64"):
                if is_video:
                    try:
                        kf = http_json(
                            f"{flash_url}/v1/media/keyframes",
                            {"source_path": str(src), "interval_sec": 5.0, "return_b64": False},
                            timeout=120.0,
                        )
                        keyframe_count = int(kf.get("frameCount") or 0)
                    except Exception:
                        pass
                return base64.b64decode(res["wav_b64"]), float(res.get("durationSec") or 0.0), keyframe_count, "flash-qsv-zerocopy"
        except Exception:
            pass

    raw = src.read_bytes()
    # Offload to NucBox QSV when routed inline (<= 24MB) and service online
    if route["target"] == "nucbox-qsv" and qsv_url and len(raw) <= 24 * 1024 * 1024:
        try:
            b64 = base64.b64encode(raw).decode("ascii")
            res = http_json(
                f"{qsv_url}/v1/media/extract-audio",
                {"media_b64": b64, "filename": src.name, "sample_rate": 16000, "return_b64": True},
                timeout=90.0,
            )
            if res.get("ok") and res.get("wav_b64"):
                if is_video:
                    try:
                        kf = http_json(
                            f"{qsv_url}/v1/media/keyframes",
                            {"media_b64": b64, "filename": src.name, "interval_sec": 5.0, "return_b64": False},
                            timeout=90.0,
                        )
                        keyframe_count = int(kf.get("frameCount") or 0)
                    except Exception:
                        pass
                return base64.b64decode(res["wav_b64"]), float(res.get("durationSec") or 0.0), keyframe_count, "nucbox-qsv"
        except Exception:
            pass

    # Local ffmpeg fallback
    with tempfile.NamedTemporaryFile(suffix=".wav", delete=False) as tf:
        wav_path = Path(tf.name)
    try:
        subprocess.run(
            ["ffmpeg", "-hide_banner", "-nostdin", "-y", "-i", str(src), "-map", "0:a:0", "-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", str(wav_path)],
            check=True, capture_output=True, timeout=120,
        )
        r = subprocess.run(
            ["ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", str(wav_path)],
            capture_output=True, text=True, timeout=10,
        )
        dur = float(r.stdout.strip() or "0")
        return wav_path.read_bytes(), dur, keyframe_count, "local-ffmpeg"
    finally:
        wav_path.unlink(missing_ok=True)


def run_ane_vision_tagger(image_path: Path, m4a_url: str = "") -> dict[str, Any]:
    """Run Apple Neural Engine Vision OCR + Scene Classification (local M5 ANE first, M4a /v1/vision/ane fallback)."""
    if ANE_TAGGER_BIN.is_file() and os.access(ANE_TAGGER_BIN, os.X_OK):
        try:
            r = subprocess.run([str(ANE_TAGGER_BIN), str(image_path)], capture_output=True, text=True, timeout=30)
            if r.returncode == 0 and r.stdout.strip():
                d = json.loads(r.stdout.strip())
                if d.get("ok"):
                    d["aneNode"] = "m5-ane"
                    return d
        except Exception:
            pass
    if m4a_url:
        try:
            boundary = f"----HomeLabVision{int(time.time() * 1000)}"
            raw = image_path.read_bytes()
            body = b"".join([
                f"--{boundary}\r\nContent-Disposition: form-data; name=\"file\"; filename=\"{image_path.name}\"\r\nContent-Type: application/octet-stream\r\n\r\n".encode("utf-8"),
                raw,
                f"\r\n--{boundary}--\r\n".encode("utf-8"),
            ])
            req = urllib.request.Request(
                f"{m4a_url}/v1/vision/ane",
                data=body,
                headers={"Content-Type": f"multipart/form-data; boundary={boundary}"},
                method="POST",
            )
            opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
            with opener.open(req, timeout=45.0) as resp:
                d = json.loads(resp.read().decode("utf-8"))
                if d.get("ok"):
                    d["aneNode"] = "m4a-ane"
                    return d
        except Exception:
            pass
    return {"ok": False, "text": "", "tags": [], "aneNode": "none"}


def index_one_file(store: MultimodalIndexStore, src: Path, language: str = "Chinese") -> dict[str, Any]:
    src = src.expanduser().resolve()
    if not src.is_file():
        raise FileNotFoundError(f"file not found: {src}")
    sha = hashlib.sha256(src.read_bytes()).hexdigest()
    ext = src.suffix.lower()
    m4a_url = m4a_base_url()
    t0 = time.perf_counter()

    # Pure image path -> Apple ANE Vision OCR + Scene Classification (0 GPU/CPU contention!)
    if ext in IMAGE_EXTS:
        vis = run_ane_vision_tagger(src, m4a_url=m4a_url)
        if not vis.get("ok"):
            raise RuntimeError(f"ANE vision tagging failed for {src}: {vis.get('error', 'unavailable')}")
        tag_str = " ".join(t["label"] for t in (vis.get("tags") or [])[:8])
        combined = " ".join(p for p in [vis.get("text", "").strip(), f"[scene: {tag_str}]" if tag_str else ""] if p)
        segments = [{"startSec": 0.0, "endSec": 0.0, "text": combined or src.stem, "modality": "vision-ane"}]
        rec = store.upsert_asset(
            path=str(src),
            media_type="image",
            sha256=sha,
            duration_sec=0.0,
            segments=segments,
            keyframe_count=1,
            source_node=str(vis.get("aneNode", "m5-ane")),
        )
        mirror_to_flash(store.db_path)
        return {
            "ok": True,
            "path": str(src),
            "mediaType": "image",
            "aneNode": vis.get("aneNode"),
            "tags": vis.get("tags") or [],
            "segments": segments,
            "wallMs": round((time.perf_counter() - t0) * 1000, 1),
            **rec,
        }

    media_type = "video" if ext in VIDEO_EXTS else "audio"

    qsv_url = qsv_base_url()
    if not m4a_url:
        raise RuntimeError("M4a small-model-hub not reachable via Tailscale")

    wav_bytes, dur, kf_count, demux_node = extract_audio_via_qsv_or_local(src, qsv_url)
    aligned = post_multipart_wav(f"{m4a_url}/v1/align", wav_bytes, src.stem + ".wav", language=language)
    segments = [
        {
            "startSec": s["startSec"],
            "endSec": s["endSec"],
            "text": s["text"],
            "modality": "audio",
        }
        for s in (aligned.get("segments") or [])
    ]
    # Also run ANE Vision OCR/scene tagging on up to 4 evenly-spaced video keyframes
    if media_type == "video" and dur > 0 and (ANE_TAGGER_BIN.is_file() or m4a_url):
        step = max(5.0, dur / 4.0)
        with tempfile.TemporaryDirectory(prefix="hl_kf_") as td:
            for idx in range(min(4, max(1, int(dur / step) + 1))):
                ts = round(min(max(0.0, idx * step), max(0.0, dur - 0.1)), 2)
                img_p = Path(td) / f"kf_{idx}.jpg"
                r = subprocess.run(
                    ["ffmpeg", "-hide_banner", "-nostdin", "-y", "-ss", str(ts), "-i", str(src), "-frames:v", "1", "-q:v", "4", str(img_p)],
                    capture_output=True, timeout=20,
                )
                if r.returncode == 0 and img_p.is_file():
                    vis = run_ane_vision_tagger(img_p, m4a_url=m4a_url)
                    if vis.get("ok"):
                        tag_str = " ".join(t["label"] for t in (vis.get("tags") or [])[:6])
                        vtxt = " ".join(p for p in [vis.get("text", "").strip(), f"[scene: {tag_str}]" if tag_str else ""] if p)
                        if vtxt:
                            segments.append({
                                "startSec": ts,
                                "endSec": round(min(dur, ts + step), 2),
                                "text": vtxt,
                                "modality": "vision-ane",
                            })
                        kf_count = max(kf_count, idx + 1)
    rec = store.upsert_asset(
        path=str(src),
        media_type=media_type,
        sha256=sha,
        duration_sec=float(aligned.get("duration_sec") or dur),
        segments=segments,
        keyframe_count=kf_count,
        source_node=f"{demux_node}+m4a+ane",
    )
    # Best-effort mirror to Flash NAS NVMe vault
    mirror_to_flash(store.db_path)
    return {
        "ok": True,
        "path": str(src),
        "mediaType": media_type,
        "demuxNode": demux_node,
        "alignNode": "m4a",
        "durationSec": float(aligned.get("duration_sec") or dur),
        "keyframeCount": kf_count,
        "segments": segments,
        "wallMs": round((time.perf_counter() - t0) * 1000, 1),
        **rec,
    }


def mirror_to_flash(db_path: Path) -> bool:
    try:
        subprocess.run(
            ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=3", "flash", "mkdir -p /vol1/homelab-media-index"],
            capture_output=True, timeout=6, check=False,
        )
        r = subprocess.run(
            ["scp", "-q", "-o", "BatchMode=yes", "-o", "ConnectTimeout=3", str(db_path), "flash:/vol1/homelab-media-index/index.sqlite3"],
            capture_output=True, timeout=10, check=False,
        )
        return r.returncode == 0
    except Exception:
        return False


def main() -> None:
    parser = argparse.ArgumentParser(description="HomeLab Cross-Node Multimodal Media Index CLI")
    parser.add_argument("--db", default=str(DEFAULT_DB))
    sub = parser.add_subparsers(dest="cmd", required=True)

    p_idx = sub.add_parser("index")
    p_idx.add_argument("target")
    p_idx.add_argument("--lang", default="Chinese")

    p_s = sub.add_parser("search")
    p_s.add_argument("query")
    p_s.add_argument("--limit", type=int, default=12)

    sub.add_parser("status")

    args = parser.parse_args()
    store = MultimodalIndexStore(Path(args.db))

    if args.cmd == "status":
        print(json.dumps({"ok": True, "index": store.stats()}, ensure_ascii=False, indent=2))
        return

    if args.cmd == "search":
        hits = store.search(args.query, limit=args.limit)
        print(json.dumps({"ok": True, "query": args.query, "count": len(hits), "hits": hits}, ensure_ascii=False, indent=2))
        return

    target = Path(args.target).expanduser().resolve()
    files = [target] if target.is_file() else sorted(p for p in target.rglob("*") if p.is_file() and p.suffix.lower() in MEDIA_EXTS)[:32]
    results = [index_one_file(store, f, language=args.lang) for f in files]
    print(json.dumps({"ok": True, "indexed": len(results), "results": results}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
