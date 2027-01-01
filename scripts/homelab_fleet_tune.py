#!/usr/bin/env python3
"""HomeLab Pro — Role-Based Fleet Hardware & Storage Optimizer + Zero-Copy Media Router.

Every tuning policy and routing decision in this module is formally verified by:
  - Z3 SMT:      verify/verify_fleet_tuning.py (PROVED_UNSAT)
  - Hypothesis:  verify/test_props_fleet_tuning.py (live-code property fuzzing)
"""

from __future__ import annotations

import json
import subprocess
import sys
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Any

INLINE_QSV_LIMIT_MB = 24.0


@dataclass(frozen=True)
class TuningProfile:
    role: str  # "all_flash" | "hdd_eco" | "edge_compute" | "gateway" | "portable_laptop" | "readonly_vendor"
    allow_mutate: bool
    swappiness: int
    vfs_cache_pressure: int
    dirty_writeback_cs: int
    dirty_expire_cs: int
    laptop_mode: int
    rmem_max: int
    wmem_max: int
    no_turbo_idle: int  # 1 = disable turbo at idle, 0 = allow boost, -1 = not applicable
    hdparm_standby_code: int  # 0 = do not apply hdparm (NVMe/no HDD), 120 = 10 min safe standby
    charge_end_threshold: int  # 0 = N/A (AC-only), 80 = 80% battery cap for 24x7 laptops
    description: str


ROLE_PROFILES: dict[str, TuningProfile] = {
    "all_flash": TuningProfile(
        role="all_flash",
        allow_mutate=True,
        swappiness=10,
        vfs_cache_pressure=50,
        dirty_writeback_cs=1500,
        dirty_expire_cs=3000,
        laptop_mode=0,
        rmem_max=16777216,
        wmem_max=16777216,
        no_turbo_idle=1,
        hdparm_standby_code=0,
        charge_end_threshold=0,
        description="全闪 NVMe NAS（低写放大 + 热元数据缓存 + 空闲关睿频 + 16MB 网络缓冲 + UHD630 零拷贝 QSV）",
    ),
    "hdd_eco": TuningProfile(
        role="hdd_eco",
        allow_mutate=True,
        swappiness=10,
        vfs_cache_pressure=50,
        dirty_writeback_cs=6000,
        dirty_expire_cs=12000,
        laptop_mode=5,
        rmem_max=16777216,
        wmem_max=16777216,
        no_turbo_idle=1,
        hdparm_standby_code=120,
        charge_end_threshold=0,
        description="机械盘节能 NAS（60s 脏页合并 + laptop_mode=5 + 10 分钟休眠防频繁唤醒 + 热目录缓存）",
    ),
    "hdd_eco_arm4g": TuningProfile(
        role="hdd_eco",
        allow_mutate=True,
        swappiness=60,
        vfs_cache_pressure=50,
        dirty_writeback_cs=6000,
        dirty_expire_cs=12000,
        laptop_mode=5,
        rmem_max=8388608,
        wmem_max=8388608,
        no_turbo_idle=-1,
        hdparm_standby_code=120,
        charge_end_threshold=0,
        description="ARM 4GB zram 机械盘 NAS（zram 友好 swappiness=60 + 60s 脏页合并 + 10 分钟硬盘休眠）",
    ),
    "edge_compute": TuningProfile(
        role="edge_compute",
        allow_mutate=True,
        swappiness=60,
        vfs_cache_pressure=50,
        dirty_writeback_cs=1500,
        dirty_expire_cs=3000,
        laptop_mode=0,
        rmem_max=16777216,
        wmem_max=16777216,
        no_turbo_idle=-1,
        hdparm_standby_code=0,
        charge_end_threshold=0,
        description="Intel N100 QSV 媒体/CI 节点（热文件系统缓存 + 16MB 媒体流缓冲 + QSV/VAAPI 常驻）",
    ),
    "gateway": TuningProfile(
        role="gateway",
        allow_mutate=True,
        swappiness=10,
        vfs_cache_pressure=50,
        dirty_writeback_cs=1500,
        dirty_expire_cs=3000,
        laptop_mode=0,
        rmem_max=16777216,
        wmem_max=16777216,
        no_turbo_idle=-1,
        hdparm_standby_code=0,
        charge_end_threshold=0,
        description="OpenWrt 软路由网关（16MB WireGuard/Tailscale/proxy 缓冲 + 低 swap + 高转发稳定性）",
    ),
    "portable_laptop": TuningProfile(
        role="portable_laptop",
        allow_mutate=False,
        swappiness=100,
        vfs_cache_pressure=100,
        dirty_writeback_cs=1500,
        dirty_expire_cs=3000,
        laptop_mode=0,
        rmem_max=16777216,
        wmem_max=16777216,
        no_turbo_idle=-1,
        hdparm_standby_code=0,
        charge_end_threshold=80,
        description="Omarchy 笔记本节点（80% 电池护养上限 + zram + BBR + 云端 Flash 并发工位）",
    ),
    "readonly_vendor": TuningProfile(
        role="readonly_vendor",
        allow_mutate=False,
        swappiness=1,
        vfs_cache_pressure=100,
        dirty_writeback_cs=500,
        dirty_expire_cs=3000,
        laptop_mode=0,
        rmem_max=4194304,
        wmem_max=4194304,
        no_turbo_idle=-1,
        hdparm_standby_code=0,
        charge_end_threshold=0,
        description="厂商固件/暗稳版只读监控节点（严格禁止改写内核或升级系统，仅采集遥测）",
    ),
}

FLEET_ROLE_MAP: dict[str, str] = {
    "flash": "all_flash",
    "ha500": "hdd_eco",
    "gen8": "hdd_eco",
    "xiaobao": "hdd_eco_arm4g",
    "q2c": "readonly_vendor",
    "xiaoma": "readonly_vendor",
    "nucbox": "edge_compute",
    "n100": "gateway",
    "datang": "gateway",
    "r4s": "gateway",
    "r6s": "gateway",
    "ap-main": "gateway",
    "a1706": "portable_laptop",
    "a1398": "portable_laptop",
    "a1278": "portable_laptop",
}


def profile_for_node(node_id: str) -> TuningProfile:
    key = (node_id or "").strip().lower()
    prof_name = FLEET_ROLE_MAP.get(key, "readonly_vendor")
    return ROLE_PROFILES[prof_name]


def render_sysctl_conf(prof: TuningProfile) -> str:
    if not prof.allow_mutate:
        raise ValueError(f"role {prof.role} is read-only and must not generate mutating sysctl config")
    lines = [
        f"# HomeLab Pro formally verified tuning profile ({prof.role})",
        f"vm.swappiness = {prof.swappiness}",
        f"vm.vfs_cache_pressure = {prof.vfs_cache_pressure}",
        f"vm.dirty_writeback_centisecs = {prof.dirty_writeback_cs}",
        f"vm.dirty_expire_centisecs = {prof.dirty_expire_cs}",
        f"net.core.rmem_max = {prof.rmem_max}",
        f"net.core.wmem_max = {prof.wmem_max}",
    ]
    if prof.laptop_mode > 0:
        lines.append(f"vm.laptop_mode = {prof.laptop_mode}")
    if prof.role in ("all_flash", "edge_compute"):
        lines.append("fs.inotify.max_user_watches = 524288")
        lines.append("net.ipv4.tcp_fastopen = 3")
    return "\n".join(lines) + "\n"


def select_media_worker(
    *,
    path: str,
    size_mb: float,
    flash_qsv_online: bool,
    nucbox_qsv_online: bool,
) -> dict[str, Any]:
    """Zero-copy & payload-cap verified media transcode/demux router.

    Invariants (proved by Z3 verify_fleet_tuning.py):
      1. Files under /vol1/ route zero-copy to `flash-qsv` whenever flash_qsv_online (0 MB wire transfer)
      2. Remote uploads to `nucbox-qsv` NEVER exceed INLINE_QSV_LIMIT_MB (24 MB)
      3. Large non-NAS files (> 24 MB) route to `m5-videotoolbox` (local Apple Silicon hardware Media Engine)
    """
    norm = (path or "").strip()
    sz = max(0.0, float(size_mb))
    if norm.startswith("/vol1/") and flash_qsv_online:
        return {
            "target": "flash-qsv",
            "mode": "zero-copy-local",
            "wireTransferMb": 0.0,
            "reason": "file resides on Flash NAS /vol1; hardware VAAPI/QSV runs zero-copy on UHD 630",
        }
    if nucbox_qsv_online and sz <= INLINE_QSV_LIMIT_MB:
        return {
            "target": "nucbox-qsv",
            "mode": "remote-qsv-inline",
            "wireTransferMb": round(sz, 2),
            "reason": "file <= 24MB offloaded to Intel N100 QSV/VAAPI (:18110)",
        }
    return {
        "target": "m5-videotoolbox",
        "mode": "local-videotoolbox",
        "wireTransferMb": 0.0,
        "reason": "large local file or remote QSV offline; using M5 Max dual Media Engine VideoToolbox",
    }


def audit_live_node(alias: str, node_id: str) -> dict[str, Any]:
    prof = profile_for_node(node_id)
    cmd = (
        'printf "HOST=%s\\n" "$(hostname 2>/dev/null || cat /proc/sys/kernel/hostname 2>/dev/null)"; '
        'printf "GOV=%s\\n" "$(cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_governor 2>/dev/null || echo N/A)"; '
        'printf "NO_TURBO=%s\\n" "$(cat /sys/devices/system/cpu/intel_pstate/no_turbo 2>/dev/null || echo -1)"; '
        'printf "SWAP=%s\\n" "$(cat /proc/sys/vm/swappiness 2>/dev/null || echo -1)"; '
        'printf "VFS=%s\\n" "$(cat /proc/sys/vm/vfs_cache_pressure 2>/dev/null || echo -1)"; '
        'printf "DIRTY_WB=%s\\n" "$(cat /proc/sys/vm/dirty_writeback_centisecs 2>/dev/null || echo -1)"; '
        'printf "LAPTOP=%s\\n" "$(cat /proc/sys/vm/laptop_mode 2>/dev/null || echo -1)"; '
        'printf "RMEM=%s\\n" "$(cat /proc/sys/net/core/rmem_max 2>/dev/null || echo -1)"; '
        'printf "DRI=%s\\n" "$(ls /dev/dri/renderD* 2>/dev/null | head -n1 || echo none)"; '
        'printf "BAT_THRESH=%s\\n" "$(cat /sys/class/power_supply/BAT*/charge_control_end_threshold 2>/dev/null | head -n1 || echo 0)"; '
        'printf "HDD=%s\\n" "$(sudo -n /sbin/hdparm -C /dev/sd? 2>/dev/null | grep -E "drive state" | awk "{print \\$4}" | paste -sd, - 2>/dev/null || echo N/A)"'
    )
    try:
        r = subprocess.run(
            ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=3", alias, cmd],
            capture_output=True, text=True, timeout=6,
        )
        if r.returncode != 0:
            return {"nodeId": node_id, "role": prof.role, "online": False, "error": (r.stderr or "ssh failed").strip()[:120]}
        kv: dict[str, str] = {}
        for line in r.stdout.splitlines():
            if "=" in line:
                k, v = line.split("=", 1)
                kv[k.strip()] = v.strip()
        swap = int(kv.get("SWAP", "-1") or -1)
        dirty_wb = int(kv.get("DIRTY_WB", "-1") or -1)
        laptop = int(kv.get("LAPTOP", "-1") or -1)
        rmem = int(kv.get("RMEM", "-1") or -1)
        no_turbo = int(kv.get("NO_TURBO", "-1") or -1)
        bat_t = int(kv.get("BAT_THRESH", "0") or 0)

        compliant = True
        issues: list[str] = []
        if prof.allow_mutate:
            if prof.role == "all_flash" and swap > 15:
                compliant = False
                issues.append(f"swappiness={swap}>15")
            if prof.role == "hdd_eco":
                if dirty_wb < 3000:
                    compliant = False
                    issues.append(f"dirty_wb={dirty_wb}<3000")
                if laptop < 1:
                    compliant = False
                    issues.append("laptop_mode=0")
            if prof.role == "gateway" and swap > 20:
                compliant = False
                issues.append(f"swappiness={swap}>20")
            if prof.no_turbo_idle == 1 and no_turbo == 0:
                compliant = False
                issues.append("turbo_enabled_at_idle")
            if rmem > 0 and rmem < min(prof.rmem_max, 4194304):
                compliant = False
                issues.append(f"rmem={rmem}")
        elif prof.role == "portable_laptop":
            if bat_t and not (60 <= bat_t <= 85):
                compliant = False
                issues.append(f"bat_thresh={bat_t}")

        return {
            "nodeId": node_id,
            "role": prof.role,
            "online": True,
            "compliant": compliant,
            "issues": issues,
            "governor": kv.get("GOV", "N/A"),
            "noTurbo": no_turbo,
            "swappiness": swap,
            "vfsCachePressure": int(kv.get("VFS", "-1") or -1),
            "dirtyWritebackCs": dirty_wb,
            "laptopMode": laptop,
            "rmemMax": rmem,
            "dri": kv.get("DRI", "none"),
            "batteryThreshold": bat_t,
            "hddStates": kv.get("HDD", "N/A"),
        }
    except Exception as exc:
        return {"nodeId": node_id, "role": prof.role, "online": False, "error": str(exc)[:120]}


def router_dataplane_plan(
    *,
    has_transparent_proxy: bool,
    cpu_cores: int,
    hw_rss_queues: int,
    ram_mb: int,
) -> dict[str, Any]:
    """Formally verified OpenWrt router dataplane plan (Wave 8 Z3 PROVED_UNSAT)."""
    cores = max(1, int(cpu_cores))
    rss = max(1, min(cores, int(hw_rss_queues)))
    ram = max(256, int(ram_mb))
    dns_cache = 10000 if ram >= 8192 else (4096 if ram >= 2048 else 1000)
    return {
        "flowOffloading": False if has_transparent_proxy else False,
        "packetSteering": rss < cores,
        "dnsCacheSize": dns_cache,
        "netdevMaxBacklog": 8192,
        "tcpFastopen": 3,
        "tcpMtuProbing": 1,
        "tcpSlowStartAfterIdle": 0,
    }


def wifi_ap_radio_plan(
    *,
    supports_160mhz: bool,
    dfs_required: bool,
    wpad_wnm_supported: bool = False,
    sibling_2g_channels: tuple[int, ...] = (1, 6),
) -> dict[str, Any]:
    """Formally verified AX6000 OpenWrt AP radio & roaming plan (Wave 8 Z3 PROVED_UNSAT)."""
    ch_2g = next((c for c in (11, 6, 1) if c not in sibling_2g_channels), 11)
    enable_11v = bool(wpad_wnm_supported)
    return {
        "radio0Channel": ch_2g,
        "radio0HtMode": "HE20",
        "radio1Channel": 36,
        "radio1HtMode": "HE160" if (supports_160mhz and not dfs_required) else "HE80",
        "ieee80211k": True,
        "bssTransition": enable_11v,
        "wnmSleepMode": enable_11v,
        "wedEnabled": True,
    }


ELASTIC_SLEEP_ALLOWLIST: frozenset[str] = frozenset({"leo-01", "leo-02", "leo-03", "n305"})
ALWAYS_ON_PROTECTED_NODES: frozenset[str] = frozenset({
    "flash", "nucbox", "m4a", "m5", "ha500", "gen8", "xiaobao", "q2c", "xiaoma",
    "n100", "datang", "r4s", "r6s", "ap-main", "ap-upstairs", "ap-downstairs",
})


def sleep_after_candidates(hosts: list[str]) -> list[str]:
    """Formally verified Wave-9 SleepAfterGuard: only sleep standby_wakeable elastic nodes."""
    out: list[str] = []
    for h in sorted(set(hosts)):
        hl = (h or "").strip().lower()
        if hl in ELASTIC_SLEEP_ALLOWLIST and hl not in ALWAYS_ON_PROTECTED_NODES:
            out.append(hl)
    return out


def validate_omlx_kv_and_envelope(
    *,
    scheme: str,
    bits: float,
    hot_cache_gb: float,
    total_ram_gb: float,
    pinned_gb: float,
    omni_gb: float,
    os_reserve_gb: float,
    secondary_ttl_sec: int,
) -> dict[str, Any]:
    """Formally verified Wave-9 Apple Silicon oMLX KV & memory envelope policy."""
    sc = (scheme or "").strip().lower()
    valid_tq_bits = {2.0, 2.5, 3.0, 3.5, 4.0, 6.0, 8.0}
    kv_ok = (
        (sc == "affine8" and float(bits) == 8.0)
        or (sc == "affine4" and float(bits) == 4.0)
        or (sc == "turboquant" and float(bits) in valid_tq_bits)
    )
    wired_cap_gb = 0.75 * float(total_ram_gb)
    hot_ok = 0.0 < float(hot_cache_gb) <= 0.25 * float(total_ram_gb)
    total_resident_gb = float(pinned_gb) + float(omni_gb) + float(hot_cache_gb) + float(os_reserve_gb)
    envelope_ok = total_resident_gb <= wired_cap_gb
    ttl_ok = int(secondary_ttl_sec) > 0
    return {
        "ok": kv_ok and hot_ok and envelope_ok and ttl_ok,
        "kvOk": kv_ok,
        "hotCacheOk": hot_ok,
        "envelopeOk": envelope_ok,
        "ttlOk": ttl_ok,
        "totalResidentGb": round(total_resident_gb, 2),
        "wiredCapGb": round(wired_cap_gb, 2),
    }


ELASTIC_QSV_BURST_NODES: dict[str, int] = {
    "leo-03": 260,  # i5-12500T UHD 770 dual media pipe (est. 1080p fps)
    "leo-01": 200,  # i7-8700T UHD 630 (est. 1080p fps)
    "leo-02": 200,  # i7-8700T UHD 630 (est. 1080p fps)
    "n305": 120,    # Intel N305 UHD 32EU (est. 1080p fps)
}


def plan_elastic_media_burst(
    *,
    video_minutes: float,
    always_on_qsv_fps: float = 590.0,
    m5_videotoolbox_fps: float = 327.0,
    allow_wake_elastic: bool = True,
) -> dict[str, Any]:
    """Formally verified Wave-10 Elastic QSV Burst Planner (Z3 PROVED_UNSAT).

    - <= 20 min jobs run on always-on 4-node QSV + M5 VideoToolbox (~917 fps, 0W wake).
    - > 20 min bulk jobs wake elastic K3s/N305 Intel QSV pool (+780 fps -> ~1,697 fps)
      and guarantee 100% of woken elastic nodes return to 0W S5/S3 via sleep_after_candidates().
    """
    mins = max(0.0, float(video_minutes))
    base_fps = max(1.0, float(always_on_qsv_fps) + float(m5_videotoolbox_fps))
    woken: list[str] = []
    burst_fps = 0.0
    if mins > 20.0 and allow_wake_elastic:
        woken = sorted(ELASTIC_QSV_BURST_NODES.keys())
        burst_fps = float(sum(ELASTIC_QSV_BURST_NODES.values()))
    total_fps = base_fps + burst_fps
    sleep_after = sleep_after_candidates(woken)
    return {
        "videoMinutes": round(mins, 2),
        "wakeElastic": bool(woken),
        "wokenNodes": woken,
        "sleepAfterNodes": sleep_after,
        "baseFps1080p": round(base_fps, 1),
        "totalFps1080p": round(total_fps, 1),
        "estWallSec": round((mins * 60.0 * 30.0) / total_fps, 1) if mins > 0 else 0.0,
    }


def main() -> None:
    if len(sys.argv) >= 2 and sys.argv[1] == "audit":
        targets = [
            ("flash", "flash"),
            ("ha500", "ha500"),
            ("xiaobao", "xiaobao"),
            ("farm-gen8-readonly", "gen8"),
            ("q2c", "q2c"),
            ("nucbox", "nucbox"),
            ("n100", "n100"),
            ("datang-direct", "datang"),
            ("r4s-direct", "r4s"),
            ("r6s", "r6s"),
            ("ap-main", "ap-main"),
            ("a1706", "a1706"),
            ("a1398", "a1398"),
            ("a1278", "a1278"),
        ]
        from concurrent.futures import ThreadPoolExecutor
        with ThreadPoolExecutor(max_workers=8) as ex:
            rows = list(ex.map(lambda t: audit_live_node(t[0], t[1]), targets))
        compliant_cnt = sum(1 for r in rows if r.get("online") and r.get("compliant"))
        online_cnt = sum(1 for r in rows if r.get("online"))
        print(json.dumps({
            "ok": True,
            "onlineCount": online_cnt,
            "compliantCount": compliant_cnt,
            "totalCount": len(rows),
            "nodes": rows,
        }, ensure_ascii=False, indent=2))
        return
    print(json.dumps({k: asdict(v) for k, v in ROLE_PROFILES.items()}, ensure_ascii=False, indent=2))


if __name__ == "__main__":
    main()
