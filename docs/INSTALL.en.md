# Installation & Deployment Guide (HomelabOS v3)

[中文](INSTALL.md) | English

HomelabOS v3 consists of four modular components:

1. **Hub Control Plane** (`homelab-agent` + `homelab-guardian`): Single Go binary with embedded React 19 UI running on an OpenWrt or Linux gateway (`amd64` / `arm64`), zero external database, with a `:4443` guardian rollback listener.
2. **Dual-Active Go Spokes** (`homelab-spoke`): Lightweight stateless edge daemons (`flock` single-instance lock + priority failover) that collect multi-OS telemetry (Linux / OpenWrt / macOS / Windows) and execute ActionBus operations.
3. **Unified Pure-Go CLI** (`hl`): 20 subcommands covering fleet health, 4-OS native operations, memory/storage governance, AI triage, K3s, NAS, thermal governance, and egress auditing, with both aligned tables and `--json` output.
4. **macOS Menu Bar Companion** (`macos/HomelabBar`, optional): Native SwiftUI menu bar status widget.

---

## Prerequisites

On your build workstation:
- **Go 1.26+**
- **Node.js 26+** and **pnpm**
- **python3**
- Key-based SSH access to `root` on the gateway

---

## 1. Deploy the Hub (OpenWrt / Linux Gateway)

### 1.1 Prepare Persistent Directory & `site.json`

Create the persistent data directory on the gateway (e.g. `/mnt/nvme-docker/apps/hl-home`, or `/overlay/apps/hl-home` on overlay storage):

```sh
ssh root@router-primary mkdir -p /mnt/nvme-docker/apps/hl-home
```

Create your deployment `site.json` from the synthetic template (see [site.example.json](../agent/site.example.json) and [SITE_CONFIG.md](../agent/SITE_CONFIG.md)):

```sh
cp agent/site.example.json site.json    # edit for your network; git ignores site.json
scp -O site.json root@router-primary:/mnt/nvme-docker/apps/hl-home/
ssh root@router-primary chmod 600 /mnt/nvme-docker/apps/hl-home/site.json
```

### 1.2 Initial Install & Admin Password Setup

```sh
pnpm install --frozen-lockfile
./deploy/deploy-from-mac.sh router-primary --init
```

The deploy script automatically:
- Runs JS and Go test suites, builds the frontend bundle, and cross-compiles the gateway binary (`GOOS=linux`, `amd64` or `arm64`).
- Installs `procd` (`/etc/init.d/homelab-agent`, `/etc/init.d/homelab-guardian`) or `systemd` services and activates the `:4443` rescue/rollback guardian.
- Prompts for an administrator console password (`<DataDir>/auth.json`, mode `0600`).

To install to a non-default directory, pass `HL_APP_DIR` and `HL_DATA_MOUNT` on every deploy run:

```sh
HL_DATA_MOUNT=/overlay HL_APP_DIR=/overlay/apps/hl-home \
  ./deploy/deploy-from-mac.sh router-primary --init
```

### 1.3 Enable HTTPS (Caddy or Tailscale HTTPS)

**Option A: Local Caddy TLS on Gateway**

In `<HL_APP_DIR>/deploy` on the gateway, copy `.env.example` to `.env`, configure your domain, gateway IP, and `HL_PROXY_SECRET`, then start:

```sh
docker compose up -d caddy-tls
```

**Option B: Tailscale HTTPS (recommended for remote access)**

Expose the Hub over Tailscale HTTPS with `tailscale serve` (e.g. `https://hub.example.ts.net:8443`) and add that hostname to `allowedHosts` in `site.json`.

---

## 2. Issue Scoped API Tokens & Shared Environment File

Sign in to the Web Console and open **Settings -> AI & API** (requires administrator password re-entry):

1. Enable the **MCP Gateway** if connecting AI clients.
2. Create least-privilege tokens:
   - **Spoke Token**: `spoke` scope for telemetry ingest and ActionBus job polling.
   - **CLI / AI Ops Token**: `read` + `ops` scopes (add `registry:write` if registering host services).

Create `~/.config/homelab-os/mcp.env` (`chmod 600`) on hosts running `homelab-spoke` or `hl`:

```sh
mkdir -p ~/.config/homelab-os
cat > ~/.config/homelab-os/mcp.env <<'EOF'
HOMELAB_HUB_URL="https://hub.example.ts.net:8443"
HOMELAB_MCP_URL="https://hub.example.ts.net:8443/mcp"
HOMELAB_API_TOKEN="hlos_tok_replace_with_issued_token"
# Optional: comma-separated fnOS NAS profiles
# HOMELAB_FNOS_PROFILES="nas-primary,nas-backup"
EOF
chmod 600 ~/.config/homelab-os/mcp.env
```

---

## 3. Deploy Dual-Active Go Spokes (`homelab-spoke`)

`homelab-spoke` auto-detects local capabilities (`fnos`, `k3s`, `thermal`, `ops`, `knowledge`), enforces single-instance execution via `flock`, and supports dual-active priority failover via `--priority` (lower number wins, e.g. `10` for a 24x7 primary Spoke and `50` for a secondary workstation Spoke).

### 3.1 Build the Binary

```sh
cd agent
# macOS Apple Silicon
GOOS=darwin GOARCH=arm64 go build -o ~/bin/homelab-spoke ./cmd/homelab-spoke

# Linux x86-64
GOOS=linux GOARCH=amd64 go build -o ./homelab-spoke-linux ./cmd/homelab-spoke
```

Verify connectivity with a one-shot telemetry push:

```sh
~/bin/homelab-spoke --spoke-id mac-mini --priority 10 --once
```

### 3.2 Run on macOS (`launchd`)

Install a user LaunchAgent at `~/Library/LaunchAgents/com.homelabos.spoke.plist` (use `--priority 10` on your primary always-on Mac and `--priority 50` on a secondary Mac):

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>com.homelabos.spoke</string>
  <key>ProgramArguments</key>
  <array>
    <string>/bin/sh</string>
    <string>-c</string>
    <string>exec "$HOME/bin/homelab-spoke" --spoke-id mac-mini --priority 10 --interval 60</string>
  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>/tmp/homelab-spoke.out.log</string>
  <key>StandardErrorPath</key>
  <string>/tmp/homelab-spoke.err.log</string>
</dict>
</plist>
```

Load and start:

```sh
launchctl bootstrap "gui/$(id -u)" ~/Library/LaunchAgents/com.homelabos.spoke.plist
launchctl kickstart -k "gui/$(id -u)/com.homelabos.spoke"
```

### 3.3 Run on Linux (`systemd`)

```ini
[Unit]
Description=HomelabOS v3 Spoke Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
EnvironmentFile=%h/.config/homelab-os/mcp.env
ExecStart=%h/bin/homelab-spoke --spoke-id k3s-01 --priority 20 --interval 60
Restart=always
RestartSec=5

[Install]
WantedBy=default.target
```

```sh
systemctl --user daemon-reload
systemctl --user enable --now homelab-spoke.service
```

> Cross-OS native operations (`machine.services`, `machine.service_logs`, `machine.service_control`, `machine.os_inspect`, `machine.power`) use the live `SpokePolicy` synced from Hub `site.json` (`controlPlane` + `fleetNodes` `sshAlias`/`os`/`sweep`) together with the Spoke host's local `~/.ssh/config` aliases—zero hostnames, private IPs, or credentials are hardcoded in source. Optional env fallbacks (`HOMELAB_BLOCKED_HOSTS`, `HOMELAB_SWEEP_HOSTS`, `HOMELAB_NAS_PROFILES`, `HOMELAB_KNOWLEDGE_HOST`) are also supported.

---

## 4. Install the Unified Go CLI (`hl`)

### 4.1 Build & Install

```sh
cd agent
go build -o ~/bin/hl ./cmd/hl
~/bin/hl --help
```

Configuration resolution order:
1. Global flags: `--hub <url>`, `--timeout <sec>`, `--json`
2. Environment variables: `HOMELAB_HUB_URL` (or derived from `HOMELAB_MCP_URL` minus `/mcp`), `HOMELAB_API_TOKEN`
3. Config file: `~/.config/homelab-os/mcp.env` (shared with `homelab-spoke`)

### 4.2 Cheat Sheet (All 20 Subcommands)

Pass `--json` anywhere on the command line for machine-readable JSON output:

| Command | Purpose | Example |
| --- | --- | --- |
| `hl status` | Fleet health score, smart root-cause insights, online Spokes, key alerts | `hl status --json` |
| `hl ls` | Sorted fleet node table (supports `--group`, `--tag`, `--online`, `--alerts`, `--sort`) | `hl ls --group k3s --sort load` |
| `hl ps <host>` | Host OS, services, listening TCP ports, top 8 processes | `hl ps k3s-01` |
| `hl logs <host> <svc>` | Native 4-OS service logs (`journalctl`, `logread`, `launchd`, WinEvent) | `hl logs router-primary sing-box -n 20` |
| `hl svc <host> <svc> <act>` | Service control (`restart` / `start` / `stop`, critical services protected) | `hl svc k3s-01 chrony restart` |
| `hl os <host> <kind>` | Native OS inspection (`updates` / `wsl` / `uci` / `pmset` / `info`) | `hl os win-box wsl` |
| `hl power <host> <op>` | Wake-on-LAN or guarded L2 reboot (refuses without `--confirm`) | `hl power win-box wake` / `hl power k3s-01 reboot --confirm` |
| `hl mem <host>` | RAM/Swap breakdown, pressure, OOM count, top memory processes, loaded Ollama models | `hl mem mac-pro` |
| `hl disk <host>` | Disk mounts and zero-risk regenerable cache inventory | `hl disk mac-pro` |
| `hl unload <host> <model>` | Unload an Ollama model from RAM/VRAM (`ollama stop` only, never deletes weights) | `hl unload mac-pro qwen2.5:14b` |
| `hl clean <host> <target>` | Clean allowlisted regenerable cache (`ollama_kv`/`go_build`/`pnpm`/`npm`/`brew`/`docker_dangling`/`journalctl`) | `hl clean mac-pro go_build` |
| `hl kill <host> <pid> --confirm` | Guarded L2 process terminate via `SIGTERM` (requires `--confirm`, `pid > 1`, critical processes blocked) | `hl kill mac-pro 4201 --confirm` |
| `hl triage [host]` | AI root-cause triage & tiered remediation plan (`--focus memory\|storage\|all`) | `hl triage mac-pro --focus memory` |
| `hl egress [--refresh]` | 3-lane egress purity table, 8 AI/global probes, guardrail checks | `hl egress --refresh` |
| `hl k3s <sub>` | K3s inspection & rollout control (`overview` / `pods` / `logs` / `restart` / `velero` / `longhorn`) | `hl k3s overview` |
| `hl nas <prof> <sub>` | fnOS NAS management (`status` / `storage` / `docker` / `files`) | `hl nas nas-primary storage` |
| `hl thermal <sub>` | Hardware-direct thermal status, diagnosis, and TTL policies (`status` / `diagnose` / `policy`) | `hl thermal status mac-pro` |
| `hl ai <sub>` | Spoke presence, ActionBus audit log, and action catalog (`spokes` / `audit` / `catalog`) | `hl ai audit` |
| `hl run <action> [k=v...]` | Generic ActionBus runner with automatic `bool`/`int` coercion | `hl run knowledge.status` |
| `hl history [nodeId]` | 24-hour fleet telemetry history snapshot | `hl history mac-pro` |

---

## 5. Optional: macOS Menu Bar Companion (`HomelabBar`)

Requires macOS 14+ and Xcode Command Line Tools (Swift 5.9+):

```sh
cd macos/HomelabBar
./build-app.sh --install-launchagent
```

This builds a release `HomelabBar.app` into `/Applications/HomelabBar.app` (override with `HOMELAB_BAR_INSTALL_DIR`), ad-hoc signs the bundle, and registers a login LaunchAgent. Omit `--install-launchagent` to build only, then launch with `open -a /Applications/HomelabBar.app`.

---

## 6. Upgrade & Rollback Flow

### Hub Upgrade

```sh
./deploy/deploy-from-mac.sh router-primary
```

The script runs tests and builds locally, deploys to a fresh release directory, switches the active symlink, and validates live health. If verification fails, the script—or the independent `:4443` `homelab-guardian` daemon—automatically rolls back to the previous release.

### Spoke & `hl` Upgrade

Rebuild and replace `~/bin/homelab-spoke` and `~/bin/hl`, then restart the Spoke daemon:

```sh
# macOS
launchctl kickstart -k "gui/$(id -u)/com.homelabos.spoke"

# Linux
systemctl --user restart homelab-spoke.service
```
