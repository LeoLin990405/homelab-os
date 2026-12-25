# HomeLab OS v3

A self-hosted **Whole-Homelab Control Plane** built on and evolved from [imetn/homelab-os](https://github.com/imetn/homelab-os). A single zero-DB Go Hub binary with an embedded React 19 UI, paired with dual-active Go Spokes, a unified pure-Go CLI (`hl`), a native macOS menu bar companion, and a 40-tool AI MCP gateway for observing and safely operating OpenWrt, Linux, macOS, Windows, K3s, dual NAS, and multi-lane egress from one place.

[中文](README.md) | English

![Overview on a laptop and a phone, with fictional data](docs/images/overview-en.png)

## Architecture

```text
  Web Console (React 19)    hl CLI (14 subcmds)    HomelabBar (macOS)    AI MCP Clients (40 tools)
            \                       |                      |                       /
             +----------------------+----------------------+----------------------+
                                                   |
                                           HTTPS / JSON-RPC
                                                   v
                +-------------------------------------------------------------------+
                |  HomelabOS Hub (Go single binary on OpenWrt / Linux gateway)      |
                |  - ActionBus (L0 / L1 / L2 allowlist + scoped tokens + audit)     |
                |  - Live Telemetry + 24h Ring History (zero DB, JSON state)        |
                |  - Gateway Network / nftables / Proxy / Guardian Rollback (:4443) |
                +-------------------------------------------------------------------+
                                                   |
                                   Priority Failover Poll / Push
                                                   v
                     +-----------------------------+-----------------------------+
                     |  Primary Spoke (P10)        |  Secondary Spoke (P20)      |
                     |  homelab-spoke (flock)      |  homelab-spoke (flock)      |
                     +-----------------------------+-----------------------------+
                                                   |
               +----------------+------------------+------------------+---------------+
               |                |                  |                  |               |
               v                v                  v                  v               v
         OpenWrt Routers   Linux & VPS        macOS Hosts       Windows Hosts    K3s & Dual NAS
        (opkg/uci/init.d) (systemd/apt/dnf)  (launchctl/pmset/  (PowerShell      (k3s/Longhorn/
                                              brew/AppleSMC)     UTF-8/WSL2)      Velero/fnos-cli)
```

## Core Components

- **Go Hub**: Single binary + embedded React 19 UI running on an OpenWrt or Linux gateway with zero external database. Network changes are backed up before apply, rolled back automatically by an independent guardian process if unconfirmed, and backed by a `:4443` rescue page.
- **Dual-Active Go Spokes (`homelab-spoke`)**: Lightweight stateless edge daemon (`flock` single-instance lock + priority failover) collecting multi-OS telemetry and executing L0/L1/L2 actions dispatched via ActionBus.
- **4-OS Native Operations**:
  - **OpenWrt**: `logread` logs, `/etc/init.d` service control, `opkg` upgrade checks, and secret-redacted `uci` inspection.
  - **Linux / VPS / NAS**: `journalctl` logs, `systemctl` start/stop/restart, `apt`/`dnf` updates, and OS/kernel metadata.
  - **macOS**: `~/Library/Logs` and `log show`, user LaunchAgent `launchctl kickstart`, `brew outdated`, `pmset` power state, and AppleSMC thermal telemetry.
  - **Windows**: UTF-8 / UTF-16LE `-EncodedCommand` PowerShell execution, `Get-WinEvent` logs, Windows service control, WSL2 distro status, and system specs.
- **Unified Pure-Go CLI (`hl`)**: 14 subcommands (`status`, `ls`, `ps`, `logs`, `svc`, `os`, `power`, `egress`, `k3s`, `nas`, `thermal`, `ai`, `run`, `history`) with aligned tables, `--json` output for scripts/AI, and a local L2 `--confirm` guard.
- **Native 40-Tool AI MCP Gateway (`/mcp`)**: Standard JSON-RPC 2.0 endpoint with scoped tokens, L0/L1/L2 permission tiers, and a unified `ActionBus` audit log. See [`docs/AI_ADAPTATION.md`](docs/AI_ADAPTATION.md).
- **Full Infrastructure Modules**:
  - **Command Center**: Live health score, smart root-cause diagnostics, 24h multi-metric trends (temperature, load, memory, latency), and one-click control actions.
  - **Machine Matrix**: Card view, sortable ranking table, per-machine status pages (unified services, inline log viewer, 2-click armed restart, OS-native inspect chips, `always-on`/`on-demand` power modes), and a dedicated Local Workstation view.
  - **K3s, Longhorn & Velero**: Node/namespace/unhealthy pod diagnostics, live pod logs, Longhorn distributed volumes, Velero backup health, and allowlisted rollout restarts.
  - **Dual NAS & Storage**: Integrates `fnos-cli` for storage pools/RAID, per-disk SMART health, Docker container controls, app updates, and AI memory service probes.
  - **Egress Purity & Multi-Lane Lab**: 3-lane IP purity portrait, AI split-routing probes, browser WebRTC leak check, inline sing-box/Mihomo node switching, and cloud VPS ledger.
  - **Knowledge & Memory Telemetry**: Read-only aggregate counts and health for QMD, LanceDB, Qdrant, and memfw (no private content leaves the host).
  - **macOS Menu Bar Companion (`macos/HomelabBar`)**: Native SwiftUI menu bar app for at-a-glance fleet status and quick console access.

## Quick Start

For full setup, configuration, and rollback instructions, see [`docs/INSTALL.en.md`](docs/INSTALL.en.md) and [`agent/SITE_CONFIG.md`](agent/SITE_CONFIG.md).

### 1. Deploy the Hub (OpenWrt / Linux Gateway)

```bash
# Configure site.json for your network (never commit private site files)
cp agent/site.example.json agent/site.json

# Build the frontend and deploy to your gateway
pnpm install && pnpm build
./deploy/deploy-from-mac.sh router-primary
```

### 2. Run Dual-Active Spokes (macOS / Linux Control Hosts)

```bash
cd agent
go build -o ~/bin/homelab-spoke ./cmd/homelab-spoke

# Configure Hub URL and token in ~/.config/homelab-os/mcp.env:
# HOMELAB_MCP_URL=https://hub.example.ts.net:8443/mcp
# HOMELAB_API_TOKEN=<scoped-token>
~/bin/homelab-spoke --spoke-id mac-mini --priority 10
```

### 3. Install and Use the `hl` CLI

```bash
cd agent
go build -o ~/bin/hl ./cmd/hl

hl status
hl ls --group k3s --sort load
hl ps k3s-01
hl logs k3s-01 k3s -n 20
hl os win-box wsl
hl os mac-mini pmset
hl egress --json
```

### 4. Build the macOS Menu Bar Companion (Optional)

```bash
cd macos/HomelabBar
./build-app.sh
```

### 5. Connect an AI MCP Client (40 Tools)

Point any Streamable HTTP MCP client to `/mcp` with a scoped bearer token (see [`docs/AI_ADAPTATION.md`](docs/AI_ADAPTATION.md)):

```json
{
  "mcpServers": {
    "homelab-os": {
      "url": "https://hub.example.ts.net:8443/mcp",
      "headers": {
        "Authorization": "Bearer YOUR_SCOPED_TOKEN"
      }
    }
  }
}
```

## Security & Safety Guardrails

- **L0 / L1 / L2 Permission Tiers**: `L0` read-only inspection, `L1` controlled reversible actions (non-critical service restarts, thermal policies, container actions), and `L2` high-impact operations (remote reboot) gated by explicit `confirm: true` and CLI `--confirm`.
- **Critical-Service Blocklists**: Both the Hub validator and Spoke executor hard-block stopping or disrupting `sshd`, `ssh`, `tailscaled`, `tailscale`, `dropbear`, `dnsmasq`, `network`, `winmgmt`, `rpcss`, `systemd-*`, and macOS `com.apple.*` system services.
- **Host Isolation & Network Boundary**: Supports explicit host-isolation rules for restricted machines. Keep the Hub inside your LAN or a trusted Tailscale VPN; never expose it directly to the public internet. See [`SECURITY.md`](SECURITY.md).
- **Guardian Rollback**: Gateway network edits run inside a backup-apply-confirm transaction with automatic rollback and an always-reachable `:4443` rescue page.

## Development

```bash
pnpm install
pnpm dev          # Start the Vite dev server
pnpm lint         # Run ESLint
pnpm test         # Run JS architecture/i18n/hygiene tests + all Go tests
pnpm build        # TypeScript check + production bundle
```

See [`CONTRIBUTING.md`](CONTRIBUTING.md) for architecture layout, coding rules, and commit conventions.

## License & Attribution

- License: [MITNC-1.0](LICENSE) (MIT + NO CLAUDE). Copyright (c) 2026 HomeLab OS contributors. Terms are close to MIT: you may use, modify, share, and sell it while keeping the full license text. Anthropic and its affiliates are granted no rights; using AI tools yourself to install or modify this project is unrestricted. This is a source-available license, not an OSI-approved open source license.
- Upstream attribution: Built on and evolved from [`imetn/homelab-os`](https://github.com/imetn/homelab-os), retaining its gateway core, transactional rollback engine, and frontend architecture.
- Third-party components: Includes [Liquid Glass UI](vendor/liquid-glass) (MIT) and map data from Natural Earth (public domain). Product names and logos belong to their respective owners and are used solely for identification.
