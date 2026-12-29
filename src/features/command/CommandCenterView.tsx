import { useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeK3sSnapshot, SpokeKnowledgeSnapshot, SpokeOpsHost } from "../../types/network";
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
import { resolveEgressLane, resolveProxyMode } from "../../semantic/index.ts";
import { compileAuditRecord, resolveMachineLabel } from "../ai/aiHumanize";
import { mergeNasNodes } from "../nas/mergeNasNodes";
import { PowerModePanel } from "../power/PowerModePanel";

let cachedSpokes: SpokePresence[] = [];
let cachedRecent: ActionAuditRecord[] = [];
let cachedEgress: EgressAuditResult | null = null;
let cachedInsights: LiveInsightsResponse | null = null;
let cachedEnergy: FleetEnergyResponse | null = null;

const selectCommandSlice = (s: TelemetryState) => ({
  router: s.snap.router,
  wanOnline: s.snap.wanOnline,
  mihomo: s.snap.mihomo,
  fleetNodes: s.snap.fleetNodes,
  spoke: s.snap.spoke,
  clients: s.snap.clients,
});

interface AlertRow {
  id: string;
  source: string;
  nodeId?: string;
  severity: "critical" | "warn";
  text: string;
  target: "machines" | "compute" | "egress";
}

function gatherAlerts(nodes: FleetNode[], wanOnline: boolean, unhealthyPods: number, opsHosts: SpokeOpsHost[]): AlertRow[] {
  const out: AlertRow[] = [];
  if (!wanOnline) {
    out.push({ id: "wan", source: tr("主路由出口"), severity: "critical", text: tr("WAN 未连接"), target: "egress" });
  }
  for (const n of nodes) {
    if (!n.online) {
      if (n.powerMode === "on-demand") continue;
      out.push({ id: `off-${n.id}`, source: n.name, nodeId: n.id, severity: "critical", text: tr("离线节点"), target: "machines" });
      continue;
    }
    const lowId = n.id.toLowerCase();
    const isMac = lowId === "m5" || lowId === "m4a";
    const hot = isMac ? n.tempC : (n.maxTempC ?? n.tempC);
    const warnThresh = isMac ? 82 : 72;
    const critThresh = isMac ? 92 : 82;
    if (typeof hot === "number" && hot >= warnThresh) {
      out.push({
        id: `tmp-${n.id}`,
        source: n.name,
        nodeId: n.id,
        severity: hot >= critThresh ? "critical" : "warn",
        text: `${tr("温度偏高")} ${Math.round(hot)}°C`,
        target: "machines",
      });
    }
    if ((n.failedUnits ?? 0) > 0) {
      out.push({
        id: `fu-${n.id}`,
        source: n.name,
        nodeId: n.id,
        severity: "warn",
        text: tr("异常单元 {0}", n.failedUnits!),
        target: "machines",
      });
    }
    for (const v of n.volumes ?? []) {
      if (v.usedPct >= 85) {
        out.push({
          id: `vol-${n.id}-${v.mount}`,
          source: n.name,
          nodeId: n.id,
          severity: v.usedPct >= 92 ? "critical" : "warn",
          text: `${tr("磁盘高占用")} ${v.mount} ${Math.round(v.usedPct)}%`,
          target: "machines",
        });
      }
    }
  }
  for (const o of opsHosts) {
    if (o.detail && o.detail.includes("DUP!")) {
      out.push({
        id: `dup-${o.host}`,
        source: o.host,
        nodeId: o.host,
        severity: "warn",
        text: tr("远程桌面实例重复"),
        target: "machines",
      });
    }
    if (o.sshOk && o.locked === true) {
      out.push({
        id: `lock-${o.host}`,
        source: o.host,
        nodeId: o.host,
        severity: "warn",
        text: tr("桌面已锁屏（分身暂停）"),
        target: "machines",
      });
    }
  }
  if (unhealthyPods > 0) {
    out.push({
      id: "k3s-pods",
      source: tr("K3s 集群"),
      severity: "warn",
      text: `${tr("异常 Pod")} ${unhealthyPods}`,
      target: "compute",
    });
  }
  return out;
}

function nodeDotTone(n: FleetNode): string {
  if (!n.online) return n.powerMode === "on-demand" ? "bg-[var(--u5-offline)]" : "bg-[var(--u5-bad)]";
  const lowId = n.id.toLowerCase();
  const isMac = lowId === "m5" || lowId === "m4a";
  const hot = isMac ? n.tempC : (n.maxTempC ?? n.tempC);
  if ((typeof hot === "number" && hot >= (isMac ? 82 : 72)) || (n.failedUnits ?? 0) > 0) return "bg-[var(--u5-warn)]";
  return "bg-[var(--u5-ok)]";
}

function SmartInsightsColumn({
  insights,
  alerts,
  busyInsight,
  onTriggerAction,
  onOpenEgress,
  onOpenMachines,
  onOpenMachineTriage,
  onOpenStorage,
  onOpenCompute,
}: {
  insights: LiveInsightsResponse | null;
  alerts: AlertRow[];
  busyInsight: string | null;
  onTriggerAction: (act: SmartInsightAction) => void;
  onOpenEgress: () => void;
  onOpenMachines: () => void;
  onOpenMachineTriage?: (nodeId: string) => void;
  onOpenStorage: () => void;
  onOpenCompute: () => void;
}) {
  return (
    <div className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] pt-4 lg:col-span-5 lg:border-l lg:border-t-0 lg:pl-7 lg:pt-0">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("智能诊断与态势")}
          </span>
          {insights && (
            <span
              className={`u5-mono u5-badge ${
                insights.healthScore >= 92
                  ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                  : insights.healthScore >= 70
                    ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                    : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
              }`}
            >
              {insights.healthScore} {tr("分")}
            </span>
          )}
        </div>
        <button type="button" onClick={onOpenEgress} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
          {tr("出口情报室")}
        </button>
      </div>
      {(insights?.items?.length ?? 0) > 0 ? (
        <div className="flex flex-col divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
          {insights!.items.slice(0, 3).map((it) => (
            <div key={it.id} className="flex flex-col gap-1 py-2 text-[length:var(--u5-fs-xs)]">
              <div className="flex items-center justify-between gap-2">
                <button
                  type="button"
                  onClick={() => {
                    if (it.category === "k3s") onOpenCompute();
                    else if (it.category === "knowledge" || it.category === "storage") onOpenStorage();
                    else onOpenMachines();
                  }}
                  className="flex min-w-0 items-center gap-2 text-left hover:underline"
                >
                  <span
                    className={`h-2 w-2 shrink-0 rounded-full ${
                      it.severity === "critical"
                        ? "bg-[var(--u5-bad)]"
                        : it.severity === "warn"
                          ? "bg-[var(--u5-warn)]"
                          : "bg-[var(--u5-blue)]"
                    }`}
                  />
                  <span className="truncate font-medium text-[var(--u5-ink)]">{it.title}</span>
                </button>
                <div className="flex shrink-0 items-center gap-1.5">
                  {it.nodeId && onOpenMachineTriage && (
                    <button
                      type="button"
                      onClick={() => onOpenMachineTriage(it.nodeId!)}
                      className="u5-tactile shrink-0 whitespace-nowrap rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2 py-0.5 text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
                    >
                      {tr("AI 诊断")}
                    </button>
                  )}
                  {it.action && (
                    <button
                      type="button"
                      disabled={busyInsight !== null}
                      onClick={() => onTriggerAction(it.action!)}
                      className="u5-tactile shrink-0 whitespace-nowrap rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2 py-0.5 text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
                    >
                      {busyInsight === it.action.action ? "…" : it.action.label}
                    </button>
                  )}
                </div>
              </div>
              <span className="truncate u5-mono text-[var(--u5-ink-2)]">{it.summary}</span>
              {it.cause && <span className="truncate u5-mono text-[var(--u5-ink-3)]">{it.cause}</span>}
            </div>
          ))}
        </div>
      ) : alerts.length === 0 ? (
        <div className="flex items-center gap-2 rounded-[var(--u5-r-sm)] bg-[var(--u5-ok-soft)] px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-ok)]">
          <span className="h-2 w-2 rounded-full bg-[var(--u5-ok)]" />
          <span>{insights?.summary || tr("全网正常")}</span>
        </div>
      ) : (
        <div className="flex flex-col divide-y divide-[var(--u5-hairline)]">
          {alerts.slice(0, 4).map((a) => (
            <div
              key={a.id}
              className="flex items-center justify-between gap-2 px-1.5 py-2"
            >
              <button
                type="button"
                onClick={() => {
                  if (a.target === "compute") onOpenCompute();
                  else if (a.target === "egress") onOpenEgress();
                  else onOpenMachines();
                }}
                className="u5-tactile flex min-w-0 flex-1 items-center justify-between gap-3 rounded-[var(--u5-r-xs)] text-left hover:underline"
              >
                <div className="flex min-w-0 items-center gap-2">
                  <span className={`h-2 w-2 shrink-0 rounded-full ${a.severity === "critical" ? "bg-[var(--u5-bad)]" : "bg-[var(--u5-warn)]"}`} />
                  <span className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">{a.source}</span>
                </div>
                <span className={`u5-mono shrink-0 text-[length:var(--u5-fs-xs)] ${a.severity === "critical" ? "text-[var(--u5-bad)]" : "text-[var(--u5-warn)]"}`}>
                  {a.text}
                </span>
              </button>
              {a.nodeId && onOpenMachineTriage && (
                <button
                  type="button"
                  onClick={() => onOpenMachineTriage(a.nodeId!)}
                  className="u5-tactile shrink-0 whitespace-nowrap rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
                >
                  {tr("AI 诊断")}
                </button>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function CommandQuickActions({
  energy,
  onOpenTerminal,
  onOpenDesktop,
  onOpenUpdates,
  onOpenEnergy,
  onOpenPortal,
  onOpenComputeScheduler,
}: {
  energy?: FleetEnergyResponse | null;
  onOpenTerminal?: () => void;
  onOpenDesktop?: () => void;
  onOpenUpdates?: () => void;
  onOpenEnergy?: () => void;
  onOpenPortal?: () => void;
  onOpenComputeScheduler?: () => void;
}) {
  if (!onOpenTerminal && !onOpenDesktop && !onOpenUpdates && !onOpenEnergy && !onOpenPortal && !onOpenComputeScheduler) return null;
  const energyLive = Boolean(energy?.configured && energy.online && energy.summary);
  const energyLabel = energyLive
    ? `${tr("机房功耗")} ${Math.round(energy!.summary.totalPowerW)}W · ${energy!.currency || "¥"}${energy!.summary.estDailyCost.toFixed(1)}/${tr("天")}`
    : tr("机房功耗");
  return (
    <div className="flex flex-wrap items-center gap-1.5">
      {onOpenEnergy && (
        <button
          type="button"
          onClick={onOpenEnergy}
          className="u5-tactile u5-mono u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)] hover:bg-[var(--u5-hover)]"
        >
          {energyLabel}
        </button>
      )}
      {onOpenUpdates && (
        <button
          type="button"
          onClick={onOpenUpdates}
          className="u5-tactile u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
        >
          {tr("系统更新")}
        </button>
      )}
      {onOpenComputeScheduler && (
        <button
          type="button"
          onClick={onOpenComputeScheduler}
          className="u5-tactile u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)] hover:bg-[var(--u5-hover)]"
        >
          {tr("算力调度")}
        </button>
      )}
      {onOpenTerminal && (
        <button
          type="button"
          onClick={onOpenTerminal}
          className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
        >
          {tr("免密终端")}
        </button>
      )}
      {onOpenDesktop && (
        <button
          type="button"
          onClick={onOpenDesktop}
          className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
        >
          {tr("远程桌面")}
        </button>
      )}
      {onOpenPortal && (
        <button
          type="button"
          onClick={onOpenPortal}
          className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
        >
          {tr("系统工作台")}
        </button>
      )}
    </div>
  );
}

function K3sKpiCell({
  k3s,
  nodes,
  onClick,
}: {
  k3s?: SpokeK3sSnapshot;
  nodes: FleetNode[];
  onClick: () => void;
}) {
  const k3sFleet = nodes.filter(
    (n) => (n.tags ?? []).some((t) => t.toLowerCase() === "k3s") || (n.group ?? "").toLowerCase().includes("k3s"),
  );
  const sleeping = k3sFleet.length > 0 && k3sFleet.every((n) => !n.online);
  return (
    <button type="button" onClick={onClick} className="u5-kpi-cell u5-tactile text-left hover:bg-[var(--u5-hover)]">
      <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("K3s 与容器")}</span>
      <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
        {sleeping
          ? `0/${k3sFleet.length} ${tr("节点")}`
          : k3s
            ? `${k3s.readyNodes}/${k3s.nodeCount} ${tr("节点")}`
            : tr("待同步")}
      </span>
      <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
        {sleeping
          ? tr("低功耗休眠中")
          : k3s
            ? tr("运行 {0}/{1} 实例 · {2} 块分布式卷", k3s.runningPods, k3s.totalPods, k3s.longhorn?.length ?? 0)
            : "-"}
      </span>
    </button>
  );
}

function KnowledgeKpiCell({ knowledge, onClick }: { knowledge?: SpokeKnowledgeSnapshot; onClick: () => void }) {
  const primary = knowledge?.lancedb?.online
    ? tr("{0} 向量切片", knowledge.lancedb.chunks.toLocaleString("en-US"))
    : knowledge?.qmd
      ? tr("{0} 篇知识文档", knowledge.qmd.activeDocs.toLocaleString("en-US"))
      : tr("待同步");
  const embs = knowledge?.vectorWorkflow?.embedders;
  const secondary = embs && embs.length > 0
    ? tr("{0}/{1} 算力在线 · 记忆 {2} 条", embs.filter((e) => e.online).length, embs.length, knowledge?.memfw?.memories.toLocaleString("en-US") ?? "-")
    : knowledge?.memfw
      ? tr("记忆 {0} 条 · {1} 条待审", knowledge.memfw.memories.toLocaleString("en-US"), knowledge.memfw.pendingCandidates)
      : "-";
  return (
    <button type="button" onClick={onClick} className="u5-kpi-cell u5-tactile text-left hover:bg-[var(--u5-hover)]">
      <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("知识库 / 向量流")}</span>
      <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">{primary}</span>
      <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{secondary}</span>
    </button>
  );
}

function RecentActionsLedger({
  recent,
  hostNameMap,
  onOpenAI,
}: {
  recent: ActionAuditRecord[];
  hostNameMap: Record<string, string>;
  onOpenAI: () => void;
}) {
  return (
    <div className="u5-precision-card flex flex-col gap-2.5 lg:col-span-6">
      <div className="flex items-center justify-between">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("最近控制面动作")}</span>
        <button type="button" onClick={onOpenAI} className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
          {tr("查看全部审计")}
        </button>
      </div>
      {recent.length === 0 ? (
        <div className="border-t border-[var(--u5-hairline)] py-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("暂无控制面执行记录，AI 通过 CLI 或 MCP 调用后会实时记录在此。")}
        </div>
      ) : (
        <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
          {recent.map((r) => {
            const item = compileAuditRecord(r, hostNameMap);
            return (
              <div key={r.id} className="flex items-center justify-between gap-3 py-2.5">
                <div className="flex min-w-0 items-center gap-2.5">
                  <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${item.statusInfo.dotCls}`} />
                  <span className="truncate font-medium text-[var(--u5-ink)]" title={r.action}>
                    {item.headline}{item.targetLabel ? ` · ${item.targetLabel}` : ""}
                  </span>
                </div>
                <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-3)]">
                  {item.actorLabel} · {item.durationLabel}
                </span>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}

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
  const { router, wanOnline, mihomo, fleetNodes, spoke, clients } = useTelemetrySlice(selectCommandSlice, shallowEqual);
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
  const onlineClients = clients.filter((c) => c.online).length;
  const upRate = fmtCompactRate(router.wan1UpMbps ?? 0);
  const downRate = fmtCompactRate(router.wan1DownMbps ?? 0);

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        {/* Asymmetric Hero Instrument */}
        <section className="u5-precision-card grid grid-cols-1 gap-6 lg:grid-cols-12">
          <div className="flex flex-col justify-between gap-5 lg:col-span-7">
            <div className="flex flex-col gap-2">
              <div className="flex flex-wrap items-baseline gap-3.5">
                <span className="u5-mono text-[length:var(--u5-fs-hero-lg)] font-semibold leading-none tracking-tight text-[var(--u5-ink)]">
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

              {/* 23-Node Live Micro-Matrix */}
              {nodes.length > 0 && (
                <button
                  type="button"
                  onClick={onOpenMachines}
                  className="u5-tactile flex flex-wrap items-center gap-1.5 pt-1 text-left"
                  title={tr("全部机器详情")}
                >
                  {nodes.map((n) => (
                    <span
                      key={n.id}
                      title={`${n.name} (${n.online ? tr("在线") : n.powerMode === "on-demand" ? tr("按需休眠") : tr("离线")})`}
                      className={`h-2.5 w-2.5 rounded-[3px] ${nodeDotTone(n)}`}
                    />
                  ))}
                  <span className="ml-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
                    {tr("全部机器详情")}
                  </span>
                </button>
              )}
            </div>

            <div className="flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-[var(--u5-hairline)] pt-3.5 u5-mono text-[length:var(--u5-fs-xs)]">
              <span className="text-[var(--rate-up)]">↑ {upRate}</span>
              <span className="text-[var(--rate-down)]">↓ {downRate}</span>
              <span className={wanOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>
                {wanOnline ? tr("外网畅通") : tr("外网中断")}
              </span>
              <span className="text-[var(--u5-ink-2)]">
                {tr("局域网终端")} {onlineClients}
              </span>
              <button type="button" onClick={onOpenNetwork} className="text-[var(--u5-ink-2)] hover:text-[var(--u5-blue)]">
                {mihomo.online
                  ? tr("{0}（{1} 条连接）", resolveProxyMode(mihomo.mode, true), mihomo.activeConnections ?? 0)
                  : router.model}
              </button>
              <CommandQuickActions
                energy={energy}
                onOpenTerminal={onOpenTerminal}
                onOpenDesktop={onOpenDesktop}
                onOpenUpdates={onOpenUpdates}
                onOpenEnergy={onOpenEnergy}
                onOpenPortal={onOpenPortal}
                onOpenComputeScheduler={onOpenComputeScheduler}
              />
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
        </section>

        {insightResult && (
          <StructuredResultView
            title={insightResult.title}
            data={insightResult.data}
            onClose={() => setInsightResult(null)}
          />
        )}

        {/* Unified 4-Column Hairline Telemetry Pulse Strip */}
        <section className="u5-kpi-strip">
          <button type="button" onClick={onOpenEgress} className="u5-kpi-cell u5-tactile text-left hover:bg-[var(--u5-hover)]">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("三路出口与 VPS")}</span>
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {tr("{0}/{1} 台云节点", vpsNodes.filter((v) => v.online).length, vpsNodes.length)}
            </span>
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              {(egress?.lanes ?? []).map((l) => `${resolveEgressLane(l.id)} ${l.grade || "-"}`).join(" / ") || tr("探测中…")}
            </span>
          </button>

          <K3sKpiCell k3s={k3s} nodes={nodes} onClick={onOpenCompute} />

          <KnowledgeKpiCell knowledge={knowledge} onClick={onOpenStorage} />

          <button type="button" onClick={onOpenAI} className="u5-kpi-cell u5-tactile text-left hover:bg-[var(--u5-hover)]">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("AI 控制面")}</span>
            <span className={`text-[length:var(--u5-fs-lg)] font-semibold ${onlineSpokes.length > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
              {onlineSpokes.length > 0 ? tr("{0} 条执行通道在线", onlineSpokes.length) : tr("通道离线")}
            </span>
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              {onlineSpokes.length > 0
                ? onlineSpokes.map((s) => resolveMachineLabel(s.id, hostNameMap)).join(" / ")
                : tr("等待执行节点接入")}
            </span>
          </button>
        </section>

        <PowerModePanel />

        {/* Open Two-Column Architectural Ledgers */}
        <section className="grid grid-cols-1 gap-6 lg:grid-cols-12">
          <div className="flex flex-col gap-6 lg:col-span-6">
            <div className="u5-precision-card flex flex-col gap-2.5">
              <div className="flex items-center justify-between">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("三路出口实时画像")}</span>
                <button type="button" onClick={onOpenEgress} className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
                  {tr("查看出口详情")}
                </button>
              </div>
              <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
                {(egress?.lanes ?? []).length > 0
                  ? (egress?.lanes ?? []).map((l) => (
                      <div key={l.id} className="flex h-[38px] items-center justify-between gap-3 text-[length:var(--u5-fs-xs)]">
                        <div className="flex min-w-0 items-center gap-2.5">
                          <span className={`h-2 w-2 shrink-0 rounded-full ${l.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                          <span className="shrink-0 whitespace-nowrap font-medium text-[var(--u5-ink)]">
                            {resolveEgressLane(l.id, l.label)}
                          </span>
                          <span className="truncate u5-mono text-[var(--u5-ink-3)]">{l.ip || "-"}</span>
                        </div>
                        <div className="flex shrink-0 items-center gap-3 whitespace-nowrap">
                          <span className="text-[var(--u5-ink-2)]">
                            {l.ipType?.toLowerCase().includes("res")
                              ? tr("住宅线路")
                              : l.ipType?.toLowerCase().includes("host") || l.ipType?.toLowerCase().includes("data")
                                ? tr("机房线路")
                                : l.ipType || "—"}
                          </span>
                          {l.grade && (
                            <span className={`u5-mono font-semibold ${l.grade === "A" ? "text-[var(--u5-ok)]" : l.grade === "B" ? "text-[var(--u5-blue)]" : "text-[var(--u5-warn)]"}`}>
                              {l.grade}
                            </span>
                          )}
                        </div>
                      </div>
                    ))
                  : [0, 1, 2].map((slot) => (
                      <div key={slot} className="flex h-[38px] items-center justify-between gap-3" aria-hidden="true">
                        <div className="flex items-center gap-2.5">
                          <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--u5-subtle)]" />
                          <span className="u5-skel-line w-[124px]" />
                          <span className="u5-skel-line w-[84px]" />
                        </div>
                        <span className="u5-skel-line w-[56px]" />
                      </div>
                    ))}
              </div>
            </div>

            <div className="u5-precision-card flex flex-col gap-2.5">
              <div className="flex items-center justify-between">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {tr("NAS 存储集群")} ({nasList.length})
                </span>
                <button type="button" onClick={onOpenStorage} className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
                  {tr("查看 RAID 与物理盘")}
                </button>
              </div>
              <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
                {nasList.length === 0 ? (
                  <div className="py-3 text-[var(--u5-ink-3)]">{tr("待同步")}</div>
                ) : (
                  nasList.map((n) => (
                    <div key={n.profile} className="flex items-center justify-between gap-3 py-2.5">
                      <div className="flex items-center gap-2">
                        <span className={`h-2 w-2 rounded-full ${n.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                        <span className="font-medium text-[var(--u5-ink)]">{n.name || n.profile.toUpperCase()}</span>
                        {n.dockerAvailable && (
                          <span className="u5-mono text-[var(--u5-ink-3)]">Docker {n.dockerRunning ?? 0}/{n.dockerTotal ?? 0}</span>
                        )}
                      </div>
                      <div className="flex items-center gap-3 u5-mono text-[var(--u5-ink-2)]">
                        {typeof n.tempC === "number" && <span>{Math.round(n.tempC)}°C</span>}
                        {typeof n.memUsedGb === "number" && typeof n.memTotalGb === "number" && (
                          <span>{n.memUsedGb.toFixed(1)}/{n.memTotalGb.toFixed(1)}G</span>
                        )}
                        <span>{tr("物理磁盘")} {n.disks?.length ?? 0}</span>
                      </div>
                    </div>
                  ))
                )}
              </div>
            </div>
          </div>

          <RecentActionsLedger recent={recent} hostNameMap={hostNameMap} onOpenAI={onOpenAI} />
        </section>
      </div>
    </div>
  );
}
