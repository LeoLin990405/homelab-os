import { tr } from "../../i18n/index.ts";
import type { TopTabItem, V5Module } from "../../components/v5/UniFiShell";
import type { ConsoleDestination } from "../../components/v5/MobileConsoleV6";
import type { SpeedMode } from "../../components/v5/SpeedV5";
import type { AppRoute } from "../../hooks/useRouter";

export const MODULE_TABS: Record<V5Module, TopTabItem[]> = {
  overview: [
    { id: "command", label: tr("总控概览") },
    { id: "dashboard", label: tr("网关视图") },
  ],
  local: [{ id: "main", label: tr("本机状态") }],
  egress: [{ id: "main", label: tr("出口与 VPS") }],
  portal: [{ id: "main", label: tr("系统工作台") }],
  machines: [{ id: "main", label: tr("机器矩阵") }],
  topology: [
    { id: "flow", label: tr("拓扑图") },
    { id: "floorplan", label: tr("户型图") },
  ],
  clients: [
    { id: "list", label: tr("网络终端") },
    { id: "bluetooth", label: tr("蓝牙终端") },
  ],
  hardware: [
    { id: "ports", label: tr("端口与硬件") },
    { id: "radio", label: tr("射频与信道") },
  ],
  timeline: [{ id: "main", label: tr("时光机") }],
  proxy: [
    { id: "overview", label: tr("全球流向") },
    { id: "policy", label: tr("分流策略") },
    { id: "flows", label: tr("实时连接") },
    { id: "mobile", label: tr("手机分流") },
  ],
  policy: [
    { id: "zones", label: tr("安全域矩阵") },
    { id: "unified", label: tr("策略总表") },
    { id: "device", label: tr("设备限速") },
  ],
  console: [{ id: "main", label: tr("控制台") }],
  speed: [{ id: "main", label: tr("即时测速") }],
  docker: [{ id: "main", label: tr("K3s 与容器") }],
  drive: [{ id: "usage", label: tr("NAS 与存储") }],
  memory: [
    { id: "candidates", label: tr("候选审阅") },
    { id: "vault", label: tr("权威记忆库") },
    { id: "pipeline", label: tr("知识与向量流水线") },
  ],
  ai: [
    { id: "main", label: tr("指令与审计") },
    { id: "models", label: tr("模型与算力") },
    { id: "assets", label: tr("MCP 与 Skills") },
    { id: "access", label: tr("MCP 与授权密钥") },
  ],
  settings: [{ id: "main", label: tr("网关设置") }],
};

export const NETWORK_MODULES: readonly V5Module[] = [
  "topology",
  "clients",
  "proxy",
  "egress",
  "policy",
  "hardware",
  "speed",
  "timeline",
];

export const SPEED_MODE_OPTIONS: Array<{ id: SpeedMode; label: string }> = [
  { id: "wan", label: tr("外网") },
  { id: "lan", label: tr("内网") },
  { id: "proxy", label: tr("代理") },
];

export function resolveDomainTopTabs(route: AppRoute): { tabs: TopTabItem[]; activeTab: string } {
  const mod = route.module;
  if (mod === "docker" || (mod === "machines" && route.tab === "updates")) {
    return {
      tabs: [
        { id: "dom:docker-compute", label: tr("模型与算力调度") },
        { id: "dom:docker-k3s", label: tr("K3s 与容器") },
        { id: "dom:updates", label: tr("系统更新") },
      ],
      activeTab:
        mod === "machines" && route.tab === "updates"
          ? "dom:updates"
          : route.tab === "k3s" || route.tab === "containers"
            ? "dom:docker-k3s"
            : "dom:docker-compute",
    };
  }
  if (mod === "local") {
    return {
      tabs: [
        { id: "dom:local-overview", label: tr("总览与双冷温控") },
        { id: "dom:local-models", label: tr("本地模型与内存") },
        { id: "dom:local-system", label: tr("系统与服务") },
      ],
      activeTab:
        route.tab === "models"
          ? "dom:local-models"
          : route.tab === "system"
            ? "dom:local-system"
            : "dom:local-overview",
    };
  }
  if (mod === "machines" || mod === "portal") {
    return {
      tabs: [
        { id: "dom:machines", label: tr("全网机器") },
        { id: "dom:portal", label: tr("系统工作台") },
        { id: "dom:desktop", label: tr("远程桌面") },
        { id: "dom:energy", label: tr("功耗与用电") },
      ],
      activeTab:
        mod === "portal"
          ? "dom:portal"
          : route.tab === "desktop"
            ? "dom:desktop"
            : route.tab === "energy"
              ? "dom:energy"
              : "dom:machines",
    };
  }
  if (mod === "memory") {
    return {
      tabs: [
        { id: "dom:memory-candidates", label: tr("候选审阅") },
        { id: "dom:memory-vault", label: tr("权威记忆库") },
        { id: "dom:memory-pipeline", label: tr("知识与向量流水线") },
      ],
      activeTab:
        route.tab === "vault"
          ? "dom:memory-vault"
          : route.tab === "pipeline"
            ? "dom:memory-pipeline"
            : "dom:memory-candidates",
    };
  }
  if (mod === "drive") {
    const driveActive =
      route.tab === "files"
        ? "dom:drive-files"
        : route.tab === "wake"
          ? "dom:drive-wake"
          : route.tab === "smart"
            ? "dom:drive-smart"
            : route.tab === "samba"
              ? "dom:drive-samba"
              : "dom:drive-nas";
    return {
      tabs: [
        { id: "dom:drive-nas", label: tr("NAS 与分级") },
        { id: "dom:drive-files", label: tr("在线文件管理") },
        { id: "dom:drive-wake", label: tr("休眠与唤醒") },
        { id: "dom:drive-smart", label: tr("SMART 健康") },
        { id: "dom:drive-samba", label: tr("SMBv3 共享") },
      ],
      activeTab: driveActive,
    };
  }
  if (NETWORK_MODULES.includes(mod)) {
    const netActive =
      mod === "egress" || mod === "speed"
        ? "dom:net-egress"
        : mod === "policy" || mod === "hardware" || mod === "timeline"
          ? "dom:net-policy"
          : `dom:net-${mod}`;
    return {
      tabs: [
        { id: "dom:net-topology", label: tr("拓扑与户型") },
        { id: "dom:net-clients", label: tr("网络终端") },
        { id: "dom:net-proxy", label: tr("代理与分流") },
        { id: "dom:net-egress", label: tr("出口与测速") },
        { id: "dom:net-policy", label: tr("策略与硬件") },
      ],
      activeTab: netActive,
    };
  }
  const tabs = MODULE_TABS[mod];
  return { tabs, activeTab: tabs.length === 1 ? tabs[0].id : route.tab };
}

export function resolveNetGroupStrip(activeModule: V5Module): Array<{ mod: V5Module; label: string }> {
  if (activeModule === "egress" || activeModule === "speed") {
    return [
      { mod: "egress", label: tr("出口情报室") },
      { mod: "speed", label: tr("即时测速") },
    ];
  }
  if (activeModule === "policy" || activeModule === "hardware" || activeModule === "timeline") {
    return [
      { mod: "policy", label: tr("安全策略") },
      { mod: "hardware", label: tr("网关硬件") },
      { mod: "timeline", label: tr("时光机") },
    ];
  }
  return [];
}

export interface DomainTabHandlers {
  navigate: (next: Partial<AppRoute>) => void;
  openMachine: (id: string | null) => void;
  openPortal: (appId?: string | null) => void;
  selectModule: (mod: V5Module, tab?: string) => void;
  selectTab: (tab: string) => void;
}

const DOMAIN_TAB_ROUTES: Record<string, Partial<AppRoute>> = {
  "dom:local": { module: "local", tab: "overview", clientId: null, machineId: null },
  "dom:local-overview": { module: "local", tab: "overview", clientId: null, machineId: null },
  "dom:local-models": { module: "local", tab: "models", clientId: null, machineId: null },
  "dom:local-system": { module: "local", tab: "system", clientId: null, machineId: null },
  "dom:desktop": { module: "machines", tab: "desktop", clientId: null, machineId: null },
  "dom:updates": { module: "machines", tab: "updates", clientId: null, machineId: null },
  "dom:energy": { module: "machines", tab: "energy", clientId: null, machineId: null },
  "dom:drive-nas": { module: "drive", tab: "usage", clientId: null },
  "dom:drive-files": { module: "drive", tab: "files", clientId: null },
  "dom:drive-wake": { module: "drive", tab: "wake", clientId: null },
  "dom:drive-smart": { module: "drive", tab: "smart", clientId: null },
  "dom:drive-samba": { module: "drive", tab: "samba", clientId: null },
  "dom:memory-candidates": { module: "memory", tab: "candidates", clientId: null },
  "dom:memory-vault": { module: "memory", tab: "vault", clientId: null },
  "dom:memory-pipeline": { module: "memory", tab: "pipeline", clientId: null },
  "dom:docker-compute": { module: "docker", tab: "compute", clientId: null, machineId: null },
  "dom:docker-k3s": { module: "docker", tab: "k3s", clientId: null },
  "dom:docker-containers": { module: "docker", tab: "containers", clientId: null },
};

export function dispatchDomainTabSelect(tabId: string, handlers: DomainTabHandlers): void {
  if (tabId === "dom:machines") {
    handlers.openMachine(null);
    return;
  }
  if (tabId === "dom:portal") {
    handlers.openPortal(null);
    return;
  }
  const direct = DOMAIN_TAB_ROUTES[tabId];
  if (direct) {
    handlers.navigate(direct);
    return;
  }
  if (tabId.startsWith("dom:net-")) {
    handlers.selectModule(tabId.slice(8) as V5Module);
    return;
  }
  handlers.selectTab(tabId);
}

export function resolveMobileConsoleRoute(dest: ConsoleDestination): { module: V5Module; tab?: string } {
  if (dest === "floorplan") return { module: "topology", tab: "floorplan" };
  if (dest === "hardware") return { module: "hardware", tab: "ports" };
  if (dest === "radio") return { module: "hardware", tab: "radio" };
  if (dest === "policy-zones") return { module: "policy", tab: "zones" };
  if (dest === "policy-device") return { module: "policy", tab: "device" };
  return { module: dest };
}
