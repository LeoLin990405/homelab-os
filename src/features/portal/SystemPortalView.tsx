import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { fetchPortalApps, type PortalAppItem } from "../../engine/api/controlPlaneApi";
import { safeLocalGet, safeLocalSet } from "../../lib/storage";

const PORTAL_STORAGE_KEY = "hl-portal-open-tabs-v1";

type EmbedMode = "proxy" | "direct";

interface PortalViewProps {
  initialAppId?: string | null;
  onSelectAppId?: (appId: string | null) => void;
}

function isHTTPSBrowser(): boolean {
  return typeof window !== "undefined" && window.location.protocol === "https:";
}

function resolveDefaultMode(app: PortalAppItem): EmbedMode {
  // On HTTPS (e.g. Tailscale Serve), HTTP direct iframes are blocked by Mixed Content;
  // automatically use HomelabOS same-origin /embed/<id>/ proxy.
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

export function SystemPortalView({ initialAppId, onSelectAppId }: PortalViewProps) {
  const [apps, setApps] = useState<PortalAppItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState("");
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
  const [activeId, setActiveId] = useState<string | null>(initialAppId ?? null);
  const [tabPrefs, setTabPrefs] = useState<{ modes: Record<string, EmbedMode>; seeds: Record<string, number> }>({
    modes: {},
    seeds: {},
  });

  const loadCatalog = useCallback(() => {
    setLoading(true);
    setErr("");
    fetchPortalApps()
      .then((res) => {
        const list = res.apps ?? [];
        setApps(list);
        const validIds = new Set(list.map((a) => a.id));
        setOpenIds((prev) => {
          const kept = prev.filter((id) => validIds.has(id));
          if (initialAppId && validIds.has(initialAppId) && !kept.includes(initialAppId)) {
            return [...kept, initialAppId];
          }
          if (kept.length === 0 && list.length > 0) {
            const firstOnline = list.find((a) => a.online) ?? list[0];
            return [firstOnline.id];
          }
          return kept;
        });
        setActiveId((cur) => {
          if (initialAppId && validIds.has(initialAppId)) return initialAppId;
          if (cur && validIds.has(cur)) return cur;
          const firstOnline = list.find((a) => a.online) ?? list[0];
          return firstOnline ? firstOnline.id : null;
        });
      })
      .catch((e) => setErr(e instanceof Error ? e.message : tr("加载系统目录失败")))
      .finally(() => setLoading(false));
  }, [initialAppId]);

  useEffect(() => {
    loadCatalog();
  }, [loadCatalog]);

  useEffect(() => {
    if (!initialAppId || apps.length === 0) return;
    if (!apps.some((a) => a.id === initialAppId)) return;
    setOpenIds((prev) => (prev.includes(initialAppId) ? prev : [...prev, initialAppId]));
    setActiveId(initialAppId);
  }, [initialAppId, apps]);

  useEffect(() => {
    if (openIds.length > 0) {
      safeLocalSet(PORTAL_STORAGE_KEY, JSON.stringify(openIds));
    }
  }, [openIds]);

  const appById = useMemo(() => {
    const m = new Map<string, PortalAppItem>();
    for (const a of apps) m.set(a.id, a);
    return m;
  }, [apps]);

  const openTab = useCallback(
    (id: string) => {
      setOpenIds((prev) => (prev.includes(id) ? prev : [...prev, id]));
      setActiveId(id);
      onSelectAppId?.(id);
    },
    [onSelectAppId],
  );

  const closeTab = useCallback(
    (id: string) => {
      setOpenIds((prev) => {
        const next = prev.filter((x) => x !== id);
        if (activeId === id) {
          const fallback = next[next.length - 1] ?? null;
          setActiveId(fallback);
          onSelectAppId?.(fallback);
        }
        return next;
      });
    },
    [activeId, onSelectAppId],
  );

  const activeApp = activeId ? appById.get(activeId) ?? null : null;
  const getMode = (app: PortalAppItem): EmbedMode => tabPrefs.modes[app.id] ?? resolveDefaultMode(app);

  const groupedApps = useMemo(() => {
    const ql = search.trim().toLowerCase();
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
  }, [apps, search]);

  return (
    <div className="flex min-h-0 flex-1 overflow-hidden bg-[var(--u5-canvas)]">
      {/* Left Collapsible System Directory */}
      {sidebarOpen && (
        <aside className="flex w-[240px] shrink-0 flex-col border-r border-[var(--u5-hairline)] bg-[var(--u5-surface)]">
          <div className="flex flex-col gap-2 border-b border-[var(--u5-hairline)] p-3">
            <div className="flex items-center justify-between gap-2">
              <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                {tr("全部系统网页")} ({apps.length})
              </span>
              <button
                type="button"
                onClick={loadCatalog}
                className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
              >
                {tr("刷新")}
              </button>
            </div>
            <input
              type="search"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={tr("搜索飞牛 / LuCI / 监控…")}
              className="h-[28px] w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
            />
          </div>

          <div className="u5-pane-scroll flex-1 p-2">
            {loading && apps.length === 0 && (
              <div className="px-2 py-6 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("正在发现局域网 Web 系统…")}
              </div>
            )}
            {err && (
              <div className="m-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] p-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
                {err}
              </div>
            )}
            {groupedApps.map(([group, list]) => (
              <div key={group} className="mb-3">
                <div className="px-2 py-1 text-[length:var(--u5-fs-xs)] font-semibold uppercase tracking-wider text-[var(--u5-ink-3)]">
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
                        onClick={() => openTab(app.id)}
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
                            isOpen ? "bg-[var(--u5-blue)]/15 text-[var(--u5-blue)]" : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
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
        </aside>
      )}

      {/* Main Multi-Tab Keep-Alive Web Viewport */}
      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        {/* Browser-style Tab Strip + Active System Toolbar */}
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
              const app = appById.get(id);
              if (!app) return null;
              const on = activeId === id;
              return (
                <div
                  key={id}
                  className={`flex h-[28px] max-w-[200px] shrink-0 items-center gap-1.5 rounded-[var(--u5-r-xs)] border px-2 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                    on
                      ? "border-[var(--u5-blue)]/40 bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                      : "border-[var(--u5-hairline)] bg-[var(--u5-canvas)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                  }`}
                >
                  <button
                    type="button"
                    onClick={() => openTab(id)}
                    className="flex min-w-0 items-center gap-1.5 truncate"
                  >
                    <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${app.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]"}`} />
                    <span className="truncate">{app.name}</span>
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
                  const activeMode = getMode(activeApp);
                  const selected = activeMode === m;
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

        {/* Keep-Alive Iframe Stage (switching tabs preserves session & scroll) */}
        <div className="relative flex-1 overflow-hidden bg-[var(--u5-canvas)]">
          {openIds.length === 0 ? (
            <div className="flex h-full flex-col items-center justify-center gap-3 p-6 text-center">
              <div className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                {tr("在左侧选择任意系统，直接在工作台内切换使用")}
              </div>
              <p className="max-w-md text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("支持飞牛 NAS、OpenWrt LuCI、Gatus 监控与 K3s Web 控制台多标签保活切换，切走不掉登录态。")}
              </p>
            </div>
          ) : (
            openIds.map((id) => {
              const app = appById.get(id);
              if (!app) return null;
              const mode = getMode(app);
              const src = mode === "proxy" ? app.proxyPath : app.directUrl;
              const seed = tabPrefs.seeds[id] ?? 0;
              const isVisible = activeId === id;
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
