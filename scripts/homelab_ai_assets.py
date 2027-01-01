#!/usr/bin/env python3
"""
Homelab OS Fleet AI Assets (MCP / Skills / Plugins) Scanner & Sync CLI.

Capabilities:
  - scan        : Scan local machine's AI clients (MCP configs, Skills, Plugins),
                  strictly sanitizing all env/header secrets (keys only, zero values).
  - scan-fleet  : Scan local M5 baseline + reachable remote hosts via SSH and ingest
                  into Homelab OS (N100 /api/v2/ai-assets/ingest).
  - toggle-mcp  : Safely enable/disable an MCP entry on a local or remote host & client
                  with timestamped .bak backup, syntax check, and atomic write.
  - toggle-skill: Safely mount/unmount a Skill symlink in a client skills dir
                  (never deletes canonical source dirs in ~/.agents/skills).
  - sync-skill  : Push one skill or ALL_DRIFTED skills from M5 ~/.agents/skills to target
                  host over SSH tar (COPYFILE_DISABLE=1) + optional client symlinks.
  - sync-mcp    : Push a sanitized MCP template from M5 to target host & client,
                  normalizing $HOME paths and preserving target secrets.
  - daemon      : Periodic scanner loop with PID lockfile.
"""

from __future__ import annotations

import argparse
import base64
import hashlib
import json
import os
import platform
import re
import shutil
import signal
import socket
import ssl
import subprocess
import sys
import tempfile
import time
import urllib.request
from concurrent.futures import ThreadPoolExecutor, as_completed
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

# ---------------------------------------------------------------------------
# Constants & Safe Identifiers
# ---------------------------------------------------------------------------

SAFE_ID_RE = re.compile(r"^[A-Za-z0-9._:@/+=-]{1,128}$")
SECRET_ARG_RE = re.compile(r"(token|secret|password|passwd|apikey|api[-_]key|bearer|auth)", re.I)

# Known MCP client config definitions relative to $HOME
MCP_CLIENTS: list[dict[str, str]] = [
    {"id": "antigravity-config", "label": "Antigravity 全局", "rel": ".gemini/config/mcp_config.json", "fmt": "json_mcpServers"},
    {"id": "antigravity", "label": "Antigravity 应用", "rel": ".gemini/antigravity/mcp_config.json", "fmt": "json_mcpServers"},
    {"id": "claude", "label": "Claude Code", "rel": ".claude.json", "fmt": "json_mcpServers"},
    {"id": "codex", "label": "Codex", "rel": ".codex/config.toml", "fmt": "toml_codex"},
    {"id": "gemini", "label": "Gemini CLI", "rel": ".gemini/settings.json", "fmt": "json_mcpServers"},
    {"id": "cursor", "label": "Cursor", "rel": ".cursor/mcp.json", "fmt": "json_mcpServers"},
    {"id": "opencode", "label": "OpenCode", "rel": ".config/opencode/opencode.json", "fmt": "json_opencode"},
]

MCP_CLIENT_MAP = {c["id"]: c for c in MCP_CLIENTS}

SKILL_ROOTS: list[dict[str, str]] = [
    {"id": "canonical", "label": "基准真源 (~/.agents/skills)", "rel": ".agents/skills"},
    {"id": "gemini", "label": "Antigravity / Gemini", "rel": ".gemini/config/skills"},
    {"id": "claude", "label": "Claude Code", "rel": ".claude/skills"},
    {"id": "codex", "label": "Codex", "rel": ".codex/skills"},
]

SKILL_ROOT_MAP = {r["id"]: r for r in SKILL_ROOTS}

# Default fleet hosts reachable from M5 via SSH (id -> {ssh, name, os, home?})
DEFAULT_FLEET_HOSTS: list[dict[str, str]] = [
    {"id": "m5", "ssh": "local", "name": "MacBook Pro M5", "os": "macos"},
    {"id": "m4a", "ssh": "m4a", "name": "Mac mini M4a", "os": "macos"},
    {"id": "m2", "ssh": "m2", "name": "MacBook M2", "os": "macos"},
    {"id": "n305", "ssh": "n305", "name": "Win11 N305", "os": "windows"},
    {"id": "n305-wsl", "ssh": "n305-wsl", "name": "Win11 N305 (WSL)", "os": "linux"},
    {"id": "nucbox", "ssh": "nucbox", "name": "Omarchy NucBox (N100)", "os": "linux"},
    {"id": "a1706", "ssh": "a1706", "name": "Omarchy A1706 (MBP 2017 · qwen)", "os": "linux"},
    {"id": "a1398", "ssh": "a1398", "name": "Omarchy A1398 (MBP 2015 · kimi)", "os": "linux"},
    {"id": "a1278", "ssh": "a1278", "name": "Omarchy A1278 (MBP 2011 · dsh)", "os": "linux"},
    {"id": "leo-01", "ssh": "leo-01", "name": "Ubuntu K3s-A (leo-01)", "os": "linux"},
    {"id": "leo-02", "ssh": "leo-02", "name": "Ubuntu K3s-B (leo-02)", "os": "linux"},
    {"id": "leo-03", "ssh": "leo-03", "name": "Ubuntu K3s-C (leo-03)", "os": "linux", "home": "/home/m750"},
]

FLEET_HOST_MAP = {h["id"]: h for h in DEFAULT_FLEET_HOSTS}


def validate_safe_id(val: str, label: str = "value") -> str:
    s = (val or "").strip()
    if not s or ".." in s or "/" in s or "\\" in s or not SAFE_ID_RE.match(s):
        raise ValueError(f"invalid {label}: {val!r}")
    return s


# ---------------------------------------------------------------------------
# Sanitization & Path Helpers
# ---------------------------------------------------------------------------

def mask_args(args: list[Any]) -> list[str]:
    out: list[str] = []
    redact_next = False
    for raw in args or []:
        s = str(raw)
        if redact_next:
            out.append("***")
            redact_next = False
            continue
        if "=" in s:
            k, _v = s.split("=", 1)
            if SECRET_ARG_RE.search(k):
                out.append(f"{k}=***")
                continue
        if SECRET_ARG_RE.search(s) and s.startswith("-"):
            out.append(s)
            redact_next = True
            continue
        out.append(s)
    return out


def sanitize_url(url: str) -> str:
    u = (url or "").strip()
    if "?" in u:
        base, _q = u.split("?", 1)
        return base + "?***"
    return u


def check_binary_ok(command: str, transport: str, url: str) -> bool:
    if transport in ("http", "sse"):
        return url.startswith("http://") or url.startswith("https://")
    cmd = (command or "").strip()
    if not cmd:
        return False
    expanded = os.path.expanduser(cmd)
    if os.path.isabs(expanded):
        return os.path.isfile(expanded) and os.access(expanded, os.X_OK)
    return shutil.which(expanded) is not None


def detect_os_name() -> str:
    s = platform.system().lower()
    if s == "darwin":
        return "macos"
    if s.startswith("win"):
        return "windows"
    return "linux"


# ---------------------------------------------------------------------------
# Minimal Stdlib Codex TOML Parser & Editor (Python 3.9+ safe, zero deps)
# ---------------------------------------------------------------------------

def parse_toml_value(raw: str) -> Any:
    s = raw.strip()
    # Strip trailing inline comment outside quotes
    in_quote = ""
    escaped = False
    for i, ch in enumerate(s):
        if escaped:
            escaped = False
            continue
        if ch == "\\" and in_quote == '"':
            escaped = True
            continue
        if ch in ('"', "'"):
            if not in_quote:
                in_quote = ch
            elif in_quote == ch:
                in_quote = ""
        elif ch == "#" and not in_quote:
            s = s[:i].strip()
            break
    if not s:
        return ""
    if s == "true":
        return True
    if s == "false":
        return False
    if (s.startswith('"') and s.endswith('"')) or (s.startswith("'") and s.endswith("'")):
        if s.startswith('"'):
            try:
                return json.loads(s)
            except Exception:
                return s[1:-1]
        return s[1:-1]
    if s.startswith("[") and s.endswith("]"):
        try:
            return json.loads(s)
        except Exception:
            inner = s[1:-1].strip()
            if not inner:
                return []
            return [x.strip().strip('"').strip("'") for x in inner.split(",") if x.strip()]
    if s.startswith("{") and s.endswith("}"):
        # Inline table keys only (for env = { K = "V" })
        inner = s[1:-1].strip()
        res: dict[str, str] = {}
        for part in inner.split(","):
            if "=" in part:
                k, v = part.split("=", 1)
                res[k.strip().strip('"').strip("'")] = str(parse_toml_value(v))
        return res
    try:
        return int(s)
    except Exception:
        return s


def parse_codex_toml_mcps(path: Path) -> dict[str, dict[str, Any]]:
    if not path.is_file():
        return {}
    servers: dict[str, dict[str, Any]] = {}
    cur_server = ""
    cur_sub = ""
    for line in path.read_text(encoding="utf-8", errors="replace").splitlines():
        st = line.strip()
        if not st or st.startswith("#"):
            continue
        if st.startswith("[") and st.endswith("]"):
            sec = st[1:-1].strip()
            if sec.startswith("mcp_servers."):
                rest = sec[len("mcp_servers."):]
                parts = rest.split(".")
                cur_server = parts[0].strip('"').strip("'")
                cur_sub = ".".join(parts[1:]) if len(parts) > 1 else ""
                servers.setdefault(cur_server, {"env": {}, "http_headers": {}})
            else:
                cur_server = ""
                cur_sub = ""
            continue
        if not cur_server or "=" not in st:
            continue
        k, v = st.split("=", 1)
        key = k.strip().strip('"').strip("'")
        val = parse_toml_value(v)
        srv = servers[cur_server]
        if cur_sub == "env":
            srv.setdefault("env", {})[key] = str(val)
        elif cur_sub in ("http_headers", "headers"):
            srv.setdefault("http_headers", {})[key] = str(val)
        elif not cur_sub:
            if key == "env" and isinstance(val, dict):
                srv.setdefault("env", {}).update(val)
            elif key in ("http_headers", "headers") and isinstance(val, dict):
                srv.setdefault("http_headers", {}).update(val)
            else:
                srv[key] = val
    return servers


def set_codex_toml_enabled(path: Path, server_name: str, enabled: bool) -> None:
    lines = path.read_text(encoding="utf-8").splitlines(keepends=True)
    header_re = re.compile(r"^\s*\[mcp_servers\.(?:\"([^\"]+)\"|'([^']+)'|([^\.\]]+))\]\s*$")
    any_sec_re = re.compile(r"^\s*\[.+\]\s*$")
    enabled_re = re.compile(r"^\s*enabled\s*=")
    target_start = -1
    target_end = len(lines)
    for i, line in enumerate(lines):
        m = header_re.match(line)
        if m:
            nm = m.group(1) or m.group(2) or m.group(3)
            if nm == server_name:
                target_start = i
                continue
        if target_start >= 0 and i > target_start and any_sec_re.match(line):
            target_end = i
            break
    if target_start < 0:
        raise ValueError(f"MCP '{server_name}' not found in {path}")
    val_line = f"enabled = {'true' if enabled else 'false'}\n"
    replaced = False
    for i in range(target_start + 1, target_end):
        if enabled_re.match(lines[i]):
            lines[i] = val_line
            replaced = True
            break
    if not replaced:
        lines.insert(target_start + 1, val_line)
    atomic_write_text(path, "".join(lines))


def upsert_codex_toml_mcp(path: Path, server_name: str, entry: dict[str, Any]) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    if not path.exists():
        path.write_text("", encoding="utf-8")
    existing = parse_codex_toml_mcps(path)
    lines = path.read_text(encoding="utf-8").splitlines(keepends=True)
    header_re = re.compile(r"^\s*\[mcp_servers\.(?:\"([^\"]+)\"|'([^']+)'|([^\.\]]+))(?:\.[^\]]+)?\]\s*$")
    any_sec_re = re.compile(r"^\s*\[.+\]\s*$")

    # Preserve existing env keys/values on target
    old_env = (existing.get(server_name) or {}).get("env") or {}
    new_env = dict(old_env)
    for k in entry.get("envKeys") or []:
        new_env.setdefault(k, "")

    # Remove old [mcp_servers.<name>] and subtables if present
    kept: list[str] = []
    skipping = False
    for line in lines:
        if any_sec_re.match(line):
            m = header_re.match(line)
            if m and (m.group(1) or m.group(2) or m.group(3)) == server_name:
                skipping = True
                continue
            else:
                skipping = False
        if not skipping:
            kept.append(line)

    if kept and not kept[-1].endswith("\n"):
        kept[-1] += "\n"
    if kept and kept[-1].strip() != "":
        kept.append("\n")

    safe_key = server_name if re.match(r"^[A-Za-z0-9_-]+$", server_name) else json.dumps(server_name)
    block = [f"[mcp_servers.{safe_key}]\n"]
    if entry.get("transport") in ("http", "sse") and entry.get("url"):
        block.append(f"url = {json.dumps(entry['url'])}\n")
    else:
        block.append(f"command = {json.dumps(entry.get('command', ''))}\n")
        args_list = entry.get("args") or []
        block.append(f"args = {json.dumps(args_list, ensure_ascii=False)}\n")
    if entry.get("enabled") is False:
        block.append("enabled = false\n")
    if new_env:
        block.append(f"\n[mcp_servers.{safe_key}.env]\n")
        for ek in sorted(new_env.keys()):
            block.append(f"{ek} = {json.dumps(str(new_env[ek]))}\n")

    kept.extend(block)
    atomic_write_text(path, "".join(kept))


def backup_file(path: Path) -> str:
    if not path.exists():
        return ""
    ts = datetime.now().strftime("%Y%m%d-%H%M%S")
    bak = path.with_name(f"{path.name}.bak-{ts}")
    shutil.copy2(path, bak)
    return str(bak)


def atomic_write_text(path: Path, content: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    mode = path.stat().st_mode & 0o777 if path.exists() else 0o600
    fd, tmp = tempfile.mkstemp(prefix=".homelab-ai-tmp-", dir=str(path.parent))
    try:
        with os.fdopen(fd, "w", encoding="utf-8") as f:
            f.write(content)
            f.flush()
            os.fsync(f.fileno())
        os.chmod(tmp, mode)
        os.replace(tmp, path)
    except Exception:
        try:
            os.unlink(tmp)
        except Exception:
            pass
        raise


# ---------------------------------------------------------------------------
# Local Scanning Logic
# ---------------------------------------------------------------------------

def scan_local_mcps(home: Path) -> tuple[list[dict[str, Any]], list[dict[str, Any]]]:
    clients_meta: list[dict[str, Any]] = []
    mcps: list[dict[str, Any]] = []

    for c in MCP_CLIENTS:
        cid = c["id"]
        fmt = c["fmt"]
        p = home / c["rel"]
        exists = p.is_file()
        client_mcp_count = 0
        client_enabled = 0
        parse_err = ""

        if exists:
            try:
                if fmt == "json_mcpServers":
                    raw_txt = p.read_text(encoding="utf-8").strip()
                    d = json.loads(raw_txt) if raw_txt else {}
                    servers = d.get("mcpServers") if isinstance(d, dict) else {}
                    if not isinstance(servers, dict):
                        servers = {}
                    for name, cfg in sorted(servers.items()):
                        if not isinstance(cfg, dict):
                            continue
                        url = str(cfg.get("url") or cfg.get("serverUrl") or cfg.get("httpUrl") or "").strip()
                        cmd = str(cfg.get("command") or "").strip()
                        transport = "sse" if (cfg.get("type") == "sse") else ("http" if url else "stdio")
                        enabled = not bool(cfg.get("disabled", False))
                        env_keys = sorted(str(k) for k in (cfg.get("env") or {}).keys()) if isinstance(cfg.get("env"), dict) else []
                        hdr_keys = sorted(str(k) for k in (cfg.get("headers") or {}).keys()) if isinstance(cfg.get("headers"), dict) else []
                        bin_ok = check_binary_ok(cmd, transport, url)
                        mcps.append({
                            "name": name,
                            "client": cid,
                            "clientLabel": c["label"],
                            "transport": transport,
                            "enabled": enabled,
                            "command": cmd,
                            "args": mask_args(cfg.get("args") if isinstance(cfg.get("args"), list) else []),
                            "url": sanitize_url(url),
                            "envKeys": env_keys,
                            "headerKeys": hdr_keys,
                            "hasSecrets": bool(env_keys or hdr_keys),
                            "binaryOk": bin_ok,
                            "configPath": "~/" + c["rel"],
                        })
                        client_mcp_count += 1
                        if enabled:
                            client_enabled += 1

                elif fmt == "json_opencode":
                    raw_txt = p.read_text(encoding="utf-8").strip()
                    d = json.loads(raw_txt) if raw_txt else {}
                    servers = d.get("mcp") if isinstance(d, dict) else {}
                    if not isinstance(servers, dict):
                        servers = {}
                    for name, cfg in sorted(servers.items()):
                        if not isinstance(cfg, dict):
                            continue
                        raw_cmd = cfg.get("command")
                        cmd = ""
                        args_l: list[Any] = []
                        if isinstance(raw_cmd, list) and raw_cmd:
                            cmd = str(raw_cmd[0])
                            args_l = raw_cmd[1:]
                        elif isinstance(raw_cmd, str):
                            cmd = raw_cmd
                            args_l = cfg.get("args") if isinstance(cfg.get("args"), list) else []
                        url = str(cfg.get("url") or "").strip()
                        transport = "http" if (cfg.get("type") == "remote" or url) else "stdio"
                        enabled = bool(cfg.get("enabled", True))
                        env_map = cfg.get("environment") or cfg.get("env") or {}
                        env_keys = sorted(str(k) for k in env_map.keys()) if isinstance(env_map, dict) else []
                        hdr_keys = sorted(str(k) for k in (cfg.get("headers") or {}).keys()) if isinstance(cfg.get("headers"), dict) else []
                        bin_ok = check_binary_ok(cmd, transport, url)
                        mcps.append({
                            "name": name,
                            "client": cid,
                            "clientLabel": c["label"],
                            "transport": transport,
                            "enabled": enabled,
                            "command": cmd,
                            "args": mask_args(args_l),
                            "url": sanitize_url(url),
                            "envKeys": env_keys,
                            "headerKeys": hdr_keys,
                            "hasSecrets": bool(env_keys or hdr_keys),
                            "binaryOk": bin_ok,
                            "configPath": "~/" + c["rel"],
                        })
                        client_mcp_count += 1
                        if enabled:
                            client_enabled += 1

                elif fmt == "toml_codex":
                    servers = parse_codex_toml_mcps(p)
                    for name, cfg in sorted(servers.items()):
                        url = str(cfg.get("url") or "").strip()
                        cmd = str(cfg.get("command") or "").strip()
                        transport = "http" if url else "stdio"
                        enabled = cfg.get("enabled", True) is not False
                        env_keys = sorted(str(k) for k in (cfg.get("env") or {}).keys())
                        hdr_keys = sorted(str(k) for k in (cfg.get("http_headers") or {}).keys())
                        bin_ok = check_binary_ok(cmd, transport, url)
                        mcps.append({
                            "name": name,
                            "client": cid,
                            "clientLabel": c["label"],
                            "transport": transport,
                            "enabled": enabled,
                            "command": cmd,
                            "args": mask_args(cfg.get("args") if isinstance(cfg.get("args"), list) else []),
                            "url": sanitize_url(url),
                            "envKeys": env_keys,
                            "headerKeys": hdr_keys,
                            "hasSecrets": bool(env_keys or hdr_keys),
                            "binaryOk": bin_ok,
                            "configPath": "~/" + c["rel"],
                        })
                        client_mcp_count += 1
                        if enabled:
                            client_enabled += 1
            except Exception as exc:
                parse_err = str(exc)[:160]

        clients_meta.append({
            "id": cid,
            "label": c["label"],
            "configPath": "~/" + c["rel"],
            "exists": exists,
            "mcpCount": client_mcp_count,
            "enabledCount": client_enabled,
            "error": parse_err,
        })

    return clients_meta, mcps


def parse_skill_frontmatter(skill_md: Path) -> tuple[str, str]:
    desc = ""
    ver = ""
    try:
        txt = skill_md.read_text(encoding="utf-8", errors="replace")[:4096]
        if txt.startswith("---"):
            end = txt.find("\n---", 3)
            if end > 0:
                fm = txt[3:end]
                m_desc = re.search(r'^\s*description\s*:\s*["\']?(.+?)["\']?\s*$', fm, re.M)
                if m_desc:
                    desc = m_desc.group(1).strip().strip('"').strip("'")[:180]
                m_ver = re.search(r'^\s*version\s*:\s*["\']?([^\s"\']+)["\']?\s*$', fm, re.M)
                if m_ver:
                    ver = m_ver.group(1).strip()
    except Exception:
        pass
    return desc, ver


def hash_skill_md(skill_md: Path) -> str:
    try:
        data = skill_md.read_bytes()
        return hashlib.sha256(data).hexdigest()[:16]
    except Exception:
        return ""


def scan_local_skills(home: Path) -> tuple[list[dict[str, Any]], list[str]]:
    skills_map: dict[str, dict[str, Any]] = {}
    present_roots: list[str] = []

    for r in SKILL_ROOTS:
        rid = r["id"]
        d = home / r["rel"]
        if not d.is_dir():
            continue
        present_roots.append(rid)
        try:
            entries = sorted(d.iterdir(), key=lambda x: x.name)
        except Exception:
            continue
        for entry in entries:
            name = entry.name
            if name.startswith("."):
                continue
            is_link = entry.is_symlink()
            broken = is_link and not entry.exists()
            if broken:
                rec = skills_map.setdefault(name, {
                    "name": name,
                    "description": "",
                    "version": "",
                    "sha256": "",
                    "canonical": False,
                    "clients": [],
                    "brokenLinks": [],
                    "updatedAt": 0,
                })
                if rid not in rec["brokenLinks"]:
                    rec["brokenLinks"].append(rid)
                continue
            if not entry.is_dir():
                continue
            skill_md = entry / "SKILL.md"
            if not skill_md.is_file():
                continue
            rec = skills_map.setdefault(name, {
                "name": name,
                "description": "",
                "version": "",
                "sha256": "",
                "canonical": False,
                "clients": [],
                "brokenLinks": [],
                "updatedAt": 0,
            })
            if rid == "canonical":
                rec["canonical"] = True
            elif rid not in rec["clients"]:
                rec["clients"].append(rid)
            if not rec["sha256"] or rid == "canonical":
                rec["sha256"] = hash_skill_md(skill_md)
                desc, ver = parse_skill_frontmatter(skill_md)
                if desc:
                    rec["description"] = desc
                if ver:
                    rec["version"] = ver
                try:
                    rec["updatedAt"] = int(skill_md.stat().st_mtime * 1000)
                except Exception:
                    pass

    out = [skills_map[k] for k in sorted(skills_map.keys())]
    for item in out:
        item["clients"].sort()
        item["brokenLinks"].sort()
    return out, present_roots


def scan_local_plugins(home: Path) -> list[dict[str, Any]]:
    plugins_dir = home / ".gemini/config/plugins"
    if not plugins_dir.is_dir():
        return []
    out: list[dict[str, Any]] = []
    for entry in sorted(plugins_dir.iterdir(), key=lambda x: x.name):
        if entry.name.startswith(".") or not entry.is_dir():
            continue
        skills_sub = entry / "skills"
        skill_count = 0
        if skills_sub.is_dir():
            for sk in skills_sub.iterdir():
                if sk.is_dir() and (sk / "SKILL.md").is_file():
                    skill_count += 1
        has_mcp = any((entry / fn).is_file() for fn in (".mcp.json", "mcp.json", "mcp_config.json"))
        if not has_mcp and (entry / "plugin.json").is_file():
            try:
                pj = json.loads((entry / "plugin.json").read_text(encoding="utf-8", errors="replace"))
                has_mcp = bool(pj.get("mcpServers") or pj.get("mcp"))
            except Exception:
                pass
        out.append({
            "name": entry.name,
            "skillCount": skill_count,
            "hasMcp": has_mcp,
            "path": f"~/.gemini/config/plugins/{entry.name}",
        })
    return out


def collect_local_snapshot(node_id: str, host_name: str, ttl_sec: int = 600) -> dict[str, Any]:
    home = Path.home()
    clients, mcps = scan_local_mcps(home)
    skills, skill_roots = scan_local_skills(home)
    plugins = scan_local_plugins(home)
    return {
        "nodeId": node_id.strip().lower(),
        "hostName": host_name.strip() or node_id,
        "os": detect_os_name(),
        "arch": platform.machine(),
        "homeDir": str(home),
        "collectedAt": int(time.time() * 1000),
        "ttlSec": ttl_sec,
        "clients": clients,
        "skillRoots": skill_roots,
        "mcps": mcps,
        "skills": skills,
        "plugins": plugins,
    }


# ---------------------------------------------------------------------------
# Local Mutations (Toggle MCP / Toggle Skill / Upsert MCP)
# ---------------------------------------------------------------------------

def mutate_local_toggle_mcp(client_id: str, mcp_name: str, enabled: bool) -> dict[str, Any]:
    if client_id not in MCP_CLIENT_MAP:
        raise ValueError(f"unsupported client: {client_id}")
    validate_safe_id(mcp_name, "mcp name")
    c = MCP_CLIENT_MAP[client_id]
    p = Path.home() / c["rel"]
    if not p.is_file():
        raise FileNotFoundError(f"config file not found: {p}")
    bak = backup_file(p)
    fmt = c["fmt"]
    if fmt == "json_mcpServers":
        d = json.loads(p.read_text(encoding="utf-8"))
        servers = d.get("mcpServers")
        if not isinstance(servers, dict) or mcp_name not in servers:
            raise ValueError(f"MCP '{mcp_name}' not found in {client_id}")
        if enabled:
            servers[mcp_name].pop("disabled", None)
        else:
            servers[mcp_name]["disabled"] = True
        raw = json.dumps(d, ensure_ascii=False, indent=2) + "\n"
        json.loads(raw)  # verify valid JSON before write
        atomic_write_text(p, raw)
    elif fmt == "json_opencode":
        d = json.loads(p.read_text(encoding="utf-8"))
        servers = d.get("mcp")
        if not isinstance(servers, dict) or mcp_name not in servers:
            raise ValueError(f"MCP '{mcp_name}' not found in opencode")
        servers[mcp_name]["enabled"] = bool(enabled)
        raw = json.dumps(d, ensure_ascii=False, indent=2) + "\n"
        json.loads(raw)
        atomic_write_text(p, raw)
    elif fmt == "toml_codex":
        set_codex_toml_enabled(p, mcp_name, enabled)
    else:
        raise ValueError(f"unknown format: {fmt}")
    return {"ok": True, "client": client_id, "name": mcp_name, "enabled": enabled, "backup": bak}


def mutate_local_toggle_skill(client_id: str, skill_name: str, enabled: bool) -> dict[str, Any]:
    if client_id not in ("gemini", "claude", "codex"):
        raise ValueError(f"unsupported skill client: {client_id}")
    validate_safe_id(skill_name, "skill name")
    home = Path.home()
    src = home / ".agents/skills" / skill_name
    dst_dir = home / SKILL_ROOT_MAP[client_id]["rel"]
    dst = dst_dir / skill_name
    if enabled:
        if not (src / "SKILL.md").is_file():
            raise FileNotFoundError(f"canonical skill not found: {src}")
        dst_dir.mkdir(parents=True, exist_ok=True)
        if dst.is_symlink():
            if dst.resolve() == src.resolve():
                return {"ok": True, "client": client_id, "name": skill_name, "enabled": True, "note": "already linked"}
            dst.unlink()
        elif dst.exists():
            return {"ok": True, "client": client_id, "name": skill_name, "enabled": True, "note": "directory already present"}
        os.symlink(str(src), str(dst))
        return {"ok": True, "client": client_id, "name": skill_name, "enabled": True, "link": str(dst)}
    else:
        if dst.is_symlink():
            dst.unlink()
            return {"ok": True, "client": client_id, "name": skill_name, "enabled": False, "unlinked": str(dst)}
        if not dst.exists():
            return {"ok": True, "client": client_id, "name": skill_name, "enabled": False, "note": "already absent"}
        raise ValueError(f"refusing to delete non-symlink directory {dst} (source safety guard)")


def mutate_local_upsert_mcp(client_id: str, mcp_name: str, template: dict[str, Any]) -> dict[str, Any]:
    """Install/update a sanitized MCP definition locally with $HOME path adaptation."""
    if client_id not in MCP_CLIENT_MAP:
        raise ValueError(f"unsupported client: {client_id}")
    validate_safe_id(mcp_name, "mcp name")
    c = MCP_CLIENT_MAP[client_id]
    home_str = str(Path.home())
    p = Path.home() / c["rel"]
    bak = backup_file(p)

    def adapt_path(s: str) -> str:
        if not s:
            return s
        return s.replace("$HOME", home_str)

    cmd = adapt_path(str(template.get("command") or ""))
    args = [adapt_path(str(a)) for a in (template.get("args") or [])]
    url = str(template.get("url") or "")
    transport = str(template.get("transport") or ("http" if url else "stdio"))
    env_keys = [str(k) for k in (template.get("envKeys") or [])]
    hdr_keys = [str(k) for k in (template.get("headerKeys") or [])]
    missing_env: list[str] = []
    missing_hdr: list[str] = []

    fmt = c["fmt"]
    if fmt == "json_mcpServers":
        d: dict[str, Any] = {}
        if p.is_file():
            raw_txt = p.read_text(encoding="utf-8").strip()
            d = json.loads(raw_txt) if raw_txt else {}
        servers = d.setdefault("mcpServers", {})
        old = servers.get(mcp_name) if isinstance(servers.get(mcp_name), dict) else {}
        new_entry: dict[str, Any] = {}
        if transport in ("http", "sse") and url:
            new_entry["url"] = url
            if transport == "sse":
                new_entry["type"] = "sse"
        else:
            new_entry["command"] = cmd
            if args:
                new_entry["args"] = args
        # Preserve existing target env/headers; never invent secret values
        old_env = old.get("env") if isinstance(old.get("env"), dict) else {}
        if env_keys or old_env:
            merged_env = dict(old_env)
            for ek in env_keys:
                if not merged_env.get(ek):
                    merged_env.setdefault(ek, "")
                    missing_env.append(ek)
            new_entry["env"] = merged_env
        old_hdr = old.get("headers") if isinstance(old.get("headers"), dict) else {}
        if hdr_keys or old_hdr:
            merged_hdr = dict(old_hdr)
            for hk in hdr_keys:
                if not merged_hdr.get(hk):
                    merged_hdr.setdefault(hk, "")
                    missing_hdr.append(hk)
            new_entry["headers"] = merged_hdr
        servers[mcp_name] = new_entry
        raw = json.dumps(d, ensure_ascii=False, indent=2) + "\n"
        json.loads(raw)
        atomic_write_text(p, raw)

    elif fmt == "json_opencode":
        raw_txt = p.read_text(encoding="utf-8").strip() if p.is_file() else ""
        d = json.loads(raw_txt) if raw_txt else {}
        servers = d.setdefault("mcp", {})
        old = servers.get(mcp_name) if isinstance(servers.get(mcp_name), dict) else {}
        if transport in ("http", "sse") and url:
            new_entry = {"type": "remote", "url": url, "enabled": True}
        else:
            new_entry = {"type": "local", "command": [cmd] + args, "enabled": True}
        old_env = old.get("environment") if isinstance(old.get("environment"), dict) else {}
        if env_keys or old_env:
            merged_env = dict(old_env)
            for ek in env_keys:
                if not merged_env.get(ek):
                    merged_env.setdefault(ek, "")
                    missing_env.append(ek)
            new_entry["environment"] = merged_env
        servers[mcp_name] = new_entry
        raw = json.dumps(d, ensure_ascii=False, indent=2) + "\n"
        json.loads(raw)
        atomic_write_text(p, raw)

    elif fmt == "toml_codex":
        old = parse_codex_toml_mcps(p).get(mcp_name) or {}
        old_env = old.get("env") if isinstance(old.get("env"), dict) else {}
        for ek in env_keys:
            if not old_env.get(ek):
                missing_env.append(ek)
        upsert_codex_toml_mcp(p, mcp_name, {
            "command": cmd,
            "args": args,
            "url": url,
            "transport": transport,
            "envKeys": env_keys,
            "enabled": True,
        })

    return {
        "ok": True,
        "client": client_id,
        "name": mcp_name,
        "backup": bak,
        "binaryOk": check_binary_ok(cmd, transport, url),
        "missingEnvKeys": missing_env,
        "missingHeaderKeys": missing_hdr,
    }


def extract_sanitized_mcp_template(source_client: str, mcp_name: str) -> dict[str, Any]:
    """Read an MCP entry from M5 and return a sanitized, $HOME-normalized template."""
    if source_client not in MCP_CLIENT_MAP:
        raise ValueError(f"unsupported source client: {source_client}")
    validate_safe_id(mcp_name, "mcp name")
    home_str = str(Path.home())
    c = MCP_CLIENT_MAP[source_client]
    p = Path.home() / c["rel"]
    if not p.is_file():
        raise FileNotFoundError(f"source config not found: {p}")

    def norm_home(s: str) -> str:
        if s.startswith(home_str):
            return "$HOME" + s[len(home_str):]
        return s

    fmt = c["fmt"]
    if fmt == "json_mcpServers":
        d = json.loads(p.read_text(encoding="utf-8"))
        cfg = (d.get("mcpServers") or {}).get(mcp_name)
        if not isinstance(cfg, dict):
            raise ValueError(f"MCP '{mcp_name}' not found in {source_client}")
        url = str(cfg.get("url") or cfg.get("serverUrl") or cfg.get("httpUrl") or "").strip()
        cmd = norm_home(str(cfg.get("command") or "").strip())
        args = [norm_home(str(a)) for a in (cfg.get("args") if isinstance(cfg.get("args"), list) else [])]
        transport = "sse" if cfg.get("type") == "sse" else ("http" if url else "stdio")
        env_keys = sorted(str(k) for k in (cfg.get("env") or {}).keys()) if isinstance(cfg.get("env"), dict) else []
        hdr_keys = sorted(str(k) for k in (cfg.get("headers") or {}).keys()) if isinstance(cfg.get("headers"), dict) else []
        return {"name": mcp_name, "transport": transport, "command": cmd, "args": args, "url": url, "envKeys": env_keys, "headerKeys": hdr_keys}

    if fmt == "json_opencode":
        d = json.loads(p.read_text(encoding="utf-8"))
        cfg = (d.get("mcp") or {}).get(mcp_name)
        if not isinstance(cfg, dict):
            raise ValueError(f"MCP '{mcp_name}' not found in opencode")
        raw_cmd = cfg.get("command")
        cmd, args = "", []
        if isinstance(raw_cmd, list) and raw_cmd:
            cmd = norm_home(str(raw_cmd[0]))
            args = [norm_home(str(a)) for a in raw_cmd[1:]]
        elif isinstance(raw_cmd, str):
            cmd = norm_home(raw_cmd)
            args = [norm_home(str(a)) for a in (cfg.get("args") or [])]
        url = str(cfg.get("url") or "").strip()
        transport = "http" if (cfg.get("type") == "remote" or url) else "stdio"
        env_map = cfg.get("environment") or cfg.get("env") or {}
        env_keys = sorted(str(k) for k in env_map.keys()) if isinstance(env_map, dict) else []
        hdr_keys = sorted(str(k) for k in (cfg.get("headers") or {}).keys()) if isinstance(cfg.get("headers"), dict) else []
        return {"name": mcp_name, "transport": transport, "command": cmd, "args": args, "url": url, "envKeys": env_keys, "headerKeys": hdr_keys}

    if fmt == "toml_codex":
        cfg = parse_codex_toml_mcps(p).get(mcp_name)
        if not isinstance(cfg, dict):
            raise ValueError(f"MCP '{mcp_name}' not found in codex")
        url = str(cfg.get("url") or "").strip()
        cmd = norm_home(str(cfg.get("command") or "").strip())
        args = [norm_home(str(a)) for a in (cfg.get("args") if isinstance(cfg.get("args"), list) else [])]
        transport = "http" if url else "stdio"
        env_keys = sorted(str(k) for k in (cfg.get("env") or {}).keys())
        hdr_keys = sorted(str(k) for k in (cfg.get("http_headers") or {}).keys())
        return {"name": mcp_name, "transport": transport, "command": cmd, "args": args, "url": url, "envKeys": env_keys, "headerKeys": hdr_keys}

    raise ValueError(f"unsupported format: {fmt}")


# ---------------------------------------------------------------------------
# Remote SSH Orchestration (Unix python3 pipe + Windows PowerShell EncodedCommand)
# ---------------------------------------------------------------------------

def self_source_bytes() -> bytes:
    return Path(__file__).read_bytes()


def run_remote_self(ssh_alias: str, cli_args: list[str], timeout: int = 18, remote_home: str = "") -> dict[str, Any]:
    """Execute this script on a remote Unix host via `ssh <alias> [HOME=...] python3 - <args>`."""
    quoted = " ".join(subprocess.list2cmdline([a]) for a in cli_args)
    env_prefix = f"HOME={subprocess.list2cmdline([remote_home])} " if remote_home else ""
    cmd = [
        "ssh",
        "-o", "BatchMode=yes",
        "-o", "ConnectTimeout=4",
        "-o", "StrictHostKeyChecking=accept-new",
        ssh_alias,
        f"{env_prefix}python3 - {quoted}",
    ]
    proc = subprocess.run(cmd, input=self_source_bytes(), stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=timeout)
    out = proc.stdout.decode("utf-8", errors="replace").strip()
    err = proc.stderr.decode("utf-8", errors="replace").strip()
    if proc.returncode != 0:
        raise RuntimeError(err or out or f"ssh {ssh_alias} exit {proc.returncode}")
    if not out:
        raise RuntimeError(f"empty output from {ssh_alias}")
    return json.loads(out)


def scan_remote_windows(ssh_alias: str, node_id: str, host_name: str, ttl_sec: int = 600) -> dict[str, Any]:
    """Lightweight read-only PowerShell scanner for Windows fleet nodes (n305, nucbox)."""
    ps = r"""
$ErrorActionPreference = 'SilentlyContinue'
$homeDir = $HOME
$clientDefs = @(
  @{ id='antigravity-config'; label='Antigravity 全局'; rel='.gemini\config\mcp_config.json'; fmt='json_mcpServers' },
  @{ id='antigravity'; label='Antigravity 应用'; rel='.gemini\antigravity\mcp_config.json'; fmt='json_mcpServers' },
  @{ id='claude'; label='Claude Code'; rel='.claude.json'; fmt='json_mcpServers' },
  @{ id='gemini'; label='Gemini CLI'; rel='.gemini\settings.json'; fmt='json_mcpServers' },
  @{ id='cursor'; label='Cursor'; rel='.cursor\mcp.json'; fmt='json_mcpServers' },
  @{ id='opencode'; label='OpenCode'; rel='.config\opencode\opencode.json'; fmt='json_opencode' }
)
$clients = @(); $mcps = @()
foreach ($c in $clientDefs) {
  $fp = Join-Path $homeDir $c.rel
  $ex = Test-Path -PathType Leaf $fp
  $cnt = 0; $en = 0
  if ($ex) {
    try {
      $j = Get-Content -Raw -Encoding UTF8 $fp | ConvertFrom-Json
      $bag = if ($c.fmt -eq 'json_opencode') { $j.mcp } else { $j.mcpServers }
      if ($bag) {
        foreach ($prop in $bag.PSObject.Properties) {
          $cfg = $prop.Value
          $url = '' + ($cfg.url, $cfg.serverUrl, $cfg.httpUrl | Where-Object { $_ } | Select-Object -First 1)
          $cmd = if ($cfg.command -is [array]) { '' + $cfg.command[0] } else { '' + $cfg.command }
          $tr = if ($url) { 'http' } else { 'stdio' }
          $isEn = if ($c.fmt -eq 'json_opencode') { $cfg.enabled -ne $false } else { $cfg.disabled -ne $true }
          $ek = @(); if ($cfg.env) { $ek = @($cfg.env.PSObject.Properties.Name) }
          $hk = @(); if ($cfg.headers) { $hk = @($cfg.headers.PSObject.Properties.Name) }
          $binOk = if ($tr -eq 'http') { $true } elseif ($cmd) { [bool]((Test-Path $cmd) -or (Get-Command $cmd -ErrorAction SilentlyContinue)) } else { $false }
          $mcps += @{
            name=$prop.Name; client=$c.id; clientLabel=$c.label; transport=$tr; enabled=$isEn;
            command=$cmd; args=@(); url=($url -replace '\?.*$','?***');
            envKeys=$ek; headerKeys=$hk; hasSecrets=[bool]($ek.Count -gt 0 -or $hk.Count -gt 0);
            binaryOk=$binOk; configPath=('~/' + ($c.rel -replace '\\','/'))
          }
          $cnt++; if ($isEn) { $en++ }
        }
      }
    } catch {}
  }
  $clients += @{ id=$c.id; label=$c.label; configPath=('~/' + ($c.rel -replace '\\','/')); exists=$ex; mcpCount=$cnt; enabledCount=$en }
}
$skillRoots = @(); $skillsMap = @{}
$rootDefs = @(
  @{ id='canonical'; rel='.agents\skills' },
  @{ id='gemini'; rel='.gemini\config\skills' },
  @{ id='claude'; rel='.claude\skills' },
  @{ id='codex'; rel='.codex\skills' }
)
foreach ($r in $rootDefs) {
  $dp = Join-Path $homeDir $r.rel
  if (-not (Test-Path -PathType Container $dp)) { continue }
  $skillRoots += $r.id
  foreach ($d in (Get-ChildItem -Directory $dp)) {
    $md = Join-Path $d.FullName 'SKILL.md'
    if (-not (Test-Path -PathType Leaf $md)) { continue }
    $nm = $d.Name
    if (-not $skillsMap.ContainsKey($nm)) {
      $h = (Get-FileHash -Algorithm SHA256 $md).Hash.ToLower().Substring(0,16)
      $skillsMap[$nm] = @{ name=$nm; description=''; version=''; sha256=$h; canonical=$false; clients=@(); brokenLinks=@(); updatedAt=[int64]([DateTimeOffset](Get-Item $md).LastWriteTimeUtc).ToUnixTimeMilliseconds() }
    }
    if ($r.id -eq 'canonical') { $skillsMap[$nm].canonical = $true }
    elseif ($skillsMap[$nm].clients -notcontains $r.id) { $skillsMap[$nm].clients += $r.id }
  }
}
$res = @{
  nodeId='__NODE_ID__'; hostName='__HOST_NAME__'; os='windows'; arch='amd64'; homeDir=$homeDir;
  collectedAt=[int64]([DateTimeOffset]::UtcNow.ToUnixTimeMilliseconds()); ttlSec=__TTL__;
  clients=$clients; skillRoots=$skillRoots; mcps=$mcps; skills=@($skillsMap.Values); plugins=@()
}
$res | ConvertTo-Json -Depth 6 -Compress
""".replace("__NODE_ID__", node_id).replace("__HOST_NAME__", host_name).replace("__TTL__", str(ttl_sec))
    encoded = base64.b64encode(ps.encode("utf-16le")).decode("ascii")
    proc = subprocess.run(
        ["ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=4", ssh_alias, f"powershell -NoProfile -EncodedCommand {encoded}"],
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=18,
    )
    out = proc.stdout.decode("utf-8", errors="replace").strip()
    if proc.returncode != 0 or not out:
        raise RuntimeError(proc.stderr.decode("utf-8", errors="replace").strip() or f"win ssh {ssh_alias} failed")
    return json.loads(out)


def sync_skill_from_m5(target_id: str, skill_name: str, clients_csv: str) -> dict[str, Any]:
    if target_id not in FLEET_HOST_MAP:
        raise ValueError(f"unknown target host: {target_id}")
    if target_id == "m5":
        raise ValueError("m5 is already the authoritative baseline source")
    host_cfg = FLEET_HOST_MAP[target_id]
    if host_cfg["os"] == "windows":
        raise ValueError("Windows remote skill tar sync requires SMB/SSH bash; currently supported for macOS/Linux hosts")

    remote_home = host_cfg.get("home", "")
    src_root = Path.home() / ".agents/skills"
    names: list[str] = []
    if skill_name == "ALL_DRIFTED":
        # Compute drifted/missing skills by scanning target live first
        target_snap = run_remote_self(host_cfg["ssh"], ["scan", "--node-id", target_id, "--host-name", host_cfg["name"]], remote_home=remote_home)
        target_hashes = {s["name"]: s.get("sha256", "") for s in (target_snap.get("skills") or []) if s.get("canonical")}
        local_snap = collect_local_snapshot("m5", "MacBook Pro M5")
        for s in local_snap.get("skills") or []:
            if not s.get("canonical"):
                continue
            if target_hashes.get(s["name"]) != s.get("sha256", ""):
                names.append(s["name"])
        if not names:
            return {"ok": True, "target": target_id, "synced": [], "note": "already up to date with M5"}
    else:
        validate_safe_id(skill_name, "skill name")
        if not (src_root / skill_name / "SKILL.md").is_file():
            raise FileNotFoundError(f"M5 baseline skill not found: {skill_name}")
        names = [skill_name]

    # Pack cleanly with COPYFILE_DISABLE=1 and -h (dereference symlinks in ~/.agents/skills
    # so target hosts with different $HOME never receive dead /Users/leo/... symlinks).
    env = dict(os.environ)
    env["COPYFILE_DISABLE"] = "1"
    tar_proc = subprocess.Popen(
        [
            "tar", "-chzf", "-", "-C", str(src_root),
            "--exclude=._*", "--exclude=.DS_Store",
            "--exclude=.git", "--exclude=__pycache__", "--exclude=node_modules", "--exclude=.venv",
        ] + names,
        stdout=subprocess.PIPE, stderr=subprocess.PIPE, env=env,
    )
    target_skills_dir = f"{remote_home}/.agents/skills" if remote_home else "$HOME/.agents/skills"
    # Unlink existing symlinks at target before tar extract so dereferenced dirs replace dead links cleanly.
    unlink_cmds = " ".join(subprocess.list2cmdline([n]) for n in names)
    remote_unpack = (
        f"mkdir -p {target_skills_dir} && "
        f"for __s in {unlink_cmds}; do [ -L \"{target_skills_dir}/$__s\" ] && rm -f \"{target_skills_dir}/$__s\"; done; "
        f"tar -xzf - -C {target_skills_dir}"
    )
    ssh_proc = subprocess.Popen(
        [
            "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5",
            host_cfg["ssh"],
            remote_unpack,
        ],
        stdin=tar_proc.stdout, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    )
    assert tar_proc.stdout is not None
    tar_proc.stdout.close()
    _sout, serr = ssh_proc.communicate(timeout=25)
    _, terr = tar_proc.communicate(timeout=10)
    if tar_proc.returncode != 0 or ssh_proc.returncode != 0:
        raise RuntimeError(f"sync tar failed: {(terr or serr).decode('utf-8', errors='replace').strip()}")

    # Link into requested client roots on target in a single SSH call (fast even for ALL_DRIFTED)
    link_clients = [c.strip() for c in clients_csv.split(",") if c.strip() in ("gemini", "claude", "codex")]
    linked: dict[str, list[str]] = {}
    if link_clients:
        link_script = (
            "import json, os, pathlib, sys\n"
            "home = pathlib.Path.home()\n"
            "roots = {'gemini': '.gemini/config/skills', 'claude': '.claude/skills', 'codex': '.codex/skills'}\n"
            "names = json.loads(sys.argv[1])\n"
            "clients = json.loads(sys.argv[2])\n"
            "out = {}\n"
            "for nm in names:\n"
            "    src = home / '.agents/skills' / nm\n"
            "    if not (src / 'SKILL.md').is_file(): continue\n"
            "    out[nm] = []\n"
            "    for cl in clients:\n"
            "        ddir = home / roots[cl]\n"
            "        ddir.mkdir(parents=True, exist_ok=True)\n"
            "        dst = ddir / nm\n"
            "        if dst.is_symlink():\n"
            "            if dst.resolve() != src.resolve():\n"
            "                dst.unlink()\n"
            "                os.symlink(str(src), str(dst))\n"
            "            out[nm].append(cl)\n"
            "        elif not dst.exists():\n"
            "            os.symlink(str(src), str(dst))\n"
            "            out[nm].append(cl)\n"
            "        else:\n"
            "            out[nm].append(cl)\n"
            "print(json.dumps(out))\n"
        )
        env_prefix = f"HOME={subprocess.list2cmdline([remote_home])} " if remote_home else ""
        lp = subprocess.run(
            [
                "ssh", "-o", "BatchMode=yes", "-o", "ConnectTimeout=5",
                host_cfg["ssh"],
                f"{env_prefix}python3 -c {subprocess.list2cmdline([link_script])} {subprocess.list2cmdline([json.dumps(names)])} {subprocess.list2cmdline([json.dumps(link_clients)])}",
            ],
            stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=15,
        )
        if lp.returncode == 0 and lp.stdout.strip():
            try:
                linked = json.loads(lp.stdout.decode("utf-8", errors="replace"))
            except Exception:
                linked = {}

    return {"ok": True, "target": target_id, "synced": names, "linkedClients": linked}


# ---------------------------------------------------------------------------
# Homelab OS Ingest Push
# ---------------------------------------------------------------------------

def load_auth_header(explicit_file: str = "") -> str:
    candidates = [
        explicit_file,
        os.environ.get("HOMELAB_AUTH_FILE", ""),
        os.path.expanduser("~/.config/homelab-os/mcp-auth.hdr"),
        os.path.expanduser("~/.config/homelab/mcp-auth.hdr"),
    ]
    for path in candidates:
        if path and os.path.isfile(path):
            raw = open(path, "r", encoding="utf-8", errors="ignore").read().strip()
            if raw.lower().startswith("authorization:"):
                return raw.split(":", 1)[1].strip()
            if raw:
                return raw if raw.startswith("Bearer ") else f"Bearer {raw}"
    tok = os.environ.get("HOMELAB_TOKEN", "").strip()
    if tok:
        return tok if tok.startswith("Bearer ") else f"Bearer {tok}"
    return ""


def push_snapshot(urls: list[str], auth_val: str, snap: dict[str, Any]) -> tuple[bool, str]:
    if not auth_val:
        return False, "missing auth token"
    body = json.dumps(snap, ensure_ascii=False).encode("utf-8")
    ctx = ssl._create_unverified_context()
    opener = urllib.request.build_opener(
        urllib.request.ProxyHandler({}),
        urllib.request.HTTPSHandler(context=ctx),
    )
    last_err = ""
    for base in urls:
        url = base.rstrip("/") + "/api/v2/ai-assets/ingest"
        try:
            req = urllib.request.Request(
                url,
                data=body,
                method="POST",
                headers={
                    "Content-Type": "application/json",
                    "Authorization": auth_val,
                    "User-Agent": "homelab-ai-assets/1.0",
                },
            )
            with opener.open(req, timeout=8) as r:
                return True, r.read().decode("utf-8", errors="replace")
        except Exception as exc:
            last_err = f"{url}: {exc}"
    return False, last_err


def scan_and_push_host(host_cfg: dict[str, str], urls: list[str], auth_val: str, ttl_sec: int) -> dict[str, Any]:
    hid = host_cfg["id"]
    hname = host_cfg["name"]
    try:
        if host_cfg["ssh"] == "local":
            snap = collect_local_snapshot(hid, hname, ttl_sec=ttl_sec)
        elif host_cfg["os"] == "windows":
            snap = scan_remote_windows(host_cfg["ssh"], hid, hname, ttl_sec=ttl_sec)
        else:
            snap = run_remote_self(
                host_cfg["ssh"],
                ["scan", "--node-id", hid, "--host-name", hname, "--ttl", str(ttl_sec)],
                remote_home=host_cfg.get("home", ""),
            )
        ok, resp = push_snapshot(urls, auth_val, snap)
        return {
            "nodeId": hid,
            "ok": ok,
            "mcps": len(snap.get("mcps") or []),
            "skills": len(snap.get("skills") or []),
            "plugins": len(snap.get("plugins") or []),
            "error": "" if ok else resp,
        }
    except Exception as exc:
        return {"nodeId": hid, "ok": False, "offline": True, "error": str(exc)[:180]}


def acquire_pid_lock(lock_path: str) -> None:
    p = Path(lock_path)
    if p.exists():
        try:
            old_pid = int(p.read_text().strip())
            os.kill(old_pid, 0)
            sys.stderr.write(f"[ai-assets] already running (pid={old_pid})\n")
            sys.exit(0)
        except Exception:
            try:
                p.unlink()
            except Exception:
                pass
    p.write_text(str(os.getpid()))


# ---------------------------------------------------------------------------
# CLI Entrypoint
# ---------------------------------------------------------------------------

def main() -> int:
    ap = argparse.ArgumentParser(description="Homelab OS Fleet MCP & Skills Manager")
    ap.add_argument("--url", default=os.environ.get("HOMELAB_URL", "https://leo-rt-n100.tail47c47e.ts.net:8443"))
    ap.add_argument("--fallback-url", default=os.environ.get("HOMELAB_FALLBACK_URL", "https://192.168.101.1:4443"))
    ap.add_argument("--auth-file", default="")
    sub = ap.add_subparsers(dest="cmd", required=True)

    p_scan = sub.add_parser("scan", help="Scan local machine and output JSON (optionally --push)")
    p_scan.add_argument("--node-id", default=os.environ.get("HOMELAB_NODE_ID", socket.gethostname().split(".")[0].lower()))
    p_scan.add_argument("--host-name", default=os.environ.get("HOMELAB_HOST_NAME", socket.gethostname()))
    p_scan.add_argument("--ttl", type=int, default=600)
    p_scan.add_argument("--push", action="store_true")

    p_fleet = sub.add_parser("scan-fleet", help="Scan M5 + reachable fleet nodes and push to N100")
    p_fleet.add_argument("--hosts", default=",".join(h["id"] for h in DEFAULT_FLEET_HOSTS))
    p_fleet.add_argument("--ttl", type=int, default=600)

    p_tmcp = sub.add_parser("toggle-mcp", help="Enable/disable an MCP server on a host & client")
    p_tmcp.add_argument("--host", required=True)
    p_tmcp.add_argument("--client", required=True)
    p_tmcp.add_argument("--name", required=True)
    p_tmcp.add_argument("--enabled", required=True, choices=["true", "false"])

    p_tsk = sub.add_parser("toggle-skill", help="Mount/unmount a Skill symlink on a host & client")
    p_tsk.add_argument("--host", required=True)
    p_tsk.add_argument("--client", required=True, choices=["gemini", "claude", "codex"])
    p_tsk.add_argument("--name", required=True)
    p_tsk.add_argument("--enabled", required=True, choices=["true", "false"])

    p_ssk = sub.add_parser("sync-skill", help="Sync a Skill (or ALL_DRIFTED) from M5 baseline to target host")
    p_ssk.add_argument("--target", required=True)
    p_ssk.add_argument("--name", required=True)
    p_ssk.add_argument("--clients", default="gemini,claude,codex")

    p_smcp = sub.add_parser("sync-mcp", help="Sync a sanitized MCP template from M5 to target host & client")
    p_smcp.add_argument("--target", required=True)
    p_smcp.add_argument("--source-client", required=True)
    p_smcp.add_argument("--target-client", required=True)
    p_smcp.add_argument("--name", required=True)

    p_umcp = sub.add_parser("upsert-mcp-b64", help="Internal: apply base64 JSON sanitized MCP template locally")
    p_umcp.add_argument("--client", required=True)
    p_umcp.add_argument("--name", required=True)
    p_umcp.add_argument("--payload", required=True)

    p_dae = sub.add_parser("daemon", help="Periodic fleet scanner daemon")
    p_dae.add_argument("--interval", type=int, default=120)
    p_dae.add_argument("--ttl", type=int, default=600)
    p_dae.add_argument("--hosts", default=",".join(h["id"] for h in DEFAULT_FLEET_HOSTS))
    p_dae.add_argument("--lock-file", default="/tmp/homelab-ai-assets.lock")

    args = ap.parse_args()
    urls = [u for u in (args.url, args.fallback_url) if u]
    auth_val = load_auth_header(args.auth_file)

    try:
        if args.cmd == "scan":
            snap = collect_local_snapshot(args.node_id, args.host_name, ttl_sec=args.ttl)
            if args.push:
                ok, resp = push_snapshot(urls, auth_val, snap)
                print(json.dumps({"ok": ok, "nodeId": snap["nodeId"], "mcps": len(snap["mcps"]), "skills": len(snap["skills"]), "resp": resp}, ensure_ascii=False))
                return 0 if ok else 1
            print(json.dumps(snap, ensure_ascii=False))
            return 0

        if args.cmd == "scan-fleet":
            host_ids = [h.strip().lower() for h in args.hosts.split(",") if h.strip()]
            targets = [FLEET_HOST_MAP[h] for h in host_ids if h in FLEET_HOST_MAP]
            results: list[dict[str, Any]] = []
            with ThreadPoolExecutor(max_workers=6) as ex:
                futs = [ex.submit(scan_and_push_host, t, urls, auth_val, args.ttl) for t in targets]
                for f in as_completed(futs):
                    results.append(f.result())
            results.sort(key=lambda r: host_ids.index(r["nodeId"]) if r["nodeId"] in host_ids else 999)
            ok_count = sum(1 for r in results if r.get("ok"))
            print(json.dumps({"ok": ok_count > 0, "scanned": len(results), "online": ok_count, "results": results}, ensure_ascii=False))
            return 0 if ok_count > 0 else 1

        if args.cmd == "toggle-mcp":
            en = args.enabled == "true"
            hid = args.host.strip().lower()
            if hid in ("local", "m5"):
                res = mutate_local_toggle_mcp(args.client, args.name, en)
                if hid == "m5" and auth_val:
                    res["rescan"] = scan_and_push_host(FLEET_HOST_MAP["m5"], urls, auth_val, 600)
            else:
                if hid not in FLEET_HOST_MAP:
                    raise ValueError(f"unknown host: {hid}")
                hcfg = FLEET_HOST_MAP[hid]
                res = run_remote_self(
                    hcfg["ssh"],
                    ["toggle-mcp", "--host", "local", "--client", args.client, "--name", args.name, "--enabled", args.enabled],
                    remote_home=hcfg.get("home", ""),
                )
                if auth_val:
                    res["rescan"] = scan_and_push_host(hcfg, urls, auth_val, 600)
            print(json.dumps(res, ensure_ascii=False))
            return 0

        if args.cmd == "toggle-skill":
            en = args.enabled == "true"
            hid = args.host.strip().lower()
            if hid in ("local", "m5"):
                res = mutate_local_toggle_skill(args.client, args.name, en)
                if hid == "m5" and auth_val:
                    res["rescan"] = scan_and_push_host(FLEET_HOST_MAP["m5"], urls, auth_val, 600)
            else:
                if hid not in FLEET_HOST_MAP:
                    raise ValueError(f"unknown host: {hid}")
                hcfg = FLEET_HOST_MAP[hid]
                res = run_remote_self(
                    hcfg["ssh"],
                    ["toggle-skill", "--host", "local", "--client", args.client, "--name", args.name, "--enabled", args.enabled],
                    remote_home=hcfg.get("home", ""),
                )
                if auth_val:
                    res["rescan"] = scan_and_push_host(hcfg, urls, auth_val, 600)
            print(json.dumps(res, ensure_ascii=False))
            return 0

        if args.cmd == "sync-skill":
            tid = args.target.strip().lower()
            res = sync_skill_from_m5(tid, args.name, args.clients)
            if auth_val and tid in FLEET_HOST_MAP:
                res["rescan"] = scan_and_push_host(FLEET_HOST_MAP[tid], urls, auth_val, 600)
            print(json.dumps(res, ensure_ascii=False))
            return 0

        if args.cmd == "upsert-mcp-b64":
            tpl = json.loads(base64.b64decode(args.payload.encode("ascii")).decode("utf-8"))
            res = mutate_local_upsert_mcp(args.client, args.name, tpl)
            print(json.dumps(res, ensure_ascii=False))
            return 0

        if args.cmd == "sync-mcp":
            tid = args.target.strip().lower()
            if tid not in FLEET_HOST_MAP:
                raise ValueError(f"unknown target host: {tid}")
            tpl = extract_sanitized_mcp_template(args.source_client, args.name)
            b64 = base64.b64encode(json.dumps(tpl, ensure_ascii=False).encode("utf-8")).decode("ascii")
            if tid == "m5":
                res = mutate_local_upsert_mcp(args.target_client, args.name, tpl)
            else:
                hcfg = FLEET_HOST_MAP[tid]
                res = run_remote_self(
                    hcfg["ssh"],
                    ["upsert-mcp-b64", "--client", args.target_client, "--name", args.name, "--payload", b64],
                    remote_home=hcfg.get("home", ""),
                )
            if auth_val:
                res["rescan"] = scan_and_push_host(FLEET_HOST_MAP[tid], urls, auth_val, 600)
            print(json.dumps(res, ensure_ascii=False))
            return 0

        if args.cmd == "daemon":
            acquire_pid_lock(args.lock_file)
            stop = False
            def _stop(_sig: int, _fr: Any) -> None:
                nonlocal stop
                stop = True
            signal.signal(signal.SIGTERM, _stop)
            signal.signal(signal.SIGINT, _stop)
            host_ids = [h.strip().lower() for h in args.hosts.split(",") if h.strip()]
            targets = [FLEET_HOST_MAP[h] for h in host_ids if h in FLEET_HOST_MAP]
            while not stop:
                with ThreadPoolExecutor(max_workers=6) as ex:
                    res_list = [f.result() for f in as_completed([ex.submit(scan_and_push_host, t, urls, auth_val, args.ttl) for t in targets])]
                ok_c = sum(1 for r in res_list if r.get("ok"))
                ts = datetime.now(timezone.utc).strftime("%H:%M:%S")
                sys.stderr.write(f"[ai-assets {ts}] synced {ok_c}/{len(res_list)} hosts\n")
                sys.stderr.flush()
                for _ in range(max(10, args.interval)):
                    if stop:
                        break
                    time.sleep(1)
            return 0

    except Exception as exc:
        print(json.dumps({"ok": False, "error": str(exc)}, ensure_ascii=False))
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
