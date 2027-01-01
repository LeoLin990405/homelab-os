import type { SecurityZoneId } from "./devices.ts";

export interface UsNode {
  id: string;
  name: string;
  provider: string;
  region: string;
  countryCode: string;
  asn: string;
  latencyMs?: number;
  lossPct?: number;
  status: "healthy" | "degraded" | "tripped" | "unknown";
  role: string;
  probeMode: string;
  uptimePct?: number;
  trafficGb: number;
  connections: number;
}

export interface ProxyGroup {
  id: string;
  name: string;
  icon: string;
  selected: string;
  options: string[];
  mode: "select" | "fallback" | "url-test" | "load-balance";
}

export interface RegionPool {
  id: string;
  name: string;
  code: string;
  mode: "smart" | "url-test" | "fallback" | "select" | "load-balance";
  availableCount: number;
  totalCount: number;
  bestNode: string;
  latencyMs?: number;
  status: "healthy" | "degraded" | "tripped" | "unknown";
  note?: string;
}

export interface DomainStat {
  id: string;
  domain: string;
  appId: string;
  country: string;
  countryCode: string;
  asn: string;
  rule: string;
  egress: string;
  isProxy: boolean;
  downGb: number;
  upGb: number;
  connections: number;
  durationMin: number;
  lastSeen: string;
}

export interface RuleProvider {
  id: string;
  name: string;
  behavior: "domain" | "ipcidr" | "classical";
  target: string;
  ruleCount: number;
  hits: number;
  trafficGb: number;
  updatedAt: string;
  enabled: boolean;
}

export interface AppTrafficItem {
  id: string;
  name: string;
  category: "AI" | "Media" | "Dev" | "Social" | "Apple" | "Gaming";
  route: string;
  downloadGb: number;
  uploadGb: number;
  liveMbps: number;
  connections: number;
}

export interface LiveFlow {
  source?: "mihomo" | "gateway";
  controllable?: boolean;
  id: string;
  time: string;
  clientId: string;
  clientName: string;
  clientIp: string;
  destination: string;
  port: number;
  protocol: "TCP/TLS" | "QUIC/UDP" | "DNS/DoH" | "SMB3" | "WG/UDP";
  appId: string;
  ruleMatched: string;
  action: "proxy" | "allow" | "block";
  egress: string;
  rateMbps: number;
  totalMb: number;
}

export interface ZoneFirewallRule {
  id: string;
  src: SecurityZoneId;
  dst: SecurityZoneId;
  name: string;
  action: "allow" | "return-only" | "block";
  nftExpr: string;
  hits: number;
  enabled: boolean;
  description: string;
}

export interface BlockedAdEvent {
  id: string;
  time: string;
  domain: string;
  clientName: string;
  clientIp: string;
  ruleSet: string;
  whitelisted?: boolean;
}

export interface SystemEvent {
  id: string;
  time: string;
  severity: "info" | "warning" | "critical";
  source: "mwan3" | "mihomo" | "fw4" | "dhcp" | "sqm" | "storage" | "wol";
  message: string;
  backendApi: string;
}

export interface StorageDrive {
  id: string;
  name: string;
  model: string;
  busType: "Built-in" | "External";
  interface: "M.2 NVMe" | "Internal SATA 3.0" | "USB 3.0 (nofail)";
  mountPoint: string;
  filesystem: string;
  role: string;
  totalGb: number;
  usedGb: number;
  tempC?: number;
  healthPct?: number;
  powerOnHours?: number;
  tbwTb?: number;
  readMBs?: number;
  writeMBs?: number;
  state: "active" | "standby" | "syncing" | "unknown";
}

export interface RawSyncRun {
  id: string;
  time: string;
  addedFiles: number;
  sizeGb: number;
  durationSec: number;
  checksumOk: boolean;
  target: string;
}

export interface DockerContainer {
  id: string;
  name: string;
  image: string;
  stack: string;
  role: string;
  status: "running" | "stopped" | "restarting";
  cpuPct?: number;
  memMb?: number;
  memLimitMb?: number;
  ports: string;
  webUrl?: string;
  network: string;
  volumes: string[];
  uptime: string;
  updateAvailable?: boolean;
  logs: string[];
}

export interface SystemPlugin {
  id: string;
  name: string;
  pkg: string;
  version: string;
  category: "Routing" | "Proxy" | "VPN" | "Storage" | "Utility";
  summary: string;
  enabled: boolean;
  status: "running" | "standby" | "stopped";
}

export interface IspHealthSlot {
  hourLabel: string;
  status: "healthy" | "minor" | "degraded" | "outage" | "unknown";
  latencyMs?: number;
  wanUsed: "WAN1" | "WAN2";
  samples?: number;
  offlineSamples?: number;
}

export interface RateSample {
  at: number;
  up: number;
  down: number;
}

/** Applications with live connections, grouped by the gateway from its 2 s connection poll. */
export interface ActiveAppsSummary {
  ts: number;
  apps: Array<{ id: string; label: string; color: string; conns: number; bytes?: number }>;
}
