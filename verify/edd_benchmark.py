#!/usr/bin/env python3
"""
HomeLab OS — Frozen Ground-Truth EDD (Evaluation-Driven Development) Benchmark Suite.

Evaluates empirical quality, latency, library-composed reliability, and eco-thermal compliance
that formal verification (Z3/Quint/TLC) cannot prove, producing `verify/edd_report.json`.
"""
from __future__ import annotations

import json
import math
import os
import re
import ssl
import subprocess
import sys
import time
import urllib.request
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parent.parent
DATASET_PATH = ROOT / "verify" / "edd_dataset.json"
REPORT_PATH = ROOT / "verify" / "edd_report.json"

CTX_NO_VERIFY = ssl.create_default_context()
CTX_NO_VERIFY.check_hostname = False
CTX_NO_VERIFY.verify_mode = ssl.CERT_NONE


def load_hub_auth() -> tuple[str, dict[str, str]]:
    url = os.environ.get("HOMELAB_HUB_URL", "https://leo-rt-n100.tail47c47e.ts.net:8443")
    tok = os.environ.get("HOMELAB_API_TOKEN", "")
    env_file = Path.home() / ".config/homelab-os/mcp.env"
    if not tok and env_file.is_file():
        for line in env_file.read_text(encoding="utf-8").splitlines():
            s = line.strip()
            if s.startswith("HOMELAB_API_TOKEN="):
                tok = s.split("=", 1)[1].strip().strip('"').strip("'")
            elif s.startswith("HOMELAB_HUB_URL="):
                url = s.split("=", 1)[1].strip().strip('"').strip("'")
    return url.rstrip("/"), ({"Authorization": f"Bearer {tok}"} if tok else {})


def http_json(url: str, payload: dict[str, Any] | None = None, headers: dict[str, str] | None = None, timeout: float = 20.0) -> tuple[int, float, Any]:
    t0 = time.perf_counter()
    hdrs = {"Accept": "application/json"}
    if headers:
        hdrs.update(headers)
    data = None
    method = "GET"
    if payload is not None:
        data = json.dumps(payload).encode("utf-8")
        hdrs["Content-Type"] = "application/json"
        method = "POST"
    req = urllib.request.Request(url, data=data, headers=hdrs, method=method)
    with urllib.request.urlopen(req, timeout=timeout, context=CTX_NO_VERIFY) as resp:
        raw = resp.read().decode("utf-8", errors="ignore")
        ms = round((time.perf_counter() - t0) * 1000, 1)
        return resp.status, ms, json.loads(raw) if raw else {}


EXPECTED_LANES = {"L0_realtime", "L1_video", "L2_interactive", "L3_batch", "L4_background"}
VALID_SEVERITIES = {"info", "warn", "crit"}


def ndcg_at_k(relevances: list[int], k: int = 3, ideal_relevances: list[int] | None = None) -> float:
    def dcg(vals: list[int]) -> float:
        return sum((2**r - 1) / math.log2(i + 2) for i, r in enumerate(vals[:k]))

    ideal_src = ideal_relevances if ideal_relevances is not None else relevances
    ideal = sorted(ideal_src, reverse=True)
    idcg = dcg(ideal)
    return 1.0 if idcg == 0 else dcg(relevances) / idcg


def score_rerank_results(results: list[dict[str, Any]], ground_truth_rel: list[int], k: int = 3) -> tuple[bool, int, float]:
    """HL-21: validate unique in-range indices and compute IDCG over full candidate ground truth."""
    n = len(ground_truth_rel)
    if not isinstance(results, list) or len(results) < min(k, n):
        return (False, 0, 0.0)
    ordered_idx: list[int] = []
    seen: set[int] = set()
    for r in results:
        if not isinstance(r, dict) or "index" not in r or isinstance(r["index"], bool):
            return (False, 0, 0.0)
        try:
            idx = int(r["index"])
        except Exception:
            return (False, 0, 0.0)
        if idx < 0 or idx >= n or idx in seen:
            return (False, 0, 0.0)
        seen.add(idx)
        ordered_idx.append(idx)
    ordered_rel = [ground_truth_rel[i] for i in ordered_idx]
    best_rel = max(ground_truth_rel)
    hit = 1 if (ordered_rel and ordered_rel[0] == best_rel) else 0
    ndcg = round(ndcg_at_k(ordered_rel, k=k, ideal_relevances=ground_truth_rel), 4)
    return (True, hit, ndcg)


def extract_json_obj(text: str) -> dict[str, Any] | None:
    """HL-22: strict full-document JSON parse (no regex carving out of surrounding prose)."""
    raw = text.strip()
    if raw.startswith("```"):
        lines = raw.splitlines()
        if len(lines) >= 3 and lines[-1].strip() == "```":
            raw = "\n".join(lines[1:-1]).strip()
    try:
        obj = json.loads(raw)
        return obj if isinstance(obj, dict) else None
    except Exception:
        return None


def validate_micro_triage_output(text: str, expected_severities: list[str]) -> tuple[bool, bool, str]:
    """HL-22: require strict JSON object with exact severity enum and non-empty reason."""
    obj = extract_json_obj(text)
    if obj is None:
        return (False, False, "")
    raw_sev = obj.get("severity")
    raw_reason = obj.get("reason")
    if not isinstance(raw_sev, str) or not isinstance(raw_reason, str) or not raw_reason.strip():
        return (False, False, str(raw_sev or "").strip().lower())
    sev = raw_sev.strip().lower()
    if sev not in VALID_SEVERITIES:
        return (False, False, sev)
    expected = {e.strip().lower() for e in expected_severities}
    return (True, sev in expected, sev)


def validate_workqueue_lanes(lanes: Any) -> bool:
    """HL-23: require all 5 distinct canonical lane IDs with numeric counters."""
    if not isinstance(lanes, list) or len(lanes) != len(EXPECTED_LANES):
        return False
    seen: set[str] = set()
    for item in lanes:
        if not isinstance(item, dict):
            return False
        lane = item.get("lane")
        if not isinstance(lane, str) or lane not in EXPECTED_LANES or lane in seen:
            return False
        for num_field in ("priority", "queued", "running", "completed"):
            val = item.get(num_field)
            if not isinstance(val, (int, float)) or isinstance(val, bool):
                return False
        seen.add(lane)
    return seen == EXPECTED_LANES


def main() -> int:
    ds = json.loads(DATASET_PATH.read_text(encoding="utf-8"))
    th = ds["thresholds"]
    hub, auth = load_hub_auth()

    # 1. Frozen RAG Reranker Quality (NDCG@3, Top-1, P95 latency) on Flash :18120
    rk_top1_hits = 0
    rk_ndcgs: list[float] = []
    rk_latencies: list[float] = []
    rk_details: list[dict[str, Any]] = []
    for case in ds["rerank_cases"]:
        code, ms, resp = http_json(
            "http://100.114.210.4:18120/v1/rerank",
            {"query": case["query"], "documents": case["documents"]},
            timeout=20.0,
        )
        assert code == 200 and resp.get("ok"), f"rerank failed: {case['id']}"
        shape_ok, hit, ndcg = score_rerank_results(resp.get("results", []), case["relevance"], k=3)
        rk_top1_hits += hit
        rk_ndcgs.append(ndcg)
        rk_latencies.append(ms)
        rk_details.append({"id": case["id"], "shapeOk": shape_ok, "top1Hit": bool(hit), "ndcg3": ndcg, "wallMs": ms})

    rk_top1 = round(rk_top1_hits / len(ds["rerank_cases"]), 4)
    rk_ndcg_avg = round(sum(rk_ndcgs) / len(rk_ndcgs), 4)
    rk_lat_sorted = sorted(rk_latencies)
    rk_p95 = rk_lat_sorted[min(len(rk_lat_sorted) - 1, math.ceil(0.95 * len(rk_lat_sorted)) - 1)]

    # 2. Frozen Micro-LLM JSON Classification Accuracy on NucBox :18125
    mt_json_ok = 0
    mt_sev_ok = 0
    mt_latencies: list[float] = []
    mt_details: list[dict[str, Any]] = []
    for case in ds["micro_triage_cases"]:
        code, ms, resp = http_json(
            "http://100.107.125.110:18125/v1/chat/completions",
            {
                "messages": [
                    {
                        "role": "system",
                        "content": (
                            'Classify a server log into JSON {"severity":"...","reason":"..."} using one label: info, warn, or crit.\n'
                            'Log: service started ok -> {"severity":"info","reason":"healthy"}\n'
                            'Log: circuit breaker tripped to fallback -> {"severity":"warn","reason":"degraded"}\n'
                            'Log: filesystem I/O error read-only -> {"severity":"crit","reason":"disk failure"}'
                        ),
                    },
                    {"role": "user", "content": case["log"]},
                ],
                "max_tokens": 48,
                "temperature": 0.0,
            },
            timeout=25.0,
        )
        content = (((resp.get("choices") or [{}])[0].get("message") or {}).get("content")) or ""
        valid, sev_match, sev = validate_micro_triage_output(content, case["expected_severities"])
        if valid:
            mt_json_ok += 1
        if sev_match:
            mt_sev_ok += 1
        mt_latencies.append(ms)
        mt_details.append({"id": case["id"], "validJson": valid, "predicted": sev, "expected": case["expected_severities"], "wallMs": ms})

    mt_json_rate = round(mt_json_ok / len(ds["micro_triage_cases"]), 4)
    mt_sev_acc = round(mt_sev_ok / len(ds["micro_triage_cases"]), 4)

    # 3. Live Library-Composed WorkQueue & Video Route Verification on n100
    _, wq_ms, wq = http_json(f"{hub}/api/v2/workqueue", headers=auth, timeout=10.0)
    libs = wq.get("composedLibraries") or []
    lib_names = " ".join(libs)
    wq_checks = {
        "workqueueOnline": wq.get("ok") is True,
        "usesSonyGobreaker": "sony/gobreaker" in lib_names,
        "usesCenkaltiBackoff": "cenkalti/backoff" in lib_names,
        "usesXTimeRate": "golang.org/x/time/rate" in lib_names,
        "usesHashicorpLRU": "hashicorp/golang-lru" in lib_names,
        "usesModerncSQLite": "modernc.org/sqlite" in lib_names,
        "videoBulkQuicReady": (wq.get("videoRoute") or {}).get("udpEnabled") is True,
        "fiveLanesPresent": validate_workqueue_lanes(wq.get("lanes")),
    }
    wq_pass_rate = round(sum(1 for v in wq_checks.values() if v) / len(wq_checks), 4)

    # 4. Post-Burst ECO Auto-Return Check on Flash & NucBox
    def ssh_json(host: str, cmd: str) -> dict[str, Any]:
        r = subprocess.run(["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5", host, cmd], capture_output=True, text=True, timeout=10)
        return json.loads(r.stdout.strip()) if r.returncode == 0 and r.stdout.strip() else {}

    flash_eco = ssh_json("flash", "sudo -n /usr/local/bin/flash-cpu-boost status")
    nucbox_eco = ssh_json("nucbox", "sudo -n /usr/local/bin/nucbox-cpu-boost status")
    eco_ok = flash_eco.get("noTurbo") == "1" and nucbox_eco.get("no_turbo") == "1"

    gates = {
        "rerank_top1": rk_top1 >= th["rerank_top1_min"],
        "rerank_ndcg3": rk_ndcg_avg >= th["rerank_ndcg3_min"],
        "rerank_p95_ms": rk_p95 <= th["rerank_p95_ms_max"],
        "micro_json_valid": mt_json_rate >= th["micro_json_valid_min"],
        "micro_severity_acc": mt_sev_acc >= th["micro_severity_acc_min"],
        "workqueue_lib_composition": wq_pass_rate >= th["workqueue_checks_pass_min"],
        "post_burst_eco_return": eco_ok,
    }
    verdict = "PASS" if all(gates.values()) else "FAIL"

    report = {
        "verdict": verdict,
        "evaluatedAt": time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime()),
        "datasetVersion": ds["version"],
        "gates": gates,
        "metrics": {
            "rerank": {"top1": rk_top1, "ndcg3": rk_ndcg_avg, "p95Ms": rk_p95, "cases": rk_details},
            "microLlm": {"jsonValidity": mt_json_rate, "severityAcc": mt_sev_acc, "avgMs": round(sum(mt_latencies) / len(mt_latencies), 1), "cases": mt_details},
            "workqueue": {"apiMs": wq_ms, "passRate": wq_pass_rate, "checks": wq_checks, "composedLibraries": libs},
            "ecoReturn": {"ok": eco_ok, "flash": flash_eco, "nucbox": nucbox_eco},
        },
    }
    REPORT_PATH.write_text(json.dumps(report, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")
    print(json.dumps(report, ensure_ascii=False, indent=2))
    return 0 if verdict == "PASS" else 1


if __name__ == "__main__":
    raise SystemExit(main())
