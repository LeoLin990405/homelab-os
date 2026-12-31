import { useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { fmtCompactRate } from "../../lib/format";
import {
  fetchEgressAudit,
  fetchFleetEnergy,
  fetchLiveInsights,
  fetchV2Actions,
  runControlPlaneAction,
  type ActionAuditRecord,
  type EgressAuditResult,
  type FleetEnergyResponse,
  type LiveInsightsResponse,
  type SmartInsightAction,
  type SpokePresence,
} from "../../engine/api/controlPlaneApi";
import { StructuredResultView } from "../../components/v5/StructuredResultView";
import {
  InstrumentPanel,
  MiniSparkline,
  SegmentedCapacityBar,
  type CapacitySegment,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";
import { resolveProxyMode } from "../../semantic/index.ts";
import { mergeNasNodes } from "../nas/mergeNasNodes";
import { PowerModePanel } from "../power/PowerModePanel";
import {
  CommandKpiStrip,
  CommandQuickActions,
  EgressProfilePanel,
  NasFleetPanel,
  RecentActionsLedger,
  SmartInsightsColumn,
  gatherAlerts,
  nodeDotTone,
} from "./CommandCenterWidgets";

let cachedSpokes: SpokePresence[] = [];
let cachedRecent: ActionAuditRecord[] = [];
let cachedEgress: EgressAuditResult | null = null;
let cachedInsights: LiveInsightsResponse | null = null;
let cachedEnergy: FleetEnergyResponse | null = null;

const selectCommandSlice = (s: TelemetryState) => ({
  router: s.snap.router,
  wanOnline: s.snap.wanOnline,
  wanRates: s.snap.wanRates,
  mihomo: s.snap.mihomo,
  fleetNodes: s.snap.fleetNodes,
  spoke: s.snap.spoke,
  clients: s.snap.clients,
});

export function CommandCenterView({
  onOpenEgress,
  onOpenMachines,
  onOpenMachineTriage,
  onOpenPortal,
  onOpenTerminal,
  onOpenDesktop,
  onOpenUpdates,
  onOpenEnergy,
  onOpenComputeScheduler,
  onOpenStorage,
  onOpenCompute,
  onOpenNetwork,
  onOpenAI,
}: {
  onOpenEgress: () => void;
  onOpenMachines: () => void;
  onOpenMachineTriage?: (nodeId: string) => void;
  onOpenPortal?: () => void;
  onOpenTerminal?: () => void;
  onOpenDesktop?: () => void;
  onOpenUpdates?: () => void;
  onOpenEnergy?: () => void;
  onOpenComputeScheduler?: () => void;
  onOpenStorage: () => void;
  onOpenCompute: () => void;
  onOpenNetwork: () => void;
  onOpenAI: () => void;
}) {
  const { router, wanOnline, wanRates, mihomo, fleetNodes, spoke, clients } = useTelemetrySlice(
    selectCommandSlice,
    shallowEqual,
  );
  const [spokes, setSpokes] = useState<SpokePresence[]>(() => cachedSpokes);
  const [recent, setRecent] = useState<ActionAuditRecord[]>(() => cachedRecent);
  const [egress, setEgress] = useState<EgressAuditResult | null>(() => cachedEgress);
  const [insights, setInsights] = useState<LiveInsightsResponse | null>(() => cachedInsights);
  const [energy, setEnergy] = useState<FleetEnergyResponse | null>(() => cachedEnergy);
  const [busyInsight, setBusyInsight] = useState<string | null>(null);
  const [insightResult, setInsightResult] = useState<{ title: string; data: unknown } | null>(null);

  useEffect(() => {
    const ctrl = new AbortController();
    fetchV2Actions(ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          cachedSpokes = res.spokes ?? [];
          cachedRecent = (res.recent ?? []).slice(0, 8);
          setSpokes(cachedSpokes);
          setRecent(cachedRecent);
        }
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load v2 actions summary", err);
      });
    fetchEgressAudit(false, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          cachedEgress = res;
          setEgress(res);
        }
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load egress summary", err);
      });
    fetchLiveInsights(ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          cachedInsights = res;
          setInsights(res);
        }
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load live insights", err);
      });
    fetchFleetEnergy(false, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          cachedEnergy = res;
          setEnergy(res);
        }
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load energy summary", err);
      });
    return () => ctrl.abort();
  }, []);

  const triggerInsightAction = async (act: SmartInsightAction) => {
    setBusyInsight(act.action);
    try {
      const rec = await runControlPlaneAction(act.action, act.args ?? {});
      setInsightResult({ title: `${act.label} (${act.action})`, data: rec.result ?? rec });
    } catch (err) {
      setInsightResult({ title: act.label, data: { error: err instanceof Error ? err.message : tr("操作失败") } });
    } finally {
      setBusyInsight(null);
    }
  };

  const nodes = useMemo(() => fleetNodes ?? [], [fleetNodes]);
  const hostNameMap = useMemo(() => {
    const map: Record<string, string> = {};
    for (const n of nodes) {
      if (n.id && n.name) map[n.id.toLowerCase()] = n.name;
    }
    return map;
  }, [nodes]);

  const onlineMachines = useMemo(() => nodes.filter((n) => n.online).length, [nodes]);
  const standbyCount = useMemo(() => nodes.filter((n) => !n.online && n.powerMode === "on-demand").length, [nodes]);
  const offlineCount = Math.max(0, nodes.length - onlineMachines - standbyCount);
  const k3s = spoke?.k3s;
  const nasList = useMemo(() => mergeNasNodes(spoke?.nas, nodes), [spoke?.nas, nodes]);
  const knowledge = spoke?.knowledge;
  const onlineSpokes = spokes.filter((s) => s.online);
  const alerts = useMemo(
    () => gatherAlerts(nodes, wanOnline, k3s?.unhealthyCount ?? 0, spoke?.ops ?? []),
    [nodes, wanOnline, k3s?.unhealthyCount, spoke?.ops],
  );
  const vpsNodes = useMemo(
    () => nodes.filter((n) => (n.tags ?? []).includes("vps") || (n.group ?? "").includes("VPS")),
    [nodes],
  );
  const wanSparkline = useMemo(
    () => (wanRates ?? []).slice(-24).map((p) => ((p.down + p.up) * 8) / 1e6),
    [wanRates],
  );
  const onlineClients = clients.filter((c) => c.online).length;
  const upRate = fmtCompactRate(router.wan1UpMbps ?? 0);
  const downRate = fmtCompactRate(router.wan1DownMbps ?? 0);

  const hasCritical = !wanOnline || alerts.some((a) => a.severity === "critical");
  const heroTone: TelemetryTone = hasCritical ? "bad" : alerts.length > 0 ? "warn" : "default";
  const healthVal = insights ? insights.healthScore : nodes.length > 0 ? Math.round((onlineMachines / nodes.length) * 100) : 100;

  const fleetSegments: CapacitySegment[] =
    nodes.length > 0
      ? [
          { id: "online", label: tr("在线"), value: onlineMachines, tone: "ok", displayValue: String(onlineMachines) },
          ...(standbyCount > 0
            ? [{ id: "standby", label: tr("按需休眠"), value: standbyCount, tone: "offline" as TelemetryTone, displayValue: String(standbyCount) }]
            : []),
          ...(offlineCount > 0
            ? [{ id: "offline", label: tr("离线"), value: offlineCount, tone: "bad" as TelemetryTone, displayValue: String(offlineCount) }]
            : []),
        ]
      : [];

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <InstrumentPanel
          title={tr("全网态势总控")}
          tone={heroTone}
          badge={alerts.length > 0 ? `${tr("健康告警")} ${alerts.length}` : tr("全网正常")}
          badgeTone={heroTone}
          actions={
            <CommandQuickActions
              energy={energy}
              onOpenTerminal={onOpenTerminal}
              onOpenDesktop={onOpenDesktop}
              onOpenUpdates={onOpenUpdates}
              onOpenEnergy={onOpenEnergy}
              onOpenPortal={onOpenPortal}
              onOpenComputeScheduler={onOpenComputeScheduler}
            />
          }
        >
          <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
            <div className="flex flex-col justify-between gap-4 lg:col-span-7">
              <div className="flex flex-col gap-3">
                <div className="flex flex-wrap items-baseline justify-between gap-4">
                  <div className="flex flex-wrap items-baseline gap-3">
                    <span className="u5-mono text-[length:var(--u5-fs-hero-lg)] font-semibold leading-none tracking-[-0.03em] text-[var(--u5-ink)]">
                      {onlineMachines}/{nodes.length}
                    </span>
                    <span className="text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink-2)]">
                      {tr("全网节点在线")}
                    </span>
                    {standbyCount > 0 && (
                      <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {standbyCount} {tr("按需休眠")}
                      </span>
                    )}
                  </div>

                  <div className="u5-mono flex items-baseline gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    <span>{insights ? tr("健康评分") : tr("在线率")}</span>
                    <span
                      className={`text-[18px] font-semibold tracking-[-0.02em] ${
                        healthVal < 70
                          ? "text-[var(--u5-bad)]"
                          : healthVal < 92
                            ? "text-[var(--u5-warn)]"
                            : "text-[var(--u5-ink)]"
                      }`}
                    >
                      {healthVal}
                    </span>
                    <span>{insights ? "/ 100" : "%"}</span>
                  </div>
                </div>

                {nodes.length > 0 && (
                  <button
                    type="button"
                    onClick={onOpenMachines}
                    className="group flex flex-wrap items-center gap-1.5 text-left"
                    title={tr("全部机器详情")}
                  >
                    {nodes.map((n) => (
                      <span
                        key={n.id}
                        title={`${n.name} (${n.online ? tr("在线") : n.powerMode === "on-demand" ? tr("按需休眠") : tr("离线")})`}
                        className={`h-2 w-2 rounded-[2px] ${nodeDotTone(n)}`}
                      />
                    ))}
                    <span className="ml-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] transition-colors group-hover:text-[var(--u5-ink)]">
                      {tr("全部机器")} ↗
                    </span>
                  </button>
                )}
              </div>

              {fleetSegments.length > 0 && (
                <SegmentedCapacityBar total={nodes.length} segments={fleetSegments} unit="" heightClass="h-1.5" />
              )}

              <div className="u5-mono flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-[var(--u5-hairline)] pt-3 text-[length:var(--u5-fs-xs)]">
                <span className="text-[var(--u5-ink)]">↑ {upRate}</span>
                <span className="text-[var(--u5-ink-2)]">↓ {downRate}</span>
                {wanSparkline.length >= 2 && <MiniSparkline values={wanSparkline} tone="default" width={72} height={18} />}
                <span className="inline-flex items-center gap-1.5 text-[var(--u5-ink-2)]">
                  <span className={`h-1.5 w-1.5 rounded-full ${wanOnline ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                  {wanOnline ? tr("外网畅通") : tr("外网中断")}
                </span>
                <span className="text-[var(--u5-ink-3)]">
                  {tr("局域网终端")} {onlineClients}
                </span>
                <button type="button" onClick={onOpenNetwork} className="text-[var(--u5-ink-3)] transition-colors hover:text-[var(--u5-ink)]">
                  {mihomo.online
                    ? tr("{0}（{1} 条连接）", resolveProxyMode(mihomo.mode, true), mihomo.activeConnections ?? 0)
                    : router.model}
                </button>
              </div>
            </div>

            <SmartInsightsColumn
              insights={insights}
              alerts={alerts}
              busyInsight={busyInsight}
              onTriggerAction={(act) => void triggerInsightAction(act)}
              onOpenEgress={onOpenEgress}
              onOpenMachines={onOpenMachines}
              onOpenMachineTriage={onOpenMachineTriage}
              onOpenStorage={onOpenStorage}
              onOpenCompute={onOpenCompute}
            />
          </div>
        </InstrumentPanel>

        {insightResult && (
          <StructuredResultView
            title={insightResult.title}
            data={insightResult.data}
            onClose={() => setInsightResult(null)}
          />
        )}

        <CommandKpiStrip
          vpsNodes={vpsNodes}
          egress={egress}
          k3s={k3s}
          nodes={nodes}
          knowledge={knowledge}
          onlineSpokes={onlineSpokes}
          hostNameMap={hostNameMap}
          wanSparkline={wanSparkline}
          onOpenEgress={onOpenEgress}
          onOpenCompute={onOpenCompute}
          onOpenStorage={onOpenStorage}
          onOpenAI={onOpenAI}
        />

        <PowerModePanel />

        <section className="grid grid-cols-1 gap-6 lg:grid-cols-12">
          <div className="flex flex-col gap-6 lg:col-span-6">
            <EgressProfilePanel egress={egress} onOpenEgress={onOpenEgress} />
            <NasFleetPanel nasList={nasList} onOpenStorage={onOpenStorage} />
          </div>

          <RecentActionsLedger recent={recent} hostNameMap={hostNameMap} onOpenAI={onOpenAI} />
        </section>
      </div>
    </div>
  );
}
