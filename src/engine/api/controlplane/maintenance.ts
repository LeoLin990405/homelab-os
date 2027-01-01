import { httpGet, httpPost } from "../../../lib/http.ts";
import type { ManagedJob } from "./compute.ts";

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
