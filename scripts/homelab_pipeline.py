#!/usr/bin/env python3
"""HomeLab Pro — Parallel Multi-Node Compile & Local CI/CD Pipeline Engine.

Fans out independent build/test stages concurrently across the N100-scheduled
Linux compile cluster (leo-03 / leo-01 / leo-02 + flash), verifies everything
locally BEFORE pushing to GitHub, writes durable run reports + verified-commit
receipts, and exposes clean JSON output for the unified Homelab MCP server.

Usage:
  homelab-pipeline plan   [--dir PATH] [--json]
  homelab-pipeline run    [--dir PATH] [--stages s1,s2] [--wake] [--sleep-after] [--push] [--json]
  homelab-pipeline status [--run-id ID] [--limit 10] [--json]
"""
from __future__ import annotations

import argparse
import concurrent.futures
import json
import os
import re
import subprocess
import sys
import time
import uuid
from dataclasses import asdict, dataclass, field
from pathlib import Path
from typing import Any

OFFLOAD_BIN = Path.home() / "bin" / "homelab-test-offload"
STATE_DIR = Path.home() / ".local" / "state" / "homelab-ci"
PIPELINE_DIR = STATE_DIR / "pipelines"
RECEIPT_FILE = STATE_DIR / "verified-commits.jsonl"


@dataclass
class PipelineStage:
    name: str
    cmd: str
    os: str = "linux"
    tools: str = ""
    weight: str = "heavy"
    fmt: str = "generic"
    host: str = ""
    sync_back: list[str] = field(default_factory=list)
    include_git: bool = False
    include_dist: bool = False
    timeout: int = 1200


@dataclass
class StageResult:
    name: str
    cmd: str
    host: str = ""
    status: str = "pending"  # pass | fail | skipped
    exit_code: int = -1
    duration_sec: float = 0.0
    summary: str = ""
    output_tail: str = ""


def git_info(repo_dir: Path) -> tuple[str, str]:
    try:
        sha = subprocess.check_output(
            ["git", "-C", str(repo_dir), "rev-parse", "HEAD"],
            text=True,
            stderr=subprocess.DEVNULL,
            timeout=5,
        ).strip()
        dirty = bool(
            subprocess.check_output(
                ["git", "-C", str(repo_dir), "status", "--porcelain"],
                text=True,
                stderr=subprocess.DEVNULL,
                timeout=5,
            ).strip()
        )
        return sha, ("dirty" if dirty else "clean")
    except Exception:
        return "nogit", "unknown"


def detect_stages(repo_dir: Path) -> list[PipelineStage]:
    # 1. Explicit repo config (.homelab-pipeline.json) takes precedence
    cfg_path = repo_dir / ".homelab-pipeline.json"
    if cfg_path.is_file():
        raw = json.loads(cfg_path.read_text(encoding="utf-8"))
        out: list[PipelineStage] = []
        for item in raw.get("stages") or []:
            out.append(
                PipelineStage(
                    name=str(item["name"]),
                    cmd=str(item["cmd"]),
                    os=str(item.get("os", "linux")),
                    tools=str(item.get("tools", "")),
                    weight=str(item.get("weight", "heavy")),
                    fmt=str(item.get("format", "generic")),
                    host=str(item.get("host", "")),
                    sync_back=list(item.get("syncBack") or []),
                    include_git=bool(item.get("includeGit", False)),
                    include_dist=bool(item.get("includeDist", False)),
                    timeout=int(item.get("timeout", 1200)),
                )
            )
        if out:
            return out

    stages: list[PipelineStage] = []

    # 2. Go module at root or agent/
    go_dir = "." if (repo_dir / "go.mod").is_file() else ("agent" if (repo_dir / "agent" / "go.mod").is_file() else "")
    if go_dir:
        prefix = "" if go_dir == "." else f"cd {go_dir} && "
        stages.append(
            PipelineStage(
                name="go-test",
                cmd=f"{prefix}go vet ./... && go test -count=1 ./...",
                os="linux",
                tools="go",
                weight="heavy",
                fmt="go",
            )
        )
        stages.append(
            PipelineStage(
                name="go-build",
                cmd=f"{prefix}GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /tmp/_hl_pipe_bin . && rm -f /tmp/_hl_pipe_bin",
                os="linux",
                tools="go",
                weight="heavy",
                fmt="generic",
            )
        )

    # 3. Node / TypeScript / Vite frontend
    pkg_path = repo_dir / "package.json"
    if pkg_path.is_file():
        try:
            pkg = json.loads(pkg_path.read_text(encoding="utf-8"))
        except Exception:
            pkg = {}
        scripts = pkg.get("scripts") or {}
        use_pnpm = (repo_dir / "pnpm-lock.yaml").is_file()
        pm = "pnpm" if use_pnpm else "npm"
        install_cmd = "pnpm install --frozen-lockfile --prefer-offline" if use_pnpm else "npm ci"
        parts = [install_cmd]
        if "lint" in scripts:
            parts.append(f"{pm} run lint")
        if "build" in scripts:
            parts.append(f"{pm} run build")
        if "test" in scripts and "vitest" not in str(scripts.get("test", "")).lower():
            test_script = str(scripts.get("test", ""))
            if go_dir and "go test" in test_script:
                # Avoid re-running Go tests inside web-ci when go-test runs in parallel
                if "node --test" in test_script and (repo_dir / "tests").is_dir():
                    parts.append("node --test tests/*.test.mjs")
            else:
                parts.append(f"{pm} test")
        if len(parts) > 1:
            stages.append(
                PipelineStage(
                    name="web-ci",
                    cmd=" && ".join(parts),
                    os="linux",
                    tools="node,pnpm" if use_pnpm else "node",
                    weight="heavy",
                    fmt="generic",
                )
            )

    # 4. Rust workspace / crate
    if (repo_dir / "Cargo.toml").is_file():
        stages.append(
            PipelineStage(
                name="rust-test",
                cmd="cargo test",
                os="linux",
                tools="cargo",
                weight="heavy",
                fmt="cargo",
            )
        )
        stages.append(
            PipelineStage(
                name="rust-release",
                cmd="cargo build --release",
                os="linux",
                tools="cargo",
                weight="heavy",
                fmt="generic",
            )
        )

    # 5. Python (uv / pytest)
    if (repo_dir / "pyproject.toml").is_file():
        stages.append(
            PipelineStage(
                name="python-test",
                cmd="uv run pytest -q",
                os="linux",
                tools="uv",
                weight="heavy",
                fmt="pytest",
            )
        )

    # 6. C/C++ CMake
    if (repo_dir / "CMakeLists.txt").is_file():
        stages.append(
            PipelineStage(
                name="cmake-build",
                cmd="cmake -B build-hl -G Ninja && cmake --build build-hl && rm -rf build-hl",
                os="linux",
                tools="cmake,ninja",
                weight="heavy",
                fmt="generic",
            )
        )

    # 7. Native macOS / Swift package -> run directly locally on M5
    if (repo_dir / "Package.swift").is_file():
        stages.append(
            PipelineStage(
                name="macos-swift",
                cmd="swift test",
                os="macos",
                tools="swift",
                weight="medium",
                fmt="generic",
                host="m5-local",
            )
        )

    return stages


def parse_claimed_host(text: str) -> str:
    m = re.search(r"\[OFFLOAD\]\s+Claimed\s+\S+\s+->\s+host=([^\s(]+)", text)
    return m.group(1) if m else ""


def parse_offload_summary(text: str) -> str:
    lines = [ln.strip() for ln in text.splitlines() if "[OFFLOAD]" in ln]
    for ln in reversed(lines):
        if "执行完成" in ln or "ERROR:" in ln:
            return ln
    return lines[-1] if lines else ""


def run_one_stage(
    stage: PipelineStage,
    repo_dir: Path,
    repo_name: str,
    run_id: str,
    agent_id: str,
    wake: bool,
    stagger_sec: float,
    quiet: bool,
) -> StageResult:
    # Native macOS stages run directly on local M5 workstation (keep M4a dedicated to 24x7 small AI models).
    if stage.os.lower() == "macos" and sys.platform == "darwin":
        t0 = time.monotonic()
        try:
            proc = subprocess.run(
                ["bash", "-lc", stage.cmd],
                cwd=str(repo_dir),
                capture_output=True,
                text=True,
                timeout=stage.timeout,
            )
        except subprocess.TimeoutExpired as exc:
            dur = round(time.monotonic() - t0, 1)
            raw_out = (exc.stdout or b"") if isinstance(exc.stdout, (bytes, bytearray)) else (exc.stdout or "")
            raw_err = (exc.stderr or b"") if isinstance(exc.stderr, (bytes, bytearray)) else (exc.stderr or "")
            if isinstance(raw_out, (bytes, bytearray)):
                raw_out = raw_out.decode("utf-8", errors="replace")
            if isinstance(raw_err, (bytes, bytearray)):
                raw_err = raw_err.decode("utf-8", errors="replace")
            tail_lines = [ln for ln in (raw_out + "\n" + raw_err).splitlines() if ln.strip()][-20:]
            summary = f"[LOCAL-M5] TIMEOUT after {stage.timeout}s (exit=124)"
            if not quiet:
                print(f"[PIPELINE] FAIL stage={stage.name} host=m5-local ({dur}s) {summary}", file=sys.stderr)
            return StageResult(
                name=stage.name,
                cmd=stage.cmd,
                host="m5-local",
                status="fail",
                exit_code=124,
                duration_sec=dur,
                summary=summary,
                output_tail="\n".join(tail_lines),
            )
        dur = round(time.monotonic() - t0, 1)
        combined = (proc.stdout or "") + ("\n" + proc.stderr if proc.stderr else "")
        tail_lines = [ln for ln in combined.splitlines() if ln.strip()][-20:]
        ok = proc.returncode == 0
        summary = f"[LOCAL-M5] macOS 本地执行完成 ({dur}s): exit={proc.returncode}"
        if not quiet:
            tag = "PASS" if ok else "FAIL"
            print(f"[PIPELINE] {tag} stage={stage.name} host=m5-local ({dur}s) {summary}", file=sys.stderr)
        return StageResult(
            name=stage.name,
            cmd=stage.cmd,
            host="m5-local",
            status="pass" if ok else "fail",
            exit_code=proc.returncode,
            duration_sec=dur,
            summary=summary,
            output_tail="\n".join(tail_lines),
        )

    if stagger_sec > 0:
        time.sleep(stagger_sec)
    t0 = time.monotonic()
    # Windows stages route exclusively to dedicated Win11 test node n305.
    target_host = stage.host or ("n305" if stage.os.lower() == "windows" else "")
    cmd = [
        str(OFFLOAD_BIN),
        "run",
        "--dir", str(repo_dir),
        "--repo", repo_name,
        "--title", f"Pipeline[{run_id[-6:]}] {repo_name}:{stage.name}",
        "--os", stage.os,
        "--weight", stage.weight,
        "--format", stage.fmt,
        "--agent", f"{agent_id}:{stage.name}",
        "--timeout", str(stage.timeout),
        "--skip-manifest",
        "--cmd", stage.cmd,
    ]
    if stage.tools:
        cmd += ["--tools", stage.tools]
    if target_host:
        cmd += ["--host", target_host]
    if wake:
        cmd.append("--wake")
    if stage.include_git:
        cmd.append("--include-git")
    if stage.include_dist:
        cmd.append("--include-dist")
    for sb in stage.sync_back:
        cmd += ["--sync-back", sb]

    proc = subprocess.run(cmd, capture_output=True, text=True)
    dur = round(time.monotonic() - t0, 1)
    combined = (proc.stdout or "") + ("\n" + proc.stderr if proc.stderr else "")
    host = parse_claimed_host(combined)
    summary = parse_offload_summary(combined) or (f"exit={proc.returncode}")
    tail_lines = [ln for ln in combined.splitlines() if ln.strip()][-20:]
    ok = proc.returncode == 0
    if not quiet:
        tag = "PASS" if ok else "FAIL"
        print(f"[PIPELINE] {tag} stage={stage.name} host={host or '?'} ({dur}s) {summary}", file=sys.stderr)
    return StageResult(
        name=stage.name,
        cmd=stage.cmd,
        host=host,
        status="pass" if ok else "fail",
        exit_code=proc.returncode,
        duration_sec=dur,
        summary=summary,
        output_tail="\n".join(tail_lines),
    )


def save_run_report(report: dict[str, Any]) -> Path:
    PIPELINE_DIR.mkdir(parents=True, exist_ok=True)
    dest = PIPELINE_DIR / f"{report['runId']}.json"
    tmp = dest.with_suffix(".tmp")
    tmp.write_text(json.dumps(report, ensure_ascii=False, indent=2), encoding="utf-8")
    tmp.replace(dest)
    return dest


def record_verified_commit(repo_name: str, sha: str, mode: str, duration_sec: float) -> None:
    if not sha or sha in ("nogit", "dirty"):
        return
    STATE_DIR.mkdir(parents=True, exist_ok=True)
    rec = {
        "ts": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "repo": repo_name,
        "sha": sha,
        "mode": mode,
        "status": "pass",
        "durationSec": duration_sec,
    }
    with RECEIPT_FILE.open("a", encoding="utf-8") as f:
        f.write(json.dumps(rec, ensure_ascii=False, separators=(",", ":")) + "\n")


def sleep_used_elastic_hosts(hosts: set[str], quiet: bool) -> list[str]:
    slept: list[str] = []
    for h in sorted(hosts):
        hl = h.lower()
        if hl == "n305":
            import base64
            ps = (
                "if (Get-ScheduledTask -TaskName 'HomelabSleepS3' -ErrorAction SilentlyContinue) { "
                "Start-ScheduledTask -TaskName 'HomelabSleepS3' "
                "} else { "
                "Start-Process -WindowStyle Hidden powershell -ArgumentList '-NoProfile -Command \"Start-Sleep 2; rundll32.exe powrprof.dll,SetSuspendState 0,1,0\"' "
                "}"
            )
            enc = base64.b64encode(ps.encode("utf-16le")).decode("ascii")
            r = subprocess.run(
                ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=6", "n305", f"powershell -NoProfile -EncodedCommand {enc}"],
                capture_output=True,
                timeout=15,
            )
            if r.returncode == 0:
                slept.append(h)
                if not quiet:
                    print("[PIPELINE] Requested Windows S3 sleep on test node n305", file=sys.stderr)
            continue
        # Formally verified Wave-9 SleepAfterGuard: NEVER power off 24x7 nodes (flash/nucbox/m4a/m5/NAS).
        # Only sleep true standby_wakeable Linux K3s elastic compile nodes (leo-01/leo-02/leo-03).
        if hl not in ("leo-01", "leo-02", "leo-03"):
            continue
        r = subprocess.run(
            ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", h, "nohup sh -c 'sleep 2 && sudo -n systemctl poweroff' </dev/null >/dev/null 2>&1 &"],
            capture_output=True,
            timeout=10,
        )
        if r.returncode == 0:
            slept.append(h)
            if not quiet:
                print(f"[PIPELINE] Requested S5 sleep on elastic node {h}", file=sys.stderr)
    return slept


def cmd_plan(args: argparse.Namespace) -> int:
    repo_dir = Path(args.dir).expanduser().resolve()
    stages = detect_stages(repo_dir)
    if args.stages:
        wanted = {s.strip() for s in args.stages.split(",") if s.strip()}
        stages = [s for s in stages if s.name in wanted]
    payload = {
        "ok": True,
        "repo": args.repo or repo_dir.name,
        "dir": str(repo_dir),
        "stages": [asdict(s) for s in stages],
    }
    if args.as_json:
        print(json.dumps(payload, ensure_ascii=False, indent=2))
    else:
        print(f"Pipeline plan for {payload['repo']} ({len(stages)} parallel stages):")
        for s in stages:
            print(f"  - {s.name:14s} os={s.os} tools={s.tools or '-'} weight={s.weight} :: {s.cmd}")
    return 0


def cmd_status(args: argparse.Namespace) -> int:
    PIPELINE_DIR.mkdir(parents=True, exist_ok=True)
    if args.run_id:
        p = PIPELINE_DIR / f"{args.run_id}.json"
        if not p.is_file():
            out = {"ok": False, "error": f"pipeline run {args.run_id} not found"}
            print(json.dumps(out, ensure_ascii=False))
            return 1
        data = json.loads(p.read_text(encoding="utf-8"))
        print(json.dumps(data, ensure_ascii=False, indent=2))
        return 0

    files = sorted(PIPELINE_DIR.glob("pipe_*.json"), key=lambda x: x.stat().st_mtime, reverse=True)[: max(1, args.limit)]
    runs = []
    for f in files:
        try:
            d = json.loads(f.read_text(encoding="utf-8"))
            runs.append({
                "runId": d.get("runId"),
                "repo": d.get("repo"),
                "sha": (d.get("sha") or "")[:8],
                "status": d.get("status"),
                "durationSec": d.get("durationSec"),
                "hosts": d.get("hosts"),
                "stages": [{k: s.get(k) for k in ("name", "host", "status", "duration_sec")} for s in (d.get("stages") or [])],
                "finishedAt": d.get("finishedAt"),
            })
        except Exception:
            continue
    out = {"ok": True, "count": len(runs), "runs": runs}
    if args.as_json:
        print(json.dumps(out, ensure_ascii=False, indent=2))
    else:
        for r in runs:
            print(f"{r['runId']}  {r['status']:4s}  {r['repo']}@{r['sha']}  {r['durationSec']}s  hosts={','.join(r['hosts'] or [])}")
    return 0


def cmd_run(args: argparse.Namespace) -> int:
    repo_dir = Path(args.dir).expanduser().resolve()
    if not repo_dir.is_dir():
        err = {"ok": False, "error": f"directory not found: {repo_dir}"}
        print(json.dumps(err, ensure_ascii=False))
        return 2

    repo_name = args.repo or repo_dir.name
    sha, tree_state = git_info(repo_dir)
    stages = detect_stages(repo_dir)
    if args.stages:
        wanted = {s.strip() for s in args.stages.split(",") if s.strip()}
        stages = [s for s in stages if s.name in wanted]
    if args.custom_cmd:
        stages = [
            PipelineStage(
                name="custom-build",
                cmd=args.custom_cmd,
                os="linux",
                tools=args.tools or "",
                weight="heavy",
                fmt="generic",
                sync_back=list(args.sync_back or []),
            )
        ]
    if not stages:
        err = {"ok": False, "error": f"no build/test stages detected in {repo_dir}"}
        print(json.dumps(err, ensure_ascii=False))
        return 2

    if args.dry_run:
        return cmd_plan(args)

    run_id = args.run_id or f"pipe_{time.strftime('%Y%m%d_%H%M%S')}_{uuid.uuid4().hex[:6]}"
    started_at = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
    max_par = max(1, min(len(stages), args.max_parallel))

    # Async launch: write initial running report and detach worker immediately so MCP clients never time out.
    if args.async_mode:
        PIPELINE_DIR.mkdir(parents=True, exist_ok=True)
        log_path = PIPELINE_DIR / f"{run_id}.log"
        init_report: dict[str, Any] = {
            "ok": True,
            "runId": run_id,
            "repo": repo_name,
            "dir": str(repo_dir),
            "sha": sha,
            "treeState": tree_state,
            "status": "running",
            "durationSec": 0.0,
            "parallelWidth": max_par,
            "hosts": [],
            "stages": [{"name": s.name, "cmd": s.cmd, "status": "running"} for s in stages],
            "startedAt": started_at,
            "logPath": str(log_path),
        }
        report_path = save_run_report(init_report)
        child_cmd = [
            sys.executable,
            str(Path(__file__).resolve()),
            "run",
            "--dir", str(repo_dir),
            "--repo", repo_name,
            "--run-id", run_id,
            "--max-parallel", str(max_par),
            "--agent", args.agent,
        ]
        if args.stages:
            child_cmd += ["--stages", args.stages]
        if args.custom_cmd:
            child_cmd += ["--cmd", args.custom_cmd]
        if args.tools:
            child_cmd += ["--tools", args.tools]
        for sb in (args.sync_back or []):
            child_cmd += ["--sync-back", sb]
        child_cmd.append("--wake" if args.wake else "--no-wake")
        if args.sleep_after:
            child_cmd.append("--sleep-after")
        if args.push:
            child_cmd.append("--push")
        with log_path.open("ab") as lf:
            proc = subprocess.Popen(
                child_cmd,
                stdin=subprocess.DEVNULL,
                stdout=lf,
                stderr=subprocess.STDOUT,
                start_new_session=True,
            )
        init_report["launched"] = True
        init_report["pid"] = proc.pid
        init_report["reportPath"] = str(report_path)
        print(json.dumps(init_report, ensure_ascii=False))
        return 0

    t0 = time.monotonic()
    # Persist initial in-flight status so `homelab-pipeline status` shows live progress
    save_run_report({
        "ok": True,
        "runId": run_id,
        "repo": repo_name,
        "dir": str(repo_dir),
        "sha": sha,
        "treeState": tree_state,
        "status": "running",
        "durationSec": 0.0,
        "parallelWidth": max_par,
        "hosts": [],
        "stages": [{"name": s.name, "cmd": s.cmd, "status": "running"} for s in stages],
        "startedAt": started_at,
    })
    if not args.as_json:
        print(
            f"[PIPELINE] Start {run_id} repo={repo_name}@{sha[:8]}({tree_state}) "
            f"stages={[s.name for s in stages]} max_parallel={max_par}",
            file=sys.stderr,
        )

    results: list[StageResult] = []
    with concurrent.futures.ThreadPoolExecutor(max_workers=max_par) as ex:
        futs = [
            ex.submit(
                run_one_stage,
                st,
                repo_dir,
                repo_name,
                run_id,
                args.agent,
                args.wake,
                idx * 0.45,  # small stagger so N100 scheduler spreads stages cleanly across distinct idle nodes
                args.as_json,
            )
            for idx, st in enumerate(stages)
        ]
        for st, fut in zip(stages, futs):
            try:
                results.append(fut.result())
            except subprocess.TimeoutExpired:
                results.append(StageResult(
                    name=st.name, cmd=st.cmd, host=st.host or "unknown", status="fail",
                    exit_code=124, duration_sec=float(st.timeout),
                    summary=f"[TIMEOUT] stage={st.name} exceeded {st.timeout}s",
                ))
            except Exception as exc:
                results.append(StageResult(
                    name=st.name, cmd=st.cmd, host=st.host or "unknown", status="fail",
                    exit_code=1, duration_sec=0.0,
                    summary=f"[ERROR] stage={st.name} worker exception: {exc}",
                ))

    total_sec = round(time.monotonic() - t0, 1)
    all_pass = all(r.status == "pass" for r in results)
    hosts_used = sorted({r.host for r in results if r.host})

    push_result: dict[str, Any] | None = None
    if all_pass and tree_state == "clean":
        record_verified_commit(repo_name, sha, f"homelab-pipeline({','.join(hosts_used)})", total_sec)
        if args.push:
            p = subprocess.run(
                ["git", "-C", str(repo_dir), "push"],
                capture_output=True,
                text=True,
                timeout=120,
            )
            push_result = {
                "attempted": True,
                "ok": p.returncode == 0,
                "exitCode": p.returncode,
                "output": ((p.stdout or "") + "\n" + (p.stderr or "")).strip()[-800:],
            }
            if p.returncode != 0:
                all_pass = False

    slept_hosts: list[str] = []
    if args.sleep_after and hosts_used:
        slept_hosts = sleep_used_elastic_hosts(set(hosts_used), args.as_json)

    report: dict[str, Any] = {
        "ok": all_pass,
        "runId": run_id,
        "repo": repo_name,
        "dir": str(repo_dir),
        "sha": sha,
        "treeState": tree_state,
        "status": "pass" if all_pass else "fail",
        "durationSec": total_sec,
        "parallelWidth": max_par,
        "hosts": hosts_used,
        "stages": [asdict(r) for r in results],
        "verifiedReceiptRecorded": bool(all_pass and tree_state == "clean"),
        "push": push_result,
        "sleptHosts": slept_hosts,
        "startedAt": started_at,
        "finishedAt": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
    }
    report_path = save_run_report(report)
    report["reportPath"] = str(report_path)

    if args.as_json:
        print(json.dumps(report, ensure_ascii=False))
    else:
        print(
            f"[PIPELINE] {'PASS' if all_pass else 'FAIL'} {run_id} ({total_sec}s) "
            f"hosts={','.join(hosts_used) or '-'} report={report_path}",
            file=sys.stderr,
        )
    return 0 if all_pass else 1


def main() -> int:
    ap = argparse.ArgumentParser(description="HomeLab Pro parallel multi-node compile & local CI/CD pipeline")
    sub = ap.add_subparsers(dest="subcmd", required=True)

    p_plan = sub.add_parser("plan", help="Preview detected parallel stages for a repository")
    p_plan.add_argument("--dir", default=".")
    p_plan.add_argument("--repo", default="")
    p_plan.add_argument("--stages", default="")
    p_plan.add_argument("--json", action="store_true", dest="as_json")

    p_run = sub.add_parser("run", help="Run parallel stages across N100-scheduled Homelab Linux nodes")
    p_run.add_argument("--dir", default=".")
    p_run.add_argument("--repo", default="")
    p_run.add_argument("--stages", default="", help="Optional comma-separated stage names to run")
    p_run.add_argument("--cmd", dest="custom_cmd", default="", help="Optional single custom compile/test command")
    p_run.add_argument("--tools", default="", help="Tools required for --cmd")
    p_run.add_argument("--sync-back", action="append", default=[])
    p_run.add_argument("--max-parallel", type=int, default=3)
    p_run.add_argument("--agent", default=os.environ.get("HOMELAB_AGENT_ID", "homelab-pipeline"))
    p_run.add_argument("--wake", action="store_true", default=True)
    p_run.add_argument("--no-wake", dest="wake", action="store_false")
    p_run.add_argument("--sleep-after", action="store_true")
    p_run.add_argument("--push", action="store_true", help="Automatically git push ONLY if every parallel stage passes")
    p_run.add_argument("--dry-run", action="store_true")
    p_run.add_argument("--async", action="store_true", dest="async_mode", help="Launch detached and return runId immediately")
    p_run.add_argument("--run-id", default="", help="Internal/explicit run ID")
    p_run.add_argument("--json", action="store_true", dest="as_json")

    p_st = sub.add_parser("status", help="Inspect recent pipeline runs")
    p_st.add_argument("--run-id", default="")
    p_st.add_argument("--limit", type=int, default=10)
    p_st.add_argument("--json", action="store_true", dest="as_json")

    args = ap.parse_args()
    if args.subcmd == "plan":
        return cmd_plan(args)
    if args.subcmd == "status":
        return cmd_status(args)
    return cmd_run(args)


if __name__ == "__main__":
    raise SystemExit(main())
