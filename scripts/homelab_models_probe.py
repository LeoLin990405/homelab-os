#!/usr/bin/env python3
"""
Homelab OS Local Model & App-Caller Real-Time Telemetry Probe (Zero-Intrusion)

Discovers running local AI inference runtimes (Ollama, MLX/Blurt, LM Studio,
llama-server, vLLM, SenseNova, ModelFarm), inspects resident models & VRAM,
attributes active callers (local Apps & remote Tailscale hosts), samples
Apple Silicon unified memory / swap / thermal pressure, pushes snapshots to
Homelab OS (/api/v2/models/ingest), and fires rate-limited macOS notifications
when persistent anomalies occur.
"""
from __future__ import annotations

import argparse
import glob
import json
import os
import platform
import re
import signal
import socket
import ssl
import subprocess
import sys
import time
import urllib.error
import urllib.request
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

# Known Tailscale host display map for remote caller attribution (optional LAN overrides via ~/.config/homelab/lan-labels.json).
KNOWN_REMOTE_HOSTS: dict[str, str] = {
    "100.114.210.4": "全闪 NAS (flash)",
    "100.94.112.1": "Mac mini M4a",
    "100.97.22.64": "MacBook Pro M5",
    "100.75.214.124": "MacBook M2",
    "100.119.49.58": "飞牛 NAS HA500",
    "100.79.229.114": "飞牛 NAS Gen8",
    "100.115.199.85": "Win11 主机 N305",
    "100.107.125.110": "Omarchy NucBox (mcode)",
    "100.92.215.1": "Omarchy A1706 (qwen)",
    "100.98.133.43": "Omarchy A1398 (kimi)",
    "100.101.247.85": "Omarchy A1278 (dsh)",
    "100.126.63.72": "主路由 N100",
    "127.0.0.1": "本机",
    "::1": "本机",
}
try:
    _lan_cfg = Path.home() / ".config/homelab/lan-labels.json"
    if _lan_cfg.is_file():
        KNOWN_REMOTE_HOSTS.update(json.loads(_lan_cfg.read_text(encoding="utf-8")))
except Exception:
    pass

GIN_LOG_RE = re.compile(
    r"\[GIN\]\s+(\d{4}/\d{2}/\d{2}\s+-\s+\d{2}:\d{2}:\d{2})\s+\|\s+(\d{3})\s+\|\s+([0-9.]+(?:µs|us|ms|s|m[0-9.]+s))\s+\|\s+([^\|]+?)\s+\|\s+([A-Z]+)\s+\"([^\"]+)\""
)


def run_cmd(cmd: list[str], timeout: float = 4.0) -> str:
    try:
        r = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout)
        return r.stdout or ""
    except Exception:
        return ""


def parse_duration_ms(raw: str) -> float:
    s = raw.strip()
    try:
        if s.endswith("ms"):
            return round(float(s[:-2]), 1)
        if s.endswith("µs") or s.endswith("us"):
            return round(float(s[:-2]) / 1000.0, 2)
        if "m" in s and s.endswith("s"):
            parts = s[:-1].split("m", 1)
            return round((float(parts[0]) * 60.0 + float(parts[1])) * 1000.0, 1)
        if s.endswith("s"):
            return round(float(s[:-1]) * 1000.0, 1)
    except ValueError:
        pass
    return 0.0


def http_get_json(url: str, timeout: float = 2.5) -> tuple[Any, int, str]:
    t0 = time.monotonic()
    try:
        req = urllib.request.Request(url, headers={"Accept": "application/json"})
        with urllib.request.urlopen(req, timeout=timeout) as resp:
            raw = resp.read().decode("utf-8", errors="replace")
            ms = int((time.monotonic() - t0) * 1000)
            return json.loads(raw), ms, ""
    except urllib.error.HTTPError as e:
        ms = int((time.monotonic() - t0) * 1000)
        return None, ms, f"HTTP {e.code}"
    except Exception as e:
        ms = int((time.monotonic() - t0) * 1000)
        return None, ms, str(e)[:120]


def sample_macos_resources() -> dict[str, Any]:
    out: dict[str, Any] = {
        "memoryTotalGb": 0.0,
        "memoryUsedGb": 0.0,
        "memoryFreePct": 0.0,
        "swapUsedGb": 0.0,
        "memoryPressure": "normal",
        "thermalState": "nominal",
        "cpuLoad1": 0.0,
    }
    mem_bytes_str = run_cmd(["sysctl", "-n", "hw.memsize"]).strip()
    if mem_bytes_str.isdigit():
        total_gb = int(mem_bytes_str) / (1024**3)
        out["memoryTotalGb"] = round(total_gb, 1)

    vm_txt = run_cmd(["vm_stat"], timeout=3.0)
    if vm_txt:
        m_pg = re.search(r"page size of (\d+) bytes", vm_txt)
        pg = int(m_pg.group(1)) if m_pg else 16384
        def _vm_gb(label: str) -> float:
            m = re.search(rf"{re.escape(label)}:\s+(\d+)\.", vm_txt)
            return round((int(m.group(1)) * pg) / (1024**3), 2) if m else 0.0
        out["memoryDetail"] = {
            "activeGb": _vm_gb("Pages active"),
            "wiredGb": _vm_gb("Pages wired down"),
            "compressedGb": _vm_gb("Pages occupied by compressor"),
            "cachedGb": _vm_gb("File-backed pages"),
            "inactiveGb": _vm_gb("Pages inactive"),
        }

    swap_txt = run_cmd(["sysctl", "-n", "vm.swapusage"])
    m_swap = re.search(r"used\s*=\s*([0-9.]+)([MG])", swap_txt)
    if m_swap:
        val = float(m_swap.group(1))
        out["swapUsedGb"] = round(val if m_swap.group(2) == "G" else val / 1024.0, 2)

    mp_txt = run_cmd(["memory_pressure"], timeout=3.0)
    m_free = re.search(r"System-wide memory free percentage:\s*(\d+)%", mp_txt)
    if m_free:
        free_pct = float(m_free.group(1))
        out["memoryFreePct"] = free_pct
        if out["memoryTotalGb"] > 0:
            out["memoryUsedGb"] = round(out["memoryTotalGb"] * (1.0 - free_pct / 100.0), 1)
    low_mp = mp_txt.lower()
    if "critical" in low_mp:
        out["memoryPressure"] = "critical"
    elif "warn" in low_mp:
        out["memoryPressure"] = "warn"
    else:
        out["memoryPressure"] = "normal"

    load_txt = run_cmd(["sysctl", "-n", "vm.loadavg"])
    m_load = re.search(r"\{\s*([0-9.]+)", load_txt)
    if m_load:
        out["cpuLoad1"] = round(float(m_load.group(1)), 2)

    therm_txt = run_cmd(["pmset", "-g", "therm"])
    m_spd = re.search(r"CPU_Speed_Limit\s*=\s*(\d+)", therm_txt)
    if m_spd:
        spd = int(m_spd.group(1))
        if spd <= 50:
            out["thermalState"] = "critical"
        elif spd <= 75:
            out["thermalState"] = "serious"
        elif spd < 100:
            out["thermalState"] = "fair"
    return out


def parse_ps_table() -> dict[int, dict[str, Any]]:
    txt = run_cmd(["ps", "-axo", "pid=,ppid=,%cpu=,rss=,command="], timeout=4.0)
    procs: dict[int, dict[str, Any]] = {}
    for line in txt.splitlines():
        parts = line.strip().split(None, 4)
        if len(parts) < 5:
            continue
        try:
            pid = int(parts[0])
            ppid = int(parts[1])
            cpu = float(parts[2])
            rss_mb = round(int(parts[3]) / 1024.0, 1)
            cmd = parts[4]
            procs[pid] = {"pid": pid, "ppid": ppid, "cpu": cpu, "rssMb": rss_mb, "cmd": cmd}
        except ValueError:
            continue
    return procs


def friendly_app_name(cmd: str) -> str:
    low = cmd.lower()
    if ".blurt" in low and "transcribe.py" in low:
        return "Blurt 语音听写"
    if ".blurt" in low and "polish.py" in low:
        return "Blurt 文本润色"
    if "blurt" in low:
        return "Blurt"
    if "lance_corpus" in low or "lance-corpus" in low:
        return "lance-corpus 语料向量化"
    if "memfw" in low:
        return "memfw 记忆检索"
    if "small-model-hub" in low:
        return "M4a 双中文 ASR 中枢"
    if "sensenova" in low:
        return "Conductor 决策引擎"
    if "splash" in low and ("11455" in low or "dflash" in low or "server.server" in low):
        return "Splash DFlash2 主力"
    if "omlx" in low:
        return "Conductor / Orca 主力"
    if "llama-omni" in low or "minicpm" in low:
        return "Blurt 多模态 (MiniCPM-o)"
    if "qmd" in low:
        return "qmd 知识库检索"
    if "conductor" in low or "orca" in low:
        return "Conductor / Orca"
    if "model-farm" in low or "farmctl" in low:
        return "ModelFarm"
    if "antigravity" in low:
        return "Antigravity"
    if "claude" in low:
        return "Claude"
    if "codex" in low:
        return "Codex"
    if "cursor" in low:
        return "Cursor"
    if "ollama" in low:
        return "Ollama CLI"
    if "ssh" in low:
        return "SSH 远端隧道"
    if "qdrant" in low:
        return "Qdrant"
    base = os.path.basename(cmd.split()[0]) if cmd.split() else "unknown"
    return base[:40]


def _parse_gin_epoch(ts_str: str) -> float:
    try:
        dt = time.strptime(ts_str.strip(), "%Y/%m/%d - %H:%M:%S")
        return time.mktime(dt)
    except Exception:
        return 0.0


def tail_ollama_log(log_path: str, engine_id: str, limit: int = 12) -> tuple[list[dict[str, Any]], float]:
    """Return (recent_events_newest_first, latest_server_restart_epoch)."""
    if not os.path.isfile(log_path):
        return [], 0.0
    try:
        with open(log_path, "rb") as f:
            f.seek(0, os.SEEK_END)
            size = f.tell()
            f.seek(max(0, size - 64 * 1024))
            chunk = f.read().decode("utf-8", errors="replace")
    except Exception:
        return [], 0.0
    events: list[dict[str, Any]] = []
    last_restart_epoch = 0.0
    for line in chunk.splitlines():
        if 'msg="Listening on ' in line and "time=" in line:
            # Example: time=2026-12-29T06:26:05.632-06:00 ...
            m_rt = re.search(r"time=(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2})", line)
            if m_rt:
                try:
                    last_restart_epoch = max(
                        last_restart_epoch,
                        time.mktime(time.strptime(m_rt.group(1), "%Y-%m-%dT%H:%M:%S")),
                    )
                except Exception:
                    pass
            continue
        m = GIN_LOG_RE.search(line)
        if not m:
            continue
        ts, code_s, dur_s, ip_s, method, path = m.groups()
        # Keep inference/embedding endpoints + all 5xx/4xx errors; filter noisy 200 /api/ps polls.
        code = int(code_s)
        is_inference = any(k in path for k in ("/api/chat", "/api/generate", "/api/embed", "/api/embeddings", "/v1/"))
        if not is_inference and code < 400:
            continue
        client_ip = ip_s.strip()
        caller = KNOWN_REMOTE_HOSTS.get(client_ip, client_ip)
        events.append({
            "ts": ts,
            "_epoch": _parse_gin_epoch(ts),
            "engineId": engine_id,
            "method": method,
            "path": path,
            "callerApp": caller,
            "clientIp": client_ip,
            "statusCode": code,
            "latencyMs": parse_duration_ms(dur_s),
            "error": f"HTTP {code}" if code >= 400 else "",
        })
    return list(reversed(events[-limit:])), last_restart_epoch


def collect_snapshot(node_id: str, host_name: str, ttl_sec: int) -> dict[str, Any]:
    procs = parse_ps_table()
    res = sample_macos_resources() if platform.system() == "Darwin" else {
        "memoryTotalGb": 0.0, "memoryUsedGb": 0.0, "memoryFreePct": 0.0,
        "swapUsedGb": 0.0, "memoryPressure": "normal", "thermalState": "nominal", "cpuLoad1": 0.0,
    }

    # Discover listening TCP sockets for model runtimes.
    listen_txt = run_cmd(["lsof", "-nP", "-iTCP", "-sTCP:LISTEN"], timeout=4.0)
    listeners: list[tuple[int, str, str, int]] = []  # pid, proc_name, host, port
    for line in listen_txt.splitlines()[1:]:
        parts = line.split()
        if len(parts) < 9:
            continue
        pname = parts[0]
        try:
            pid = int(parts[1])
        except ValueError:
            continue
        addr = parts[8]
        if ":" not in addr:
            continue
        host_part, port_s = addr.rsplit(":", 1)
        if not port_s.isdigit():
            continue
        port = int(port_s)
        if host_part in ("*", "[::]", "0.0.0.0"):
            host_part = "127.0.0.1"
        listeners.append((pid, pname, host_part.strip("[]"), port))

    engines: list[dict[str, Any]] = []
    loaded_models: list[dict[str, Any]] = []
    active_callers: list[dict[str, Any]] = []
    recent_calls: list[dict[str, Any]] = []
    anomalies: list[dict[str, Any]] = []
    watched_ports: dict[int, str] = {}  # port -> engine_id
    seen_engine_ids: set[str] = set()

    # 1. Ollama instances (auto-discovered by process name + listening port)
    ollama_log_map = {
        11434: os.path.expanduser("~/Library/Logs/ollama-server.log"),
        11444: os.path.expanduser("~/Library/Logs/homelab-embed-ollama.log"),
    }
    for pid, pname, host, port in listeners:
        if "ollama" not in pname.lower():
            continue
        pinfo = procs.get(pid, {})
        pcmd_low = pinfo.get("cmd", "").lower()
        # Skip internal `ollama runner` worker subprocesses (they do not expose /api/ps or /api/tags).
        if " runner " in pcmd_low or pcmd_low.endswith(" runner") or "--model" in pcmd_low:
            continue
        eng_id = f"ollama-{port}"
        if eng_id in seen_engine_ids:
            continue
        seen_engine_ids.add(eng_id)
        watched_ports[port] = eng_id
        base = f"http://{host}:{port}"
        ps_data, ps_ms, ps_err = http_get_json(f"{base}/api/ps", timeout=6.0)
        tags_data, tags_ms, tags_err = http_get_json(f"{base}/api/tags", timeout=6.0)

        installed = [m.get("name", "") for m in (tags_data or {}).get("models", []) if m.get("name")]
        ps_models = (ps_data or {}).get("models", []) if isinstance(ps_data, dict) else []

        status = "online"
        err_msg = ""
        if ps_err:
            status = "degraded"
            err_msg = f"/api/ps: {ps_err}"
        elif tags_err:
            status = "degraded"
            err_msg = f"/api/tags: {tags_err}"

        label = "Ollama 嵌入专用" if port == 11444 else "Ollama 本地推理"
        engines.append({
            "id": eng_id,
            "kind": "ollama",
            "label": label,
            "endpoint": base,
            "port": port,
            "pid": pid,
            "status": status,
            "latencyMs": ps_ms or tags_ms,
            "rssMb": pinfo.get("rssMb", 0.0),
            "cpuPct": pinfo.get("cpu", 0.0),
            "loadedCount": len(ps_models),
            "installedCount": len(installed),
            "installedModels": installed[:20],
            "error": err_msg,
        })
        if status != "online":
            anomalies.append({
                "code": "engine_timeout",
                "severity": "warn",
                "engineId": eng_id,
                "title": f"{host_name} {label} ({port}) 响应异常",
                "summary": err_msg or "探测超时",
            })

        for m in ps_models:
            size_b = float(m.get("size", 0) or 0)
            vram_b = float(m.get("size_vram", 0) or 0)
            details = m.get("details") or {}
            gpu_pct = int(round((vram_b / size_b) * 100)) if size_b > 0 else 100
            proc_label = f"{gpu_pct}% GPU" if gpu_pct > 0 else "CPU"
            loaded_models.append({
                "engineId": eng_id,
                "engineKind": "ollama",
                "name": m.get("name", "unknown"),
                "family": details.get("family", ""),
                "parameterSize": details.get("parameter_size", ""),
                "quantization": details.get("quantization_level", ""),
                "vramGb": round(vram_b / (1024**3), 2),
                "ramGb": round(max(0.0, size_b - vram_b) / (1024**3), 2),
                "contextLen": int(m.get("context_length", 0) or 0),
                "processor": proc_label,
                "expiresAt": str(m.get("expires_at", "")),
            })

        # Parse Ollama GIN log for recent inference calls & fresh 5xx error streaks.
        log_candidates = [ollama_log_map.get(port, "")]
        if port == 11444:
            log_candidates.append(os.path.expanduser("~/Library/Logs/ollama-embed.log"))
        now_epoch = time.time()
        for lp in log_candidates:
            if lp and os.path.isfile(lp):
                evs, last_restart_epoch = tail_ollama_log(lp, eng_id, limit=12)
                # Count 5xx only within last 15 min AND after the latest Ollama server restart.
                err_5xx = [
                    e for e in evs[:6]
                    if e["statusCode"] >= 500
                    and (e.get("_epoch", 0.0) <= 0.0 or (now_epoch - e["_epoch"]) <= 900.0)
                    and (last_restart_epoch <= 0.0 or e.get("_epoch", 0.0) >= last_restart_epoch)
                ]
                for e in evs:
                    e.pop("_epoch", None)
                recent_calls.extend(evs)
                if len(err_5xx) >= 2:
                    anomalies.append({
                        "code": "call_errors",
                        "severity": "warn",
                        "engineId": eng_id,
                        "title": f"{host_name} {label} 近期连续返回 500",
                        "summary": f"近 15 分钟内出现 {len(err_5xx)} 次 HTTP 500（来源：{err_5xx[0].get('callerApp', '未知')}，耗时 {err_5xx[0].get('latencyMs', 0):.0f}ms）",
                    })
                break

    # 2. MLX / Blurt / LM Studio / llama-server / vLLM / SenseNova
    for pid, pinfo in procs.items():
        cmd = pinfo["cmd"]
        low = cmd.lower()
        # Blurt MLX ASR & Polish preloaded daemons
        if ".blurt/skill/scripts/transcribe.py" in low or ".blurt/skill/scripts/polish.py" in low:
            is_asr = "transcribe.py" in low
            eng_id = "blurt-mlx-asr" if is_asr else "blurt-mlx-polish"
            if eng_id in seen_engine_ids:
                continue
            seen_engine_ids.add(eng_id)
            # Find child python worker carrying the actual model RSS & listening port
            child_rss = pinfo["rssMb"]
            child_cpu = pinfo["cpu"]
            child_port = 0
            for cpid, cinfo in procs.items():
                if cinfo["ppid"] == pid:
                    child_rss += cinfo["rssMb"]
                    child_cpu += cinfo["cpu"]
                    for lpid, _, _, lport in listeners:
                        if lpid == cpid:
                            child_port = lport
            if child_port:
                watched_ports[child_port] = eng_id
            model_name = "mlx-qwen3-asr + mlx-whisper" if is_asr else "mlx-lm (Blurt Polish)"
            label = "Blurt MLX 语音听写" if is_asr else "Blurt MLX 文本润色"
            engines.append({
                "id": eng_id,
                "kind": "mlx",
                "label": label,
                "endpoint": f"http://127.0.0.1:{child_port}" if child_port else "",
                "port": child_port,
                "pid": pid,
                "status": "online",
                "rssMb": round(child_rss, 1),
                "cpuPct": round(child_cpu, 1),
                "loadedCount": 1,
                "installedCount": 1,
                "installedModels": [model_name],
            })
            loaded_models.append({
                "engineId": eng_id,
                "engineKind": "mlx",
                "name": model_name,
                "vramGb": round(child_rss / 1024.0, 2),
                "processor": "MLX (Apple Silicon)",
                "callerHint": "Blurt 语音输入",
            })
            active_callers.append({
                "appName": "Blurt 语音听写" if is_asr else "Blurt 文本润色",
                "pid": pid,
                "engineId": eng_id,
                "port": child_port,
                "modelName": model_name,
                "state": "active" if child_cpu >= 2.0 else "preload",
                "rssMb": round(child_rss, 1),
                "cpuPct": round(child_cpu, 1),
            })
        elif ("splash" in low and ("server.server" in low or "serve" in low or "homelab-splash" in low)) and "ollama" not in low:
            eng_port = 0
            for lpid, _, _, lport in listeners:
                if lpid == pid:
                    eng_port = lport
                    break
            if not eng_port:
                continue
            eng_id = f"splash-{eng_port}"
            if eng_id in seen_engine_ids:
                continue
            seen_engine_ids.add(eng_id)
            watched_ports[eng_port] = eng_id
            mdata, ms, merr = http_get_json(f"http://127.0.0.1:{eng_port}/v1/models", timeout=3.0)
            mnames = [
                x.get("id", "")
                for x in (mdata or {}).get("data", [])
                if isinstance(x, dict) and x.get("id") and not str(x.get("id", "")).startswith("local/")
            ]
            rss_gb = round(pinfo["rssMb"] / 1024.0, 2)
            engines.append({
                "id": eng_id,
                "kind": "splash",
                "label": "Splash DFlash2 主力",
                "endpoint": f"http://127.0.0.1:{eng_port}/v1",
                "port": eng_port,
                "pid": pid,
                "status": "degraded" if merr else "online",
                "latencyMs": ms,
                "rssMb": pinfo["rssMb"],
                "cpuPct": pinfo["cpu"],
                "loadedCount": 1 if mnames else 0,
                "installedCount": len(mnames),
                "installedModels": mnames[:10],
                "error": merr,
            })
            if mnames:
                primary_name = next((m for m in mnames if "qwen4" in m.lower()), mnames[0])
                loaded_models.append({
                    "engineId": eng_id,
                    "engineKind": "splash",
                    "name": primary_name,
                    "vramGb": rss_gb,
                    "processor": "Splash 1.9 (Metal + DFlash2 + ANE)",
                    "callerHint": "Blurt / Conductor / Orca 千问主力",
                })
                active_callers.append({
                    "appName": "Splash DFlash2 主力",
                    "pid": pid,
                    "engineId": eng_id,
                    "port": eng_port,
                    "modelName": primary_name,
                    "state": "active" if pinfo["cpu"] >= 2.0 else "preload",
                    "rssMb": pinfo["rssMb"],
                    "cpuPct": pinfo["cpu"],
                })
        elif ("omlx" in low and "serve" in low) and "ollama" not in low:
            eng_port = 0
            for lpid, _, _, lport in listeners:
                if lpid == pid:
                    eng_port = lport
                    break
            if not eng_port:
                continue
            eng_id = f"omlx-{eng_port}"
            if eng_id in seen_engine_ids:
                continue
            seen_engine_ids.add(eng_id)
            watched_ports[eng_port] = eng_id
            mdata, ms, merr = http_get_json(f"http://127.0.0.1:{eng_port}/v1/models", timeout=3.0)
            mnames = [x.get("id", "") for x in (mdata or {}).get("data", []) if isinstance(x, dict) and x.get("id")]
            rss_gb = round(pinfo["rssMb"] / 1024.0, 2)
            engines.append({
                "id": eng_id,
                "kind": "omlx",
                "label": "oMLX 主力推理",
                "endpoint": f"http://127.0.0.1:{eng_port}/v1",
                "port": eng_port,
                "pid": pid,
                "status": "degraded" if merr else "online",
                "latencyMs": ms,
                "rssMb": pinfo["rssMb"],
                "cpuPct": pinfo["cpu"],
                "loadedCount": 1 if rss_gb >= 1.0 and mnames else 0,
                "installedCount": len(mnames),
                "installedModels": mnames[:10],
                "error": merr,
            })
            if mnames:
                primary_name = next((m for m in mnames if "qwen4" in m.lower()), mnames[0])
                loaded_models.append({
                    "engineId": eng_id,
                    "engineKind": "omlx",
                    "name": primary_name,
                    "vramGb": rss_gb,
                    "processor": "oMLX (Apple Silicon · SSD KV)",
                    "callerHint": "Conductor / Orca 重推理主力",
                })
                active_callers.append({
                    "appName": "Conductor / Orca 主力",
                    "pid": pid,
                    "engineId": eng_id,
                    "port": eng_port,
                    "modelName": primary_name,
                    "state": "active" if pinfo["cpu"] >= 2.0 else "preload",
                    "rssMb": pinfo["rssMb"],
                    "cpuPct": pinfo["cpu"],
                })
        elif ("llama-omni-server" in low or "minicpm-o" in low) and "ollama" not in low:
            eng_port = 0
            for lpid, _, _, lport in listeners:
                if lpid == pid:
                    eng_port = lport
                    break
            if not eng_port:
                continue
            eng_id = f"llama-omni-{eng_port}"
            if eng_id in seen_engine_ids:
                continue
            seen_engine_ids.add(eng_id)
            watched_ports[eng_port] = eng_id
            hdata, ms, herr = http_get_json(f"http://127.0.0.1:{eng_port}/health", timeout=2.5)
            model_name = "MiniCPM-o-5_5"
            m_arg = re.search(r"-m\s+(\S+)", cmd)
            if m_arg:
                model_name = os.path.basename(m_arg.group(1)).replace(".gguf", "")
            rss_gb = round(pinfo["rssMb"] / 1024.0, 2)
            engines.append({
                "id": eng_id,
                "kind": "llamacpp",
                "label": "MiniCPM-o 多模态常驻",
                "endpoint": f"http://127.0.0.1:{eng_port}",
                "port": eng_port,
                "pid": pid,
                "status": "degraded" if herr else "online",
                "latencyMs": ms,
                "rssMb": pinfo["rssMb"],
                "cpuPct": pinfo["cpu"],
                "loadedCount": 1,
                "installedCount": 1,
                "installedModels": [model_name],
                "error": herr,
            })
            loaded_models.append({
                "engineId": eng_id,
                "engineKind": "llamacpp",
                "name": model_name,
                "vramGb": rss_gb,
                "processor": "Metal GPU (L0 随时开)",
                "callerHint": "Blurt 多模态 (随时开)",
            })
            active_callers.append({
                "appName": "Blurt 多模态 (MiniCPM-o)",
                "pid": pid,
                "engineId": eng_id,
                "port": eng_port,
                "modelName": model_name,
                "state": "active" if pinfo["cpu"] >= 2.0 else "preload",
                "rssMb": pinfo["rssMb"],
                "cpuPct": pinfo["cpu"],
            })
        elif "small-model-hub" in low and "server.py" in low:
            eng_port = 0
            for lpid, _, _, lport in listeners:
                if lpid == pid:
                    eng_port = lport
                    break
            if not eng_port:
                eng_port = 18090
            eng_id = f"dual-asr-{eng_port}"
            if eng_id in seen_engine_ids:
                continue
            seen_engine_ids.add(eng_id)
            watched_ports[eng_port] = eng_id
            hjson, ms, herr = http_get_json(f"http://127.0.0.1:{eng_port}/health", timeout=2.5)
            rss_gb = round(pinfo["rssMb"] / 1024.0, 2)
            model_names = [
                m.get("name", "") for m in (hjson.get("models") or []) if isinstance(m, dict) and m.get("name")
            ] if isinstance(hjson, dict) else []
            if not model_names:
                model_names = ["Qwen3-ASR-1.7B-4bit", "Fun-ASR-Nano-2512-int8"]
            ocr_info = hjson.get("ocr_decision") if isinstance(hjson, dict) else None
            ocr_avail = bool(isinstance(ocr_info, dict) and ocr_info.get("available"))
            ocr_loaded = bool(isinstance(ocr_info, dict) and ocr_info.get("loaded"))
            if ocr_avail:
                model_names.append("davanstrien/ocr-decision-0.8b (按需)")
            loaded_ok = bool(isinstance(hjson, dict) and hjson.get("loaded"))
            loaded_cnt = (len(model_names) - (1 if (ocr_avail and not ocr_loaded) else 0)) if loaded_ok else 0
            engines.append({
                "id": eng_id,
                "kind": "asr",
                "label": "小模型中枢 (双ASR + OCR决策)" if ocr_avail else "双中文 ASR 中枢 (Stage 1)",
                "endpoint": f"http://100.94.112.1:{eng_port}/v1/asr/dual",
                "port": eng_port,
                "pid": pid,
                "status": "degraded" if (herr or not loaded_ok) else "online",
                "latencyMs": ms,
                "rssMb": pinfo["rssMb"],
                "cpuPct": pinfo["cpu"],
                "loadedCount": loaded_cnt,
                "installedCount": len(model_names),
                "installedModels": model_names,
                "error": herr,
            })
            if loaded_ok:
                loaded_models.append({
                    "engineId": eng_id,
                    "engineKind": "asr",
                    "name": "Qwen3-ASR-1.7B + Fun-ASR-Nano-2512",
                    "vramGb": rss_gb,
                    "processor": "MLX Metal + ONNX CPU 并行",
                    "callerHint": "Blurt Stage 1 双中文 ASR",
                })
                if ocr_loaded:
                    loaded_models.append({
                        "engineId": eng_id,
                        "engineKind": "ocr",
                        "name": "ocr-decision-0.8b (按需热态)",
                        "vramGb": 1.8,
                        "processor": "M4 MPS (180s 闲置自动卸载)",
                        "callerHint": "OCR MCP 页级分流/质检",
                    })
                active_callers.append({
                    "appName": "Blurt Stage 1 双路听写",
                    "pid": pid,
                    "engineId": eng_id,
                    "port": eng_port,
                    "modelName": "Qwen3-ASR-1.7B + Fun-ASR-Nano-2512",
                    "state": "active" if pinfo["cpu"] >= 2.0 else "preload",
                    "rssMb": pinfo["rssMb"],
                    "cpuPct": pinfo["cpu"],
                })
        elif ("sensenova" in low and ("decision" in low or "serve" in low or "uvicorn" in low or "8095" in low)) and "ollama" not in low:
            eng_port = 0
            for lpid, _, _, lport in listeners:
                if lpid == pid:
                    eng_port = lport
                    break
            if not eng_port:
                continue
            eng_id = f"sensenova-{eng_port}"
            if eng_id in seen_engine_ids:
                continue
            seen_engine_ids.add(eng_id)
            watched_ports[eng_port] = eng_id
            _, ms, herr = http_get_json(f"http://127.0.0.1:{eng_port}/health", timeout=2.5)
            rss_gb = round(pinfo["rssMb"] / 1024.0, 2)
            engines.append({
                "id": eng_id,
                "kind": "decision",
                "label": "SenseNova 决策门禁",
                "endpoint": f"http://127.0.0.1:{eng_port}/v1/systemone",
                "port": eng_port,
                "pid": pid,
                "status": "degraded" if herr else "online",
                "latencyMs": ms,
                "rssMb": pinfo["rssMb"],
                "cpuPct": pinfo["cpu"],
                "loadedCount": 1,
                "installedCount": 1,
                "installedModels": ["SenseNova-Decision-4B"],
                "error": herr,
            })
            loaded_models.append({
                "engineId": eng_id,
                "engineKind": "decision",
                "name": "SenseNova-Decision-4B",
                "vramGb": rss_gb,
                "processor": "MPS (L0 120ms 门禁)",
                "callerHint": "Conductor Tier-1 决策",
            })
            active_callers.append({
                "appName": "Conductor 决策引擎",
                "pid": pid,
                "engineId": eng_id,
                "port": eng_port,
                "modelName": "SenseNova-Decision-4B",
                "state": "active" if pinfo["cpu"] >= 2.0 else "preload",
                "rssMb": pinfo["rssMb"],
                "cpuPct": pinfo["cpu"],
            })
        elif ("lmstudio" in low or "llama-server" in low or "mlx_lm.server" in low or "vllm" in low) and "ollama" not in low:
            eng_port = 0
            for lpid, _, _, lport in listeners:
                if lpid == pid:
                    eng_port = lport
                    break
            if not eng_port:
                continue
            kind = "lmstudio" if "lmstudio" in low else ("mlx" if "mlx" in low else ("vllm" if "vllm" in low else "llamacpp"))
            eng_id = f"{kind}-{eng_port}"
            if eng_id in seen_engine_ids:
                continue
            seen_engine_ids.add(eng_id)
            watched_ports[eng_port] = eng_id
            mdata, ms, merr = http_get_json(f"http://127.0.0.1:{eng_port}/v1/models", timeout=2.5)
            mnames = [x.get("id", "") for x in (mdata or {}).get("data", []) if isinstance(x, dict) and x.get("id")]
            engines.append({
                "id": eng_id,
                "kind": kind,
                "label": f"{kind.upper()} ({eng_port})",
                "endpoint": f"http://127.0.0.1:{eng_port}",
                "port": eng_port,
                "pid": pid,
                "status": "degraded" if merr else "online",
                "latencyMs": ms,
                "rssMb": pinfo["rssMb"],
                "cpuPct": pinfo["cpu"],
                "loadedCount": len(mnames),
                "installedCount": len(mnames),
                "installedModels": mnames[:10],
                "error": merr,
            })
            for mn in mnames[:4]:
                loaded_models.append({
                    "engineId": eng_id,
                    "engineKind": kind,
                    "name": mn,
                    "vramGb": round(pinfo["rssMb"] / 1024.0, 2),
                    "processor": kind.upper(),
                })

    # 2b. On-demand Local OCR Engines (ocr-decision-0.8b + MinerU MPS + PaddleOCR CPU under ~/.leo-farm)
    decision_dir = Path.home() / ".leo-farm/ocr-decision-0.8b"
    if (decision_dir / "config.json").is_file():
        active_dec = [
            p for p in procs.values()
            if ("ocr_decision.py" in p["cmd"].lower() and "homelab" not in p["cmd"].lower())
        ]
        d_rss = round(sum(p["rssMb"] for p in active_dec), 1)
        d_cpu = round(sum(p["cpu"] for p in active_dec), 1)
        engines.append({
            "id": "ocr-decision",
            "kind": "decision",
            "label": "OCR Decision 0.8B (分诊门禁)",
            "endpoint": "local://ocr-decision-0.8b",
            "status": "online",
            "rssMb": d_rss,
            "cpuPct": d_cpu,
            "loadedCount": 1 if active_dec else 0,
            "installedCount": 1,
            "installedModels": ["davanstrien/ocr-decision-0.8b (Qwen3.5-0.8B)"],
        })
        if active_dec:
            loaded_models.append({
                "engineId": "ocr-decision",
                "engineKind": "decision",
                "name": "ocr-decision-0.8b",
                "vramGb": round(max(d_rss / 1024.0, 0.1), 2),
                "processor": "Apple Silicon MPS (按需)",
                "callerHint": "OCR MCP 前置分诊/后置质检",
            })
            active_callers.append({
                "appName": "OCR MCP (Decision 0.8B)",
                "pid": active_dec[0]["pid"],
                "engineId": "ocr-decision",
                "modelName": "ocr-decision-0.8b",
                "state": "active",
                "rssMb": d_rss,
                "cpuPct": d_cpu,
            })

    mineru_bin = Path.home() / ".local/bin/mineru-ocr"
    paddle_dir = Path.home() / ".leo-farm/paddleocr"
    if mineru_bin.exists():
        active_mineru = [
            p for p in procs.values()
            if ("mineru" in p["cmd"].lower() and "homelab" not in p["cmd"].lower() and "server.py" not in p["cmd"].lower())
        ]
        m_rss = round(sum(p["rssMb"] for p in active_mineru), 1)
        m_cpu = round(sum(p["cpu"] for p in active_mineru), 1)
        engines.append({
            "id": "ocr-mineru",
            "kind": "ocr",
            "label": "OCR MinerU (MPS 按需)",
            "endpoint": "local://mineru-ocr",
            "status": "online",
            "rssMb": m_rss,
            "cpuPct": m_cpu,
            "loadedCount": 1 if active_mineru else 0,
            "installedCount": 1,
            "installedModels": ["MinerU-4.5.2 (MPS)"],
        })
        if active_mineru:
            loaded_models.append({
                "engineId": "ocr-mineru",
                "engineKind": "ocr",
                "name": "MinerU-4.5.2 (MPS)",
                "vramGb": round(max(m_rss / 1024.0, 0.1), 2),
                "processor": "Apple Silicon MPS",
                "callerHint": "OCR MCP 文档解析",
            })
            active_callers.append({
                "appName": "OCR MCP (MinerU)",
                "pid": active_mineru[0]["pid"],
                "engineId": "ocr-mineru",
                "modelName": "MinerU-4.5.2 (MPS)",
                "state": "active",
                "rssMb": m_rss,
                "cpuPct": m_cpu,
            })

    if paddle_dir.is_dir():
        active_paddle = [
            p for p in procs.values()
            if (("paddleocr-pdf" in p["cmd"].lower() or "paddle_image.py" in p["cmd"].lower()) and "homelab" not in p["cmd"].lower())
        ]
        p_rss = round(sum(p["rssMb"] for p in active_paddle), 1)
        p_cpu = round(sum(p["cpu"] for p in active_paddle), 1)
        engines.append({
            "id": "ocr-paddle",
            "kind": "ocr",
            "label": "OCR PaddleOCR (CPU 按需)",
            "endpoint": "local://paddleocr",
            "status": "online",
            "rssMb": p_rss,
            "cpuPct": p_cpu,
            "loadedCount": 1 if active_paddle else 0,
            "installedCount": 1,
            "installedModels": ["PaddleOCR (CPU)"],
        })
        if active_paddle:
            active_callers.append({
                "appName": "OCR MCP (PaddleOCR)",
                "pid": active_paddle[0]["pid"],
                "engineId": "ocr-paddle",
                "modelName": "PaddleOCR (CPU)",
                "state": "active",
                "rssMb": p_rss,
                "cpuPct": p_cpu,
            })

    # 3. Live App -> Model Caller Attribution via ESTABLISHED TCP connections on watched model ports
    if watched_ports:
        est_txt = run_cmd(["lsof", "-nP", "-iTCP", "-sTCP:ESTABLISHED"], timeout=4.0)
        seen_caller_keys: set[tuple[str, str]] = set()
        for line in est_txt.splitlines()[1:]:
            parts = line.split()
            if len(parts) < 9:
                continue
            pname = parts[0]
            try:
                pid = int(parts[1])
            except ValueError:
                continue
            conn = parts[8]
            if "->" not in conn:
                continue
            local_ep, remote_ep = conn.split("->", 1)
            if ":" not in local_ep or ":" not in remote_ep:
                continue
            l_host, l_port_s = local_ep.rsplit(":", 1)
            r_host, r_port_s = remote_ep.rsplit(":", 1)
            l_port = int(l_port_s) if l_port_s.isdigit() else 0
            r_port = int(r_port_s) if r_port_s.isdigit() else 0

            # Case A: Client process connected TO a watched local model port (remote port is model port)
            if r_port in watched_ports and "ollama" not in pname.lower():
                eng_id = watched_ports[r_port]
                pinfo = procs.get(pid, {})
                app = friendly_app_name(pinfo.get("cmd", pname))
                key = (app, eng_id)
                if key not in seen_caller_keys:
                    seen_caller_keys.add(key)
                    model_hint = next((m["name"] for m in loaded_models if m["engineId"] == eng_id), "")
                    active_callers.append({
                        "appName": app,
                        "pid": pid,
                        "processCmd": (pinfo.get("cmd", pname))[:120],
                        "engineId": eng_id,
                        "port": r_port,
                        "modelName": model_hint,
                        "state": "active",
                        "rssMb": pinfo.get("rssMb", 0.0),
                        "cpuPct": pinfo.get("cpu", 0.0),
                    })
            # Case B: Engine process accepting a remote Tailscale/LAN caller (local port is model port)
            elif l_port in watched_ports and r_host.strip("[]") not in ("127.0.0.1", "::1"):
                eng_id = watched_ports[l_port]
                rip = r_host.strip("[]")
                app = f"远端节点 · {KNOWN_REMOTE_HOSTS.get(rip, rip)}"
                key = (app, eng_id)
                if key not in seen_caller_keys:
                    seen_caller_keys.add(key)
                    model_hint = next((m["name"] for m in loaded_models if m["engineId"] == eng_id), "")
                    active_callers.append({
                        "appName": app,
                        "remoteHost": rip,
                        "engineId": eng_id,
                        "port": l_port,
                        "modelName": model_hint,
                        "state": "tunnel" if rip.startswith("100.") else "active",
                    })

    # Also detect active local embedding/inference workers (e.g. lance-corpus, SSH embed tunnels)
    for pid, pinfo in procs.items():
        cmd = pinfo["cmd"]
        low = cmd.lower()
        if "lance_corpus" in low and "worker" in low:
            key = ("lance-corpus 语料向量化", "local-embed")
            if not any(c["appName"] == key[0] for c in active_callers):
                active_callers.append({
                    "appName": "lance-corpus 语料向量化",
                    "pid": pid,
                    "engineId": "ollama-11434",
                    "modelName": "embedding-worker",
                    "state": "active" if pinfo["cpu"] > 0.5 else "idle",
                    "rssMb": pinfo["rssMb"],
                    "cpuPct": pinfo["cpu"],
                })

    # Add recent remote caller attribution from logs if no current TCP socket (short HTTP calls)
    for ev in recent_calls[:5]:
        cname = ev.get("callerApp", "")
        eng_id = ev.get("engineId", "")
        if cname and cname != "本机" and not any(c["appName"].endswith(cname) and c["engineId"] == eng_id for c in active_callers):
            active_callers.append({
                "appName": f"近期调用 · {cname}",
                "remoteHost": ev.get("clientIp", ""),
                "engineId": eng_id,
                "modelName": ev.get("path", ""),
                "state": "idle",
            })

    gpu_budget = collect_gpu_budget(node_id, loaded_models)
    cooling = collect_tempmonitor_cooling()
    auto_res = run_cooler_auto_tick(
        cpu_load=float(res.get("cpuLoad1", 0.0) or 0.0),
        active_heavy=int(gpu_budget.get("activeHeavy", 0) or 0),
    )
    if not cooling and auto_res and isinstance(auto_res.get("internalFan"), dict):
        cooling = {
            "source": "homelab-fanctl",
            "deviceName": "M5 本机双风扇 (SMC)",
            "connected": False,
            "sampledAt": int(time.time() * 1000),
        }
    if cooling:
        if auto_res:
            if isinstance(auto_res.get("internalFan"), dict):
                cooling["internalFan"] = auto_res.pop("internalFan")
            cooling["auto"] = auto_res
        if cooling.get("connected") and cooling.get("dewDeltaC", 0.0) >= 7.0:
            anomalies.append({
                "code": "cooling_condensation_risk",
                "severity": "warn",
                "engineId": "tempmonitor",
                "title": "水冷冷板温差偏大（防结露提醒）",
                "summary": f"室温 {cooling['envTempC']}°C，冷板低至 {min(cooling['leftPlateC'], cooling['rightPlateC'])}°C（温差 {cooling['dewDeltaC']}°C ≥ 7°C），建议调回保守变温避免结露",
            })
        elif not cooling.get("connected") and (
            cooling.get("cpuTempC", 0.0) >= 70.0
            or cooling.get("gpuTempC", 0.0) >= 70.0
            or gpu_budget.get("activeHeavy", 0) > 0
        ):
            anomalies.append({
                "code": "cooling_disconnected",
                "severity": "warn",
                "engineId": "tempmonitor",
                "title": "玄冰水冷底座已断开（负载/高温态）",
                "summary": f"BLE 未连接，当前 CPU {cooling['cpuTempC']}°C / GPU {cooling['gpuTempC']}°C，请检查 TempMonitor 连接",
            })
        if cooling.get("cpuHottestC", 0.0) >= 92.0 or cooling.get("gpuHottestC", 0.0) >= 90.0:
            anomalies.append({
                "code": "cooling_high_temp",
                "severity": "critical",
                "engineId": "tempmonitor",
                "title": "芯片核心温度偏高",
                "summary": f"CPU 最高 {cooling['cpuHottestC']}°C / GPU 最高 {cooling['gpuHottestC']}°C，水温 {cooling.get('waterTempC', 0)}°C",
            })

    top_procs: list[dict[str, Any]] = []
    for p in sorted(procs.values(), key=lambda x: float(x.get("rssMb") or 0.0), reverse=True)[:8]:
        rss_gb = round(float(p.get("rssMb") or 0.0) / 1024.0, 2)
        if rss_gb < 0.05:
            continue
        raw_cmd = str(p.get("cmd") or "")
        name = friendly_app_name(raw_cmd)
        if not name:
            exe = os.path.basename(raw_cmd.split()[0]) if raw_cmd.split() else f"pid-{p['pid']}"
            name = exe[:42]
        top_procs.append({
            "name": name,
            "pid": int(p["pid"]),
            "rssGb": rss_gb,
            "cpuPct": round(float(p.get("cpu") or 0.0), 1),
        })

    snap_out = {
        "nodeId": node_id,
        "hostName": host_name,
        "os": "macos" if platform.system() == "Darwin" else platform.system().lower(),
        "arch": platform.machine(),
        "collectedAt": int(time.time() * 1000),
        "ttlSec": ttl_sec,
        **res,
        "engines": engines,
        "loadedModels": loaded_models,
        "activeCallers": active_callers[:20],
        "recentCalls": recent_calls[:20],
        "anomalies": anomalies,
        "gpuBudget": gpu_budget,
        "topProcesses": top_procs[:6],
    }
    if cooling:
        snap_out["cooling"] = cooling
    return snap_out


def collect_tempmonitor_cooling() -> dict[str, Any] | None:
    """Read latest TempMonitor telemetry JSONL on macOS (M5 Max chip + HID-LongWang water cooler)."""
    if platform.system() != "Darwin":
        return None
    tdir = Path.home() / "Library/Application Support/TempMonitor/telemetry"
    if not tdir.is_dir():
        return None
    files = sorted(tdir.glob("telemetry-*.jsonl"), key=lambda p: p.stat().st_mtime, reverse=True)
    if not files:
        return None
    latest = files[0]
    try:
        size = latest.stat().st_size
        with latest.open("rb") as f:
            f.seek(max(0, size - 32 * 1024))
            chunk = f.read().decode("utf-8", errors="replace")
    except Exception:
        return None

    best: dict[str, Any] | None = None
    best_gpu: dict[str, Any] | None = None
    for line in reversed(chunk.splitlines()):
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            obj = json.loads(line)
        except Exception:
            continue
        if best is None and "cpu_temp_c" in obj and "radiator_connected" in obj:
            best = obj
        if best_gpu is None and "gpu_avg_temp_c" in obj:
            best_gpu = obj
        if best is not None and best_gpu is not None:
            break

    if not best:
        return None
    sampled_s = float(best.get("sampled_at_unix") or 0.0)
    if sampled_s <= 0 or (time.time() - sampled_s) > 180:
        return None

    env_c = round(float(best.get("env_temp_c") or 0.0), 1)
    left_c = round(float(best.get("left_temp_c") or 0.0), 1)
    right_c = round(float(best.get("right_temp_c") or 0.0), 1)
    min_plate = min(c for c in (left_c, right_c) if c > 0) if (left_c > 0 or right_c > 0) else 0.0
    dew_delta = round(env_c - min_plate, 1) if (env_c > 0 and min_plate > 0) else 0.0
    gpu_src = best if "gpu_avg_temp_c" in best else (best_gpu or {})

    mode_title = ""
    preset_key = ""
    preset_label = ""
    ev_path = Path.home() / "Library/Application Support/TempMonitor/support-logs/events.jsonl"
    if ev_path.is_file():
        try:
            esize = ev_path.stat().st_size
            with ev_path.open("rb") as ef:
                ef.seek(max(0, esize - 196 * 1024))
                echunk = ef.read().decode("utf-8", errors="replace")
            for eline in echunk.splitlines():
                eline = eline.strip()
                if not eline.startswith("{"):
                    continue
                try:
                    ev = json.loads(eline)
                except Exception:
                    continue
                et = ev.get("event", "")
                flds = ev.get("fields") or {}
                if et == "mode_title_changed" and isinstance(flds.get("mode_title"), str):
                    mode_title = flds["mode_title"]
                elif ev.get("category") == "core_action":
                    pstr = str(flds.get("preset") or "").strip()
                    if et == "advanced_preset_clicked":
                        preset_key, preset_label = ("conservative", "高级联控·保守变温") if pstr == "安全" else (("strong", "高级联控·强劲变温") if ("强" in pstr or "性能" in pstr) else ("custom", f"高级联控·{pstr}"))
                    elif et == "three_step_preset_clicked":
                        preset_key, preset_label = ("3stage-conservative", "三段联控·保守变温") if pstr == "安全" else (("3stage-strong", "三段联控·强劲变温") if ("强" in pstr or "性能" in pstr) else ("custom", f"三段联控·{pstr}"))
                    elif et == "manual_mode_preset_clicked":
                        preset_key, preset_label = ("const", "手动恒温·常温恒温") if pstr == "常温恒温" else (("weak", "手动恒温·弱冷恒温") if pstr == "弱冷恒温" else ("custom", f"手动恒温·{pstr}"))
        except Exception:
            pass
    if mode_title == "常温恒温":
        preset_key, preset_label = "const", "手动恒温·常温恒温"
    elif mode_title == "弱冷恒温":
        preset_key, preset_label = "weak", "手动恒温·弱冷恒温"

    return {
        "source": "TempMonitor",
        "deviceName": "玄冰水冷底座 (HID-LongWang)",
        "connected": bool(best.get("radiator_connected")),
        "modeTitle": mode_title,
        "preset": preset_key,
        "presetLabel": preset_label or mode_title,
        "cpuTempC": round(float(best.get("cpu_temp_c") or 0.0), 1),
        "cpuHottestC": round(float(best.get("cpu_hottest_temp_c") or gpu_src.get("cpu_hottest_temp_c") or best.get("cpu_temp_c") or 0.0), 1),
        "gpuTempC": round(float(gpu_src.get("gpu_avg_temp_c") or 0.0), 1),
        "gpuHottestC": round(float(gpu_src.get("gpu_hottest_temp_c") or gpu_src.get("gpu_avg_temp_c") or 0.0), 1),
        "envTempC": env_c,
        "waterTempC": round(float(best.get("water_temp_c") or 0.0), 1),
        "leftPlateC": left_c,
        "rightPlateC": right_c,
        "fanPct": int(round(float(best.get("fan_percent") or 0))),
        "pumpPct": int(round(float(best.get("pump_percent") or 0))),
        "powerPct": int(round(float(best.get("power_percent") or 0))),
        "dewDeltaC": dew_delta,
        "sampledAt": int(sampled_s * 1000),
    }


def run_cooler_auto_tick(cpu_load: float, active_heavy: int) -> dict[str, Any] | None:
    """Invoke ~/bin/homelab-cooler auto-tick to evaluate M5 load×temp auto-governor."""
    if platform.system() != "Darwin":
        return None
    cooler_bin = Path.home() / "bin/homelab-cooler"
    if not cooler_bin.is_file():
        return None
    try:
        proc = subprocess.run(
            [
                str(cooler_bin),
                "auto-tick",
                "--cpu-load",
                f"{cpu_load:.2f}",
                "--active-heavy",
                str(int(active_heavy)),
                "--json",
            ],
            capture_output=True,
            text=True,
            timeout=15,
        )
        raw = (proc.stdout or "").strip()
        if not raw:
            return None
        doc = json.loads(raw)
        if not isinstance(doc, dict) or not doc.get("ok"):
            return None
        return {
            "enabled": bool(doc.get("enabled")),
            "state": str(doc.get("state") or ""),
            "reason": str(doc.get("reason") or ""),
            "manualHoldRemainingSec": int(doc.get("manualHoldRemainingSec") or 0),
            "accessibilityRequired": bool(doc.get("accessibilityRequired")),
            "lastSwitchAt": int(doc.get("lastSwitchAt") or 0),
            "lastSwitchMode": str(doc.get("lastSwitchMode") or ""),
            "lastSwitchReason": str(doc.get("lastSwitchReason") or ""),
            "policy": doc.get("policy") if isinstance(doc.get("policy"), dict) else None,
            "internalFan": doc.get("internalFan") if isinstance(doc.get("internalFan"), dict) else None,
            "recentEvents": doc.get("recentEvents") if isinstance(doc.get("recentEvents"), list) else [],
        }
    except Exception:
        return None


def _pid_alive(pid: int) -> bool:
    if pid <= 1:
        return False
    try:
        os.kill(pid, 0)
        return True
    except ProcessLookupError:
        return False
    except PermissionError:
        return True
    except Exception:
        return False


def collect_gpu_budget(node_id: str, loaded_models: list[dict[str, Any]]) -> dict[str, Any]:
    """Read cross-process GPU lease pool (~/.conductor/run/gpu-leases) & computeBudget."""
    cfg_path = Path.home() / ".conductor/model-pipeline.json"
    cb: dict[str, Any] = {}
    if cfg_path.is_file():
        try:
            raw = json.loads(cfg_path.read_text(encoding="utf-8"))
            if isinstance(raw.get("computeBudget"), dict):
                cb = raw["computeBudget"]
        except Exception:
            cb = {}

    if not cb:
        # Lightweight default for non-Conductor nodes such as M4a (16GB)
        max_vram = 8.0 if node_id.lower() == "m4a" else 32.0
        active_vram = round(sum(float(m.get("vramGb") or 0.0) for m in loaded_models), 2)
        return {
            "maxTotalVramGb": max_vram,
            "maxConcurrentHeavyJobs": 1,
            "reservedVramGb": {},
            "reservedTotalGb": 0.0,
            "activeVramGb": active_vram,
            "availableVramGb": max(0.0, round(max_vram - active_vram, 2)),
            "activeHeavy": 0,
            "leases": [],
            "waiters": [],
        }

    lease_dir = Path(os.path.expanduser(str(cb.get("leaseDir") or "~/.conductor/run/gpu-leases")))
    max_vram = float(cb.get("maxTotalVramGb") or 48.0)
    max_heavy = int(cb.get("maxConcurrentHeavyJobs") or 1)
    reserved_raw = cb.get("reservedVramGb") if isinstance(cb.get("reservedVramGb"), dict) else {}
    reserved = {str(k): float(v) for k, v in reserved_raw.items() if isinstance(v, (int, float))}
    reserved_total = round(sum(reserved.values()), 1)

    now_ms = int(time.time() * 1000)
    leases: list[dict[str, Any]] = []
    waiters: list[dict[str, Any]] = []

    if lease_dir.is_dir():
        for p in sorted(lease_dir.glob("lease-*.json")):
            try:
                item = json.loads(p.read_text(encoding="utf-8"))
                if int(item.get("expiresAt") or 0) <= now_ms:
                    continue
                pid = int(item.get("pid") or 0)
                if item.get("checkPid") is not False and pid > 0 and not _pid_alive(pid):
                    continue
                leases.append({
                    "id": str(item.get("id") or p.stem),
                    "owner": str(item.get("owner") or "unknown"),
                    "workload": str(item.get("workload") or "interactive"),
                    "model": str(item.get("model") or ""),
                    "priority": int(item.get("priority") or 0),
                    "estimatedVramGb": float(item.get("estimatedVramGb") or 0.0),
                    "heavy": bool(item.get("heavy", True)),
                    "pid": pid,
                    "acquiredAt": int(item.get("acquiredAt") or 0),
                    "expiresAt": int(item.get("expiresAt") or 0),
                })
            except Exception:
                continue

        qdir = lease_dir / ".queue"
        if qdir.is_dir():
            for p in sorted(qdir.glob("wait-*.json")):
                try:
                    item = json.loads(p.read_text(encoding="utf-8"))
                    if int(item.get("expiresAt") or 0) <= now_ms:
                        continue
                    pid = int(item.get("pid") or 0)
                    if item.get("checkPid") is not False and pid > 0 and not _pid_alive(pid):
                        continue
                    waiters.append({
                        "id": str(item.get("id") or p.stem),
                        "owner": str(item.get("owner") or "unknown"),
                        "workload": str(item.get("workload") or "batch_distill"),
                        "priority": int(item.get("priority") or 0),
                        "pid": pid,
                        "requestedAt": int(item.get("requestedAt") or 0),
                    })
                except Exception:
                    continue

    active_vram = round(sum(l["estimatedVramGb"] for l in leases), 1)
    active_heavy = sum(1 for l in leases if l["heavy"])
    return {
        "maxTotalVramGb": max_vram,
        "maxConcurrentHeavyJobs": max_heavy,
        "reservedVramGb": reserved,
        "reservedTotalGb": reserved_total,
        "activeVramGb": active_vram,
        "availableVramGb": max(0.0, round(max_vram - active_vram, 1)),
        "activeHeavy": active_heavy,
        "leases": leases,
        "waiters": waiters,
    }


def load_auth_header(explicit_file: str = "") -> str:
    candidates = [
        explicit_file,
        os.environ.get("HOMELAB_AUTH_FILE", ""),
        os.path.expanduser("~/.config/homelab-os/mcp-auth.hdr"),
        os.path.expanduser("~/.config/homelab/mcp-auth.hdr"),
    ]
    for path in candidates:
        if path and os.path.isfile(path):
            raw = open(path, "r", encoding="utf-8", errors="ignore").read().strip()
            if raw.lower().startswith("authorization:"):
                return raw.split(":", 1)[1].strip()
            if raw:
                return raw if raw.startswith("Bearer ") else f"Bearer {raw}"
    tok = os.environ.get("HOMELAB_TOKEN", "").strip()
    if tok:
        return tok if tok.startswith("Bearer ") else f"Bearer {tok}"
    return ""


def push_snapshot(urls: list[str], auth_val: str, snap: dict[str, Any]) -> tuple[bool, str]:
    body = json.dumps(snap, ensure_ascii=False).encode("utf-8")
    ctx = ssl._create_unverified_context()
    last_err = ""
    for base in urls:
        url = base.rstrip("/") + "/api/v2/models/ingest"
        try:
            req = urllib.request.Request(
                url,
                data=body,
                method="POST",
                headers={
                    "Content-Type": "application/json",
                    "Authorization": auth_val,
                    "User-Agent": "homelab-models-probe/1.0",
                },
            )
            with urllib.request.urlopen(req, timeout=8, context=ctx if url.startswith("https://") else None) as r:
                resp_txt = r.read().decode("utf-8", errors="replace")
                return True, resp_txt
        except Exception as e:
            last_err = f"{url}: {e}"
    return False, last_err


def maybe_notify_macos(anomalies: list[dict[str, Any]], streaks: dict[str, int], last_notified: dict[str, float]) -> None:
    if platform.system() != "Darwin":
        return
    now = time.time()
    live_keys: set[str] = set()
    for a in anomalies:
        key = f"{a.get('code','')}:{a.get('engineId','')}"
        live_keys.add(key)
        streaks[key] = streaks.get(key, 0) + 1
        if streaks[key] >= 2 and (now - last_notified.get(key, 0.0)) >= 900:
            title = str(a.get("title", "本地模型异常")).replace('"', "'")
            msg = str(a.get("summary", "")).replace('"', "'")[:160]
            try:
                subprocess.run(
                    ["osascript", "-e", f'display notification "{msg}" with title "Homelab OS 模型告警" subtitle "{title}"'],
                    timeout=3, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL,
                )
            except Exception:
                pass
            ntfy_url = os.environ.get("HOMELAB_NTFY_URL", "http://100.115.123.29:8085/homelab-alerts").strip()
            if ntfy_url:
                try:
                    prio = "high" if a.get("severity") == "critical" else "default"
                    nreq = urllib.request.Request(
                        ntfy_url,
                        data=f"{title}: {msg}".encode("utf-8"),
                        method="POST",
                        headers={"Title": "Homelab M5 Alert", "Priority": prio, "Tags": "warning"},
                    )
                    urllib.request.urlopen(nreq, timeout=3).close()
                except Exception:
                    pass
            last_notified[key] = now
    for k in list(streaks.keys()):
        if k not in live_keys:
            streaks.pop(k, None)


def acquire_pid_lock(lock_path: str) -> None:
    p = Path(lock_path)
    if p.exists():
        try:
            old_pid = int(p.read_text().strip())
            os.kill(old_pid, 0)
            sys.stderr.write(f"[models-probe] already running (pid={old_pid})\n")
            sys.exit(0)
        except Exception:
            try:
                p.unlink()
            except Exception:
                pass
    p.write_text(str(os.getpid()))


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--node-id", default=os.environ.get("HOMELAB_NODE_ID", socket.gethostname().split(".")[0].lower()))
    ap.add_argument("--host-name", default=os.environ.get("HOMELAB_HOST_NAME", socket.gethostname()))
    ap.add_argument("--url", default=os.environ.get("HOMELAB_URL", "https://leo-rt-n100.tail47c47e.ts.net:8443"))
    ap.add_argument("--fallback-url", default=os.environ.get("HOMELAB_FALLBACK_URL", ""))
    ap.add_argument("--auth-file", default="")
    ap.add_argument("--interval", type=int, default=15)
    ap.add_argument("--ttl", type=int, default=90)
    ap.add_argument("--once", action="store_true")
    ap.add_argument("--notify", action="store_true")
    ap.add_argument("--dry-run", action="store_true")
    ap.add_argument("--lock-file", default="/tmp/homelab-models-probe.lock")
    args = ap.parse_args()

    urls = [u for u in (args.url, args.fallback_url) if u]
    auth_val = load_auth_header(args.auth_file)
    if not auth_val and not args.dry_run:
        sys.stderr.write("[models-probe] missing Homelab OS auth token\n")
        return 2

    if not args.once:
        acquire_pid_lock(args.lock_file)

    stop = False

    def handle_sig(_signum: int, _frame: Any) -> None:
        nonlocal stop
        stop = True

    signal.signal(signal.SIGTERM, handle_sig)
    signal.signal(signal.SIGINT, handle_sig)

    streaks: dict[str, int] = {}
    last_notified: dict[str, float] = {}

    while not stop:
        snap = collect_snapshot(args.node_id, args.host_name, args.ttl)
        if args.dry_run:
            print(json.dumps(snap, ensure_ascii=False, indent=2))
            return 0
        ok, resp = push_snapshot(urls, auth_val, snap)
        ts = datetime.now(timezone.utc).strftime("%H:%M:%S")
        if ok:
            print(
                f"[{ts}] pushed node={args.node_id} engines={len(snap['engines'])} loaded={len(snap['loadedModels'])} callers={len(snap['activeCallers'])} anomalies={len(snap['anomalies'])}",
                flush=True,
            )
        else:
            sys.stderr.write(f"[{ts}] push failed: {resp}\n")
            sys.stderr.flush()
        if args.notify:
            maybe_notify_macos(snap.get("anomalies", []), streaks, last_notified)
        if args.once:
            return 0 if ok else 1
        for _ in range(max(5, args.interval)):
            if stop:
                break
            time.sleep(1)

    try:
        if not args.once:
            Path(args.lock_file).unlink(missing_ok=True)
    except Exception:
        pass
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
