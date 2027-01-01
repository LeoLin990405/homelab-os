import { httpGet, httpPost } from "../../lib/http";

export interface SpokePresence {
  id: string;
  capabilities: string[];
  priority?: number;
  lastSeen: number;
  online: boolean;
}

export interface FleetHistorySample {
  at: number;
  online: boolean;
  tempC?: number;
  load1?: number;
  memPct?: number;
  latencyMs?: number;
}

export interface SmartInsightAction {
  label: string;
  action: string;
  args?: Record<string, unknown>;
}

export interface SmartInsightItem {
  id: string;
  severity: "critical" | "warn" | "info" | string;
  category: string;
  nodeId?: string;
  title: string;
  summary: string;
  cause?: string;
  action?: SmartInsightAction;
}

export interface LiveInsightsResponse {
  generatedAt: number;
  healthScore: number;
  statusLabel: string;
  summary: string;
  items: SmartInsightItem[];
}

export interface FleetHistoryResponse {
  windowHours: number;
  stepSec: number;
  nodes: Record<string, FleetHistorySample[]>;
}

export interface ActionSpecItem {
  name: string;
  tier: "L0" | "L1" | string;
  scope: string;
  capability: string;
  description: string;
  timeoutSec: number;
}

export interface ActionAuditRecord {
  id: string;
  action: string;
  target?: string;
  tier: string;
  actor: string;
  spokeId?: string;
  status: "ok" | "error" | "timeout" | string;
  durationMs: number;
  createdAt: number;
  finishedAt: number;
  error?: string;
  result?: unknown;
}

export interface V2ActionsPayload {
  spokes: SpokePresence[];
  catalog: ActionSpecItem[];
  recent: ActionAuditRecord[];
}

export interface EgressLaneResult {
  id: string;
  label: string;
  online: boolean;
  ip?: string;
  country?: string;
  countryCode?: string;
  city?: string;
  asn?: number;
  org?: string;
  isp?: string;
  ipType?: string;
  purityScore?: number;
  grade?: string;
  colo?: string;
  latencyMs?: number;
  error?: string;
}

export interface EgressTargetResult {
  name: string;
  category?: string;
  lane: string;
  url: string;
  reachable: boolean;
  httpStatus?: number;
  latencyMs?: number;
  riskFlag?: string;
  exitHint?: string;
  error?: string;
}

export interface ClaudeTrustFactor {
  id: string;
  label: string;
  status: "pass" | "warn" | "fail" | string;
  detail: string;
  delta: number;
}

export interface ClaudeTrustReport {
  score: number;
  grade: string;
  verdict: string;
  laneId?: string;
  exitIp?: string;
  factors: ClaudeTrustFactor[];
}

export interface DNSResolverCheck {
  name: string;
  address: string;
  scope: string;
  status: string;
  detail?: string;
}

export interface DNSLeakReport {
  leaking: boolean;
  summary: string;
  directCountry?: string;
  proxyCountry?: string;
  resolvers: DNSResolverCheck[];
}

export interface EgressPingLane {
  id: string;
  label: string;
  reachable: boolean;
  tcpMs?: number;
  httpMs?: number;
  httpStatus?: number;
  error?: string;
}

export interface EgressPingResult {
  target: string;
  checkedAt: number;
  lanes: EgressPingLane[];
}

export interface PortalAppItem {
  id: string;
  hostId?: string;
  name: string;
  role?: string;
  group: string;
  icon: "router" | "nas" | "monitor" | "k3s" | "app" | string;
  online: boolean;
  powerMode?: string;
  host?: string;
  proxyPath: string;
  directUrl: string;
  recommendedMode: "proxy" | "direct";
  tags?: string[];
}

export interface PortalAppsResponse {
  apps: PortalAppItem[];
  total: number;
}

export interface EgressGuardrails {
  stunReject: boolean;
  resiConfigured: boolean;
  resiProxyListening: boolean;
  failoverCronActive: boolean;
  peerWatchActive: boolean;
  weeklyAuditActive: boolean;
}

export interface EgressAuditResult {
  checkedAt: number;
  lanes: EgressLaneResult[];
  targets: EgressTargetResult[];
  guardrails: EgressGuardrails;
  claudeTrust?: ClaudeTrustReport;
  dnsLeak?: DNSLeakReport;
}

export function fetchEgressAudit(refresh = false, signal?: AbortSignal): Promise<EgressAuditResult> {
  return httpGet<EgressAuditResult>(refresh ? "/api/v2/egress/audit?refresh=1" : "/api/v2/egress/audit", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 25000,
  });
}

export function fetchEgressPing(target: string, signal?: AbortSignal): Promise<EgressPingResult> {
  return httpGet<EgressPingResult>(`/api/v2/egress/ping?target=${encodeURIComponent(target)}`, {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 18000,
  });
}

export function fetchPortalApps(signal?: AbortSignal): Promise<PortalAppsResponse> {
  return httpGet<PortalAppsResponse>("/api/v2/portal/apps", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export function fetchV2Actions(signal?: AbortSignal): Promise<V2ActionsPayload> {
  return httpGet<V2ActionsPayload>("/api/v2/actions", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export function fetchFleetHistory(nodeId?: string, signal?: AbortSignal): Promise<FleetHistoryResponse> {
  const qs = nodeId ? `?nodeId=${encodeURIComponent(nodeId)}` : "";
  return httpGet<FleetHistoryResponse>(`/api/v2/fleet/history${qs}`, {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export function fetchLiveInsights(signal?: AbortSignal): Promise<LiveInsightsResponse> {
  return httpGet<LiveInsightsResponse>("/api/v2/insights/live", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export interface MemoryProcItem {
  pid: number;
  name: string;
  rssMb: number;
  memPct: number;
  cmd?: string;
}

export interface OllamaLoadedModel {
  name: string;
  size: string;
  processor?: string;
  until?: string;
}

export interface MachineMemoryInspectResult {
  host: string;
  os?: string;
  totalGb: number;
  usedGb: number;
  availGb: number;
  wiredGb?: number;
  compressedGb?: number;
  cacheGb?: number;
  swapUsedGb?: number;
  swapTotalGb?: number;
  pressure: "normal" | "elevated" | "high" | string;
  oomEvents?: number;
  topMemProcs?: MemoryProcItem[];
  ollamaLoaded?: OllamaLoadedModel[];
}

export interface StorageMountItem {
  mount: string;
  fs?: string;
  totalGb: number;
  usedGb: number;
  availGb: number;
  usedPct: number;
}

export interface StorageCacheItem {
  target: string;
  label: string;
  path: string;
  sizeMb: number;
  safeAuto?: boolean;
  note?: string;
}

export interface MachineStorageInspectResult {
  host: string;
  os?: string;
  mounts?: StorageMountItem[];
  caches?: StorageCacheItem[];
}

export interface AITriageFinding {
  category: "memory" | "storage" | "service" | string;
  severity: "ok" | "warn" | "critical" | string;
  title: string;
  detail: string;
}

export interface AITriageRecommendation {
  id: string;
  title: string;
  reason: string;
  tier: "L1" | "L2" | string;
  action: string;
  args?: Record<string, unknown>;
  estimatedReclaim?: string;
}

export interface AITriageResponse {
  host: string;
  engine: "llm" | "rules" | string;
  model?: string;
  generatedAt: number;
  severity: "ok" | "warn" | "critical" | string;
  summary: string;
  findings?: AITriageFinding[];
  recommendations?: AITriageRecommendation[];
  memory?: MachineMemoryInspectResult;
  storage?: MachineStorageInspectResult;
}

export function runControlPlaneAction(
  action: string,
  args: Record<string, unknown> = {},
): Promise<ActionAuditRecord> {
  return httpPost<ActionAuditRecord>(
    "/api/v2/actions/run",
    { action, args },
    {
      credentials: "same-origin",
      timeoutMs: 95000,
    },
  );
}

export function runAITriage(
  host?: string,
  focus: "memory" | "storage" | "all" = "all",
): Promise<AITriageResponse> {
  return httpPost<AITriageResponse>(
    "/api/v2/ai/triage",
    host ? { host, focus } : { focus },
    {
      credentials: "same-origin",
      timeoutMs: 45000,
    },
  );
}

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

export interface ComputeActiveProc {
  hostId?: string;
  hostName?: string;
  pid: number;
  name: string;
  category?: "compile" | "agent" | "inference" | "workload" | string;
  cpuPct: number;
  memPct: number;
  tempC?: number;
}

export interface TaskTestResult {
  passed: number;
  failed: number;
  skipped: number;
  reruns?: number;
  category?: string;
  commit?: string;
  manifest?: string;
  failures?: string[];
}

export interface ScheduledTaskSummary {
  id: string;
  title: string;
  repo?: string;
  weight: string;
  needSlots: number;
  needMemGb: number;
  status: string;
  claimedBy?: string;
  submittedBy: string;
  progress?: string;
  leaseExpiresAt?: number;
  startedAt?: number;
}

export interface ScheduledTask {
  id: string;
  title: string;
  repo?: string;
  weight: "light" | "medium" | "heavy" | string;
  needSlots: number;
  needMemGb: number;
  needOs?: string;
  needTools?: string[];
  preferredHost?: string;
  cmd?: string;
  cwd?: string;
  priority: number;
  submittedBy: string;
  claimedBy?: string;
  assignedHost?: string;
  assignedName?: string;
  leaseId?: string;
  leaseExpiresAt?: number;
  ttlSec: number;
  status: "queued" | "ready" | "claimed" | "running" | "done" | "failed" | "cancelled" | "expired" | string;
  queuePos?: number;
  waitReason?: string;
  progress?: string;
  jobId?: string;
  exitCode?: number;
  summary?: string;
  testResult?: TaskTestResult;
  evidencePath?: string;
  version: number;
  createdAt: number;
  claimedAt?: number;
  finishedAt?: number;
  updatedAt: number;
}

export interface ComputeSchedulerSnapshot {
  totalSlots: number;
  usedSlots: number;
  freeSlots: number;
  activeCount: number;
  readyCount: number;
  queuedCount: number;
  activeLeases: ScheduledTask[];
  readyTasks: ScheduledTask[];
  queuedTasks: ScheduledTask[];
  recentTasks: ScheduledTask[];
  wakeableNodes: { id: string; name: string; os?: string; role?: string }[];
}

export interface ComputeNodeCapacity {
  id: string;
  name: string;
  role?: string;
  group?: string;
  os?: string;
  online: boolean;
  powerMode?: string;
  cores: number;
  load1?: number;
  loadRatio?: number;
  memTotalGb?: number;
  memUsedGb?: number;
  memAvailGb?: number;
  tempC?: number;
  maxTempC?: number;
  batteryPct?: number;
  locked?: boolean;
  status: "idle" | "busy" | "hot" | "standby" | "offline" | string;
  idleScore: number;
  reasons?: string[];
  tools?: string[];
  maxSlots?: number;
  usedSlots?: number;
  freeSlots?: number;
  reservedMemGb?: number;
  remainingMemGb?: number;
  canAccept?: string[];
  activeTasks?: ScheduledTaskSummary[];
  activeProcs?: ComputeActiveProc[];
}

export interface ManagedJob {
  id: string;
  host: string;
  hostName?: string;
  label?: string;
  cmd: string;
  cwd?: string;
  actor?: string;
  taskId?: string;
  leaseId?: string;
  timeoutSec?: number;
  status: "running" | "ok" | "error" | "cancelled" | string;
  exitCode?: number;
  durationMs?: number;
  stdout?: string;
  stderr?: string;
  error?: string;
  startedAt: number;
  finishedAt?: number;
}

export interface ComputeCapacityResponse {
  ok?: boolean;
  generatedAt: number;
  summary: {
    total: number;
    online: number;
    idle: number;
    busy: number;
    hot: number;
    standby: number;
  };
  recommended: ComputeNodeCapacity[];
  nodes: ComputeNodeCapacity[];
  activeJobs?: ComputeActiveProc[];
  managedJobs?: ManagedJob[];
  scheduler?: ComputeSchedulerSnapshot;
}

export interface ManagedJobsResponse {
  ok?: boolean;
  jobs: ManagedJob[];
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

export function fetchComputeCapacity(
  params?: { os?: string; minMemGb?: number },
  signal?: AbortSignal,
): Promise<ComputeCapacityResponse> {
  const qs = new URLSearchParams();
  if (params?.os && params.os !== "all") qs.set("os", params.os);
  if (typeof params?.minMemGb === "number" && params.minMemGb > 0) qs.set("minMemGb", String(params.minMemGb));
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  return httpGet<ComputeCapacityResponse>(`/api/v2/compute/capacity${suffix}`, {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 10000,
  });
}

export function fetchManagedJobs(signal?: AbortSignal): Promise<ManagedJobsResponse> {
  return httpGet<ManagedJobsResponse>("/api/v2/jobs", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export function runManagedJob(payload: {
  host: string;
  cmd: string;
  label?: string;
  cwd?: string;
}): Promise<{ ok: boolean; job: ManagedJob }> {
  return httpPost<{ ok: boolean; job: ManagedJob }>("/api/v2/jobs/run", payload, {
    credentials: "same-origin",
    timeoutMs: 15000,
  });
}

export function cancelManagedJob(id: string): Promise<{ ok: boolean; job?: ManagedJob }> {
  return httpPost<{ ok: boolean; job?: ManagedJob }>(
    "/api/v2/jobs/cancel",
    { id },
    { credentials: "same-origin", timeoutMs: 8000 },
  );
}

export function cancelScheduledTask(
  taskId: string,
  summary = "控制台人工取消",
): Promise<{ ok: boolean; task?: ScheduledTask }> {
  return httpPost<{ ok: boolean; task?: ScheduledTask }>(
    "/api/v2/compute/tasks/complete",
    { taskId, status: "cancelled", summary },
    { credentials: "same-origin", timeoutMs: 8000 },
  );
}

export function fetchHomeTopology(signal?: AbortSignal): Promise<HomeTopologyResponse> {
  return httpGet<HomeTopologyResponse>("/api/v2/topology/home", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 10000,
  });
}

export interface UpdatePackageItem {
  name: string;
  current: string;
  target: string;
}

export interface HostUpdateStatus {
  id: string;
  name: string;
  group?: string;
  role?: string;
  os?: string;
  online: boolean;
  manager: "apt" | "dnf" | "pacman" | "homebrew" | "winget" | "opkg" | "apk" | "none" | string;
  permission: "ready" | "needs_sudo" | "advisory" | "readonly" | "offline" | string;
  riskTier: "safe_1click" | "guarded_confirm" | "advisory" | "readonly" | string;
  canUpgrade: boolean;
  requiresConfirm: boolean;
  upgradableCount: number;
  packages?: UpdatePackageItem[];
  sshUser?: string;
  sudoSetupSteps?: string[];
  advisoryNote?: string;
  checkedAt?: number;
  error?: string;
  lastUpgradeJob?: ManagedJob | null;
}

export interface FleetUpdatesSummary {
  totalHosts: number;
  onlineHosts: number;
  upgradableHosts: number;
  totalPackages: number;
  readyHosts: number;
  needsSudoHosts: number;
  guardedHosts: number;
  advisoryHosts: number;
  readonlyHosts: number;
  runningJobs: number;
}

export interface FleetUpdatesResponse {
  generatedAt: number;
  cached?: boolean;
  summary: FleetUpdatesSummary;
  hosts: HostUpdateStatus[];
}

export interface UpgradeTriggerRequest {
  host?: string;
  confirm?: boolean;
  allReady?: boolean;
}

export interface UpgradeTriggerResponse {
  ok: boolean;
  jobs: ManagedJob[];
  skipped?: Array<{ host: string; reason: string }>;
}

export function fetchFleetUpdates(refresh = false, signal?: AbortSignal): Promise<FleetUpdatesResponse> {
  return httpGet<FleetUpdatesResponse>(refresh ? "/api/v2/updates?refresh=1" : "/api/v2/updates", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: refresh ? 45000 : 25000,
  });
}

export function triggerFleetUpgrade(req: UpgradeTriggerRequest): Promise<UpgradeTriggerResponse> {
  return httpPost<UpgradeTriggerResponse>("/api/v2/updates/upgrade", { ...req }, {
    credentials: "same-origin",
    timeoutMs: 15000,
  });
}

export interface EnergyPlugItem {
  id: string;
  alias: string;
  parentId?: string;
  parentAlias?: string;
  excludedFromTotal?: boolean;
  ieeeAddr?: string;
  model?: string;
  vendor?: string;
  state: string;
  powerW: number;
  voltageV: number;
  currentA: number;
  energyKwh: number;
  todayKwh: number;
  estDailyKwh: number;
  estDailyCost: number;
  tempC?: number;
  lqi?: number;
  outageCount?: number;
  sharePct: number;
}

export interface EnergyHistoryPoint {
  at: number;
  totalPowerW: number;
  totalEnergyKwh: number;
}

export interface EnergySummary {
  totalPowerW: number;
  avgVoltageV: number;
  totalCurrentA: number;
  totalEnergyKwh: number;
  todayKwh: number;
  last24hKwh: number;
  estDailyKwh: number;
  estMonthlyKwh: number;
  estDailyCost: number;
  estMonthlyCost: number;
  peakPower24hW: number;
  plugCount: number;
  onlinePlugs: number;
  rootPlugCount?: number;
  excludedPlugCount?: number;
}

export interface FleetEnergyResponse {
  configured: boolean;
  online: boolean;
  bridgeState: string;
  updatedAt: number;
  tariffRmbPerKwh: number;
  currency: string;
  error?: string;
  summary: EnergySummary;
  plugs: EnergyPlugItem[];
  history: EnergyHistoryPoint[];
}

export interface EnergyConfigRequest {
  tariffRmbPerKwh?: number;
  plugAliases?: Record<string, string>;
}

export interface EnergyConfigResponse {
  ok: boolean;
  tariffRmbPerKwh: number;
  plugAliases?: Record<string, string>;
}

export function fetchFleetEnergy(refresh = false, signal?: AbortSignal): Promise<FleetEnergyResponse> {
  return httpGet<FleetEnergyResponse>(refresh ? "/api/v2/energy?refresh=1" : "/api/v2/energy", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 12000,
  });
}

export function updateEnergyConfig(req: EnergyConfigRequest): Promise<EnergyConfigResponse> {
  return httpPost<EnergyConfigResponse>("/api/v2/energy/config", { ...req }, {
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

// ── Local AI Models Real-Time Monitor (M5 / M4a / Fleet) ──────────────────────

export interface ModelEngineInfo {
  id: string;
  kind: string;
  label: string;
  endpoint?: string;
  port?: number;
  pid?: number;
  status: "online" | "degraded" | "offline" | string;
  latencyMs?: number;
  rssMb?: number;
  cpuPct?: number;
  loadedCount: number;
  installedCount: number;
  installedModels?: string[];
  error?: string;
}

export interface LoadedModelInfo {
  engineId: string;
  engineKind: string;
  name: string;
  family?: string;
  parameterSize?: string;
  quantization?: string;
  vramGb: number;
  ramGb?: number;
  contextLen?: number;
  processor?: string;
  expiresAt?: string;
  callerHint?: string;
}

export interface ModelCallerInfo {
  appName: string;
  pid?: number;
  processCmd?: string;
  remoteHost?: string;
  engineId: string;
  port?: number;
  modelName?: string;
  state: "active" | "preload" | "idle" | "tunnel" | string;
  rssMb?: number;
  cpuPct?: number;
}

export interface ModelCallEvent {
  ts: string;
  engineId: string;
  method?: string;
  path?: string;
  modelName?: string;
  callerApp?: string;
  clientIp?: string;
  statusCode: number;
  latencyMs: number;
  error?: string;
}

export interface ModelAnomaly {
  code: string;
  severity: "critical" | "warn" | string;
  engineId?: string;
  modelName?: string;
  title: string;
  summary: string;
}

export interface ModelGPULease {
  id: string;
  owner: string;
  workload: string;
  model?: string;
  priority: number;
  estimatedVramGb: number;
  heavy: boolean;
  pid?: number;
  acquiredAt?: number;
  expiresAt?: number;
}

export interface ModelGPUWaiter {
  id: string;
  owner: string;
  workload: string;
  priority: number;
  pid?: number;
  requestedAt?: number;
}

export interface ModelGPUBudget {
  maxTotalVramGb: number;
  maxConcurrentHeavyJobs: number;
  reservedVramGb?: Record<string, number>;
  reservedTotalGb: number;
  activeVramGb: number;
  availableVramGb: number;
  activeHeavy: number;
  leases: ModelGPULease[];
  waiters: ModelGPUWaiter[];
}

export interface ModelRouteTarget {
  nodeId: string;
  engineId: string;
  model: string;
  endpoint: string;
  tier: string;
  requireLease: boolean;
  workload?: string;
  estimatedVramGb?: number;
  note?: string;
}

export interface ModelLaneLiveStatus {
  laneId: string;
  name: string;
  priority: number;
  apps: string[];
  description?: string;
  decision: "local_direct" | "local_queued" | "cloud_fallback" | "blocked" | string;
  activeTarget?: ModelRouteTarget;
  fallbackHint?: string;
  reason: string;
}

export interface ModelRouteDecision {
  ok: boolean;
  lane: string;
  laneName: string;
  priority: number;
  decision: string;
  selected?: ModelRouteTarget;
  leaseCommand?: string;
  reason: string;
  evaluatedAt: number;
}

export interface ModelNodeCoolingPolicy {
  autoEnabled: boolean;
  fanLinkEnabled?: boolean;
  boostTempC: number;
  maxTempC?: number;
  cooldownTempC: number;
  boostLoad1: number;
  boostLoadMinTempC?: number;
  boostSustainSamples?: number;
  cooldownHoldSec?: number;
  dewGuardDeltaC: number;
  manualHoldSec?: number;
  updatedAt?: number;
}

export interface ModelNodeFanChannel {
  id: number;
  rpm: number;
  minRpm: number;
  maxRpm: number;
  targetRpm: number;
  mode: string;
  duty: number;
}

export interface ModelNodeInternalFan {
  available: boolean;
  daemon?: boolean;
  policy?: string;
  source?: string;
  remainingSec?: number;
  autoGuard?: boolean;
  cpuAvgC?: number;
  cpuMaxC?: number;
  batteryTempC?: number;
  fans?: ModelNodeFanChannel[];
  error?: string;
}

export interface ModelNodeMemoryDetail {
  activeGb: number;
  wiredGb: number;
  compressedGb: number;
  cachedGb: number;
  inactiveGb?: number;
}

export interface ModelNodeTopProcess {
  name: string;
  pid: number;
  rssGb: number;
  cpuPct: number;
}

export interface ModelNodeCoolingEvent {
  ts: number;
  source: string;
  fromMode?: string;
  toMode: string;
  label?: string;
  reason?: string;
  cpuPeakC?: number;
  dewDeltaC?: number;
  ok: boolean;
  error?: string;
}

export interface ModelNodeCoolingAuto {
  enabled: boolean;
  state: string;
  reason?: string;
  manualHoldRemainingSec?: number;
  accessibilityRequired?: boolean;
  lastSwitchAt?: number;
  lastSwitchMode?: string;
  lastSwitchReason?: string;
  policy?: ModelNodeCoolingPolicy;
  recentEvents?: ModelNodeCoolingEvent[];
}

export interface ModelNodeCoolingTelemetry {
  source?: string;
  deviceName?: string;
  connected: boolean;
  modeTitle?: string;
  preset?: string;
  presetLabel?: string;
  cpuTempC?: number;
  cpuHottestC?: number;
  gpuTempC?: number;
  gpuHottestC?: number;
  envTempC?: number;
  waterTempC?: number;
  leftPlateC?: number;
  rightPlateC?: number;
  fanPct?: number;
  pumpPct?: number;
  powerPct?: number;
  dewDeltaC?: number;
  sampledAt?: number;
  internalFan?: ModelNodeInternalFan;
  auto?: ModelNodeCoolingAuto;
}

export interface ModelNodeSnapshot {
  nodeId: string;
  hostName: string;
  os?: string;
  arch?: string;
  collectedAt: number;
  receivedAt: number;
  ttlSec?: number;
  stale: boolean;
  memoryTotalGb: number;
  memoryUsedGb: number;
  memoryFreePct: number;
  swapUsedGb: number;
  memoryPressure?: string;
  thermalState?: string;
  cpuLoad1?: number;
  engines: ModelEngineInfo[];
  loadedModels: LoadedModelInfo[];
  activeCallers: ModelCallerInfo[];
  recentCalls: ModelCallEvent[];
  anomalies: ModelAnomaly[];
  gpuBudget?: ModelGPUBudget;
  cooling?: ModelNodeCoolingTelemetry;
  memoryDetail?: ModelNodeMemoryDetail;
  topProcesses?: ModelNodeTopProcess[];
}

export interface ModelFleetSummary {
  totalNodes: number;
  onlineNodes: number;
  totalEngines: number;
  onlineEngines: number;
  degradedEngines: number;
  loadedModels: number;
  totalVramGb: number;
  activeCallers: number;
  anomalyCount: number;
  recentErrors: number;
}

export interface ModelRouteEvent {
  ts: number;
  callerApp: string;
  source: "mcp" | "http" | string;
  lane: string;
  laneName?: string;
  decision: string;
  nodeId?: string;
  engineId?: string;
  model?: string;
  requireLease: boolean;
  reason?: string;
}

export interface ModelConnectedClient {
  callerApp: string;
  label: string;
  sources: string[];
  lanes: string[];
  totalCalls: number;
  directCount: number;
  queuedCount: number;
  cloudCount: number;
  lastSeenAt: number;
  lastLane?: string;
  lastDecision?: string;
  lastNodeId?: string;
  lastModel?: string;
  activeRecently: boolean;
}

export interface ModelComputeGuardrails {
  maxMemoryUsedPct: number;
  maxVramPct: number;
  maxSwapGb: number;
  blockOnCriticalPressure: boolean;
  blockOnSeriousThermal: boolean;
}

export interface ModelRouteLane {
  id: string;
  name: string;
  priority: number;
  apps: string[];
  description?: string;
  targets: ModelRouteTarget[];
}

export interface ModelRoutingPolicy {
  version: number;
  updatedAt: number;
  guardrails: ModelComputeGuardrails;
  lanes: ModelRouteLane[];
}

export interface ModelFleetResponse {
  ok: boolean;
  generatedAt: number;
  summary: ModelFleetSummary;
  nodes: ModelNodeSnapshot[];
  routing?: ModelLaneLiveStatus[];
  policy?: ModelRoutingPolicy;
  connectedClients?: ModelConnectedClient[];
  recentRoutes?: ModelRouteEvent[];
}

export function fetchManagedModels(signal?: AbortSignal): Promise<ModelFleetResponse> {
  return httpGet<ModelFleetResponse>("/api/v2/models", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 10000,
  });
}

export function evaluateModelRoute(lane: string, callerApp = "web-console"): Promise<ModelRouteDecision> {
  return httpPost<ModelRouteDecision>("/api/v2/models/route", { lane, callerApp }, {
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export function saveModelRoutingPolicy(policy: ModelRoutingPolicy): Promise<{ ok: boolean; policy: ModelRoutingPolicy }> {
  return httpPost<{ ok: boolean; policy: ModelRoutingPolicy }>("/api/v2/models/policy", policy as unknown as Record<string, unknown>, {
    credentials: "same-origin",
    timeoutMs: 8000,
  });
}

export interface ModelActionResult {
  ok: boolean;
  action: string;
  nodeId?: string;
  laneId?: string;
  model?: string;
  message: string;
}

export function runModelAction(payload: {
  action:
    | "unload_ollama"
    | "set_cooler_mode"
    | "set_cooler_policy"
    | "set_cooling_synergy"
    | "set_fan_mode"
    | "set_display_sleep"
    | "swap_lane_primary"
    | "reset_policy"
    | "clear_route_history";
  nodeId?: string;
  port?: number;
  model?: string;
  laneId?: string;
  autoEnabled?: boolean;
  fanLinkEnabled?: boolean;
  boostTempC?: number;
  maxTempC?: number;
  cooldownTempC?: number;
  boostLoad1?: number;
  dewGuardDeltaC?: number;
  ttlMin?: number;
  clearHold?: boolean;
}): Promise<ModelActionResult> {
  const slow =
    payload.action === "set_cooler_mode" ||
    payload.action === "set_cooler_policy" ||
    payload.action === "set_cooling_synergy" ||
    payload.action === "set_fan_mode" ||
    payload.action === "set_display_sleep";
  return httpPost<ModelActionResult>("/api/v2/models/action", payload as unknown as Record<string, unknown>, {
    credentials: "same-origin",
    timeoutMs: slow ? 22000 : 10000,
  });
}

// ── Incident Bus (Auto Security Audit + CI + Fleet Super-Agent) ───────────────

export interface IncidentItem {
  id: string;
  fingerprint: string;
  severity: "critical" | "warn" | "info" | string;
  category: string;
  nodeId?: string;
  title: string;
  summary: string;
  cause?: string;
  status: string;
  confirmCount: number;
  liveActive: boolean;
  claimedBy?: string;
  evidenceSummary?: string;
  escalatedAgent?: string;
  escalationMode?: string;
  planSummary?: string;
  verifyNote?: string;
  createdAt: number;
  updatedAt: number;
  lastSeenAt: number;
  resolvedAt?: number;
}

export interface IncidentSummaryStats {
  open: number;
  triaging: number;
  escalated: number;
  verifying: number;
  resolved: number;
  dismissed: number;
  activeTotal: number;
  stormPaused: boolean;
  stormReason?: string;
}

export interface IncidentsResponse {
  ok: boolean;
  healthScore: number;
  snapshot: {
    generatedAt: number;
    summary: IncidentSummaryStats;
    incidents: IncidentItem[];
  };
}

export function fetchIncidents(status?: string, signal?: AbortSignal): Promise<IncidentsResponse> {
  const qs = status ? `?status=${encodeURIComponent(status)}` : "";
  return httpGet<IncidentsResponse>(`/api/v2/incidents${qs}`, {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 10000,
  });
}

// ── Fleet AI Assets (Unified MCP / Skills / Plugins Control Plane) ───────────

export interface AIAssetClientInfo {
  id: string;
  label: string;
  configPath: string;
  exists: boolean;
  mcpCount: number;
  enabledCount: number;
  error?: string;
}

export interface AIAssetMCPEntry {
  name: string;
  client: string;
  clientLabel: string;
  transport: string;
  enabled: boolean;
  command?: string;
  args?: string[];
  url?: string;
  envKeys?: string[];
  headerKeys?: string[];
  hasSecrets: boolean;
  binaryOk: boolean;
  configPath?: string;
}

export interface AIAssetSkillEntry {
  name: string;
  description?: string;
  version?: string;
  sha256?: string;
  canonical: boolean;
  clients: string[];
  brokenLinks?: string[];
  updatedAt?: number;
}

export interface AIAssetPluginEntry {
  name: string;
  skillCount: number;
  hasMcp: boolean;
  path?: string;
}

export interface AIAssetsNodeSnapshot {
  nodeId: string;
  hostName: string;
  os?: string;
  arch?: string;
  homeDir?: string;
  collectedAt: number;
  receivedAt: number;
  ttlSec?: number;
  stale: boolean;
  clients: AIAssetClientInfo[];
  skillRoots: string[];
  mcps: AIAssetMCPEntry[];
  skills: AIAssetSkillEntry[];
  plugins: AIAssetPluginEntry[];
}

export interface AIMCPNodeState {
  installed: boolean;
  enabledCount: number;
  totalCount: number;
  binaryOk: boolean;
  drifted: boolean;
  bindings: AIAssetMCPEntry[];
}

export interface AIMCPCatalogRow {
  name: string;
  transport: string;
  hasSecrets: boolean;
  envKeys?: string[];
  headerKeys?: string[];
  baselineClients: string[];
  sampleCommand?: string;
  sampleUrl?: string;
  nodeCount: number;
  brokenCount: number;
  nodes: Record<string, AIMCPNodeState>;
}

export interface AISkillNodeState {
  status: "synced" | "drifted" | "missing" | "extra" | string;
  sha256?: string;
  canonical: boolean;
  clients: string[];
  brokenLinks?: string[];
}

export interface AISkillCatalogRow {
  name: string;
  description?: string;
  version?: string;
  baselineSha256?: string;
  baselineClients: string[];
  syncedNodes: number;
  driftedNodes: number;
  missingNodes: number;
  nodes: Record<string, AISkillNodeState>;
}

export interface AIPluginCatalogRow {
  name: string;
  skillCount: number;
  hasMcp: boolean;
  nodes: string[];
}

export interface AIAssetsSummary {
  baselineNodeId: string;
  totalNodes: number;
  onlineNodes: number;
  uniqueMcps: number;
  totalMcpBindings: number;
  brokenMcps: number;
  uniqueSkills: number;
  driftedSkills: number;
  missingSkills: number;
  uniquePlugins: number;
}

export interface AIAssetsFleetResponse {
  ok: boolean;
  generatedAt: number;
  summary: AIAssetsSummary;
  nodes: AIAssetsNodeSnapshot[];
  mcpCatalog: AIMCPCatalogRow[];
  skillCatalog: AISkillCatalogRow[];
  pluginCatalog: AIPluginCatalogRow[];
}

export interface AIAssetsActionRequest {
  action: "scan_fleet" | "toggle_mcp" | "toggle_skill" | "sync_skill" | "sync_mcp";
  host?: string;
  targetHost?: string;
  client?: string;
  sourceClient?: string;
  targetClient?: string;
  name?: string;
  enabled?: boolean;
  clients?: string[];
}

export interface AIAssetsActionResponse {
  ok: boolean;
  action: string;
  durationMs?: number;
  result?: Record<string, unknown>;
  stdout?: string;
  snapshot?: AIAssetsFleetResponse;
}

export function fetchAIAssets(signal?: AbortSignal): Promise<AIAssetsFleetResponse> {
  return httpGet<AIAssetsFleetResponse>("/api/v2/ai-assets", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: 10000,
  });
}

export function runAIAssetsAction(req: AIAssetsActionRequest): Promise<AIAssetsActionResponse> {
  return httpPost<AIAssetsActionResponse>("/api/v2/ai-assets/action", { ...req }, {
    credentials: "same-origin",
    timeoutMs: 30000,
  });
}

export interface AIAssetsRecallRequest {
  query: string;
  kind?: "all" | "skill" | "mcp";
  nodeId?: string;
  topK?: number;
  reindex?: boolean;
}

export interface AIAssetsRecallHit {
  rank: number;
  kind: "skill" | "mcp";
  name: string;
  description: string;
  descriptionQuality: "good" | "weak" | "missing";
  score: number;
  semanticScore: number;
  lexicalScore: number;
  rerankDelta: number;
  matchedTerms: string[];
  reason: string;
  recommendedNode: string;
  availableNodes: string[];
  clients: string[];
  healthy: boolean;
  transport?: string;
  sampleCommand?: string;
}

export interface AIAssetsRecallResponse {
  ok: boolean;
  query: string;
  kind: string;
  mode: "hybrid_bge_m3" | "lexical_fallback";
  embedModel?: string;
  embedEndpoint?: string;
  embedError?: string;
  latencyMs: number;
  totalDocs: number;
  indexedVectors: number;
  weakDescSkills?: string[];
  hits: AIAssetsRecallHit[];
}

export function recallAIAssets(req: AIAssetsRecallRequest): Promise<AIAssetsRecallResponse> {
  return httpPost<AIAssetsRecallResponse>("/api/v2/ai-assets/recall", { ...req }, {
    credentials: "same-origin",
    timeoutMs: 25000,
  });
}

export interface MobileShadowrocketGroup {
  name: string;
  type: string;
  intervalSec?: number;
  toleranceMs?: number;
  regex?: string;
  hasNegativeLookahead: boolean;
}

export interface MobileShadowrocketConfigSummary {
  exists: boolean;
  filename: string;
  displayPath: string;
  version: string;
  sizeBytes: number;
  updatedAt: number;
  totalLines: number;
  dnsDirectSystem: boolean;
  dnsDirectFallbackProxy: boolean;
  ipv6Disabled: boolean;
  dnsServer?: string;
  groups: MobileShadowrocketGroup[];
  quicRejectCount: number;
  directCidrCount: number;
  agyRuleCount: number;
  aiRuleCount: number;
  cnDirectDomainCount: number;
  hasGeoipCn: boolean;
  ruleSetUrls: string[];
  directPublicIps: string[];
  cnDirectDomains: string[];
}

export interface MobileShadowrocketWiFiFile {
  name: string;
  path: string;
  size: number;
  date?: string;
  allowDelete: boolean;
}

export interface MobileShadowrocketWiFiStatus {
  host: string;
  url: string;
  reachable: boolean;
  latencyMs?: number;
  files?: MobileShadowrocketWiFiFile[];
  hasTargetConfig: boolean;
  duplicateTargets: number;
  error?: string;
  hint?: string;
}

export interface MobileShadowrocketVerifyItem {
  id: string;
  category: "config" | "ruleset" | "derp" | "agy" | "wifi";
  label: string;
  target?: string;
  status: "pass" | "warn" | "fail";
  httpCode?: number;
  latencyMs?: number;
  detail: string;
}

export interface MobileShadowrocketVerifyReport {
  checkedAt: number;
  passed: number;
  warned: number;
  failed: number;
  allPass: boolean;
  checks: MobileShadowrocketVerifyItem[];
}

export interface MobileShadowrocketResponse {
  ok: boolean;
  phoneName?: string;
  phoneNodeId?: string;
  defaultPhoneHost?: string;
  spokeId?: string;
  durationMs?: number;
  config: MobileShadowrocketConfigSummary;
  wifi: MobileShadowrocketWiFiStatus;
  verification?: MobileShadowrocketVerifyReport;
}

export interface MobileShadowrocketActionRequest {
  op: "push_wifi" | "clean_wifi_dups" | "add_direct_domain" | "remove_direct_domain";
  phoneHost?: string;
  domain?: string;
  pushWifi?: boolean;
}

export interface MobileShadowrocketActionResponse {
  ok: boolean;
  op?: string;
  domain?: string;
  changed?: boolean;
  uploadedFile?: string;
  bytes?: number;
  cleanedOld?: number;
  cleaned?: number;
  wifiPushError?: string;
  wifiPush?: {
    ok: boolean;
    uploadedFile?: string;
    cleanedOld?: number;
    wifi?: MobileShadowrocketWiFiStatus;
  };
  wifi?: MobileShadowrocketWiFiStatus;
  config?: MobileShadowrocketConfigSummary;
  durationMs?: number;
}

export function fetchMobileShadowrocket(
  opts?: { verify?: boolean; phoneHost?: string },
  signal?: AbortSignal,
): Promise<MobileShadowrocketResponse> {
  const params = new URLSearchParams();
  if (opts?.verify) params.set("verify", "1");
  if (opts?.phoneHost?.trim()) params.set("phoneHost", opts.phoneHost.trim());
  const qs = params.toString() ? `?${params.toString()}` : "";
  return httpGet<MobileShadowrocketResponse>(`/api/v2/mobile/shadowrocket${qs}`, {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: opts?.verify ? 30000 : 12000,
  });
}

export function runMobileShadowrocketAction(
  req: MobileShadowrocketActionRequest,
): Promise<MobileShadowrocketActionResponse> {
  return httpPost<MobileShadowrocketActionResponse>("/api/v2/mobile/shadowrocket/action", { ...req }, {
    credentials: "same-origin",
    timeoutMs: 30000,
  });
}

export interface SiliconStatusResponse {
  ok: boolean;
  checkedAt?: number;
  verified?: boolean;
  spokeId?: string;
  durationMs?: number;
  m5?: {
    chip?: string;
    omlxOnline?: boolean;
    videoToolbox?: boolean;
    videoToolboxEncoders?: string[];
    models?: string[];
    hotCacheMax?: string;
    hotCacheWriteThrough?: boolean;
    aneCompile?: boolean;
    anePrefill?: boolean;
    chunkedPrefill?: boolean;
    turboquant?: boolean;
    mtpEnabled?: boolean;
    dflashEnabled?: boolean;
    kvFormat?: string;
    maxConcurrent?: number;
  };
  m4a?: {
    online?: boolean;
    host?: string;
    latencyMs?: number;
    error?: string;
    health?: {
      rss_mb?: number;
      requests_total?: number;
      models?: Array<{ id: string; name: string; backend: string; load_ms: number }>;
      silicon_pool?: {
        hardCeilingMb: number;
        hotMemMb: number;
        hotCacheMb: number;
        osReserveMb: number;
        coldBudgetMb: number;
        coldUsedMb: number;
        totalCommittedMb: number;
        workers: Record<string, { state: string; refs: number; estMemMb: number; idleTtlSec: number }>;
      };
    };
  };
  nucbox?: {
    online?: boolean;
    host?: string;
    latencyMs?: number;
    error?: string;
    health?: {
      node?: string;
      hardware?: {
        driDevice?: string;
        driAvailable?: boolean;
        hardwareEncoders?: string[];
      };
      stats?: {
        jobs_total?: number;
        active_jobs?: number;
        last_selftest?: {
          ok?: boolean;
          preferredCodec?: string;
          bestFps1080p?: number;
          results?: Array<{ codec: string; ok: boolean; wallMs: number; fps1080p: number }>;
        };
      };
    };
  };
  flashQsv?: SiliconStatusResponse["nucbox"];
  ha500Qsv?: SiliconStatusResponse["nucbox"];
  a1706Qsv?: SiliconStatusResponse["nucbox"];
  tidal?: {
    available?: boolean;
    checkedAt?: number;
    vitals?: { ac_power: boolean; idle_sec: number; temp_c: number; load1: number };
    decision?: { admit: boolean; action: string; reason: string; allowed_tasks: string[] };
  };
  fleetTune?: {
    available?: boolean;
    onlineCount?: number;
    compliantCount?: number;
    totalCount?: number;
    nodes?: Array<{
      nodeId: string;
      role: string;
      online: boolean;
      compliant?: boolean;
      issues?: string[];
      governor?: string;
      noTurbo?: number;
      swappiness?: number;
      vfsCachePressure?: number;
      dirtyWritebackCs?: number;
      laptopMode?: number;
      rmemMax?: number;
      dri?: string;
      batteryThreshold?: number;
      hddStates?: string;
    }>;
  };
  mediaIndex?: {
    available?: boolean;
    index?: {
      dbPath?: string;
      assetCount?: number;
      segmentCount?: number;
      totalDurationSec?: number;
      recentAssets?: Array<{ path: string; media_type: string; duration_sec: number; keyframe_count: number; source_node: string }>;
    };
  };
  verification?: {
    available?: boolean;
    verdict?: string;
    timestamp?: string;
    totalMs?: number;
    passed?: number;
    witnesses?: number;
    failed?: number;
    z3Checks?: number;
    quintChecks?: number;
    tlcChecks?: number;
    hypothesisCount?: number;
    results?: Array<{ kind: string; target: string; status: string; ms: number }>;
  };
}

export interface MultimodalMediaHit {
  path: string;
  mediaType: string;
  sourceNode: string;
  durationSec: number;
  startSec: number;
  endSec: number;
  modality: string;
  text: string;
  score: number;
}

export interface MultimodalMediaSearchResponse {
  ok: boolean;
  query: string;
  count: number;
  durationMs?: number;
  hits: MultimodalMediaHit[];
}

export function fetchSiliconStatus(verify = false, signal?: AbortSignal): Promise<SiliconStatusResponse> {
  return httpGet<SiliconStatusResponse>(verify ? "/api/v2/silicon?verify=1" : "/api/v2/silicon", {
    signal,
    cache: "no-store",
    credentials: "same-origin",
    timeoutMs: verify ? 35000 : 12000,
  });
}

export function searchMultimodalMedia(query: string, limit = 12): Promise<MultimodalMediaSearchResponse> {
  return httpPost<MultimodalMediaSearchResponse>(
    "/api/v2/silicon/media/search",
    { query, limit },
    { credentials: "same-origin", timeoutMs: 15000 },
  );
}
