#!/usr/bin/env python3
"""
Homelab Zero-Trust Security Posture Auditor (`homelab-security-audit`).

Continuously verifies defense-in-depth posture across:
  - 4 OpenWrt/iStoreOS routers (`n100`, `datang-direct`, `r4s-direct`, `r6s`) + `ap-main`
  - 7 VPS nodes (`vps-bwg`, `vps-gcp`, `vps-hostodo`, `vps-racknerd`,
                 `vps-siyuan-sj01`, `vps-siyuan-fl01`, `vps-kimi`)

Checks:
  1. Routers: WAN input/forward == DROP, drop_invalid == 1, Dropbear PasswordAuth == off,
     UPnP disabled, rebind_protection == 1, R6S zero ttyd/Samba/NFS exposure,
     N100 bidirectional isolation (LabNet 192.168.101.0/24 <-> FamilyNet 192.168.100.0/24),
     N100 high-risk outbound egress block, N100 transparent DNS capture + AdGuardHome SafeBrowsing.
  2. VPSes: Host firewall active (UFW or firewalld), ZERO public 22/tcp allowed,
     tailscale0 interface trusted/allowed, SSH PasswordAuthentication == no.
  3. On any regression (when `--report-incidents` is set), submits a structured alert
     directly into Homelab OS `IncidentBus` (`homelab_incident_report`) so Orca Super-Agent
     Watchdog picks it up immediately.
"""

from __future__ import annotations

import argparse
import json
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor, as_completed
from pathlib import Path
from typing import Any

SCRIPT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPT_DIR))

from homelab_test_offload import HomelabMCPClient, load_mcp_credentials  # noqa: E402

ROUTERS = ["n100", "datang-direct", "r4s-direct", "r6s"]
VPSES = ["vps-bwg", "vps-gcp", "vps-hostodo", "vps-racknerd", "vps-siyuan-sj01", "vps-siyuan-fl01", "vps-kimi"]


def ssh_run(host: str, script: str, timeout: int = 12) -> tuple[int, str]:
    try:
        proc = subprocess.run(
            ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=6", host, script],
            capture_output=True,
            text=True,
            encoding="utf-8",
            errors="replace",
            timeout=timeout,
        )
        return proc.returncode, ((proc.stdout or "") + "\n" + (proc.stderr or "")).strip()
    except Exception as exc:
        return 1, str(exc)


def audit_router(host: str) -> dict[str, Any]:
    cmd = r'''
echo "WAN_IN=$(uci -q get firewall.@zone[1].input)"
echo "WAN_FWD=$(uci -q get firewall.@zone[1].forward)"
echo "DROP_INV=$(uci -q get firewall.@defaults[0].drop_invalid)"
echo "PASS_AUTH=$(uci -q get dropbear.main.PasswordAuth)"
echo "UPNP=$(uci -q get upnpd.config.enabled)"
echo "REBIND=$(uci -q get dhcp.@dnsmasq[0].rebind_protection)"
echo "ISOLATE=$(uci -q get firewall.isolate_family_net.target)"
echo "EGRESS=$(uci -q get firewall.ai_egress_guard.target)"
echo "FORCEDNS=$(uci -q get firewall.force_lan_dns.target)"
echo "SAFEBROWSE=$(grep -E '^  safebrowsing_enabled:' /etc/adguardhome.yaml 2>/dev/null | awk '{print $2}')"
echo "EXPOSED=$( (ss -tlnp 2>/dev/null || netstat -tlnp 2>/dev/null) | grep -E ':7681 |:445 |:139 |:2049 ' | wc -l)"
'''
    rc, out = ssh_run(host, cmd)
    if rc != 0:
        return {"host": host, "kind": "router", "ok": False, "findings": [f"SSH unreachable: {out[:160]}"]}
    kv: dict[str, str] = {}
    for ln in out.splitlines():
        if "=" in ln:
            k, v = ln.split("=", 1)
            kv[k.strip()] = v.strip()
    findings: list[str] = []
    if kv.get("WAN_IN") != "DROP":
        findings.append(f"WAN input is {kv.get('WAN_IN')!r} (expected DROP)")
    if kv.get("WAN_FWD") != "DROP":
        findings.append(f"WAN forward is {kv.get('WAN_FWD')!r} (expected DROP)")
    if kv.get("DROP_INV") != "1":
        findings.append("firewall drop_invalid != 1")
    if kv.get("PASS_AUTH") != "off":
        findings.append(f"Dropbear PasswordAuth={kv.get('PASS_AUTH')!r}")
    if kv.get("UPNP") not in ("0", ""):
        findings.append(f"UPnP enabled={kv.get('UPNP')!r}")
    if kv.get("REBIND") != "1":
        findings.append("dnsmasq rebind_protection != 1")
    if host == "r6s" and int(kv.get("EXPOSED") or "0") > 0:
        findings.append(f"R6S still exposes {kv.get('EXPOSED')} ttyd/Samba/NFS port(s)")
    if host == "n100":
        if kv.get("ISOLATE") != "REJECT":
            findings.append("N100 missing LabNet <-> FamilyNet isolation rule")
        if kv.get("EGRESS") != "REJECT":
            findings.append("N100 missing high-risk outbound egress block")
        if kv.get("FORCEDNS") != "DNAT":
            findings.append("N100 missing transparent LAN DNS capture")
        if kv.get("SAFEBROWSE") != "true":
            findings.append("N100 AdGuardHome SafeBrowsing disabled")
    return {"host": host, "kind": "router", "ok": len(findings) == 0, "findings": findings, "metrics": kv}


def audit_vps(host: str) -> dict[str, Any]:
    cmd = r'''
export PATH="/usr/sbin:/sbin:$PATH"
SUDO=""; [ "$(id -u)" != "0" ] && SUDO="sudo -n"
if command -v firewall-cmd >/dev/null 2>&1 && $SUDO firewall-cmd --state >/dev/null 2>&1; then
  echo "FW_TYPE=firewalld"
  echo "FW_ACTIVE=yes"
  PORTS=$($SUDO firewall-cmd --list-ports 2>/dev/null)
  echo "FW_PORTS=$PORTS"
  echo "PUB_SSH=$(echo "$PORTS" | grep -qw '22/tcp' && echo yes || echo no)"
  echo "TS_TRUST=$($SUDO firewall-cmd --zone=trusted --list-interfaces 2>/dev/null | grep -qw tailscale0 && echo yes || echo no)"
elif command -v ufw >/dev/null 2>&1; then
  ST=$($SUDO ufw status 2>/dev/null)
  echo "FW_TYPE=ufw"
  echo "FW_ACTIVE=$(echo "$ST" | grep -q 'Status: active' && echo yes || echo no)"
  echo "PUB_SSH=$(echo "$ST" | grep -E '^22(/tcp)?[[:space:]]+ALLOW[[:space:]]+Anywhere' >/dev/null && echo yes || echo no)"
  echo "TS_TRUST=$(echo "$ST" | grep -q 'on tailscale0.*ALLOW' && echo yes || echo no)"
else
  echo "FW_TYPE=none"
  echo "FW_ACTIVE=no"
  echo "PUB_SSH=unknown"
  echo "TS_TRUST=no"
fi
PASS_NO=$($SUDO sshd -T 2>/dev/null | awk '$1=="passwordauthentication"{print $2}' | head -n1)
echo "SSH_PASS=$PASS_NO"
'''
    rc, out = ssh_run(host, cmd, timeout=14)
    if rc != 0:
        return {"host": host, "kind": "vps", "ok": False, "findings": [f"SSH unreachable: {out[:160]}"]}
    kv: dict[str, str] = {}
    for ln in out.splitlines():
        if "=" in ln:
            k, v = ln.split("=", 1)
            kv[k.strip()] = v.strip()
    findings: list[str] = []
    if kv.get("FW_ACTIVE") != "yes":
        findings.append(f"Host firewall inactive ({kv.get('FW_TYPE')})")
    if kv.get("PUB_SSH") != "no":
        findings.append(f"Public SSH 22/tcp still open (PUB_SSH={kv.get('PUB_SSH')})")
    if kv.get("TS_TRUST") != "yes":
        findings.append("tailscale0 interface not explicitly allowed in firewall")
    if kv.get("SSH_PASS") != "no":
        findings.append(f"sshd PasswordAuthentication={kv.get('SSH_PASS')!r}")
    return {"host": host, "kind": "vps", "ok": len(findings) == 0, "findings": findings, "metrics": kv}


def main() -> int:
    p = argparse.ArgumentParser(description="Audit Homelab 4 routers + 7 VPS zero-trust security posture")
    p.add_argument("--json", action="store_true", help="Output JSON report")
    p.add_argument("--report-incidents", action="store_true", help="Report findings to Homelab OS IncidentBus")
    args = p.parse_args()

    results: list[dict[str, Any]] = []
    with ThreadPoolExecutor(max_workers=8) as pool:
        futs = [pool.submit(audit_router, h) for h in ROUTERS] + [pool.submit(audit_vps, v) for v in VPSES]
        for f in as_completed(futs):
            results.append(f.result())
    order = {h: i for i, h in enumerate(ROUTERS + VPSES)}
    results.sort(key=lambda r: order.get(r["host"], 999))

    passed = sum(1 for r in results if r["ok"])
    failed = [r for r in results if not r["ok"]]

    if args.report_incidents and failed:
        try:
            url, tok = load_mcp_credentials()
            client = HomelabMCPClient(url, tok)
            for item in failed:
                client.call_tool("homelab_incident_report", {
                    "fingerprint": f"sec_posture:{item['host']}",
                    "severity": "critical" if item["kind"] == "vps" else "warn",
                    "category": "security",
                    "nodeId": item["host"],
                    "title": f"安全基线偏移：{item['host']}",
                    "summary": "; ".join(item["findings"])[:240],
                    "cause": "; ".join(item["findings"])[:400],
                })
        except Exception as exc:
            print(f"[SEC-AUDIT] WARN: failed to report incidents: {exc}", file=sys.stderr)

    if args.json:
        print(json.dumps({"passed": passed, "total": len(results), "results": results}, ensure_ascii=False, indent=2))
    else:
        print(f"Homelab Security Posture: {passed}/{len(results)} nodes PASS")
        for r in results:
            mark = "PASS" if r["ok"] else "FAIL"
            detail = "OK" if r["ok"] else "; ".join(r["findings"])
            print(f"  [{mark}] {r['host']:16s} ({r['kind']:6s}) -> {detail}")
    return 0 if not failed else 1


if __name__ == "__main__":
    raise SystemExit(main())
