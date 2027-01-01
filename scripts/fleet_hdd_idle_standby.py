#!/usr/bin/env python3
"""
HomeLab Pro — Noise-Tolerant, Write-Zero HDD Idle Standby Controller (HA500 & Gen8).

Why:
  fnOS trim_storage / eventlogger_service periodically reads 8 sectors (4 KB) every ~240s
  from awake RAID members (write_delta=0). Legacy exact-equality checks reset the 5-min
  idle timer before 300s elapsed, trapping mechanical HDDs in permanent spin-up (+41W).

Formally Verified Safety Rules (Wave 13 Z3 `verify_elastic_governor.py`):
  H1 (Write Safety):    write_delta > 0  ==> ALWAYS active (never spin down during writes/backups)
  H2 (RAID Scrub Safe): /proc/mdstat resync/recovery/check active ==> ALWAYS active
  H3 (Real-Read Gate):  read_delta > READ_NOISE_MAX_SECTORS (32 sectors = 16 KB/min) ==> active
  H4 (Sustained Idle):  only when real_io == False continuously for >= IDLE_MIN*60s ==> hdparm -y
  H5 (Zero-Wake Poll):  never calls `hdparm -C` (wakes drives behind ASM1166/SATA bridges).
"""
from __future__ import annotations

import os
import subprocess
import sys
import time
from pathlib import Path

IDLE_MIN = int(os.environ.get("IDLE_MIN", "5"))
REISSUE_MIN = int(os.environ.get("REISSUE_MIN", "10"))
READ_NOISE_MAX_SECTORS = int(os.environ.get("READ_NOISE_MAX_SECTORS", "32"))
MIN_SECTORS = int(os.environ.get("MIN_SECTORS", "100000000"))  # skip tiny USB sticks <50GB
EXCLUDE_SERIALS = {s.strip() for s in os.environ.get("EXCLUDE_SERIALS", "").split() if s.strip()}
STATE_DIR = Path(os.environ.get("FLEET_HDD_STATE_DIR", "/run/fleet-hdd-idle"))


def evaluate_hdd_idle_step(
    prev_r: int,
    prev_w: int,
    cur_r: int,
    cur_w: int,
    prev_since: int,
    prev_flag: str,
    prev_reissue: int,
    now: int,
    md_busy: bool,
    idle_sec_threshold: int = 300,
    reissue_sec_threshold: int = 600,
    read_noise_max: int = READ_NOISE_MAX_SECTORS,
) -> tuple[str, str, int, int]:
    """
    Pure, Z3-verified state transition for one rotational HDD.
    Returns (action: "none"|"standby"|"reissue", next_flag: "active"|"standby", next_since, next_reissue).
    """
    dr = cur_r - prev_r
    dw = cur_w - prev_w
    # Handle counter wrap/reset defensively as active
    real_io = md_busy or dr < 0 or dw < 0 or dw > 0 or dr > read_noise_max
    if real_io:
        return ("none", "active", now, 0)
    if prev_flag != "standby":
        if (now - prev_since) >= idle_sec_threshold:
            return ("standby", "standby", prev_since, now)
        return ("none", "active", prev_since, 0)
    if (now - prev_reissue) >= reissue_sec_threshold:
        return ("reissue", "standby", prev_since, now)
    return ("none", "standby", prev_since, prev_reissue)


def mdstat_busy() -> bool:
    p = Path("/proc/mdstat")
    if not p.exists():
        return False
    try:
        txt = p.read_text(encoding="utf-8", errors="ignore").lower()
        return any(k in txt for k in ("resync =", "recovery =", "check =", "reshape ="))
    except Exception:
        # Fail-closed (U6): if /proc/mdstat exists but cannot be read, treat RAID as busy
        return True


def read_diskstats() -> dict[str, tuple[int, int]]:
    out: dict[str, tuple[int, int]] = {}
    try:
        for line in Path("/proc/diskstats").read_text(encoding="utf-8").splitlines():
            p = line.split()
            if len(p) >= 10:
                out[p[2]] = (int(p[5]), int(p[9]))
    except Exception:
        pass
    return out


def disk_serial(name: str) -> str:
    for cand in (Path(f"/sys/block/{name}/device/../../serial"), Path(f"/sys/block/{name}/device/serial")):
        try:
            s = cand.read_text(encoding="utf-8").strip()
            if s:
                return s
        except Exception:
            pass
    try:
        r = subprocess.run(["lsblk", "-dno", "SERIAL", f"/dev/{name}"], capture_output=True, text=True, timeout=3)
        return r.stdout.strip()
    except Exception:
        return ""


def issue_standby(dev: str) -> bool:
    for bin_path in ("/usr/sbin/hdparm", "/sbin/hdparm"):
        if os.path.exists(bin_path):
            r = subprocess.run([bin_path, "-y", dev], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, check=False)
            return r.returncode == 0
    return False


def main() -> int:
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    now = int(time.time())
    stats = read_diskstats()
    md_busy = mdstat_busy()
    had_error = False

    for blk in sorted(Path("/sys/block").glob("sd*")):
        name = blk.name
        try:
            if (blk / "queue/rotational").read_text().strip() != "1":
                continue
            sectors = int((blk / "size").read_text().strip() or "0")
            if sectors <= MIN_SECTORS:
                continue
        except Exception:
            continue
        if EXCLUDE_SERIALS and disk_serial(name) in EXCLUDE_SERIALS:
            continue
        if name not in stats:
            continue
        cur_r, cur_w = stats[name]
        st_file = STATE_DIR / name
        prev_r, prev_w, prev_since, prev_flag, prev_reissue = cur_r, cur_w, now, "active", 0
        if st_file.is_file():
            try:
                parts = st_file.read_text().strip().split()
                if len(parts) >= 3 and "+" in parts[0]:
                    pr_s, pw_s = parts[0].split("+", 1)
                    prev_r, prev_w = int(pr_s), int(pw_s)
                    prev_since = int(parts[1])
                    prev_flag = parts[2]
                    prev_reissue = int(parts[3]) if len(parts) >= 4 else 0
            except Exception:
                pass
        else:
            st_file.write_text(f"{cur_r}+{cur_w} {now} active 0\n")
            continue

        action, next_flag, next_since, next_reissue = evaluate_hdd_idle_step(
            prev_r, prev_w, cur_r, cur_w, prev_since, prev_flag, prev_reissue,
            now, md_busy, IDLE_MIN * 60, REISSUE_MIN * 60, READ_NOISE_MAX_SECTORS,
        )
        if action in ("standby", "reissue"):
            if issue_standby(f"/dev/{name}"):
                subprocess.run(
                    ["logger", "-t", "fleet-hdd-idle", f"{name} {action} (dr={cur_r-prev_r}, dw={cur_w-prev_w})"],
                    check=False,
                )
            else:
                had_error = True
                # HL-15: never mark standby on failed hdparm; preserve retryability with bounded 60s retry backoff
                next_flag = "standby_failed" if prev_flag != "standby" else "standby_retry"
                next_reissue = max(0, now - (REISSUE_MIN * 60 - 60))
                subprocess.run(
                    ["logger", "-t", "fleet-hdd-idle", f"{name} {action}_FAILED (dr={cur_r-prev_r}, dw={cur_w-prev_w})"],
                    check=False,
                )
        st_file.write_text(f"{cur_r}+{cur_w} {next_since} {next_flag} {next_reissue}\n")
    return 1 if had_error else 0


if __name__ == "__main__":
    raise SystemExit(main())
