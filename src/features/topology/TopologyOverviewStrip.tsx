import { useMemo } from "react";
import { tr } from "../../i18n/index.ts";
import type { HomeTopoNode } from "../../engine/api/controlPlaneApi";
import type { NetworkSnapshot } from "../../types/network";
import { CapsuleSeg, KpiMetricTile, fmtMbps } from "../../components/v5/UniFiPrimitives";
import { resolveProxyMode } from "../../semantic";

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
  return resolveProxyMode(mode, online);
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
  const wanSparkline = useMemo(() => {
    const pts = (snap.throughputHistory ?? [])
      .slice(-16)
      .map((p) => (Number.isFinite(p.upMbps) ? p.upMbps : 0) + (Number.isFinite(p.downMbps) ? p.downMbps : 0));
    return pts.length >= 2 ? pts : undefined;
  }, [snap.throughputHistory]);

  const upText = fmtMbps(snap.router.wan1UpMbps);
  const downText = fmtMbps(snap.router.wan1DownMbps);
  const modeLabel = humanProxyMode(snap.mihomo?.mode, Boolean(snap.mihomo?.online));
  const totalNodes = topoStats.total > 0 ? topoStats.total : onlineClients;
  const onlineNodes = topoStats.total > 0 ? topoStats.online : onlineClients;
  const nodesTone =
    totalNodes === 0 ? "offline" : onlineNodes === totalNodes ? "ok" : onlineNodes > 0 ? "blue" : "bad";

  return (
    <div className="shrink-0 border-b border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-5 py-2.5">
      <div className="flex flex-col gap-2.5 lg:flex-row lg:items-center lg:justify-between">
        <div className="grid flex-1 grid-cols-1 gap-2.5 sm:grid-cols-3">
          <KpiMetricTile
            label={tr("宽带外网")}
            value={snap.wanOnline ? tr("外网畅通") : tr("外网中断")}
            tone={snap.wanOnline ? "ok" : "bad"}
            sparkline={wanSparkline}
            className="!min-h-[68px] !px-3 !py-2"
            detail={
              <span className="inline-flex items-center gap-1.5">
                <span className="text-[var(--rate-up)]">↑ {upText}</span>
                <span>/</span>
                <span className="text-[var(--rate-down)]">↓ {downText}</span>
              </span>
            }
          />

          <KpiMetricTile
            label={tr("全屋网络节点")}
            value={`${onlineNodes}/${totalNodes}`}
            unit={tr("在线")}
            tone={nodesTone}
            className="!min-h-[68px] !px-3 !py-2"
            detail={tr("含 {0} 台局域网在线终端", onlineClients)}
          />

          <KpiMetricTile
            label={tr("智能分流引擎")}
            value={modeLabel}
            tone={snap.mihomo?.online ? "blue" : "warn"}
            className="!min-h-[68px] !px-3 !py-2"
            detail={
              primaryGroup
                ? tr("当前出口：{0}", primaryGroup.selected)
                : snap.mihomo?.online
                  ? tr("运行正常")
                  : tr("等待连接")
            }
          />
        </div>

        <div className="flex shrink-0 items-center justify-between gap-2 lg:justify-end">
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
