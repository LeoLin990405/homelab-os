import { tr } from "../../i18n/index.ts";
import { DockGlass } from "./DockGlass";
import React, { useEffect, useRef, useState } from "react";
import {
  IconCpu,
  IconHome,
  IconGlobe,
  IconGrid,
  IconHardDrive,
  IconLaptop,
  IconLayers,
  IconPause,
  IconPlay,
  IconSearch,
  IconSettings,
  type UIIconProps,
} from "./KubaiIcons";
import type { NetworkSnapshot, SnapshotFreshness } from "../../types/network";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { useShellTelemetry } from "../../store/telemetryStore";
import { mergeNasNodes } from "../../features/nas/mergeNasNodes";
import { GlobalSearch, type SearchTarget } from "../GlobalSearch";
import { HomeLabBrandH } from "./UniFiPrimitives";
import { BrandCustomizeModal } from "./BrandCustomizeModal";
import { useBrandProfile } from "../../lib/brandProfile";
import { TopbarPowerPill } from "./TopbarPowerPill";
import { AppTooltipProvider, ModernTooltip } from "../ui/RadixPrimitives";

export type V5Module =
  | "overview"
  | "local"
  | "egress"
  | "portal"
  | "machines"
  | "topology"
  | "clients"
  | "hardware"
  | "timeline"
  | "proxy"
  | "policy"
  | "speed"
  | "docker"
  | "drive"
  | "memory"
  | "ai"
  | "settings"
  | "console";

export interface TopTabItem {
  id: string;
  label: string;
}

interface UniFiShellProps {
  snap?: NetworkSnapshot;
  activeModule: V5Module;
  routeTab?: string;
  onSelectModule: (mod: V5Module) => void;
  onOpenEnergy?: () => void;
  tabs: TopTabItem[];
  activeTab: string;
  onSelectTab: (tabId: string) => void;
  live?: boolean;
  liveOffline?: boolean;
  freshness?: SnapshotFreshness;
  pausedForSpeed?: boolean;
  onToggleLive?: () => void;
  dark?: boolean;
  onToggleTheme?: () => void;
  onSearchGo: (target: SearchTarget) => void;
  unreadAlarms?: number;
  mobileWhiteBg?: boolean;
  statusBar?: React.ReactNode;
  children: React.ReactNode;
}

const NETWORK_DOMAIN_MODULES: readonly V5Module[] = [
  "topology",
  "clients",
  "proxy",
  "egress",
  "policy",
  "hardware",
  "speed",
  "timeline",
];

// 8-Domain Middle-Platform OS Navigation Rail (Command / M5 Local / Data / Memory / Compute & Tasks / Devices & Portal / Network / AI)
const RAIL_DOMAINS: Array<{
  id: V5Module;
  label: string;
  icon: React.ComponentType<UIIconProps>;
  matches: (mod: V5Module, tab?: string) => boolean;
}> = [
  { id: "overview", label: tr("总控台"), icon: IconHome, matches: (m) => m === "overview" },
  { id: "local", label: tr("M5 本机"), icon: IconLaptop, matches: (m) => m === "local" },
  { id: "drive", label: tr("数据中心"), icon: IconHardDrive, matches: (m) => m === "drive" },
  { id: "memory", label: tr("记忆工作台"), icon: IconLayers, matches: (m) => m === "memory" },
  {
    id: "docker",
    label: tr("算力与任务"),
    icon: IconCpu,
    matches: (m, t) => m === "docker" || (m === "machines" && t === "updates"),
  },
  {
    id: "machines",
    label: tr("设备与工作台"),
    icon: IconLaptop,
    matches: (m, t) => m === "portal" || (m === "machines" && t !== "updates"),
  },
  { id: "topology", label: tr("网络与出口"), icon: IconGlobe, matches: (m) => NETWORK_DOMAIN_MODULES.includes(m) },
  { id: "ai", label: tr("AI 控制面"), icon: IconGrid, matches: (m) => m === "ai" },
];

// Mobile 5-Icon Floating Bottom Dock: Overview | Hardware | Clients | Proxy | Console/Settings
const MOBILE_DOCK_TABS: Array<{ id: V5Module; label: string; icon: React.ComponentType<UIIconProps> }> = [
  { id: "overview", label: tr("概览"), icon: IconHome },
  { id: "hardware", label: tr("网关设备"), icon: IconCpu },
  { id: "clients", label: tr("网络终端"), icon: IconLaptop },
  { id: "proxy", label: tr("代理洞察"), icon: IconGlobe },
  { id: "console", label: tr("控制台"), icon: IconGrid },
];

function HalfMoonIcon({ size = 15 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 20 20" fill="none">
      <circle cx="10" cy="10" r="7.5" stroke="currentColor" strokeWidth="1.6" />
      <path d="M10 2.5A7.5 7.5 0 0 1 10 17.5Z" fill="currentColor" />
    </svg>
  );
}

function DesktopRail({
  activeModule,
  routeTab,
  onSelectModule,
  fleetOnline,
  fleetTotal,
  nasOnline,
  nasTotal,
  k3sReady,
  k3sTotal,
  pendingCandidates,
}: {
  activeModule: V5Module;
  routeTab?: string;
  onSelectModule: (mod: V5Module) => void;
  fleetOnline: number;
  fleetTotal: number;
  nasOnline: number;
  nasTotal: number;
  k3sReady: number;
  k3sTotal: number;
  pendingCandidates: number;
}) {
  const railBadge = (id: V5Module): { text: string; tone?: "warn" } | null => {
    if (id === "machines" && fleetTotal > 0) return { text: `${fleetOnline}/${fleetTotal}` };
    if (id === "drive" && nasTotal > 0) return { text: `${nasOnline}/${nasTotal}` };
    if (id === "memory" && pendingCandidates > 0) return { text: String(pendingCandidates), tone: "warn" };
    if (id === "docker" && k3sTotal > 0) return { text: `${k3sReady}/${k3sTotal}` };
    return null;
  };
  return (
    <AppTooltipProvider>
      <aside className="u5-rail hidden md:flex" aria-label={tr("主导航")}>
        <div className="u5-rail-section">{tr("整机控制面")}</div>
        {RAIL_DOMAINS.map((item, idx) => {
          const Icon = item.icon;
          const on = item.matches(activeModule, routeTab);
          const badge = railBadge(item.id);
          return (
            <React.Fragment key={item.id}>
              {idx === 4 && <div className="u5-rail-sep" aria-hidden="true" />}
              <ModernTooltip content={badge ? `${item.label} (${badge.text})` : item.label} side="right">
                <button
                  type="button"
                  onClick={() => onSelectModule(item.id)}
                  aria-label={item.label}
                  aria-current={on ? "page" : undefined}
                  className={`u5-rail-btn font-medium focus-visible:outline-none focus-visible:shadow-[var(--u5-focus-ring)] ${on ? "on" : ""}`}
                >
                  <Icon size={16} strokeWidth={1.75} variant={on ? "fill" : "outline"} className="shrink-0" />
                  <span className="u5-rail-label">{item.label}</span>
                  {badge && (
                    <span
                      className={`u5-rail-badge u5-mono ${
                        !on && badge.tone === "warn" ? "!bg-[var(--u5-warn-soft)] !text-[var(--u5-warn)]" : ""
                      }`}
                    >
                      {badge.text}
                    </span>
                  )}
                </button>
              </ModernTooltip>
            </React.Fragment>
          );
        })}
        <div className="flex-1" />
        <div className="u5-rail-sep" aria-hidden="true" />
        <ModernTooltip content={tr("网关设置")} side="right">
          <button
            type="button"
            onClick={() => onSelectModule("settings")}
            aria-label={tr("网关设置")}
            aria-current={activeModule === "settings" ? "page" : undefined}
            className={`u5-rail-btn font-medium focus-visible:outline-none focus-visible:shadow-[var(--u5-focus-ring)] ${activeModule === "settings" ? "on" : ""}`}
          >
            <IconSettings size={16} strokeWidth={1.75} variant={activeModule === "settings" ? "fill" : "outline"} className="shrink-0" />
            <span className="u5-rail-label">{tr("网关设置")}</span>
          </button>
        </ModernTooltip>
      </aside>
    </AppTooltipProvider>
  );
}

function DesktopTopBar({
  snap,
  tabs,
  activeTab,
  onSelectTab,
  onSelectModule,
  onOpenEnergy,
  onBrandReload,
  onOpenBrandConfig,
  tempStr,
  powerStr,
  live,
  liveOffline,
  resolvedFreshness,
  onToggleLive,
  dark,
  onToggleTheme,
  onSearchGo,
}: {
  snap?: NetworkSnapshot;
  tabs: TopTabItem[];
  activeTab: string;
  onSelectTab: (tabId: string) => void;
  onSelectModule: (mod: V5Module) => void;
  onOpenEnergy?: () => void;
  onBrandReload: () => void;
  onOpenBrandConfig: () => void;
  tempStr: string;
  powerStr: string;
  live: boolean;
  liveOffline: boolean;
  resolvedFreshness: SnapshotFreshness;
  onToggleLive?: () => void;
  dark: boolean;
  onToggleTheme?: () => void;
  onSearchGo: (target: SearchTarget) => void;
}) {
  const brand = useBrandProfile();
  return (
    <header className="u5-topbar hidden md:flex">
      <div className="flex min-w-0 flex-1 items-center">
        <div className="u5-brand-cell">
          <button
            type="button"
            onClick={onBrandReload}
            className="flex min-w-0 items-center gap-2 focus-visible:outline-none focus-visible:shadow-[var(--u5-focus-ring)]"
            title={brand.tagline ? tr("{0} {1} · {2}（点击刷新）", brand.name, brand.edition, brand.tagline) : tr("点击刷新页面")}
            aria-label={tr("刷新页面")}
          >
            <HomeLabBrandH size={20} />
            <span className="hidden truncate text-[length:var(--u5-fs-md)] font-semibold tracking-[-0.025em] text-[var(--u5-ink)] lg:inline">
              {brand.name}
            </span>
          </button>
          {brand.edition && (
            <button
              type="button"
              onClick={onOpenBrandConfig}
              title={tr("定制中台徽标、名称与显示密度")}
              className="u5-mono hidden shrink-0 rounded-[3px] bg-[var(--u5-ink)] px-1.5 py-[1px] text-[11px] font-semibold tracking-[0.04em] text-[var(--u5-canvas)] uppercase transition-opacity hover:opacity-80 lg:inline-flex"
            >
              {brand.edition}
            </button>
          )}
        </div>

        <nav className="u5-top-nav" aria-label={tr("模块页面")}>
          {tabs.map((tab) => (
            <button
              key={tab.id}
              type="button"
              onClick={() => onSelectTab(tab.id)}
              className={`u5-top-tab shrink-0 font-medium focus-visible:outline-none focus-visible:shadow-[var(--u5-focus-ring)] ${activeTab === tab.id ? "on" : ""}`}
              aria-current={activeTab === tab.id ? "page" : undefined}
            >
              {tab.label}
            </button>
          ))}
        </nav>
      </div>

      <div className="flex shrink-0 items-center gap-1.5 pr-3.5">
        <TopbarPowerPill onClick={onOpenEnergy} />

        <button
          type="button"
          onClick={() => window.dispatchEvent(new CustomEvent("homelab:open-search"))}
          className="u5-search-pill hidden lg:inline-flex"
          aria-label={tr("全局搜索")}
        >
          <IconSearch size={13} />
          <span className="hidden xl:inline">{tr("搜索节点、服务、命令…")}</span>
          <kbd className="u5-mono rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-1.5 py-px text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            ⌘K
          </kbd>
        </button>

        {(tempStr || powerStr) && (
          <button
            type="button"
            onClick={() => onSelectModule("hardware")}
            className="u5-mono hidden h-7 items-center gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/70 px-2.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)] transition-transform duration-150 hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)] active:scale-[0.97] 2xl:inline-flex"
            title={tr("查看硬件与温控")}
          >
            {tempStr && <span>{tempStr}</span>}
            {tempStr && powerStr && <span className="h-2.5 w-px bg-[var(--u5-border)]" aria-hidden="true" />}
            {powerStr && <span>{powerStr}</span>}
          </button>
        )}

        <span className="lg:hidden">
          <GlobalSearch snap={snap} onGo={onSearchGo} />
        </span>

        <span className="mx-0.5 hidden h-4 w-px bg-[var(--u5-hairline)] md:inline-block" aria-hidden="true" />

        <button
          type="button"
          onClick={onToggleLive}
          title={live ? tr("暂停实时刷新") : tr("恢复实时刷新")}
          aria-label={live ? tr("暂停实时刷新") : tr("恢复实时刷新")}
          className="inline-flex h-7 items-center justify-center gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 px-2 text-[var(--u5-ink-2)] transition-transform duration-150 hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)] active:scale-[0.96] focus-visible:outline-none focus-visible:shadow-[var(--u5-focus-ring)]"
        >
          <span
            className={`h-1.5 w-1.5 rounded-full ${
              liveOffline
                ? "bg-[var(--u5-bad)]"
                : !live || resolvedFreshness === "paused" || resolvedFreshness === "stale"
                  ? "bg-[var(--u5-warn)]"
                  : "bg-[var(--u5-ok)]"
            }`}
            aria-hidden="true"
          />
          {live ? <IconPause size={13} variant="outline" /> : <IconPlay size={13} variant="fill" />}
        </button>

        <button
          type="button"
          onClick={onToggleTheme}
          title={dark ? tr("切换浅色模式") : tr("切换深色模式")}
          aria-label={tr("切换明暗主题")}
          className="inline-flex h-7 w-7 items-center justify-center rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 text-[var(--u5-ink-2)] transition-transform duration-150 hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)] active:scale-[0.96] focus-visible:outline-none focus-visible:shadow-[var(--u5-focus-ring)]"
        >
          <HalfMoonIcon size={14.5} />
        </button>
      </div>
    </header>
  );
}

export function UniFiShell({
  snap,
  activeModule,
  routeTab,
  onSelectModule,
  onOpenEnergy,
  tabs,
  activeTab,
  onSelectTab,
  live = true,
  liveOffline = false,
  freshness,
  pausedForSpeed = false,
  onToggleLive,
  dark = false,
  onToggleTheme,
  onSearchGo,
  unreadAlarms,
  mobileWhiteBg = false,
  statusBar,
  children,
}: UniFiShellProps) {
  // Mobile scroll-to-collapse floating bottom dock (collapses cleanly to compact bottom-center orb)
  const compact = useCompactLayout();
  const shellTelemetry = useShellTelemetry();
  const [scrollCollapsed, setDockCollapsed] = useState(false);
  const [brandModalOpen, setBrandModalOpen] = useState(false);
  const activeDockId: V5Module = MOBILE_DOCK_TABS.some((tab) => tab.id === activeModule)
    ? activeModule
    : "console";
  const dockCollapsed = scrollCollapsed;
  const lastScrollRef = useRef(0);
  const mainRef = useRef<HTMLElement>(null);

  useEffect(() => {
    setDockCollapsed(false);
    lastScrollRef.current = window.scrollY;
    if (!compact) {
      mainRef.current?.scrollTo({ top: 0 });
    }
  }, [activeModule, activeTab, compact]);

  const handleBrandReload = () => {
    if ("serviceWorker" in navigator) {
      void navigator.serviceWorker
        .getRegistration()
        .then((reg) => reg?.update())
        .catch((err: unknown) => {
          if (!(err instanceof DOMException && err.name === "AbortError")) {
            console.warn("[UniFiShell] SW update failed:", err);
          }
        });
    }
    window.location.reload();
  };

  useEffect(() => {
    if (!compact) return;
    const onScroll = () => {
      const y = window.scrollY;
      const delta = y - lastScrollRef.current;
      if (y < 40) {
        setDockCollapsed(false);
      } else if (delta > 18) {
        setDockCollapsed(true);
      } else if (delta < -14) {
        setDockCollapsed(false);
      }
      lastScrollRef.current = y;
    };
    const onRestore = () => {
      lastScrollRef.current = window.scrollY;
      setDockCollapsed(false);
    };
    window.addEventListener("homelab:scroll-restored", onRestore);
    window.addEventListener("scroll", onScroll, { passive: true });
    return () => {
      window.removeEventListener("homelab:scroll-restored", onRestore);
      window.removeEventListener("scroll", onScroll);
    };
  }, [compact]);

  const rawTempC = snap ? snap.router.tempC : shellTelemetry.routerTempC;
  const rawPowerW = snap ? snap.router.cpuPowerW : shellTelemetry.powerWatts;
  const tempStr =
    typeof rawTempC === "number" && Number.isFinite(rawTempC) && rawTempC > 0
      ? `${Math.round(rawTempC)}°C`
      : "";
  const powerStr =
    typeof rawPowerW === "number" && Number.isFinite(rawPowerW) && rawPowerW > 0
      ? `${rawPowerW.toFixed(1)}W`
      : "";
  const resolvedUnreadAlarms =
    unreadAlarms ??
    (snap
      ? snap.systemEvents.filter((e) => e.severity === "warning" || e.severity === "critical").length
      : shellTelemetry.unreadAlarms);
  const resolvedFreshness: SnapshotFreshness = freshness ?? (snap ? snap.freshness : shellTelemetry.freshness);
  const freshnessBanner =
    !liveOffline && !pausedForSpeed && (!live || resolvedFreshness === "paused" || resolvedFreshness === "stale")
      ? !live || resolvedFreshness === "paused"
        ? { text: tr("实时刷新已暂停，当前显示为历史快照"), canResume: Boolean(onToggleLive) }
        : { text: tr("遥测数据已过期，正在重连…"), canResume: false }
      : null;

  const fleetOnline = snap ? (snap.fleetNodes ?? []).filter((n) => n.online).length : shellTelemetry.fleetOnline;
  const fleetTotal = snap ? (snap.fleetNodes ?? []).length : shellTelemetry.fleetTotal;
  const snapNas = snap ? mergeNasNodes(snap.spoke?.nas, snap.fleetNodes) : null;
  const nasOnline = snapNas ? snapNas.filter((n) => n.online).length : shellTelemetry.nasOnline;
  const nasTotal = snapNas ? snapNas.length : shellTelemetry.nasTotal;
  const k3sReady = snap ? (snap.spoke?.k3s?.readyNodes ?? 0) : shellTelemetry.k3sReady;
  const k3sTotal = snap ? (snap.spoke?.k3s?.nodeCount ?? 0) : shellTelemetry.k3sTotal;
  const pendingCandidates = snap
    ? (snap.spoke?.knowledge?.memfw?.pendingCandidates ?? 0)
    : shellTelemetry.pendingCandidates;

  return (
    <div
      className={`${compact ? "min-h-dvh" : "flex h-dvh flex-col overflow-hidden"} w-full ${
        mobileWhiteBg
          ? "bg-[var(--u5-canvas)]"
          : "bg-[var(--u5-m-bg)] md:bg-[var(--u5-canvas)]"
      }`}
    >
      {/* ==================== DESKTOP TOP BAR ==================== */}
      {!compact && (
        <DesktopTopBar
          snap={snap}
          tabs={tabs}
          activeTab={activeTab}
          onSelectTab={onSelectTab}
          onSelectModule={onSelectModule}
          onOpenEnergy={onOpenEnergy}
          onBrandReload={handleBrandReload}
          onOpenBrandConfig={() => setBrandModalOpen(true)}
          tempStr={tempStr}
          powerStr={powerStr}
          live={live}
          liveOffline={liveOffline}
          resolvedFreshness={resolvedFreshness}
          onToggleLive={onToggleLive}
          dark={dark}
          onToggleTheme={onToggleTheme}
          onSearchGo={onSearchGo}
        />
      )}

      {/* Offline Banner */}
      {liveOffline && (
        <div className="flex shrink-0 items-center justify-center gap-2 border-b border-[var(--u5-hairline)] bg-[var(--u5-warn-soft)] px-4 py-1.5 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-warn)]">
          <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--u5-warn)]" aria-hidden="true" />
          <span>{tr("与主路由的实时遥测暂时中断，正在自动重连...")}</span>
        </div>
      )}

      {/* Global Freshness Banner (Paused / Stale) */}
      {freshnessBanner && (
        <div
          role="status"
          className="flex shrink-0 items-center justify-center gap-2.5 border-b border-[var(--u5-hairline)] bg-[var(--u5-warn-soft)] px-4 py-1.5 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-warn)]"
        >
          <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--u5-warn)]" aria-hidden="true" />
          <span>{freshnessBanner.text}</span>
          {freshnessBanner.canResume && (
            <button
              type="button"
              onClick={onToggleLive}
              className="inline-flex items-center gap-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-0.5 text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)] shadow-[var(--u5-shadow-seg)] transition-transform duration-150 hover:bg-[var(--u5-hover)] active:scale-[0.97]"
            >
              <IconPlay size={10} variant="fill" />
              <span>{tr("恢复")}</span>
            </button>
          )}
        </div>
      )}

      {/* ==================== SHELL BODY (Desktop 50px Left Rail + Fluid Main Workspace) ==================== */}
      <div className={`flex w-full ${compact ? "min-h-dvh" : "min-h-0 flex-1 overflow-hidden"}`}>
        {!compact && (
          <DesktopRail
            activeModule={activeModule}
            routeTab={routeTab}
            onSelectModule={onSelectModule}
            fleetOnline={fleetOnline}
            fleetTotal={fleetTotal}
            nasOnline={nasOnline}
            nasTotal={nasTotal}
            k3sReady={k3sReady}
            k3sTotal={k3sTotal}
            pendingCandidates={pendingCandidates}
          />
        )}

        {compact ? (
          <main
            aria-label={tabs.find((tab) => tab.id === activeTab)?.label}
            className="u5-mobile-main min-w-0 flex-1 pt-[env(safe-area-inset-top)] pb-[calc(88px+env(safe-area-inset-bottom))]"
          >
            <GlobalSearch snap={snap} onGo={onSearchGo} headless />
            {statusBar}
            {children}
          </main>
        ) : (
          <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
            {statusBar}
            <main ref={mainRef} className="u5-main-scroll flex min-h-0 min-w-0 flex-1 flex-col">
              {children}
            </main>
          </div>
        )}
      </div>

      {/* ==================== MOBILE FLOATING COLLAPSIBLE 5-ICON BOTTOM DOCK ==================== */}
      {compact && (
        <nav className="u5-m-dock-wrap md:hidden" data-collapsed={dockCollapsed ? "true" : "false"}>
          <div
            role="tablist"
            data-glass-host=""
            className="u5-m-dock-pill"
            data-collapsed={dockCollapsed ? "true" : "false"}
            aria-label={tr("底部主导航")}
            onClick={() => {
              if (dockCollapsed) setDockCollapsed(false);
            }}
          >
            <DockGlass value={activeDockId} collapsed={dockCollapsed} />
            {MOBILE_DOCK_TABS.map((item) => {
              const Icon = item.icon;
              const on = activeDockId === item.id;
              const showBadge =
                resolvedUnreadAlarms > 0 && (dockCollapsed ? on : item.id === "console");
              return (
                <button
                  key={item.id}
                  type="button"
                  role="tab"
                  aria-selected={on}
                  onClick={(e) => {
                    if (dockCollapsed) {
                      e.stopPropagation();
                      setDockCollapsed(false);
                      return;
                    }
                    onSelectModule(item.id);
                  }}
                  className={`u5-m-dock-btn ${on ? "on" : ""}`}
                  aria-label={item.label}
                  title={item.label}
                  aria-current={on ? "page" : undefined}
                  aria-hidden={dockCollapsed && !on ? true : undefined}
                  tabIndex={dockCollapsed && !on ? -1 : 0}
                >
                  {on && <span aria-hidden="true" data-glass-highlight="" className="u5-m-dock-highlight" />}
                  {/* Keyed: the lens keeps a picture of each icon element. */}
                  <Icon key={on ? "on" : "off"} size={21} strokeWidth={1.9} variant={on ? "fill" : "outline"} />
                  {showBadge && <span className="u5-m-dock-badge" />}
                </button>
              );
            })}
          </div>
        </nav>
      )}
      {brandModalOpen && <BrandCustomizeModal onClose={() => setBrandModalOpen(false)} />}
    </div>
  );
}
