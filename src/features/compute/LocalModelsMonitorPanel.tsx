import { useCallback, useEffect, useState } from "react";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import {
  fetchManagedModels,
  type ModelFleetResponse,
} from "../../engine/api/controlPlaneApi";
import {
  ActionEmptyState,
  InstrumentPanel,
  InstrumentSkeleton,
  KpiMetricTile,
} from "../../components/v5/UniFiPrimitives";
import {
  ConnectedClientsAndFeed,
  RoutingWorkflowBoard,
} from "./ModelsRoutingBoard";
import { ModelNodeCard } from "./ModelNodeCard";
import { SiliconAccelerationPanel } from "./SiliconAccelerationPanel";

export function LocalModelsMonitorPanel() {
  const [data, setData] = useState<ModelFleetResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [loadErr, setLoadErr] = useState("");

  const load = useCallback(async (manual = false) => {
    if (manual) setRefreshing(true);
    try {
      const res = await fetchManagedModels();
      if (res?.ok) {
        setData(res);
        setLoadErr("");
      }
    } catch (err) {
      setLoadErr(err instanceof Error ? err.message : tr("本地模型实况读取失败"));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void load(false);
    const id = window.setInterval(() => {
      void load(false);
    }, 15000);
    return () => window.clearInterval(id);
  }, [load]);

  const nodes = data?.nodes ?? [];
  const routing = data?.routing ?? [];
  const connectedClients = data?.connectedClients ?? [];
  const recentRoutes = data?.recentRoutes ?? [];
  const sum = data?.summary;

  const totalMemFreeGb = nodes
    .filter((n) => !n.stale)
    .reduce((acc, n) => acc + Math.max(0, n.memoryTotalGb - n.memoryUsedGb), 0);
  const totalActiveLeases = nodes
    .filter((n) => !n.stale)
    .reduce((acc, n) => acc + (n.gpuBudget?.leases?.length ?? 0), 0);
  const totalWaiters = nodes
    .filter((n) => !n.stale)
    .reduce((acc, n) => acc + (n.gpuBudget?.waiters?.length ?? 0), 0);

  const hasIssues = Boolean(sum && (sum.anomalyCount > 0 || sum.recentErrors > 0));
  const panelTone = hasIssues ? "warn" : sum && sum.onlineNodes > 0 ? "ok" : "offline";
  const panelBadge = hasIssues && sum
    ? tr("{0} 项异常 · {1} 次报错", sum.anomalyCount, sum.recentErrors)
    : sum && sum.onlineNodes > 0
      ? tr("全网算力健康")
      : undefined;

  return (
    <InstrumentPanel
      title={tr("本地模型与跨机算力调度")}
      tone={panelTone}
      badge={panelBadge}
      badgeTone={hasIssues ? "warn" : "ok"}
      actions={
        <button
          type="button"
          onClick={() => void load(true)}
          disabled={refreshing}
          className="u5-btn u5-btn-ghost u5-btn-sm inline-flex items-center gap-1"
          aria-label={tr("刷新本地模型监控")}
        >
          <RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />
          <span>{tr("刷新")}</span>
        </button>
      }
    >
      {sum && (
        <div className="grid grid-cols-2 gap-2.5 lg:grid-cols-4">
          <KpiMetricTile
            label={tr("在线算力节点 / 引擎")}
            value={`${sum.onlineNodes}/${sum.totalNodes}`}
            unit={`· ${sum.onlineEngines} ${tr("引擎")}`}
            tone={sum.onlineNodes > 0 ? "ok" : "offline"}
          />
          <KpiMetricTile
            label={tr("全网空闲统一内存")}
            value={totalMemFreeGb.toFixed(1)}
            unit="GB"
            tone={totalMemFreeGb > 16 ? "ok" : "warn"}
            detail={`${tr("驻留")} ${sum.totalVramGb.toFixed(1)}G`}
          />
          <KpiMetricTile
            label={tr("活跃 GPU 租约 / 排队")}
            value={totalActiveLeases}
            unit={tr("占槽")}
            tone={totalWaiters > 0 ? "warn" : totalActiveLeases > 0 ? "blue" : "default"}
            detail={`${totalWaiters} ${tr("排队")}`}
          />
          <KpiMetricTile
            label={tr("已接入 AI 客户端")}
            value={connectedClients.length}
            unit={tr("个")}
            tone={connectedClients.length > 0 ? "blue" : "default"}
            detail={`${recentRoutes.length} ${tr("条流水")}`}
          />
        </div>
      )}

      {routing.length > 0 && (
        <RoutingWorkflowBoard lanes={routing} policy={data?.policy} onRefresh={() => void load(true)} />
      )}

      <ConnectedClientsAndFeed
        clients={connectedClients}
        events={recentRoutes}
        onRefresh={() => void load(true)}
      />

      <SiliconAccelerationPanel />

      {loadErr && nodes.length === 0 ? (
        <ActionEmptyState
          title={tr("本地模型实况读取失败")}
          detail={loadErr}
          actionLabel={tr("刷新")}
          onAction={() => void load(true)}
        />
      ) : loading && nodes.length === 0 ? (
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
          {[0, 1].map((i) => (
            <InstrumentSkeleton key={i} lines={4} minHeightClass="min-h-[150px]" />
          ))}
        </div>
      ) : nodes.length === 0 ? (
        <ActionEmptyState
          title={tr("本地模型与跨机算力调度")}
          detail={tr("暂无本地模型节点上报数据，等待 M5 / M4a 采集探针首次推送（15 秒周期）")}
          actionLabel={tr("刷新")}
          onAction={() => void load(true)}
        />
      ) : (
        <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">
          {nodes.map((n) => (
            <ModelNodeCard key={n.nodeId} node={n} onRefresh={() => void load(true)} />
          ))}
        </div>
      )}
    </InstrumentPanel>
  );
}
