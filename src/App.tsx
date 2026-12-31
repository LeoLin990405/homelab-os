import { tr } from "./i18n/index.ts";
import { Suspense, lazy, memo, useCallback, useEffect, useState, type ReactNode } from "react";
import { Toaster } from "sonner";
import { AppTooltipProvider } from "./components/ui/RadixPrimitives";
import { keepPageFor } from "./engine/pageUpdate.ts";
import { LiveRefresh } from "./engine/visiblePolling";
import type { MihomoMode } from "./types/network";
import {
  closeLiveMihomoConnection,
  sendLiveClientAlias,
  sendLiveDhcpStatic,
  sendLiveDockerAction,
  sendLiveMihomoDelay,
  sendLiveMihomoMode,
  sendLiveMihomoSelect,
  updateLiveMihomoRules,
} from "./engine/liveAdapter";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { StatusPulseDot } from "./components/ui/Primitives";
import { ControlStatusBar } from "./components/control/ControlStatusBar";
import { N150Defs } from "./components/N150Defs";
import type { SearchTarget } from "./components/GlobalSearch";
import { UniFiShell, type TopTabItem, type V5Module } from "./components/v5/UniFiShell";
import { AuthGate } from "./components/v5/AuthGate";
import { CapsuleSeg, OutlineSeg } from "./components/v5/UniFiPrimitives";
import type { TopologySubTab } from "./components/v5/TopologyV5";
import type { ClientsSubTab } from "./components/v5/ClientsV5";
import type { HardwareSubTab } from "./components/v5/HardwareRadioV5";
import type { ProxySubTab } from "./components/v5/ProxyV5";
import type { PolicySubTab } from "./components/v5/PolicyV5";
import type { SpeedMode } from "./components/v5/SpeedV5";
import type { DockerV5Props } from "./components/v5/DockerDriveV5";
import type { ConsoleDestination } from "./components/v5/MobileConsoleV6";
import { useCompactLayout } from "./hooks/useCompactLayout";
import { useAuth } from "./hooks/useAuth";
import { useTheme } from "./hooks/useTheme";
import { useRouter, type AppRoute } from "./hooks/useRouter";
import type { DriveSection } from "./features/drive/DriveView";
import type { SettingKey } from "./features/settings/SettingsNavConfig";
import { telemetryStore, useTelemetryControl } from "./store/telemetryStore";
import type { ThemePreference } from "./utils/theme";

// Route-level code splitting for every heavy console module
const loadOverview = () => import("./components/v5/OverviewV5");
const loadLocalHost = () => import("./features/machines/LocalHostView");
const loadEgress = () => import("./features/egress/EgressLabView");
const loadPortal = () => import("./features/portal/SystemPortalView");
const loadMachines = () => import("./features/machines/MachinesView");
const loadTopology = () => import("./components/v5/TopologyV5");
const loadClients = () => import("./components/v5/ClientsV5");
const loadHardware = () => import("./components/v5/HardwareRadioV5");
const loadTimeline = () => import("./features/timeline/TimelineView");
const loadProxy = () => import("./components/v5/ProxyV5");
const loadPolicy = () => import("./components/v5/PolicyV5");
const loadConsole = () => import("./components/v5/MobileConsoleV6");
const loadSpeed = () => import("./components/v5/SpeedV5");
const loadDocker = () => import("./features/docker/DockerView");
const loadComputeScheduler = () => import("./features/compute/ComputeSchedulerView");
const loadDrive = () => import("./features/drive/DriveView");
const loadMemory = () => import("./features/memory/MemfwWorkspaceView");
const loadAI = () => import("./features/ai/AIControlCenterView");
const loadSettings = () => import("./components/v5/SettingsV5");

const MODULE_PRELOADERS: Record<V5Module, () => Promise<unknown>> = {
  overview: loadOverview,
  local: loadLocalHost,
  egress: loadEgress,
  portal: loadPortal,
  machines: loadMachines,
  topology: loadTopology,
  clients: loadClients,
  hardware: loadHardware,
  timeline: loadTimeline,
  proxy: loadProxy,
  policy: loadPolicy,
  console: loadConsole,
  speed: loadSpeed,
  docker: loadDocker,
  drive: loadDrive,
  memory: loadMemory,
  ai: loadAI,
  settings: loadSettings,
};

const OverviewV5 = lazy(() => loadOverview().then((m) => ({ default: m.OverviewV5 })));
const LocalHostView = lazy(() => loadLocalHost().then((m) => ({ default: m.LocalHostView })));
const EgressLabView = lazy(() => loadEgress().then((m) => ({ default: m.EgressLabView })));
const SystemPortalView = lazy(() => loadPortal().then((m) => ({ default: m.SystemPortalView })));
const MachinesView = lazy(() => loadMachines().then((m) => ({ default: m.MachinesView })));
const TopologyV5 = lazy(() => loadTopology().then((m) => ({ default: m.TopologyV5 })));
const ClientsV5 = lazy(() => loadClients().then((m) => ({ default: m.ClientsV5 })));
const HardwareRadioV5 = lazy(() => loadHardware().then((m) => ({ default: m.HardwareRadioV5 })));
const TimelineView = lazy(() => loadTimeline().then((m) => ({ default: m.TimelineView })));
const ProxyV5 = lazy(() => loadProxy().then((m) => ({ default: m.ProxyV5 })));
const PolicyV5 = lazy(() => loadPolicy().then((m) => ({ default: m.PolicyV5 })));
const MobileConsoleV6 = lazy(() => loadConsole().then((m) => ({ default: m.MobileConsoleV6 })));
const SpeedV5 = lazy(() => loadSpeed().then((m) => ({ default: m.SpeedV5 })));
const DockerV5 = lazy(() => loadDocker().then((m) => ({ default: m.DockerV5 })));
const ComputeSchedulerView = lazy(() => loadComputeScheduler().then((m) => ({ default: m.ComputeSchedulerView })));
const DriveV5 = lazy(() => loadDrive().then((m) => ({ default: m.DriveV5 })));
const MemfwWorkspaceView = lazy(() => loadMemory().then((m) => ({ default: m.MemfwWorkspaceView })));
const AIControlCenterView = lazy(() => loadAI().then((m) => ({ default: m.AIControlCenterView })));
const SettingsV5 = lazy(() => loadSettings().then((m) => ({ default: m.SettingsV5 })));

const MODULE_TABS: Record<V5Module, TopTabItem[]> = {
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

const NETWORK_MODULES: readonly V5Module[] = [
  "topology",
  "clients",
  "proxy",
  "egress",
  "policy",
  "hardware",
  "speed",
  "timeline",
];

function resolveDomainTopTabs(route: AppRoute): { tabs: TopTabItem[]; activeTab: string } {
  const mod = route.module;
  // Compute & Tasks Domain (docker + system updates)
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
  // Dedicated M5 Local Workstation Domain (Dual-Cooling / Memory / Models / System)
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
  // Devices & Workspace Domain (machines + portal)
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
  // Memory Workspace Domain (Standalone memfw Candidates / Vault / Vector Pipeline)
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
  // Data Center Domain (NAS + Gateway Files; Knowledge & memfw live in standalone Memory Workspace)
  if (mod === "drive") {
    return {
      tabs: [
        { id: "dom:drive-nas", label: tr("NAS 与分级") },
        { id: "dom:drive-files", label: tr("网关文件") },
      ],
      activeTab: route.tab === "usage" ? "dom:drive-nas" : "dom:drive-files",
    };
  }
  // Network & Egress Domain (strictly 5 tabs — zero topbar overflow)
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

const SPEED_MODE_OPTIONS: Array<{ id: SpeedMode; label: string }> = [
  { id: "wan", label: tr("外网") },
  { id: "lan", label: tr("内网") },
  { id: "proxy", label: tr("代理") },
];

interface ActiveModuleViewProps {
  route: AppRoute;
  liveActive: boolean;
  flowInitialQuery: string;
  speedMode: SpeedMode;
  speedModes: ReactNode;
  themePref: ThemePreference;
  onChangeThemePref: (pref: ThemePreference) => void;
  onNavigate: (next: Partial<AppRoute>) => void;
  onSelectModule: (mod: V5Module, tab?: string) => void;
  onSelectTab: (tab: string) => void;
  onOpenClient: (id: string) => void;
  onOpenMachine: (id: string | null) => void;
  onOpenPortal: (appId?: string | null) => void;
  onOpenTerminal: (hostId?: string | null) => void;
  onOpenDesktop: () => void;
  onOpenUpdates: () => void;
  onOpenEnergy: () => void;
  onOpenComputeScheduler: () => void;
  onOpenMachineTriage: (id: string) => void;
  autoTriageMachine: string | null;
  onClearAutoTriage: () => void;
  onCloseClient: () => void;
  onCloseSettingsSection: () => void;
  onOpenDevicePolicy: (mac: string) => void;
  onOpenTimeline: (mac?: string) => void;
  onSetFlowInitialQuery: (q: string) => void;
  onMobileConsoleNav: (dest: ConsoleDestination) => void;
  onSpeedRunningChange: (running: boolean) => void;
  onDockerAction: DockerV5Props["onDockerAction"];
}

const ActiveModuleView = memo(function ActiveModuleView({
  route,
  liveActive,
  flowInitialQuery,
  speedMode,
  speedModes,
  themePref,
  onChangeThemePref,
  onNavigate,
  onSelectModule,
  onSelectTab,
  onOpenClient,
  onOpenMachine,
  onOpenPortal,
  onOpenTerminal,
  onOpenDesktop,
  onOpenUpdates,
  onOpenEnergy,
  onOpenComputeScheduler,
  onOpenMachineTriage,
  autoTriageMachine,
  onClearAutoTriage,
  onCloseClient,
  onCloseSettingsSection,
  onOpenDevicePolicy,
  onOpenTimeline,
  onSetFlowInitialQuery,
  onMobileConsoleNav,
  onSpeedRunningChange,
  onDockerAction,
}: ActiveModuleViewProps) {
  const activeModule = route.module;

  switch (activeModule) {
    case "overview":
      return (
        <OverviewV5
          tab={route.tab}
          onOpenEgress={() => onSelectModule("egress")}
          onOpenMachines={() => onSelectModule("machines")}
          onOpenMachineTriage={onOpenMachineTriage}
          onOpenPortal={() => onOpenPortal(null)}
          onOpenTerminal={() => onOpenTerminal(null)}
          onOpenDesktop={onOpenDesktop}
          onOpenUpdates={onOpenUpdates}
          onOpenEnergy={onOpenEnergy}
          onOpenComputeScheduler={onOpenComputeScheduler}
          onOpenAI={() => onSelectModule("ai")}
          onOpenClients={() => onSelectModule("clients")}
          onOpenClientDetail={onOpenClient}
          onOpenTopology={() => onSelectModule("topology", "flow")}
          onOpenFloorplan={() => onSelectModule("topology", "floorplan")}
          onOpenHardware={() => onSelectModule("hardware", "ports")}
          onOpenRadio={() => onSelectModule("hardware", "radio")}
          onOpenProxy={() => onSelectModule("proxy")}
          onOpenPolicy={() => onSelectModule("policy", "zones")}
          onOpenSpeed={() => onSelectModule("speed")}
          onOpenDocker={() => onSelectModule("docker")}
          onOpenDrive={() => onSelectModule("drive")}
          onOpenEvents={() => onOpenTimeline()}
        />
      );
    case "local":
      return (
        <LocalHostView
          subTab={route.tab}
          onSelectSubTab={(t) => onSelectTab(t)}
          onOpenMachine={(id) => onOpenMachine(id)}
          onOpenMachines={() => onSelectModule("machines")}
          onOpenTerminal={(id) => onOpenTerminal(id)}
        />
      );
    case "egress":
      return (
        <EgressLabView
          onOpenProxy={() => onSelectModule("proxy")}
          onOpenMachines={() => onSelectModule("machines")}
        />
      );
    case "portal":
      return (
        <SystemPortalView
          initialAppId={route.portalApp ?? null}
          initialTermHost={route.portalTerm ?? null}
          onSelectAppId={(appId) => onOpenPortal(appId)}
          onSelectTermHost={(hostId) => onOpenTerminal(hostId)}
        />
      );
    case "machines":
      return (
        <MachinesView
          compact={false}
          tab={route.tab}
          machineId={route.machineId}
          autoTriageMachine={autoTriageMachine}
          onClearAutoTriage={onClearAutoTriage}
          onSelectMachine={onOpenMachine}
          onOpenPortal={onOpenPortal}
          onOpenTerminal={onOpenTerminal}
        />
      );
    case "ai":
      return <AIControlCenterView subTab={route.tab} onSubTabChange={(t) => onSelectTab(t)} />;
    case "topology":
      return (
        <TopologyV5
          subTab={route.tab as TopologySubTab}
          onSubTabChange={(t) => onSelectTab(t)}
          onSelectClient={onOpenClient}
          onSelectMachine={(id) => onOpenMachine(id)}
          onOpenTerminal={(id) => onOpenTerminal(id)}
        />
      );
    case "clients":
      return (
        <ClientsV5
          live={liveActive}
          subTab={route.tab as ClientsSubTab}
          onSubTabChange={(t) => onSelectTab(t)}
          selectedClientId={route.clientId}
          onSelectClient={onOpenClient}
          onCloseClient={onCloseClient}
          onOpenPolicy={onOpenDevicePolicy}
          onOpenTimeline={onOpenTimeline}
          onToggleFixedIp={(id) => {
            const target = telemetryStore.getSnapshot().clients.find((c) => c.id === id);
            if (target) {
              void sendLiveDhcpStatic(target.mac, target.ip, target.name, !target.fixedIp).then((ok) => {
                if (ok) void telemetryStore.refreshNow();
              });
            }
          }}
          onUpdateAlias={async (id, alias) => {
            const target = telemetryStore.getSnapshot().clients.find((c) => c.id === id);
            if (!target?.mac) return false;
            const ok = await sendLiveClientAlias(target.mac, alias);
            if (ok) void telemetryStore.refreshNow();
            return ok;
          }}
          onOpenFlows={(clientQuery?: string) => {
            onSetFlowInitialQuery(clientQuery ?? "");
            onNavigate({ module: "proxy", tab: "flows", clientId: null });
          }}
        />
      );
    case "hardware":
      return (
        <HardwareRadioV5
          subTab={route.tab as HardwareSubTab}
          onSubTabChange={(t) => onSelectTab(t)}
          onSelectClient={onOpenClient}
          onNavigateMobileHub={(dest) => {
            if (dest === "radio") onSelectTab("radio");
            else onSelectModule(dest);
          }}
        />
      );
    case "timeline":
      return (
        <TimelineView
          mac={route.policyMac}
          onSelectMac={onOpenTimeline}
          onSelectClient={onOpenClient}
          onBack={() => onSelectModule("console")}
        />
      );
    case "proxy":
      return (
        <ProxyV5
          subTab={route.tab as ProxySubTab}
          initialFlowQuery={flowInitialQuery}
          onSubTabChange={(t) => onSelectTab(t)}
          onChangeMode={async (mode: MihomoMode) => {
            const ok = await keepPageFor(sendLiveMihomoMode(mode));
            if (ok) await telemetryStore.refreshNow(true);
          }}
          onSelectProxy={async (group, node) => {
            const ok = await keepPageFor(sendLiveMihomoSelect(group, node));
            if (ok) await telemetryStore.refreshNow(true);
          }}
          onTestDelay={async (node) => {
            const result = await keepPageFor(sendLiveMihomoDelay(node));
            if (result !== "failed") await telemetryStore.refreshNow(true);
          }}
          onUpdateRules={async () => {
            const ok = await keepPageFor(updateLiveMihomoRules());
            if (ok) await telemetryStore.refreshNow(true);
          }}
          onTerminateFlow={async (id) => {
            const ok = await keepPageFor(closeLiveMihomoConnection(id));
            if (ok) await telemetryStore.refreshNow(true);
          }}
        />
      );
    case "policy":
      return (
        <PolicyV5
          subTab={route.tab as PolicySubTab}
          initialMac={route.policyMac}
          onSubTabChange={(t) => onSelectTab(t)}
        />
      );
    case "console":
      return <MobileConsoleV6 onNavigate={onMobileConsoleNav} />;
    case "speed":
      return (
        <SpeedV5
          mode={speedMode}
          modePicker={speedModes}
          onRunningChange={onSpeedRunningChange}
        />
      );
    case "docker":
      if (route.tab === "k3s" || route.tab === "containers") {
        return (
          <DockerV5
            initialScope={route.tab === "containers" ? "nas-docker" : "k3s"}
            onDockerAction={onDockerAction}
          />
        );
      }
      return (
        <ComputeSchedulerView
          onSelectMachine={(id) => onOpenMachine(id)}
          onOpenTerminal={(id) => onOpenTerminal(id)}
        />
      );
    case "drive":
      return (
        <DriveV5
          section={route.tab as DriveSection}
          onSelectSection={onSelectTab}
          onOpenMemory={(tab) => onSelectModule("memory", tab)}
        />
      );
    case "memory":
      return (
        <MemfwWorkspaceView
          tab={route.tab}
          onTabChange={(next) => onSelectTab(next)}
        />
      );
    case "settings":
      return (
        <SettingsV5
          section={route.tab as SettingKey | "main"}
          onSelectSection={onSelectTab}
          onCloseSection={onCloseSettingsSection}
          live={liveActive}
          themePref={themePref}
          onChangeThemePref={onChangeThemePref}
        />
      );
  }
});

export function App() {
  const compact = useCompactLayout();
  const { authState, unlock, retry } = useAuth(true);
  const { route, routeKey, navigate, selectModule, selectTab, openClient, openMachine, openPortal, openTerminal, closeClient, closeSettingsSection, openDevicePolicy, openTimeline } = useRouter();
  const { liveReady, liveOffline, live, pausedForSpeed, freshness } = useTelemetryControl();
  const [flowInitialQuery, setFlowInitialQuery] = useState("");
  const [autoTriageMachine, setAutoTriageMachine] = useState<string | null>(null);

  const activeModule = route.module;
  const { themePref, setThemePref, dark, toggleTheme } = useTheme();

  const needsFullTelemetry = activeModule === "proxy" || activeModule === "clients";
  useEffect(() => {
    telemetryStore.setNeedsFull(needsFullTelemetry);
  }, [needsFullTelemetry]);

  useEffect(() => {
    return telemetryStore.startPolling(authState === "authenticated" && live && !pausedForSpeed);
  }, [authState, live, pausedForSpeed]);

  useEffect(() => {
    if (authState !== "authenticated") return;
    const preload = async () => {
      try {
        await MODULE_PRELOADERS[activeModule]();
      } catch (err) {
        void err;
      }
    };
    void preload();
  }, [authState, activeModule]);

  const goToSearchTarget = useCallback(
    (target: SearchTarget) => {
      if (target.kind === "device") {
        openClient(target.clientId);
        return;
      }
      if (target.kind === "machine") {
        openMachine(target.machineId);
        return;
      }
      selectModule(target.module, target.tab);
    },
    [openClient, openMachine, selectModule],
  );

  const handleOpenMachineTriage = useCallback(
    (machineId: string) => {
      setAutoTriageMachine(machineId);
      openMachine(machineId);
    },
    [openMachine],
  );

  const handleClearAutoTriage = useCallback(() => {
    setAutoTriageMachine(null);
  }, []);

  const handleOpenDesktop = useCallback(() => {
    navigate({ module: "machines", tab: "desktop", clientId: null, machineId: null });
  }, [navigate]);

  const handleOpenUpdates = useCallback(() => {
    navigate({ module: "machines", tab: "updates", clientId: null, machineId: null });
  }, [navigate]);

  const handleOpenEnergy = useCallback(() => {
    navigate({ module: "machines", tab: "energy", clientId: null, machineId: null });
  }, [navigate]);

  const handleOpenComputeScheduler = useCallback(() => {
    navigate({ module: "docker", tab: "compute", clientId: null, machineId: null });
  }, [navigate]);

  const handleDomainTabSelect = useCallback(
    (tabId: string) => {
      if (tabId === "dom:machines") {
        openMachine(null);
        return;
      }
      if (tabId === "dom:local" || tabId === "dom:local-overview") {
        navigate({ module: "local", tab: "overview", clientId: null, machineId: null });
        return;
      }
      if (tabId === "dom:local-models") {
        navigate({ module: "local", tab: "models", clientId: null, machineId: null });
        return;
      }
      if (tabId === "dom:local-system") {
        navigate({ module: "local", tab: "system", clientId: null, machineId: null });
        return;
      }
      if (tabId === "dom:portal") {
        openPortal(null);
        return;
      }
      if (tabId === "dom:desktop") {
        handleOpenDesktop();
        return;
      }
      if (tabId === "dom:updates") {
        handleOpenUpdates();
        return;
      }
      if (tabId === "dom:energy") {
        handleOpenEnergy();
        return;
      }
      if (tabId === "dom:drive-nas") {
        navigate({ module: "drive", tab: "usage", clientId: null });
        return;
      }
      if (tabId === "dom:drive-files") {
        navigate({ module: "drive", tab: "files", clientId: null });
        return;
      }
      if (tabId === "dom:memory-candidates") {
        navigate({ module: "memory", tab: "candidates", clientId: null });
        return;
      }
      if (tabId === "dom:memory-vault") {
        navigate({ module: "memory", tab: "vault", clientId: null });
        return;
      }
      if (tabId === "dom:memory-pipeline") {
        navigate({ module: "memory", tab: "pipeline", clientId: null });
        return;
      }
      if (tabId === "dom:docker-compute") {
        handleOpenComputeScheduler();
        return;
      }
      if (tabId === "dom:docker-k3s") {
        navigate({ module: "docker", tab: "k3s", clientId: null });
        return;
      }
      if (tabId === "dom:docker-containers") {
        navigate({ module: "docker", tab: "containers", clientId: null });
        return;
      }
      if (tabId.startsWith("dom:net-")) {
        selectModule(tabId.slice(8) as V5Module);
        return;
      }
      selectTab(tabId);
    },
    [handleOpenComputeScheduler, handleOpenDesktop, handleOpenEnergy, handleOpenUpdates, navigate, openMachine, openPortal, selectModule, selectTab],
  );

  const handleMobileConsoleNav = useCallback(
    (dest: ConsoleDestination) => {
      if (dest === "floorplan") selectModule("topology", "floorplan");
      else if (dest === "hardware") selectModule("hardware", "ports");
      else if (dest === "radio") selectModule("hardware", "radio");
      else if (dest === "policy-zones") selectModule("policy", "zones");
      else if (dest === "policy-device") selectModule("policy", "device");
      else selectModule(dest);
    },
    [selectModule],
  );

  const handleOpenDeviceByMac = useCallback(
    (mac: string) => {
      const hit = telemetryStore
        .getSnapshot()
        .clients.find((c) => c.mac.toUpperCase() === mac.toUpperCase());
      if (!hit) return false;
      openClient(hit.id);
      return true;
    },
    [openClient],
  );

  const handleSpeedRunningChange = useCallback((running: boolean) => {
    telemetryStore.setPausedForSpeed(running);
  }, []);

  const handleDockerAction: DockerV5Props["onDockerAction"] = useCallback(async (id, action, token) => {
    const ok = await keepPageFor(sendLiveDockerAction(id, action, token));
    if (ok) void telemetryStore.refreshNow();
    return ok;
  }, []);

  const speedMode = (route.module === "speed" ? route.tab : "wan") as SpeedMode;
  const speedModes =
    activeModule === "speed" &&
    (compact ? (
      <OutlineSeg<SpeedMode>
        ariaLabel={tr("测速模式")}
        className="u5-speed-modes"
        value={speedMode}
        onChange={(m) => selectTab(m)}
        options={SPEED_MODE_OPTIONS}
      />
    ) : (
      <CapsuleSeg<SpeedMode>
        className="u5-speed-modes"
        value={speedMode}
        onChange={(m) => selectTab(m)}
        options={SPEED_MODE_OPTIONS}
      />
    ));

  if (authState === "checking") {
    return <div className="min-h-dvh w-full bg-[var(--u5-canvas)]" />;
  }
  if (authState === "locked") {
    return <AuthGate onUnlocked={unlock} />;
  }
  if (authState === "offline") {
    return (
      <div className="flex min-h-dvh w-full flex-col items-center justify-center gap-3 bg-[var(--u5-canvas)] px-6 text-center text-[var(--u5-ink)]">
        <div className="text-[length:var(--u5-fs-md)] font-semibold">{tr("无法连接网关")}</div>
        <button type="button" onClick={retry} className="u5-btn u5-btn-primary">
          {tr("重试连接")}
        </button>
      </div>
    );
  }

  const liveActive = live && !liveOffline && !pausedForSpeed;
  const domainTabs = resolveDomainTopTabs(route);
  const netGroupStrip: Array<{ mod: V5Module; label: string }> =
    activeModule === "egress" || activeModule === "speed"
      ? [
          { mod: "egress", label: tr("出口情报室") },
          { mod: "speed", label: tr("即时测速") },
        ]
      : activeModule === "policy" || activeModule === "hardware" || activeModule === "timeline"
        ? [
            { mod: "policy", label: tr("安全策略") },
            { mod: "hardware", label: tr("网关硬件") },
            { mod: "timeline", label: tr("时光机") },
          ]
        : [];
  const showSubStrip =
    !compact &&
    activeModule !== "topology" &&
    NETWORK_MODULES.includes(activeModule) &&
    (netGroupStrip.length > 0 || MODULE_TABS[activeModule].length > 1);

  return (
    <AppTooltipProvider>
      <N150Defs />
      <UniFiShell
        activeModule={activeModule}
        routeTab={route.tab}
        onSelectModule={(mod) => {
          if (mod === "docker") {
            handleOpenComputeScheduler();
            return;
          }
          selectModule(mod);
        }}
        onOpenEnergy={handleOpenEnergy}
        tabs={domainTabs.tabs}
        activeTab={domainTabs.activeTab}
        onSelectTab={handleDomainTabSelect}
        live={live}
        liveOffline={liveOffline}
        freshness={freshness}
        pausedForSpeed={pausedForSpeed}
        onToggleLive={telemetryStore.toggleLive}
        dark={dark}
        onToggleTheme={toggleTheme}
        onSearchGo={goToSearchTarget}
        statusBar={<ControlStatusBar onOpenDevice={handleOpenDeviceByMac} />}
      >
        {!liveReady ? (
          <div className="flex min-h-[60vh] flex-col items-center justify-center gap-2 p-8 text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
            <StatusPulseDot tone={liveOffline ? "amber" : "green"} pulse={!liveOffline} />
            <span>{liveOffline ? tr("无法连接主路由，正在重试…") : tr("正在读取实时遥测…")}</span>
          </div>
        ) : (
          <LiveRefresh.Provider value={liveActive}>
            <ErrorBoundary key={activeModule} resetKey={routeKey}>
              <Suspense
                fallback={
                  <div className="flex min-h-[40vh] items-center justify-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
                    {tr("加载中…")}
                  </div>
                }
              >
                <div
                  role="tabpanel"
                  aria-label={MODULE_TABS[activeModule].find((t) => t.id === route.tab)?.label ?? MODULE_TABS[activeModule][0].label}
                  className="flex min-h-0 min-w-0 flex-1 flex-col"
                >
                  {showSubStrip && (
                    <div className="flex shrink-0 flex-wrap items-center gap-2 border-b border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-5 py-1.5 text-[length:var(--u5-fs-xs)]">
                      {netGroupStrip.map((g) => (
                        <button
                          key={g.mod}
                          type="button"
                          onClick={() => selectModule(g.mod)}
                          className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 font-medium ${
                            activeModule === g.mod
                              ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                              : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                          }`}
                        >
                          {g.label}
                        </button>
                      ))}
                      {netGroupStrip.length > 0 && MODULE_TABS[activeModule].length > 1 && (
                        <span className="mx-1 h-3.5 w-px bg-[var(--u5-hairline)]" aria-hidden="true" />
                      )}
                      {MODULE_TABS[activeModule].length > 1 &&
                        MODULE_TABS[activeModule].map((sub) => (
                          <button
                            key={sub.id}
                            type="button"
                            onClick={() => selectTab(sub.id)}
                            className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 ${
                              route.tab === sub.id
                                ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                                : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                            }`}
                          >
                            {sub.label}
                          </button>
                        ))}
                    </div>
                  )}
                  <ActiveModuleView
                    route={route}
                    liveActive={liveActive}
                    flowInitialQuery={flowInitialQuery}
                    speedMode={speedMode}
                    speedModes={speedModes}
                    themePref={themePref}
                    onChangeThemePref={setThemePref}
                    onNavigate={navigate}
                    onSelectModule={selectModule}
                    onSelectTab={selectTab}
                    onOpenClient={openClient}
                    onOpenMachine={openMachine}
                    onOpenPortal={openPortal}
                    onOpenTerminal={openTerminal}
                    onOpenDesktop={handleOpenDesktop}
                    onOpenUpdates={handleOpenUpdates}
                    onOpenEnergy={handleOpenEnergy}
                    onOpenComputeScheduler={handleOpenComputeScheduler}
                    onOpenMachineTriage={handleOpenMachineTriage}
                    autoTriageMachine={autoTriageMachine}
                    onClearAutoTriage={handleClearAutoTriage}
                    onCloseClient={closeClient}
                    onCloseSettingsSection={closeSettingsSection}
                    onOpenDevicePolicy={openDevicePolicy}
                    onOpenTimeline={openTimeline}
                    onSetFlowInitialQuery={setFlowInitialQuery}
                    onMobileConsoleNav={handleMobileConsoleNav}
                    onSpeedRunningChange={handleSpeedRunningChange}
                    onDockerAction={handleDockerAction}
                  />
                </div>
              </Suspense>
            </ErrorBoundary>
          </LiveRefresh.Provider>
        )}
      </UniFiShell>
      <Toaster
        theme={dark ? "dark" : "light"}
        position={compact ? "top-center" : "bottom-right"}
        toastOptions={{
          className: "u5-sonner-toast",
        }}
      />
    </AppTooltipProvider>
  );
}

export default App;
