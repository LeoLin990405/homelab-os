import { useMemo } from "react";
import { tr } from "../../i18n/index.ts";
import type { HomeTopoNode } from "../../engine/api/controlPlaneApi";
import type { NetworkSnapshot } from "../../types/network";
import { CapsuleSeg, fmtMbps } from "../../components/v5/UniFiPrimitives";

export type TopologyUnifiedView = "visual" | "list" | "floorplan";

function countTopoOnline(node: HomeTopoNode | null): { total: number; online: number } {
  if (!node) return { total: 0, online: 0 };
  let total = node.kind === "group" || node.kind === "internet" ? 0 : 1;
  let online = total === 1 && node.online ? 1 : 0;
  for (const child of node.children ?? []) {
    const sub = countTopoOnline(child);
    total += sub.total;
    online += sub.online;
  }
  return { total, online };
}

function humanProxyMode(mode: string | undefined, online: boolean): string {
  if (!online) return tr("引擎离线");
  const m = (mode || "").toLowerCase();
  if (m === "rule") return tr("智能分流");
  if (m === "global") return tr("全局代理");
  if (m === "direct") return tr("全量直连");
  return mode || tr("运行中");
}

export function TopologyOverviewStrip({
  snap,
  homeTree,
  onlineClients,
  activeView,
  onChangeView,
  onRefresh,
  loading,
}: {
  snap: NetworkSnapshot;
  homeTree: HomeTopoNode | null;
  onlineClients: number;
  activeView: TopologyUnifiedView;
  onChangeView: (view: TopologyUnifiedView) => void;
  onRefresh: () => void;
  loading: boolean;
}) {
  const topoStats = useMemo(() => countTopoOnline(homeTree), [homeTree]);
  const primaryGroup = useMemo(
    () =>
      (snap.proxyGroups ?? []).find((g) => /^(auto|proxy|节点选择)$/i.test(g.name)) ??
      (snap.proxyGroups ?? [])[0] ??
      null,
    [snap.proxyGroups],
  );

  const upText = fmtMbps(snap.router.wan1UpMbps);
  const downText = fmtMbps(snap.router.wan1DownMbps);
  const modeLabel = humanProxyMode(snap.mihomo?.mode, Boolean(snap.mihomo?.online));
  const totalNodes = topoStats.total > 0 ? topoStats.total : onlineClients;
  const onlineNodes = topoStats.total > 0 ? topoStats.online : onlineClients;

  return (
    <div className="shrink-0 border-b border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-5 py-3">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4 lg:divide-x lg:divide-[var(--u5-hairline)]">
        {/* 1. Broadband WAN */}
        <div className="flex flex-col gap-0.5 lg:pr-4">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("宽带外网")}</span>
          <div className="flex items-baseline gap-2">
            <span className={`inline-flex items-center gap-1.5 text-[length:var(--u5-fs-sm)] font-semibold ${snap.wanOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
              <span className={`h-2 w-2 rounded-full ${snap.wanOnline ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
              {snap.wanOnline ? tr("外网畅通") : tr("外网中断")}
            </span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              <span className="text-[var(--rate-up)]">↑ {upText}</span>
              {" / "}
              <span className="text-[var(--rate-down)]">↓ {downText}</span>
            </span>
          </div>
        </div>

        {/* 2. Whole-Home Nodes */}
        <div className="flex flex-col gap-0.5 lg:px-4">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全屋网络节点")}</span>
          <div className="flex items-baseline gap-2">
            <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {onlineNodes}/{totalNodes}
            </span>
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("含 {0} 台局域网在线终端", onlineClients)}
            </span>
          </div>
        </div>

        {/* 3. Routing Engine */}
        <div className="flex flex-col gap-0.5 lg:px-4">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("智能分流引擎")}</span>
          <div className="flex items-baseline gap-2 min-w-0">
            <span className={`shrink-0 text-[length:var(--u5-fs-sm)] font-semibold ${snap.mihomo?.online ? "text-[var(--u5-ink)]" : "text-[var(--u5-warn)]"}`}>
              {modeLabel}
            </span>
            {primaryGroup && (
              <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("当前出口：{0}", primaryGroup.selected)}
              </span>
            )}
          </div>
        </div>

        {/* 4. Unified View Switcher (replaces nested sub-bars) */}
        <div className="flex items-center justify-between gap-2 lg:justify-end lg:pl-4">
          <CapsuleSeg<TopologyUnifiedView>
            value={activeView}
            onChange={onChangeView}
            options={[
              { id: "visual", label: tr("图形拓扑") },
              { id: "list", label: tr("层级清单") },
              { id: "floorplan", label: tr("户型图") },
            ]}
          />
          <button
            type="button"
            disabled={loading}
            onClick={onRefresh}
            className="u5-btn u5-btn-secondary h-[28px] shrink-0 px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            {loading ? "…" : tr("刷新")}
          </button>
        </div>
      </div>
    </div>
  );
}
