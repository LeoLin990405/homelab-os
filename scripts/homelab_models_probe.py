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

# Known Tailscale / LAN host display map for remote caller attribution.
KNOWN_REMOTE_HOSTS = {
    "100.114.210.4": "全闪 NAS (flash)",
    "100.94.112.1": "Mac mini M4a",
    "100.97.22.64": "MacBook Pro M5",
    "100.75.214.124": "MacBook M2",
    "100.119.49.58": "飞牛 NAS HA500",
    "100.79.229.114": "飞牛 NAS Gen8",
    "100.115.199.85": "Win11 主机 N305",
    "100.107.125.110": "NucBox",
    "100.126.63.72": "主路由 N100",
    "192.168.101.188": "全闪 NAS (flash)",
    "192.168.101.1": "主路由 N100",
    "127.0.0.1": "本机",
    "::1": "本机",
}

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
    if "sensenova" in low:
        return "Conductor 决策引擎"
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

    return {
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
                last_notified[key] = now
            except Exception:
                pass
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
    ap.add_argument("--fallback-url", default=os.environ.get("HOMELAB_FALLBACK_URL", "https://192.168.101.1:4443"))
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
