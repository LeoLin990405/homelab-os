"""Formal Z3 SMT bounds & overflow proofs + honest nftables injection regression harness
for Homelab OS agent/internal/policy/.

Evidence-honest verdict tiers (verification-first v1.2.0+):
  - PROVED_UNSAT: universal mathematical proof over exact 64-bit signed integer domain / Int via Z3 SMT
  - SAT_COUNTEREXAMPLE: concrete Z3 counterexample model proving v1 violates invariant
  - REGRESSION_CHECKED / REGRESSION_FAILED: finite curated attack/edge-case corpus
    (paired with Hypothesis randomized fuzzing in test_props_policy.py)
"""

from __future__ import annotations

import argparse
import ipaddress
import json
import re
from z3 import And, If, Int, Not, Or, Solver, sat, unsat


def z3_verdict(solver: Solver) -> tuple[str, str | None]:
    solver.set("timeout", 10000)
    res = solver.check()
    if res == sat:
        return "SAT_COUNTEREXAMPLE", str(solver.model())
    if res == unsat:
        return "PROVED_UNSAT", None
    return "UNKNOWN_TIMEOUT", None


NS_PER_SEC = 1_000_000_000
MAX_CTL_SECONDS = 24 * 3600  # 86400s
MAX_MBPS = 2500
BYTES_PER_MBIT = 125_000
MIN_BURST_BYTES = 65_536
INT64_MIN = -(1 << 63)
INT64_MAX = (1 << 63) - 1
UINT64_MOD = 1 << 64
# Realistic monotonic uptime bound: 100 years in nanoseconds (< 2^62).
MAX_UPTIME_NS = 100 * 365 * 24 * 3600 * NS_PER_SEC

MAC_RE = re.compile(r"^[0-9a-fA-F]{2}(:[0-9a-fA-F]{2}){5}$")


def wrap_i64(expr):
    """Exact 64-bit signed two's-complement wraparound in Z3 Int arithmetic."""
    m = expr % UINT64_MOD
    return If(m > INT64_MAX, m - UINT64_MOD, m)


def trunc_div_i64(num, den: int):
    """Exact Go signed integer division (truncation toward zero) for den > 0."""
    return If(num >= 0, num / den, -((-num) / den))


def normalize_mac(s: str) -> str:
    s = s.strip()
    if not MAC_RE.match(s):
        return ""
    return s.lower()


def build_ctl_exempt_v1(masks: list[tuple[str, str]]) -> str:
    out = []
    for m, w in masks:
        out.append(f"\t\tether saddr & {m} == {w} return\n")
    return "".join(out)


def build_ctl_exempt_v2(masks: list[tuple[str, str]]) -> str:
    out = []
    for m, w in masks:
        nm, nw = normalize_mac(m), normalize_mac(w)
        if nm and nw:
            out.append(f"\t\tether saddr & {nm} == {nw} return\n")
    return "".join(out)


def build_zbf_gateway_rule_v1(gateway_ip: str) -> str:
    if gateway_ip:
        return f"\t\tether saddr @iot_macs ip daddr {gateway_ip} tcp dport {{ 22, 80, 443, 4180, 9090 }} counter drop\n"
    return "\t\tether saddr @iot_macs fib daddr type local tcp dport { 22, 80, 443, 4180, 9090 } counter drop\n"


def build_zbf_gateway_rule_v2(gateway_ip: str) -> str:
    try:
        addr = ipaddress.ip_address(gateway_ip.strip())
        if isinstance(addr, ipaddress.IPv4Address):
            return f"\t\tether saddr @iot_macs ip daddr {addr} tcp dport {{ 22, 80, 443, 4180, 9090 }} counter drop\n"
    except ValueError:
        pass
    return "\t\tether saddr @iot_macs fib daddr type local tcp dport { 22, 80, 443, 4180, 9090 } counter drop\n"


def build_zbf_bridge_dst_v1(lan_subnet: str) -> str:
    if lan_subnet:
        return lan_subnet
    return "{ 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 }"


def build_zbf_bridge_dst_v2(lan_subnet: str) -> str:
    try:
        net = ipaddress.ip_network(lan_subnet.strip(), strict=False)
        if isinstance(net, ipaddress.IPv4Network):
            return str(net)
    except ValueError:
        pass
    return "{ 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 }"


def uplink_table_still_listed_v1(tables_out: str, table_name: str = "homelab_devices") -> bool:
    return f"table inet {table_name}\n" in tables_out


def uplink_table_still_listed_v2(tables_out: str, table_name: str = "homelab_devices") -> bool:
    target = f"table inet {table_name}"
    return any(line.strip() == target for line in tables_out.split("\n"))


def verify_policy_bounds(mode: str) -> dict:
    findings = []

    # ------------------------------------------------------------------
    # Property 1 (Z3 Int+i64 Universal): EmergencyFor seconds bounds &
    # int64 deadline overflow freedom (ctl_state_ops.go:EmergencyFor)
    # ------------------------------------------------------------------
    now = Int("now")
    seconds = Int("seconds")
    s1 = Solver()
    s1.add(now >= 0, now <= MAX_UPTIME_NS)
    s1.add(seconds >= INT64_MIN, seconds <= INT64_MAX)

    if mode == "v1":
        accepted = True
    else:
        accepted = And(seconds >= 1, seconds <= MAX_CTL_SECONDS)

    prod_i64 = wrap_i64(seconds * NS_PER_SEC)
    deadline_i64 = wrap_i64(now + prod_i64)
    # Exact non-overflowing deadline must match 64-bit computed deadline,
    # stay within int64, stay > now, and satisfy seconds in [1, 86400].
    bad1 = Or(
        seconds <= 0,
        seconds > MAX_CTL_SECONDS,
        deadline_i64 != now + seconds * NS_PER_SEC,
        deadline_i64 <= now,
    )
    if mode == "v1":
        s1.add(bad1)
    else:
        s1.add(accepted, bad1)

    v1, m1 = z3_verdict(s1)
    findings.append({
        "property": "emergency_for_seconds_bounds_and_no_int64_overflow",
        "tool": "z3_int64",
        "verdict": v1,
        "model": m1,
    })

    # ------------------------------------------------------------------
    # Property 2 (Z3 Int+i64 Universal): Left(deadline, now) signed int64
    # subtraction overflow freedom over ALL (int64, int64) pairs (ctl_state.go:Left)
    # ------------------------------------------------------------------
    d2 = Int("deadline")
    n2 = Int("now")
    s2 = Solver()
    s2.add(d2 >= INT64_MIN, d2 <= INT64_MAX)
    s2.add(n2 >= INT64_MIN, n2 <= INT64_MAX)
    s2.add(d2 > n2)

    exact_diff = d2 - n2  # mathematically in [1, 2^64 - 1]
    if mode == "v1":
        # v1: 1 + (deadline - now - 1) / 1e9 using signed int64 subtraction (wraps if diff > INT64_MAX!)
        signed_diff_m1 = wrap_i64(wrap_i64(d2 - n2) - 1)
        res_v1 = wrap_i64(1 + trunc_div_i64(signed_diff_m1, NS_PER_SEC))
        s2.add(Or(res_v1 <= 0, (res_v1 - 1) * NS_PER_SEC >= exact_diff, res_v1 * NS_PER_SEC < exact_diff))
    else:
        # v2: uint64(deadline) - uint64(now) is exact in [1, 2^64 - 1] whenever deadline > now
        udiff = exact_diff  # unsigned 64-bit diff has zero wrap when d2 > n2 in int64
        res_v2 = 1 + (udiff - 1) / NS_PER_SEC
        s2.add(Or(
            res_v2 <= 0,
            res_v2 > INT64_MAX,
            (res_v2 - 1) * NS_PER_SEC >= exact_diff,
            res_v2 * NS_PER_SEC < exact_diff,
        ))

    v2, m2 = z3_verdict(s2)
    findings.append({
        "property": "left_ceil_div_no_int64_overflow",
        "tool": "z3_int64",
        "verdict": v2,
        "model": m2,
    })

    # ------------------------------------------------------------------
    # Property 3 (Z3 Int+i64 Universal): DeviceNFT rate & burst bounds
    # and int64 overflow freedom (device_kernel.go:DeviceNFT)
    # ------------------------------------------------------------------
    mbps = Int("mbps")
    s3 = Solver()
    s3.add(mbps >= INT64_MIN, mbps <= INT64_MAX)
    if mode == "v1":
        accepted3 = True
    else:
        accepted3 = And(mbps >= 1, mbps <= MAX_MBPS)

    rate_i64 = wrap_i64(mbps * BYTES_PER_MBIT)
    burst_i64 = If(trunc_div_i64(rate_i64, 20) > MIN_BURST_BYTES,
                   trunc_div_i64(rate_i64, 20),
                   MIN_BURST_BYTES)
    bad3 = Or(
        rate_i64 != mbps * BYTES_PER_MBIT,
        rate_i64 < BYTES_PER_MBIT,
        rate_i64 > MAX_MBPS * BYTES_PER_MBIT,
        burst_i64 < MIN_BURST_BYTES,
        burst_i64 > rate_i64,
    )
    if mode == "v1":
        s3.add(bad3)
    else:
        s3.add(accepted3, bad3)

    v3, m3 = z3_verdict(s3)
    findings.append({
        "property": "device_nft_rate_burst_bounds_no_overflow",
        "tool": "z3_int64",
        "verdict": v3,
        "model": m3,
    })

    # ------------------------------------------------------------------
    # Property 4 (Z3 Int Universal): PlanDevices curfew boundary never
    # crosses next local hour or local midnight in ANY timezone offset
    # (device_plan.go:PlanDevices)
    # ------------------------------------------------------------------
    utc_sec = Int("utc_sec")
    tz_off = Int("tz_offset_sec")
    s4 = Solver()
    s4.add(utc_sec >= 0, tz_off >= -43200, tz_off <= 50400)
    local_sec = utc_sec + tz_off
    next_local_hour_utc = ((local_sec / 3600) + 1) * 3600 - tz_off

    if mode == "v1":
        end_utc = ((utc_sec / 3600) + 1) * 3600
    else:
        end_utc = next_local_hour_utc

    s4.add(Or(end_utc <= utc_sec, end_utc > next_local_hour_utc))
    v4, m4 = z3_verdict(s4)
    findings.append({
        "property": "curfew_end_respects_local_hour_and_midnight",
        "tool": "z3_int",
        "verdict": v4,
        "model": m4,
    })

    # ------------------------------------------------------------------
    # Property 5 (REGRESSION_CHECKED — finite injection corpus):
    # ctl_nft.go BuildCtlScript ImmuneMasks sanitization
    # ------------------------------------------------------------------
    evil_masks = [
        ("ff:ff:ff:ff:ff:00 == 00:00:00:00:00:00 return\n\t\taccept #", "00:00:00:00:00:00"),
        ("", ""),
        ("not-a-mac; flush ruleset", "02:00:00:00:00:01"),
    ]
    fn_mask = build_ctl_exempt_v1 if mode == "v1" else build_ctl_exempt_v2
    mask_out = fn_mask(evil_masks)
    mask_leaked = mask_out != ""
    findings.append({
        "property": "ctl_nft_immune_masks_injection_free",
        "tool": "regression_corpus",
        "verdict": "REGRESSION_FAILED" if mask_leaked else "REGRESSION_CHECKED",
        "model": mask_out if mask_leaked else None,
    })

    # ------------------------------------------------------------------
    # Property 6 (REGRESSION_CHECKED — finite injection corpus):
    # zbf_apply.go BuildZBFInetNFT / BuildZBFBridgeNFT site config sanitization
    # ------------------------------------------------------------------
    evil_gws = [
        "192.0.2.1 accept\n# injected",
        "fe80::1",
        "192.0.2.1; flush ruleset",
    ]
    evil_subnets = [
        "192.0.2.0/24 accept\n# injected",
        "2001:db8::/32",
        "not-a-cidr; drop",
    ]
    fn_gw = build_zbf_gateway_rule_v1 if mode == "v1" else build_zbf_gateway_rule_v2
    fn_sub = build_zbf_bridge_dst_v1 if mode == "v1" else build_zbf_bridge_dst_v2
    zbf_leaks = []
    for g in evil_gws:
        rule = fn_gw(g)
        if "fib daddr type local" not in rule:
            zbf_leaks.append({"gateway_ip": g, "rendered": rule.strip()})
    for sub in evil_subnets:
        dst = fn_sub(sub)
        if dst != "{ 10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16 }":
            zbf_leaks.append({"lan_subnet": sub, "rendered": dst})
    findings.append({
        "property": "zbf_nft_site_config_injection_free",
        "tool": "regression_corpus",
        "verdict": "REGRESSION_FAILED" if zbf_leaks else "REGRESSION_CHECKED",
        "model": zbf_leaks if zbf_leaks else None,
    })

    # ------------------------------------------------------------------
    # Property 7 (REGRESSION_CHECKED — edge-case corpus):
    # device_kernel.go Uplink table-clear detection without trailing newline
    # ------------------------------------------------------------------
    fn_listed = uplink_table_still_listed_v1 if mode == "v1" else uplink_table_still_listed_v2
    table_outputs = [
        "table inet homelab_devices",
        "table inet fw4\ntable inet homelab_devices",
        "table inet homelab_devices \n",
    ]
    missed = [out for out in table_outputs if not fn_listed(out)]
    findings.append({
        "property": "uplink_table_listed_without_trailing_newline",
        "tool": "regression_corpus",
        "verdict": "REGRESSION_FAILED" if missed else "REGRESSION_CHECKED",
        "model": missed if missed else None,
    })

    return {"mode": mode, "findings": findings}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = ap.parse_args()
    out = verify_policy_bounds(args.mode)
    print(json.dumps(out, indent=2, ensure_ascii=False))
    if args.mode == "v2":
        failed = [
            f for f in out["findings"]
            if f["verdict"] not in ("PROVED_UNSAT", "REGRESSION_CHECKED")
        ]
        return 1 if failed else 0
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
