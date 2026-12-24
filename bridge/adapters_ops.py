"""Local Homelab thermal (fleet-thermal) and tri-layer ops (homelab-status / fleet-ego) adapters."""
from __future__ import annotations

import json
import os
import pathlib
import re
import subprocess
from typing import Any

BLOCKED_HOSTS = {"m2"}
SAFE_HOST_RE = re.compile(r"^[a-zA-Z0-9._-]{1,32}$")
ALLOWED_EGO_NODES = {"m5", "m4a", "n305", "nucbox"}
ALLOWED_THERMAL_MODES = {"server_balanced", "heavy_compute", "meeting_quiet"}
ALLOWED_BATTERY_MODES = {"hold_65", "pause_charge", "topup_100"}


def _check_host(host: str) -> str:
    h = (host or "").strip().lower()
    if h in BLOCKED_HOSTS:
        raise ValueError(f"host '{h}' is blocked by Homelab isolation policy")
    if h and not SAFE_HOST_RE.match(h):
        raise ValueError("invalid host identifier")
    return h


def _run_json_cmd(cmd: list[str], timeout: int = 20) -> Any:
    proc = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout)
    out = proc.stdout.strip()
    if proc.returncode != 0 and not out:
        err = proc.stderr.strip() or f"{cmd[0]} exited {proc.returncode}"
        raise RuntimeError(err[:400])
    try:
        return json.loads(out)
    except json.JSONDecodeError:
        return {"raw": out[:4000], "exitCode": proc.returncode}


def _find_tool(rel_candidates: list[pathlib.Path]) -> str:
    for p in rel_candidates:
        if p.is_file() and os.access(p, os.X_OK):
            return str(p)
    raise RuntimeError(f"tool not found in {[str(c) for c in rel_candidates]}")


def thermal_status(host: str = "") -> Any:
    bin_path = _find_tool([pathlib.Path.home() / ".local" / "bin" / "fleet-thermal"])
    h = _check_host(host)
    if not h or h == "all":
        return _run_json_cmd([bin_path, "fleet-status", "--json"], timeout=30)
    return _run_json_cmd([bin_path, "status", "--host", h, "--json"], timeout=20)


def thermal_diagnose(host: str = "") -> Any:
    bin_path = _find_tool([pathlib.Path.home() / ".local" / "bin" / "fleet-thermal"])
    h = _check_host(host)
    args = [bin_path, "diagnose", "--json"]
    if h:
        args.extend(["--host", h])
    return _run_json_cmd(args, timeout=25)


def thermal_set_policy(
    host: str,
    thermal: str = "",
    battery: str = "",
    limit: int | None = None,
    ttl: int | None = None,
    reason: str = "",
) -> Any:
    bin_path = _find_tool([pathlib.Path.home() / ".local" / "bin" / "fleet-thermal"])
    h = _check_host(host)
    if not h:
        raise ValueError("host is required")
    args = [bin_path, "policy", "set", "--host", h, "--json", "--source", "homelab-mcp"]
    if thermal:
        t = thermal.strip()
        if t not in ALLOWED_THERMAL_MODES:
            raise ValueError(f"thermal must be one of {sorted(ALLOWED_THERMAL_MODES)}")
        args.extend(["--thermal", t])
    if battery:
        b = battery.strip()
        if b not in ALLOWED_BATTERY_MODES:
            raise ValueError(f"battery must be one of {sorted(ALLOWED_BATTERY_MODES)}")
        args.extend(["--battery", b])
    if limit is not None:
        lim = int(limit)
        if lim < 50 or lim > 100:
            raise ValueError("limit must be between 50 and 100")
        args.extend(["--limit", str(lim)])
    if ttl is not None:
        tv = int(ttl)
        if tv < 5 or tv > 1440:
            raise ValueError("ttl must be between 5 and 1440 minutes")
        args.extend(["--ttl", str(tv)])
    if reason.strip():
        args.extend(["--reason", reason.strip()[:120]])
    return _run_json_cmd(args, timeout=15)


def ops_tri_layer_status(only: str = "") -> Any:
    bin_path = _find_tool([pathlib.Path.home() / "bin" / "homelab-status"])
    args = [bin_path, "--json"]
    if only.strip():
        hosts = [_check_host(x) for x in only.split(",") if x.strip()]
        if hosts:
            args.extend(["--only", ",".join(hosts)])
    return _run_json_cmd(args, timeout=25)


def ops_ego_route() -> dict[str, Any]:
    bin_path = _find_tool([pathlib.Path.home() / "bin" / "fleet-ego"])
    proc = subprocess.run([bin_path, "route"], capture_output=True, text=True, timeout=10)
    if proc.returncode != 0:
        raise RuntimeError((proc.stderr or proc.stdout).strip()[:300])
    return {"route": proc.stdout.strip()}


def ops_ego_check(node: str) -> dict[str, Any]:
    n = _check_host(node)
    if n not in ALLOWED_EGO_NODES:
        raise ValueError(f"node must be one of {sorted(ALLOWED_EGO_NODES)}")
    bin_path = _find_tool([pathlib.Path.home() / "bin" / "fleet-ego"])
    proc = subprocess.run([bin_path, "check", n], capture_output=True, text=True, timeout=20)
    return {
        "node": n,
        "ready": proc.returncode == 0,
        "output": (proc.stdout or proc.stderr).strip()[:1000],
    }
