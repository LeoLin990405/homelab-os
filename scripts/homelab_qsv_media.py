#!/usr/bin/env python3
"""HomeLab Pro — Intel N100 QSV/VAAPI Hardware Media Offload Service (:18110).

Offloads video proxy transcoding, 16kHz mono PCM16 audio extraction, and
timestamped keyframe extraction to Intel Quick Sync / VAAPI (/dev/dri/renderD128)
so Apple Silicon Macs stay cool and dedicated to LLM/VLM inference.
"""

from __future__ import annotations

import argparse
import base64
import fcntl
import hashlib
import json
import math
import os
import re
import shutil
import subprocess
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from typing import Any

DRI_RENDER_DEV = os.environ.get("HOMELAB_DRI_DEVICE", "/dev/dri/renderD128")
DEFAULT_PORT = int(os.environ.get("HOMELAB_QSV_PORT", "18110"))
WORK_ROOT = Path(os.environ.get("HOMELAB_QSV_WORK_ROOT", str(Path.home() / ".local/state/homelab-qsv-media")))
LOCK_PATH = Path(os.environ.get("HOMELAB_QSV_LOCK", "/tmp/homelab-qsv-media.lock"))
MAX_CONCURRENT_JOBS = max(1, min(4, int(os.environ.get("HOMELAB_QSV_MAX_JOBS", "2"))))

SAFE_CODECS = {"h264_vaapi", "hevc_vaapi", "h264_qsv", "hevc_qsv", "av1_qsv", "av1_vaapi", "libx264"}
SAFE_FILENAME_RE = re.compile(r"^[A-Za-z0-9._-]{1,128}$")

_job_sem = threading.BoundedSemaphore(MAX_CONCURRENT_JOBS)
_state_lock = threading.Lock()
_stats: dict[str, Any] = {
    "started_at": int(time.time() * 1000),
    "jobs_total": 0,
    "jobs_failed": 0,
    "active_jobs": 0,
    "last_selftest": None,
}


def sanitize_output_name(name: str, default_ext: str = ".mp4") -> str:
    base = Path(name or "").name.strip()
    base = re.sub(r"[^A-Za-z0-9._-]+", "_", base)
    base = re.sub(r"\.{2,}", ".", base).strip("._")
    if not base:
        base = f"media_{int(time.time())}"
    if "." not in base:
        base = base + default_ext
    if len(base) > 120:
        stem, dot, ext = base.rpartition(".")
        base = stem[:100] + (dot + ext[:16] if dot else default_ext)
    return base


def confine_path(raw: str, allowed_roots: list[Path]) -> Path:
    if not raw or "\x00" in raw or "\n" in raw or "\r" in raw:
        raise ValueError("path contains forbidden control characters")
    p = Path(raw).expanduser()
    if ".." in p.parts:
        raise ValueError("path traversal ('..') is forbidden")
    resolved = p.resolve()
    for root in allowed_roots:
        rr = root.expanduser().resolve()
        if resolved == rr or rr in resolved.parents:
            return resolved
    raise ValueError(f"path {resolved} escapes allowed work roots")


def clamp_int(val: Any, lo: int, hi: int, default: int) -> int:
    try:
        n = int(val)
    except (TypeError, ValueError):
        return default
    return max(lo, min(hi, n))


def clamp_float(val: Any, lo: float, hi: float, default: float) -> float:
    try:
        f = float(val)
    except (TypeError, ValueError):
        return default
    if not math.isfinite(f):
        return default
    return max(lo, min(hi, f))


def build_extract_audio_cmd(src: Path, dst: Path, sample_rate: int = 16000) -> list[str]:
    sr = clamp_int(sample_rate, 8000, 48000, 16000)
    return [
        "ffmpeg", "-hide_banner", "-nostdin", "-y",
        "-i", str(src),
        "-map", "0:a:0", "-vn",
        "-ac", "1", "-ar", str(sr),
        "-c:a", "pcm_s16le",
        str(dst),
    ]


def build_qsv_proxy_cmd(
    src: Path,
    dst: Path,
    *,
    codec: str = "h264_vaapi",
    max_height: int = 720,
    bitrate_kbps: int = 3500,
    dri_device: str = DRI_RENDER_DEV,
) -> list[str]:
    c = codec if codec in SAFE_CODECS else "h264_vaapi"
    h = clamp_int(max_height, 240, 2160, 720)
    br = clamp_int(bitrate_kbps, 500, 25000, 3500)
    if c.endswith("_vaapi"):
        return [
            "ffmpeg", "-hide_banner", "-nostdin", "-y",
            "-vaapi_device", dri_device,
            "-i", str(src),
            "-vf", f"format=nv12,hwupload,scale_vaapi=-2:{h}",
            "-c:v", c, "-b:v", f"{br}k",
            "-c:a", "aac", "-b:a", "128k",
            "-movflags", "+faststart",
            str(dst),
        ]
    if c.endswith("_qsv"):
        return [
            "ffmpeg", "-hide_banner", "-nostdin", "-y",
            "-init_hw_device", f"qsv=hw:{dri_device}",
            "-filter_hw_device", "hw",
            "-i", str(src),
            "-vf", f"format=nv12,hwupload=extra_hw_frames=64,scale_qsv=-2:{h}",
            "-c:v", c, "-b:v", f"{br}k",
            "-c:a", "aac", "-b:a", "128k",
            "-movflags", "+faststart",
            str(dst),
        ]
    return [
        "ffmpeg", "-hide_banner", "-nostdin", "-y",
        "-i", str(src),
        "-vf", f"scale=-2:{h}",
        "-c:v", "libx264", "-preset", "veryfast", "-b:v", f"{br}k",
        "-c:a", "aac", "-b:a", "128k",
        "-movflags", "+faststart",
        str(dst),
    ]


def build_keyframes_cmd(
    src: Path,
    out_pattern: Path,
    *,
    interval_sec: float = 5.0,
    max_width: int = 960,
    max_frames: int = 60,
) -> list[str]:
    iv = clamp_float(interval_sec, 0.5, 120.0, 5.0)
    w = clamp_int(max_width, 160, 1920, 960)
    mf = clamp_int(max_frames, 1, 240, 60)
    fps_expr = f"1/{iv:.3f}"
    return [
        "ffmpeg", "-hide_banner", "-nostdin", "-y",
        "-i", str(src),
        "-vf", f"fps={fps_expr},scale='min({w},iw)':-2",
        "-frames:v", str(mf),
        "-q:v", "4",
        str(out_pattern),
    ]


def probe_hardware() -> dict[str, Any]:
    dri_exists = Path(DRI_RENDER_DEV).exists()
    ffmpeg_bin = shutil.which("ffmpeg")
    encoders: list[str] = []
    hwaccels: list[str] = []
    if ffmpeg_bin:
        try:
            r = subprocess.run([ffmpeg_bin, "-hide_banner", "-hwaccels"], capture_output=True, text=True, timeout=5)
            hwaccels = [l.strip() for l in r.stdout.splitlines()[1:] if l.strip()]
        except Exception:
            pass
        try:
            r = subprocess.run([ffmpeg_bin, "-hide_banner", "-encoders"], capture_output=True, text=True, timeout=5)
            for line in r.stdout.splitlines():
                for want in ("av1_qsv", "hevc_qsv", "h264_qsv", "av1_vaapi", "hevc_vaapi", "h264_vaapi"):
                    if f" {want} " in line and want not in encoders:
                        encoders.append(want)
        except Exception:
            pass
    return {
        "driDevice": DRI_RENDER_DEV,
        "driAvailable": dri_exists,
        "ffmpegAvailable": bool(ffmpeg_bin),
        "hwaccels": hwaccels,
        "hardwareEncoders": encoders,
    }


def run_hardware_selftest(duration_sec: int = 2) -> dict[str, Any]:
    dur = clamp_int(duration_sec, 1, 5, 2)
    frames = dur * 30
    results: list[dict[str, Any]] = []
    # Try VAAPI first (most reliable on Linux Intel N100 mesa/iHD), then QSV
    candidates = [
        ("h264_vaapi", [
            "ffmpeg", "-hide_banner", "-nostdin", "-y",
            "-vaapi_device", DRI_RENDER_DEV,
            "-f", "lavfi", "-i", f"testsrc2=size=1920x1080:rate=30:duration={dur}",
            "-vf", "format=nv12,hwupload",
            "-c:v", "h264_vaapi", "-b:v", "4M", "-f", "null", "-",
        ]),
        ("hevc_vaapi", [
            "ffmpeg", "-hide_banner", "-nostdin", "-y",
            "-vaapi_device", DRI_RENDER_DEV,
            "-f", "lavfi", "-i", f"testsrc2=size=1920x1080:rate=30:duration={dur}",
            "-vf", "format=nv12,hwupload",
            "-c:v", "hevc_vaapi", "-b:v", "4M", "-f", "null", "-",
        ]),
        ("h264_qsv", [
            "ffmpeg", "-hide_banner", "-nostdin", "-y",
            "-init_hw_device", f"qsv=hw:{DRI_RENDER_DEV}",
            "-filter_hw_device", "hw",
            "-f", "lavfi", "-i", f"testsrc2=size=1920x1080:rate=30:duration={dur}",
            "-vf", "format=nv12,hwupload=extra_hw_frames=64",
            "-c:v", "h264_qsv", "-b:v", "4M", "-f", "null", "-",
        ]),
    ]
    best: dict[str, Any] | None = None
    for codec, cmd in candidates:
        t0 = time.perf_counter()
        try:
            r = subprocess.run(cmd, capture_output=True, text=True, timeout=20)
            ms = round((time.perf_counter() - t0) * 1000, 1)
            ok = r.returncode == 0
            fps = round(frames / max(0.001, ms / 1000.0), 1) if ok else 0.0
            entry = {
                "codec": codec,
                "ok": ok,
                "wallMs": ms,
                "fps1080p": fps,
                "error": "" if ok else (r.stderr or "")[-220:].strip(),
            }
        except Exception as exc:
            entry = {"codec": codec, "ok": False, "wallMs": 0.0, "fps1080p": 0.0, "error": str(exc)}
        results.append(entry)
        if entry["ok"] and (best is None or entry["fps1080p"] > best["fps1080p"]):
            best = entry

    summary = {
        "ok": best is not None,
        "checkedAt": int(time.time() * 1000),
        "preferredCodec": best["codec"] if best else None,
        "bestFps1080p": best["fps1080p"] if best else 0.0,
        "results": results,
    }
    with _state_lock:
        _stats["last_selftest"] = summary
    return summary


def probe_duration_sec(media_path: Path) -> float:
    try:
        r = subprocess.run(
            ["ffprobe", "-v", "error", "-show_entries", "format=duration", "-of", "default=noprint_wrappers=1:nokey=1", str(media_path)],
            capture_output=True, text=True, timeout=10,
        )
        v = float(r.stdout.strip())
        return round(v, 3) if math.isfinite(v) and v >= 0 else 0.0
    except Exception:
        return 0.0


class QSVMediaHandler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, fmt: str, *args: Any) -> None:
        return

    def _send_json(self, code: int, obj: dict[str, Any]) -> None:
        raw = json.dumps(obj, ensure_ascii=False).encode("utf-8")
        self.send_response(code)
        self.send_header("Content-Type", "application/json; charset=utf-8")
        self.send_header("Content-Length", str(len(raw)))
        self.send_header("Cache-Control", "no-store")
        self.send_header("Connection", "close")
        self.end_headers()
        self.wfile.write(raw)
        self.close_connection = True

    def _read_json(self, max_bytes: int = 32 << 20) -> dict[str, Any]:
        cl = int(self.headers.get("Content-Length", "0") or "0")
        if cl <= 0:
            return {}
        if cl > max_bytes:
            raise ValueError("payload too large")
        raw = self.rfile.read(cl)
        return json.loads(raw.decode("utf-8"))

    def do_GET(self) -> None:
        if self.path.split("?")[0] == "/health":
            with _state_lock:
                st = dict(_stats)
            self._send_json(200, {
                "ok": True,
                "service": "homelab-qsv-media",
                "node": os.uname().nodename,
                "maxConcurrentJobs": MAX_CONCURRENT_JOBS,
                "hardware": probe_hardware(),
                "stats": st,
            })
            return
        self._send_json(404, {"ok": False, "error": "not found"})

    def do_POST(self) -> None:
        path = self.path.split("?")[0]
        if path == "/v1/media/selftest":
            try:
                _ = self._read_json(max_bytes=64 << 10)
            except Exception:
                pass
            if not _job_sem.acquire(timeout=10):
                self._send_json(503, {"ok": False, "error": "qsv worker busy"})
                return
            try:
                with _state_lock:
                    _stats["active_jobs"] += 1
                    _stats["jobs_total"] += 1
                res = run_hardware_selftest(2)
                self._send_json(200 if res["ok"] else 500, res)
            finally:
                with _state_lock:
                    _stats["active_jobs"] -= 1
                _job_sem.release()
            return

        if path in ("/v1/media/extract-audio", "/v1/media/proxy", "/v1/media/keyframes"):
            if not _job_sem.acquire(timeout=10):
                self._send_json(503, {"ok": False, "error": "qsv worker busy"})
                return
            with _state_lock:
                _stats["active_jobs"] += 1
                _stats["jobs_total"] += 1
            try:
                req = self._read_json()
                res = self._handle_media_job(path, req)
                self._send_json(200, res)
            except Exception as exc:
                with _state_lock:
                    _stats["jobs_failed"] += 1
                self._send_json(400, {"ok": False, "error": str(exc)})
            finally:
                with _state_lock:
                    _stats["active_jobs"] -= 1
                _job_sem.release()
            return

        self._send_json(404, {"ok": False, "error": "not found"})

    def _handle_media_job(self, path: str, req: dict[str, Any]) -> dict[str, Any]:
        WORK_ROOT.mkdir(parents=True, exist_ok=True)
        allowed_roots = [WORK_ROOT, Path("/tmp")]
        for extra in os.environ.get("HOMELAB_QSV_EXTRA_ROOTS", "").split(":"):
            if extra.strip():
                allowed_roots.append(Path(extra.strip()))
        tmp_dir = Path(tempfile.mkdtemp(prefix="qsv_", dir=str(WORK_ROOT)))
        try:
            if req.get("media_b64"):
                raw = base64.b64decode(req["media_b64"])
                fname = sanitize_output_name(req.get("filename") or "input.mp4", ".mp4")
                src = tmp_dir / fname
                src.write_bytes(raw)
            elif req.get("source_path"):
                src = confine_path(str(req["source_path"]), allowed_roots)
                if not src.is_file():
                    raise ValueError("source_path does not exist")
            else:
                raise ValueError("media_b64 or source_path is required")

            sha = hashlib.sha256(src.read_bytes()).hexdigest()[:16]
            t0 = time.perf_counter()

            if path == "/v1/media/extract-audio":
                dst = tmp_dir / "audio_16k.wav"
                cmd = build_extract_audio_cmd(src, dst, req.get("sample_rate", 16000))
                r = subprocess.run(cmd, capture_output=True, text=True, timeout=120)
                if r.returncode != 0 or not dst.is_file():
                    raise RuntimeError((r.stderr or "ffmpeg extract-audio failed")[-300:])
                wav_bytes = dst.read_bytes()
                return {
                    "ok": True,
                    "op": "extract-audio",
                    "sha256": sha,
                    "durationSec": probe_duration_sec(dst),
                    "bytes": len(wav_bytes),
                    "wallMs": round((time.perf_counter() - t0) * 1000, 1),
                    "wav_b64": base64.b64encode(wav_bytes).decode("ascii") if req.get("return_b64", True) else None,
                }

            if path == "/v1/media/proxy":
                out_dir = WORK_ROOT / "proxies"
                out_dir.mkdir(parents=True, exist_ok=True)
                out_name = sanitize_output_name(req.get("output_name") or f"{src.stem}_proxy.mp4", ".mp4")
                dst = out_dir / out_name
                codec = str(req.get("codec") or "h264_vaapi")
                cmd = build_qsv_proxy_cmd(
                    src, dst,
                    codec=codec,
                    max_height=req.get("max_height", 720),
                    bitrate_kbps=req.get("bitrate_kbps", 3500),
                )
                r = subprocess.run(cmd, capture_output=True, text=True, timeout=300)
                if r.returncode != 0:
                    # Graceful software fallback if codec unsupported on current media pixel format
                    cmd = build_qsv_proxy_cmd(src, dst, codec="libx264", max_height=req.get("max_height", 720), bitrate_kbps=req.get("bitrate_kbps", 3500))
                    r = subprocess.run(cmd, capture_output=True, text=True, timeout=300)
                    codec = "libx264-fallback"
                if r.returncode != 0 or not dst.is_file():
                    raise RuntimeError((r.stderr or "proxy encode failed")[-300:])
                return {
                    "ok": True,
                    "op": "proxy",
                    "codec": codec,
                    "outputPath": str(dst),
                    "bytes": dst.stat().st_size,
                    "durationSec": probe_duration_sec(dst),
                    "wallMs": round((time.perf_counter() - t0) * 1000, 1),
                }

            # /v1/media/keyframes
            iv = clamp_float(req.get("interval_sec", 5.0), 0.5, 120.0, 5.0)
            out_pat = tmp_dir / "kf_%04d.jpg"
            cmd = build_keyframes_cmd(
                src, out_pat,
                interval_sec=iv,
                max_width=req.get("max_width", 960),
                max_frames=req.get("max_frames", 30),
            )
            r = subprocess.run(cmd, capture_output=True, text=True, timeout=180)
            if r.returncode != 0:
                raise RuntimeError((r.stderr or "keyframes failed")[-300:])
            frames = sorted(tmp_dir.glob("kf_*.jpg"))
            items = []
            for idx, fp in enumerate(frames):
                pts = round(idx * iv, 3)
                items.append({
                    "index": idx,
                    "ptsSec": pts,
                    "bytes": fp.stat().st_size,
                    "jpeg_b64": base64.b64encode(fp.read_bytes()).decode("ascii") if req.get("return_b64", False) else None,
                })
            return {
                "ok": True,
                "op": "keyframes",
                "sha256": sha,
                "durationSec": probe_duration_sec(src),
                "intervalSec": iv,
                "frameCount": len(items),
                "frames": items,
                "wallMs": round((time.perf_counter() - t0) * 1000, 1),
            }
        finally:
            shutil.rmtree(tmp_dir, ignore_errors=True)


def main() -> None:
    parser = argparse.ArgumentParser(description="HomeLab Intel QSV/VAAPI Media Offload Server")
    parser.add_argument("--host", default="0.0.0.0")
    parser.add_argument("--port", type=int, default=DEFAULT_PORT)
    parser.add_argument("--selftest", action="store_true")
    args = parser.parse_args()

    if args.selftest:
        print(json.dumps(run_hardware_selftest(2), indent=2, ensure_ascii=False))
        return

    WORK_ROOT.mkdir(parents=True, exist_ok=True)
    lock_fd = open(LOCK_PATH, "w")
    try:
        fcntl.flock(lock_fd.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        raise SystemExit(f"another homelab-qsv-media instance holds {LOCK_PATH}")

    # Warm up hardware probe at startup
    run_hardware_selftest(1)
    srv = ThreadingHTTPServer((args.host, args.port), QSVMediaHandler)
    print(f"[homelab-qsv-media] listening on {args.host}:{args.port} dri={DRI_RENDER_DEV}", flush=True)
    srv.serve_forever()


if __name__ == "__main__":
    main()
