"""K3s cluster (kubectl + ~/bin/homelab-dev) adapter."""
from __future__ import annotations

import json
import os
import pathlib
import re
import shutil
import subprocess
from typing import Any

SAFE_K8S_NAME_RE = re.compile(r"^[a-z0-9][a-z0-9.-]{0,126}[a-z0-9]?$")
PROTECTED_RESTART_NS = {"kube-system", "longhorn-system", "cert-manager", "kube-public", "kube-node-lease"}


def find_kubectl() -> str | None:
    return shutil.which("kubectl") or (
        "/opt/homebrew/bin/kubectl" if os.path.isfile("/opt/homebrew/bin/kubectl") else None
    )


def find_homelab_dev() -> str | None:
    cand = str(pathlib.Path.home() / "bin" / "homelab-dev")
    return cand if os.path.isfile(cand) and os.access(cand, os.X_OK) else None


def run_kubectl(args: list[str], timeout: int = 12) -> str:
    kb = find_kubectl()
    if not kb:
        raise RuntimeError("kubectl not found")
    proc = subprocess.run([kb, *args], capture_output=True, text=True, timeout=timeout)
    if proc.returncode != 0:
        msg = proc.stderr.strip() or proc.stdout.strip() or f"kubectl exit {proc.returncode}"
        raise RuntimeError(msg[:400])
    return proc.stdout


def parse_dev_urls() -> list[dict[str, str]]:
    dev = find_homelab_dev()
    if not dev:
        return []
    try:
        proc = subprocess.run([dev, "urls"], capture_output=True, text=True, timeout=6)
        if proc.returncode != 0:
            return []
        entries = []
        for line in proc.stdout.splitlines():
            s = line.strip()
            if not s or s.startswith("=") or s.startswith("#") or "http" not in s and "ws://" not in s and ":" not in s:
                continue
            parts = re.split(r"\s{2,}", s, maxsplit=1)
            if len(parts) == 2:
                entries.append({"name": parts[0].strip(), "url": parts[1].strip()})
        return entries[:30]
    except Exception:
        return []


def k3s_overview() -> dict[str, Any]:
    nodes_raw = json.loads(run_kubectl(["get", "nodes", "-o", "json"], timeout=12))
    pods_raw = json.loads(run_kubectl(["get", "pods", "-A", "-o", "json"], timeout=15))

    nodes = []
    ready_nodes = 0
    for item in nodes_raw.get("items") or []:
        meta = item.get("metadata") or {}
        status = item.get("status") or {}
        conds = {c.get("type"): c.get("status") for c in (status.get("conditions") or [])}
        ready = conds.get("Ready") == "True"
        if ready:
            ready_nodes += 1
        addrs = {a.get("type"): a.get("address") for a in (status.get("addresses") or [])}
        info = status.get("nodeInfo") or {}
        labels = meta.get("labels") or {}
        roles = sorted(
            k.removeprefix("node-role.kubernetes.io/")
            for k in labels
            if k.startswith("node-role.kubernetes.io/")
        )
        nodes.append(
            {
                "name": meta.get("name") or "",
                "ready": ready,
                "roles": roles,
                "ip": addrs.get("InternalIP") or "",
                "version": info.get("kubeletVersion") or "",
                "os": info.get("osImage") or "",
                "kernel": info.get("kernelVersion") or "",
            }
        )

    ns_counts: dict[str, dict[str, int]] = {}
    unhealthy = []
    total_pods = 0
    running_pods = 0
    for item in pods_raw.get("items") or []:
        total_pods += 1
        meta = item.get("metadata") or {}
        status = item.get("status") or {}
        ns = meta.get("namespace") or "default"
        phase = status.get("phase") or "Unknown"
        bucket = ns_counts.setdefault(ns, {"total": 0, "running": 0, "succeeded": 0, "unhealthy": 0})
        bucket["total"] += 1
        reason = phase
        restarts = 0
        for cs in status.get("containerStatuses") or []:
            restarts += int(cs.get("restartCount") or 0)
            waiting = (cs.get("state") or {}).get("waiting") or {}
            terminated = (cs.get("state") or {}).get("terminated") or {}
            if waiting.get("reason"):
                reason = waiting["reason"]
            elif terminated.get("reason") and terminated.get("exitCode", 0) != 0:
                reason = terminated["reason"]
        if phase == "Running":
            bucket["running"] += 1
            running_pods += 1
        elif phase == "Succeeded":
            bucket["succeeded"] += 1
        else:
            bucket["unhealthy"] += 1
            unhealthy.append(
                {
                    "namespace": ns,
                    "name": meta.get("name") or "",
                    "phase": phase,
                    "reason": reason,
                    "restarts": restarts,
                    "node": (item.get("spec") or {}).get("nodeName") or "",
                }
            )

    namespaces = [{"name": k, **v} for k, v in sorted(ns_counts.items())]
    return {
        "online": True,
        "nodeCount": len(nodes),
        "readyNodes": ready_nodes,
        "totalPods": total_pods,
        "runningPods": running_pods,
        "unhealthyCount": len(unhealthy),
        "nodes": nodes,
        "namespaces": namespaces,
        "unhealthyPods": unhealthy[:40],
        "devUrls": parse_dev_urls(),
    }


def k3s_pods(namespace: str = "", unhealthy_only: bool = False) -> dict[str, Any]:
    args = ["get", "pods", "-o", "json"]
    if namespace.strip():
        ns = namespace.strip()
        if not SAFE_K8S_NAME_RE.match(ns):
            raise ValueError("invalid namespace")
        args.extend(["-n", ns])
    else:
        args.append("-A")
    raw = json.loads(run_kubectl(args, timeout=15))
    pods = []
    for item in raw.get("items") or []:
        meta = item.get("metadata") or {}
        status = item.get("status") or {}
        phase = status.get("phase") or "Unknown"
        if unhealthy_only and phase in ("Running", "Succeeded"):
            continue
        restarts = sum(int(cs.get("restartCount") or 0) for cs in (status.get("containerStatuses") or []))
        pods.append(
            {
                "namespace": meta.get("namespace") or "",
                "name": meta.get("name") or "",
                "phase": phase,
                "restarts": restarts,
                "node": (item.get("spec") or {}).get("nodeName") or "",
                "podIp": status.get("podIP") or "",
                "createdAt": meta.get("creationTimestamp") or "",
            }
        )
    return {"total": len(pods), "pods": pods[:80]}


def k3s_pod_logs(namespace: str, pod: str, tail_lines: int = 80, container: str = "") -> dict[str, Any]:
    ns = (namespace or "").strip()
    p = (pod or "").strip()
    if not SAFE_K8S_NAME_RE.match(ns) or not SAFE_K8S_NAME_RE.match(p):
        raise ValueError("invalid namespace or pod name")
    tail = max(1, min(int(tail_lines or 80), 200))
    args = ["logs", "-n", ns, p, f"--tail={tail}"]
    if container.strip():
        c = container.strip()
        if not SAFE_K8S_NAME_RE.match(c):
            raise ValueError("invalid container name")
        args.extend(["-c", c])
    out = run_kubectl(args, timeout=12)
    return {"namespace": ns, "pod": p, "tailLines": tail, "logs": out[-12000:]}


def k3s_events(namespace: str = "", warnings_only: bool = True) -> dict[str, Any]:
    args = ["get", "events", "--sort-by=.lastTimestamp", "-o", "json"]
    if namespace.strip():
        ns = namespace.strip()
        if not SAFE_K8S_NAME_RE.match(ns):
            raise ValueError("invalid namespace")
        args.extend(["-n", ns])
    else:
        args.append("-A")
    raw = json.loads(run_kubectl(args, timeout=12))
    events = []
    for item in reversed(raw.get("items") or []):
        etype = item.get("type") or ""
        if warnings_only and etype != "Warning":
            continue
        inv = item.get("involvedObject") or {}
        events.append(
            {
                "namespace": (item.get("metadata") or {}).get("namespace") or "",
                "type": etype,
                "reason": item.get("reason") or "",
                "object": f"{inv.get('kind', '')}/{inv.get('name', '')}",
                "count": item.get("count") or 1,
                "lastSeen": item.get("lastTimestamp") or item.get("eventTime") or "",
                "message": (item.get("message") or "")[:240],
            }
        )
        if len(events) >= 40:
            break
    return {"total": len(events), "events": events}


def k3s_rollout_restart(namespace: str, deployment: str) -> dict[str, Any]:
    ns = (namespace or "").strip()
    dep = (deployment or "").strip()
    if not SAFE_K8S_NAME_RE.match(ns) or not SAFE_K8S_NAME_RE.match(dep):
        raise ValueError("invalid namespace or deployment name")
    if ns in PROTECTED_RESTART_NS:
        raise ValueError(f"namespace '{ns}' is protected and cannot be restarted via MCP")
    out = run_kubectl(["rollout", "restart", f"deployment/{dep}", "-n", ns], timeout=15)
    return {"ok": True, "namespace": ns, "deployment": dep, "message": out.strip()}
