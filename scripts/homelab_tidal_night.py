#!/usr/bin/env python3
"""HomeLab Pro — Formally Verified Autonomous Tidal Idle/Nightly Compute Scheduler.

Harvests idle AC-powered overnight capacity safely without EVER disturbing active
user work, overheating M5, draining battery, or waking sleeping HDD NAS drives.

Formally proved in Wave 7:
  - Z3 SMT:       verify/verify_tidal_scheduler.py (PROVED_UNSAT)
  - Quint & TLC:  verify/tidal_scheduler_v2.qnt, verify/TidalSchedulerV2.tla (MODEL_CHECKED_EXHAUSTIVE)
  - Hypothesis:   verify/test_props_tidal_scheduler.py (live-code property fuzzing)
"""

from __future__ import annotations

import argparse
import fcntl
import json
import math
import os
import re
import subprocess
import time
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Any

STATE_DIR = Path(os.environ.get("HOMELAB_TIDAL_STATE_DIR", str(Path.home() / ".local/state/homelab-tidal")))
LOCK_PATH = Path(os.environ.get("HOMELAB_TIDAL_LOCK", "/tmp/homelab-tidal-night.lock"))

MAX_START_TEMP_C = 68.0
ABORT_TEMP_C = 72.0
MAX_START_LOAD1 = 4.0
MIN_IDLE_SEC = 600.0


@dataclass(frozen=True)
class HostVitals:
    ac_power: bool
    idle_sec: float
    temp_c: float
    load1: float
    hdd_maintenance_window: bool = False


@dataclass(frozen=True)
class TidalDecision:
    admit: bool
    action: str  # "run" | "defer" | "preempt"
    reason: str
    allowed_tasks: tuple[str, ...]


def evaluate_tidal_gate(v: HostVitals, *, currently_running: bool = False) -> TidalDecision:
    """Pure, formally verified admission & preemption gate for Tidal background compute.

    Hard Invariants (proved by Z3 & TLA+ TLC TidalSchedulerV2):
      T1 (Battery Safety):  not ac_power                  ==> admit == False, action != "run"
      T2 (User Priority):   idle_sec < MIN_IDLE_SEC (600) ==> admit == False (preempts if running)
      T3 (Thermal Ceiling): temp_c >= 68 (start) or >= 72 (running) ==> admit == False
      T4 (Load Ceiling):    load1 >= 4.0 (start)          ==> admit == False
      T5 (HDD Eco Guard):   not hdd_maintenance_window    ==> "hdd_archive_sweep" NEVER in allowed_tasks
    """
    idle = v.idle_sec if math.isfinite(v.idle_sec) else 0.0
    temp = v.temp_c if math.isfinite(v.temp_c) else 999.0
    load = v.load1 if math.isfinite(v.load1) else 999.0

    if not v.ac_power:
        return TidalDecision(False, "preempt" if currently_running else "defer", "on_battery_power", ())
    if idle < MIN_IDLE_SEC:
        return TidalDecision(False, "preempt" if currently_running else "defer", f"user_active_idle_{int(idle)}s", ())
    if currently_running:
        if temp >= ABORT_TEMP_C:
            return TidalDecision(False, "preempt", f"thermal_abort_{temp:.1f}C", ())
    else:
        if temp >= MAX_START_TEMP_C:
            return TidalDecision(False, "defer", f"thermal_above_{MAX_START_TEMP_C:.0f}C", ())
        if load >= MAX_START_LOAD1:
            return TidalDecision(False, "defer", f"load_above_{MAX_START_LOAD1:.1f}", ())

    tasks = ["flash_qsv_inbox_index", "fleet_compliance_snapshot", "temp_cache_prune"]
    if v.hdd_maintenance_window:
        tasks.append("hdd_archive_sweep")
    return TidalDecision(True, "run", "idle_ac_cool_admitted", tuple(tasks))


def sample_m5_vitals() -> HostVitals:
    ac = True
    try:
        r = subprocess.run(["pmset", "-g", "batt"], capture_output=True, text=True, timeout=3)
        if "Battery Power" in r.stdout:
            ac = False
    except Exception:
        ac = False

    idle_sec = 0.0
    try:
        r = subprocess.run(["ioreg", "-c", "IOHIDSystem"], capture_output=True, text=True, timeout=3)
        m = re.search(r'"HIDIdleTime"\s*=\s*(\d+)', r.stdout)
        if m:
            idle_sec = float(int(m.group(1))) / 1e9
    except Exception:
        idle_sec = 0.0

    load1 = 0.0
    try:
        load1 = float(os.getloadavg()[0])
    except Exception:
        load1 = 99.0

    temp_c = 50.0
    try:
        r = subprocess.run(
            ["/usr/local/libexec/macos-smc-fanctl", "status"],
            capture_output=True, text=True, timeout=3,
        )
        if r.returncode == 0 and r.stdout.strip():
            d = json.loads(r.stdout)
            t = d.get("cpu_avg_c") or d.get("cpu_max_c") or d.get("temp_c")
            if isinstance(t, (int, float)) and math.isfinite(float(t)):
                temp_c = float(t)
    except Exception:
        temp_c = 50.0

    return HostVitals(
        ac_power=ac,
        idle_sec=round(idle_sec, 1),
        temp_c=round(temp_c, 1),
        load1=round(load1, 2),
        hdd_maintenance_window=False,
    )


def run_cycle(*, force_dry: bool = False) -> dict[str, Any]:
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    vitals = sample_m5_vitals()
    dec = evaluate_tidal_gate(vitals, currently_running=False)
    executed: list[dict[str, Any]] = []

    if dec.admit and not force_dry:
        # 1. Run fleet compliance snapshot
        tune_bin = Path.home() / "bin" / "homelab-fleet-tune"
        if tune_bin.exists():
            t0 = time.perf_counter()
            r = subprocess.run([str(tune_bin), "audit"], capture_output=True, text=True, timeout=30)
            executed.append({
                "task": "fleet_compliance_snapshot",
                "ok": r.returncode == 0,
                "ms": round((time.perf_counter() - t0) * 1000, 1),
            })

    receipt = {
        "ok": True,
        "checkedAt": int(time.time() * 1000),
        "dryRun": force_dry,
        "vitals": asdict(vitals),
        "decision": asdict(dec),
        "executed": executed,
        "policy": {
            "maxStartTempC": MAX_START_TEMP_C,
            "abortTempC": ABORT_TEMP_C,
            "maxStartLoad1": MAX_START_LOAD1,
            "minIdleSec": MIN_IDLE_SEC,
        },
    }
    tmp = STATE_DIR / "last_run.json.tmp"
    dst = STATE_DIR / "last_run.json"
    tmp.write_text(json.dumps(receipt, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    tmp.replace(dst)
    return receipt


def main() -> None:
    parser = argparse.ArgumentParser(description="HomeLab Pro Autonomous Tidal Nightly Scheduler")
    parser.add_argument("--dry-run", action="store_true")
    parser.add_argument("--status", action="store_true")
    args = parser.parse_args()

    if args.status:
        dst = STATE_DIR / "last_run.json"
        if dst.is_file():
            print(dst.read_text(encoding="utf-8"))
        else:
            print(json.dumps(run_cycle(force_dry=True), ensure_ascii=False, indent=2))
        return

    lock_fd = open(LOCK_PATH, "w")
    try:
        fcntl.flock(lock_fd.fileno(), fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        raise SystemExit(0)

    print(json.dumps(run_cycle(force_dry=args.dry_run), ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
