import { useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode } from "../../types/network";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { fetchV2Actions, type ActionAuditRecord, type SpokePresence } from "../../engine/api/controlPlaneApi";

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
  target: "machines" | "compute" | "network";
}

function gatherAlerts(nodes: FleetNode[], wanOnline: boolean, unhealthyPods: number): AlertRow[] {
  const out: AlertRow[] = [];
  if (!wanOnline) {
    out.push({ id: "wan", source: tr("主路由出口"), severity: "critical", text: tr("WAN 未连接"), target: "network" });
  }
  for (const n of nodes) {
    if (!n.online) {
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
  onOpenMachines,
  onOpenStorage,
  onOpenCompute,
  onOpenNetwork,
  onOpenAI,
}: {
  onOpenMachines: () => void;
  onOpenStorage: () => void;
  onOpenCompute: () => void;
  onOpenNetwork: () => void;
  onOpenAI: () => void;
}) {
  const { router, wanOnline, mihomo, fleetNodes, spoke, clients } = useTelemetrySlice(selectCommandSlice, shallowEqual);
  const [spokes, setSpokes] = useState<SpokePresence[]>([]);
  const [recent, setRecent] = useState<ActionAuditRecord[]>([]);

  useEffect(() => {
    const ctrl = new AbortController();
    fetchV2Actions(ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          setSpokes(res.spokes ?? []);
          setRecent((res.recent ?? []).slice(0, 8));
        }
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load v2 actions summary", err);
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
  const groups = useMemo(() => {
    const map = new Map<string, { label: string; online: number; total: number }>();
    for (const n of nodes) {
      const g = n.group || tr("其他节点");
      const cur = map.get(g) ?? { label: g, online: 0, total: 0 };
      cur.total++;
      if (n.online) cur.online++;
      map.set(g, cur);
    }
    return Array.from(map.values());
  }, [nodes]);

  const onlineClients = clients.filter((c) => c.online).length;
  const nasContainers = nasList.reduce((s, n) => s + (n.dockerRunning ?? 0), 0);

  return (
    <div className="u5-pane-scroll mx-auto flex w-full max-w-[1440px] flex-1 flex-col gap-5 px-4 py-4 md:px-7 md:py-6">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-0.5">
          <h1 className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
            {tr("Homelab 整机总控台")}
          </h1>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {router.model} · {tr("{0}/{1} 在线", onlineMachines, nodes.length)} ·{" "}
            {onlineSpokes.length > 0
              ? tr("双向 Spoke 在线 ({0})", onlineSpokes.map((s) => s.id).join(", "))
              : tr("等待双向 Spoke 接入")}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <span
            className={`u5-mono u5-badge ${
              alerts.length > 0 ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
            }`}
          >
            {alerts.length > 0 ? `${tr("健康告警")} ${alerts.length}` : tr("全网正常")}
          </span>
          <button
            type="button"
            onClick={onOpenAI}
            className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
          >
            {tr("AI 原生控制面")}
          </button>
        </div>
      </div>

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
        <button type="button" onClick={onOpenMachines} className="u5-m-card flex flex-col gap-1 p-4 text-left transition hover:bg-[var(--u5-hover)]">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("机器矩阵")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ok)]">
            {onlineMachines}/{nodes.length}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("局域网终端")} {onlineClients}
          </span>
        </button>

        <button type="button" onClick={onOpenCompute} className="u5-m-card flex flex-col gap-1 p-4 text-left transition hover:bg-[var(--u5-hover)]">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("K3s 与容器")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
            {k3s ? `${k3s.readyNodes}/${k3s.nodeCount} · ${k3s.runningPods}/${k3s.totalPods}` : tr("待同步")}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            NAS Docker {nasContainers}
          </span>
        </button>

        <button type="button" onClick={onOpenStorage} className="u5-m-card flex flex-col gap-1 p-4 text-left transition hover:bg-[var(--u5-hover)]">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("双 NAS 存储")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
            {nasList.filter((n) => n.online).length}/{Math.max(2, nasList.length)}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {spoke?.stale ? tr("缓存陈旧") : "fnos-cli + Prometheus"}
          </span>
        </button>

        <button type="button" onClick={onOpenNetwork} className="u5-m-card flex flex-col gap-1 p-4 text-left transition hover:bg-[var(--u5-hover)]">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("网关与代理")}</span>
          <span className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${wanOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
            {wanOnline ? tr("WAN 在线") : tr("WAN 未连接")}
          </span>
          <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {mihomo.online ? `${mihomo.mode} · ${mihomo.activeConnections ?? 0}` : tr("离线")}
          </span>
        </button>

        <button type="button" onClick={onOpenAI} className="u5-m-card flex flex-col gap-1 p-4 text-left transition hover:bg-[var(--u5-hover)]">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("AI 与 Spoke")}</span>
          <span className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${onlineSpokes.length > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
            {onlineSpokes.length > 0 ? tr("{0} 个在线", onlineSpokes.length) : tr("未连接")}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("原生 30 工具 MCP")}
          </span>
        </button>
      </div>

      {alerts.length > 0 && (
        <section className="u5-m-card flex flex-col gap-2.5 p-4">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-warn)]">
            {tr("待处理异常与告警")} ({alerts.length})
          </span>
          <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
            {alerts.map((a) => (
              <button
                key={a.id}
                type="button"
                onClick={() => {
                  if (a.target === "compute") onOpenCompute();
                  else if (a.target === "network") onOpenNetwork();
                  else onOpenMachines();
                }}
                className="flex items-center justify-between gap-2 rounded-[6px] border border-[var(--u5-hairline)] px-3 py-2 text-left transition hover:bg-[var(--u5-hover)]"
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
        </section>
      )}

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <section className="u5-m-card flex flex-col gap-3 p-4">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("分组在线概况")}</span>
            <button type="button" onClick={onOpenMachines} className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
              {tr("进入机器矩阵")}
            </button>
          </div>
          <div className="flex flex-col divide-y divide-[var(--u5-hairline)]">
            {groups.map((g) => (
              <div key={g.label} className="flex items-center justify-between py-2 text-[length:var(--u5-fs-sm)]">
                <span className="text-[var(--u5-ink)]">{g.label}</span>
                <span className={`u5-mono ${g.online === g.total ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                  {g.online}/{g.total}
                </span>
              </div>
            ))}
          </div>
        </section>

        <section className="u5-m-card flex flex-col gap-3 p-4">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("最近控制面动作")}</span>
            <button type="button" onClick={onOpenAI} className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
              {tr("查看全部审计")}
            </button>
          </div>
          {recent.length === 0 ? (
            <span className="py-4 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("暂无控制面执行记录，Web 按钮或 AI MCP 调用后会实时记录在此。")}
            </span>
          ) : (
            <div className="flex flex-col divide-y divide-[var(--u5-hairline)]">
              {recent.map((r) => (
                <div key={r.id} className="flex items-center justify-between gap-2 py-2 text-[length:var(--u5-fs-xs)]">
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
        </section>
      </div>
    </div>
  );
}
