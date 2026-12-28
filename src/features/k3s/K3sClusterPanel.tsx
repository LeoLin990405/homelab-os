import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeSnapshot } from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";
import { K3sStorageWorkloadsSection } from "./K3sStorageWorkloadsSection";

function safeUrl(raw?: string): string | undefined {
  if (!raw) return undefined;
  const first = raw.trim().split(/\s+/)[0];
  return /^https?:\/\//i.test(first) ? first : undefined;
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
}: {
  k3s: NonNullable<SpokeSnapshot["k3s"]>;
  k3sAllSleeping: boolean;
  sleepNodeCount: number;
}) {
  return (
    <>
      {k3sAllSleeping && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-4 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          <div className="flex items-center gap-2">
            <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--u5-ink-3)]" />
            <span className="font-medium text-[var(--u5-ink)]">
              {tr("K3s 集群当前处于低功耗休眠（0/{0} 节点在线）", sleepNodeCount)}
            </span>
          </div>
          <span className="text-[var(--u5-ink-3)]">
            {tr("下方为休眠前最后一次集群快照，唤醒全力模式后自动恢复实时同步")}
          </span>
        </div>
      )}
      <div className="u5-kpi-strip">
        <div className="u5-kpi-cell">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("K3s 节点")}</span>
          <span
            className={`u5-mono text-[length:var(--u5-fs-hero)] font-semibold leading-tight ${
              k3sAllSleeping ? "text-[var(--u5-ink-3)]" : "text-[var(--u5-ok)]"
            }`}
          >
            {k3sAllSleeping ? `0/${sleepNodeCount}` : `${k3s.readyNodes}/${k3s.nodeCount}`}
          </span>
        </div>
        <div className="u5-kpi-cell">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("运行中 Pod")}</span>
          <span
            className={`u5-mono text-[length:var(--u5-fs-hero)] font-semibold leading-tight ${
              k3sAllSleeping ? "text-[var(--u5-ink-3)]" : "text-[var(--u5-ink)]"
            }`}
          >
            {k3sAllSleeping ? tr("已休眠") : `${k3s.runningPods}/${k3s.totalPods}`}
          </span>
        </div>
        <div className="u5-kpi-cell">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("异常 Pod")}</span>
          <span className={`u5-mono text-[length:var(--u5-fs-hero)] font-semibold leading-tight ${k3s.unhealthyCount > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"}`}>
            {k3s.unhealthyCount}
          </span>
        </div>
        <div className="u5-kpi-cell">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("命名空间")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-hero)] font-semibold leading-tight text-[var(--u5-ink)]">
            {k3s.namespaces?.length ?? 0}
          </span>
        </div>
      </div>
    </>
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
  const [armedKey, setArmedKey] = useState<string | null>(null);
  const [actionMsg, setActionMsg] = useState<string>("");

  const k3s = spoke?.k3s;
  const k3sFleetNodes = useMemo(
    () =>
      (fleetNodes ?? []).filter(
        (n) =>
          (n.tags ?? []).some((t) => t.toLowerCase() === "k3s") ||
          (n.group ?? "").toLowerCase().includes("k3s"),
      ),
    [fleetNodes],
  );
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

  const triggerNasDocker = async (profile: string, container: string, action: "start" | "stop" | "restart") => {
    const key = `${profile}:${container}:${action}`;
    if (armedKey !== key) {
      setArmedKey(key);
      return;
    }
    setArmedKey(null);
    setBusyKey(key);
    setActionMsg("");
    try {
      await runControlPlaneAction("nas.docker_action", { profile, container, action });
      setActionMsg(tr("已通过 Spoke 执行 {0} ({1})", container, action));
    } catch (err) {
      setActionMsg(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyKey(null);
    }
  };

  if (!spoke || (!k3s && dockerNasList.length === 0)) {
    return (
      <section className="u5-m-card flex flex-col gap-2 p-4">
        <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
          {tr("等待 Spoke 同步 K3s 与 NAS 容器数据")}
        </span>
        <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {tr("在控制端运行 homelab-spoke-sync 后，这里会自动呈现 K3s 集群节点、命名空间、异常 Pod 与 NAS 容器。")}
        </span>
      </section>
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2.5">
          <span className={`h-2 w-2 rounded-full ${spoke.stale ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]"}`} />
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            {spoke.stale
              ? tr("Spoke 缓存陈旧 · {0} · {1}", spoke.source, formatAgeLabel(spoke.ageSec))
              : tr("Spoke 实时同步 · {0} · {1}", spoke.source, formatAgeLabel(spoke.ageSec))}
          </span>
        </div>
      </div>

      {actionMsg && (
        <div className="rounded-[6px] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
          {actionMsg}
        </div>
      )}

      {logPanel && (
        <section className="flex flex-col gap-2 border-y border-t-2 border-t-[var(--u5-blue)] border-b-[var(--u5-hairline)] bg-[var(--u5-surface)] px-4 py-3.5">
          <div className="flex items-center justify-between gap-2">
            <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("实时日志")} · {logPanel.title}
            </span>
            <button type="button" onClick={() => setLogPanel(null)} className="u5-tactile text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
              {tr("关闭日志")}
            </button>
          </div>
          <pre className="max-h-[260px] overflow-auto rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-3 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
            {logPanel.text}
          </pre>
        </section>
      )}

      {view === "k3s" && k3s && (
        <div className="flex flex-col gap-6">
          <K3sSummaryKpis k3s={k3s} k3sAllSleeping={k3sAllSleeping} sleepNodeCount={k3sFleetNodes.length} />

          {(k3s.nodes?.length ?? 0) > 0 && (
            <section className="flex flex-col gap-2.5">
              <span className="u5-sec-title">{tr("控制面与工作节点")}</span>
              <div className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] md:grid-cols-3 md:divide-x md:divide-y-0">
                {k3s.nodes!.map((n, idx) => (
                  <div key={n.name} className={`flex min-w-0 flex-col gap-1.5 py-3.5 ${idx > 0 ? "md:pl-5" : ""} ${idx < 2 ? "md:pr-5" : ""}`}>
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-2">
                        <span className={`h-2 w-2 shrink-0 rounded-full ${n.ready ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                        <span title={n.name} className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                          {shortK3sNodeName(n.name)}
                        </span>
                      </div>
                      <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{n.version}</span>
                    </div>
                    <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {n.ip} · {(n.roles ?? []).join(", ")}
                    </span>
                    {n.os && <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{n.os}</span>}
                  </div>
                ))}
              </div>
            </section>
          )}

          {(k3s.namespaces?.length ?? 0) > 0 && (
            <section className="flex flex-col gap-2.5">
              <div className="flex items-center justify-between gap-2">
                <span className="u5-sec-title">{tr("命名空间健康分布")}</span>
                {selectedNs !== "all" && (
                  <button type="button" onClick={() => setSelectedNs("all")} className="u5-tactile text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
                    {tr("显示全部异常")}
                  </button>
                )}
              </div>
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
            </section>
          )}

          {unhealthyPods.length > 0 && (
            <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-warn)]">
                  {tr("异常 Pod 诊断")} ({unhealthyPods.length})
                </span>
              </div>
              <div className="flex flex-col divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
                {unhealthyPods.slice(0, 20).map((p) => {
                  const lKey = `logs:${p.namespace}/${p.name}`;
                  return (
                    <div key={`${p.namespace}/${p.name}`} className="flex flex-wrap items-center justify-between gap-2 py-2.5">
                      <div className="flex min-w-0 flex-col">
                        <span className="truncate u5-mono text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">{p.namespace}/{p.name}</span>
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
            </section>
          )}

          <K3sStorageWorkloadsSection k3s={k3s} selectedNs={selectedNs} onMessage={setActionMsg} />

          {(k3s.devUrls?.length ?? 0) > 0 && (
            <section className="flex flex-col gap-2.5 border-t border-[var(--u5-hairline)] pt-5">
              <span className="u5-sec-title">{tr("云栈服务入口")}</span>
              <div className="grid grid-cols-1 gap-x-6 divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] sm:grid-cols-2 lg:grid-cols-3">
                {k3s.devUrls!.map((item) => {
                  const href = safeUrl(item.url);
                  return (
                    <div key={item.name} className="flex items-center justify-between gap-2 py-2.5">
                      <div className="flex min-w-0 flex-col">
                        <span className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">{item.name}</span>
                        <span title={item.url} className="truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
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
            </section>
          )}
        </div>
      )}

      {view === "nas-docker" && (
        <div className="flex flex-col gap-4">
          {dockerNasList.length === 0 ? (
            <div className="u5-m-card p-4 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("暂无已同步的 NAS Docker 容器")}
            </div>
          ) : (
            dockerNasList.map((nas) => (
              <section key={nas.profile} className="flex flex-col gap-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="u5-sec-title">{nas.name || nas.profile.toUpperCase()} · Docker</span>
                  <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">
                    {tr("{0}/{1} 运行中", nas.dockerRunning ?? 0, nas.dockerTotal ?? nas.containers?.length ?? 0)}
                  </span>
                </div>
                <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2 lg:grid-cols-3">
                  {(nas.containers ?? []).map((c) => {
                    const rKey = `${nas.profile}:${c.name}:restart`;
                    const isRun = c.state === "running";
                    const tAct: "stop" | "start" = isRun ? "stop" : "start";
                    const tKey = `${nas.profile}:${c.name}:${tAct}`;
                    return (
                      <div key={c.id || c.name} className="u5-m-card flex flex-col gap-2 p-3.5">
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex min-w-0 items-center gap-2">
                            <span className={`h-2 w-2 shrink-0 rounded-full ${isRun ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]"}`} />
                            <span className="truncate text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink)]">{c.name}</span>
                          </div>
                          <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{c.state}</span>
                        </div>
                        <span className="truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{c.image}</span>
                        <div className="flex flex-wrap items-center justify-between gap-2 pt-1">
                          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{c.status}</span>
                          <div className="flex items-center gap-1.5">
                            <button
                              type="button"
                              disabled={busyKey !== null}
                              onClick={() => void triggerNasDocker(nas.profile, c.name, "restart")}
                              className={`u5-tactile u5-badge min-w-[64px] justify-center disabled:opacity-50 ${
                                armedKey === rKey
                                  ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                                  : "bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
                              }`}
                            >
                              {armedKey === rKey ? tr("确认重启") : tr("重启")}
                            </button>
                            <button
                              type="button"
                              disabled={busyKey !== null}
                              onClick={() => void triggerNasDocker(nas.profile, c.name, tAct)}
                              className={`u5-tactile u5-badge min-w-[64px] justify-center disabled:opacity-50 ${
                                armedKey === tKey
                                  ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                                  : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)]"
                              }`}
                            >
                              {armedKey === tKey ? tr("确认执行") : isRun ? tr("停止") : tr("启动")}
                            </button>
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </section>
            ))
          )}
        </div>
      )}
    </div>
  );
}
