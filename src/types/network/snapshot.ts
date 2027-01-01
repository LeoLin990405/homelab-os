import type {
  ApRadioNode,
  ClientDevice,
  EthernetPort,
  FanTelemetry,
  HardwareIOTelemetry,
  MihomoMode,
  SimScenario,
} from "./devices.ts";
import type {
  ActiveAppsSummary,
  AppTrafficItem,
  BlockedAdEvent,
  DockerContainer,
  DomainStat,
  IspHealthSlot,
  LiveFlow,
  ProxyGroup,
  RateSample,
  RawSyncRun,
  RegionPool,
  RuleProvider,
  StorageDrive,
  SystemEvent,
  SystemPlugin,
  UsNode,
  ZoneFirewallRule,
} from "./routing.ts";
import type {
  FleetNode,
  SnapshotFreshness,
  SpokeHostDetail,
  SpokeK3sSnapshot,
  SpokeNASSnapshot,
  SpokeOpsHost,
  SpokeStorageTier,
  SpokeThermalHost,
} from "./fleet.ts";
import type { SpokeKnowledgeSnapshot } from "./knowledge.ts";

export interface SpokeSnapshot {
  source: string;
  updatedAt: number;
  staleAfterSec: number;
  ageSec?: number;
  stale: boolean;
  nas?: SpokeNASSnapshot[];
  k3s?: SpokeK3sSnapshot;
  thermal?: SpokeThermalHost[];
  ops?: SpokeOpsHost[];
  hosts?: SpokeHostDetail[];
  knowledge?: SpokeKnowledgeSnapshot;
  storageTiers?: SpokeStorageTier[];
}

export interface NetworkSnapshot {
  spoke?: SpokeSnapshot;
  freshness: SnapshotFreshness;
  flowsFreshness?: "live" | "stale";
  activeApps?: ActiveAppsSummary;
  sampledAt: number;
  wanRates: RateSample[];
  traffic24h?: { total: number; proxy: number };
  wanUptime: number | null;
  wanOnline: boolean;
  tick: number;
  scenario: SimScenario;
  router: {
    model: string;
    cpuModel: string;
    osVersion: string;
    kernelVersion: string;
    gatewayIp?: string;
    uptimeSec?: number;
    cpuLoadPct?: number;
    cpuCores?: [number, number, number, number];
    load1?: number;
    conntrackCount?: number;
    memUsedGb?: number;
    memTotalGb?: number;
    tempC?: number;
    fanRpm?: number;
    fan?: FanTelemetry;
    hardwareIo?: HardwareIOTelemetry;
    cpuPowerW?: number;
    powerWatts?: number;
    wanActive: "WAN1" | "WAN2";
    wanIp?: string;
    wanProto?: string;
    wanAddress?: {
      ipv6Prefix?: string;
      since: number;
      redials: number;
      ipv4Changes: number;
      prefixChanges: number;
    };
    wan1DownMbps?: number;
    wan1UpMbps?: number;
    wan1LatencyMs?: number;
    /** Router to the carrier gateway, absent when it does not answer */
    carrierHopMs?: number;
    wan2LatencyMs?: number;
    ispName: string;
    ispDisplay?: string;
    ispAsn?: string;
    ispCarrierId?: "telecom" | "unicom" | "mobile" | "other";
    ispPeakMbps: number;
    publicState: string;
  };
  apNodes: ApRadioNode[];
  fleetNodes?: FleetNode[];
  mihomo: {
    rates: RateSample[];
    proxyRates: RateSample[];
    proxyRatePending?: boolean;
    path: string[];
    memorySource?: string;
    online: boolean;
    version: string;
    mode: MihomoMode;
    tunStack: string;
    memoryMb?: number;
    activeConnections?: number;
    proxyTrafficGb?: number;
    directTrafficGb?: number;
    proxyRateMbps?: number;
    directRateMbps?: number;
  };
  sqm: {
    enabled: boolean;
    qdisc: "CAKE (piece_of_cake.qos)";
    downLimitMbps: number;
    upLimitMbps: number;
    /** Only set from a real bufferbloat test. */
    bufferbloatGrade?: "A+" | "B" | "C";
    loadedLatencyDeltaMs: number;
    hwOffloadDisabled: boolean;
  };
  dns: {
    mode: "Fake-IP (198.18.0.1/16) + DoH/DoT";
    upstreamCn: string;
    upstreamGlobal: string;
    cacheHitPct: number;
    avgResolveMs: number;
    localRecordCount: number;
  };
  throughputHistory: Array<{
    time: string;
    downMbps: number;
    upMbps: number;
    latencyMs?: number;
    proxyMbps?: number;
    directMbps?: number;
  }>;
  ispTimeline: IspHealthSlot[];
  ports: EthernetPort[];
  clients: ClientDevice[];
  usNodes: UsNode[];
  regionPools: RegionPool[];
  proxyGroups: ProxyGroup[];
  domainStats: DomainStat[];
  ruleProviders: RuleProvider[];
  appTraffic: AppTrafficItem[];
  flows: LiveFlow[];
  firewallRules: ZoneFirewallRule[];
  systemEvents: SystemEvent[];
  adBlock: {
    blockedToday: number;
    totalQueriesToday: number;
    recentEvents: BlockedAdEvent[];
  };
  tailscale: {
    online: boolean;
    version: string;
    subnet: string;
    peersOnline?: number;
    directPeers?: number;
    relayPeers?: number;
    rxMbps?: number;
    txMbps?: number;
  };
  storage: StorageDrive[];
  docker: DockerContainer[];
  plugins: SystemPlugin[];
  historyDb: {
    retentionDays: 7 | 30 | 90 | 365;
    sizeMb: number;
    dnsLogCount: number;
    flowRecordCount: number;
    lastVacuum: string;
  };
  immich: {
    totalPhotos: number;
    rawFiles: number;
    videoFiles: number;
    usedGb: number;
    lastSyncTime: string;
    syncProgressPct: number | null;
    history: RawSyncRun[];
  };
}
