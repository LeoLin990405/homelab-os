export type SimScenario =
  | "normal"
  | "burst_1370m"
  | "us5_failover"
  | "dual_wan_failover";

export type MihomoMode = "rule" | "global" | "direct";

export type VendorId =
  | "apple"
  | "xiaomi"
  | "huawei"
  | "microsoft"
  | "sony"
  | "nintendo"
  | "intel"
  | "midea"
  | "toshiba"
  | "tuya"
  | "xgimi"
  | "realtek"
  | "unknown";

export type DeviceKind =
  | "mac-mini"
  | "macbook"
  | "ipad"
  | "watch"
  | "iphone"
  | "apple-tv"
  | "homepod"
  | "router-ap"
  | "mesh-ap"
  | "pc-tower"
  | "laptop"
  | "ethernet-adapter"
  | "tv"
  | "phone"
  | "phone-xiaomi"
  | "phone-huawei"
  | "phone-samsung"
  | "phone-oppo"
  | "phone-vivo"
  | "phone-pixel"
  | "camera"
  | "projector"
  | "speaker"
  | "speaker-screen"
  | "ceiling-light"
  | "ceiling-fan"
  | "vacuum"
  | "ac"
  | "curtain"
  | "kettle"
  | "water-purifier"
  | "range-hood"
  | "clothes-airer"
  | "towel-warmer"
  | "smart-plug"
  | "washer"
  | "dryer"
  | "refrigerator"
  | "pedestal-fan"
  | "air-purifier"
  | "blender"
  | "wall-switch"
  | "wireless-switch"
  | "light-strip"
  | "downlight"
  | "door-lock"
  | "smart-toilet"
  | "smart-scale"
  | "window-sensor"
  | "water-leak"
  | "temp-sensor"
  | "presence-sensor"
  | "appliance"
  | "smart-hub"
  | "console"
  | "iot";

export type ConnectionType = "wired-2.5g" | "wired-1g" | "wifi-7" | "wifi-6" | "tailscale" | "iot";

export type AccessBand = "wired" | "5g" | "2.4g" | "iot" | "vpn";

export type ProxyPolicy = "rule" | "direct" | "hk" | "jp" | "sg" | "tw" | "us-clean";

export type SecurityZoneId = "internal" | "iot" | "vpn" | "external" | "gateway";

export interface ClientDevice {
  id: string;
  name: string;
  alias?: string;
  hostname: string;
  model: string;
  machineId?: string;
  machineName?: string;
  mac: string;
  ip: string;
  fixedIp: boolean;
  localDns: string;
  zone: "internal" | "iot" | "vpn";
  band?: AccessBand;
  ssid?: string;
  experiencePct?: number;
  dnsLatencyMs?: number;
  kind: DeviceKind;
  connection?: ConnectionType;
  uplinkLabel?: string;
  uplinkNodeId?: string;
  signalDbm?: number;
  linkSpeedMbps?: number;
  online: boolean;
  uptimeSec?: number;
  rxMbps?: number;
  txMbps?: number;
  totalRxGb?: number;
  totalTxGb?: number;
  historyRx: number[];
  historyTx?: number[];
  policy: ProxyPolicy;
  internetPaused?: boolean;
  scheduleEnabled?: boolean;
  scheduleWindow?: string;
  topApps: Array<{ appId: string; mb: number }>;
  blockedAdsToday: number;
}

export interface ApRadioNode {
  id: string;
  name: string;
  model: string;
  location: string;
  ip: string;
  mac: string;
  backhaul: string;
  /** Measured backhaul link rate. Absent when the gateway did not report it. */
  backhaulSpeedMbps?: number;
  backhaulSignalDbm?: number;
  channel5g: string;
  channel24g: string;
  clients5g: number;
  clients24g: number;
  clientsIot: number;
  clientsWired: number;
  online: boolean;
}

export type MeshNode = ApRadioNode;

export interface FanTelemetry {
  available: boolean;
  chip: string;
  hwmonName: string;
  rpm: number;
  mode: "auto" | "manual" | "full";
  pwm: number;
  dutyPct: number;
  cpuPeciC: number;
  boardTempC: number;
  vrmTempC: number;
  autoStartC: number;
  autoStopC: number;
  autoRampC: number;
  autoFullC: number;
  autoStartPct: number;
  thermalGuard?: boolean;
}

export type FanCommand = Pick<FanTelemetry, "mode"> &
  Partial<Pick<FanTelemetry, "dutyPct" | "autoStartC" | "autoRampC" | "autoFullC" | "autoStartPct">>;

export interface HardwareUSBDevice {
  bus: number;
  devPath: string;
  portLabel?: string;
  name: string;
  vendorId: string;
  productId: string;
  speedMbps?: number;
  maxPowerMa?: number;
  deviceClass: "storage" | "network" | "modem" | "serial" | "hid" | "other";
  blockDevice?: string;
  readMBs?: number;
  writeMBs?: number;
}

interface USBSlot {
  portLabel: string;
  state: "connected" | "empty" | "unknown";
}
export interface HardwareIOTelemetry {
  usb2Slots: [USBSlot, USBSlot];
  usb3Slots: [USBSlot, USBSlot];
  usbDevices: HardwareUSBDevice[];
  hdmi: "connected" | "disconnected" | "unknown";
  dp: "connected" | "disconnected" | "unknown";
  console: string;
  consoleActive?: boolean;
  diskActiveMBs?: number;
  lanPorts?: Record<string,string>;
}

export interface EthernetPort {
  ratesValid?: boolean;
  id: string;
  role: "WAN1" | "WAN2" | "LAN" | "MGMT";
  label: string;
  connectedTo?: string;
  zone: SecurityZoneId;
  vlanLabel: string;
  status: "up-2.5g" | "up-1g" | "down" | "standby";
  speedMbps: number;
  duplex: "Full" | "Half" | "--";
  rxMbps?: number;
  txMbps?: number;
  crcErrors: number;
  linkFlaps: number;
  cableNote?: string;
}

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

export interface RateSample { at: number; up: number; down: number }

/** Applications with live connections, grouped by the gateway from its 2 s connection poll. */
export interface ActiveAppsSummary {
  ts: number;
  apps: Array<{ id: string; label: string; color: string; conns: number; bytes?: number }>;
}

export interface FleetVolume {
  mount: string;
  usedGb: number;
  totalGb: number;
  usedPct: number;
}

export interface FleetServiceStatus {
  name: string;
  state: string;
  kind?: string;
  source?: string;
}

export interface FleetInterface {
  label: string;
  ip?: string;
  mac?: string;
  kind: "wired" | "wifi" | "tailscale" | "oob" | string;
  band?: string;
  speedMbps?: number;
  signalDbm?: number;
  uplink?: string;
  online: boolean;
  primary?: boolean;
  rxMbps?: number;
  txMbps?: number;
}

export interface FleetNode {
  id: string;
  name: string;
  role?: string;
  group?: string;
  os?: string;
  tags?: string[];
  host: string;
  mac?: string;
  wolMac?: string;
  interfaces?: FleetInterface[];
  powerMode?: string;
  sleepMethod?: string;
  crossdeskId?: string;
  provider?: string;
  renewalDate?: string;
  billingCycle?: string;
  webUrl?: string;
  online: boolean;
  latencyMs?: number;
  load1?: number;
  memUsedGb?: number;
  memTotalGb?: number;
  diskUsedGb?: number;
  diskTotalGb?: number;
  volumes?: FleetVolume[];
  services?: FleetServiceStatus[];
  tempC?: number;
  maxTempC?: number;
  failedUnits?: number;
  uptimeSec?: number;
  checkedAt?: number;
}

export type SnapshotFreshness = "connecting" | "live" | "paused" | "stale";

export interface SpokeNASMD {
  name: string;
  level?: string;
  state?: string;
  raidDisks?: number;
  syncAction?: string;
}

export interface SpokeNASArray {
  name: string;
  comment?: string;
  level?: string;
  mountpoint?: string;
  usedGb: number;
  totalGb: number;
  usedPct: number;
  md?: SpokeNASMD[];
}

export interface SpokeNASDisk {
  name: string;
  model?: string;
  group?: string;
  firmware?: string;
  sizeGb?: number;
  tempC?: number;
  health?: string;
  powerState?: string;
  powerOnHours?: number;
  powerCycles?: number;
  readMBs?: number;
  writeMBs?: number;
}

export interface SpokeServiceProbe {
  name: string;
  target?: string;
  kind?: string;
  online: boolean;
  status?: string;
  latencyMs?: number;
}

export interface SpokeNASContainer {
  id: string;
  name: string;
  image?: string;
  state: string;
  status?: string;
  project?: string;
  ports?: string[];
}

export interface SpokeNASSnapshot {
  profile: string;
  name?: string;
  kind?: "fnos" | "ssh" | string;
  online: boolean;
  error?: string;
  cpuModel?: string;
  cpuBusyPct?: number;
  load1?: number;
  tempC?: number;
  memUsedGb?: number;
  memTotalGb?: number;
  swapUsedGb?: number;
  swapTotalGb?: number;
  arrays?: SpokeNASArray[];
  disks?: SpokeNASDisk[];
  dockerAvailable: boolean;
  dockerRunning?: number;
  dockerTotal?: number;
  containers?: SpokeNASContainer[];
  services?: SpokeServiceProbe[];
  appsTotal?: number;
  appsUpgradeable?: number;
}

export interface SpokeK3sNode {
  name: string;
  ready: boolean;
  roles?: string[];
  ip?: string;
  version?: string;
  os?: string;
}

export interface SpokeK3sNamespace {
  name: string;
  total: number;
  running: number;
  succeeded: number;
  unhealthy: number;
}

export interface SpokeK3sPod {
  namespace: string;
  name: string;
  phase: string;
  reason?: string;
  restarts?: number;
  node?: string;
}

export interface SpokeDevURL {
  name: string;
  url: string;
}

export interface SpokeLonghornVolume {
  name: string;
  pvc?: string;
  namespace?: string;
  state: string;
  robustness: string;
  node?: string;
  sizeGb?: number;
  actualGb?: number;
}

export interface SpokeVeleroBSL {
  name: string;
  phase: string;
  bucket?: string;
  message?: string;
}

export interface SpokeVeleroBackup {
  name: string;
  phase: string;
  errors?: number;
  warnings?: number;
  startedAt?: string;
}

export interface SpokeVeleroStatus {
  healthyBsls: number;
  totalBsls: number;
  bsls?: SpokeVeleroBSL[];
  recentBackups?: SpokeVeleroBackup[];
}

export interface SpokeK3sWorkload {
  kind: string;
  namespace: string;
  name: string;
  ready: number;
  desired: number;
  protected?: boolean;
}

export interface SpokeK3sSnapshot {
  online: boolean;
  error?: string;
  nodeCount: number;
  readyNodes: number;
  totalPods: number;
  runningPods: number;
  unhealthyCount: number;
  nodes?: SpokeK3sNode[];
  namespaces?: SpokeK3sNamespace[];
  unhealthyPods?: SpokeK3sPod[];
  devUrls?: SpokeDevURL[];
  longhorn?: SpokeLonghornVolume[];
  velero?: SpokeVeleroStatus;
  workloads?: SpokeK3sWorkload[];
}

export interface SpokeThermalHost {
  host: string;
  driver?: string;
  quality?: string;
  cpuMaxC?: number;
  cpuAvgC?: number;
  gpuMaxC?: number;
  boardMaxC?: number;
  batteryMaxC?: number;
  airflowC?: number;
  storageMaxC?: number;
  fanRpm?: number;
  fan2Rpm?: number;
  batteryPct?: number;
  policy?: string;
  hardGuard?: string;
  guardReasons?: string[];
}

export interface SpokeOpsHost {
  host: string;
  sshOk: boolean;
  crossdeskOk: boolean;
  egoOk?: boolean;
  locked?: boolean;
  detail?: string;
}

export interface SpokeMemfwStatus {
  available: boolean;
  state?: string;
  memories: number;
  memoryDocs?: number;
  changeEvents?: number;
  pendingCandidates: number;
  conflictsOpen: number;
  sessions?: number;
  turns?: number;
  episodesDone?: number;
  episodesPending?: number;
  summaries24h?: number;
  vaultDiskMb?: number;
  conversationsMb?: number;
  lastRunStatus?: string;
  authoritativeRows?: number;
  error?: string;
}

export interface SpokeQMDStatus {
  available: boolean;
  generation?: string;
  builtAt?: string;
  builtOn?: string;
  activeDocs: number;
  vectorDocs: number;
  missingVectors: number;
  coveragePct: number;
  indexSizeMb?: number;
  collections?: number;
  error?: string;
}

export interface SpokeQdrantStatus {
  online: boolean;
  status?: string;
  collection?: string;
  points: number;
  collections?: number;
  error?: string;
}

export interface SpokeLanceDBStatus {
  online: boolean;
  version?: string;
  embedModel?: string;
  ollamaOk: boolean;
  diskMb?: number;
  sources: number;
  chunks: number;
  links: number;
  error?: string;
}

export interface SpokeVectorEmbedderStatus {
  id?: string;
  label?: string;
  role?: string;
  weight?: number;
  model?: string;
  online: boolean;
  latencyMs?: number;
  tunnelUnit?: string;
  tunnelActive?: boolean;
  chunksLastRun?: number;
  error?: string;
}

export interface SpokeVectorSourceProgress {
  id: string;
  domain?: string;
  total: number;
  indexed: number;
  pending: number;
  upsertedLastRun?: number;
  chunksLastRun?: number;
  error?: string;
}

export interface SpokeMemfwAdapterStatus {
  ok: boolean;
  admitted: number;
  synced: number;
  finishedAt?: string;
  durationMs?: number;
  timerActive: boolean;
}

export interface SpokeVectorWorkflowStatus {
  nodeId?: string;
  status?: string;
  ok: boolean;
  running: boolean;
  trigger?: string;
  scope?: string;
  startedAt?: string;
  finishedAt?: string;
  durationMs?: number;
  timerActive: boolean;
  nextRun?: string;
  embedder?: SpokeVectorEmbedderStatus;
  embedders?: SpokeVectorEmbedderStatus[];
  sources?: SpokeVectorSourceProgress[];
  memfwAdapter?: SpokeMemfwAdapterStatus;
  errors?: string[];
}

export interface SpokeKnowledgeSnapshot {
  updatedAt?: number;
  memfw?: SpokeMemfwStatus;
  qmd?: SpokeQMDStatus;
  qdrant?: SpokeQdrantStatus;
  lancedb?: SpokeLanceDBStatus;
  vectorWorkflow?: SpokeVectorWorkflowStatus;
}

export interface SpokeHostService {
  name: string;
  label?: string;
  state: string;
  kind?: string;
  pid?: number;
  exitCode?: number;
  port?: number;
}

export interface SpokeHostPort {
  port: number;
  process: string;
  addr?: string;
  pid?: number;
}

export interface SpokeHostProc {
  pid: number;
  name: string;
  cpuPct: number;
  memPct: number;
}

export interface SpokeHostDetail {
  hostId: string;
  hostname?: string;
  os?: string;
  arch?: string;
  cpuModel?: string;
  cores?: number;
  load1?: number;
  load5?: number;
  load15?: number;
  memUsedGb?: number;
  memTotalGb?: number;
  memWiredGb?: number;
  memCompressedGb?: number;
  diskUsedGb?: number;
  diskTotalGb?: number;
  diskPct?: number;
  batteryPct?: number;
  charging?: boolean;
  uptimeSec?: number;
  localIp?: string;
  tailscaleIp?: string;
  updatedAt?: number;
  services?: SpokeHostService[];
  ports?: SpokeHostPort[];
  topProcs?: SpokeHostProc[];
  disks?: Array<{
    name: string;
    model?: string;
    kind?: string;
    sizeGb?: number;
    usedGb?: number;
    tempC?: number;
    readMBs?: number;
    writeMBs?: number;
    powerState?: string;
  }>;
}

export interface SpokeStorageTier {
  id: string;
  name?: string;
  tier: number;
  roles?: string[];
  basePath?: string;
  waterlinePct: number;
  minFreeGb: number;
  writable: boolean;
  online: boolean;
  totalGb?: number;
  usedGb?: number;
  availGb?: number;
  usedPct?: number;
  state?: "active_intake" | "accepting" | "overflow" | "readonly" | "offline" | string;
}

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
