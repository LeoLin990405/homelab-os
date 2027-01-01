import { httpGet, httpPost } from "../../../lib/http.ts";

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
