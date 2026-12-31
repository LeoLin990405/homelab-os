import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeK3sSnapshot, SpokeKnowledgeSnapshot, SpokeOpsHost } from "../../types/network";
import type {
  ActionAuditRecord,
  EgressAuditResult,
  FleetEnergyResponse,
  LiveInsightsResponse,
  SmartInsightAction,
  SpokePresence,
} from "../../engine/api/controlPlaneApi";
import {
  ActionEmptyState,
  InstrumentPanel,
  InstrumentSkeleton,
  KpiMetricTile,
  SegmentedCapacityBar,
  type CapacitySegment,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";
import { resolveEgressLane } from "../../semantic/index.ts";
import { compileAuditRecord, resolveMachineLabel } from "../ai/aiHumanize";
import type { mergeNasNodes } from "../nas/mergeNasNodes";

export type MergedNasNode = ReturnType<typeof mergeNasNodes>[number];

export interface AlertRow {
  id: string;
  source: string;
  nodeId?: string;
  severity: "critical" | "warn";
  text: string;
  target: "machines" | "compute" | "egress";
}

export function gatherAlerts(
  nodes: FleetNode[],
  wanOnline: boolean,
  unhealthyPods: number,
  opsHosts: SpokeOpsHost[],
): AlertRow[] {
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

export function nodeDotTone(n: FleetNode): string {
  if (!n.online) return n.powerMode === "on-demand" ? "bg-[var(--u5-offline)]" : "bg-[var(--u5-bad)]";
  const lowId = n.id.toLowerCase();
  const isMac = lowId === "m5" || lowId === "m4a";
  const hot = isMac ? n.tempC : (n.maxTempC ?? n.tempC);
  if ((typeof hot === "number" && hot >= (isMac ? 82 : 72)) || (n.failedUnits ?? 0) > 0) return "bg-[var(--u5-warn)]";
  return "bg-[var(--u5-ok)]";
}

export function SmartInsightsColumn({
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
    <div className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] pt-4 lg:col-span-5 lg:border-l lg:border-t-0 lg:pl-6 lg:pt-0">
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
              <span className="u5-mono truncate text-[var(--u5-ink-2)]">{it.summary}</span>
              {it.cause && <span className="u5-mono truncate text-[var(--u5-ink-3)]">{it.cause}</span>}
            </div>
          ))}
        </div>
      ) : alerts.length === 0 ? (
        <div className="flex items-center gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-ok-soft)] px-3.5 py-3 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ok)]">
          <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--u5-ok)]" />
          <span>{insights?.summary || tr("全网正常")}</span>
        </div>
      ) : (
        <div className="flex flex-col divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
          {alerts.slice(0, 4).map((a) => (
            <div key={a.id} className="flex items-center justify-between gap-2 px-1 py-2">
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

export function CommandQuickActions({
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
        <button type="button" onClick={onOpenEnergy} className="u5-tactile u5-mono u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)] hover:bg-[var(--u5-hover)]">
          {energyLabel}
        </button>
      )}
      {onOpenUpdates && (
        <button type="button" onClick={onOpenUpdates} className="u5-tactile u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]">
          {tr("系统更新")}
        </button>
      )}
      {onOpenComputeScheduler && (
        <button type="button" onClick={onOpenComputeScheduler} className="u5-tactile u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)] hover:bg-[var(--u5-hover)]">
          {tr("算力调度")}
        </button>
      )}
      {onOpenTerminal && (
        <button type="button" onClick={onOpenTerminal} className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]">
          {tr("免密终端")}
        </button>
      )}
      {onOpenDesktop && (
        <button type="button" onClick={onOpenDesktop} className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]">
          {tr("远程桌面")}
        </button>
      )}
      {onOpenPortal && (
        <button type="button" onClick={onOpenPortal} className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]">
          {tr("系统工作台")}
        </button>
      )}
    </div>
  );
}

export function CommandKpiStrip({
  vpsNodes,
  egress,
  k3s,
  nodes,
  knowledge,
  onlineSpokes,
  hostNameMap,
  wanSparkline,
  onOpenEgress,
  onOpenCompute,
  onOpenStorage,
  onOpenAI,
}: {
  vpsNodes: FleetNode[];
  egress: EgressAuditResult | null;
  k3s?: SpokeK3sSnapshot;
  nodes: FleetNode[];
  knowledge?: SpokeKnowledgeSnapshot;
  onlineSpokes: SpokePresence[];
  hostNameMap: Record<string, string>;
  wanSparkline: number[];
  onOpenEgress: () => void;
  onOpenCompute: () => void;
  onOpenStorage: () => void;
  onOpenAI: () => void;
}) {
  const vpsOnline = vpsNodes.filter((v) => v.online).length;
  const k3sFleet = nodes.filter(
    (n) => (n.tags ?? []).some((t) => t.toLowerCase() === "k3s") || (n.group ?? "").toLowerCase().includes("k3s"),
  );
  const k3sSleeping = k3sFleet.length > 0 && k3sFleet.every((n) => !n.online);
  const k3sTone: TelemetryTone = k3sSleeping
    ? "offline"
    : k3s && (k3s.unhealthyCount ?? 0) === 0
      ? "ok"
      : k3s
        ? "warn"
        : "default";

  const knowledgeVal = knowledge?.lancedb?.online
    ? knowledge.lancedb.chunks.toLocaleString("en-US")
    : knowledge?.qmd
      ? knowledge.qmd.activeDocs.toLocaleString("en-US")
      : tr("待同步");
  const knowledgeUnit = knowledge?.lancedb?.online
    ? tr("向量切片")
    : knowledge?.qmd
      ? tr("篇文档")
      : undefined;
  const embs = knowledge?.vectorWorkflow?.embedders;
  const knowledgeDetail =
    embs && embs.length > 0
      ? tr("{0}/{1} 算力在线 · 记忆 {2} 条", embs.filter((e) => e.online).length, embs.length, knowledge?.memfw?.memories.toLocaleString("en-US") ?? "-")
      : knowledge?.memfw
        ? tr("记忆 {0} 条 · {1} 条待审", knowledge.memfw.memories.toLocaleString("en-US"), knowledge.memfw.pendingCandidates)
        : "—";

  const tileBtnCls =
    "u5-tactile block w-full text-left rounded-[var(--u5-r-sm)] focus-visible:outline-none focus-visible:shadow-[var(--u5-focus-ring)]";

  return (
    <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
      <button type="button" onClick={onOpenEgress} className={tileBtnCls}>
        <KpiMetricTile
          className="h-full bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)] transition-colors hover:bg-[var(--u5-hover)]"
          label={tr("三路出口与 VPS")}
          value={`${vpsOnline}/${vpsNodes.length}`}
          unit={tr("台云节点")}
          tone={vpsNodes.length > 0 && vpsOnline === vpsNodes.length ? "ok" : vpsOnline > 0 ? "blue" : "warn"}
          sparkline={wanSparkline}
          detail={(egress?.lanes ?? []).map((l) => `${resolveEgressLane(l.id)} ${l.grade || "-"}`).join(" / ") || tr("探测中…")}
        />
      </button>

      <button type="button" onClick={onOpenCompute} className={tileBtnCls}>
        <KpiMetricTile
          className="h-full bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)] transition-colors hover:bg-[var(--u5-hover)]"
          label={tr("K3s 与容器")}
          value={k3sSleeping ? `0/${k3sFleet.length}` : k3s ? `${k3s.readyNodes}/${k3s.nodeCount}` : tr("待同步")}
          unit={k3sSleeping || k3s ? tr("节点") : undefined}
          tone={k3sTone}
          detail={
            k3sSleeping
              ? tr("低功耗休眠中")
              : k3s
                ? tr("运行 {0}/{1} 实例 · {2} 块分布式卷", k3s.runningPods, k3s.totalPods, k3s.longhorn?.length ?? 0)
                : "—"
          }
        />
      </button>

      <button type="button" onClick={onOpenStorage} className={tileBtnCls}>
        <KpiMetricTile
          className="h-full bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)] transition-colors hover:bg-[var(--u5-hover)]"
          label={tr("知识库 / 向量流")}
          value={knowledgeVal}
          unit={knowledgeUnit}
          tone={knowledge?.lancedb?.online || knowledge?.qmd ? "blue" : "default"}
          detail={knowledgeDetail}
        />
      </button>

      <button type="button" onClick={onOpenAI} className={tileBtnCls}>
        <KpiMetricTile
          className="h-full bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)] transition-colors hover:bg-[var(--u5-hover)]"
          label={tr("AI 控制面")}
          value={onlineSpokes.length > 0 ? onlineSpokes.length : 0}
          unit={onlineSpokes.length > 0 ? tr("条执行通道在线") : tr("通道离线")}
          tone={onlineSpokes.length > 0 ? "ok" : "warn"}
          detail={
            onlineSpokes.length > 0
              ? onlineSpokes.map((s) => resolveMachineLabel(s.id, hostNameMap)).join(" / ")
              : tr("等待执行节点接入")
          }
        />
      </button>
    </section>
  );
}

export function EgressProfilePanel({
  egress,
  onOpenEgress,
}: {
  egress: EgressAuditResult | null;
  onOpenEgress: () => void;
}) {
  const lanes = egress?.lanes ?? [];
  const allOnline = lanes.length > 0 && lanes.every((l) => l.online);
  return (
    <InstrumentPanel
      title={tr("三路出口实时画像")}
      tone={lanes.length === 0 ? "blue" : allOnline ? "ok" : "warn"}
      badge={lanes.length > 0 ? `${lanes.filter((l) => l.online).length}/${lanes.length}` : undefined}
      badgeTone={allOnline ? "ok" : "warn"}
      actions={
        <button type="button" onClick={onOpenEgress} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
          {tr("查看出口详情")}
        </button>
      }
    >
      {lanes.length > 0 ? (
        <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
          {lanes.map((l) => (
            <div key={l.id} className="flex h-[38px] items-center justify-between gap-3 text-[length:var(--u5-fs-xs)]">
              <div className="flex min-w-0 items-center gap-2.5">
                <span className={`h-2 w-2 shrink-0 rounded-full ${l.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                <span className="shrink-0 whitespace-nowrap font-medium text-[var(--u5-ink)]">
                  {resolveEgressLane(l.id, l.label)}
                </span>
                <span className="u5-mono truncate text-[var(--u5-ink-3)]">{l.ip || "-"}</span>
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
                  <span
                    className={`u5-mono u5-badge font-semibold ${
                      l.grade === "A"
                        ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                        : l.grade === "B"
                          ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                          : "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                    }`}
                  >
                    {l.grade}
                  </span>
                )}
              </div>
            </div>
          ))}
        </div>
      ) : (
        <InstrumentSkeleton lines={3} minHeightClass="min-h-[114px]" />
      )}
    </InstrumentPanel>
  );
}

export function NasFleetPanel({
  nasList,
  onOpenStorage,
}: {
  nasList: MergedNasNode[];
  onOpenStorage: () => void;
}) {
  const onlineNas = nasList.filter((n) => n.online).length;
  const totalMem = nasList.reduce((acc, n) => acc + (typeof n.memTotalGb === "number" ? n.memTotalGb : 0), 0);
  const usedMem = nasList.reduce((acc, n) => acc + (typeof n.memUsedGb === "number" ? n.memUsedGb : 0), 0);
  const memSegments: CapacitySegment[] =
    totalMem > 0
      ? [
          { id: "used", label: tr("已用内存"), value: usedMem, tone: usedMem / totalMem >= 0.85 ? "warn" : "blue" },
          { id: "free", label: tr("可用内存"), value: Math.max(0, totalMem - usedMem), tone: "ok" },
        ]
      : [];

  return (
    <InstrumentPanel
      title={tr("NAS 存储集群")}
      tone={nasList.length === 0 ? "offline" : onlineNas === nasList.length ? "ok" : "warn"}
      badge={`${onlineNas}/${nasList.length}`}
      badgeTone={nasList.length > 0 && onlineNas === nasList.length ? "ok" : "default"}
      actions={
        <button type="button" onClick={onOpenStorage} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
          {tr("查看 RAID 与物理盘")}
        </button>
      }
    >
      {nasList.length === 0 ? (
        <ActionEmptyState
          title={tr("待同步")}
          detail={tr("等待存储节点上报 RAID 与磁盘遥测")}
          actionLabel={tr("查看 RAID 与物理盘")}
          onAction={onOpenStorage}
        />
      ) : (
        <div className="flex flex-col gap-3">
          {memSegments.length > 0 && <SegmentedCapacityBar total={totalMem} segments={memSegments} unit="GB" heightClass="h-2" />}
          <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            {nasList.map((n) => (
              <div key={n.profile} className="flex items-center justify-between gap-3 py-2.5">
                <div className="flex min-w-0 items-center gap-2">
                  <span className={`h-2 w-2 shrink-0 rounded-full ${n.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                  <span className="truncate font-medium text-[var(--u5-ink)]">{n.name || n.profile.toUpperCase()}</span>
                  {n.dockerAvailable && (
                    <span className="u5-mono text-[var(--u5-ink-3)]">Docker {n.dockerRunning ?? 0}/{n.dockerTotal ?? 0}</span>
                  )}
                </div>
                <div className="u5-mono flex shrink-0 items-center gap-3 text-[var(--u5-ink-2)]">
                  {typeof n.tempC === "number" && <span>{Math.round(n.tempC)}°C</span>}
                  {typeof n.memUsedGb === "number" && typeof n.memTotalGb === "number" && (
                    <span>{n.memUsedGb.toFixed(1)}/{n.memTotalGb.toFixed(1)}G</span>
                  )}
                  <span>{tr("物理磁盘")} {n.disks?.length ?? 0}</span>
                </div>
              </div>
            ))}
          </div>
        </div>
      )}
    </InstrumentPanel>
  );
}

export function RecentActionsLedger({
  recent,
  hostNameMap,
  onOpenAI,
}: {
  recent: ActionAuditRecord[];
  hostNameMap: Record<string, string>;
  onOpenAI: () => void;
}) {
  return (
    <InstrumentPanel
      className="lg:col-span-6"
      title={tr("最近控制面动作")}
      badge={recent.length > 0 ? String(recent.length) : undefined}
      actions={
        <button type="button" onClick={onOpenAI} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
          {tr("查看全部审计")}
        </button>
      }
    >
      {recent.length === 0 ? (
        <ActionEmptyState
          title={tr("暂无控制面执行记录")}
          detail={tr("AI 通过 CLI 或 MCP 调用后会实时记录在此。")}
          actionLabel={tr("查看全部审计")}
          onAction={onOpenAI}
        />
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
                <span className="u5-mono shrink-0 whitespace-nowrap text-[var(--u5-ink-3)]">
                  {item.actorLabel} · {item.durationLabel}
                </span>
              </div>
            );
          })}
        </div>
      )}
    </InstrumentPanel>
  );
}
