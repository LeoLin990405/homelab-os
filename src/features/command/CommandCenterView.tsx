import { useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode } from "../../types/network";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { fmtCompactRate } from "../../lib/format";
import {
  fetchEgressAudit,
  fetchV2Actions,
  type ActionAuditRecord,
  type EgressAuditResult,
  type SpokePresence,
} from "../../engine/api/controlPlaneApi";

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
  severity: "critical" | "warn";
  text: string;
  target: "machines" | "compute" | "egress";
}

function gatherAlerts(nodes: FleetNode[], wanOnline: boolean, unhealthyPods: number): AlertRow[] {
  const out: AlertRow[] = [];
  if (!wanOnline) {
    out.push({ id: "wan", source: tr("主路由出口"), severity: "critical", text: tr("WAN 未连接"), target: "egress" });
  }
  for (const n of nodes) {
    if (!n.online) {
      if (n.powerMode === "on-demand") continue;
      out.push({ id: `off-${n.id}`, source: n.name, severity: "critical", text: tr("离线节点"), target: "machines" });
      continue;
    }
    const hot = n.maxTempC ?? n.tempC;
    if (typeof hot === "number" && hot >= 70) {
      out.push({
        id: `tmp-${n.id}`,
        source: n.name,
        severity: hot >= 80 ? "critical" : "warn",
        text: `${tr("温度偏高")} ${Math.round(hot)}°C`,
        target: "machines",
      });
    }
    if ((n.failedUnits ?? 0) > 0) {
      out.push({
        id: `fu-${n.id}`,
        source: n.name,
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
          severity: v.usedPct >= 92 ? "critical" : "warn",
          text: `${tr("磁盘高占用")} ${v.mount} ${Math.round(v.usedPct)}%`,
          target: "machines",
        });
      }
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

export function CommandCenterView({
  onOpenEgress,
  onOpenMachines,
  onOpenStorage,
  onOpenCompute,
  onOpenNetwork,
  onOpenAI,
}: {
  onOpenEgress: () => void;
  onOpenMachines: () => void;
  onOpenStorage: () => void;
  onOpenCompute: () => void;
  onOpenNetwork: () => void;
  onOpenAI: () => void;
}) {
  const { router, wanOnline, mihomo, fleetNodes, spoke, clients } = useTelemetrySlice(selectCommandSlice, shallowEqual);
  const [spokes, setSpokes] = useState<SpokePresence[]>([]);
  const [recent, setRecent] = useState<ActionAuditRecord[]>([]);
  const [egress, setEgress] = useState<EgressAuditResult | null>(null);

  useEffect(() => {
    const ctrl = new AbortController();
    fetchV2Actions(ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          setSpokes(res.spokes ?? []);
          setRecent((res.recent ?? []).slice(0, 6));
        }
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load v2 actions summary", err);
      });
    fetchEgressAudit(false, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setEgress(res);
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load egress summary", err);
      });
    return () => ctrl.abort();
  }, []);

  const nodes = useMemo(() => fleetNodes ?? [], [fleetNodes]);
  const onlineMachines = useMemo(() => nodes.filter((n) => n.online).length, [nodes]);
  const k3s = spoke?.k3s;
  const nasList = spoke?.nas ?? [];
  const onlineSpokes = spokes.filter((s) => s.online);
  const alerts = useMemo(
    () => gatherAlerts(nodes, wanOnline, k3s?.unhealthyCount ?? 0),
    [nodes, wanOnline, k3s?.unhealthyCount],
  );
  const vpsNodes = useMemo(
    () => nodes.filter((n) => (n.tags ?? []).includes("vps") || (n.group ?? "").includes("VPS")),
    [nodes],
  );
  const onlineClients = clients.filter((c) => c.online).length;
  const nasContainers = nasList.reduce((s, n) => s + (n.dockerRunning ?? 0), 0);
  const upRate = fmtCompactRate(router.wan1UpMbps ?? 0);
  const downRate = fmtCompactRate(router.wan1DownMbps ?? 0);

  return (
    <div className="u5-pane-scroll mx-auto flex w-full max-w-[1440px] flex-1 flex-col gap-7 px-4 py-5 md:px-8 md:py-7">
      {/* Executive Asymmetric Hero Instrument */}
      <section className="grid grid-cols-1 gap-6 border-b border-[var(--u5-hairline)] pb-6 lg:grid-cols-12">
        <div className="flex flex-col justify-between gap-5 lg:col-span-7">
          <div className="flex flex-col gap-1">
            <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-3)]">
              {tr("Homelab 整机总控台")}
            </span>
            <div className="flex flex-wrap items-baseline gap-4">
              <span className="u5-mono text-[length:var(--u5-fs-hero-lg)] font-semibold leading-none tracking-tight text-[var(--u5-ink)]">
                {onlineMachines}/{nodes.length}
              </span>
              <span className="text-[length:var(--u5-fs-md)] text-[var(--u5-ink-2)]">
                {tr("全网节点在线")}
              </span>
              <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("局域网终端")} {onlineClients}
              </span>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-x-6 gap-y-2 border-t border-[var(--u5-hairline)] pt-4 u5-mono text-[length:var(--u5-fs-sm)]">
            <span className="text-[var(--rate-up)]">↑ {upRate}</span>
            <span className="text-[var(--rate-down)]">↓ {downRate}</span>
            <span className={wanOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>
              {wanOnline ? tr("WAN 在线") : tr("WAN 未连接")}
            </span>
            <span className="text-[var(--u5-ink-2)]">
              {mihomo.online ? `sing-box ${mihomo.mode} (${mihomo.activeConnections ?? 0})` : tr("离线")}
            </span>
            <span className={onlineSpokes.length > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}>
              {onlineSpokes.length > 0
                ? tr("双向 Spoke 在线 ({0})", onlineSpokes.map((s) => s.id).join(", "))
                : tr("等待双向 Spoke 接入")}
            </span>
          </div>
        </div>

        <div className="flex flex-col justify-between gap-3 border-t border-[var(--u5-hairline)] pt-4 lg:col-span-5 lg:border-l lg:border-t-0 lg:pl-6 lg:pt-0">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {alerts.length > 0 ? `${tr("待处理异常与告警")} (${alerts.length})` : tr("全网运行态势")}
            </span>
            <button type="button" onClick={onOpenEgress} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
              {tr("出口情报室")}
            </button>
          </div>
          {alerts.length === 0 ? (
            <div className="flex flex-1 items-center rounded-[var(--u5-r-xs)] bg-[var(--u5-ok-soft)] px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-ok)]">
              {tr("全网正常")}
            </div>
          ) : (
            <div className="flex flex-col divide-y divide-[var(--u5-hairline)]">
              {alerts.slice(0, 4).map((a) => (
                <button
                  key={a.id}
                  type="button"
                  onClick={() => {
                    if (a.target === "compute") onOpenCompute();
                    else if (a.target === "egress") onOpenEgress();
                    else onOpenMachines();
                  }}
                  className="flex items-center justify-between gap-3 py-2 text-left transition hover:bg-[var(--u5-hover)]"
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <span className={`h-2 w-2 shrink-0 rounded-full ${a.severity === "critical" ? "bg-[var(--u5-bad)]" : "bg-[var(--u5-warn)]"}`} />
                    <span className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">{a.source}</span>
                  </div>
                  <span className={`u5-mono shrink-0 text-[length:var(--u5-fs-xs)] ${a.severity === "critical" ? "text-[var(--u5-bad)]" : "text-[var(--u5-warn)]"}`}>
                    {a.text}
                  </span>
                </button>
              ))}
            </div>
          )}
        </div>
      </section>

      {/* Four Architectural Domain Ledgers */}
      <section className="grid grid-cols-1 gap-6 lg:grid-cols-2">
        {/* Domain 1: Coffee IP Egress & VPS */}
        <div className="flex flex-col gap-3 border-b border-[var(--u5-hairline)] pb-5">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("三路出口与 VPS")}</span>
            <button type="button" onClick={onOpenEgress} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
              {tr("打开 Coffee IP 面板")}
            </button>
          </div>
          <div className="divide-y divide-[var(--u5-hairline)]">
            {(egress?.lanes ?? []).map((l) => (
              <div key={l.id} className="flex items-center justify-between gap-3 py-2 text-[length:var(--u5-fs-xs)]">
                <div className="flex min-w-0 items-center gap-2">
                  <span className={`h-2 w-2 shrink-0 rounded-full ${l.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                  <span className="font-medium text-[var(--u5-ink)]">{l.label}</span>
                  <span className="truncate u5-mono text-[var(--u5-ink-3)]">{l.ip || "-"}</span>
                </div>
                <div className="flex shrink-0 items-center gap-2.5 u5-mono">
                  <span className="text-[var(--u5-ink-2)]">{l.ipType || "-"}</span>
                  {l.grade && <span className="font-semibold text-[var(--u5-ok)]">{l.grade}</span>}
                </div>
              </div>
            ))}
            <div className="flex items-center justify-between py-2 text-[length:var(--u5-fs-xs)]">
              <span className="text-[var(--u5-ink-3)]">{tr("云端 VPS 矩阵")}</span>
              <span className="u5-mono text-[var(--u5-ok)]">
                {vpsNodes.filter((v) => v.online).length}/{vpsNodes.length} {tr("在线")}
              </span>
            </div>
          </div>
        </div>

        {/* Domain 2: Compute K3s & NAS Docker */}
        <div className="flex flex-col gap-3 border-b border-[var(--u5-hairline)] pb-5">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("K3s 与容器")}</span>
            <button type="button" onClick={onOpenCompute} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
              {tr("进入集群管理")}
            </button>
          </div>
          <div className="divide-y divide-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            <div className="flex items-center justify-between py-2">
              <span className="text-[var(--u5-ink-2)]">{tr("K3s 节点")}</span>
              <span className="u5-mono font-medium text-[var(--u5-ok)]">
                {k3s ? `${k3s.readyNodes}/${k3s.nodeCount}` : tr("待同步")}
              </span>
            </div>
            <div className="flex items-center justify-between py-2">
              <span className="text-[var(--u5-ink-2)]">{tr("运行中 Pod")}</span>
              <span className="u5-mono text-[var(--u5-ink)]">
                {k3s ? `${k3s.runningPods}/${k3s.totalPods}` : "-"}
              </span>
            </div>
            <div className="flex items-center justify-between py-2">
              <span className="text-[var(--u5-ink-2)]">{tr("NAS 容器")}</span>
              <span className="u5-mono text-[var(--u5-ink)]">{nasContainers}</span>
            </div>
            <div className="flex items-center justify-between py-2">
              <span className="text-[var(--u5-ink-2)]">{tr("网关与代理")}</span>
              <button type="button" onClick={onOpenNetwork} className="text-[var(--u5-blue)] hover:underline">
                {router.model}
              </button>
            </div>
          </div>
        </div>

        {/* Domain 3: Dual NAS Storage */}
        <div className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("双 NAS 存储")}</span>
            <button type="button" onClick={onOpenStorage} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
              {tr("查看 RAID 与物理盘")}
            </button>
          </div>
          <div className="divide-y divide-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            {nasList.length === 0 ? (
              <div className="py-3 text-[var(--u5-ink-3)]">{tr("待同步")}</div>
            ) : (
              nasList.map((n) => (
                <div key={n.profile} className="flex items-center justify-between gap-3 py-2.5">
                  <div className="flex items-center gap-2">
                    <span className={`h-2 w-2 rounded-full ${n.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                    <span className="font-medium text-[var(--u5-ink)]">{n.name || n.profile.toUpperCase()}</span>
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
            {spoke?.knowledge && (
              <div className="flex items-center justify-between gap-3 py-2.5">
                <span className="font-medium text-[var(--u5-ink-2)]">{tr("知识库 / 记忆")}</span>
                <span className="u5-mono text-[var(--u5-ink)]">
                  QMD {(spoke.knowledge.qmd?.activeDocs ?? 0).toLocaleString("en-US")} · memfw {(spoke.knowledge.memfw?.memories ?? 0).toLocaleString("en-US")}
                </span>
              </div>
            )}
          </div>
        </div>

        {/* Domain 4: AI Native Control Plane & Recent Actions */}
        <div className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("最近控制面动作")}</span>
            <button type="button" onClick={onOpenAI} className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline">
              {tr("查看全部审计")}
            </button>
          </div>
          {recent.length === 0 ? (
            <span className="py-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("暂无控制面执行记录，Web 按钮或 AI MCP 调用后会实时记录在此。")}
            </span>
          ) : (
            <div className="divide-y divide-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
              {recent.map((r) => (
                <div key={r.id} className="flex items-center justify-between gap-2 py-2">
                  <div className="flex min-w-0 items-center gap-2">
                    <span className={`u5-mono font-medium ${r.status === "ok" ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
                      {r.status}
                    </span>
                    <span className="truncate u5-mono text-[var(--u5-ink)]">{r.action}</span>
                  </div>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">
                    {r.actor} · {r.durationMs}ms
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      </section>
    </div>
  );
}
