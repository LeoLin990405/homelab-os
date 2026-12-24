"""Unified HomelabOS v2 stdio MCP gateway: N100 /mcp + fnOS + K3s + Thermal + Ops."""
from __future__ import annotations

import json
import sys
from typing import Any, Callable

from bridge import adapters_fnos, adapters_k3s, adapters_ops, remote_mcp

SERVER_INFO = {"name": "homelab-os-unified", "version": "2.0.0"}
MAX_TEXT_BYTES = 32_000


def _schema(props: dict[str, Any], required: list[str] | None = None) -> dict[str, Any]:
    return {
        "type": "object",
        "properties": props,
        "required": required or [],
        "additionalProperties": False,
    }


LOCAL_TOOL_SPECS: list[tuple[dict[str, Any], Callable[[dict[str, Any]], Any]]] = [
    (
        {
            "name": "fnos_status",
            "description": "Query fnOS NAS live CPU, temperature, RAM, swap, RAID arrays, and disk inventory via fnos-cli.",
            "inputSchema": _schema({"profile": {"type": "string", "description": "Authorized fnos-cli profile (e.g. ha500, gen8)"}}, ["profile"]),
        },
        lambda a: adapters_fnos.fnos_status(a.get("profile", "")),
    ),
    (
        {
            "name": "fnos_storage",
            "description": "Inspect fnOS NAS storage pools, RAID health, physical disks, or specific disk health/SMART via fnos-cli.",
            "inputSchema": _schema(
                {
                    "profile": {"type": "string", "description": "Authorized fnos-cli profile"},
                    "disk": {"type": "string", "description": "Optional disk name (e.g. nvme0n1, sda) for health/SMART"},
                    "smart": {"type": "boolean", "description": "Return full SMART data when disk is provided"},
                },
                ["profile"],
            ),
        },
        lambda a: adapters_fnos.fnos_storage(a.get("profile", ""), a.get("disk", ""), bool(a.get("smart", False))),
    ),
    (
        {
            "name": "fnos_docker_ls",
            "description": "List Docker containers managed by fnOS on a NAS profile (gracefully reports unavailable on non-Docker NAS).",
            "inputSchema": _schema({"profile": {"type": "string"}}, ["profile"]),
        },
        lambda a: adapters_fnos.fnos_docker_ls(a.get("profile", "")),
    ),
    (
        {
            "name": "fnos_docker_action",
            "description": "Allowlisted fnOS Docker container lifecycle action (start, stop, or restart only; destructive actions forbidden).",
            "inputSchema": _schema(
                {
                    "profile": {"type": "string"},
                    "container": {"type": "string", "description": "Container ID or name"},
                    "action": {"type": "string", "enum": ["start", "stop", "restart"]},
                },
                ["profile", "container", "action"],
            ),
        },
        lambda a: adapters_fnos.fnos_docker_action(a.get("profile", ""), a.get("container", ""), a.get("action", "")),
    ),
    (
        {
            "name": "fnos_apps",
            "description": "List installed fnOS App Center packages and update status on a NAS profile.",
            "inputSchema": _schema({"profile": {"type": "string"}}, ["profile"]),
        },
        lambda a: adapters_fnos.fnos_apps(a.get("profile", "")),
    ),
    (
        {
            "name": "fnos_files",
            "description": "Read-only fnOS directory listing or file search on a NAS profile.",
            "inputSchema": _schema(
                {
                    "profile": {"type": "string"},
                    "path": {"type": "string", "description": "Absolute NAS path (default '/')"},
                    "query": {"type": "string", "description": "Optional filename search keyword"},
                },
                ["profile"],
            ),
        },
        lambda a: adapters_fnos.fnos_files(a.get("profile", ""), a.get("path", "/"), a.get("query", "")),
    ),
    (
        {
            "name": "fnos_downloads",
            "description": "Inspect fnOS Download Center tasks and transfer stats (read-only).",
            "inputSchema": _schema({"profile": {"type": "string"}}, ["profile"]),
        },
        lambda a: adapters_fnos.fnos_downloads(a.get("profile", "")),
    ),
    (
        {
            "name": "k3s_overview",
            "description": "Inspect K3s cluster nodes, namespaces, unhealthy pods, and Homelab dev stack URLs (Gitea/Harbor/LiteLLM/Grafana/ArgoCD).",
            "inputSchema": _schema({}),
        },
        lambda _a: adapters_k3s.k3s_overview(),
    ),
    (
        {
            "name": "k3s_pods",
            "description": "List K3s pods optionally filtered by namespace or unhealthy-only state.",
            "inputSchema": _schema(
                {
                    "namespace": {"type": "string"},
                    "unhealthyOnly": {"type": "boolean"},
                }
            ),
        },
        lambda a: adapters_k3s.k3s_pods(a.get("namespace", ""), bool(a.get("unhealthyOnly", False))),
    ),
    (
        {
            "name": "k3s_pod_logs",
            "description": "Fetch trailing logs (max 200 lines) for a K3s pod.",
            "inputSchema": _schema(
                {
                    "namespace": {"type": "string"},
                    "pod": {"type": "string"},
                    "tailLines": {"type": "integer"},
                    "container": {"type": "string"},
                },
                ["namespace", "pod"],
            ),
        },
        lambda a: adapters_k3s.k3s_pod_logs(
            a.get("namespace", ""),
            a.get("pod", ""),
            int(a.get("tailLines") or 80),
            a.get("container", ""),
        ),
    ),
    (
        {
            "name": "k3s_events",
            "description": "Inspect recent K3s cluster events (default warningsOnly=true).",
            "inputSchema": _schema(
                {
                    "namespace": {"type": "string"},
                    "warningsOnly": {"type": "boolean"},
                }
            ),
        },
        lambda a: adapters_k3s.k3s_events(a.get("namespace", ""), bool(a.get("warningsOnly", True))),
    ),
    (
        {
            "name": "k3s_rollout_restart",
            "description": "Trigger a controlled rollout restart of a K3s Deployment in non-system namespaces.",
            "inputSchema": _schema(
                {
                    "namespace": {"type": "string"},
                    "deployment": {"type": "string"},
                },
                ["namespace", "deployment"],
            ),
        },
        lambda a: adapters_k3s.k3s_rollout_restart(a.get("namespace", ""), a.get("deployment", "")),
    ),
    (
        {
            "name": "thermal_status",
            "description": "Read hardware-direct thermal, fan, and battery telemetry via fleet-thermal (host='all' or specific host; m2 blocked).",
            "inputSchema": _schema({"host": {"type": "string", "description": "Optional host id (default all fleet)"}}),
        },
        lambda a: adapters_ops.thermal_status(a.get("host", "")),
    ),
    (
        {
            "name": "thermal_diagnose",
            "description": "Run read-only thermal root-cause diagnosis on a host via fleet-thermal.",
            "inputSchema": _schema({"host": {"type": "string"}}),
        },
        lambda a: adapters_ops.thermal_diagnose(a.get("host", "")),
    ),
    (
        {
            "name": "thermal_set_policy",
            "description": "Set a TTL-bounded thermal or battery policy override via fleet-thermal (bounded by Tier 0 Hard Guard; m2 blocked).",
            "inputSchema": _schema(
                {
                    "host": {"type": "string"},
                    "thermal": {"type": "string", "enum": ["server_balanced", "heavy_compute", "meeting_quiet"]},
                    "battery": {"type": "string", "enum": ["hold_65", "pause_charge", "topup_100"]},
                    "limit": {"type": "integer"},
                    "ttl": {"type": "integer"},
                    "reason": {"type": "string"},
                },
                ["host"],
            ),
        },
        lambda a: adapters_ops.thermal_set_policy(
            a.get("host", ""),
            a.get("thermal", ""),
            a.get("battery", ""),
            a.get("limit"),
            a.get("ttl"),
            a.get("reason", ""),
        ),
    ),
    (
        {
            "name": "ops_tri_layer_status",
            "description": "Run parallel 3-layer Homelab check (Tailscale SSH + CrossDesk 52888 + Ego-lite + Windows lock state).",
            "inputSchema": _schema({"only": {"type": "string", "description": "Optional comma-separated host filter"}}),
        },
        lambda a: adapters_ops.ops_tri_layer_status(a.get("only", "")),
    ),
    (
        {
            "name": "ops_ego_route",
            "description": "Show the static cross-host Ego-lite browser routing table.",
            "inputSchema": _schema({}),
        },
        lambda _a: adapters_ops.ops_ego_route(),
    ),
    (
        {
            "name": "ops_ego_check",
            "description": "Verify Ego-lite browser readiness on an authorized host (m5, m4a, n305, nucbox).",
            "inputSchema": _schema({"node": {"type": "string", "enum": ["m5", "m4a", "n305", "nucbox"]}}, ["node"]),
        },
        lambda a: adapters_ops.ops_ego_check(a.get("node", "")),
    ),
]

LOCAL_TOOL_MAP = {spec["name"]: fn for spec, fn in LOCAL_TOOL_SPECS}


def _tool_result(req_id: Any, data: Any, is_error: bool = False) -> dict[str, Any]:
    text = data if isinstance(data, str) else json.dumps(data, ensure_ascii=False)
    if len(text.encode("utf-8")) > MAX_TEXT_BYTES:
        text = text[: MAX_TEXT_BYTES - 64] + "\n...[truncated]"
    return {
        "jsonrpc": "2.0",
        "id": req_id,
        "result": {
            "content": [{"type": "text", "text": text}],
            "isError": is_error,
        },
    }


def handle_message(msg: dict[str, Any]) -> dict[str, Any] | None:
    req_id = msg.get("id")
    method = msg.get("method", "")
    params = msg.get("params") or {}

    if method == "notifications/initialized" or (req_id is None and method.startswith("notifications/")):
        return None
    if method == "ping":
        return {"jsonrpc": "2.0", "id": req_id, "result": {}}
    if method == "initialize":
        proto = params.get("protocolVersion") or remote_mcp.PROTOCOL_VERSION
        return {
            "jsonrpc": "2.0",
            "id": req_id,
            "result": {
                "protocolVersion": proto,
                "capabilities": {"tools": {"listChanged": False}},
                "serverInfo": SERVER_INFO,
            },
        }
    if method == "tools/list":
        remote_tools, _err = remote_mcp.fetch_remote_tools(timeout=8)
        merged = list(remote_tools)
        seen = {t["name"] for t in merged}
        for spec, _ in LOCAL_TOOL_SPECS:
            if spec["name"] not in seen:
                merged.append(spec)
        return {"jsonrpc": "2.0", "id": req_id, "result": {"tools": merged}}

    if method == "tools/call":
        name = str(params.get("name") or "").strip()
        args = params.get("arguments") or {}
        if not isinstance(args, dict):
            return _tool_result(req_id, {"error": "arguments must be a JSON object"}, is_error=True)
        if name in LOCAL_TOOL_MAP:
            try:
                out = LOCAL_TOOL_MAP[name](args)
                return _tool_result(req_id, out, is_error=False)
            except Exception as exc:
                return _tool_result(req_id, {"error": str(exc)}, is_error=True)
        try:
            resp = remote_mcp.call_remote_rpc(msg, timeout=20)
            if resp is None:
                return _tool_result(req_id, {"error": "empty response from N100 /mcp"}, is_error=True)
            return resp
        except Exception as exc:
            return _tool_result(req_id, {"error": f"N100 remote MCP error: {exc}"}, is_error=True)

    return {
        "jsonrpc": "2.0",
        "id": req_id,
        "error": {"code": -32601, "message": f"method not found: {method}"},
    }


def main() -> None:
    for raw_line in sys.stdin.buffer:
        line = raw_line.strip()
        if not line:
            continue
        try:
            msg = json.loads(line)
        except Exception:
            err = {"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": "parse error"}}
            sys.stdout.write(json.dumps(err) + "\n")
            sys.stdout.flush()
            continue
        reply = handle_message(msg)
        if reply is not None:
            sys.stdout.write(json.dumps(reply, ensure_ascii=False) + "\n")
            sys.stdout.flush()


if __name__ == "__main__":
    main()
