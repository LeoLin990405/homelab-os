import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeSnapshot } from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";
import {
  ActionEmptyState,
  InstrumentPanel,
  KpiMetricTile,
  PrecisionGauge,
  SegmentedCapacityBar,
} from "../../components/v5/UniFiPrimitives";
import { K3sStorageWorkloadsSection } from "./K3sStorageWorkloadsSection";
import { K3sNasDockerSection } from "./K3sNasDockerSection";

function safeUrl(raw?: string): string | undefined {
  if (!raw) return undefined;
  const first = raw.trim().split(/\s+/)[0];
  return /^https?:\/\//i.test(first) ? first : undefined;
}

function humanK3sRoles(roles?: string[]): string {
  if (!roles || roles.length === 0) return tr("工作节点");
  return roles
    .map((r) => {
      const low = r.toLowerCase();
      if (low.includes("control") || low.includes("master")) return tr("主控节点");
      if (low.includes("etcd")) return tr("元数据节点");
      if (low.includes("worker")) return tr("工作节点");
      return r;
    })
    .filter((v, i, arr) => arr.indexOf(v) === i)
    .join(" / ");
}

function shortK3sNodeName(name: string): string {
  return name.replace(/^ubuntu-m720q-/i, "");
}

function cleanDevUrlDisplay(raw: string): string {
  const first = raw.trim().split(/\s+\/\s+|\s+\(/)[0] || raw.trim();
  return first.replace(/^https?:\/\//i, "");
}

function formatAgeLabel(ageSec?: number): string {
  if (typeof ageSec !== "number" || ageSec < 0) return "";
  if (ageSec < 60) return tr("{0} 秒前", Math.round(ageSec));
  if (ageSec < 3600) return tr("{0} 分钟前", Math.round(ageSec / 60));
  return tr("{0} 小时前", Math.round(ageSec / 3600));
}

function K3sSummaryKpis({
  k3s,
  k3sAllSleeping,
  sleepNodeCount,
  k3sFleetNodes,
}: {
  k3s: NonNullable<SpokeSnapshot["k3s"]>;
  k3sAllSleeping: boolean;
  sleepNodeCount: number;
  k3sFleetNodes: FleetNode[];
}) {
  const fleetMem = useMemo(() => {
    let totalGb = 0;
    let usedGb = 0;
    let maxLoad = 0;
    let maxTemp = 0;
    let onlineCount = 0;
    for (const n of k3sFleetNodes) {
      if (!n.online) continue;
      onlineCount += 1;
      if (typeof n.memTotalGb === "number" && n.memTotalGb > 0) {
        totalGb += n.memTotalGb;
        usedGb += n.memUsedGb ?? 0;
      }
      if (typeof n.load1 === "number" && n.load1 > maxLoad) maxLoad = n.load1;
      const t = n.maxTempC ?? n.tempC ?? 0;
      if (t > maxTemp) maxTemp = t;
    }
    return {
      totalGb,
      usedGb,
      freeGb: Math.max(0, totalGb - usedGb),
      usedPct: totalGb > 0 ? Math.round((usedGb / totalGb) * 100) : 0,
      maxLoad,
      maxTemp,
      onlineCount,
    };
  }, [k3sFleetNodes]);

  const readyPct = k3sAllSleeping
    ? 0
    : k3s.nodeCount > 0
      ? Math.round((k3s.readyNodes / k3s.nodeCount) * 100)
      : 0;
  const podRunPct = k3sAllSleeping
    ? 0
    : k3s.totalPods > 0
      ? Math.round((k3s.runningPods / k3s.totalPods) * 100)
      : 0;
  const succeededTotal = (k3s.namespaces ?? []).reduce((acc, ns) => acc + (ns.succeeded ?? 0), 0);
  const otherPods = Math.max(0, k3s.totalPods - k3s.runningPods - k3s.unhealthyCount - succeededTotal);

  return (
    <div className="flex flex-col gap-3">
      {k3sAllSleeping && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-4 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          <div className="flex items-center gap-2">
            <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--u5-offline)]" />
            <span className="font-medium text-[var(--u5-ink)]">
              {tr("K3s 集群当前处于低功耗休眠（0/{0} 节点在线）", sleepNodeCount)}
            </span>
          </div>
          <span className="text-[var(--u5-ink-3)]">
            {tr("下方为休眠前最后一次集群快照，唤醒全力模式后自动恢复实时同步")}
          </span>
        </div>
      )}

      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <KpiMetricTile
          label={tr("K3s 节点")}
          value={k3sAllSleeping ? `0/${sleepNodeCount}` : `${k3s.readyNodes}/${k3s.nodeCount}`}
          tone={k3sAllSleeping ? "offline" : k3s.readyNodes === k3s.nodeCount ? "ok" : "warn"}
        />
        <KpiMetricTile
          label={tr("运行中 Pod")}
          value={k3sAllSleeping ? tr("已休眠") : `${k3s.runningPods}/${k3s.totalPods}`}
          tone={k3sAllSleeping ? "offline" : "blue"}
        />
        <KpiMetricTile
          label={tr("异常 Pod")}
          value={k3s.unhealthyCount}
          tone={k3s.unhealthyCount > 0 ? "warn" : "ok"}
        />
        <KpiMetricTile
          label={tr("命名空间")}
          value={k3s.namespaces?.length ?? 0}
          tone="default"
        />
      </div>

      {!k3sAllSleeping && (
        <div className="grid grid-cols-1 gap-3 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4 shadow-[var(--u5-shadow-card)] lg:grid-cols-12">
          <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4 lg:col-span-6">
            <PrecisionGauge
              label={tr("K3s 节点")}
              value={readyPct}
              max={100}
              unit="%"
              tone={readyPct === 100 ? "ok" : "warn"}
              sublabel={`${k3s.readyNodes}/${k3s.nodeCount}`}
            />
            <PrecisionGauge
              label={tr("运行中 Pod")}
              value={podRunPct}
              max={100}
              unit="%"
              tone={k3s.unhealthyCount > 0 ? "warn" : "blue"}
              sublabel={`${k3s.runningPods}/${k3s.totalPods}`}
            />
            {fleetMem.totalGb > 0 && (
              <PrecisionGauge
                label={tr("内存占用")}
                value={fleetMem.usedPct}
                max={100}
                unit="%"
                warnAt={78}
                badAt={90}
                sublabel={`${fleetMem.usedGb.toFixed(1)}/${fleetMem.totalGb.toFixed(0)}G`}
              />
            )}
            {fleetMem.maxTemp > 0 && (
              <PrecisionGauge
                label={tr("温度")}
                value={fleetMem.maxTemp}
                max={100}
                unit="°C"
                warnAt={68}
                badAt={80}
                sublabel={fleetMem.maxLoad > 0 ? `${tr("负载")} ${fleetMem.maxLoad.toFixed(2)}` : undefined}
              />
            )}
          </div>

          <div className="flex flex-col justify-center gap-3 lg:col-span-6 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-5">
            {k3s.totalPods > 0 && (
              <div className="flex flex-col gap-1.5">
                <div className="u5-mono flex items-center justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  <span className="font-medium text-[var(--u5-ink-2)]">{tr("运行中 Pod")}</span>
                  <span>{k3s.runningPods}/{k3s.totalPods}</span>
                </div>
                <SegmentedCapacityBar
                  total={k3s.totalPods}
                  unit=""
                  heightClass="h-2"
                  segments={[
                    { id: "run", label: tr("运行中"), value: k3s.runningPods, tone: "ok", displayValue: String(k3s.runningPods) },
                    ...(succeededTotal > 0
                      ? [{ id: "ok", label: tr("已完成"), value: succeededTotal, tone: "blue" as const, displayValue: String(succeededTotal) }]
                      : []),
                    ...(k3s.unhealthyCount > 0
                      ? [{ id: "bad", label: tr("异常 Pod"), value: k3s.unhealthyCount, tone: "warn" as const, displayValue: String(k3s.unhealthyCount) }]
                      : []),
                    ...(otherPods > 0
                      ? [{ id: "other", label: tr("未知"), value: otherPods, tone: "offline" as const, displayValue: String(otherPods) }]
                      : []),
                  ]}
                />
              </div>
            )}

            {fleetMem.totalGb > 0 && (
              <div className="flex flex-col gap-1.5">
                <div className="u5-mono flex items-center justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  <span className="font-medium text-[var(--u5-ink-2)]">{tr("CPU / 内存")}</span>
                  <span>
                    {fleetMem.usedGb.toFixed(1)} / {fleetMem.totalGb.toFixed(0)} GB ({fleetMem.usedPct}%)
                  </span>
                </div>
                <SegmentedCapacityBar
                  total={fleetMem.totalGb}
                  unit="GB"
                  heightClass="h-2"
                  segments={[
                    {
                      id: "used",
                      label: tr("内存占用"),
                      value: fleetMem.usedGb,
                      tone: fleetMem.usedPct >= 85 ? "warn" : "blue",
                      displayValue: `${fleetMem.usedGb.toFixed(1)} GB`,
                    },
                    {
                      id: "free",
                      label: tr("空闲"),
                      value: fleetMem.freeGb,
                      tone: "ok",
                      displayValue: `${fleetMem.freeGb.toFixed(1)} GB`,
                    },
                  ]}
                />
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}

export function K3sClusterPanel({
  spoke,
  fleetNodes,
  view = "k3s",
}: {
  spoke?: SpokeSnapshot;
  fleetNodes?: FleetNode[];
  compact?: boolean;
  view?: "k3s" | "nas-docker";
}) {
  const [selectedNs, setSelectedNs] = useState<string>("all");
  const [logPanel, setLogPanel] = useState<{ title: string; text: string } | null>(null);
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [actionMsg, setActionMsg] = useState<string>("");

  const k3s = spoke?.k3s;
  const hostNameMap = useMemo(() => {
    const map: Record<string, string> = {};
    for (const n of fleetNodes ?? []) {
      if (n.id && n.name) map[n.id.toLowerCase()] = n.name;
    }
    return map;
  }, [fleetNodes]);

  const k3sFleetNodes = useMemo(
    () =>
      (fleetNodes ?? []).filter(
        (n) =>
          (n.tags ?? []).some((t) => t.toLowerCase() === "k3s") ||
          (n.group ?? "").toLowerCase().includes("k3s"),
      ),
    [fleetNodes],
  );
  const k3sFleetByName = useMemo(() => {
    const map: Record<string, FleetNode> = {};
    for (const fn of k3sFleetNodes) {
      map[fn.id.toLowerCase()] = fn;
      map[fn.name.toLowerCase()] = fn;
      if (fn.host) map[fn.host.toLowerCase()] = fn;
    }
    return map;
  }, [k3sFleetNodes]);

  const k3sLiveOnlineCount = k3sFleetNodes.filter((n) => n.online).length;
  const k3sAllSleeping = k3sFleetNodes.length > 0 && k3sLiveOnlineCount === 0;
  const dockerNasList = useMemo(
    () => (spoke?.nas ?? []).filter((n) => n.dockerAvailable && (n.containers?.length ?? 0) > 0),
    [spoke?.nas],
  );

  const unhealthyPods = useMemo(() => {
    const pods = k3s?.unhealthyPods ?? [];
    if (selectedNs === "all") return pods;
    return pods.filter((p) => p.namespace === selectedNs);
  }, [k3s?.unhealthyPods, selectedNs]);

  const fetchPodLogs = async (namespace: string, pod: string) => {
    const key = `logs:${namespace}/${pod}`;
    setBusyKey(key);
    setActionMsg("");
    try {
      const rec = await runControlPlaneAction("compute.k3s_pod_logs", { namespace, pod, tailLines: 80 });
      const res = rec.result as { logs?: string } | undefined;
      setLogPanel({ title: `${namespace}/${pod}`, text: res?.logs || tr("日志为空") });
    } catch (err) {
      setActionMsg(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyKey(null);
    }
  };

  if (!spoke || (!k3s && dockerNasList.length === 0)) {
    return (
      <ActionEmptyState
        title={tr("等待 Spoke 同步 K3s 与 NAS 容器数据")}
        detail={tr("在控制端运行 homelab-spoke-sync 后，这里会自动呈现 K3s 集群节点、命名空间、异常 Pod 与 NAS 容器。")}
      />
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2.5">
          <span className={`h-2 w-2 rounded-full ${spoke.stale ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]"}`} />
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            {spoke.stale
              ? tr("集群快照陈旧 · 来源 {0} · {1}", hostNameMap[(spoke.source || "").toLowerCase()] || spoke.source, formatAgeLabel(spoke.ageSec))
              : tr("集群快照已同步 · 来源 {0} · {1}", hostNameMap[(spoke.source || "").toLowerCase()] || spoke.source, formatAgeLabel(spoke.ageSec))}
          </span>
        </div>
      </div>

      {actionMsg && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
          {actionMsg}
        </div>
      )}

      {logPanel && (
        <InstrumentPanel
          title={`${tr("实时日志")} · ${logPanel.title}`}
          tone="blue"
          actions={
            <button
              type="button"
              onClick={() => setLogPanel(null)}
              className="u5-tactile text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
            >
              {tr("关闭日志")}
            </button>
          }
        >
          <pre className="u5-mono max-h-[260px] overflow-auto rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
            {logPanel.text}
          </pre>
        </InstrumentPanel>
      )}

      {view === "k3s" && k3s && (
        <div className="flex flex-col gap-4">
          <K3sSummaryKpis
            k3s={k3s}
            k3sAllSleeping={k3sAllSleeping}
            sleepNodeCount={k3sFleetNodes.length}
            k3sFleetNodes={k3sFleetNodes}
          />

          {(k3s.nodes?.length ?? 0) > 0 && (
            <InstrumentPanel
              title={tr("控制面与工作节点")}
              tone={k3sAllSleeping ? "offline" : k3s.readyNodes === k3s.nodeCount ? "ok" : "warn"}
              badge={`${k3s.readyNodes}/${k3s.nodeCount}`}
              badgeTone={k3sAllSleeping ? "default" : "ok"}
            >
              <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
                {k3s.nodes!.map((n) => {
                  const shortName = shortK3sNodeName(n.name);
                  const matchedFleet =
                    k3sFleetByName[shortName.toLowerCase()] ||
                    k3sFleetByName[n.name.toLowerCase()] ||
                    (n.ip ? k3sFleetByName[n.ip.toLowerCase()] : undefined);
                  const hasMem =
                    matchedFleet?.online &&
                    typeof matchedFleet.memTotalGb === "number" &&
                    matchedFleet.memTotalGb > 0;
                  const usedGb = matchedFleet?.memUsedGb ?? 0;
                  const totalGb = matchedFleet?.memTotalGb ?? 0;
                  const freeGb = Math.max(0, totalGb - usedGb);
                  return (
                    <div
                      key={n.name}
                      className="flex min-w-0 flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 p-3.5"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex min-w-0 items-center gap-2">
                          <span className={`h-2 w-2 shrink-0 rounded-full ${n.ready ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                          <span title={n.name} className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                            {shortName}
                          </span>
                        </div>
                        <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{n.version}</span>
                      </div>
                      <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                        {humanK3sRoles(n.roles)} · <span className="u5-mono">{n.ip}</span>
                      </span>
                      {n.os && <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{n.os}</span>}
                      {hasMem && (
                        <div className="flex flex-col gap-1 pt-1">
                          <div className="u5-mono flex items-center justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                            <span>
                              {typeof matchedFleet.load1 === "number" ? `${tr("负载")} ${matchedFleet.load1.toFixed(2)}` : tr("内存")}
                            </span>
                            <span>
                              {usedGb.toFixed(1)}/{totalGb.toFixed(0)} GB
                            </span>
                          </div>
                          <SegmentedCapacityBar
                            total={totalGb}
                            unit="GB"
                            heightClass="h-1.5"
                            segments={[
                              { id: "used", label: tr("内存占用"), value: usedGb, tone: "blue", displayValue: `${usedGb.toFixed(1)}G` },
                              { id: "free", label: tr("空闲"), value: freeGb, tone: "ok", displayValue: `${freeGb.toFixed(1)}G` },
                            ]}
                          />
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </InstrumentPanel>
          )}

          {(k3s.namespaces?.length ?? 0) > 0 && (
            <InstrumentPanel
              title={tr("命名空间健康分布")}
              tone={k3s.unhealthyCount > 0 ? "warn" : "ok"}
              badge={String(k3s.namespaces?.length ?? 0)}
              actions={
                selectedNs !== "all" ? (
                  <button
                    type="button"
                    onClick={() => setSelectedNs("all")}
                    className="u5-tactile text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
                  >
                    {tr("显示全部异常")}
                  </button>
                ) : undefined
              }
            >
              <div className="grid grid-cols-2 gap-px overflow-hidden rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-hairline)] sm:grid-cols-4 lg:grid-cols-7">
                {k3s.namespaces!.map((ns) => {
                  const active = selectedNs === ns.name;
                  return (
                    <button
                      key={ns.name}
                      type="button"
                      onClick={() => setSelectedNs(active ? "all" : ns.name)}
                      className={`u5-tactile relative flex flex-col gap-1 px-3 py-2.5 text-left ${
                        active ? "bg-[var(--u5-selected)]" : "bg-[var(--u5-surface)] hover:bg-[var(--u5-hover)]"
                      }`}
                    >
                      {active && <span className="absolute inset-x-0 top-0 h-[2px] bg-[var(--u5-blue)]" />}
                      <span className={`truncate text-[length:var(--u5-fs-xs)] font-medium ${active ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)]"}`}>
                        {ns.name}
                      </span>
                      <div className="flex items-center justify-between gap-1">
                        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {ns.running}/{Math.max(ns.running, ns.total - (ns.succeeded ?? 0))}
                          {(ns.succeeded ?? 0) > 0 ? ` · ${ns.succeeded}✓` : ""}
                        </span>
                        {ns.unhealthy > 0 && <span className="u5-mono text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-warn)]">!{ns.unhealthy}</span>}
                      </div>
                    </button>
                  );
                })}
              </div>
            </InstrumentPanel>
          )}

          {unhealthyPods.length > 0 && (
            <InstrumentPanel
              title={tr("异常 Pod 诊断")}
              tone="warn"
              badge={String(unhealthyPods.length)}
              badgeTone="warn"
            >
              <div className="flex flex-col divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
                {unhealthyPods.slice(0, 20).map((p) => {
                  const lKey = `logs:${p.namespace}/${p.name}`;
                  return (
                    <div key={`${p.namespace}/${p.name}`} className="flex flex-wrap items-center justify-between gap-2 py-2.5">
                      <div className="flex min-w-0 flex-col">
                        <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">{p.namespace}/{p.name}</span>
                        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{p.node || "-"}</span>
                      </div>
                      <div className="flex shrink-0 items-center gap-3">
                        <span className="u5-mono whitespace-nowrap text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{p.reason || p.phase}</span>
                        <button
                          type="button"
                          disabled={busyKey !== null}
                          onClick={() => void fetchPodLogs(p.namespace, p.name)}
                          className="u5-tactile u5-badge min-w-[64px] justify-center bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-50"
                        >
                          {busyKey === lKey ? tr("拉取中…") : tr("查看日志")}
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </InstrumentPanel>
          )}

          <K3sStorageWorkloadsSection k3s={k3s} selectedNs={selectedNs} onMessage={setActionMsg} />

          {(k3s.devUrls?.length ?? 0) > 0 && (
            <InstrumentPanel title={tr("云栈服务入口")} tone="blue" badge={String(k3s.devUrls?.length ?? 0)}>
              <div className="grid grid-cols-1 gap-x-6 divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] sm:grid-cols-2 lg:grid-cols-3">
                {k3s.devUrls!.map((item) => {
                  const href = safeUrl(item.url);
                  return (
                    <div key={item.name} className="flex items-center justify-between gap-2 py-2.5">
                      <div className="flex min-w-0 flex-col">
                        <span className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">{item.name}</span>
                        <span title={item.url} className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {cleanDevUrlDisplay(item.url)}
                        </span>
                      </div>
                      {href && (
                        <a href={href} target="_blank" rel="noreferrer" className="shrink-0 whitespace-nowrap text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
                          {tr("打开")}
                        </a>
                      )}
                    </div>
                  );
                })}
              </div>
            </InstrumentPanel>
          )}
        </div>
      )}

      {view === "nas-docker" && (
        <K3sNasDockerSection dockerNasList={dockerNasList} hostNameMap={hostNameMap} />
      )}
    </div>
  );
}
