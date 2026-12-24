"""Remote N100 Streamable-HTTP MCP client using /usr/bin/curl + 0600 header file."""
from __future__ import annotations

import json
import os
import pathlib
import subprocess
from typing import Any

PROTOCOL_VERSION = "2025-11-25"
CFG_DIR = pathlib.Path.home() / ".config" / "homelab-os"
ENV_PATH = CFG_DIR / "mcp.env"
HDR_PATH = CFG_DIR / "mcp-auth.hdr"


def read_env_value(key: str) -> str:
    val = os.environ.get(key, "").strip()
    if val:
        return val
    if ENV_PATH.is_file():
        prefix = f"{key}="
        for raw in ENV_PATH.read_text(encoding="utf-8").splitlines():
            line = raw.strip()
            if line.startswith(prefix):
                return line.split("=", 1)[1].strip().strip('"').strip("'")
    return ""


def load_remote_url() -> str:
    return read_env_value("HOMELAB_MCP_URL")


def ensure_header_file() -> bool:
    if HDR_PATH.is_file():
        return True
    token = read_env_value("HOMELAB_API_TOKEN")
    if not token:
        return False
    CFG_DIR.mkdir(parents=True, exist_ok=True)
    os.chmod(CFG_DIR, 0o700)
    tmp = HDR_PATH.with_suffix(".tmp")
    tmp.write_text(f"Authorization: Bearer {token}\n", encoding="utf-8")
    os.chmod(tmp, 0o600)
    tmp.replace(HDR_PATH)
    return True


def call_remote_rpc(payload: dict[str, Any], timeout: int = 15) -> dict[str, Any] | None:
    url = load_remote_url()
    if not url:
        raise RuntimeError("HOMELAB_MCP_URL not configured in ~/.config/homelab-os/mcp.env")
    if not ensure_header_file():
        raise RuntimeError("HOMELAB_API_TOKEN missing; run ~/bin/homelab-mcp-connect")
    raw = json.dumps(payload, ensure_ascii=False).encode("utf-8")
    cmd = [
        "/usr/bin/curl",
        "-sS",
        "--max-time",
        str(timeout),
        "-X",
        "POST",
        "-w",
        "\n%{http_code}",
        "-H",
        "Content-Type: application/json",
        "-H",
        "Accept: application/json, text/event-stream",
        "-H",
        f"MCP-Protocol-Version: {PROTOCOL_VERSION}",
        "-H",
        f"@{HDR_PATH}",
        "--data-binary",
        "@-",
        url,
    ]
    proc = subprocess.run(cmd, input=raw, capture_output=True)
    if proc.returncode != 0:
        err = proc.stderr.decode("utf-8", errors="replace").strip() or f"curl exit {proc.returncode}"
        raise RuntimeError(err)
    parts = proc.stdout.rsplit(b"\n", 1)
    body = parts[0] if len(parts) == 2 else proc.stdout
    code = int(parts[1].decode().strip()) if len(parts) == 2 and parts[1].strip().isdigit() else 200
    if code == 202 or not body.strip():
        return None
    if code >= 400:
        snippet = body.decode("utf-8", errors="replace").strip()[:240]
        raise RuntimeError(f"remote HTTP {code}: {snippet}")
    return json.loads(body.decode("utf-8", errors="replace"))


def fetch_remote_tools(timeout: int = 10) -> tuple[list[dict[str, Any]], str | None]:
    try:
        resp = call_remote_rpc({"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}}, timeout=timeout)
        if not resp or "error" in resp:
            err = (resp or {}).get("error", {}).get("message", "empty response")
            return [], str(err)
        tools = resp.get("result", {}).get("tools", [])
        return [t for t in tools if isinstance(t, dict) and t.get("name")], None
    except Exception as exc:
        return [], str(exc)
