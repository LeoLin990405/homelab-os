import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchHomeTopology,
  type HomeTopoNode,
  type HomeTopologyResponse,
} from "../../engine/api/controlPlaneApi";

function kindBadgeLabel(kind: string): string {
  switch (kind) {
    case "internet":
      return "WAN";
    case "modem":
      return tr("光猫");
    case "router":
      return tr("路由");
    case "ap":
      return "AP";
    case "switch":
      return tr("交换");
    case "nas":
      return "NAS";
    case "server":
      return tr("集群");
    case "desktop":
      return tr("桌面");
    case "phone":
      return tr("终端");
    case "vps":
      return "VPS";
    default:
      return tr("分组");
  }
}

function displayTopoName(node: HomeTopoNode): string {
  if (node.id === "internet") return tr("公网出口 (WAN)");
  if (node.id === "group-wired-backbone") return tr("有线骨干与交换机");
  if (node.id === "group-cloud-egress") return tr("云端节点与代理出口");
  return node.name;
}

function nodeMatchesQuery(node: HomeTopoNode, q: string): boolean {
  const hay = `${displayTopoName(node)} ${node.name} ${node.id} ${node.role || ""} ${node.host || ""} ${node.group || ""} ${node.kind}`.toLowerCase();
  if (hay.includes(q)) return true;
  return (node.children ?? []).some((c) => nodeMatchesQuery(c, q));
}

function countTreeNodes(node: HomeTopoNode): { total: number; online: number } {
  let total = node.kind === "group" || node.kind === "internet" ? 0 : 1;
  let online = total === 1 && node.online ? 1 : 0;
  for (const child of node.children ?? []) {
    const sub = countTreeNodes(child);
    total += sub.total;
    online += sub.online;
  }
  return { total, online };
}

function collectBranchIds(node: HomeTopoNode, depth: number, out: string[]) {
  if ((node.children?.length ?? 0) > 0 && depth >= 2) {
    out.push(node.id);
  }
  for (const child of node.children ?? []) {
    collectBranchIds(child, depth + 1, out);
  }
}

function TopoTreeNode({
  node,
  depth,
  query,
  collapsed,
  onToggleCollapse,
  onSelectMachine,
  onOpenTerminal,
}: {
  node: HomeTopoNode;
  depth: number;
  query: string;
  collapsed: Record<string, boolean>;
  onToggleCollapse: (id: string) => void;
  onSelectMachine?: (id: string) => void;
  onOpenTerminal?: (hostId: string) => void;
}) {
  const children = useMemo(() => {
    const raw = node.children ?? [];
    if (!query) return raw;
    return raw.filter((c) => nodeMatchesQuery(c, query));
  }, [node.children, query]);

  const hasChildren = (node.children?.length ?? 0) > 0;
  const isCollapsed = !query && Boolean(collapsed[node.id]);
  const dotCls = node.online
    ? "bg-[var(--u5-ok)]"
    : node.standby
      ? "bg-[var(--u5-offline)]"
      : "bg-[var(--u5-bad)]";
  const canOpenMachine = Boolean(node.machineId && onSelectMachine);
  const termHostId = node.machineId || node.id;
  const canOpenTerm = Boolean(node.hasTerminal === true && onOpenTerminal && node.online);
  const label = displayTopoName(node);
  const nicCount = node.interfaceCount ?? node.interfaces?.length ?? 0;
  const nicTitle = (node.interfaces ?? [])
    .map((i) => `${i.label}${i.ip ? ` (${i.ip})` : ""}`)
    .join(" / ");

  return (
    <div className="flex flex-col">
      <div
        className={`flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2 text-[length:var(--u5-fs-xs)] transition-colors hover:border-[var(--u5-border-strong)] ${
          depth === 0 ? "border-l-2 border-l-[var(--u5-blue)]" : ""
        }`}
      >
        <div className="flex min-w-0 items-center gap-2">
          {hasChildren ? (
            <button
              type="button"
              onClick={() => onToggleCollapse(node.id)}
              aria-label={isCollapsed ? tr("展开分支") : tr("折叠分支")}
              className="u5-tactile flex h-5 w-5 shrink-0 items-center justify-center rounded-[4px] bg-[var(--u5-subtle)] u5-mono text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)]"
            >
              {isCollapsed ? "+" : "−"}
            </button>
          ) : (
            <span className="w-5 shrink-0" />
          )}

          <span className={`h-2 w-2 shrink-0 rounded-full ${dotCls}`} />
          <span className="u5-mono u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
            {kindBadgeLabel(node.kind)}
          </span>

          {canOpenMachine ? (
            <button
              type="button"
              onClick={() => onSelectMachine!(node.machineId!)}
              className="truncate text-left text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)] hover:text-[var(--u5-blue)] hover:underline"
            >
              {label}
            </button>
          ) : (
            <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {label}
            </span>
          )}

          {node.role && (
            <span className="hidden truncate text-[var(--u5-ink-3)] sm:inline">{node.role}</span>
          )}
          {hasChildren && (
            <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">({node.children!.length})</span>
          )}
        </div>

        <div className="flex shrink-0 flex-wrap items-center gap-2 u5-mono">
          {node.host && <span className="text-[var(--u5-ink-3)]">{node.host}</span>}
          {nicCount >= 2 && (
            <span
              title={nicTitle || undefined}
              className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]"
            >
              {tr("{0} 网口", nicCount)}
            </span>
          )}
          {typeof node.latencyMs === "number" && node.online && (
            <span className="text-[var(--u5-ok)]">{Math.round(node.latencyMs)}ms</span>
          )}
          {typeof node.load1 === "number" && (
            <span className="text-[var(--u5-ink-2)]">L {node.load1.toFixed(2)}</span>
          )}
          {typeof node.memPct === "number" && (
            <span className="text-[var(--u5-ink-2)]">RAM {Math.round(node.memPct)}%</span>
          )}
          {typeof node.tempC === "number" && node.tempC > 0 && (
            <span className={node.tempC >= 75 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}>
              {Math.round(node.tempC)}°C
            </span>
          )}
          {node.standby && (
            <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
              {tr("按需休眠")}
            </span>
          )}
          {canOpenTerm && (
            <button
              type="button"
              onClick={() => onOpenTerminal!(termHostId)}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
            >
              {tr("终端")}
            </button>
          )}
        </div>
      </div>

      {!isCollapsed && children.length > 0 && (
        <div className="ml-3.5 mt-1.5 flex flex-col gap-1.5 border-l border-[var(--u5-hairline)] pl-4">
          {children.map((child) => (
            <TopoTreeNode
              key={child.id}
              node={child}
              depth={depth + 1}
              query={query}
              collapsed={collapsed}
              onToggleCollapse={onToggleCollapse}
              onSelectMachine={onSelectMachine}
              onOpenTerminal={onOpenTerminal}
            />
          ))}
        </div>
      )}
    </div>
  );
}

export function HomeFullTopologyView({
  externalData,
  externalLoading,
  externalErr,
  externalQuery,
  onExternalRefresh,
  onSelectMachine,
  onOpenTerminal,
}: {
  externalData?: HomeTopologyResponse | null;
  externalLoading?: boolean;
  externalErr?: string;
  externalQuery?: string;
  onExternalRefresh?: () => void;
  onSelectMachine?: (id: string) => void;
  onOpenTerminal?: (hostId: string) => void;
}) {
  const managed = externalData !== undefined || onExternalRefresh !== undefined;
  const [localData, setLocalData] = useState<HomeTopologyResponse | null>(null);
  const [localLoading, setLocalLoading] = useState(!managed);
  const [localErr, setLocalErr] = useState("");
  const [localQuery, setLocalQuery] = useState("");
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});

  const loadTopo = useCallback(() => {
    if (onExternalRefresh) {
      onExternalRefresh();
      return;
    }
    setLocalLoading(true);
    setLocalErr("");
    fetchHomeTopology()
      .then((res) => setLocalData(res))
      .catch((e) => setLocalErr(e instanceof Error ? e.message : tr("加载全家全景拓扑失败")))
      .finally(() => setLocalLoading(false));
  }, [onExternalRefresh]);

  useEffect(() => {
    if (!managed) loadTopo();
  }, [managed, loadTopo]);

  const data = managed ? (externalData ?? null) : localData;
  const loading = managed ? Boolean(externalLoading) : localLoading;
  const err = managed ? (externalErr ?? "") : localErr;
  const query = externalQuery !== undefined ? externalQuery : localQuery;

  const root = data?.root ?? data?.tree ?? null;
  const counts = useMemo(() => (root ? countTreeNodes(root) : { total: 0, online: 0 }), [root]);
  const q = query.trim().toLowerCase();

  const toggleCollapse = useCallback((id: string) => {
    setCollapsed((prev) => ({ ...prev, [id]: !prev[id] }));
  }, []);

  const collapseDeep = () => {
    if (!root) return;
    const ids: string[] = [];
    collectBranchIds(root, 0, ids);
    const next: Record<string, boolean> = {};
    for (const id of ids) next[id] = true;
    setCollapsed(next);
  };

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-3 border-b border-[var(--u5-hairline)] pb-4">
          <div className="flex flex-col gap-1">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
                {tr("全家全景多路由拓扑")}
              </h1>
              {counts.total > 0 && (
                <span className="u5-mono u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
                  {tr("{0}/{1} 在线", counts.online, counts.total)}
                </span>
              )}
            </div>
            <p className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("覆盖主光猫、多路由层级、FTTR/无线 AP、多网口机器与二级路由下游终端；点击机器名直达状态页")}
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            {externalQuery === undefined && (
              <input
                type="search"
                value={localQuery}
                onChange={(e) => setLocalQuery(e.target.value)}
                placeholder={tr("筛选路由 / 机器 / IP…")}
                className="h-[28px] w-[180px] rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
              />
            )}
            <button
              type="button"
              onClick={() => setCollapsed({})}
              className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {tr("全部展开")}
            </button>
            <button
              type="button"
              onClick={collapseDeep}
              className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {tr("折叠分支")}
            </button>
            <button
              type="button"
              disabled={loading}
              onClick={loadTopo}
              className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {loading ? tr("加载中…") : tr("刷新全景拓扑")}
            </button>
          </div>
        </header>

        {err && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {err}
          </div>
        )}

        {root ? (
          <TopoTreeNode
            node={root}
            depth={0}
            query={q}
            collapsed={collapsed}
            onToggleCollapse={toggleCollapse}
            onSelectMachine={onSelectMachine}
            onOpenTerminal={onOpenTerminal}
          />
        ) : (
          <div className="border-y border-[var(--u5-hairline)] py-8 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {loading ? tr("正在聚合全家多路由拓扑…") : tr("暂无全景拓扑数据")}
          </div>
        )}
      </div>
    </div>
  );
}
