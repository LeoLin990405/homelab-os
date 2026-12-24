import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { SpokeSnapshot } from "../../types/network";
import { CapsuleSeg, OutlineSeg } from "../../components/v5/UniFiPrimitives";

function safeUrl(raw?: string): string | undefined {
  if (!raw) return undefined;
  const first = raw.trim().split(/\s+/)[0];
  return /^https?:\/\//i.test(first) ? first : undefined;
}

function formatAgeLabel(ageSec?: number): string {
  if (typeof ageSec !== "number" || ageSec < 0) return "";
  if (ageSec < 60) return tr("{0} 秒前", Math.round(ageSec));
  if (ageSec < 3600) return tr("{0} 分钟前", Math.round(ageSec / 60));
  return tr("{0} 小时前", Math.round(ageSec / 3600));
}

export function K3sClusterPanel({
  spoke,
  compact = false,
}: {
  spoke?: SpokeSnapshot;
  compact?: boolean;
}) {
  const [subView, setSubView] = useState<"k3s" | "nas-docker">("k3s");
  const [selectedNs, setSelectedNs] = useState<string>("all");

  const k3s = spoke?.k3s;
  const dockerNasList = useMemo(
    () => (spoke?.nas ?? []).filter((n) => n.dockerAvailable && (n.containers?.length ?? 0) > 0),
    [spoke?.nas],
  );
  const totalNasContainers = dockerNasList.reduce((acc, n) => acc + (n.dockerTotal ?? n.containers?.length ?? 0), 0);
  const runningNasContainers = dockerNasList.reduce((acc, n) => acc + (n.dockerRunning ?? 0), 0);

  const unhealthyPods = useMemo(() => {
    const pods = k3s?.unhealthyPods ?? [];
    if (selectedNs === "all") return pods;
    return pods.filter((p) => p.namespace === selectedNs);
  }, [k3s?.unhealthyPods, selectedNs]);

  if (!spoke || (!k3s && dockerNasList.length === 0)) {
    return (
      <section className="u5-m-card flex flex-col gap-2 p-4">
        <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
          {tr("等待 Spoke 同步 K3s 与 NAS 容器数据")}
        </span>
        <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {tr("在控制端运行 homelab-spoke-sync 后，这里会自动呈现 K3s 集群节点、命名空间、异常 Pod 与双 NAS 容器。")}
        </span>
      </section>
    );
  }

  const segOptions = [
    { id: "k3s" as const, label: tr("K3s 集群") },
    { id: "nas-docker" as const, label: `${tr("NAS 容器")} (${runningNasContainers}/${totalNasContainers})` },
  ];

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2.5">
          <span
            className={`h-2 w-2 rounded-full ${
              spoke.stale ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]"
            }`}
          />
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            {spoke.stale
              ? tr("Spoke 缓存陈旧 · {0} · {1}", spoke.source, formatAgeLabel(spoke.ageSec))
              : tr("Spoke 实时同步 · {0} · {1}", spoke.source, formatAgeLabel(spoke.ageSec))}
          </span>
        </div>
        {compact ? (
          <OutlineSeg ariaLabel={tr("集群视图切换")} value={subView} onChange={setSubView} options={segOptions} />
        ) : (
          <CapsuleSeg value={subView} onChange={setSubView} options={segOptions} />
        )}
      </div>

      {subView === "k3s" && k3s && (
        <div className="flex flex-col gap-4">
          <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
            <div className="u5-m-card flex flex-col gap-1 p-3.5">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("K3s 节点")}</span>
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ok)]">
                {k3s.readyNodes}/{k3s.nodeCount}
              </span>
            </div>
            <div className="u5-m-card flex flex-col gap-1 p-3.5">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("运行中 Pod")}</span>
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {k3s.runningPods}/{k3s.totalPods}
              </span>
            </div>
            <div className="u5-m-card flex flex-col gap-1 p-3.5">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("异常 Pod")}</span>
              <span
                className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${
                  k3s.unhealthyCount > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"
                }`}
              >
                {k3s.unhealthyCount}
              </span>
            </div>
            <div className="u5-m-card flex flex-col gap-1 p-3.5">
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("命名空间")}</span>
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {k3s.namespaces?.length ?? 0}
              </span>
            </div>
          </div>

          {(k3s.nodes?.length ?? 0) > 0 && (
            <section className="flex flex-col gap-2">
              <span className="u5-sec-title">{tr("控制面与工作节点")}</span>
              <div className="grid grid-cols-1 gap-2.5 md:grid-cols-3">
                {k3s.nodes!.map((n) => (
                  <div key={n.name} className="u5-m-card flex flex-col gap-1.5 p-3.5">
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-2">
                        <span className={`h-2 w-2 shrink-0 rounded-full ${n.ready ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                        <span className="truncate text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink)]">{n.name}</span>
                      </div>
                      <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{n.version}</span>
                    </div>
                    <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {n.ip} · {(n.roles ?? []).join(", ")}
                    </span>
                    {n.os && <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{n.os}</span>}
                  </div>
                ))}
              </div>
            </section>
          )}

          {(k3s.namespaces?.length ?? 0) > 0 && (
            <section className="flex flex-col gap-2">
              <div className="flex items-center justify-between gap-2">
                <span className="u5-sec-title">{tr("命名空间健康分布")}</span>
                {selectedNs !== "all" && (
                  <button
                    type="button"
                    onClick={() => setSelectedNs("all")}
                    className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
                  >
                    {tr("显示全部异常")}
                  </button>
                )}
              </div>
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-4 lg:grid-cols-7">
                {k3s.namespaces!.map((ns) => {
                  const active = selectedNs === ns.name;
                  return (
                    <button
                      key={ns.name}
                      type="button"
                      onClick={() => setSelectedNs(active ? "all" : ns.name)}
                      className={`u5-m-card flex flex-col gap-1 p-2.5 text-left transition-colors ${
                        active ? "border-[var(--u5-blue)]" : ""
                      }`}
                    >
                      <span
                        className={`truncate text-[length:var(--u5-fs-sm)] font-medium ${
                          active ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)]"
                        }`}
                      >
                        {ns.name}
                      </span>
                      <div className="flex items-center justify-between gap-1">
                        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {ns.running}/{ns.total}
                        </span>
                        {ns.unhealthy > 0 && (
                          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]">
                            !{ns.unhealthy}
                          </span>
                        )}
                      </div>
                    </button>
                  );
                })}
              </div>
            </section>
          )}

          {unhealthyPods.length > 0 && (
            <section className="u5-m-card flex flex-col gap-2 p-4">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-warn)]">
                  {tr("异常 Pod 诊断")} ({unhealthyPods.length})
                </span>
              </div>
              <div className="flex flex-col divide-y divide-[var(--u5-hairline)]">
                {unhealthyPods.slice(0, 20).map((p) => (
                  <div key={`${p.namespace}/${p.name}`} className="flex flex-wrap items-center justify-between gap-2 py-2">
                    <div className="flex min-w-0 flex-col">
                      <span className="truncate u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)]">
                        {p.namespace}/{p.name}
                      </span>
                      <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {p.node || "-"}
                      </span>
                    </div>
                    <div className="flex items-center gap-2">
                      <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
                        {p.reason || p.phase}
                      </span>
                      {(p.restarts ?? 0) > 0 && (
                        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          ↻{p.restarts}
                        </span>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            </section>
          )}

          {(k3s.devUrls?.length ?? 0) > 0 && (
            <section className="flex flex-col gap-2">
              <span className="u5-sec-title">{tr("云栈服务入口")}</span>
              <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
                {k3s.devUrls!.map((item) => {
                  const href = safeUrl(item.url);
                  return (
                    <div key={item.name} className="u5-m-card flex items-center justify-between gap-2 p-3">
                      <div className="flex min-w-0 flex-col">
                        <span className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                          {item.name}
                        </span>
                        <span className="truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {item.url}
                        </span>
                      </div>
                      {href && (
                        <a
                          href={href}
                          target="_blank"
                          rel="noreferrer"
                          className="shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
                        >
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

      {subView === "nas-docker" && (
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
                  {(nas.containers ?? []).map((c) => (
                    <div key={c.id || c.name} className="u5-m-card flex flex-col gap-1.5 p-3.5">
                      <div className="flex items-center justify-between gap-2">
                        <div className="flex min-w-0 items-center gap-2">
                          <span
                            className={`h-2 w-2 shrink-0 rounded-full ${
                              c.state === "running" ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]"
                            }`}
                          />
                          <span className="truncate text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink)]">
                            {c.name}
                          </span>
                        </div>
                        <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {c.state}
                        </span>
                      </div>
                      <span className="truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {c.image}
                      </span>
                      <div className="flex flex-wrap items-center justify-between gap-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                        <span>{c.status}</span>
                        {(c.ports?.length ?? 0) > 0 && (
                          <span className="u5-mono truncate text-[var(--u5-ink-3)]">{c.ports!.slice(0, 2).join(", ")}</span>
                        )}
                      </div>
                    </div>
                  ))}
                </div>
              </section>
            ))
          )}
        </div>
      )}
    </div>
  );
}
