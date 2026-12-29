#!/usr/bin/env python3
"""
Homelab Pull-Only Elastic CI Offloader (`homelab-ci-offload`).

Safely integrates public GitHub repositories (`Conductor`, `memfw`, `homelab-os`, etc.)
with Homelab OS compute offload WITHOUT attaching an internet-facing GitHub self-hosted
runner to public repos:
  1. Read-only `git fetch origin main` into isolated local mirrors (never runs external PRs).
  2. Wakes elastic Linux (`leo-01`/`leo-02`/`leo-03`/`nucbox`) and/or Windows (`n305`)
     workers on demand via Homelab OS WoL, runs verification suites through
     `homelab-test-offload` (transactional slot leases + MANIFEST.sha256 freeze check +
     evidence JSONL), then cleanly returns woken elastic workers to sleep (only if no
     other active lease is using them).
  3. Hardened against silent failures:
     - Single-instance `flock` lock + stale PID cleanup
     - Backoff retries on transient git/network errors
     - Idempotent SHA state tracking (`--force` overrides)
     - Verifies both exit code AND evidence receipt (`status == "done"`)
     - Reports persistent CI failures into Homelab OS `IncidentBus` (`homelab_incident_report`)
       so Orca Super-Agent Watchdog picks them up, and auto-resolves on recovery.
     - Mechanical HDD NASes (`ha500`, `gen8`) are strictly off-limits (`hdd_sleep_protected`).
"""

from __future__ import annotations

import argparse
import fcntl
import json
import os
import shlex
import subprocess
import sys
import time
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

SCRIPT_DIR = Path(__file__).resolve().parent
sys.path.insert(0, str(SCRIPT_DIR))

from homelab_test_offload import (  # noqa: E402
    DEFAULT_EVIDENCE_PATH,
    HomelabMCPClient,
    load_mcp_credentials,
    sleep_elastic_host,
)

STATE_DIR = Path.home() / ".local" / "state" / "homelab-ci"
LOCK_PATH = STATE_DIR / "ci-offload.lock"
STATE_PATH = STATE_DIR / "ci-state.json"
DEFAULT_MIRROR_ROOT = (
    Path("/vol1/ci-mirrors") if Path("/vol1").is_dir() and os.access("/vol1", os.W_OK) else STATE_DIR / "mirrors"
)
OFFLOAD_BIN = Path.home() / "bin" / "homelab-test-offload"
if not OFFLOAD_BIN.is_file():
    OFFLOAD_BIN = SCRIPT_DIR / "homelab_test_offload.py"


@dataclass
class RepoTargetSpec:
    os_name: str  # "linux" | "windows"
    cmd: str
    tools: str = ""
    weight: str = "medium"
    include_dist: bool = False
    include_git: bool = False
    skip_manifest: bool = False
    timeout: int = 1200


@dataclass
class RepoSpec:
    name: str
    remote_url: str
    branch: str = "main"
    targets: dict[str, RepoTargetSpec] = field(default_factory=dict)


DEFAULT_REPOS: dict[str, RepoSpec] = {
    "Conductor": RepoSpec(
        name="Conductor",
        remote_url="https://github.com/LeoLin990405/Conductor.git",
        branch="main",
        targets={
            "linux": RepoTargetSpec(
                os_name="linux",
                cmd="npm run test:conductor && npm run test:toolkit && npm run test:codexbar",
                tools="node,npm",
                weight="medium",
                include_dist=True,
                timeout=300,
            ),
            "windows": RepoTargetSpec(
                os_name="windows",
                cmd="node --test extensions/orca-plugin/tests/backend-architecture.test.mjs extensions/orca-plugin/tests/v83-cli-slash-adapter.test.mjs extensions/orca-plugin/tests/v141-orca-harness-and-sensenova.test.mjs extensions/orca-plugin/tests/v194-agent-slash-commands.test.mjs",
                tools="",
                weight="light",
                include_dist=True,
                timeout=300,
            ),
        },
    ),
    "memfw": RepoSpec(
        name="memfw",
        remote_url="https://github.com/LeoLin990405/memfw.git",
        branch="main",
        targets={
            "linux": RepoTargetSpec(
                os_name="linux",
                cmd=(
                    "uv venv --python 3.11 .venv && "
                    "uv pip install --python .venv/bin/python -e '.[dev]' ./packages/memfw-catalog-contract ./packages/memfw-catalog && "
                    ".venv/bin/ruff check src/memfw tests packages/adapters packages/memfw-pipeline packages/memfw-wiki-gate && "
                    ".venv/bin/pytest -q tests/test_fleet_recall_labels_followups_metadata.py tests/acceptance/fix-cjk-short-term-scoring/test_latency_gate.py -k 'not 10k'"
                ),
                tools="uv",
                weight="heavy",
                timeout=1800,
            ),
            "windows": RepoTargetSpec(
                os_name="windows",
                cmd="python --version; pytest --version",
                tools="",
                weight="light",
                skip_manifest=True,
                timeout=300,
            ),
        },
    ),
    "homelab-os": RepoSpec(
        name="homelab-os",
        remote_url="https://github.com/LeoLin990405/homelab-os.git",
        branch="v3-control-plane",
        targets={
            "linux": RepoTargetSpec(
                os_name="linux",
                cmd="cd agent && go test -count=1 ./...",
                tools="go",
                weight="medium",
                timeout=600,
            ),
            "windows": RepoTargetSpec(
                os_name="windows",
                cmd="python -m py_compile scripts/homelab_test_offload.py scripts/homelab_ci_offload.py",
                tools="",
                weight="light",
                timeout=180,
            ),
        },
    ),
}


def acquire_single_instance_lock(lock_path: Path = LOCK_PATH) -> Any:
    lock_path.parent.mkdir(parents=True, exist_ok=True)
    if lock_path.exists():
        try:
            old_pid = int(lock_path.read_text(encoding="utf-8").strip() or "0")
            if old_pid > 0:
                os.kill(old_pid, 0)
                print(f"[CI-OFFLOAD] Another instance is already running (PID {old_pid})", file=sys.stderr)
                sys.exit(3)
        except (ProcessLookupError, ValueError):
            print("[CI-OFFLOAD] Cleaning stale lock file", file=sys.stderr)
        except PermissionError:
            pass
    fh = lock_path.open("w", encoding="utf-8")
    try:
        fcntl.flock(fh, fcntl.LOCK_EX | fcntl.LOCK_NB)
    except OSError:
        print("[CI-OFFLOAD] Lock busy", file=sys.stderr)
        sys.exit(3)
    fh.write(str(os.getpid()))
    fh.flush()
    return fh


def load_state(path: Path = STATE_PATH) -> dict[str, Any]:
    if not path.is_file():
        return {"repos": {}, "incidents": {}}
    try:
        data = json.loads(path.read_text(encoding="utf-8"))
        if isinstance(data, dict):
            data.setdefault("repos", {})
            data.setdefault("incidents", {})
            return data
    except Exception:
        pass
    return {"repos": {}, "incidents": {}}


def save_state(state: dict[str, Any], path: Path = STATE_PATH) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    tmp = path.with_suffix(".tmp")
    tmp.write_text(json.dumps(state, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    os.replace(tmp, path)


def run_with_retry(cmd: list[str], retries: int = 3, backoff: tuple[int, ...] = (10, 20, 40), timeout: int = 180) -> subprocess.CompletedProcess[str]:
    last_err = ""
    for attempt in range(1, retries + 1):
        proc = subprocess.run(cmd, capture_output=True, text=True, timeout=timeout)
        if proc.returncode == 0:
            return proc
        last_err = ((proc.stdout or "") + "\n" + (proc.stderr or "")).strip()[-400:]
        if attempt < retries:
            wait_s = backoff[min(attempt - 1, len(backoff) - 1)]
            print(f"[CI-OFFLOAD] retry {attempt}/{retries} after {wait_s}s for {' '.join(cmd[:4])}: {last_err[:120]}", file=sys.stderr)
            time.sleep(wait_s)
    raise RuntimeError(f"Command failed after {retries} attempts: {' '.join(cmd)} -> {last_err}")


def sync_readonly_mirror(spec: RepoSpec, mirror_root: Path) -> tuple[Path, str]:
    mirror_root.mkdir(parents=True, exist_ok=True)
    repo_dir = mirror_root / spec.name
    if not (repo_dir / ".git").is_dir():
        run_with_retry(["git", "clone", "--depth", "1", "--branch", spec.branch, spec.remote_url, str(repo_dir)])
    else:
        run_with_retry(["git", "-C", str(repo_dir), "fetch", "--depth", "1", "origin", spec.branch])
        run_with_retry(["git", "-C", str(repo_dir), "reset", "--hard", "FETCH_HEAD"])
        run_with_retry(["git", "-C", str(repo_dir), "clean", "-fd"])
    sha = subprocess.check_output(
        ["git", "-C", str(repo_dir), "rev-parse", "--short=12", "HEAD"],
        text=True,
        timeout=10,
    ).strip()
    return repo_dir, sha


def ensure_host_awake(
    client: HomelabMCPClient,
    os_name: str,
    preferred_host: str,
    required_tools: set[str] | None = None,
    wait_timeout: int = 240,
) -> tuple[str, bool]:
    """Ensure a matching Linux or Windows worker is online; wake standby host if needed.

    Returns `(selected_host, woke_by_us)`.
    """
    cap = client.call_tool("homelab_compute_capacity", {"os": os_name})
    nodes = cap.get("nodes") or []
    wakeable = cap.get("scheduler", {}).get("wakeableNodes") or []
    req_tools = {t.strip().lower() for t in (required_tools or set()) if t.strip()}

    # 1. If caller explicitly requested a preferred host and it is already online with slots, use it.
    if preferred_host:
        for n in nodes:
            if str(n.get("id", "")).lower() == preferred_host.lower() and int(n.get("freeSlots", 0)) > 0:
                return n["id"], False
    else:
        # Without explicit preferred host, pick best online LAN compute node (skip remote vps-*).
        candidates_online: list[tuple[int, int, int, str]] = []
        for n in nodes:
            nid = str(n.get("id", "")).strip()
            if not nid or nid.lower().startswith("vps-"):
                continue
            if str(n.get("os", "")).lower() != os_name.lower():
                continue
            can = n.get("canAccept") or []
            if "hdd_sleep_protected" in can or "standby_wakeable" in can:
                continue
            free_slots = int(n.get("freeSlots", 0))
            if free_slots <= 0:
                continue
            node_tools = {str(t).strip().lower() for t in (n.get("tools") or [])}
            has_all_tools = 1 if (not req_tools or req_tools.issubset(node_tools)) else 0
            is_flash = 1 if nid.lower() == "flash" else 0
            candidates_online.append((has_all_tools, is_flash, free_slots, nid))
        if candidates_online:
            candidates_online.sort(reverse=True)
            best_has_tools, _, _, best_id = candidates_online[0]
            if best_has_tools or not req_tools:
                return best_id, False

    # 2. Pick a standby wakeable node matching preferred_host / os_name.
    candidates = [
        w for w in wakeable
        if str(w.get("os", "")).lower() == os_name.lower()
        and (not preferred_host or str(w.get("id", "")).lower() == preferred_host.lower())
    ]
    if not candidates:
        raise RuntimeError(f"No online or wakeable {os_name} host available (preferred={preferred_host or 'any'})")

    target_id = candidates[0]["id"]
    print(f"[CI-OFFLOAD] Waking standby {os_name} worker '{target_id}' via Homelab OS WoL...", file=sys.stderr)
    client.call_tool("homelab_wake_device", {"nodeId": target_id})

    deadline = time.time() + wait_timeout
    while time.time() < deadline:
        time.sleep(6)
        try:
            c2 = client.call_tool("homelab_compute_capacity", {"os": os_name})
        except Exception:
            continue
        for n in c2.get("nodes") or []:
            if str(n.get("id", "")).lower() == target_id.lower():
                if int(n.get("freeSlots", 0)) > 0 and str(n.get("status", "")).lower() in ("idle", "busy"):
                    print(f"[CI-OFFLOAD] Worker '{target_id}' is now online (slots={n.get('freeSlots')}/{n.get('maxSlots')})", file=sys.stderr)
                    return target_id, True
    raise RuntimeError(f"Timed out waiting {wait_timeout}s for woken {os_name} worker '{target_id}' to report ready")


def read_last_evidence_for(repo_name: str, since_ts: float) -> dict[str, Any] | None:
    if not DEFAULT_EVIDENCE_PATH.is_file():
        return None
    lines = DEFAULT_EVIDENCE_PATH.read_text(encoding="utf-8", errors="replace").splitlines()
    for raw in reversed(lines[-50:]):
        try:
            rec = json.loads(raw)
        except Exception:
            continue
        if rec.get("repo") == repo_name:
            return rec
    return None


def report_incident(client: HomelabMCPClient, state: dict[str, Any], key: str, repo: str, os_name: str, host: str, sha: str, detail: str) -> None:
    fp = f"ci_offload:{repo}:{os_name}"
    try:
        res = client.call_tool("homelab_incident_report", {
            "fingerprint": fp,
            "severity": "warn",
            "category": "ci",
            "nodeId": host,
            "title": f"CI 分流验证失败：{repo} ({os_name} @ {host})",
            "summary": f"{repo}@{sha} 在 {host} ({os_name}) 跑测失败：{detail[:240]}",
            "cause": detail[:400],
        })
        inc_id = (res.get("incident") or {}).get("id", "")
        if inc_id:
            state["incidents"][key] = inc_id
    except Exception as exc:
        print(f"[CI-OFFLOAD] WARN: failed to report incident for {key}: {exc}", file=sys.stderr)


def resolve_incident_if_open(client: HomelabMCPClient, state: dict[str, Any], key: str, sha: str, host: str) -> None:
    inc_id = state.get("incidents", {}).get(key)
    if not inc_id:
        return
    try:
        client.call_tool("homelab_incident_resolve", {
            "incidentId": inc_id,
            "verifyNote": f"CI offload recovered at commit {sha} on {host}",
            "force": True,
        })
        state["incidents"].pop(key, None)
    except Exception as exc:
        print(f"[CI-OFFLOAD] WARN: failed to resolve incident {inc_id}: {exc}", file=sys.stderr)


def run_ci_matrix(args: argparse.Namespace) -> int:
    _lock_fh = acquire_single_instance_lock()
    url, tok = load_mcp_credentials()
    client = HomelabMCPClient(url, tok)
    state = load_state()

    repo_names = [r.strip() for r in args.repos.split(",") if r.strip()] if args.repos else list(DEFAULT_REPOS.keys())
    wanted_os = [o.strip().lower() for o in args.targets.split(",") if o.strip()]
    mirror_root = Path(args.mirror_root).expanduser()

    # Sync mirrors first so we know exact SHAs before waking any standby node.
    synced: dict[str, tuple[RepoSpec, Path, str]] = {}
    failures: list[str] = []
    for name in repo_names:
        if name not in DEFAULT_REPOS:
            failures.append(f"unknown repo '{name}'")
            continue
        spec = DEFAULT_REPOS[name]
        try:
            repo_dir, sha = sync_readonly_mirror(spec, mirror_root)
            synced[name] = (spec, repo_dir, sha)
            print(f"[CI-OFFLOAD] Mirror synced: {name}@{sha} ({spec.branch})", file=sys.stderr)
        except Exception as exc:
            failures.append(f"{name}: git mirror sync failed: {exc}")

    # Group work items by OS so we wake each elastic OS worker ONCE per cycle and sleep ONCE after.
    plan_by_os: dict[str, list[tuple[RepoSpec, RepoTargetSpec, Path, str]]] = {o: [] for o in wanted_os}
    for name, (spec, repo_dir, sha) in synced.items():
        for os_name in wanted_os:
            tspec = spec.targets.get(os_name)
            if tspec is None:
                continue
            key = f"{name}:{os_name}"
            if not args.force and state["repos"].get(key) == sha:
                print(f"[CI-OFFLOAD] Skipping {key}@{sha} (already passed)", file=sys.stderr)
                continue
            plan_by_os[os_name].append((spec, tspec, repo_dir, sha))

    woken_hosts: list[tuple[str, bool]] = []  # (host_id, is_windows)
    try:
        for os_name, items in plan_by_os.items():
            if not items:
                continue
            preferred = args.linux_host if os_name == "linux" else (args.windows_host if os_name == "windows" else "")
            if os_name == "linux" and args.wake_elastic and not preferred:
                preferred = "leo-01"
            if os_name == "windows" and not preferred:
                preferred = "n305"

            needed_tools: set[str] = set()
            for _, tspec, _, _ in items:
                for t in (tspec.tools or "").split(","):
                    if t.strip():
                        needed_tools.add(t.strip().lower())
            try:
                target_host, woke = ensure_host_awake(
                    client, os_name, preferred, required_tools=needed_tools, wait_timeout=args.wake_timeout
                )
            except Exception as exc:
                msg = f"{os_name} worker unavailable: {exc}"
                failures.append(msg)
                print(f"[CI-OFFLOAD] ERROR: {msg}", file=sys.stderr)
                continue

            if woke or (args.sleep_after and target_host.lower() in ("leo-01", "leo-02", "leo-03", "nucbox", "n305")):
                woken_hosts.append((target_host, os_name == "windows"))

            for spec, tspec, repo_dir, sha in items:
                key = f"{spec.name}:{os_name}"
                started = time.time()
                cmd = [
                    sys.executable,
                    str(OFFLOAD_BIN),
                    "run",
                    "--dir", str(repo_dir),
                    "--repo", spec.name,
                    "--title", f"CI[{os_name}] {spec.name}@{sha[:7]}",
                    "--os", os_name,
                    "--host", target_host,
                    "--weight", tspec.weight,
                    "--timeout", str(tspec.timeout),
                    "--agent", "homelab-ci-offload",
                    "--cmd", tspec.cmd,
                ]
                if tspec.tools:
                    cmd.extend(["--tools", tspec.tools])
                if tspec.include_dist:
                    cmd.append("--include-dist")
                if tspec.include_git:
                    cmd.append("--include-git")
                if tspec.skip_manifest:
                    cmd.append("--skip-manifest")

                print(f"[CI-OFFLOAD] Running {key}@{sha} on {target_host}...", file=sys.stderr)
                proc = subprocess.run(cmd, capture_output=True, text=True, encoding="utf-8", errors="replace")
                receipt = read_last_evidence_for(spec.name, started)
                receipt_ok = bool(receipt and receipt.get("status") == "done" and receipt.get("exitCode") == 0)

                if proc.returncode == 0 and receipt_ok:
                    print(f"[CI-OFFLOAD] PASS {key}@{sha} on {target_host}: {receipt.get('summary', '')}", file=sys.stderr)
                    state["repos"][key] = sha
                    resolve_incident_if_open(client, state, key, sha, target_host)
                    save_state(state)
                else:
                    tail = ((proc.stderr or "") + "\n" + (proc.stdout or "")).strip()[-350:]
                    summary = receipt.get("summary") if receipt else f"rc={proc.returncode}"
                    detail = f"{summary} | {tail}"
                    print(f"[CI-OFFLOAD] FAIL {key}@{sha} on {target_host}: {summary}", file=sys.stderr)
                    failures.append(f"{key}@{sha} on {target_host}: {summary}")
                    if not args.no_incident:
                        report_incident(client, state, key, spec.name, os_name, target_host, sha, detail)
                        save_state(state)
    finally:
        if args.sleep_after:
            seen: set[str] = set()
            for host_id, is_win in woken_hosts:
                if host_id in seen:
                    continue
                seen.add(host_id)
                sleep_elastic_host(host_id, is_win, client=client)

    if failures:
        print(f"\n[CI-OFFLOAD] FAILED ({len(failures)} item(s)):", file=sys.stderr)
        for f in failures:
            print(f"  - {f}", file=sys.stderr)
        return 1
    print("\n[CI-OFFLOAD] ALL CHECKS PASSED", file=sys.stderr)
    return 0


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(prog="homelab-ci-offload", description="Pull-only elastic Linux+Windows CI offloader for Homelab OS")
    p.add_argument("--repos", default="", help="Comma-separated repo names (default: Conductor,memfw,homelab-os)")
    p.add_argument("--targets", default="linux,windows", help="Comma-separated OS targets (default: linux,windows)")
    p.add_argument("--linux-host", default="", help="Optional specific Linux host (e.g. flash, leo-01, nucbox)")
    p.add_argument("--windows-host", default="n305", help="Windows worker host (default: n305)")
    p.add_argument("--wake-elastic", action="store_true", help="Prefer waking elastic Linux K3s worker (leo-01) instead of flash")
    p.add_argument("--wake-timeout", type=int, default=240, help="Seconds to wait for woken standby host (default: 240)")
    p.add_argument("--sleep-after", action="store_true", help="Sleep woken elastic Linux/Windows hosts once batch completes")
    p.add_argument("--mirror-root", default=str(DEFAULT_MIRROR_ROOT), help="Directory for read-only git mirrors")
    p.add_argument("--force", action="store_true", help="Re-run even if commit SHA already passed")
    p.add_argument("--no-incident", action="store_true", help="Do not report failures to Homelab OS IncidentBus")
    return p


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    return run_ci_matrix(args)


if __name__ == "__main__":
    raise SystemExit(main())
