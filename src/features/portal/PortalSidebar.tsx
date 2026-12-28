import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type {
  DesktopHostItem,
  PortalAppItem,
  TerminalHostItem,
} from "../../engine/api/controlPlaneApi";
import {
  buildUnifiedPortalGroups,
  type PortalEntryAction,
  type PortalKindFilter,
  type PortalMachineItem,
} from "./portalSidebarHelpers";

export const DESKTOP_HUB_TAB_ID = "desktop:hub";

function statusDotClass(online: boolean, powerMode?: string): string {
  if (online) return "bg-[var(--u5-ok)]";
  if (powerMode === "on-demand") return "bg-[var(--u5-ink-3)]";
  return "bg-[var(--u5-bad)]";
}

function entryBadgeClass(badge: PortalEntryAction["badge"], isActive: boolean, isOpen: boolean): string {
  if (isActive || isOpen) {
    return "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]";
  }
  if (badge === "GUI") {
    return "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
  }
  return "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]";
}

function translateGroupLabel(groupKey: string): string {
  switch (groupKey) {
    case "路由与网络":
      return tr("路由与网络");
    case "NAS 与存储":
      return tr("NAS 与存储");
    case "桌面与分身":
      return tr("桌面与分身");
    case "K3s 集群":
      return tr("K3s 集群");
    case "智能家居与能耗":
      return tr("智能家居与能耗");
    case "云端 VPS":
      return tr("云端 VPS");
    case "系统服务":
      return tr("系统服务");
    case "其他系统":
      return tr("其他系统");
    default:
      return groupKey;
  }
}

function translateEntryLabel(label: string): string {
  switch (label) {
    case "LuCI 控制台":
      return tr("LuCI 控制台");
    case "Web 控制台":
      return tr("Web 控制台");
    case "CrossDesk 桌面":
      return tr("CrossDesk 桌面");
    case "远程桌面":
      return tr("远程桌面");
    case "免密终端":
      return tr("免密终端");
    default:
      return label;
  }
}

function MachineSidebarBlock({
  machine,
  activeId,
  openIds,
  expanded,
  onToggleExpand,
  onSelectEntry,
}: {
  machine: PortalMachineItem;
  activeId: string | null;
  openIds: string[];
  expanded: boolean;
  onToggleExpand: () => void;
  onSelectEntry: (entry: PortalEntryAction) => void;
}) {
  const dotCls = statusDotClass(machine.online, machine.powerMode);

  if (machine.entries.length === 1) {
    const entry = machine.entries[0];
    const isActive = activeId === entry.tabId;
    const isOpen = openIds.includes(entry.tabId);
    return (
      <button
        type="button"
        onClick={() => onSelectEntry(entry)}
        className={`u5-tactile flex w-full items-center gap-2 rounded-[var(--u5-r-xs)] px-2 py-1.5 text-left text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
          isActive
            ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
            : "text-[var(--u5-ink)] hover:bg-[var(--u5-subtle)]"
        }`}
      >
        <span className={`h-2 w-2 shrink-0 rounded-full ${dotCls}`} />
        <span className="min-w-0 flex-1 truncate">{machine.name}</span>
        <span
          className={`shrink-0 rounded-[4px] px-1.5 py-0.5 u5-mono text-[length:var(--u5-fs-xs)] ${entryBadgeClass(
            entry.badge,
            isActive,
            isOpen,
          )}`}
        >
          {entry.badge}
        </span>
      </button>
    );
  }

  const hasActiveChild = machine.entries.some((e) => e.tabId === activeId);
  const hasOpenChild = machine.entries.some((e) => openIds.includes(e.tabId));
  const badgeSummary = Array.from(new Set(machine.entries.map((e) => e.badge))).join(" / ");

  return (
    <div
      className={`rounded-[var(--u5-r-xs)] transition-colors ${
        expanded && hasActiveChild ? "bg-[var(--u5-canvas)] pb-1" : ""
      }`}
    >
      <button
        type="button"
        aria-expanded={expanded}
        title={`${machine.name} (${badgeSummary})`}
        onClick={onToggleExpand}
        className={`u5-tactile flex w-full items-center gap-2 rounded-[var(--u5-r-xs)] px-2 py-1.5 text-left text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
          !expanded && hasActiveChild
            ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
            : "text-[var(--u5-ink)] hover:bg-[var(--u5-subtle)]"
        }`}
      >
        <span className={`h-2 w-2 shrink-0 rounded-full ${dotCls}`} />
        <span className="min-w-0 flex-1 truncate">{machine.name}</span>
        <span
          className={`shrink-0 rounded-[4px] px-1.5 py-0.5 u5-mono text-[length:var(--u5-fs-xs)] ${
            hasActiveChild || hasOpenChild
              ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
              : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
          }`}
        >
          {machine.entries.length} {expanded ? "▾" : "▸"}
        </span>
      </button>
      {expanded && (
        <div className="ml-[11px] mt-0.5 flex flex-col gap-0.5 border-l border-[var(--u5-hairline)] pl-2.5 pr-1">
          {machine.entries.map((entry) => {
            const isActive = activeId === entry.tabId;
            const isOpen = openIds.includes(entry.tabId);
            return (
              <button
                key={entry.tabId}
                type="button"
                onClick={() => onSelectEntry(entry)}
                className={`u5-tactile flex w-full items-center justify-between gap-2 rounded-[var(--u5-r-xs)] px-2 py-1 text-left text-[length:var(--u5-fs-xs)] transition-colors ${
                  isActive
                    ? "bg-[var(--u5-blue-soft)] font-medium text-[var(--u5-blue)]"
                    : "text-[var(--u5-ink-2)] hover:bg-[var(--u5-subtle)] hover:text-[var(--u5-ink)]"
                }`}
              >
                <span className="min-w-0 flex-1 truncate">{translateEntryLabel(entry.label)}</span>
                <span
                  className={`shrink-0 rounded-[4px] px-1.5 py-0.5 u5-mono text-[length:var(--u5-fs-xs)] ${entryBadgeClass(
                    entry.badge,
                    isActive,
                    isOpen,
                  )}`}
                >
                  {entry.badge}
                </span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

export function PortalSidebar({
  apps,
  termHosts,
  desktopHosts,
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
  desktopHosts: DesktopHostItem[];
  loading: boolean;
  err: string;
  search: string;
  activeId: string | null;
  openIds: string[];
  onSearchChange: (v: string) => void;
  onRefresh: () => void;
  onOpenWeb: (id: string) => void;
  onOpenTerm: (hostId: string) => void;
  onOpenDesktop: (hostId?: string) => void;
}) {
  const [kindFilter, setKindFilter] = useState<PortalKindFilter>("all");
  const [collapsedGroups, setCollapsedGroups] = useState<Record<string, boolean>>({});
  const [machineOpen, setMachineOpen] = useState<Record<string, boolean>>({});

  const groups = useMemo(
    () =>
      buildUnifiedPortalGroups({
        apps,
        termHosts,
        desktopHosts,
        search,
        kindFilter,
      }),
    [apps, termHosts, desktopHosts, search, kindFilter],
  );

  const multiEntryKeys = useMemo(
    () =>
      groups.flatMap((g) => g.machines.filter((m) => m.entries.length > 1).map((m) => m.key)),
    [groups],
  );

  const isMachineExpanded = (m: PortalMachineItem): boolean => {
    if (search.trim() || kindFilter !== "all") return true;
    const explicit = machineOpen[m.key];
    if (typeof explicit === "boolean") return explicit;
    return m.entries.some((e) => e.tabId === activeId);
  };

  const anyExpanded = multiEntryKeys.some((k) => {
    const explicit = machineOpen[k];
    if (typeof explicit === "boolean") return explicit;
    return groups.some((g) =>
      g.machines.some((m) => m.key === k && m.entries.some((e) => e.tabId === activeId)),
    );
  });

  const handleSelectEntry = (entry: PortalEntryAction) => {
    if (entry.kind === "web") onOpenWeb(entry.targetId);
    else if (entry.kind === "ssh") onOpenTerm(entry.targetId);
    else onOpenDesktop(entry.targetId);
  };

  const toggleGroup = (groupKey: string) => {
    setCollapsedGroups((prev) => ({ ...prev, [groupKey]: !prev[groupKey] }));
  };

  const toggleMachine = (m: PortalMachineItem) => {
    const cur = isMachineExpanded(m);
    setMachineOpen((prev) => ({ ...prev, [m.key]: !cur }));
  };

  const toggleAllMachines = () => {
    const nextVal = !anyExpanded;
    const next: Record<string, boolean> = {};
    for (const k of multiEntryKeys) next[k] = nextVal;
    setMachineOpen(next);
  };

  return (
    <aside className="flex w-[260px] shrink-0 flex-col border-r border-[var(--u5-hairline)] bg-[var(--u5-surface)]">
      <div className="flex flex-col gap-2 border-b border-[var(--u5-hairline)] p-3">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
            {tr("系统工作台")}
          </span>
          <div className="flex items-center gap-2.5">
            {multiEntryKeys.length > 0 && (
              <button
                type="button"
                onClick={toggleAllMachines}
                className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] hover:text-[var(--u5-blue)]"
              >
                {anyExpanded ? tr("全部折叠") : tr("全部展开")}
              </button>
            )}
            <button
              type="button"
              onClick={onRefresh}
              className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
            >
              {tr("刷新")}
            </button>
          </div>
        </div>
        <input
          type="search"
          value={search}
          onChange={(e) => onSearchChange(e.target.value)}
          placeholder={tr("搜索机器 / WEB / GUI / SSH…")}
          className="h-[28px] w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
        />
        <div className="grid grid-cols-4 gap-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-canvas)] p-0.5">
          {(
            [
              { id: "all", label: tr("全部") },
              { id: "web", label: "WEB" },
              { id: "gui", label: "GUI" },
              { id: "ssh", label: "SSH" },
            ] as const
          ).map((tab) => {
            const on = kindFilter === tab.id;
            return (
              <button
                key={tab.id}
                type="button"
                onClick={() => setKindFilter(tab.id)}
                className={`rounded-[4px] py-1 text-center u5-mono text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                  on
                    ? "bg-[var(--u5-surface)] text-[var(--u5-blue)] shadow-xs"
                    : "text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {tab.label}
              </button>
            );
          })}
        </div>
      </div>

      <div className="u5-pane-scroll flex-1 p-2">
        {err && (
          <div className="m-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] p-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {err}
          </div>
        )}

        {loading && groups.length === 0 ? (
          <div className="px-2 py-6 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("正在发现局域网主机与系统入口…")}
          </div>
        ) : groups.length === 0 ? (
          <div className="px-2 py-6 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("没有匹配的机器或入口")}
          </div>
        ) : (
          groups.map((grp) => {
            const isCollapsed = Boolean(collapsedGroups[grp.groupKey]) && !search.trim();
            return (
              <div key={grp.groupKey} className="mb-3">
                <button
                  type="button"
                  onClick={() => toggleGroup(grp.groupKey)}
                  className="flex w-full items-center justify-between gap-2 rounded-[var(--u5-r-xs)] px-2 py-1 text-left text-[length:var(--u5-fs-xs)] font-semibold uppercase tracking-wider text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
                >
                  <span className="truncate">{translateGroupLabel(grp.groupKey)}</span>
                  <span className="shrink-0 u5-mono">
                    {grp.machines.length} {isCollapsed ? "▸" : "▾"}
                  </span>
                </button>
                {!isCollapsed && (
                  <div className="mt-0.5 flex flex-col gap-0.5">
                    {grp.machines.map((m) => (
                      <MachineSidebarBlock
                        key={m.key}
                        machine={m}
                        activeId={activeId}
                        openIds={openIds}
                        expanded={isMachineExpanded(m)}
                        onToggleExpand={() => toggleMachine(m)}
                        onSelectEntry={handleSelectEntry}
                      />
                    ))}
                  </div>
                )}
              </div>
            );
          })
        )}
      </div>

      <div className="border-t border-[var(--u5-hairline)] p-2">
        <button
          type="button"
          onClick={() => onOpenDesktop()}
          className={`u5-tactile flex w-full items-center gap-2 rounded-[var(--u5-r-xs)] px-2 py-1.5 text-left text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
            activeId === DESKTOP_HUB_TAB_ID
              ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
              : "text-[var(--u5-ink-2)] hover:bg-[var(--u5-subtle)] hover:text-[var(--u5-ink)]"
          }`}
        >
          <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--u5-blue)]" />
          <span className="min-w-0 flex-1 truncate">{tr("CrossDesk 全部桌面")}</span>
          <span className="shrink-0 rounded-[4px] bg-[var(--u5-subtle)] px-1.5 py-0.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {desktopHosts.length}
          </span>
        </button>
      </div>
    </aside>
  );
}
