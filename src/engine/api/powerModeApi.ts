import { httpGet, httpPost } from "../../lib/http";

export type GlobalPowerMode = "full" | "low-power";

export interface PowerModeStep {
  step: string;
  target: string;
  status: "ok" | "skipped" | "error" | string;
  detail?: string;
  durationMs?: number;
}

export interface PowerModeElasticNode {
  id: string;
  name: string;
  group?: string;
  os?: string;
  sleepMethod: string;
  wolMac?: string;
  online: boolean;
  standby: boolean;
}

export interface PowerModeNASDisk {
  name: string;
  model?: string;
  powerState?: string;
}

export interface PowerModeNASSummary {
  host: string;
  name: string;
  online: boolean;
  allFlash: boolean;
  activeDisks: number;
  standbyDisks: number;
  totalDisks: number;
  lowPowerDockers?: string[];
  disks?: PowerModeNASDisk[];
}

export interface PowerModeResponse {
  ok: boolean;
  mode: GlobalPowerMode;
  switchedAt?: number;
  switchedBy?: string;
  currentWatts?: number;
  baselineWatts?: number;
  deltaWatts?: number;
  essentialCount: number;
  elasticOnline: number;
  elasticTotal: number;
  hddActive: number;
  hddStandby: number;
  hddTotal: number;
  elasticNodes: PowerModeElasticNode[];
  nasStorage: PowerModeNASSummary[];
  lastRun?: PowerModeStep[];
}

export function fetchPowerMode(refresh = false): Promise<PowerModeResponse> {
  return httpGet<PowerModeResponse>(refresh ? "/api/v2/power-mode?refresh=1" : "/api/v2/power-mode");
}

export function applyPowerMode(mode: GlobalPowerMode, confirm: boolean): Promise<PowerModeResponse> {
  return httpPost<PowerModeResponse>("/api/v2/power-mode/apply", { mode, confirm });
}

export interface ElasticPolicy {
  enabled: boolean;
  autoWake: boolean;
  autoSleep: boolean;
  autoMacEco: boolean;
  idleGraceSec: number;
  minAwakeSec: number;
  wakeCooldownSec: number;
  idleLoadMax: number;
  thermalAbortC: number;
  nvmeAbortC: number;
  maxConcurrentWake: number;
  pinnedNodes?: string[];
}

export interface ElasticNodeDecision {
  id: string;
  name?: string;
  action: string;
  reason: string;
  idleCountdownSec: number;
  protected: boolean;
  online: boolean;
  activeLeases: number;
}

export interface ElasticGovernorEvent {
  timestamp: number;
  nodeId: string;
  action: string;
  status: string;
  detail?: string;
}

export interface ElasticGovernorResponse {
  ok: boolean;
  policy: ElasticPolicy;
  lastTickAt?: number;
  plan: {
    wakeNodes: string[];
    sleepNodes: string[];
    clockTargets: Record<string, string>;
    decisions: ElasticNodeDecision[];
  };
  events: ElasticGovernorEvent[];
}

export function fetchElasticGovernor(): Promise<ElasticGovernorResponse> {
  return httpGet<ElasticGovernorResponse>("/api/v2/elastic-governor");
}

export function updateElasticGovernorPolicy(policy: ElasticPolicy): Promise<ElasticGovernorResponse> {
  return httpPost<ElasticGovernorResponse>("/api/v2/elastic-governor/config", { ...policy });
}
