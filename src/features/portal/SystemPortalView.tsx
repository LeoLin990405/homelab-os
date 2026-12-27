import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchPortalApps,
  fetchTerminalHosts,
  type PortalAppItem,
  type TerminalHostItem,
} from "../../engine/api/controlPlaneApi";
import { safeLocalGet, safeLocalSet } from "../../lib/storage";
import { PortalTerminalPane } from "./PortalTerminalPane";
import { RemoteDesktopView } from "./RemoteDesktopView";

const PORTAL_STORAGE_KEY = "hl-portal-open-tabs-v1";
const DESKTOP_TAB_ID = "desktop:hub";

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

function groupDisplayName(raw: string): string {
  if (raw === "router") return tr("路由与网络");
  if (raw === "services") return tr("系统服务");
  if (raw === "other") return tr("其他系统");
  return raw;
}

function iconBadgeLabel(icon: string): string {
  switch (icon) {
    case "router":
      return "RT";
    case "nas":
      return "NAS";
    case "monitor":
      return "MON";
    case "k3s":
      return "K3S";
    default:
      return "WEB";
  }
}

function isTermTab(id: string): boolean {
  return id.startsWith("term:");
}

function termHostFromTab(id: string): string {
  return id.slice(5);
}

function PortalSidebar({
  apps,
  termHosts,
  loading,
  err,
  search,
  activeId,
  openIds,
  onSearchChange,
  onRefresh,
  onOpenWeb,
  onOpenTerm,
  onOpenDesktop,
}: {
  apps: PortalAppItem[];
  termHosts: TerminalHostItem[];
  loading: boolean;
  err: string;
  search: string;
  activeId: string | null;
  openIds: string[];
  onSearchChange: (v: string) => void;
  onRefresh: () => void;
  onOpenWeb: (id: string) => void;
  onOpenTerm: (hostId: string) => void;
  onOpenDesktop: () => void;
}) {
  const ql = search.trim().toLowerCase();

  const groupedApps = useMemo(() => {
    const groups = new Map<string, PortalAppItem[]>();
    for (const a of apps) {
      if (ql) {
        const hay = `${a.name} ${a.id} ${a.group} ${a.role || ""} ${a.host || ""}`.toLowerCase();
        if (!hay.includes(ql)) continue;
      }
      const gKey = groupDisplayName(a.group);
      const list = groups.get(gKey) ?? [];
      list.push(a);
      groups.set(gKey, list);
    }
    return Array.from(groups.entries());
  }, [apps, ql]);

  const groupedTerms = useMemo(() => {
    const groups = new Map<string, TerminalHostItem[]>();
    for (const h of termHosts) {
      if (ql) {
        const hay = `${h.name} ${h.id} ${h.group || ""} ${h.os || ""} ${h.role || ""}`.toLowerCase();
        if (!hay.includes(ql)) continue;
      }
      const gKey = h.group || tr("其他主机");
      const list = groups.get(gKey) ?? [];
      list.push(h);
      groups.set(gKey, list);
    }
    return Array.from(groups.entries());
  }, [termHosts, ql]);

  return (
    <aside className="flex w-[248px] shrink-0 flex-col border-r border-[var(--u5-hairline)] bg-[var(--u5-surface)]">
      <div className="flex flex-col gap-2 border-b border-[var(--u5-hairline)] p-3">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
            {tr("系统工作台")}
          </span>
          <button
            type="button"
            onClick={onRefresh}
            className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
          >
            {tr("刷新")}
          </button>
        </div>
        <input
          type="search"
          value={search}
          onChange={(e) => onSearchChange(e.target.value)}
          placeholder={tr("搜索网页 / SSH 终端 / 桌面…")}
          className="h-[28px] w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
        />
      </div>

      <div className="u5-pane-scroll flex-1 p-2">
        {err && (
          <div className="m-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] p-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {err}
          </div>
        )}

        {/* Remote Desktop Hub Entry */}
        <div className="mb-3">
          <div className="px-2 py-1 text-[length:var(--u5-fs-xs)] font-semibold uppercase tracking-wider text-[var(--u5-ink-3)]">
            {tr("远程桌面")}
          </div>
          <button
            type="button"
            onClick={onOpenDesktop}
            className={`u5-tactile flex w-full items-center gap-2 rounded-[var(--u5-r-xs)] px-2 py-1.5 text-left text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
              activeId === DESKTOP_TAB_ID
                ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                : "text-[var(--u5-ink)] hover:bg-[var(--u5-subtle)]"
            }`}
          >
            <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--u5-blue)]" />
            <span className="min-w-0 flex-1 truncate">{tr("CrossDesk 桌面中心")}</span>
            <span className="shrink-0 rounded-[4px] bg-[var(--u5-subtle)] px-1 py-0.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              GUI
            </span>
          </button>
        </div>

        {/* Passwordless SSH Terminal Hosts */}
        {groupedTerms.length > 0 && (
          <div className="mb-3">
            <div className="px-2 py-1 text-[length:var(--u5-fs-xs)] font-semibold uppercase tracking-wider text-[var(--u5-ink-3)]">
              {tr("免密终端")} ({termHosts.length})
            </div>
            {groupedTerms.map(([group, list]) => (
              <div key={`term-grp-${group}`} className="mb-1.5">
                <div className="px-2 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{group}</div>
                <div className="flex flex-col gap-0.5">
                  {list.map((h) => {
                    const tabId = `term:${h.id}`;
                    const isActive = activeId === tabId;
                    const isOpen = openIds.includes(tabId);
                    return (
                      <button
                        key={tabId}
                        type="button"
                        onClick={() => onOpenTerm(h.id)}
                        className={`u5-tactile flex w-full items-center gap-2 rounded-[var(--u5-r-xs)] px-2 py-1.5 text-left text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                          isActive
                            ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                            : "text-[var(--u5-ink)] hover:bg-[var(--u5-subtle)]"
                        }`}
                      >
                        <span
                          className={`h-2 w-2 shrink-0 rounded-full ${
                            h.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"
                          }`}
                        />
                        <span className="min-w-0 flex-1 truncate">{h.name}</span>
                        <span
                          className={`shrink-0 rounded-[4px] px-1 py-0.5 u5-mono text-[length:var(--u5-fs-xs)] ${
                            isOpen
                              ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                              : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                          }`}
                        >
                          SSH
                        </span>
                      </button>
                    );
                  })}
                </div>
              </div>
            ))}
          </div>
        )}

        {/* Web Consoles Directory */}
        <div>
          <div className="px-2 py-1 text-[length:var(--u5-fs-xs)] font-semibold uppercase tracking-wider text-[var(--u5-ink-3)]">
            {tr("全部系统网页")} ({apps.length})
          </div>
          {loading && apps.length === 0 && (
            <div className="px-2 py-4 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("正在发现局域网 Web 系统…")}
            </div>
          )}
          {groupedApps.map(([group, list]) => (
            <div key={group} className="mb-2.5">
              <div className="px-2 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {groupDisplayName(group)}
              </div>
              <div className="flex flex-col gap-0.5">
                {list.map((app) => {
                  const isActive = activeId === app.id;
                  const isOpen = openIds.includes(app.id);
                  const dotCls = app.online
                    ? "bg-[var(--u5-ok)]"
                    : app.powerMode === "on-demand"
                      ? "bg-[var(--u5-ink-3)]"
                      : "bg-[var(--u5-bad)]";
                  return (
                    <button
                      key={app.id}
                      type="button"
                      onClick={() => onOpenWeb(app.id)}
                      className={`u5-tactile flex w-full items-center gap-2 rounded-[var(--u5-r-xs)] px-2 py-1.5 text-left text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                        isActive
                          ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                          : "text-[var(--u5-ink)] hover:bg-[var(--u5-subtle)]"
                      }`}
                    >
                      <span className={`h-2 w-2 shrink-0 rounded-full ${dotCls}`} />
                      <span className="min-w-0 flex-1 truncate">{app.name}</span>
                      <span
                        className={`shrink-0 rounded-[4px] px-1 py-0.5 u5-mono text-[length:var(--u5-fs-xs)] ${
                          isOpen
                            ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                            : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                        }`}
                      >
                        {iconBadgeLabel(app.icon)}
                      </span>
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      </div>
    </aside>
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
    loading: boolean;
    err: string;
  }>({ apps: [], termHosts: [], loading: true, err: "" });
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
    Promise.allSettled([fetchPortalApps(), fetchTerminalHosts()])
      .then(([appsRes, termsRes]) => {
        const list = appsRes.status === "fulfilled" ? appsRes.value.apps ?? [] : [];
        const hosts = termsRes.status === "fulfilled" ? termsRes.value.hosts ?? [] : [];
        const errText =
          appsRes.status === "rejected"
            ? appsRes.reason instanceof Error
              ? appsRes.reason.message
              : tr("加载系统目录失败")
            : "";
        setCatalog({ apps: list, termHosts: hosts, loading: false, err: errText });
        const validWebIds = new Set(list.map((a) => a.id));
        const validTermIds = new Set(hosts.map((h) => `term:${h.id}`));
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
          const kept = prev.filter((id) => validWebIds.has(id) || validTermIds.has(id) || id === DESKTOP_TAB_ID);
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
          if (cur && (validWebIds.has(cur) || validTermIds.has(cur) || cur === DESKTOP_TAB_ID)) return cur;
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
    const webTabs = openIds.filter((id) => !isTermTab(id) && id !== DESKTOP_TAB_ID);
    if (webTabs.length > 0) {
      safeLocalSet(PORTAL_STORAGE_KEY, JSON.stringify(webTabs));
    }
  }, [openIds]);

  const appById = useMemo(() => new Map(catalog.apps.map((a) => [a.id, a])), [catalog.apps]);
  const termById = useMemo(() => new Map(catalog.termHosts.map((h) => [h.id, h])), [catalog.termHosts]);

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

  const openDesktopTab = useCallback(() => {
    setOpenIds((prev) => (prev.includes(DESKTOP_TAB_ID) ? prev : [...prev, DESKTOP_TAB_ID]));
    setActiveId(DESKTOP_TAB_ID);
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

  const activeApp = activeId && !isTermTab(activeId) && activeId !== DESKTOP_TAB_ID ? appById.get(activeId) ?? null : null;
  const getMode = (app: PortalAppItem): EmbedMode => tabPrefs.modes[app.id] ?? resolveDefaultMode(app);

  return (
    <div className="flex min-h-0 flex-1 overflow-hidden bg-[var(--u5-canvas)]">
      {sidebarOpen && (
        <PortalSidebar
          apps={catalog.apps}
          termHosts={catalog.termHosts}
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
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-1.5">
          <div className="flex min-w-0 flex-1 items-center gap-1 overflow-x-auto">
            <button
              type="button"
              onClick={() => setSidebarOpen((v) => !v)}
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
              if (id === DESKTOP_TAB_ID) {
                label = tr("远程桌面");
              } else if (isTermTab(id)) {
                const h = termById.get(termHostFromTab(id));
                if (!h) return null;
                label = h.name;
                prefix = "$ ";
                dotTone = h.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]";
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
                      if (id === DESKTOP_TAB_ID) openDesktopTab();
                      else if (isTermTab(id)) openTermTab(termHostFromTab(id));
                      else openWebTab(id);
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
                    onClick={() => closeTab(id)}
                    className="ml-0.5 rounded px-1 text-[var(--u5-ink-3)] hover:bg-[var(--u5-subtle)] hover:text-[var(--u5-ink)]"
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
                      onClick={() =>
                        setTabPrefs((prev) => ({
                          ...prev,
                          modes: { ...prev.modes, [activeApp.id]: m },
                        }))
                      }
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
                onClick={() =>
                  setTabPrefs((prev) => ({
                    ...prev,
                    seeds: { ...prev.seeds, [activeApp.id]: (prev.seeds[activeApp.id] ?? 0) + 1 },
                  }))
                }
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

        {/* Keep-Alive Unified Workspace Stage (Web + Terminal + Remote Desktop) */}
        <div className="relative flex-1 overflow-hidden bg-[var(--u5-canvas)]">
          {openIds.length === 0 ? (
            <div className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center">
              <div className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                {tr("在左侧选择任意系统、免密终端或远程桌面")}
              </div>
              <p className="max-w-md text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("支持飞牛 NAS、OpenWrt、K3s 网页控制台、免密 SSH 终端与 CrossDesk 桌面多标签保活切换。")}
              </p>
            </div>
          ) : (
            openIds.map((id) => {
              const isVisible = activeId === id;
              if (id === DESKTOP_TAB_ID) {
                return (
                  <div key={id} className={`h-full w-full ${isVisible ? "flex flex-col" : "hidden"}`}>
                    <RemoteDesktopView onOpenTerminal={openTermTab} />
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
                  className={`h-full w-full border-0 bg-white ${isVisible ? "block" : "hidden"}`}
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
