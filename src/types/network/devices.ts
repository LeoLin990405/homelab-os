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
  lanPorts?: Record<string, string>;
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
