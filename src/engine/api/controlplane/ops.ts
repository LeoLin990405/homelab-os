import { httpGet, httpPost } from "../../../lib/http.ts";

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
