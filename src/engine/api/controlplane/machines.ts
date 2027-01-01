import { httpGet, httpPost } from "../../../lib/http.ts";

export interface DiscoveredMachineItem {
  key: string;
  suggestedId: string;
  name: string;
  hostname?: string;
  os?: string;
  vendor?: string;
  primaryIp: string;
  primaryMac?: string;
  sources: string[];
  online: boolean;
  priority: "recommended" | "endpoint" | string;
  suggestedGroup: string;
  suggestedRole: string;
  ignored?: boolean;
  interfaces: Array<{
    label: string;
    ip?: string;
    mac?: string;
    kind: string;
    band?: string;
    speedMbps?: number;
    signalDbm?: number;
    uplink?: string;
    online: boolean;
  }>;
}

export interface DiscoveredMachinesResponse {
  ok: boolean;
  recommended: number;
  total: number;
  autoRegisterClients?: boolean;
  items: DiscoveredMachineItem[];
}

export function fetchDiscoveredMachines(): Promise<DiscoveredMachinesResponse> {
  return httpGet<DiscoveredMachinesResponse>("/api/v2/fleet/discovered", {
    credentials: "same-origin",
    timeoutMs: 10000,
  });
}

export function adoptDiscoveredMachine(payload: {
  id: string;
  name: string;
  role?: string;
  group: string;
  host: string;
  mac?: string;
  extraIps?: string[];
  extraMacs?: string[];
  os?: string;
  powerMode?: string;
  tags?: string[];
}): Promise<{ ok: boolean }> {
  return httpPost<{ ok: boolean }>("/api/v2/fleet/adopt", payload, {
    credentials: "same-origin",
    timeoutMs: 12000,
  });
}

export function setDiscoveryIgnored(key: string, ignored: boolean): Promise<{ ok: boolean }> {
  return httpPost<{ ok: boolean }>(
    "/api/v2/fleet/ignore",
    { key, ignored },
    { credentials: "same-origin", timeoutMs: 8000 },
  );
}

export function setDiscoveryAutoRegister(enabled: boolean): Promise<{ ok: boolean; autoRegisterClients: boolean }> {
  return httpPost<{ ok: boolean; autoRegisterClients: boolean }>(
    "/api/v2/fleet/auto-register",
    { enabled },
    { credentials: "same-origin", timeoutMs: 8000 },
  );
}

export interface TerminalHostItem {
  id: string;
  name: string;
  role?: string;
  group?: string;
  os?: string;
  powerMode?: string;
  online: boolean;
  sshAlias?: string;
  crossdeskId?: string;
  hasDesktop?: boolean;
  isOpenWrt?: boolean;
  isLocalGateway?: boolean;
}

export interface TerminalHostsResponse {
  ok?: boolean;
  hosts: TerminalHostItem[];
}

export interface TerminalExecResponse {
  ok: boolean;
  host: string;
  exitCode: number;
  stdout: string;
  stderr: string;
  durationMs: number;
  cwd?: string;
  error?: string;
}

export interface DesktopHostItem {
  id: string;
  name: string;
  role?: string;
  group?: string;
  os?: string;
  powerMode?: string;
  online: boolean;
  crossdeskId?: string;
  crossdeskOk?: boolean;
  sshOk?: boolean;
  locked?: boolean;
  detail?: string;
}

export interface DesktopHostsResponse {
  ok?: boolean;
  hosts: DesktopHostItem[];
}

export function fetchTerminalHosts(signal?: AbortSignal): Promise<TerminalHostsResponse> {
  return httpGet<TerminalHostsResponse>("/api/v2/terminal/hosts", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export function execTerminalCommand(
  host: string,
  cmd: string,
  cwd?: string,
): Promise<TerminalExecResponse> {
  return httpPost<TerminalExecResponse>(
    "/api/v2/terminal/exec",
    cwd && cwd.trim() ? { host, cmd, cwd: cwd.trim() } : { host, cmd },
    {
      credentials: "same-origin",
      timeoutMs: 25000,
    },
  );
}

export function fetchDesktopHosts(signal?: AbortSignal): Promise<DesktopHostsResponse> {
  return httpGet<DesktopHostsResponse>("/api/v2/desktop/hosts", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export interface HomeTopoInterface {
  label: string;
  ip?: string;
  mac?: string;
  kind?: string;
  online?: boolean;
}

export interface HomeTopoNode {
  id: string;
  name: string;
  role?: string;
  kind:
    | "internet"
    | "modem"
    | "router"
    | "ap"
    | "switch"
    | "nas"
    | "server"
    | "desktop"
    | "phone"
    | "vps"
    | "group"
    | string;
  host?: string;
  group?: string;
  online: boolean;
  standby?: boolean;
  latencyMs?: number;
  tempC?: number;
  load1?: number;
  memPct?: number;
  interfaceCount?: number;
  interfaces?: HomeTopoInterface[];
  machineId?: string;
  hasTerminal?: boolean;
  children?: HomeTopoNode[];
}

export interface HomeTopologyResponse {
  ok?: boolean;
  generatedAt?: number;
  wanUpMbps?: number;
  wanDownMbps?: number;
  root?: HomeTopoNode;
  tree?: HomeTopoNode;
}

export function fetchHomeTopology(signal?: AbortSignal): Promise<HomeTopologyResponse> {
  return httpGet<HomeTopologyResponse>("/api/v2/topology/home", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 10000,
  });
}

// ── Managed APs (Official MiWiFi API + OpenWrt) ───────────────────────────────

export interface ManagedAPRadio {
  wifiIndex: number;
  band: string;
  ssid: string;
  channel: number;
  bandwidth?: string;
  txPower?: string;
  encryption?: string;
  enabled: boolean;
  bssid?: string;
  clientsCount: number;
}

export interface ManagedAPClient {
  mac: string;
  ip?: string;
  name?: string;
  band: string;
  online: boolean;
  signalDbm?: number;
  uptimeSec?: number;
  downSpeedMbps?: number;
  upSpeedMbps?: number;
}

export interface ManagedAPItem {
  id: string;
  name: string;
  model?: string;
  location?: string;
  ip: string;
  mac?: string;
  driver: string;
  online: boolean;
  authStatus: string;
  hardware?: string;
  romVersion?: string;
  routerName?: string;
  uptimeSec?: number;
  cpuLoad?: number;
  cpuCores?: number;
  memUsagePct?: number;
  memTotalText?: string;
  onlineClients: number;
  radios?: ManagedAPRadio[];
  clients?: ManagedAPClient[];
  error?: string;
  checkedAt: number;
}

export interface ManagedAPsResponse {
  ok: boolean;
  count: number;
  aps: ManagedAPItem[];
}

export function fetchManagedAPs(signal?: AbortSignal): Promise<ManagedAPsResponse> {
  return httpGet<ManagedAPsResponse>("/api/v2/aps", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 10000,
  });
}

// ── Managed LAN Switches (Mercury / TP-Link Easy Smart HTTP CGI) ──────────────

export interface ManagedSwitchPort {
  port: number;
  enabled: boolean;
  linkUp: boolean;
  speedConfig?: string;
  speedActual: string;
  speedMbps: number;
  flowControlCfg?: boolean;
  flowControlAct?: boolean;
  txGoodPkt: number;
  txBadPkt: number;
  rxGoodPkt: number;
  rxBadPkt: number;
}

export interface ManagedSwitchItem {
  id: string;
  name: string;
  model?: string;
  location?: string;
  ip: string;
  mac?: string;
  driver: string;
  online: boolean;
  authStatus: "authenticated" | "credentials_required" | "auth_failed" | "unreachable" | string;
  webUrl?: string;
  portalPath?: string;
  firmwareYear?: number;
  description?: string;
  hardware?: string;
  firmware?: string;
  maxPorts: number;
  portsUp: number;
  ports?: ManagedSwitchPort[];
  error?: string;
  checkedAt: number;
}

export interface ManagedSwitchesResponse {
  ok: boolean;
  count: number;
  switches: ManagedSwitchItem[];
}

export function fetchManagedSwitches(signal?: AbortSignal): Promise<ManagedSwitchesResponse> {
  return httpGet<ManagedSwitchesResponse>("/api/v2/switches", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 10000,
  });
}
