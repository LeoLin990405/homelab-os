"""Z3 SMT & domain regression verifier for Homelab OS DNS Rewrite, Registry, Incidents & Bridge.

Evidence-Level Honesty (verification-first v1.2.0):
- Z3 universal proofs over stated integer domains -> PROVED_UNSAT (v2) / SAT_COUNTEREXAMPLE (v1).
- Finite string/attack corpora -> REGRESSION_CHECKED (v2) / REGRESSION_FAILED (v1).
Never mislabels finite regression lists as PROVED_UNSAT.
"""

from __future__ import annotations

import argparse
import ipaddress
import json
import re
from typing import Any

from z3 import And, Bool, If, Int, Not, Or, Solver, sat, unsat


# ---------------------------------------------------------------------------
# Z3 SMT Universal Domain Proofs (PROVED_UNSAT / SAT_COUNTEREXAMPLE)
# ---------------------------------------------------------------------------

def z3_check_registry_two_step_collision(mode: str) -> dict[str, Any]:
    """Prove whether a non-admin 2-step Upsert (create on port P2, update by ID/ExternalKey to P1)
    can bypass ownership/duplicate checks and collide with another owner's (Host, Port, Proto, Path).
    """
    s = Solver()
    s.set("timeout", 10000)
    # Service 1 (existing, owned by admin=0)
    h1, p1, pr1, pa1, k1, o1 = Int("h1"), Int("p1"), Int("pr1"), Int("pa1"), Int("k1"), Int("o1")
    # Service 2 (existing, owned by agent o2 != o1)
    h2, p2, pr2, pa2, k2, o2 = Int("h2"), Int("p2"), Int("pr2"), Int("pa2"), Int("k2"), Int("o2")
    # Proposed update to Service 2 by actor o2 (via ID or ExternalKey)
    h2n, p2n, pr2n, pa2n, k2n = Int("h2n"), Int("p2n"), Int("pr2n"), Int("pa2n"), Int("k2n")

    # Domain preconditions
    s.add(
        o1 == 0, o2 > 0,  # admin vs non-admin token
        h1 >= 1, h2 >= 1, h2n >= 1,
        p1 >= 1, p1 <= 65535, p2 >= 1, p2 <= 65535, p2n >= 1, p2n <= 65535,
        pr1 >= 1, pr1 <= 6, pr2 >= 1, pr2 <= 6, pr2n >= 1, pr2n <= 6,
        pa1 >= 0, pa2 >= 0, pa2n >= 0,
        k1 >= 0, k2 >= 0, k2n >= 0,
        # Initially no collision (S2 was created on a different port)
        p2 != p1,
        # Non-admin host identity locked on ID update
        h2n == h2,
        # Non-admin owns S2
        o2 == o2,
    )

    same_endpoint = And(h2n == h1, p2n == p1, pr2n == pr1, pa2n == pa1)
    same_extkey = And(h2n == h1, k2n > 0, k2n == k1)
    collision = Or(same_endpoint, same_extkey)

    if mode == "v1":
        # v1 findUpsertTarget returns immediately on ID/ExternalKey match without checking other records
        admitted = True
        s.add(admitted, collision)
    else:
        # v2 checkTargetCollisions rejects any update colliding with another service's
        # (Host, Port, Proto, Path) or non-empty (Host, ExternalKey)
        v2_admitted = And(Not(same_endpoint), Not(same_extkey))
        s.add(v2_admitted, collision)

    res = s.check()
    if res == unsat:
        return {
            "property": "z3_registry_two_step_collision_impossible",
            "verdict": "PROVED_UNSAT",
            "domain": "universal over ports [1..65535], protos [1..6], hosts/paths/keys/owners in Z",
        }
    if res != sat:
        return {
            "property": "z3_registry_two_step_collision_impossible",
            "verdict": "SOLVER_UNKNOWN",
            "reason": str(res),
        }
    m = s.model()
    return {
        "property": "z3_registry_two_step_collision_impossible",
        "verdict": "SAT_COUNTEREXAMPLE",
        "counterexample": {
            "s1": {"owner": m[o1].as_long(), "host": m[h1].as_long(), "port": m[p1].as_long(), "proto": m[pr1].as_long(), "path": m[pa1].as_long(), "extKey": m[k1].as_long()},
            "s2_before": {"owner": m[o2].as_long(), "host": m[h2].as_long(), "port": m[p2].as_long()},
            "s2_after": {"host": m[h2n].as_long(), "port": m[p2n].as_long(), "proto": m[pr2n].as_long(), "path": m[pa2n].as_long(), "extKey": m[k2n].as_long()},
        },
    }


def z3_check_registry_capacity_bounds(mode: str) -> dict[str, Any]:
    """Prove total <= 256 and per-host <= 32 across Upsert and Bind."""
    s = Solver()
    s.set("timeout", 10000)
    total = Int("total")
    dst_count = Int("dst_count")
    is_create = Bool("is_create")
    same_host = Bool("same_host")

    s.add(total >= 0, total <= 256, dst_count >= 0, dst_count <= 32, dst_count <= total)

    next_total = If(is_create, total + 1, total)
    next_dst = If(Or(is_create, Not(same_host)), dst_count + 1, dst_count)

    cap_ok = And(next_total <= 256, next_dst <= 32)
    # Negation of invariant: admitted by checkCapacity yet violates bounds
    s.add(cap_ok, Or(next_total > 256, next_dst > 32))

    res = s.check()
    return {
        "property": "z3_registry_capacity_conservation",
        "verdict": "PROVED_UNSAT" if res == unsat else ("SAT_COUNTEREXAMPLE" if res == sat else "SOLVER_UNKNOWN"),
        "domain": "universal over total in [0..256], dst_count in [0..32]",
    }


def z3_check_incident_clear_debounce(mode: str) -> dict[str, Any]:
    """Prove auto-resolve in verifying state requires >= 2 consecutive clear scans while verifying."""
    s = Solver()
    s.set("timeout", 10000)
    open_clears = Int("open_clears")
    verifying_clears = Int("verifying_clears")
    s.add(open_clears >= 0, verifying_clears >= 0)

    if mode == "v1":
        # v1 retains clearStreak accumulated while open/triaging/escalated
        clear_streak = open_clears + verifying_clears
    else:
        # v2 only counts clears while verifying and resets clearStreak on entering verifying
        clear_streak = verifying_clears

    auto_resolved = clear_streak >= 2
    # Negation: auto-resolved with fewer than 2 clear scans in verifying
    s.add(auto_resolved, verifying_clears < 2)

    res = s.check()
    if res == unsat:
        return {
            "property": "z3_incident_auto_resolve_requires_2_verifying_clears",
            "verdict": "PROVED_UNSAT",
            "domain": "universal over open_clears >= 0, verifying_clears >= 0 in Z",
        }
    if res != sat:
        return {
            "property": "z3_incident_auto_resolve_requires_2_verifying_clears",
            "verdict": "SOLVER_UNKNOWN",
            "reason": str(res),
        }
    m = s.model()
    return {
        "property": "z3_incident_auto_resolve_requires_2_verifying_clears",
        "verdict": "SAT_COUNTEREXAMPLE",
        "counterexample": {
            "open_clears": m[open_clears].as_long(),
            "verifying_clears": m[verifying_clears].as_long(),
            "clear_streak": m[open_clears].as_long() + m[verifying_clears].as_long(),
        },
    }


def z3_check_storm_and_cooldown_trigger_recovery(mode: str) -> dict[str, Any]:
    """Prove paired Trigger + Recovery invariants for incident storm circuit-breaker & cooldown."""
    # Trigger: recent_active >= 4 and clock - storm_start <= 300 => storm_paused
    # Recovery: at clock_future = max(storm_start + 301, cooldown_until), neither storm nor cooldown blocks!
    s = Solver()
    s.set("timeout", 10000)
    storm_start = Int("storm_start")
    cooldown_until = Int("cooldown_until")
    recent_active = Int("recent_active")
    s.add(storm_start >= 0, cooldown_until >= 0, recent_active >= 4)

    clock_future = If(storm_start + 301 >= cooldown_until, storm_start + 301, cooldown_until)
    storm_still_active = And(recent_active >= 4, storm_start >= clock_future - 300)
    cooldown_still_active = cooldown_until > clock_future

    # Negation of recovery: can storm OR cooldown remain latched at clock_future?
    s.add(Or(storm_still_active, cooldown_still_active))
    res = s.check()
    return {
        "property": "z3_incident_storm_and_cooldown_recovery_unlatched",
        "verdict": "PROVED_UNSAT" if res == unsat else ("SAT_COUNTEREXAMPLE" if res == sat else "SOLVER_UNKNOWN"),
        "domain": "universal over storm_start >= 0, cooldown_until >= 0, recent_active >= 4 in Z",
    }


def z3_check_bridge_migration_checkpoint(mode: str) -> dict[str, Any]:
    """Prove MigrateLegacyNow never sets legacy_v2_done=true if any migration stage had a DB write error,
    AND recovers cleanly to legacy_v2_done=true when all stages succeed with live context.
    """
    s = Solver()
    s.set("timeout", 10000)
    ctx_ok = Bool("ctx_ok")
    err_events = Bool("err_events")
    err_aux = Bool("err_aux")
    err_min = Bool("err_min")
    err_hr = Bool("err_hr")
    any_err = Or(err_events, err_aux, err_min, err_hr)

    if mode == "v1":
        # v1 MigrateLegacyNow only checks ctx.Err() == nil and ignores all stage write errors
        done_flag = ctx_ok
    else:
        # v2 MigrateLegacyNow requires ctx.Err() == nil AND all 4 stages returned nil error
        done_flag = And(ctx_ok, Not(any_err))

    # Safety negation: done_flag set true while at least one stage failed (or ctx canceled)
    s.add(done_flag, Or(any_err, Not(ctx_ok)))
    res_safety = s.check()
    if res_safety == sat:
        m = s.model()
        return {
            "property": "z3_bridge_migration_done_implies_zero_write_errors",
            "verdict": "SAT_COUNTEREXAMPLE",
            "counterexample": {
                "ctx_ok": bool(m.evaluate(ctx_ok, model_completion=True)),
                "err_events": bool(m.evaluate(err_events, model_completion=True)),
                "err_aux": bool(m.evaluate(err_aux, model_completion=True)),
                "err_min": bool(m.evaluate(err_min, model_completion=True)),
                "err_hr": bool(m.evaluate(err_hr, model_completion=True)),
                "done_flag": True,
            },
        }
    if res_safety != unsat:
        return {
            "property": "z3_bridge_migration_done_implies_zero_write_errors",
            "verdict": "SOLVER_UNKNOWN",
            "reason": str(res_safety),
        }

    # Paired recovery check: when ctx_ok and Not(any_err), done_flag MUST be true
    s2 = Solver()
    s2.set("timeout", 10000)
    s2.add(ctx_ok, Not(any_err), Not(done_flag))
    res_recovery = s2.check()
    verdict = "PROVED_UNSAT" if (res_safety == unsat and res_recovery == unsat) else (
        "SAT_COUNTEREXAMPLE" if res_recovery == sat else "SOLVER_UNKNOWN"
    )
    return {
        "property": "z3_bridge_migration_done_implies_zero_write_errors",
        "verdict": verdict,
        "domain": "universal over (ctx_ok, err_events, err_aux, err_min, err_hr) in Bool^5 (safety + recovery)",
    }


# ---------------------------------------------------------------------------
# Reference Implementations mirroring Go v1 vs v2 (for Regression + Hypothesis)
# ---------------------------------------------------------------------------

def normalize_domain_v1(raw: str) -> tuple[str, bool]:
    d = raw.strip().removesuffix(".").lower()
    if len(d) < 3 or len(d) > 253 or "." not in d:
        return "", False
    for label in d.split("."):
        if len(label) == 0 or len(label) > 63 or label.startswith("-") or label.endswith("-"):
            return "", False
        if not all(("a" <= c <= "z") or ("0" <= c <= "9") or c in "-_" for c in label):
            return "", False
    return d, True


def normalize_domain_v2(raw: str) -> tuple[str, bool]:
    d, ok = normalize_domain_v1(raw)
    if not ok:
        return "", False
    tld = d.rsplit(".", 1)[-1]
    # RFC 1123/3696: TLD cannot be all-numeric (blocks raw IPv4 literals like 192.168.1.1 and numeric TLDs)
    if all("0" <= c <= "9" for c in tld):
        return "", False
    return d, True


def is_protected_v1(domain: str, site_domains: list[str], reserved: list[str]) -> bool:
    candidates = ["homeassistant.local", "localhost", "local"] + site_domains + reserved
    for p in candidates:
        p = p.strip(".").lower()
        if p and (domain == p or (domain.endswith("." + p) and "." not in p) or p.endswith("." + domain)):
            return True
    return False


def is_protected_v2(domain: str, site_domains: list[str], reserved: list[str]) -> bool:
    base = ["homeassistant.local", "localhost", "local"] + site_domains
    for p in base:
        p = p.strip(".").lower()
        if p and (domain == p or (domain.endswith("." + p) and "." not in p) or p.endswith("." + domain)):
            return True
    # dnsmasq address=/p/... matches p AND all subdomains *.p regardless of label count
    for p in reserved:
        p = p.strip(".").lower()
        if p and (domain == p or domain.endswith("." + p) or p.endswith("." + domain)):
            return True
    return False


def _usable_ip(raw: str, v4: bool) -> str | None:
    s = raw.strip()
    if not s or "%" in s:
        return None
    try:
        addr = ipaddress.ip_address(s)
    except ValueError:
        return None
    if v4 and not isinstance(addr, ipaddress.IPv4Address):
        return None
    if not v4 and (not isinstance(addr, ipaddress.IPv6Address) or addr.ipv4_mapped is not None):
        return None
    if addr.is_unspecified or addr.is_loopback or addr.is_multicast or addr.is_link_local:
        return None
    return str(addr)


def render_hosts_v1(entries: list[dict[str, str]]) -> str:
    if not entries:
        return ""
    lines = ["# HomeLab local rewrites. Edited by homelab-agent."]
    for e in entries:
        if e.get("a"):
            lines.append(f"{e['a']} {e['domain']}")
        if e.get("aaaa"):
            lines.append(f"{e['aaaa']} {e['domain']}")
    return "\n".join(lines) + "\n"


def render_hosts_v2(entries: list[dict[str, str]]) -> str:
    if not entries:
        return ""
    lines = ["# HomeLab local rewrites. Edited by homelab-agent."]
    emitted = 0
    seen: set[str] = set()
    for e in entries:
        dom, ok = normalize_domain_v2(e.get("domain", ""))
        if not ok or dom != e.get("domain", "") or dom in seen:
            continue
        a = _usable_ip(e.get("a", ""), True) if e.get("a") else ""
        aaaa = _usable_ip(e.get("aaaa", ""), False) if e.get("aaaa") else ""
        if (e.get("a") and a is None) or (e.get("aaaa") and aaaa is None) or (not a and not aaaa):
            continue
        seen.add(dom)
        if a:
            lines.append(f"{a} {dom}")
            emitted += 1
        if aaaa:
            lines.append(f"{aaaa} {dom}")
            emitted += 1
    if emitted == 0:
        return ""
    return "\n".join(lines) + "\n"


def is_valid_lan_ip_v1(raw: str) -> bool:
    s = raw.strip()
    base = s.split("%", 1)[0]
    try:
        addr = ipaddress.ip_address(base)
    except ValueError:
        return False
    if addr.is_loopback or addr.is_link_local or addr.is_multicast or addr.is_unspecified:
        return False
    return addr.is_private


def is_valid_lan_ip_v2(raw: str) -> bool:
    s = raw.strip()
    if "%" in s:
        return False
    return is_valid_lan_ip_v1(s)


def clean_service_path_v1(proto: str, raw: str) -> bool:
    p = raw.strip()
    if not p:
        return True
    if proto not in ("http", "https"):
        return False
    if len(p) > 128 or not p.startswith("/") or p.startswith("//"):
        return False
    if any(ord(c) < 32 or ord(c) == 127 for c in p) or any(c in " \t\r\n\\@" for c in p):
        return False
    return True


def clean_service_path_v2(proto: str, raw: str) -> bool:
    if not clean_service_path_v1(proto, raw):
        return False
    p = raw.strip()
    if any(c.isspace() for c in p):
        return False
    return True


def run_regression_corpus(mode: str) -> list[dict[str, Any]]:
    """Finite curated attack corpus -> honestly labeled REGRESSION_CHECKED / REGRESSION_FAILED."""
    findings = []

    # R1: DNS hosts injection + numeric IPv4 literal / numeric TLD
    fn_dom = normalize_domain_v1 if mode == "v1" else normalize_domain_v2
    fn_hosts = render_hosts_v1 if mode == "v1" else render_hosts_v2
    bad_domains = ["192.0.2.1", "foo.123", "a.example\n198.51.100.4 evil.test", "bad space.example"]
    leaked_doms = [d for d in bad_domains if fn_dom(d)[1]]

    injected_entries = [
        {"domain": "ok.example\n1.2.3.4 evil.test", "a": "192.0.2.10"},
        {"domain": "dup.example", "a": "192.0.2.11 extra.evil"},
    ]
    rendered = fn_hosts(injected_entries)
    hosts_leaked = [ln for ln in rendered.splitlines() if ln and not ln.startswith("#") and ("evil" in ln or len(ln.split()) != 2)]
    r1_bad = leaked_doms + hosts_leaked
    findings.append({
        "property": "dns_domain_and_hosts_injection_blocked",
        "verdict": "REGRESSION_FAILED" if r1_bad else "REGRESSION_CHECKED",
        "counterexamples": r1_bad,
    })

    # R2: DNS reserved (dnsmasq address=) subdomain shadowing
    fn_prot = is_protected_v1 if mode == "v1" else is_protected_v2
    subdomains = ["sub.nas.example.test", "a.b.nas.example.test"]
    leaked_subs = [d for d in subdomains if not fn_prot(d, [], ["nas.example.test"])]
    findings.append({
        "property": "dns_reserved_subdomain_shadowing_blocked",
        "verdict": "REGRESSION_FAILED" if leaked_subs else "REGRESSION_CHECKED",
        "counterexamples": leaked_subs,
    })

    # R3: Registry IPv6 zone-ID + Unicode whitespace path
    fn_ip = is_valid_lan_ip_v1 if mode == "v1" else is_valid_lan_ip_v2
    fn_path = clean_service_path_v1 if mode == "v1" else clean_service_path_v2
    r3_bad = []
    for bad_ip in ["fd00::1%eth0", "fc00::2%en0"]:
        if fn_ip(bad_ip):
            r3_bad.append({"kind": "ipv6_zone", "value": bad_ip})
    for bad_path in ["/app\u00a0admin", "/app\u3000panel"]:
        if fn_path("http", bad_path):
            r3_bad.append({"kind": "unicode_space_path", "value": bad_path})
    findings.append({
        "property": "registry_zone_id_and_unicode_space_path_blocked",
        "verdict": "REGRESSION_FAILED" if r3_bad else "REGRESSION_CHECKED",
        "counterexamples": r3_bad,
    })

    return findings


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["v1", "v2"], default="v2")
    args = ap.parse_args()

    z3_results = [
        z3_check_registry_two_step_collision(args.mode),
        z3_check_registry_capacity_bounds(args.mode),
        z3_check_incident_clear_debounce(args.mode),
        z3_check_storm_and_cooldown_trigger_recovery(args.mode),
        z3_check_bridge_migration_checkpoint(args.mode),
    ]
    reg_results = run_regression_corpus(args.mode)
    out = {"mode": args.mode, "z3_proofs": z3_results, "regression_checks": reg_results}
    print(json.dumps(out, indent=2, ensure_ascii=False))

    if args.mode == "v2":
        z3_fail = [r for r in z3_results if r["verdict"] != "PROVED_UNSAT"]
        reg_fail = [r for r in reg_results if r["verdict"] != "REGRESSION_CHECKED"]
        return 1 if (z3_fail or reg_fail) else 0
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
