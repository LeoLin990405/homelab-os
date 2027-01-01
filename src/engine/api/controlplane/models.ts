import { httpGet, httpPost } from "../../../lib/http.ts";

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
