#!/usr/bin/env python3
"""HomeLab Pro — Unified 4-Node Domestic Flash Agent Dispatcher.

Dispatches read-only analysis or --exec remote tasks to Leo's 4 Omarchy Linux
nodes running 4 domestic Flash AI agents, either individually or concurrently
across all 4 models for side-by-side comparison:

  - a1706  (MBP 2017)   -> ~/.local/bin/qwen-worker  (qwen3.8-flash)
  - a1398  (MBP 2015)   -> ~/.local/bin/kimi-worker  (kimi-code/k3.2-flash)
  - a1278  (MBP 2011)   -> ~/.local/bin/dsh-worker   (DeepSeek headless)
  - nucbox (GMKtec N100)-> ~/.local/bin/mcode-worker (MiniMax-M3.1-Flash)

Usage:
  homelab-flash status [--json]
  homelab-flash run --node a1706|a1398|a1278|nucbox|all [--exec] [--timeout 90] [--json] "<prompt>"
"""
from __future__ import annotations

import argparse
import concurrent.futures
import json
import shlex
import subprocess
import sys
import time
from typing import Any

FLASH_NODES: dict[str, dict[str, str]] = {
    "a1706": {
        "ssh": "a1706",
        "label": "Omarchy A1706 (MBP 2017)",
        "agent": "qwen",
        "model": "qwen3.8-flash",
        "worker": "$HOME/.local/bin/qwen-worker",
        "role": "轻量随身机 / 沙发运维终端",
    },
    "a1398": {
        "ssh": "a1398",
        "label": "Omarchy A1398 (MBP 2015)",
        "agent": "kimi",
        "model": "kimi-code/k3.2-flash",
        "worker": "$HOME/.local/bin/kimi-worker",
        "role": "Linux 固定开发机 / PR 编译",
    },
    "a1278": {
        "ssh": "a1278",
        "label": "Omarchy A1278 (MBP 2011)",
        "agent": "dsh",
        "model": "deepseek-headless",
        "worker": "$HOME/.local/bin/dsh-worker",
        "role": "机房工具机 / 网络串口排障",
    },
    "nucbox": {
        "ssh": "nucbox",
        "label": "Omarchy NucBox (N100)",
        "agent": "mcode",
        "model": "MiniMax-M3.1-Flash",
        "worker": "$HOME/.local/bin/mcode-worker",
        "role": "24×7 常驻无头批处理节点",
    },
}


def probe_node(node_id: str) -> dict[str, Any]:
    meta = FLASH_NODES[node_id]
    t0 = time.monotonic()
    remote = f'test -x {meta["worker"]} && hostname && echo READY || echo MISSING'
    try:
        r = subprocess.run(
            ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", meta["ssh"], remote],
            capture_output=True,
            text=True,
            timeout=10,
        )
        ms = int((time.monotonic() - t0) * 1000)
        lines = [ln.strip() for ln in (r.stdout or "").splitlines() if ln.strip()]
        ready = r.returncode == 0 and bool(lines) and lines[-1] == "READY"
        return {
            "node": node_id,
            "label": meta["label"],
            "agent": meta["agent"],
            "model": meta["model"],
            "role": meta["role"],
            "online": r.returncode == 0,
            "ready": ready,
            "hostname": lines[0] if len(lines) >= 2 else "",
            "latencyMs": ms,
            "error": "" if ready else (r.stderr or r.stdout or f"exit={r.returncode}").strip()[:200],
        }
    except Exception as exc:
        return {
            "node": node_id,
            "label": meta["label"],
            "agent": meta["agent"],
            "model": meta["model"],
            "role": meta["role"],
            "online": False,
            "ready": False,
            "hostname": "",
            "latencyMs": int((time.monotonic() - t0) * 1000),
            "error": str(exc)[:200],
        }


def run_node(node_id: str, prompt: str, allow_exec: bool, timeout_sec: int) -> dict[str, Any]:
    meta = FLASH_NODES[node_id]
    t0 = time.monotonic()
    exec_flag = "--exec " if allow_exec else ""
    remote_cmd = f'export PATH="$HOME/.local/bin:/usr/local/bin:/usr/bin:/bin"; {meta["worker"]} {exec_flag}{shlex.quote(prompt)}'
    try:
        r = subprocess.run(
            ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=6", meta["ssh"], remote_cmd],
            capture_output=True,
            text=True,
            errors="replace",
            timeout=timeout_sec,
        )
        dur = round(time.monotonic() - t0, 1)
        out = (r.stdout or "").strip()
        err = (r.stderr or "").strip()
        if len(out) > 8000:
            out = out[:8000] + "\n...[truncated]"
        if len(err) > 1200:
            err = err[-1200:]
        return {
            "node": node_id,
            "agent": meta["agent"],
            "model": meta["model"],
            "mode": "exec" if allow_exec else "plan",
            "ok": r.returncode == 0,
            "exitCode": r.returncode,
            "durationSec": dur,
            "output": out,
            "stderr": err if r.returncode != 0 else "",
        }
    except subprocess.TimeoutExpired:
        return {
            "node": node_id,
            "agent": meta["agent"],
            "model": meta["model"],
            "mode": "exec" if allow_exec else "plan",
            "ok": False,
            "exitCode": 124,
            "durationSec": round(time.monotonic() - t0, 1),
            "output": "",
            "stderr": f"timed out after {timeout_sec}s",
        }
    except Exception as exc:
        return {
            "node": node_id,
            "agent": meta["agent"],
            "model": meta["model"],
            "mode": "exec" if allow_exec else "plan",
            "ok": False,
            "exitCode": 1,
            "durationSec": round(time.monotonic() - t0, 1),
            "output": "",
            "stderr": str(exc)[:300],
        }


def cmd_status(as_json: bool) -> int:
    with concurrent.futures.ThreadPoolExecutor(max_workers=4) as ex:
        results = list(ex.map(probe_node, FLASH_NODES.keys()))
    ready_count = sum(1 for r in results if r["ready"])
    payload = {"ok": ready_count > 0, "ready": ready_count, "total": len(results), "nodes": results}
    if as_json:
        print(json.dumps(payload, ensure_ascii=False, indent=2))
    else:
        print(f"HomeLab Domestic Flash Fleet ({ready_count}/{len(results)} ready):")
        for r in results:
            mark = "OK  " if r["ready"] else "DOWN"
            print(f"  [{mark}] {r['node']:6s}  {r['agent']:5s}  {r['model']:22s}  {r['latencyMs']:4d}ms  {r['role']}")
            if r["error"]:
                print(f"         err: {r['error']}")
    return 0 if ready_count > 0 else 1


def cmd_run(args: argparse.Namespace) -> int:
    node_arg = args.node.strip().lower()
    if node_arg == "all":
        targets = list(FLASH_NODES.keys())
    else:
        targets = [n.strip() for n in node_arg.split(",") if n.strip()]
        invalid = [n for n in targets if n not in FLASH_NODES]
        if invalid or not targets:
            out = {"ok": False, "error": f"invalid node(s): {invalid}; valid: {', '.join(FLASH_NODES.keys())}, all"}
            print(json.dumps(out, ensure_ascii=False))
            return 2

    prompt = " ".join(args.prompt).strip()
    if not prompt:
        print(json.dumps({"ok": False, "error": "prompt is required"}, ensure_ascii=False))
        return 2

    t0 = time.monotonic()
    with concurrent.futures.ThreadPoolExecutor(max_workers=len(targets)) as ex:
        futs = [ex.submit(run_node, n, prompt, args.allow_exec, args.timeout) for n in targets]
        results = [f.result() for f in futs]

    ok_count = sum(1 for r in results if r["ok"])
    payload = {
        "ok": ok_count == len(results),
        "partialOk": ok_count > 0,
        "succeeded": ok_count,
        "total": len(results),
        "mode": "exec" if args.allow_exec else "plan",
        "durationSec": round(time.monotonic() - t0, 1),
        "results": results,
    }
    if args.as_json:
        print(json.dumps(payload, ensure_ascii=False, indent=2))
    else:
        for r in results:
            tag = "PASS" if r["ok"] else "FAIL"
            print(f"\n=== [{tag}] {r['node']} ({r['agent']} / {r['model']}) {r['durationSec']}s ===")
            if r["output"]:
                print(r["output"])
            if r["stderr"]:
                print("STDERR:", r["stderr"], file=sys.stderr)
    return 0 if ok_count == len(results) else 1


def main() -> int:
    ap = argparse.ArgumentParser(description="HomeLab Pro — 4-Node Domestic Flash Agent Dispatcher")
    sub = ap.add_subparsers(dest="subcmd", required=True)

    p_st = sub.add_parser("status", help="Check readiness of all 4 Omarchy Flash workers")
    p_st.add_argument("--json", action="store_true", dest="as_json")

    p_run = sub.add_parser("run", help="Dispatch prompt to one or all 4 domestic Flash models")
    p_run.add_argument("--node", default="all", help="a1706 | a1398 | a1278 | nucbox | all (or comma list)")
    p_run.add_argument("--exec", action="store_true", dest="allow_exec", help="Allow remote shell execution (default: read-only plan mode)")
    p_run.add_argument("--timeout", type=int, default=90)
    p_run.add_argument("--json", action="store_true", dest="as_json")
    p_run.add_argument("prompt", nargs="+")

    args = ap.parse_args()
    if args.subcmd == "status":
        return cmd_status(args.as_json)
    return cmd_run(args)


if __name__ == "__main__":
    raise SystemExit(main())
