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
