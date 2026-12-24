---
name: homelab-install
description: Inspect an OpenWrt gateway over SSH, verify hardware and network compatibility, adapt HomeLab OS where needed, and deploy safely with backups and rollback verification.
---

# HomeLab OS Installation & Adaptation

Use this skill when the user asks to install, adapt, or upgrade HomeLab OS on their own OpenWrt gateway.

## Hard Safety Rules

- Never format disks or modify existing PPPoE dial-up, firewall, or proxy rules without explicit confirmation.
- Never ask the user to paste passwords, API tokens, or private keys into chat. Give the user the exact local terminal command instead.
- Never run destructive failure drills on a live home network.
- Never mark a module as working unless you actually verified it against the router's live state.

## Workflow

1. **Read project docs first**:
   - `README.md` (or `README.en.md`)
   - `docs/INSTALL.md`
   - `SECURITY.md`
   - `agent/SITE_CONFIG.md`
   - `docs/AI_ADAPTATION.md`
2. **Inspect the gateway (read-only)**:
   - Ask the user for the gateway SSH address.
   - Check hardware model, CPU architecture (`uname -m`), OpenWrt release, interfaces (`eth*`, WAN L3 device, `br-lan`), mounted data disks, `nft`/`fw4`, `cgroup v2`, Docker, Mihomo (Nikki), Home Assistant, and wireless APs.
   - If the AP is a Xiaomi router, ask whether SSH is already unlocked. If not, explain the risk and let the user decide; if skipped, proceed without wireless radio telemetry.
3. **Gap report before editing**:
   - Compare the target router against the verified baseline (`x86-64`, OpenWrt `fw4`, `eth0`/`pppoe-wan`, `br-lan`).
   - List clearly: what works out of the box, what needs code adaptation (see `docs/AI_ADAPTATION.md`), and what is unavailable.
   - Wait for explicit user approval before modifying files or deploying.
4. **Backup & configure**:
   - Back up router configuration locally first.
   - Generate `<DataDir>/site.json` (`chmod 600`, outside git) using real local values.
   - Deploy using `./deploy/deploy-from-mac.sh <gateway> --init` for first install, or `./deploy/deploy-from-mac.sh <gateway>` for routine updates.
5. **Module-by-module verification**:
   - Compare UI data against real router outputs for Network, Device Controls, Proxy, Speedtest, Storage, Docker, AI/Service Registry, and `:4443` Rescue page.
   - Ask before running any test that disconnects clients or interrupts WAN.
6. **Final report**:
   - Output a status table marking every module as `Working`, `Missing hardware/service`, or `Not verified`.
   - Include exact instructions for opening the console, updating, and uninstalling.
