"""fnOS CLI (~/bin/fnos-cli) read & allowlisted container adapter for Dual NAS."""
from __future__ import annotations

import json
import os
import pathlib
import re
import shutil
import subprocess
from typing import Any

SAFE_PROFILE_RE = re.compile(r"^[a-zA-Z0-9_-]{1,32}$")
SAFE_TOKEN_RE = re.compile(r"^[a-zA-Z0-9._:/-]{1,128}$")
ALLOWED_DOCKER_ACTIONS = {"start", "stop", "restart"}


def find_fnos_cli() -> str | None:
    for cand in (
        os.environ.get("HOMELAB_FNOS_CLI", "").strip(),
        str(pathlib.Path.home() / "bin" / "fnos-cli"),
        shutil.which("fnos-cli") or "",
    ):
        if cand and os.path.isfile(cand) and os.access(cand, os.X_OK):
            return cand
    return None


def configured_profiles() -> list[str]:
    raw = os.environ.get("HOMELAB_FNOS_PROFILES", "").strip()
    if raw:
        return [p.strip() for p in raw.split(",") if SAFE_PROFILE_RE.match(p.strip())]
    return ["ha500", "gen8"]


def validate_profile(profile: str) -> str:
    p = (profile or "").strip()
    if not p or not SAFE_PROFILE_RE.match(p):
        raise ValueError("profile must match ^[a-zA-Z0-9_-]{1,32}$")
    allowed = configured_profiles()
    if allowed and p not in allowed:
        raise ValueError(f"profile '{p}' not in configured allowlist {allowed}")
    return p


def run_fnos(profile: str, args: list[str], timeout: int = 15) -> Any:
    cli = find_fnos_cli()
    if not cli:
        raise RuntimeError("fnos-cli binary not found")
    p = validate_profile(profile)
    cmd = [cli, "--profile", p, "--allow-insecure-http", *args]
    proc = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout)
    out = proc.stdout.strip()
    err = proc.stderr.strip()
    if proc.returncode != 0:
        msg = err or out or f"fnos-cli exited {proc.returncode}"
        raise RuntimeError(msg[:400])
    if not out:
        return {"ok": True}
    try:
        return json.loads(out)
    except json.JSONDecodeError:
        return {"raw": out[:4000]}


def summarize_storage(raw: dict[str, Any]) -> dict[str, Any]:
    arrays = []
    for arr in raw.get("array") or []:
        fssize = float(arr.get("fssize") or 0)
        frsize = float(arr.get("frsize") or 0)
        used = max(0.0, fssize - frsize)
        pct = round(used * 100.0 / fssize, 1) if fssize > 0 else 0.0
        mds = [
            {
                "name": m.get("name"),
                "level": m.get("level"),
                "state": m.get("arrayState"),
                "raidDisks": m.get("raidDisks"),
                "syncAction": m.get("syncAction"),
            }
            for m in (arr.get("md") or [])
        ]
        arrays.append(
            {
                "name": arr.get("name"),
                "comment": arr.get("comment") or "",
                "level": arr.get("level") or "",
                "mountpoint": arr.get("mountpoint") or "",
                "usedGb": round(used / (1024**3), 1),
                "totalGb": round(fssize / (1024**3), 1),
                "usedPct": pct,
                "md": mds,
            }
        )
    disks = []
    for blk in raw.get("block") or []:
        size_b = float(blk.get("size") or blk.get("partSize") or blk.get("fssizeSys") or 0)
        disks.append(
            {
                "name": blk.get("name"),
                "model": blk.get("modelName") or blk.get("model") or "",
                "group": blk.get("diskGroup") or "",
                "firmware": blk.get("firmwareVersion") or "",
                "sizeGb": round(size_b / (1024**3), 1) if size_b > 0 else None,
                "tempC": blk.get("temperature") or blk.get("temp"),
                "health": blk.get("health") or blk.get("smartStatus") or "",
            }
        )
    return {"arrays": arrays, "disks": disks}


def fnos_status(profile: str) -> dict[str, Any]:
    data = run_fnos(profile, ["+status"], timeout=18)
    plan = data.get("plan") if isinstance(data, dict) else {}
    cpu = (plan.get("cpu") or {}).get("cpu") or {}
    mem = (plan.get("memory") or {}).get("mem") or {}
    swap = (plan.get("memory") or {}).get("swap") or {}
    storage = summarize_storage(plan.get("storage") or {})
    mem_total = float(mem.get("total") or 0)
    mem_used = float(mem.get("used") or 0)
    swap_total = float(swap.get("total") or 0)
    swap_used = float(swap.get("used") or 0)
    temps = cpu.get("temp") or []
    return {
        "profile": profile,
        "online": True,
        "cpuModel": cpu.get("name") or "",
        "cores": cpu.get("core"),
        "threads": cpu.get("thread"),
        "cpuBusyPct": (cpu.get("busy") or {}).get("all"),
        "load1": round(float((cpu.get("loadavg") or {}).get("avg1min") or 0), 2),
        "tempC": temps[0] if temps else None,
        "memUsedGb": round(mem_used / (1024**3), 1) if mem_total else None,
        "memTotalGb": round(mem_total / (1024**3), 1) if mem_total else None,
        "swapUsedGb": round(swap_used / (1024**3), 1) if swap_total else None,
        "swapTotalGb": round(swap_total / (1024**3), 1) if swap_total else None,
        "arrays": storage["arrays"],
        "disks": storage["disks"],
    }


def fnos_storage(profile: str, disk: str = "", include_smart: bool = False) -> dict[str, Any]:
    if disk:
        d = disk.strip()
        if not SAFE_PROFILE_RE.match(d):
            raise ValueError("disk must match ^[a-zA-Z0-9_-]{1,32}$")
        sub = ["storage", "smart" if include_smart else "health", d]
        return {"profile": profile, "disk": d, "data": run_fnos(profile, sub, timeout=18)}
    raw = run_fnos(profile, ["storage", "overview"], timeout=18)
    summary = summarize_storage(raw if isinstance(raw, dict) else {})
    return {"profile": profile, **summary}


def fnos_docker_ls(profile: str) -> dict[str, Any]:
    try:
        raw = run_fnos(profile, ["docker", "container", "ls"], timeout=15)
    except RuntimeError as exc:
        msg = str(exc)
        if "266240" in msg or "dockermgr" in msg.lower():
            return {"profile": profile, "available": False, "reason": "fnOS Docker manager not enabled", "containers": []}
        raise
    items = raw if isinstance(raw, list) else (raw.get("list") or raw.get("containers") or [])
    containers = []
    for c in items:
        names = c.get("Names") or []
        name = (names[0] if names else c.get("Name") or c.get("Id") or "").lstrip("/")
        ports = []
        for pt in c.get("Ports") or []:
            if pt.get("PublicPort"):
                ports.append(f"{pt.get('PublicPort')}->{pt.get('PrivatePort')}/{pt.get('Type', 'tcp')}")
        containers.append(
            {
                "id": str(c.get("Id") or "")[:12],
                "name": name,
                "image": c.get("Image") or "",
                "state": c.get("State") or "",
                "status": c.get("Status") or "",
                "project": c.get("Project") or "",
                "ports": ports,
            }
        )
    running = sum(1 for c in containers if c["state"] == "running")
    return {"profile": profile, "available": True, "total": len(containers), "running": running, "containers": containers}


def fnos_docker_action(profile: str, container: str, action: str) -> dict[str, Any]:
    act = (action or "").strip().lower()
    if act not in ALLOWED_DOCKER_ACTIONS:
        raise ValueError(f"action must be one of {sorted(ALLOWED_DOCKER_ACTIONS)}")
    cid = (container or "").strip()
    if not cid or not SAFE_TOKEN_RE.match(cid):
        raise ValueError("invalid container id or name")
    res = run_fnos(profile, ["docker", "container", act, cid], timeout=25)
    return {"ok": True, "profile": profile, "container": cid, "action": act, "result": res}


def fnos_apps(profile: str) -> dict[str, Any]:
    raw = run_fnos(profile, ["app", "list"], timeout=18)
    items = raw.get("list") if isinstance(raw, dict) else (raw if isinstance(raw, list) else [])
    apps = []
    for a in items or []:
        apps.append(
            {
                "appName": a.get("appName") or a.get("name") or "",
                "displayName": a.get("displayName") or a.get("title") or a.get("appName") or "",
                "version": a.get("version") or (a.get("lastUpgradeInfo") or {}).get("version") or "",
                "status": a.get("status") or a.get("state") or "",
                "docker": bool(a.get("docker")),
                "upgradeAvailable": bool((a.get("control") or {}).get("upgrade")),
            }
        )
    return {"profile": profile, "total": len(apps), "apps": apps[:60]}


def fnos_files(profile: str, path: str = "/", query: str = "") -> dict[str, Any]:
    if query.strip():
        q = query.strip()
        if len(q) > 100:
            raise ValueError("query too long")
        return {"profile": profile, "query": q, "data": run_fnos(profile, ["+search", q], timeout=18)}
    p = (path or "/").strip()
    if not p.startswith("/") or ".." in p:
        raise ValueError("path must be an absolute path without '..'")
    return {"profile": profile, "path": p, "data": run_fnos(profile, ["+ls", p], timeout=15)}


def fnos_downloads(profile: str) -> dict[str, Any]:
    try:
        tasks = run_fnos(profile, ["download", "ls"], timeout=15)
        stat = run_fnos(profile, ["download", "stat"], timeout=15)
        return {"profile": profile, "available": True, "stat": stat, "tasks": tasks}
    except RuntimeError as exc:
        return {"profile": profile, "available": False, "reason": str(exc)}
