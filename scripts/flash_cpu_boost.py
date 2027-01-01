#!/usr/bin/env python3
"""
Thermal-guarded, refcounted, TTL-bounded on-demand CPU turbo controller for All-Flash NAS (i5-9300H).
- Idle / 0 active leases: ECO mode (no_turbo=1, energy_efficiency=1 -> <=2.4 GHz, quiet & cool)
- Active leases & cool: BOOST mode (no_turbo=0, max_perf_pct=max(lease.pct), default 90 -> ~3.8 GHz)
- Thermal ceiling guard: pkgTemp >= 82.0C or nvmeTemp >= 72.0C -> forced ECO throttle (no_turbo=1)
- Crash-safe: every lease has a TTL; systemd timer runs `reconcile` every 60s.
"""
from __future__ import annotations

import argparse
import fcntl
import json
import math
import re
import sys
import time
from pathlib import Path

STATE_DIR = Path("/run/flash-cpu-boost")
LEASE_DIR = STATE_DIR / "leases"
LOCK_FILE = STATE_DIR / "controller.lock"
PSTATE = Path("/sys/devices/system/cpu/intel_pstate")
SAFE_ID_RE = re.compile(r"^[A-Za-z0-9._-]{1,64}$")

PKG_ABORT_C = 82.0
NVME_ABORT_C = 72.0
DEFAULT_BOOST_PCT = 90


def evaluate_boost_policy(
    active_leases: int,
    requested_pct: int,
    pkg_temp_c: float | None,
    nvme_temp_c: float | None,
    pkg_abort_c: float = PKG_ABORT_C,
    nvme_abort_c: float = NVME_ABORT_C,
) -> tuple[str, int, int, bool]:
    """Return (mode, no_turbo, max_perf_pct, thermal_throttled). Fail-closed on NaN/Inf."""
    if pkg_temp_c is not None and (not math.isfinite(pkg_temp_c) or pkg_temp_c >= pkg_abort_c):
        return ("ECO_THERMAL_THROTTLE", 1, 100, True)
    if nvme_temp_c is not None and (not math.isfinite(nvme_temp_c) or nvme_temp_c >= nvme_abort_c):
        return ("ECO_THERMAL_THROTTLE", 1, 100, True)
    if active_leases <= 0:
        return ("ECO(no_turbo=1)", 1, 100, False)
    pct = max(60, min(95, int(requested_pct)))
    return (f"BOOST(max_perf_pct={pct})", 0, pct, False)


def write_sysfs(name: str, val: str) -> tuple[bool, str | None]:
    p = PSTATE / name
    if not p.exists():
        return (False, f"missing:{name}")
    try:
        p.write_text(f"{val}\n", encoding="utf-8")
    except Exception as exc:
        return (False, f"write_failed:{name}:{exc}")
    actual = read_sysfs(name, "?")
    if actual != str(val):
        return (False, f"readback_mismatch:{name}:want={val},got={actual}")
    return (True, None)


def read_sysfs(name: str, default: str = "?") -> str:
    p = PSTATE / name
    try:
        return p.read_text(encoding="utf-8").strip()
    except Exception:
        return default


def avg_freq_mhz() -> int:
    vals = []
    for p in Path("/sys/devices/system/cpu").glob("cpu[0-9]*/cpufreq/scaling_cur_freq"):
        try:
            vals.append(int(p.read_text().strip()))
        except Exception:
            pass
    return round(sum(vals) / len(vals) / 1000) if vals else 0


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


def prune_and_apply(now: float) -> tuple[str, list[dict], bool, list[str]]:
    LEASE_DIR.mkdir(parents=True, exist_ok=True)
    active = []
    for f in sorted(LEASE_DIR.glob("*.json")):
        try:
            doc = json.loads(f.read_text(encoding="utf-8"))
            if float(doc.get("expiresAt", 0)) <= now:
                f.unlink(missing_ok=True)
            else:
                active.append(doc)
        except Exception:
            f.unlink(missing_ok=True)

    req_pct = max((int(d.get("pct", DEFAULT_BOOST_PCT)) for d in active), default=DEFAULT_BOOST_PCT)
    mode, no_turbo, pct, throttled = evaluate_boost_policy(
        len(active), req_pct, pkg_temp_c(), max_nvme_temp_c()
    )
    errors: list[str] = []
    for k, v in (
        ("energy_efficiency", "0" if no_turbo == 0 else "1"),
        ("max_perf_pct", str(pct)),
        ("no_turbo", str(no_turbo)),
    ):
        ok, err = write_sysfs(k, v)
        if not ok and err:
            errors.append(err)
    return mode, active, throttled, errors


def main() -> int:
    ap = argparse.ArgumentParser(prog="flash-cpu-boost")
    sub = ap.add_subparsers(dest="cmd", required=True)

    p_acq = sub.add_parser("acquire")
    p_acq.add_argument("lease_id")
    p_acq.add_argument("--ttl", type=int, default=600)
    p_acq.add_argument("--pct", type=int, default=DEFAULT_BOOST_PCT)
    p_acq.add_argument("--reason", default="compute-offload")

    p_rel = sub.add_parser("release")
    p_rel.add_argument("lease_id")

    sub.add_parser("reconcile")
    sub.add_parser("status")

    args = ap.parse_args()
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    LEASE_DIR.mkdir(parents=True, exist_ok=True)

    with LOCK_FILE.open("w") as lf:
        fcntl.flock(lf.fileno(), fcntl.LOCK_EX)
        now = time.time()
        throttled = False
        errors: list[str] = []

        if args.cmd == "acquire":
            if not SAFE_ID_RE.match(args.lease_id):
                print("ERROR: invalid lease_id", file=sys.stderr)
                return 2
            ttl = max(15, min(7200, args.ttl))
            pct = max(60, min(95, args.pct))
            rec = {
                "leaseId": args.lease_id,
                "pct": pct,
                "reason": args.reason[:120],
                "acquiredAt": int(now),
                "expiresAt": int(now + ttl),
            }
            tmp = LEASE_DIR / f"{args.lease_id}.json.tmp"
            dst = LEASE_DIR / f"{args.lease_id}.json"
            tmp.write_text(json.dumps(rec), encoding="utf-8")
            tmp.replace(dst)
            mode, active, throttled, errors = prune_and_apply(now)
        elif args.cmd == "release":
            if not SAFE_ID_RE.match(args.lease_id):
                print("ERROR: invalid lease_id", file=sys.stderr)
                return 2
            (LEASE_DIR / f"{args.lease_id}.json").unlink(missing_ok=True)
            mode, active, throttled, errors = prune_and_apply(now)
        elif args.cmd == "reconcile":
            mode, active, throttled, errors = prune_and_apply(now)
        else:
            active = []
            for f in sorted(LEASE_DIR.glob("*.json")):
                try:
                    doc = json.loads(f.read_text(encoding="utf-8"))
                    if float(doc.get("expiresAt", 0)) > now:
                        active.append(doc)
                except Exception:
                    pass
            nt = read_sysfs("no_turbo")
            mp = read_sysfs("max_perf_pct")
            mode = "ECO(no_turbo=1)" if nt == "1" else f"BOOST(max_perf_pct={mp})"

        actual_nt = read_sysfs("no_turbo")
        ok_all = len(errors) == 0
        print(json.dumps({
            "ok": ok_all,
            "degraded": not ok_all,
            "mode": mode if ok_all else f"DEGRADED:{mode}",
            "activeLeases": len(active),
            "leases": [d.get("leaseId") for d in active],
            "noTurbo": actual_nt,
            "maxPerfPct": read_sysfs("max_perf_pct"),
            "energyEfficiency": read_sysfs("energy_efficiency"),
            "avgFreqMHz": avg_freq_mhz(),
            "pkgTempC": pkg_temp_c(),
            "nvmeTempC": max_nvme_temp_c(),
            "thermalThrottled": throttled and actual_nt == "1",
            "errors": errors,
        }, ensure_ascii=False))
    return 0 if ok_all else 1


if __name__ == "__main__":
    raise SystemExit(main())
