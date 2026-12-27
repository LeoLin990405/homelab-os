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
