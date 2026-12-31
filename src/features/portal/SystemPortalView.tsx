import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchDesktopHosts,
  fetchPortalApps,
  fetchTerminalHosts,
  type DesktopHostItem,
  type PortalAppItem,
  type TerminalHostItem,
} from "../../engine/api/controlPlaneApi";
import { safeLocalGet, safeLocalSet } from "../../lib/storage";
import {
  ActionEmptyState,
  InstrumentPanel,
  InstrumentSkeleton,
  KpiMetricTile,
} from "../../components/v5/UniFiPrimitives";
import { DESKTOP_HUB_TAB_ID, PortalSidebar } from "./PortalSidebar";
import { PortalTerminalPane } from "./PortalTerminalPane";
import { RemoteDesktopView } from "./RemoteDesktopView";

const PORTAL_STORAGE_KEY = "hl-portal-open-tabs-v1";

type EmbedMode = "proxy" | "direct";

interface PortalViewProps {
  initialAppId?: string | null;
  initialTermHost?: string | null;
  onSelectAppId?: (appId: string | null) => void;
  onSelectTermHost?: (hostId: string | null) => void;
}

function isHTTPSBrowser(): boolean {
  return typeof window !== "undefined" && window.location.protocol === "https:";
}

function resolveDefaultMode(app: PortalAppItem): EmbedMode {
  if (isHTTPSBrowser() && app.directUrl.startsWith("http://")) {
    return "proxy";
  }
  return app.recommendedMode === "direct" ? "direct" : "proxy";
}

function isTermTab(id: string): boolean {
  return id.startsWith("term:");
}

function termHostFromTab(id: string): string {
  return id.slice(5);
}

function isDesktopTab(id: string): boolean {
  return id === DESKTOP_HUB_TAB_ID || id.startsWith("desktop:");
}

function desktopHostFromTab(id: string): string | null {
  if (id === DESKTOP_HUB_TAB_ID || !id.startsWith("desktop:")) return null;
  return id.slice(8);
}

function PortalTabBar({
  sidebarOpen,
  openIds,
  activeId,
  activeApp,
  appById,
  termById,
  desktopById,
  getMode,
  onToggleSidebar,
  onOpenWeb,
  onOpenTerm,
  onOpenDesktop,
  onCloseTab,
  onChangeMode,
  onReloadActive,
}: {
  sidebarOpen: boolean;
  openIds: string[];
  activeId: string | null;
  activeApp: PortalAppItem | null;
  appById: Map<string, PortalAppItem>;
  termById: Map<string, TerminalHostItem>;
  desktopById: Map<string, DesktopHostItem>;
  getMode: (app: PortalAppItem) => EmbedMode;
  onToggleSidebar: () => void;
  onOpenWeb: (id: string) => void;
  onOpenTerm: (hostId: string) => void;
  onOpenDesktop: (hostId?: string) => void;
  onCloseTab: (id: string) => void;
  onChangeMode: (appId: string, mode: EmbedMode) => void;
  onReloadActive: (appId: string) => void;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-1.5">
      <div className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
        <button
          type="button"
          onClick={onToggleSidebar}
          title={sidebarOpen ? tr("收起系统列表") : tr("展开系统列表")}
          className="u5-btn u5-btn-secondary h-[28px] shrink-0 px-2 text-[length:var(--u5-fs-xs)]"
        >
          {sidebarOpen ? tr("收起列表") : tr("系统列表")}
        </button>
        {openIds.map((id) => {
          const on = activeId === id;
          let label: string;
          let dotTone = "bg-[var(--u5-blue)]";
          let prefix = "";
          if (id === DESKTOP_HUB_TAB_ID) {
            label = tr("远程桌面");
          } else if (isDesktopTab(id)) {
            const hid = desktopHostFromTab(id);
            const d = hid ? desktopById.get(hid) : undefined;
            label = `${d?.name ?? hid ?? tr("远程桌面")} (GUI)`;
            dotTone = d?.online
              ? "bg-[var(--u5-ok)]"
              : d?.powerMode === "on-demand"
                ? "bg-[var(--u5-ink-3)]"
                : "bg-[var(--u5-blue)]";
          } else if (isTermTab(id)) {
            const h = termById.get(termHostFromTab(id));
            if (!h) return null;
            label = h.name;
            prefix = "$ ";
            dotTone = h.online
              ? "bg-[var(--u5-ok)]"
              : h.powerMode === "on-demand"
                ? "bg-[var(--u5-ink-3)]"
                : "bg-[var(--u5-bad)]";
          } else {
            const app = appById.get(id);
            if (!app) return null;
            label = app.name;
            dotTone = app.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]";
          }
          return (
            <div
              key={id}
              className={`flex h-[28px] max-w-[210px] shrink-0 items-center gap-1.5 rounded-[var(--u5-r-xs)] border px-2 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                on
                  ? "border-[var(--u5-blue)]/40 bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                  : "border-[var(--u5-hairline)] bg-[var(--u5-canvas)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
              }`}
            >
              <button
                type="button"
                onClick={() => {
                  if (id === DESKTOP_HUB_TAB_ID) onOpenDesktop();
                  else if (isDesktopTab(id)) onOpenDesktop(desktopHostFromTab(id) ?? undefined);
                  else if (isTermTab(id)) onOpenTerm(termHostFromTab(id));
                  else onOpenWeb(id);
                }}
                className="flex min-w-0 items-center gap-1.5 truncate"
              >
                <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${dotTone}`} />
                <span className="truncate">
                  {prefix}
                  {label}
                </span>
              </button>
              <button
                type="button"
                aria-label={tr("关闭标签")}
                onClick={() => onCloseTab(id)}
                className="ml-0.5 rounded-[var(--u5-r-xs)] px-1 text-[var(--u5-ink-3)] hover:bg-[var(--u5-subtle)] hover:text-[var(--u5-ink)]"
              >
                ×
              </button>
            </div>
          );
        })}
      </div>

      {activeApp && (
        <div className="flex shrink-0 items-center gap-1.5 text-[length:var(--u5-fs-xs)]">
          <div className="flex overflow-hidden rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)]">
            {(["proxy", "direct"] as const).map((m) => {
              const selected = getMode(activeApp) === m;
              return (
                <button
                  key={m}
                  type="button"
                  onClick={() => onChangeMode(activeApp.id, m)}
                  className={`px-2 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                    selected
                      ? "bg-[var(--u5-blue)] text-white"
                      : "bg-[var(--u5-canvas)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                  }`}
                >
                  {m === "proxy" ? tr("同源反代") : tr("局域网直连")}
                </button>
              );
            })}
          </div>
          <button
            type="button"
            onClick={() => onReloadActive(activeApp.id)}
            className="u5-btn u5-btn-secondary h-[28px] px-2 text-[length:var(--u5-fs-xs)]"
          >
            {tr("重载")}
          </button>
          <a
            href={activeApp.directUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="u5-btn u5-btn-secondary inline-flex h-[28px] items-center px-2 text-[length:var(--u5-fs-xs)]"
          >
            {tr("独立窗口")}
          </a>
        </div>
      )}
    </div>
  );
}

function PortalEmptyStage({
  apps,
  termHosts,
  desktopHosts,
  loading,
  err,
  sidebarOpen,
  onOpenSidebar,
  onRefresh,
  onQuickOpen,
}: {
  apps: PortalAppItem[];
  termHosts: TerminalHostItem[];
  desktopHosts: DesktopHostItem[];
  loading: boolean;
  err: string;
  sidebarOpen: boolean;
  onOpenSidebar: () => void;
  onRefresh: () => void;
  onQuickOpen: () => void;
}) {
  const onlineApps = apps.filter((a) => a.online).length;
  const onlineTerms = termHosts.filter((h) => h.online).length;
  const onlineDesktops = desktopHosts.filter((d) => d.online).length;
  const hasAnyTarget = apps.length > 0 || termHosts.length > 0 || desktopHosts.length > 0;

  return (
    <div className="u5-pane-scroll flex h-full items-center justify-center p-6">
      <div className="w-full max-w-[760px]">
        {loading ? (
          <InstrumentSkeleton lines={4} minHeightClass="min-h-[180px]" />
        ) : (
          <InstrumentPanel
            title={tr("统一系统与远控工作台")}
            subtitle={tr("支持飞牛 NAS、OpenWrt、K3s 网页控制台、免密 SSH 终端与 CrossDesk 桌面多标签保活切换")}
            tone={err ? "bad" : onlineApps + onlineTerms + onlineDesktops > 0 ? "ok" : "offline"}
            badge={tr("保活多标签舞台")}
            badgeTone="blue"
          >
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <KpiMetricTile
                label={tr("Web 控制台")}
                value={onlineApps}
                unit={`/ ${apps.length}`}
                tone={onlineApps > 0 ? "ok" : "offline"}
                detail={tr("支持同源反代与直连切换")}
              />
              <KpiMetricTile
                label={tr("免密 SSH 终端")}
                value={onlineTerms}
                unit={`/ ${termHosts.length}`}
                tone={onlineTerms > 0 ? "blue" : "offline"}
                detail={tr("Tailscale 免密直连通道")}
              />
              <KpiMetricTile
                label={tr("CrossDesk 桌面")}
                value={onlineDesktops}
                unit={`/ ${desktopHosts.length}`}
                tone={onlineDesktops > 0 ? "ok" : "offline"}
                detail={tr("双路 GUI 远控态势")}
              />
            </div>

            <ActionEmptyState
              title={err ? tr("加载系统目录失败") : tr("在左侧选择任意系统、免密终端或远程桌面")}
              detail={
                err
                  ? err
                  : tr("已打开的页面与终端会保持后台连接，切换标签不会丢失当前会话。")
              }
              actionLabel={
                err
                  ? tr("重新加载")
                  : !sidebarOpen
                    ? tr("展开系统列表")
                    : hasAnyTarget
                      ? tr("快速打开首选入口")
                      : tr("刷新目录")
              }
              onAction={
                err
                  ? onRefresh
                  : !sidebarOpen
                    ? onOpenSidebar
                    : hasAnyTarget
                      ? onQuickOpen
                      : onRefresh
              }
            />
          </InstrumentPanel>
        )}
      </div>
    </div>
  );
}

export function SystemPortalView({
  initialAppId,
  initialTermHost,
  onSelectAppId,
  onSelectTermHost,
}: PortalViewProps) {
  const [catalog, setCatalog] = useState<{
    apps: PortalAppItem[];
    termHosts: TerminalHostItem[];
    desktopHosts: DesktopHostItem[];
    loading: boolean;
    err: string;
  }>({ apps: [], termHosts: [], desktopHosts: [], loading: true, err: "" });
  const [search, setSearch] = useState("");
  const [sidebarOpen, setSidebarOpen] = useState(true);
  const [openIds, setOpenIds] = useState<string[]>(() => {
    try {
      const saved = safeLocalGet(PORTAL_STORAGE_KEY);
      if (saved) {
        const parsed = JSON.parse(saved);
        if (Array.isArray(parsed)) return parsed.filter((x): x is string => typeof x === "string").slice(0, 12);
      }
    } catch (err) {
      console.warn("Invalid portal tabs state", err);
    }
    return [];
  });
  const [activeId, setActiveId] = useState<string | null>(
    initialTermHost ? `term:${initialTermHost}` : initialAppId ?? null,
  );
  const [tabPrefs, setTabPrefs] = useState<{ modes: Record<string, EmbedMode>; seeds: Record<string, number> }>({
    modes: {},
    seeds: {},
  });

  const loadCatalog = useCallback(() => {
    setCatalog((prev) => ({ ...prev, loading: true, err: "" }));
    Promise.allSettled([fetchPortalApps(), fetchTerminalHosts(), fetchDesktopHosts()])
      .then(([appsRes, termsRes, deskRes]) => {
        const list = appsRes.status === "fulfilled" ? appsRes.value.apps ?? [] : [];
        const hosts = termsRes.status === "fulfilled" ? termsRes.value.hosts ?? [] : [];
        const desktops = deskRes.status === "fulfilled" ? deskRes.value.hosts ?? [] : [];
        const errText =
          appsRes.status === "rejected"
            ? appsRes.reason instanceof Error
              ? appsRes.reason.message
              : tr("加载系统目录失败")
            : "";
        setCatalog({ apps: list, termHosts: hosts, desktopHosts: desktops, loading: false, err: errText });
        const validWebIds = new Set(list.map((a) => a.id));
        const validTermIds = new Set(hosts.map((h) => `term:${h.id}`));
        const validDesktopIds = new Set([DESKTOP_HUB_TAB_ID, ...desktops.map((d) => `desktop:${d.id}`)]);
        const isKnownTab = (id: string) =>
          validWebIds.has(id) || validTermIds.has(id) || validDesktopIds.has(id);

        const resolvedTermTab =
          initialTermHost && initialTermHost !== "1"
            ? validTermIds.has(`term:${initialTermHost}`)
              ? `term:${initialTermHost}`
              : hosts[0]
                ? `term:${hosts[0].id}`
                : null
            : initialTermHost === "1" && hosts[0]
              ? `term:${hosts[0].id}`
              : null;

        setOpenIds((prev) => {
          const kept = prev.filter(isKnownTab);
          if (resolvedTermTab && !kept.includes(resolvedTermTab)) return [...kept, resolvedTermTab];
          if (initialAppId && validWebIds.has(initialAppId) && !kept.includes(initialAppId)) {
            return [...kept, initialAppId];
          }
          if (kept.length === 0 && list.length > 0) {
            const firstOnline = list.find((a) => a.online) ?? list[0];
            return [firstOnline.id];
          }
          return kept;
        });
        setActiveId((cur) => {
          if (resolvedTermTab) return resolvedTermTab;
          if (initialAppId && validWebIds.has(initialAppId)) return initialAppId;
          if (cur && isKnownTab(cur)) return cur;
          const firstOnline = list.find((a) => a.online) ?? list[0];
          return firstOnline ? firstOnline.id : hosts[0] ? `term:${hosts[0].id}` : null;
        });
      })
      .catch((e) => {
        setCatalog((prev) => ({
          ...prev,
          loading: false,
          err: e instanceof Error ? e.message : tr("加载系统目录失败"),
        }));
      });
  }, [initialAppId, initialTermHost]);

  useEffect(() => {
    loadCatalog();
  }, [loadCatalog]);

  useEffect(() => {
    if (!initialTermHost || catalog.termHosts.length === 0) return;
    const target =
      initialTermHost === "1"
        ? catalog.termHosts[0]?.id
        : catalog.termHosts.find((h) => h.id.toLowerCase() === initialTermHost.toLowerCase())?.id ??
          catalog.termHosts[0]?.id;
    if (!target) return;
    const tabId = `term:${target}`;
    setOpenIds((prev) => (prev.includes(tabId) ? prev : [...prev, tabId]));
    setActiveId(tabId);
  }, [initialTermHost, catalog.termHosts]);

  useEffect(() => {
    if (!initialAppId || catalog.apps.length === 0) return;
    if (!catalog.apps.some((a) => a.id === initialAppId)) return;
    setOpenIds((prev) => (prev.includes(initialAppId) ? prev : [...prev, initialAppId]));
    setActiveId(initialAppId);
  }, [initialAppId, catalog.apps]);

  useEffect(() => {
    const webTabs = openIds.filter((id) => !isTermTab(id) && !isDesktopTab(id));
    if (webTabs.length > 0) {
      safeLocalSet(PORTAL_STORAGE_KEY, JSON.stringify(webTabs));
    }
  }, [openIds]);

  const appById = useMemo(() => new Map(catalog.apps.map((a) => [a.id, a])), [catalog.apps]);
  const termById = useMemo(() => new Map(catalog.termHosts.map((h) => [h.id, h])), [catalog.termHosts]);
  const desktopById = useMemo(
    () => new Map(catalog.desktopHosts.map((d) => [d.id, d])),
    [catalog.desktopHosts],
  );

  const openWebTab = useCallback(
    (id: string) => {
      setOpenIds((prev) => (prev.includes(id) ? prev : [...prev, id]));
      setActiveId(id);
      onSelectAppId?.(id);
    },
    [onSelectAppId],
  );

  const openTermTab = useCallback(
    (hostId: string) => {
      const tabId = `term:${hostId}`;
      setOpenIds((prev) => (prev.includes(tabId) ? prev : [...prev, tabId]));
      setActiveId(tabId);
      onSelectTermHost?.(hostId);
    },
    [onSelectTermHost],
  );

  const openDesktopTab = useCallback((hostId?: string) => {
    const tabId = hostId ? `desktop:${hostId}` : DESKTOP_HUB_TAB_ID;
    setOpenIds((prev) => (prev.includes(tabId) ? prev : [...prev, tabId]));
    setActiveId(tabId);
  }, []);

  const closeTab = useCallback(
    (id: string) => {
      setOpenIds((prev) => {
        const next = prev.filter((x) => x !== id);
        if (activeId === id) {
          const fallback = next[next.length - 1] ?? null;
          setActiveId(fallback);
          if (!fallback) onSelectAppId?.(null);
        }
        return next;
      });
    },
    [activeId, onSelectAppId],
  );

  const handleQuickOpen = useCallback(() => {
    const firstApp = catalog.apps.find((a) => a.online) ?? catalog.apps[0];
    if (firstApp) {
      openWebTab(firstApp.id);
      return;
    }
    const firstTerm = catalog.termHosts.find((h) => h.online) ?? catalog.termHosts[0];
    if (firstTerm) {
      openTermTab(firstTerm.id);
      return;
    }
    if (catalog.desktopHosts.length > 0) openDesktopTab();
  }, [catalog.apps, catalog.termHosts, catalog.desktopHosts, openWebTab, openTermTab, openDesktopTab]);

  const activeApp =
    activeId && !isTermTab(activeId) && !isDesktopTab(activeId) ? appById.get(activeId) ?? null : null;
  const getMode = (app: PortalAppItem): EmbedMode => tabPrefs.modes[app.id] ?? resolveDefaultMode(app);

  return (
    <div className="flex min-h-0 flex-1 overflow-hidden bg-[var(--u5-canvas)]">
      {sidebarOpen && (
        <PortalSidebar
          apps={catalog.apps}
          termHosts={catalog.termHosts}
          desktopHosts={catalog.desktopHosts}
          loading={catalog.loading}
          err={catalog.err}
          search={search}
          activeId={activeId}
          openIds={openIds}
          onSearchChange={setSearch}
          onRefresh={loadCatalog}
          onOpenWeb={openWebTab}
          onOpenTerm={openTermTab}
          onOpenDesktop={openDesktopTab}
        />
      )}

      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <PortalTabBar
          sidebarOpen={sidebarOpen}
          openIds={openIds}
          activeId={activeId}
          activeApp={activeApp}
          appById={appById}
          termById={termById}
          desktopById={desktopById}
          getMode={getMode}
          onToggleSidebar={() => setSidebarOpen((v) => !v)}
          onOpenWeb={openWebTab}
          onOpenTerm={openTermTab}
          onOpenDesktop={openDesktopTab}
          onCloseTab={closeTab}
          onChangeMode={(appId, mode) =>
            setTabPrefs((prev) => ({
              ...prev,
              modes: { ...prev.modes, [appId]: mode },
            }))
          }
          onReloadActive={(appId) =>
            setTabPrefs((prev) => ({
              ...prev,
              seeds: { ...prev.seeds, [appId]: (prev.seeds[appId] ?? 0) + 1 },
            }))
          }
        />

        <div className="relative flex-1 overflow-hidden bg-[var(--u5-canvas)]">
          {openIds.length === 0 ? (
            <PortalEmptyStage
              apps={catalog.apps}
              termHosts={catalog.termHosts}
              desktopHosts={catalog.desktopHosts}
              loading={catalog.loading}
              err={catalog.err}
              sidebarOpen={sidebarOpen}
              onOpenSidebar={() => setSidebarOpen(true)}
              onRefresh={loadCatalog}
              onQuickOpen={handleQuickOpen}
            />
          ) : (
            openIds.map((id) => {
              const isVisible = activeId === id;
              if (isDesktopTab(id)) {
                return (
                  <div key={id} className={`h-full w-full ${isVisible ? "flex flex-col" : "hidden"}`}>
                    <RemoteDesktopView
                      focusHostId={desktopHostFromTab(id)}
                      onShowAll={() => openDesktopTab()}
                      onOpenTerminal={openTermTab}
                    />
                  </div>
                );
              }
              if (isTermTab(id)) {
                const h = termById.get(termHostFromTab(id));
                if (!h) return null;
                return (
                  <div key={id} className={`h-full w-full ${isVisible ? "flex flex-col" : "hidden"}`}>
                    <PortalTerminalPane host={h} />
                  </div>
                );
              }
              const app = appById.get(id);
              if (!app) return null;
              const mode = getMode(app);
              const src = mode === "proxy" ? app.proxyPath : app.directUrl;
              const seed = tabPrefs.seeds[id] ?? 0;
              return (
                <iframe
                  key={`${id}:${mode}:${seed}`}
                  title={app.name}
                  src={src}
                  className={`h-full w-full border-0 bg-[var(--u5-surface)] ${isVisible ? "block" : "hidden"}`}
                  allow="clipboard-read; clipboard-write; fullscreen"
                />
              );
            })
          )}
        </div>
      </div>
    </div>
  );
}
