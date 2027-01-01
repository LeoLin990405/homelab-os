#!/usr/bin/env python3
"""
Homelab OS Transactional Test Offloader & Evidence Collector.

Unifies:
1. Acceptance test freeze verification (tests/acceptance/*/MANIFEST.sha256, fail-closed -> `unfrozen`)
2. Transactional Homelab OS MCP scheduling (submit/claim lease, background heartbeat, guaranteed release)
3. Incremental rsync workspace mirroring to idle Homelab hosts (flash, m4a, K3s) with shared warm caches
4. Multi-language test output parsing (pytest JUnit XML, go test -json, node --test, cargo test)
   and 4-class failure attribution (product / contract / env / flaky / unfrozen / pass)
5. Structured evidence JSONL appended both locally and to Homelab OS Hub
"""

from __future__ import annotations

import argparse
import base64
import hashlib
import json
import os
import re
import shlex
import signal
import subprocess
import sys
import tempfile
import threading
import time
import xml.etree.ElementTree as ET
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

DEFAULT_ENV_PATH = Path.home() / ".config" / "homelab-os" / "mcp.env"
DEFAULT_EVIDENCE_PATH = Path.home() / ".local" / "state" / "homelab-ci" / "offload-evidence.jsonl"

RSYNC_EXCLUDES = [
    ".venv/",
    "venv/",
    "node_modules/",
    "target/",
    "dist/",
    "build/",
    "__pycache__/",
    ".pytest_cache/",
    ".mypy_cache/",
    ".ruff_cache/",
    ".git/",
    "*.pyc",
    "*.db-wal",
    "*.db-shm",
    ".DS_Store",
]

TEST_CODE_EXTS = {".py", ".ts", ".tsx", ".js", ".mjs", ".go", ".rs", ".sh"}

ENV_ERROR_PATTERNS = [
    re.compile(r"ModuleNotFoundError|ImportError:\s+No module named", re.I),
    re.compile(r"command not found|No such file or directory.*(pytest|uv|go|node|cargo)", re.I),
    re.compile(r"No space left on device|Disk quota exceeded", re.I),
    re.compile(r"Connection refused|Temporary failure in name resolution|Could not resolve host", re.I),
    re.compile(r"UV_OFFLINE|failed to download|certificate verify failed", re.I),
    re.compile(r"PermissionError|Read-only file system", re.I),
]

CONTRACT_ERROR_PATTERNS = [
    re.compile(r"\bContractError\b|\bSchemaValidationError\b|\bValidationError\b"),
    re.compile(r"\bARCH\d{2}[a-z]?\b"),
    re.compile(r"manifest.*mismatch|contract violation|schema mismatch", re.I),
]


@dataclass
class ManifestCheckResult:
    status: str  # "verified" | "mismatch" | "none"
    checked_files: int = 0
    manifests: list[str] = field(default_factory=list)
    errors: list[str] = field(default_factory=list)


@dataclass
class ParsedTestResult:
    passed: int = 0
    failed: int = 0
    skipped: int = 0
    reruns: int = 0
    category: str = "pass"  # pass | product | contract | env | flaky | unfrozen
    commit: str = ""
    manifest: str = "none"
    failures: list[str] = field(default_factory=list)

    def to_mcp_dict(self) -> dict[str, Any]:
        out: dict[str, Any] = {
            "passed": max(0, self.passed),
            "failed": max(0, self.failed),
            "skipped": max(0, self.skipped),
            "category": self.category,
            "manifest": self.manifest,
        }
        if self.reruns > 0:
            out["reruns"] = self.reruns
        if self.commit:
            out["commit"] = self.commit[:64]
        if self.failures:
            out["failures"] = [f[:200] for f in self.failures[:20]]
        return out


def sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as fh:
        for chunk in iter(lambda: fh.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def verify_acceptance_manifests(repo_root: Path, explicit_manifests: list[Path] | None = None) -> ManifestCheckResult:
    """Verify SHA-256 acceptance manifests and detect untracked test file additions."""
    manifests: list[Path] = []
    if explicit_manifests:
        manifests = [Path(m) for m in explicit_manifests]
    else:
        acc_dir = repo_root / "tests" / "acceptance"
        if acc_dir.is_dir():
            manifests = sorted(acc_dir.rglob("MANIFEST.sha256"))
        root_manifest = repo_root / "MANIFEST.sha256"
        if root_manifest.is_file() and root_manifest not in manifests:
            manifests.append(root_manifest)

    if not manifests:
        return ManifestCheckResult(status="none")

    errors: list[str] = []
    checked = 0
    manifest_rels: list[str] = []

    for mf in manifests:
        if not mf.is_file():
            errors.append(f"manifest missing: {mf}")
            continue
        mf_dir = mf.parent
        try:
            manifest_rels.append(str(mf.relative_to(repo_root)))
        except ValueError:
            manifest_rels.append(str(mf))

        listed: set[Path] = set()
        for lineno, raw in enumerate(mf.read_text(encoding="utf-8", errors="replace").splitlines(), 1):
            line = raw.strip()
            if not line or line.startswith("#"):
                continue
            m = re.match(r"^([0-9a-fA-F]{64})\s+\*?(.+)$", line)
            if not m:
                errors.append(f"{mf.name}:{lineno}: malformed sha256 line")
                continue
            expected_hash = m.group(1).lower()
            rel = m.group(2).strip()
            target = (mf_dir / rel).resolve()
            try:
                target.relative_to(mf_dir.resolve())
            except ValueError:
                errors.append(f"{mf.name}:{lineno}: path escapes manifest dir ({rel})")
                continue
            listed.add(target)
            if not target.is_file():
                errors.append(f"{mf.name}: missing frozen file {rel}")
                continue
            actual_hash = sha256_file(target)
            checked += 1
            if actual_hash != expected_hash:
                errors.append(f"{mf.name}: hash mismatch on {rel}")

        # Detect newly added test files inside the frozen acceptance directory.
        for p in sorted(mf_dir.rglob("*")):
            if not p.is_file() or p.name == mf.name:
                continue
            if "__pycache__" in p.parts:
                continue
            if p.suffix.lower() in TEST_CODE_EXTS and p.resolve() not in listed:
                try:
                    rel_extra = str(p.relative_to(mf_dir))
                except ValueError:
                    rel_extra = p.name
                errors.append(f"{mf.name}: unexpected unfrozen test file {rel_extra}")

    return ManifestCheckResult(
        status="mismatch" if errors else "verified",
        checked_files=checked,
        manifests=manifest_rels,
        errors=errors,
    )


def parse_junit_xml(xml_text: str) -> ParsedTestResult:
    res = ParsedTestResult()
    root = ET.fromstring(xml_text)
    suites = [root] if root.tag == "testsuite" else list(root.findall(".//testsuite"))
    if not suites and root.tag == "testsuites":
        suites = list(root)
    cases = list(root.findall(".//testcase"))
    for tc in cases:
        classname = tc.attrib.get("classname", "")
        name = tc.attrib.get("name", "")
        full = f"{classname}::{name}" if classname else name
        has_fail = tc.find("failure") is not None or tc.find("error") is not None
        has_skip = tc.find("skipped") is not None
        rerun_nodes = (
            list(tc.findall("rerunFailure"))
            + list(tc.findall("rerunError"))
            + list(tc.findall("flakyFailure"))
            + list(tc.findall("flakyError"))
        )
        if rerun_nodes:
            res.reruns += len(rerun_nodes)
        if has_fail:
            res.failed += 1
            node = tc.find("failure")
            if node is None:
                node = tc.find("error")
            msg = (node.attrib.get("message", "") if node is not None else "") or ""
            body = (node.text or "") if node is not None else ""
            res.failures.append(f"{full}: {msg or body[:120]}".strip(": "))
        elif has_skip:
            res.skipped += 1
        else:
            res.passed += 1
    if not cases:
        for s in suites:
            tests = int(s.attrib.get("tests", 0))
            fails = int(s.attrib.get("failures", 0)) + int(s.attrib.get("errors", 0))
            skips = int(s.attrib.get("skipped", 0))
            res.failed += fails
            res.skipped += skips
            res.passed += max(0, tests - fails - skips)
    return res


def parse_go_test_json(output: str) -> ParsedTestResult:
    res = ParsedTestResult()
    per_test: dict[str, str] = {}
    saw_json = False
    for line in output.splitlines():
        line = line.strip()
        if not line.startswith("{"):
            continue
        try:
            ev = json.loads(line)
        except json.JSONDecodeError:
            continue
        saw_json = True
        test_name = ev.get("Test")
        pkg = ev.get("Package", "")
        action = ev.get("Action")
        if not test_name or action not in ("pass", "fail", "skip"):
            continue
        key = f"{pkg}::{test_name}" if pkg else test_name
        per_test[key] = action
    if saw_json:
        for key, act in per_test.items():
            if act == "pass":
                res.passed += 1
            elif act == "fail":
                res.failed += 1
                res.failures.append(key)
            elif act == "skip":
                res.skipped += 1
        return res
    # Fallback: plain `go test` output (e.g. compound `cd agent && go test ./...`)
    for m in re.finditer(r"^ok\s+(\S+)", output, re.M):
        res.passed += 1
    for m in re.finditer(r"^---\s+FAIL:\s+(\S+)", output, re.M):
        res.failed += 1
        res.failures.append(m.group(1))
    if res.failed == 0:
        for m in re.finditer(r"^FAIL\s+(\S+)", output, re.M):
            res.failed += 1
            res.failures.append(m.group(1))
    return res


def parse_node_test_output(output: str) -> ParsedTestResult:
    res = ParsedTestResult()
    m_pass = re.findall(r"(?:ℹ|i|#)\s+pass\s+(\d+)", output)
    m_fail = re.findall(r"(?:ℹ|i|#)\s+fail\s+(\d+)", output)
    m_cancel = re.findall(r"(?:ℹ|i|#)\s+cancelled\s+(\d+)", output)
    m_skip = re.findall(r"(?:ℹ|i|#)\s+skipped\s+(\d+)", output)
    if m_pass or m_fail or m_cancel:
        res.passed = sum(int(x) for x in m_pass)
        res.failed = sum(int(x) for x in m_fail) + sum(int(x) for x in m_cancel)
        res.skipped = sum(int(x) for x in m_skip)
    else:
        res.passed = len(re.findall(r"^\s*✔\s+", output, re.M))
        res.failed = len(re.findall(r"^\s*✖\s+", output, re.M))
    for m in re.finditer(r"^\s*(?:✖|not ok \d+ -)\s+(.+)$", output, re.M):
        lbl = m.group(1).strip()
        if lbl and lbl != "failing tests:":
            res.failures.append(lbl)
    return res


def parse_cargo_test_output(output: str) -> ParsedTestResult:
    res = ParsedTestResult()
    for m in re.finditer(r"test result:\s+\w+\.\s+(\d+)\s+passed;\s+(\d+)\s+failed;\s+(\d+)\s+ignored", output):
        res.passed += int(m.group(1))
        res.failed += int(m.group(2))
        res.skipped += int(m.group(3))
    for m in re.finditer(r"^test\s+(\S+)\s+\.\.\.\s+FAILED$", output, re.M):
        res.failures.append(m.group(1))
    return res


def parse_pytest_text_output(output: str) -> ParsedTestResult:
    res = ParsedTestResult()
    # e.g. "=== 12 passed, 1 failed, 2 skipped, 1 rerun in 3.41s ==="
    for key, attr in (
        ("passed", "passed"),
        ("failed", "failed"),
        ("error", "failed"),
        ("errors", "failed"),
        ("skipped", "skipped"),
        ("rerun", "reruns"),
        ("reruns", "reruns"),
    ):
        for m in re.finditer(rf"\b(\d+)\s+{key}\b", output):
            setattr(res, attr, getattr(res, attr) + int(m.group(1)))
    for m in re.finditer(r"^FAILED\s+(.+)$", output, re.M):
        res.failures.append(m.group(1).strip())
    return res


def classify_results(
    parsed: ParsedTestResult,
    exit_code: int,
    combined_output: str,
    manifest_status: str = "none",
    known_flaky: set[str] | None = None,
) -> ParsedTestResult:
    """Apply Claude cikit-results 4-class attribution with fail-closed precedence."""
    parsed.manifest = manifest_status
    if manifest_status == "mismatch":
        parsed.category = "unfrozen"
        return parsed

    if exit_code == 0 and parsed.failed == 0:
        parsed.category = "flaky" if parsed.reruns > 0 else "pass"
        return parsed

    # Check known flaky list when every failure matches a known flaky pattern.
    if known_flaky and parsed.failures:
        if all(any(fl in f for fl in known_flaky) for f in parsed.failures):
            parsed.category = "flaky"
            return parsed

    # Contract failures take precedence over generic product failures.
    for pat in CONTRACT_ERROR_PATTERNS:
        if pat.search(combined_output) or any(pat.search(f) for f in parsed.failures):
            parsed.category = "contract"
            return parsed

    # Environment/infrastructure failures (missing deps, disk, network, missing binary).
    for pat in ENV_ERROR_PATTERNS:
        if pat.search(combined_output):
            parsed.category = "env"
            return parsed

    if parsed.failed == 0 and exit_code != 0:
        # Command crashed before running any tests -> treat as env unless assertion seen.
        if re.search(r"AssertionError|FAIL\t|--- FAIL:", combined_output):
            parsed.category = "product"
        else:
            parsed.category = "env"
        return parsed

    parsed.category = "product"
    return parsed


def load_mcp_credentials(env_path: Path = DEFAULT_ENV_PATH) -> tuple[str, str]:
    url = os.environ.get("HOMELAB_MCP_URL", "").strip()
    tok = os.environ.get("HOMELAB_API_TOKEN", "").strip()
    if (not url or not tok) and env_path.is_file():
        txt = env_path.read_text(encoding="utf-8", errors="replace")
        if not url:
            m = re.search(r'^HOMELAB_MCP_URL=["\']?([^"\'\s]+)', txt, re.M)
            if m:
                url = m.group(1)
        if not tok:
            m = re.search(r'^HOMELAB_API_TOKEN=["\']?([^"\'\s]+)', txt, re.M)
            if m:
                tok = m.group(1)
    if not url or not tok:
        raise RuntimeError(f"Missing HOMELAB_MCP_URL or HOMELAB_API_TOKEN in {env_path}")
    return url, tok


class HomelabMCPClient:
    def __init__(self, url: str, token: str):
        self.url = url
        self.token = token
        self._id = 0

    def call_tool(self, name: str, arguments: dict[str, Any] | None = None, timeout: int = 20) -> dict[str, Any]:
        self._id += 1
        payload = json.dumps({
            "jsonrpc": "2.0",
            "id": self._id,
            "method": "tools/call",
            "params": {"name": name, "arguments": arguments or {}},
        })
        out = subprocess.check_output(
            [
                "curl", "-sk", "--noproxy", "*",
                "-H", f"Authorization: Bearer {self.token}",
                "-H", "Content-Type: application/json",
                "-H", "Accept: application/json",
                "-d", payload,
                self.url,
            ],
            text=True,
            timeout=timeout,
        )
        resp = json.loads(out)
        if resp.get("error"):
            raise RuntimeError(f"MCP error ({name}): {resp['error']}")
        res = resp.get("result", {})
        txt = res.get("content", [{}])[0].get("text", "{}")
        data = json.loads(txt)
        if res.get("isError"):
            raise RuntimeError(f"MCP tool error ({name}): {data.get('error', data)}")
        return data


def get_git_commit(repo_root: Path) -> str:
    try:
        return subprocess.check_output(
            ["git", "-C", str(repo_root), "rev-parse", "--short=12", "HEAD"],
            text=True,
            stderr=subprocess.DEVNULL,
            timeout=5,
        ).strip()
    except Exception:
        return ""


def resolve_remote_dirs(host: str, repo_name: str, task_id: str) -> tuple[str, str]:
    safe_repo = re.sub(r"[^a-zA-Z0-9._-]", "_", repo_name)
    safe_task = re.sub(r"[^a-zA-Z0-9._-]", "_", task_id)
    h = host.lower()
    if h == "flash":
        return f"/vol1/ci-work/{safe_repo}/{safe_task}", "/vol1/ci-cache"
    if h in ("leo-01", "leo-02", "leo-03"):
        return f"$HOME/ci-work/{safe_repo}/{safe_task}", "/var/cache/homelab-ci"
    return f"$HOME/ci-work/{safe_repo}/{safe_task}", "$HOME/ci-cache"


def host_to_ssh_alias(host: str) -> str:
    h = host.lower()
    if h == "gen8":
        return "farm-gen8-readonly"
    if h == "leo-03":
        # Run CI builds/tests on leo-03 as non-root m750 so Unix permission & cgroup tests behave faithfully.
        return "m750@leo-03"
    return host


def is_windows_target(host: str, explicit_os: str, task: dict[str, Any]) -> bool:
    if explicit_os.lower() == "windows":
        return True
    if str(task.get("assignedOs") or task.get("needOs") or "").lower() == "windows":
        return True
    return host.lower() in ("n305",)


def ps_encoded_command(script: str) -> str:
    """Encode a PowerShell script as UTF-16LE Base64 for quote-free OpenSSH execution."""
    wrapped = "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; " + script
    b64 = base64.b64encode(wrapped.encode("utf-16le")).decode("ascii")
    return f"powershell -NoProfile -NonInteractive -EncodedCommand {b64}"


def manage_host_boost(
    action: str,
    host: str,
    ssh_alias: str,
    lease_id: str,
    ttl: int = 600,
    pct: int = 75,
    reason: str = "compute-offload",
) -> bool:
    """Best-effort refcounted on-demand CPU turbo boost for flash NAS and Omarchy NucBox (N100)."""
    tool_map = {
        "flash": "/usr/local/bin/flash-cpu-boost",
        "nucbox": "/usr/local/bin/nucbox-cpu-boost",
    }
    tool = tool_map.get(host.lower())
    if not tool:
        return False
    safe_id = re.sub(r"[^A-Za-z0-9._-]", "_", lease_id)[:64] or "offload"
    if action == "acquire":
        remote = (
            f"sudo -n {tool} acquire {shlex.quote(safe_id)} "
            f"--ttl {int(max(60, min(7200, ttl)))} --pct {int(max(60, min(95, pct)))} "
            f"--reason {shlex.quote(reason[:80])}"
        )
    else:
        remote = f"sudo -n {tool} release {shlex.quote(safe_id)}"
    try:
        r = subprocess.run(
            ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=4", ssh_alias, remote],
            capture_output=True,
            text=True,
            timeout=10,
        )
        return r.returncode == 0
    except Exception:
        return False


def sleep_elastic_host(host: str, is_win: bool, client: HomelabMCPClient | None = None) -> None:
    if client is not None:
        try:
            q = client.call_tool("homelab_task_queue", {})
            for lease in q.get("activeLeases") or []:
                if str(lease.get("host") or "").lower() == host.lower():
                    print(f"[OFFLOAD] Skipping sleep on {host}: active lease {lease.get('leaseId')} still running", file=sys.stderr)
                    return
        except Exception:
            pass
    alias = host_to_ssh_alias(host)
    try:
        if is_win:
            # Windows S3 sleep via scheduled task / rundll32 fallback (non-blocking)
            ps = (
                "if (Get-ScheduledTask -TaskName 'HomelabSleepS3' -ErrorAction SilentlyContinue) { "
                "Start-ScheduledTask -TaskName 'HomelabSleepS3' "
                "} else { "
                "Start-Process -WindowStyle Hidden powershell -ArgumentList '-NoProfile -Command \"Start-Sleep 2; rundll32.exe powrprof.dll,SetSuspendState 0,1,0\"' "
                "}"
            )
            subprocess.run(
                ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=6", alias, ps_encoded_command(ps)],
                capture_output=True,
                timeout=15,
            )
            print(f"[OFFLOAD] Requested Windows S3 sleep on {host}", file=sys.stderr)
        elif host.lower() in ("leo-01", "leo-02", "leo-03", "nucbox"):
            power_alias = host if host.lower() == "leo-03" else alias
            subprocess.run(
                ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=6", power_alias, "nohup sh -c 'sleep 2 && sudo -n systemctl poweroff' >/dev/null 2>&1 &"],
                capture_output=True,
                timeout=10,
            )
            print(f"[OFFLOAD] Requested Linux poweroff on elastic host {host}", file=sys.stderr)
    except Exception as exc:
        print(f"[OFFLOAD] WARN: sleep-after on {host} failed: {exc}", file=sys.stderr)


def run_on_windows(
    ssh_alias: str,
    repo_root: Path,
    repo_name: str,
    task_id: str,
    run_cmd: str,
    include_git: bool,
    include_dist: bool,
    keep_remote: bool,
    timeout_sec: int,
) -> tuple[int, str, str]:
    """Sync workspace via tar-over-SSH to Windows OpenSSH and run command via PowerShell."""
    safe_repo = re.sub(r"[^a-zA-Z0-9._-]", "_", repo_name)
    safe_task = re.sub(r"[^a-zA-Z0-9._-]", "_", task_id)
    win_dir = f"C:/homelab-ci/runs/{safe_repo}/{safe_task}"

    # 1. Create isolated run dir on Windows (quote-free via -EncodedCommand)
    mk_ps = f"New-Item -ItemType Directory -Force -Path '{win_dir}' | Out-Null"
    subprocess.check_call(
        ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=8", ssh_alias, ps_encoded_command(mk_ps)],
        timeout=25,
    )

    # 2. Stream gzipped tar from macOS/Linux directly into Windows built-in tar.exe
    tar_cmd = ["tar", "-czf", "-"]
    for ex in RSYNC_EXCLUDES:
        if ex == ".git/" and include_git:
            continue
        if ex == "dist/" and include_dist:
            continue
        tar_cmd.extend(["--exclude", ex.rstrip("/")])
    tar_cmd.extend(["-C", str(repo_root), "."])

    env = dict(os.environ)
    env["COPYFILE_DISABLE"] = "1"
    ssh_untar = [
        "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=8", ssh_alias,
        f"tar -xzf - -C {win_dir}",
    ]
    p_tar = subprocess.Popen(tar_cmd, stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env)
    p_ssh = subprocess.Popen(ssh_untar, stdin=p_tar.stdout, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
    assert p_tar.stdout is not None
    p_tar.stdout.close()
    _out, ssh_err = p_ssh.communicate(timeout=180)
    tar_err = p_tar.stderr.read() if p_tar.stderr else b""
    p_tar.wait(timeout=30)
    if p_ssh.returncode != 0:
        raise RuntimeError(f"Windows tar-over-ssh sync failed (rc={p_ssh.returncode}): {ssh_err.decode(errors='replace')[:300]} {tar_err.decode(errors='replace')[:200]}")

    # 3. Execute test command via PowerShell (-EncodedCommand) inside win_dir with warm C:\ci-cache
    exec_ps = (
        "$ProgressPreference = 'SilentlyContinue'; "
        "[Console]::OutputEncoding = [System.Text.Encoding]::UTF8; "
        "$extra = @("
        "\"$env:USERPROFILE\\.local\\bin\",\"$env:USERPROFILE\\.local\\go\\bin\",\"$env:USERPROFILE\\.cargo\\bin\","
        "\"$env:APPDATA\\npm\",\"$env:LOCALAPPDATA\\pnpm\","
        "\"$env:ProgramFiles\\Git\\cmd\",\"$env:ProgramFiles\\Go\\bin\",\"$env:ProgramFiles\\nodejs\","
        "\"$env:LOCALAPPDATA\\Programs\\Python\\Python313\",\"$env:LOCALAPPDATA\\Programs\\Python\\Python312\",\"$env:LOCALAPPDATA\\Programs\\Python\\Python311\""
        ") | Where-Object { $_ -and (Test-Path $_) }; "
        "$env:PATH = (($extra -join ';') + ';' + $env:PATH); "
        "$env:GOCACHE = 'C:\\ci-cache\\go-build'; "
        "$env:GOMODCACHE = 'C:\\ci-cache\\go-mod'; "
        "$env:PNPM_STORE_DIR = 'C:\\ci-cache\\pnpm'; "
        "$env:UV_CACHE_DIR = 'C:\\ci-cache\\uv'; "
        "$env:PIP_CACHE_DIR = 'C:\\ci-cache\\pip'; "
        f"Set-Location '{win_dir}'; $ErrorActionPreference = 'Continue'; "
        f"{run_cmd}; "
        "if ($null -ne $LASTEXITCODE -and $LASTEXITCODE -ne 0) { exit $LASTEXITCODE }"
    )
    proc = subprocess.run(
        ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=8", ssh_alias, ps_encoded_command(exec_ps)],
        capture_output=True,
        text=True,
        encoding="utf-8",
        errors="replace",
        timeout=timeout_sec,
    )

    if not keep_remote:
        rm_ps = f"Remove-Item -Recurse -Force -ErrorAction SilentlyContinue '{win_dir}'"
        subprocess.run(
            ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=6", ssh_alias, ps_encoded_command(rm_ps)],
            capture_output=True,
            timeout=20,
        )
    return proc.returncode, proc.stdout or "", proc.stderr or ""


def append_local_evidence(record: dict[str, Any], path: Path = DEFAULT_EVIDENCE_PATH) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("a", encoding="utf-8") as fh:
        fh.write(json.dumps(record, ensure_ascii=False) + "\n")


def cmd_status(client: HomelabMCPClient, args: argparse.Namespace) -> int:
    q: dict[str, Any] = {}
    if args.os:
        q["os"] = args.os
    if args.tools:
        q["tools"] = [t.strip() for t in args.tools.split(",") if t.strip()]
    cap = client.call_tool("homelab_compute_capacity", q)
    sched = cap.get("scheduler", {})
    print(
        f"Cluster slots: {sched.get('freeSlots', 0)}/{sched.get('totalSlots', 0)} free | "
        f"active={sched.get('activeCount', 0)} ready={sched.get('readyCount', 0)} queued={sched.get('queuedCount', 0)}"
    )
    print("\nNodes:")
    for n in cap.get("nodes", []):
        tools_str = ",".join(n.get("tools") or []) or "-"
        can_str = ",".join(n.get("canAccept") or []) or "-"
        print(
            f"  {n['id']:14s} {n.get('os','-'):7s} {n.get('status','-'):11s} "
            f"slots={n.get('freeSlots',0)}/{n.get('maxSlots',0)} "
            f"remMem={n.get('remainingMemGb',0):5.1f}G "
            f"can=[{can_str}] tools=[{tools_str}]"
        )
    wakeable = sched.get("wakeableNodes") or []
    if wakeable:
        print("\nWakeable standby pool:", ", ".join(w["id"] for w in wakeable))
    return 0


def cmd_verify_manifest(args: argparse.Namespace) -> int:
    repo = Path(args.dir).resolve()
    res = verify_acceptance_manifests(repo)
    print(json.dumps({
        "status": res.status,
        "checkedFiles": res.checked_files,
        "manifests": res.manifests,
        "errors": res.errors,
    }, ensure_ascii=False, indent=2))
    return 0 if res.status != "mismatch" else 3


def auto_detect_format(cmd: str, explicit: str) -> str:
    if explicit != "auto":
        return explicit
    low = cmd.lower()
    if "pytest" in low:
        return "pytest"
    if "go test" in low:
        return "go"
    if "node --test" in low or "npm test" in low or "npm run test" in low:
        return "node"
    if "cargo test" in low:
        return "cargo"
    return "generic"


def with_pytest_junit(cmd: str, junit_path: str) -> tuple[str, bool]:
    """Add --junitxml to a single pytest command, reaching inside a "(...)" wrapper.

    homelab-ci-local wraps every step in parentheses, and bash rejects anything appended
    after ")". Commands where a trailing flag could land elsewhere (pipes, redirects,
    comments, several commands) are returned unchanged; the caller then reads the counts
    from pytest's text output.
    """
    # Same length as cmd, with quoted text blanked out, so only real shell operators remain.
    bare = re.sub(r"\\.|'[^']*'|\"(?:\\.|[^\"\\])*\"", lambda m: "_" * len(m.group()), cmd, flags=re.S)
    start, end = 0, len(cmd)
    while True:
        while start < end and bare[start].isspace():
            start += 1
        while end > start and bare[end - 1].isspace():
            end -= 1
        if end - start < 2 or bare[start] != "(" or bare[end - 1] != ")":
            break
        start, end = start + 1, end - 1
    if "--junitxml" in cmd or start == end or re.search(r"[()<>&|;#`'\"\n]", bare[start:end]):
        return cmd, False
    return f"{cmd[start:end]} --junitxml={shlex.quote(junit_path)}", True


def cmd_run(client: HomelabMCPClient, args: argparse.Namespace) -> int:
    repo_root = Path(args.dir).resolve()
    repo_name = args.repo or repo_root.name
    commit = get_git_commit(repo_root)
    fmt = auto_detect_format(args.cmd, args.format)

    known_flaky: set[str] = set()
    if args.flaky_file and Path(args.flaky_file).is_file():
        for ln in Path(args.flaky_file).read_text(encoding="utf-8").splitlines():
            s = ln.strip()
            if s and not s.startswith("#"):
                known_flaky.add(s)

    # 1. Acceptance freeze check (fail-closed BEFORE acquiring remote compute).
    mf = verify_acceptance_manifests(repo_root) if not args.skip_manifest else ManifestCheckResult(status="none")
    if mf.status == "mismatch":
        print(f"[OFFLOAD] BLOCKED: acceptance manifest mismatch ({len(mf.errors)} error(s)):", file=sys.stderr)
        for e in mf.errors[:10]:
            print(f"  - {e}", file=sys.stderr)
        # Still record unfrozen rejection in Hub evidence if requested.
        try:
            sub = client.call_tool("homelab_task_submit", {
                "title": args.title or f"{repo_name}: {args.cmd[:60]}",
                "repo": repo_name,
                "weight": "light",
                "submittedBy": args.agent,
                "autoClaim": False,
            })
            tid = sub["task"]["id"]
            client.call_tool("homelab_task_complete", {
                "taskId": tid,
                "status": "failed",
                "exitCode": 3,
                "summary": f"MANIFEST.sha256 校验失败: {mf.errors[0]}",
                "testResult": {
                    "passed": 0, "failed": len(mf.errors), "skipped": 0,
                    "category": "unfrozen", "commit": commit, "manifest": "mismatch",
                    "failures": mf.errors[:10],
                },
            })
        except Exception as exc:
            print(f"[OFFLOAD] warn: could not record unfrozen verdict in Hub: {exc}", file=sys.stderr)
        return 3

    # 2. Transactional submit + atomic claim (or wait in queue).
    need_tools = [t.strip() for t in (args.tools or "").split(",") if t.strip()]
    submit_args: dict[str, Any] = {
        "title": args.title or f"{repo_name}: {args.cmd[:60]}",
        "repo": repo_name,
        "weight": args.weight,
        "submittedBy": args.agent,
        "autoClaim": True,
        "ttlSec": args.ttl,
    }
    if args.os:
        submit_args["needOs"] = args.os
    if need_tools:
        submit_args["needTools"] = need_tools
    if args.host:
        submit_args["preferredHost"] = args.host
    if args.priority:
        submit_args["priority"] = args.priority

    sub = client.call_tool("homelab_task_submit", submit_args)
    task = sub["task"]
    task_id = task["id"]
    lease_id = task.get("leaseId", "")
    assigned_host = task.get("assignedHost", "")
    woke_host = ""

    if task["status"] != "claimed" and args.wake:
        # Check wakeable standby pool for matching OS/host and send WoL
        cap_q: dict[str, Any] = {}
        if args.os:
            cap_q["os"] = args.os
        cap = client.call_tool("homelab_compute_capacity", cap_q)
        wake_candidates = [
            w for w in (cap.get("scheduler", {}).get("wakeableNodes") or [])
            if (not args.host or w.get("id", "").lower() == args.host.lower())
            and (not args.os or w.get("os", "").lower() == args.os.lower())
        ]
        if wake_candidates:
            woke_host = wake_candidates[0]["id"]
            print(f"[OFFLOAD] Waking standby host '{woke_host}' via homelab_wake_device...", file=sys.stderr)
            try:
                client.call_tool("homelab_wake_device", {"nodeId": woke_host})
            except Exception as exc:
                print(f"[OFFLOAD] WARN: wake call failed for {woke_host}: {exc}", file=sys.stderr)

    if task["status"] != "claimed":
        if not args.wait:
            print(
                f"[OFFLOAD] Queued task {task_id} at pos #{task.get('queuePos', '?')}: {task.get('waitReason', 'waiting')}",
                file=sys.stderr,
            )
            return 2
        deadline = time.time() + args.wait_timeout
        print(
            f"[OFFLOAD] Waiting in queue for {task_id} (pos #{task.get('queuePos', '?')}: {task.get('waitReason', '')})...",
            file=sys.stderr,
        )

        def _handle_queue_sig(_signum: int, _frame: Any) -> None:
            raise KeyboardInterrupt()

        q_prev_int = signal.signal(signal.SIGINT, _handle_queue_sig)
        q_prev_term = signal.signal(signal.SIGTERM, _handle_queue_sig)
        try:
            while time.time() < deadline:
                time.sleep(5)
                cl = client.call_tool("homelab_task_claim", {
                    "taskId": task_id,
                    "agentId": args.agent,
                    "ttlSec": args.ttl,
                })
                if cl.get("claimed"):
                    task = cl["task"]
                    lease_id = task["leaseId"]
                    assigned_host = task["assignedHost"]
                    break
        except KeyboardInterrupt:
            try:
                client.call_tool("homelab_task_complete", {
                    "taskId": task_id,
                    "status": "cancelled",
                    "summary": "排队期间收到中断信号，自动取消并释放预留槽位",
                })
            except Exception:
                pass
            print(f"[OFFLOAD] Cancelled queued task {task_id} on interrupt", file=sys.stderr)
            return 130
        finally:
            signal.signal(signal.SIGINT, q_prev_int)
            signal.signal(signal.SIGTERM, q_prev_term)
        if not lease_id:
            client.call_tool("homelab_task_complete", {
                "taskId": task_id,
                "status": "cancelled",
                "summary": f"排队超时（{args.wait_timeout}s 内无可用槽位）",
            })
            print(f"[OFFLOAD] Timed out waiting in queue for {task_id}", file=sys.stderr)
            return 2

    print(
        f"[OFFLOAD] Claimed {task_id} -> host={assigned_host} ({task.get('assignedName', assigned_host)}) "
        f"lease={lease_id} manifest={mf.status}",
        file=sys.stderr,
    )

    ssh_alias = host_to_ssh_alias(assigned_host)
    remote_work_expr, remote_cache_expr = resolve_remote_dirs(assigned_host, repo_name, task_id)
    boost_active = False
    if assigned_host.lower() in ("flash", "nucbox") and not getattr(args, "no_boost", False):
        boost_pct = getattr(args, "boost_pct", 85 if assigned_host.lower() == "nucbox" else 75)
        if manage_host_boost("acquire", assigned_host, ssh_alias, task_id, ttl=max(120, args.ttl), pct=boost_pct, reason=f"{repo_name}:{args.agent}"):
            boost_active = True
            print(f"[OFFLOAD] Boosted {assigned_host} CPU on-demand (lease={task_id}, max_perf_pct={boost_pct}%)", file=sys.stderr)

    stop_hb = threading.Event()
    progress_state = {"text": "syncing workspace"}

    def hb_loop() -> None:
        interval = max(25, min(120, args.ttl // 3))
        while not stop_hb.wait(interval):
            try:
                client.call_tool("homelab_task_heartbeat", {
                    "taskId": task_id,
                    "leaseId": lease_id,
                    "progress": progress_state["text"],
                    "extendSec": args.ttl,
                })
            except Exception:
                pass
            if boost_active:
                manage_host_boost("acquire", assigned_host, ssh_alias, task_id, ttl=max(120, args.ttl), pct=getattr(args, "boost_pct", 85 if assigned_host.lower() == "nucbox" else 75), reason=f"{repo_name}:{args.agent}")

    hb_thread = threading.Thread(target=hb_loop, daemon=True)
    hb_thread.start()

    started = time.time()
    exit_code = 1
    combined_out = ""
    parsed = ParsedTestResult(commit=commit, manifest=mf.status)
    final_status = "failed"
    summary = ""
    interrupted = {"flag": False}

    def handle_sig(signum: int, _frame: Any) -> None:
        interrupted["flag"] = True
        raise KeyboardInterrupt()

    prev_int = signal.signal(signal.SIGINT, handle_sig)
    prev_term = signal.signal(signal.SIGTERM, handle_sig)

    is_win = is_windows_target(assigned_host, args.os, task)
    try:
        if is_win:
            progress_state["text"] = f"syncing & running on Windows ({assigned_host})"
            try:
                client.call_tool("homelab_task_heartbeat", {
                    "taskId": task_id,
                    "leaseId": lease_id,
                    "progress": progress_state["text"],
                    "extendSec": args.ttl,
                })
            except Exception:
                pass
            run_cmd = args.cmd
            if fmt == "go" and "-json" not in run_cmd:
                run_cmd = run_cmd.replace("go test", "go test -json", 1)
            exit_code, win_stdout, win_stderr = run_on_windows(
                ssh_alias=ssh_alias,
                repo_root=repo_root,
                repo_name=repo_name,
                task_id=task_id,
                run_cmd=run_cmd,
                include_git=args.include_git,
                include_dist=args.include_dist,
                keep_remote=args.keep_remote,
                timeout_sec=args.timeout,
            )
            combined_out = win_stdout + ("\n" + win_stderr if win_stderr else "")
            if win_stdout:
                sys.stdout.write(win_stdout)
            if win_stderr:
                sys.stderr.write(win_stderr)
            if fmt == "go":
                parsed = parse_go_test_json(win_stdout)
            elif fmt == "node":
                parsed = parse_node_test_output(combined_out)
            elif fmt == "cargo":
                parsed = parse_cargo_test_output(combined_out)
            elif fmt == "pytest":
                parsed = parse_pytest_text_output(combined_out)
            else:
                parsed = ParsedTestResult(passed=1 if exit_code == 0 else 0, failed=0 if exit_code == 0 else 1)
            parsed.commit = commit
            parsed = classify_results(parsed, exit_code, combined_out, manifest_status=mf.status, known_flaky=known_flaky)
            final_status = "done" if (exit_code == 0 and parsed.failed == 0) else "failed"
            dur_s = round(time.time() - started, 1)
            summary = (
                f"{assigned_host} (Windows) 执行完成 ({dur_s}s): 过 {parsed.passed} / 败 {parsed.failed} / 跳 {parsed.skipped} "
                f"[{parsed.category}]"
            )
        else:
            # Resolve exact remote work path (expanding $HOME if needed) and create dirs.
            resolved = subprocess.check_output(
                [
                    "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=6", ssh_alias,
                    f"mkdir -p {remote_work_expr} {remote_cache_expr}/uv {remote_cache_expr}/go-mod {remote_cache_expr}/go-build {remote_cache_expr}/npm {remote_cache_expr}/pnpm {remote_cache_expr}/ccache {remote_cache_expr}/cargo && "
                    f"eval echo {remote_work_expr} && eval echo {remote_cache_expr}",
                ],
                text=True,
                timeout=20,
            ).strip().splitlines()
            remote_work = resolved[0].strip()
            remote_cache = resolved[1].strip() if len(resolved) > 1 else f"{remote_work}/../_cache"

            # 3. Incremental rsync mirror of local working tree to isolated remote workspace.
            rsync_cmd = ["rsync", "-az", "--delete"]
            for ex in RSYNC_EXCLUDES:
                if ex == ".git/" and args.include_git:
                    continue
                if ex == "dist/" and args.include_dist:
                    continue
                rsync_cmd.extend(["--exclude", ex])
            rsync_cmd.extend([f"{str(repo_root).rstrip('/')}/", f"{ssh_alias}:{remote_work}/"])
            subprocess.check_call(rsync_cmd, timeout=180)

            # 4. Run command remotely with warm cache envs and heartbeat update.
            progress_state["text"] = f"running on {assigned_host}"
            try:
                client.call_tool("homelab_task_heartbeat", {
                    "taskId": task_id,
                    "leaseId": lease_id,
                    "progress": progress_state["text"],
                    "extendSec": args.ttl,
                })
            except Exception:
                pass

            run_cmd = args.cmd
            remote_junit = ""
            is_compound = any(tok in run_cmd for tok in ("&&", "||", ";", "|"))
            if fmt == "pytest":
                junit_path = f"{remote_work}/.homelab-junit.xml"
                run_cmd, added = with_pytest_junit(run_cmd, junit_path)
                remote_junit = junit_path if added else ""
            elif fmt == "go" and "-json" not in run_cmd and not is_compound:
                run_cmd = run_cmd.replace("go test", "go test -json", 1)

            remote_script = (
                'export PATH="$HOME/.local/bin:/opt/homebrew/bin:/opt/rust/cargo/bin:/usr/local/bin:/usr/local/go/bin:$HOME/.cargo/bin:$PATH"; '
                '[ -d /opt/rust/rustup ] && export RUSTUP_HOME=/opt/rust/rustup; '
                f'export UV_CACHE_DIR={shlex.quote(remote_cache + "/uv")}; '
                f'export GOMODCACHE={shlex.quote(remote_cache + "/go-mod")}; '
                f'export GOCACHE={shlex.quote(remote_cache + "/go-build")}; '
                f'export npm_config_cache={shlex.quote(remote_cache + "/npm")}; '
                f'export PNPM_STORE_DIR={shlex.quote(remote_cache + "/pnpm")}; '
                f'export CCACHE_DIR={shlex.quote(remote_cache + "/ccache")}; '
                f'export CARGO_HOME={shlex.quote(remote_cache + "/cargo")}; '
                f'cd {shlex.quote(remote_work)} && {run_cmd}'
            )
            proc = subprocess.run(
                ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=6", ssh_alias, remote_script],
                capture_output=True,
                text=True,
                timeout=args.timeout,
            )
            exit_code = proc.returncode
            combined_out = (proc.stdout or "") + ("\n" + proc.stderr if proc.stderr else "")

            # Print concise output for caller visibility (skip noisy raw go-json unless requested).
            if fmt == "go" and not is_compound and not args.raw_output:
                for ln in (proc.stdout or "").splitlines():
                    if ln.startswith("{"):
                        try:
                            ev = json.loads(ln)
                            if ev.get("Action") in ("fail", "output") and ("FAIL" in ev.get("Output", "") or ev.get("Action") == "fail"):
                                sys.stdout.write(ev.get("Output", ""))
                        except Exception:
                            pass
                if proc.stderr:
                    sys.stderr.write(proc.stderr)
            else:
                if proc.stdout:
                    sys.stdout.write(proc.stdout)
                if proc.stderr:
                    sys.stderr.write(proc.stderr)

            # 5. Parse structured test output.
            junit_xml = ""
            if remote_junit:
                try:
                    junit_xml = subprocess.check_output(
                        ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", ssh_alias, f"cat {shlex.quote(remote_junit)} 2>/dev/null || true"],
                        text=True,
                        timeout=15,
                    )
                except Exception:
                    junit_xml = ""

            if junit_xml.strip().startswith("<"):
                parsed = parse_junit_xml(junit_xml)
            elif fmt == "go":
                parsed = parse_go_test_json(proc.stdout or "")
            elif fmt == "node":
                parsed = parse_node_test_output(combined_out)
            elif fmt == "cargo":
                parsed = parse_cargo_test_output(combined_out)
            elif fmt == "pytest":
                parsed = parse_pytest_text_output(combined_out)
            else:
                parsed = ParsedTestResult(passed=1 if exit_code == 0 else 0, failed=0 if exit_code == 0 else 1)

            parsed.commit = commit
            parsed = classify_results(parsed, exit_code, combined_out, manifest_status=mf.status, known_flaky=known_flaky)
            final_status = "done" if (exit_code == 0 and parsed.failed == 0) else "failed"
            dur_s = round(time.time() - started, 1)
            summary = (
                f"{assigned_host} 执行完成 ({dur_s}s): 过 {parsed.passed} / 败 {parsed.failed} / 跳 {parsed.skipped} "
                f"[{parsed.category}]"
            )

            # Optional: pull back compiled build artifacts before remote workspace cleanup.
            if exit_code == 0 and getattr(args, "sync_back", None):
                for rel in args.sync_back:
                    clean_rel = rel.strip().lstrip("/")
                    if not clean_rel or ".." in Path(clean_rel).parts:
                        continue
                    local_dest = repo_root / clean_rel
                    local_dest.parent.mkdir(parents=True, exist_ok=True)
                    src_spec = f"{ssh_alias}:{remote_work}/{clean_rel}"
                    sb = subprocess.run(
                        ["rsync", "-az", src_spec, str(local_dest.parent) + "/"],
                        capture_output=True,
                        text=True,
                        timeout=180,
                    )
                    if sb.returncode == 0:
                        print(f"[OFFLOAD] Synced artifact back: {clean_rel} <- {assigned_host}", file=sys.stderr)
                    else:
                        print(f"[OFFLOAD] WARN: sync-back failed for {clean_rel}: {sb.stderr.strip()}", file=sys.stderr)

            # Clean up isolated run workspace while preserving shared warm caches.
            if not args.keep_remote:
                subprocess.run(
                    ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", ssh_alias, f"rm -rf {shlex.quote(remote_work)}"],
                    capture_output=True,
                    timeout=15,
                )
    except KeyboardInterrupt:
        final_status = "cancelled"
        exit_code = 130
        summary = "任务被调用方中断，槽位已释放"
    except subprocess.TimeoutExpired:
        final_status = "failed"
        exit_code = 124
        parsed.category = "env"
        summary = f"远端执行超时（>{args.timeout}s）"
    except Exception as exc:
        final_status = "failed"
        exit_code = 1
        parsed.category = "env"
        summary = f"远端分流异常: {exc}"
        print(f"[OFFLOAD] ERROR: {exc}", file=sys.stderr)
    finally:
        stop_hb.set()
        if boost_active:
            manage_host_boost("release", assigned_host, ssh_alias, task_id)
            print(f"[OFFLOAD] Released {assigned_host} CPU boost lease={task_id}", file=sys.stderr)
        signal.signal(signal.SIGINT, prev_int)
        signal.signal(signal.SIGTERM, prev_term)
        # 6. Always complete & release lease in Homelab OS Hub + append local evidence.
        evidence_rec = {
            "ts": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
            "taskId": task_id,
            "repo": repo_name,
            "commit": commit,
            "host": assigned_host,
            "agent": args.agent,
            "cmd": args.cmd,
            "status": final_status,
            "exitCode": exit_code,
            "durationSec": round(time.time() - started, 2),
            "testResult": parsed.to_mcp_dict(),
            "summary": summary,
        }
        try:
            append_local_evidence(evidence_rec)
        except Exception:
            pass
        try:
            client.call_tool("homelab_task_complete", {
                "taskId": task_id,
                "leaseId": lease_id,
                "status": final_status,
                "exitCode": exit_code,
                "summary": summary[:400],
                "testResult": parsed.to_mcp_dict(),
                "evidencePath": str(DEFAULT_EVIDENCE_PATH),
            })
        except Exception as exc:
            print(f"[OFFLOAD] WARN: failed to complete task {task_id} in Hub: {exc}", file=sys.stderr)
        if args.sleep_after and (woke_host == assigned_host or is_win or assigned_host.lower() in ("leo-01", "leo-02", "leo-03", "nucbox")):
            sleep_elastic_host(assigned_host, is_win, client=client)

    print(f"[OFFLOAD] {summary}", file=sys.stderr)
    return 0 if final_status == "done" else (exit_code or 1)


def build_parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(prog="homelab-test-offload", description="Transactional Homelab compute & test offloader")
    sub = p.add_subparsers(dest="subcmd", required=True)

    sp_st = sub.add_parser("status", help="Show cluster slot headroom, toolchains, and queue")
    sp_st.add_argument("--os", choices=["linux", "macos", "windows"], default="")
    sp_st.add_argument("--tools", default="", help="Comma-separated required tools (e.g. uv,go)")

    sp_mf = sub.add_parser("verify-manifest", help="Verify tests/acceptance/*/MANIFEST.sha256 freeze integrity")
    sp_mf.add_argument("dir", nargs="?", default=".")

    sp_run = sub.add_parser("run", help="Atomically claim an idle host, sync workspace, run tests, classify & release")
    sp_run.add_argument("--cmd", required=True, help="Test/build command to run remotely")
    sp_run.add_argument("--dir", default=".", help="Local repo root to sync (default: cwd)")
    sp_run.add_argument("--repo", default="", help="Repo name label (default: directory name)")
    sp_run.add_argument("--title", default="", help="Task title shown in Homelab OS dashboard")
    sp_run.add_argument("--os", choices=["linux", "macos", "windows"], default="")
    sp_run.add_argument("--tools", default="", help="Comma-separated required tools (e.g. uv,pytest or go,node)")
    sp_run.add_argument("--host", default="", help="Optional preferred host id (e.g. flash, m4a)")
    sp_run.add_argument("--weight", choices=["light", "medium", "heavy"], default="medium")
    sp_run.add_argument("--priority", type=int, default=50)
    sp_run.add_argument("--agent", default=os.environ.get("HOMELAB_AGENT_ID", "ai-agent"))
    sp_run.add_argument("--format", choices=["auto", "pytest", "go", "node", "cargo", "generic"], default="auto")
    sp_run.add_argument("--ttl", type=int, default=900, help="Lease TTL seconds (default 900)")
    sp_run.add_argument("--timeout", type=int, default=1200, help="Remote command timeout seconds (default 1200)")
    sp_run.add_argument("--wait", action="store_true", default=True, help="Wait in queue if slots are full")
    sp_run.add_argument("--no-wait", dest="wait", action="store_false")
    sp_run.add_argument("--wait-timeout", type=int, default=600)
    sp_run.add_argument("--wake", action="store_true", help="Auto-wake matching standby elastic host (e.g. n305 / leo-01) via WoL when no online slot fits")
    sp_run.add_argument("--sleep-after", action="store_true", help="Return elastic host (Windows n305 S3 / Linux K3s S5) to sleep after lease release")
    sp_run.add_argument("--flaky-file", default="", help="Optional path to known-flaky test names")
    sp_run.add_argument("--skip-manifest", action="store_true")
    sp_run.add_argument("--include-git", action="store_true", help="Include .git directory in rsync mirror")
    sp_run.add_argument("--boost-pct", type=int, default=75, help="On-demand CPU max_perf_pct when running on flash (default: 75)")
    sp_run.add_argument("--no-boost", action="store_true", help="Keep flash in 2.4GHz ECO mode even during compute offload")
    sp_run.add_argument("--include-dist", action="store_true", help="Include committed dist/ directories in sync")
    sp_run.add_argument("--sync-back", action="append", default=[], help="Relative path(s) of build artifacts to rsync back to local workspace on success")
    sp_run.add_argument("--keep-remote", action="store_true")
    sp_run.add_argument("--raw-output", action="store_true")
    return p


def main(argv: list[str] | None = None) -> int:
    parser = build_parser()
    args = parser.parse_args(argv)
    if args.subcmd == "verify-manifest":
        return cmd_verify_manifest(args)
    url, tok = load_mcp_credentials()
    client = HomelabMCPClient(url, tok)
    if args.subcmd == "status":
        return cmd_status(client, args)
    if args.subcmd == "run":
        return cmd_run(client, args)
    return 1


if __name__ == "__main__":
    raise SystemExit(main())
