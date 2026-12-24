"""Spoke telemetry collector & pusher for HomelabOS v2 (fnOS + K3s + Thermal + Ops -> N100)."""
from __future__ import annotations

import argparse
from concurrent.futures import ThreadPoolExecutor
import fcntl
import json
import os
import pathlib
import socket
import subprocess
import sys
import time
from typing import Any

from bridge import adapters_fnos, adapters_k3s, adapters_ops, remote_mcp

LOCK_PATH = pathlib.Path.home() / ".config" / "homelab-os" / "spoke-sync.lock"


def collect_nas_profile(profile: str) -> dict[str, Any]:
    out: dict[str, Any] = {"profile": profile, "name": profile.upper(), "online": False, "dockerAvailable": False}
    try:
        st = adapters_fnos.fnos_status(profile)
        out.update(st)
        out["online"] = True
    except Exception as exc:
        out["error"] = str(exc)[:200]
        return out

    try:
        dk = adapters_fnos.fnos_docker_ls(profile)
        out["dockerAvailable"] = bool(dk.get("available"))
        if dk.get("available"):
            out["dockerRunning"] = int(dk.get("running") or 0)
            out["dockerTotal"] = int(dk.get("total") or 0)
            out["containers"] = dk.get("containers") or []
    except Exception:
        out["dockerAvailable"] = False

    try:
        apps = adapters_fnos.fnos_apps(profile)
        items = apps.get("apps") or []
        out["appsTotal"] = int(apps.get("total") or len(items))
        out["appsUpgradeable"] = sum(1 for a in items if a.get("upgradeAvailable"))
    except Exception:
        pass
    return out


def collect_nas() -> list[dict[str, Any]]:
    profiles = adapters_fnos.configured_profiles()
    if not profiles:
        return []
    with ThreadPoolExecutor(max_workers=min(4, len(profiles))) as ex:
        return list(ex.map(collect_nas_profile, profiles))


def collect_k3s() -> dict[str, Any]:
    try:
        return adapters_k3s.k3s_overview()
    except Exception as exc:
        return {"online": False, "error": str(exc)[:200]}


def _extract_thermal_host(item: dict[str, Any]) -> dict[str, Any] | None:
    if not isinstance(item, dict):
        return None
    tel = item.get("telemetry") if isinstance(item.get("telemetry"), dict) else item
    host = str(tel.get("host_id") or tel.get("host") or item.get("host") or "").strip().lower()
    if not host or host in adapters_ops.BLOCKED_HOSTS:
        return None
    temps = tel.get("temperatures") if isinstance(tel.get("temperatures"), dict) else {}
    fans = tel.get("fans") if isinstance(tel.get("fans"), list) else []
    fan_rpm = None
    for f in fans:
        if isinstance(f, dict) and isinstance(f.get("rpm"), (int, float)) and f["rpm"] > 0:
            fan_rpm = int(f["rpm"])
            break
    bat = tel.get("battery") if isinstance(tel.get("battery"), dict) else {}
    bat_pct = bat.get("percent") or bat.get("level") or bat.get("charge_pct")
    pol = item.get("policy") if isinstance(item.get("policy"), dict) else {}
    guard = item.get("guard") if isinstance(item.get("guard"), dict) else {}
    policy_str = pol.get("thermal_mode") or pol.get("thermal") or ""
    if pol.get("battery_mode") or pol.get("battery"):
        policy_str = f"{policy_str} / {pol.get('battery_mode') or pol.get('battery')}".strip(" /")
    guard_str = "triggered" if guard.get("triggered") else (str(guard.get("status") or "clear"))
    return {
        "host": host,
        "driver": str(tel.get("driver") or ""),
        "quality": str(tel.get("sensor_quality") or ""),
        "cpuMaxC": temps.get("cpu_max"),
        "gpuMaxC": temps.get("gpu_max"),
        "storageMaxC": temps.get("storage_max"),
        "fanRpm": fan_rpm,
        "batteryPct": int(bat_pct) if isinstance(bat_pct, (int, float)) else None,
        "policy": policy_str,
        "hardGuard": guard_str,
    }


def collect_thermal() -> list[dict[str, Any]]:
    try:
        raw = adapters_ops.thermal_status("all")
    except Exception:
        try:
            raw = adapters_ops.thermal_status("m5")
        except Exception:
            return []
    items: list[Any] = []
    if isinstance(raw, list):
        items = raw
    elif isinstance(raw, dict):
        if isinstance(raw.get("hosts"), list):
            items = raw["hosts"]
        elif isinstance(raw.get("results"), list):
            items = raw["results"]
        elif "telemetry" in raw:
            items = [raw]
    out = []
    for it in items:
        parsed = _extract_thermal_host(it)
        if parsed:
            out.append(parsed)
    return out


def collect_ops() -> list[dict[str, Any]]:
    try:
        raw = adapters_ops.ops_tri_layer_status()
    except Exception:
        return []
    hosts = raw.get("hosts") if isinstance(raw, dict) else []
    out = []
    for h in hosts or []:
        if not isinstance(h, dict):
            continue
        name = str(h.get("name") or "").strip().lower()
        if not name or name in adapters_ops.BLOCKED_HOSTS:
            continue
        ssh_s = str(h.get("ssh") or "")
        cd_s = str(h.get("crossdesk") or "")
        ego_s = str(h.get("ego") or "")
        ssh_ok = ssh_s == "local" or ssh_s.startswith("OK")
        cd_ok = cd_s.startswith("UP")
        ego_ok = None if ego_s in ("", "-", "n/a", "N/A") else ("RUN" in ego_s or "OK" in ego_s or "CLI" in ego_s)
        locked = True if "LOCK" in ego_s.upper() else (False if ego_ok is not None else None)
        out.append(
            {
                "host": name,
                "sshOk": ssh_ok,
                "crossdeskOk": cd_ok,
                "egoOk": ego_ok,
                "locked": locked,
                "detail": " · ".join(p for p in (ssh_s, cd_s, ego_s) if p and p != "-"),
            }
        )
    return out


def build_snapshot(stale_after_sec: int = 180) -> dict[str, Any]:
    with ThreadPoolExecutor(max_workers=4) as ex:
        f_nas = ex.submit(collect_nas)
        f_k3s = ex.submit(collect_k3s)
        f_th = ex.submit(collect_thermal)
        f_ops = ex.submit(collect_ops)
        nas = f_nas.result()
        k3s = f_k3s.result()
        thermal = f_th.result()
        ops = f_ops.result()
    source = os.environ.get("HOMELAB_SPOKE_SOURCE", "").strip() or socket.gethostname().split(".")[0]
    return {
        "source": source,
        "updatedAt": int(time.time() * 1000),
        "staleAfterSec": stale_after_sec,
        "nas": nas,
        "k3s": k3s,
        "thermal": thermal,
        "ops": ops,
    }


def derive_ingest_url() -> str:
    explicit = remote_mcp.read_env_value("HOMELAB_SPOKE_URL")
    if explicit:
        return explicit
    mcp_url = remote_mcp.load_remote_url()
    if not mcp_url:
        raise RuntimeError("HOMELAB_MCP_URL not configured in ~/.config/homelab-os/mcp.env")
    if mcp_url.endswith("/mcp"):
        return mcp_url[:-4] + "/api/v1/spokes/ingest"
    return mcp_url.rstrip("/") + "/api/v1/spokes/ingest"


def push_snapshot(snap: dict[str, Any], timeout: int = 15) -> dict[str, Any]:
    url = derive_ingest_url()
    if not remote_mcp.ensure_header_file():
        raise RuntimeError("HOMELAB_API_TOKEN missing; run ~/bin/homelab-mcp-connect")
    raw = json.dumps(snap, ensure_ascii=False).encode("utf-8")
    cmd = [
        "/usr/bin/curl",
        "-sS",
        "--max-time",
        str(timeout),
        "-X",
        "POST",
        "-w",
        "\n%{http_code}",
        "-H",
        "Content-Type: application/json",
        "-H",
        f"@{remote_mcp.HDR_PATH}",
        "--data-binary",
        "@-",
        url,
    ]
    proc = subprocess.run(cmd, input=raw, capture_output=True)
    if proc.returncode != 0:
        raise RuntimeError(proc.stderr.decode("utf-8", errors="replace").strip() or f"curl exit {proc.returncode}")
    parts = proc.stdout.rsplit(b"\n", 1)
    body = parts[0].decode("utf-8", errors="replace") if len(parts) == 2 else proc.stdout.decode("utf-8", errors="replace")
    code = int(parts[1].decode().strip()) if len(parts) == 2 and parts[1].strip().isdigit() else 200
    if code >= 400:
        raise RuntimeError(f"ingest HTTP {code}: {body[:240]}")
    return json.loads(body)


def main() -> None:
    parser = argparse.ArgumentParser(description="Push HomelabOS v2 spoke telemetry to N100")
    parser.add_argument("--once", action="store_true", help="Collect and push once then exit")
    parser.add_argument("--dry-run", action="store_true", help="Collect and print JSON without pushing")
    parser.add_argument("--interval", type=int, default=60, help="Loop interval seconds (default 60)")
    args = parser.parse_args()

    if args.dry_run:
        snap = build_snapshot(stale_after_sec=max(180, args.interval * 3))
        print(json.dumps(snap, ensure_ascii=False, indent=2))
        return

    if args.once:
        snap = build_snapshot(stale_after_sec=max(180, args.interval * 3))
        res = push_snapshot(snap)
        print(json.dumps(res, ensure_ascii=False))
        return

    LOCK_PATH.parent.mkdir(parents=True, exist_ok=True)
    lock_fh = open(LOCK_PATH, "w")
    try:
        fcntl.flock(lock_fh.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        sys.stderr.write("homelab-spoke-sync: another instance is already running\n")
        sys.exit(0)

    interval = max(30, args.interval)
    while True:
        try:
            snap = build_snapshot(stale_after_sec=max(180, interval * 3))
            res = push_snapshot(snap)
            sys.stderr.write(f"[spoke-sync] pushed ok: {json.dumps(res, ensure_ascii=False)}\n")
        except Exception as exc:
            sys.stderr.write(f"[spoke-sync] push error: {exc}\n")
        sys.stderr.flush()
        time.sleep(interval)


if __name__ == "__main__":
    main()
