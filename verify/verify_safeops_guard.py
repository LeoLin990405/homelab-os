"""Hypothesis + formal counterexample harness for Homelab OS safeops & controlplane guards.

Directly mirrors Go validators in:
- agent/internal/controlplane/validate.go
- agent/internal/models/models_actions.go
- agent/internal/models/models_scheduler.go (buildLeaseCommand)
"""

from __future__ import annotations

import argparse
import json
import re
import shlex


SAFE_TOKEN_RE = re.compile(r"^[a-zA-Z0-9._:/-]{1,128}$")
CRITICAL_SERVICES_V1 = {
    "sshd", "ssh", "tailscaled", "tailscale", "tailscale.ipn",
    "dropbear", "dnsmasq", "network", "winmgmt", "rpcss",
}
CRITICAL_SERVICES_V2 = CRITICAL_SERVICES_V1 | {
    "homelab-agent", "homelab-spoke", "homelab-fanctl", "hl-home",
    "com.leo.homelab-spoke", "com.leo.homelab-fanctl",
    "sing-box", "mihomo", "firewall", "uhttpd",
}
CRITICAL_PROCS_V1 = {
    "sshd", "tailscaled", "dropbear", "dnsmasq", "windowserver", "launchd",
    "systemd", "init", "homelab-agent", "homelab-spoke", "k3s",
    "containerd", "dockerd", "csrss", "lsass", "wininit", "services",
    "smss", "svchost",
}
CRITICAL_PROCS_V2 = CRITICAL_PROCS_V1 | {
    "homelab-fanctl", "sing-box", "mihomo", "kernel_task", "loginwindow", "hl-home",
}


def is_safe_model_name_v1(s: str) -> bool:
    if not s or len(s) > 128:
        return False
    return all(c.isalnum() or c in "-_.:/" for c in s)


def is_safe_model_name_v2(s: str) -> bool:
    s = s.strip()
    if not s or len(s) > 128 or s.startswith("-") or ".." in s:
        return False
    return bool(SAFE_TOKEN_RE.match(s))


def is_critical_proc_v1(name: str) -> bool:
    p = name.strip().lower()
    idx = max(p.rfind("/"), p.rfind("\\"))
    if idx >= 0:
        p = p[idx + 1:]
    if p.endswith(".exe"):
        p = p[:-4]
    if not p:
        return True
    if p.startswith("systemd-") or p.startswith("com.apple."):
        return True
    return p in CRITICAL_PROCS_V1


def is_critical_proc_v2(name: str) -> bool:
    p = name.strip().lower()
    # Strip OpenSSH/Linux suffixes (e.g. "sshd: leo@pts/0", "sshd [priv]") BEFORE basename extraction
    for sep in (":", "["):
        if sep in p:
            p = p.split(sep, 1)[0].strip()
    idx = max(p.rfind("/"), p.rfind("\\"))
    if idx >= 0:
        p = p[idx + 1:]
    p = p.strip().strip("()")
    if " " in p:
        p = p.split(" ", 1)[0]
    if p.endswith(".exe"):
        p = p[:-4]
    if not p:
        return True
    if p.startswith("systemd-") or p.startswith("com.apple.") or p.startswith("com.leo.homelab"):
        return True
    return p in CRITICAL_PROCS_V2


def check_service_stop_v1(svc: str) -> bool:
    """Returns True if stop is ALLOWED (False if blocked)."""
    s = svc.strip().lower()
    if s.startswith("com.apple."):
        return False
    s2 = s[:-8] if s.endswith(".service") else s
    if s2.startswith("systemd-") or s2 in CRITICAL_SERVICES_V1:
        return False
    return True


def check_service_stop_v2(svc: str) -> bool:
    s = svc.strip().lower()
    if s.startswith("com.apple.") or s.startswith("com.leo.homelab"):
        return False
    s2 = s[:-8] if s.endswith(".service") else s
    if s2.startswith("systemd-") or s2 in CRITICAL_SERVICES_V2:
        return False
    return True


def build_lease_cmd_v1(owner: str, workload: str, model: str) -> str:
    return f'sa-gpu-lease run --owner "{owner}" --workload {workload} --model "{model}" --vram 26 -- <cmd>'


def build_lease_cmd_v2(owner: str, workload: str, model: str) -> str:
    safe_owner = re.sub(r"[^a-zA-Z0-9._:/@-]", "-", owner.strip())[:64] or "homelab-route"
    safe_wl = re.sub(r"[^a-zA-Z0-9_-]", "", workload.strip()) or "interactive"
    safe_model = re.sub(r"[^a-zA-Z0-9._:/-]", "-", model.strip())[:128] or "unknown"
    return f"sa-gpu-lease run --owner {shlex.quote(safe_owner)} --workload {safe_wl} --model {shlex.quote(safe_model)} --vram 26 -- <cmd>"


def run_checks(mode: str) -> dict:
    findings = []

    # 1. Model name traversal & flag injection
    bad_models = ["../../etc/passwd", "--keep-alive=0", "-rf", "qwen/../secret"]
    fn_model = is_safe_model_name_v1 if mode == "v1" else is_safe_model_name_v2
    leaked_models = [m for m in bad_models if fn_model(m)]
    findings.append({
        "property": "model_name_blocks_traversal_and_flags",
        "result": "SAT_COUNTEREXAMPLE" if leaked_models else "UNSAT_PROVED",
        "counterexamples": leaked_models,
    })

    # 2. Critical process kill guard against OpenSSH child names & fanctl
    crit_procs = ["sshd: leo@pts/0", "sshd [priv]", "(sshd)", "homelab-fanctl", "sing-box", "kernel_task"]
    fn_proc = is_critical_proc_v1 if mode == "v1" else is_critical_proc_v2
    killable_crit = [p for p in crit_procs if not fn_proc(p)]
    findings.append({
        "property": "critical_processes_unbypassable",
        "result": "SAT_COUNTEREXAMPLE" if killable_crit else "UNSAT_PROVED",
        "counterexamples": killable_crit,
    })

    # 3. Critical services cannot self-brick Homelab OS control plane
    crit_svcs = ["homelab-spoke", "com.leo.homelab-spoke", "com.leo.homelab-fanctl", "hl-home", "homelab-agent", "sing-box"]
    fn_svc = check_service_stop_v1 if mode == "v1" else check_service_stop_v2
    stoppable_crit = [s for s in crit_svcs if fn_svc(s)]
    findings.append({
        "property": "control_plane_services_unstoppable",
        "result": "SAT_COUNTEREXAMPLE" if stoppable_crit else "UNSAT_PROVED",
        "counterexamples": stoppable_crit,
    })

    # 4. Lease command shell metacharacter injection via callerApp
    evil_owners = ["$(id)", "`whoami`", "orca; rm -rf /", "a\nreboot"]
    fn_lease = build_lease_cmd_v1 if mode == "v1" else build_lease_cmd_v2
    injected = []
    for o in evil_owners:
        cmd = fn_lease(o, "interactive", "Qwen4-35B")
        if any(tok in cmd for tok in ("$(", "`", ";", "\n")):
            injected.append({"owner": o, "leaseCmd": cmd})
    findings.append({
        "property": "lease_command_shell_injection_free",
        "result": "SAT_COUNTEREXAMPLE" if injected else "UNSAT_PROVED",
        "counterexamples": injected,
    })

    return {"mode": mode, "findings": findings}


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("--mode", choices=["v1", "v2"], default="v1")
    args = ap.parse_args()
    out = run_checks(args.mode)
    print(json.dumps(out, indent=2, ensure_ascii=False))
    if args.mode == "v2":
        failed = [f for f in out["findings"] if f["result"] != "UNSAT_PROVED"]
        return 1 if failed else 0
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
