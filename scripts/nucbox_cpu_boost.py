#!/usr/bin/env python3
"""
Thermal-guarded, refcounted, TTL-bounded on-demand CPU turbo controller for Omarchy NucBox (Intel N100).
- Idle / 0 active leases: power-saver + no_turbo=1 (800 MHz base, ~6W quiet)
- Active leases & cool: performance/balanced + no_turbo=0 + max_perf_pct up to 95 (unlocks 3.4 GHz, 4.25x clock!)
- Thermal ceiling guard: pkgTemp >= 82.0C or NVMe hotspot >= 72.0C -> forced ECO throttle (no_turbo=1)
"""
from __future__ import annotations

import argparse
import fcntl
import json
import math
import subprocess
import sys
import time
from pathlib import Path

STATE_DIR = Path("/run/nucbox-cpu-boost")
LOCK_FILE = STATE_DIR / "state.lock"
LEASES_FILE = STATE_DIR / "leases.json"
PSTATE = Path("/sys/devices/system/cpu/intel_pstate")

IDLE_PCT = 65
BOOST_DEFAULT_PCT = 95
PKG_ABORT_C = 82.0
NVME_ABORT_C = 72.0


def evaluate_nucbox_boost(
    active_leases: int,
    requested_pct: int,
    pkg_temp_c: float | None,
    nvme_temp_c: float | None,
    pkg_abort_c: float = PKG_ABORT_C,
    nvme_abort_c: float = NVME_ABORT_C,
) -> tuple[str, str, int, int, bool]:
    """Return (mode, power_profile, no_turbo, max_perf_pct, thermal_throttled)."""
    if pkg_temp_c is not None and (not math.isfinite(pkg_temp_c) or pkg_temp_c >= pkg_abort_c):
        return ("eco_throttle", "power-saver", 1, IDLE_PCT, True)
    if nvme_temp_c is not None and (not math.isfinite(nvme_temp_c) or nvme_temp_c >= nvme_abort_c):
        return ("eco_throttle", "power-saver", 1, IDLE_PCT, True)
    if active_leases <= 0:
        return ("idle", "power-saver", 1, IDLE_PCT, False)
    pct = max(70, min(95, int(requested_pct)))
    profile = "performance" if pct >= 90 else "balanced"
    return ("boost", profile, 0, pct, False)


def _write_sys(path: Path, val: str) -> tuple[bool, str | None]:
    if not path.exists():
        return (False, f"missing:{path.name}")
    try:
        path.write_text(val + "\n")
    except Exception as exc:
        return (False, f"write_failed:{path.name}:{exc}")
    try:
        actual = path.read_text().strip()
        if actual != str(val):
            return (False, f"readback_mismatch:{path.name}:want={val},got={actual}")
    except Exception as exc:
        return (False, f"readback_failed:{path.name}:{exc}")
    return (True, None)


def _read_sys(path: Path, default: str = "?") -> str:
    try:
        return path.read_text().strip()
    except Exception:
        return default


def _set_profile(name: str) -> tuple[bool, str | None]:
    try:
        res = subprocess.run(
            ["powerprofilesctl", "set", name],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.PIPE,
            text=True,
            check=False,
        )
        if res.returncode != 0:
            return (False, f"powerprofilesctl_exit={res.returncode}:{(res.stderr or '').strip()[:120]}")
        return (True, None)
    except FileNotFoundError:
        return (True, None)
    except Exception as exc:
        return (False, f"powerprofilesctl_err:{exc}")


def pkg_temp_c() -> float | None:
    for z in Path("/sys/class/thermal").glob("thermal_zone*"):
        try:
            if (z / "type").read_text().strip() == "x86_pkg_temp":
                return round(int((z / "temp").read_text().strip()) / 1000.0, 1)
        except Exception:
            pass
    return None


def max_nvme_temp_c() -> float | None:
    hi: float | None = None
    for hw in Path("/sys/class/hwmon").glob("hwmon*"):
        try:
            if (hw / "name").read_text().strip().lower() != "nvme":
                continue
            for tf in hw.glob("temp*_input"):
                v = round(int(tf.read_text().strip()) / 1000.0, 1)
                if 0.0 < v < 120.0 and (hi is None or v > hi):
                    hi = v
        except Exception:
            pass
    return hi


def avg_freq_mhz() -> int:
    vals = []
    for p in Path("/sys/devices/system/cpu").glob("cpu[0-9]*/cpufreq/scaling_cur_freq"):
        try:
            vals.append(int(p.read_text().strip()))
        except Exception:
            pass
    return round(sum(vals) / len(vals) / 1000) if vals else 0


def _load_leases() -> dict:
    if not LEASES_FILE.is_file():
        return {}
    try:
        data = json.loads(LEASES_FILE.read_text())
        return data if isinstance(data, dict) else {}
    except Exception:
        return {}


def _save_leases(leases: dict) -> None:
    tmp = LEASES_FILE.with_suffix(".tmp")
    tmp.write_text(json.dumps(leases, indent=2))
    tmp.replace(LEASES_FILE)


def _apply(leases: dict) -> dict:
    now = time.time()
    active = {k: v for k, v in leases.items() if float(v.get("expiresAt", 0)) > now}
    _save_leases(active)
    req_pct = max((int(v.get("pct", BOOST_DEFAULT_PCT)) for v in active.values()), default=BOOST_DEFAULT_PCT)
    pt, nt = pkg_temp_c(), max_nvme_temp_c()
    mode, profile, no_turbo, pct, throttled = evaluate_nucbox_boost(len(active), req_pct, pt, nt)
    errors: list[str] = []
    ok_prof, err_prof = _set_profile(profile)
    if not ok_prof and err_prof:
        errors.append(err_prof)
    ok_nt, err_nt = _write_sys(PSTATE / "no_turbo", str(no_turbo))
    if not ok_nt and err_nt:
        errors.append(err_nt)
    ok_pct, err_pct = _write_sys(PSTATE / "max_perf_pct", str(pct))
    if not ok_pct and err_pct:
        errors.append(err_pct)

    actual_nt = _read_sys(PSTATE / "no_turbo", "?")
    actual_pct = _read_sys(PSTATE / "max_perf_pct", "?")
    # Strict verification: thermal throttle / idle ECO MUST verify actual no_turbo == "1"
    sysfs_ok = ok_nt and ok_pct and actual_nt == str(no_turbo) and actual_pct == str(pct)
    all_ok = ok_prof and sysfs_ok
    return {
        "ok": all_ok,
        "degraded": not all_ok,
        "mode": mode if all_ok else f"degraded:{mode}",
        "profile": profile,
        "expected_no_turbo": str(no_turbo),
        "no_turbo": actual_nt,
        "expected_max_perf_pct": pct,
        "max_perf_pct": int(actual_pct) if actual_pct.isdigit() else actual_pct,
        "active_leases": len(active),
        "avg_freq_mhz": avg_freq_mhz(),
        "pkg_temp_c": pt,
        "nvme_temp_c": nt,
        "thermal_throttled": throttled and actual_nt == "1",
        "thermal_throttle_requested": throttled,
        "errors": errors,
    }


def main() -> int:
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest="cmd", required=True)
    p_acq = sub.add_parser("acquire")
    p_acq.add_argument("lease_id")
    p_acq.add_argument("--ttl", type=int, default=600)
    p_acq.add_argument("--pct", type=int, default=BOOST_DEFAULT_PCT)
    p_acq.add_argument("--reason", default="compute-offload")
    p_rel = sub.add_parser("release")
    p_rel.add_argument("lease_id")
    sub.add_parser("reap")
    sub.add_parser("status")
    args = ap.parse_args()

    with open(LOCK_FILE, "w") as lf:
        fcntl.flock(lf.fileno(), fcntl.LOCK_EX)
        leases = _load_leases()
        if args.cmd == "acquire":
            ttl = max(15, min(7200, args.ttl))
            leases[args.lease_id] = {
                "expiresAt": time.time() + ttl,
                "pct": max(70, min(95, args.pct)),
                "reason": args.reason,
            }
            res = _apply(leases)
        elif args.cmd == "release":
            leases.pop(args.lease_id, None)
            res = _apply(leases)
        elif args.cmd == "reap":
            res = _apply(leases)
        else:
            now = time.time()
            active = {k: v for k, v in leases.items() if float(v.get("expiresAt", 0)) > now}
            res = {
                "ok": True,
                "mode": "boost" if active else "idle",
                "active_leases": len(active),
                "no_turbo": (PSTATE / "no_turbo").read_text().strip() if (PSTATE / "no_turbo").exists() else None,
                "max_perf_pct": (PSTATE / "max_perf_pct").read_text().strip() if (PSTATE / "max_perf_pct").exists() else None,
                "avg_freq_mhz": avg_freq_mhz(),
                "pkg_temp_c": pkg_temp_c(),
                "nvme_temp_c": max_nvme_temp_c(),
            }
    print(json.dumps(res))
    return 0 if res.get("ok", False) else 1


if __name__ == "__main__":
    raise SystemExit(main())
