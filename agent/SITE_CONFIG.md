# Site Configuration (`site.json`)

`homelab-agent` separates deployment-specific topology (IPs, domains, AP hardware, fleet inventory, storage mounts, room labels, probe targets, proxy autopilot) from source code. At startup, the Hub reads `<DataDir>/site.json` (`agent/internal/config/site.go`).

A synthetic template is provided in [site.example.json](site.example.json). Real site files MUST stay outside git and remain readable only by root (`chmod 600`).

> **What lives in `site.json` vs Spoke `mcp.env`**:
> - `site.json` declares the gateway's static topology, `fleetNodes`, `hostServices`, `apNodes`, `storageMounts`, `driveRoots`, `probeTargets`, and `autopilot` rules.
> - Live **Spoke** telemetry (`spokes`, `nas`, `k3s`, `thermal`, `ops`, `knowledge`) is pushed dynamically by `homelab-spoke` to `POST /api/v1/spokes/ingest` (configured via `~/.config/homelab-os/mcp.env`: `HOMELAB_HUB_URL`/`HOMELAB_MCP_URL`, `HOMELAB_API_TOKEN`, optional `HOMELAB_FNOS_PROFILES` and `HOMELAB_NAS_PROBES`).
> - **Egress Audit** (`GET /api/v2/egress/audit`) runs dynamically on the Hub across 3 lanes (`direct`, `proxy`, and optional residential `:7899` listener on the gateway's LAN IP) and reads `/etc/sing-box/config.json` + `/etc/crontabs/root` for guardrail status.

---

## Configuration Schema

### 1. Host & Network Identity

| Field | Type | Description |
| --- | --- | --- |
| `hostName` | `string` | Display hardware/host name shown in telemetry (fallback: OS hostname / `"HomeLab Gateway"`). |
| `routerLabel` | `string` | Label for router-owned IPs in client/traffic views (default: `"主路由本机"`). |
| `gatewayIp` | `string` | Primary LAN gateway IPv4 address (e.g. `192.0.2.1`). Added to `allowedHosts` and used for rescue listener binding. |
| `lanSubnet` | `string` | LAN CIDR block (e.g. `192.0.2.0/24`). Controls LAN trust scope, static DHCP validation, port-forward target validation, and WoL directed broadcast. |
| `modemIp` | `string` | Optional upstream optical modem management IP. |
| `rescuePort` | `int` | TLS port for the LAN-only rescue endpoint (default: `4443`, valid range `1..65535`). |
| `kernelDirectTracking` | `bool` | Enables kernel-level direct traffic tracking when supported by the gateway nftables setup. |

### 2. Host & Domain Policies

| Field | Type | Description |
| --- | --- | --- |
| `allowedHosts` | `string[]` | Hostnames/IPs permitted in HTTP `Host` / `Origin` checks (anti-DNS-rebinding). Include your Tailscale HTTPS hostname (e.g. `hub.example.ts.net`). Loopback (`127.0.0.1`, `localhost`, `::1`) is always allowed. |
| `speedHosts` | `string[]` | Dedicated speedtest virtual hosts (automatically included in `allowedHosts`). |
| `privateDomains` | `string[]` | Internal/private root domains excluded from external DNS/analytics classification. |
| `protectedDomains` | `string[]` | Domains protected against accidental local DNS rewrites (`homeassistant.local`, `localhost`, `local`, plus `allowedHosts` and `speedHosts` are always included). |

### 3. Fleet Inventory (`fleetNodes`) — HomelabOS v3

Array of managed Homelab machines probed periodically by the Hub (`GET /api/v2/machines`, `GET /api/v2/insights/live`, `GET /api/v2/fleet/history`, `hl ls`) and enriched with live Spoke telemetry (`FleetNodeConfig` in `agent/internal/config/site.go`):

| Field | Type | Description |
| --- | --- | --- |
| `id` | `string` | Unique machine ID (e.g. `router-primary`, `k3s-01`, `nas-primary`, `mac-mini`, `win-box`, `vps-us`). |
| `name` | `string` | Human-readable display name. |
| `role` | `string` | Short role description shown in Machine Matrix cards. |
| `group` | `string` | Display group label (e.g. `"K3s Cluster"`, `"NAS & Storage"`, `"Cloud VPS"`, `"Workstations"`, `"Routers & Network"`). `hl ls --group` supports short aliases (`k3s`, `vps`, `nas`, `router`, `desktop`) and case-insensitive substrings. |
| `host` | `string` | Probe target IP or hostname (LAN or private mesh address). |
| `port` | `int` | Optional TCP probe port (defaults to `22` when `url` is unset). |
| `url` | `string` | Optional HTTP/HTTPS liveness probe URL (e.g. for web services or iLO/BMC endpoints). |
| `metricsUrl` | `string` | Optional Prometheus `node_exporter` metrics URL for load, memory, disk volumes, CPU/hotspot temperature, and failed systemd unit counts. |
| `webUrl` | `string` | Optional management UI link shown on the machine card. |
| `mac` | `string` | Optional normalized MAC address used by Wake-on-LAN (`hl power <host> wake`, `homelab_wake_device`). |
| `powerMode` | `string` | `"always-on"` (default) or `"on-demand"`. Offline `"on-demand"` workstations show as `standby` instead of triggering critical offline alerts or penalizing Health Score. |
| `crossdeskId` | `string` | Optional remote desktop identifier displayed on workstation cards. |
| `provider` | `string` | Optional hosting provider name for VPS ledger entries (e.g. `"Example Cloud"`). |
| `renewalDate` | `string` | Optional VPS renewal date (`YYYY-MM-DD`); triggers live insight warnings at <=30 days and critical alerts at <=7 days. |
| `billingCycle` | `string` | Optional billing cadence label (e.g. `"yearly"`, `"monthly"`). |
| `volumes` | `string[]` | Mount points to track from `metricsUrl` (e.g. `["/", "/mnt/data"]`); triggers disk alerts at >=85% (warn) and >=92% (critical). |
| `tags` | `string[]` | Filter/classification tags (e.g. `["k3s", "ubuntu"]`, `["router"]`, `["nas"]`, `["vps", "us"]`, `["macos", "ego"]`, `["windows", "ego"]`). |

### 4. Gateway Host Daemons (`hostServices`)

Array of `{ "id": "<init.d-script>", "name": "<display-name>" }` entries describing OpenWrt `/etc/init.d/<id>` daemons reported by `/api/v1/gateway/services` and `homelab_gateway_services`.

### 5. Wireless Infrastructure (`apNodes`, `infraMacs`, `infraMacMasks`)

- `apNodes[]`: Managed APs and Mesh satellites (`id`, `name`, `model`, `ip`, `mac`, `isMesh`, `location`, `sshHost`, `sshUser`, `sshKeyPath`, `radioMacPrefix`, `uplinkNode`, `uplinkBand`, `uplinkSsid`, `radios[]`). Without `sshKeyPath` the AP is not polled over SSH.
- `infraMacs[]`: Additional infrastructure device MACs excluded from regular client controls.
- `infraMacMasks[][2]`: `[mask, expected]` 6-byte MAC bitmask pairs identifying multi-BSSID AP radios.

### 6. Floorplan Room Presence (`roomPresence`)

Map of keyword/area name to `{ "roomId", "roomName", "order" }`. Longer keys are matched before shorter substrings when mapping Home Assistant entities to floorplan rooms.

### 7. File Browser Roots (`driveRoots`)

Array of storage volumes exposed to the Drive API (`/api/v1/files/*`) and Samba path validation:

| Field | Type | Description |
| --- | --- | --- |
| `key` | `string` | Stable root ID (e.g. `nvme`, `sata`). |
| `label` | `string` | Primary UI display title. |
| `subtitle` | `string` | Secondary UI description. |
| `path` | `string` | Absolute mount path (e.g. `/mnt/nvme-docker`). |
| `filesystem` | `string` | Filesystem hint (`ext4`, `exfat`, `vfat`; `exfat`/`vfat` enables case-insensitive rename conflict checks). |
| `requireMount` | `bool` | When `true`, writes refuse to proceed unless `path` is actively mounted. |

When `driveRoots` is omitted, Drive defaults to an empty root list (fail-closed).

### 8. Storage Mounts & Router Data Directory (`storageMounts`)

| Field | Type | Description |
| --- | --- | --- |
| `primaryMount`, `secondaryMount`, `overlayMount` | `string` | Primary Docker/app mount, secondary bulk HDD mount (never stat'd for symlink checks to avoid waking spun-down disks), and system overlay mount. |
| `primaryBlockDev`, `secondaryBlockDev`, `overlayBlockDev` | `string` | Block device paths for I/O and disk health telemetry. |
| `primaryFs`, `secondaryFs`, `overlayFs` | `string` | Filesystem labels for display. |
| `primaryLabel`, `secondaryLabel`, `overlayLabel` | `string` | Human-readable volume titles. |
| `primaryRole`, `secondaryRole`, `overlayRole` | `string` | Short role descriptions. |
| `routerDataDir` | `string` | Canonical persistent data directory passed via `-data` on the installed router (e.g. `/mnt/nvme-docker/apps/hl-home`). |

### 9. Home Assistant, Probes, Speed Test & Proxy View

- `haRecorderDb`, `haStorageDir`: Optional read-only paths to Home Assistant SQLite DB and `.storage` directory.
- `probeTargets`: `localUrl`, `externalHost`, `extraTcp[]`, `localDns` (default `127.0.0.1:53`), `pingHosts[]`, `proxyGroups[]`.
- `speedNodeLabel`, `speedTest` (`serverId`, `preferredRegions[]`, `proxyGroup`), `proxyView` (`expandedGroups[]`, `hiddenGroups[]`, `nodeProviders{}`).
- `containers`: Map of container name to `{ "role", "webUrl" }`.
- `escapeInterface`: Physical LAN port (e.g. `eth5`) exempted from device restrictions.
- `autopilot`: `hosts[]` (`id`, `groupName`, `label`, `tier`: `core`|`bulk`, `protocols[]`) and `lanes[]` (`id`, `groupName`, `priorityHosts[]`, `allowPublic`, `syncWithCore`, `pinnedHost`, `eligibilityKey`).

---

## Sanitized v3 Example Snippet (`fleetNodes` & `hostServices`)

```json
{
  "hostName": "router-primary",
  "gatewayIp": "192.0.2.1",
  "lanSubnet": "192.0.2.0/24",
  "rescuePort": 4443,
  "allowedHosts": [
    "hub.example.ts.net",
    "homelab.example",
    "192.0.2.1"
  ],
  "hostServices": [
    { "id": "sing-box", "name": "sing-box Proxy" },
    { "id": "tailscale", "name": "Tailscale Mesh" },
    { "id": "dnsmasq", "name": "DHCP / DNS" }
  ],
  "fleetNodes": [
    {
      "id": "k3s-01",
      "name": "K3s Control Node 01",
      "role": "K3s Control Plane",
      "group": "K3s Cluster",
      "host": "192.0.2.11",
      "port": 22,
      "metricsUrl": "http://192.0.2.11:9100/metrics",
      "powerMode": "always-on",
      "volumes": ["/", "/var/lib/longhorn"],
      "tags": ["k3s", "ubuntu"]
    },
    {
      "id": "nas-primary",
      "name": "Primary NAS",
      "role": "Storage & Docker NAS",
      "group": "NAS & Storage",
      "host": "192.0.2.20",
      "metricsUrl": "http://192.0.2.20:9100/metrics",
      "webUrl": "https://nas-primary.example",
      "powerMode": "always-on",
      "volumes": ["/", "/vol1"],
      "tags": ["nas", "primary"]
    },
    {
      "id": "win-box",
      "name": "Windows Workstation",
      "role": "Win11 + WSL2",
      "group": "Workstations",
      "host": "192.0.2.30",
      "mac": "02:00:00:00:01:30",
      "powerMode": "on-demand",
      "tags": ["windows", "ego"]
    },
    {
      "id": "vps-us",
      "name": "VPS US-West",
      "role": "Interactive Egress Node",
      "group": "Cloud VPS",
      "host": "198.51.100.10",
      "metricsUrl": "http://198.51.100.10:9100/metrics",
      "provider": "Example Cloud",
      "renewalDate": "2027-01-15",
      "billingCycle": "yearly",
      "powerMode": "always-on",
      "volumes": ["/"],
      "tags": ["vps", "us"]
    }
  ]
}
```

---

## Fail-Closed Semantics

### Missing `site.json`

1. `config.Load` logs a warning and returns `config.Default()`.
2. `ContainsLANIP` trusts **only** loopback (`127.0.0.0/8`, `::1/128`) and Tailscale CGNAT (`100.64.0.0/10`)—never wildcard RFC 1918 subnets.
3. `IsLANHostIP` returns `false`, `IsAllowedHost` allows **only** loopback (`127.0.0.1`, `localhost`, `::1`), and Drive/Samba roots default to empty.
4. On an installed router, `prepareRouter` binds `routerDataDir` to `-data` and emits a `WARN` log so cgroup limits, guardian recovery, and policy6 enforcement never silently turn off.

### Corrupt `site.json`

1. `config.Load` returns `config.Default()` with `Corrupt = true`.
2. `ContainsLANIP` and `IsLANHostIP` return `false` for all addresses; `IsAllowedHost` allows loopback only.
3. Validate syntax (`jq . <DataDir>/site.json`) and restart `homelab-agent`.

---

## Authentication (`auth.json`) & Deployment Checklist

1. Copy `agent/site.example.json` to `<DataDir>/site.json` (`chmod 600`, `chown root:root`) and populate your real topology.
2. Validate JSON (`jq . <DataDir>/site.json`) and verify `-data` in `/etc/init.d/homelab-agent` matches `storageMounts.routerDataDir`.
3. Initialize console password via `--init` during install or `printf %s "$PASSWORD" | homelab-agent --init-auth -out <DataDir>/auth.json` (re-running `--init-auth` rotates `sessionSecretHex` and invalidates all browser sessions and API tokens).
4. Restart `homelab-guardian` and `homelab-agent`, then verify `curl -fsS http://127.0.0.1:4180/api/v1/health`.
5. Keep `site.json`, `auth.json`, and `api-tokens.json` strictly out of git.
