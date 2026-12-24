import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { SpokeK3sSnapshot } from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";

export function K3sStorageWorkloadsSection({
  k3s,
  selectedNs,
  onMessage,
}: {
  k3s: SpokeK3sSnapshot;
  selectedNs: string;
  onMessage: (msg: string) => void;
}) {
  const [armedKey, setArmedKey] = useState<string | null>(null);
  const [busyKey, setBusyKey] = useState<string | null>(null);

  const volumes = k3s.longhorn ?? [];
  const velero = k3s.velero;
  const workloads = (k3s.workloads ?? []).filter(
    (w) => selectedNs === "all" || w.namespace === selectedNs,
  );

  if (volumes.length === 0 && !velero && workloads.length === 0) {
    return null;
  }

  const attachedCount = volumes.filter((v) => v.state === "attached").length;
  const degradedCount = volumes.filter((v) => v.robustness === "degraded" || v.robustness === "faulted").length;

  const triggerRestart = async (kind: string, namespace: string, name: string) => {
    const key = `${kind}:${namespace}/${name}`;
    if (armedKey !== key) {
      setArmedKey(key);
      return;
    }
    setArmedKey(null);
    setBusyKey(key);
    onMessage("");
    try {
      await runControlPlaneAction("compute.k3s_rollout_restart", {
        kind: kind.toLowerCase(),
        namespace,
        deployment: name,
      });
      onMessage(tr("已触发滚动重启 {0}/{1}", namespace, name));
    } catch (err) {
      onMessage(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyKey(null);
    }
  };

  return (
    <div className="flex flex-col gap-6 border-t border-[var(--u5-hairline)] pt-5">
      {(velero || volumes.length > 0) && (
        <div className="grid grid-cols-1 gap-8 lg:grid-cols-12">
          {velero && (
            <section className="flex flex-col gap-2.5 lg:col-span-5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {tr("Velero 集群备份")}
                </span>
                <span
                  className={`u5-mono whitespace-nowrap text-[length:var(--u5-fs-xs)] ${
                    velero.healthyBsls === velero.totalBsls && velero.totalBsls > 0
                      ? "text-[var(--u5-ok)]"
                      : "text-[var(--u5-warn)]"
                  }`}
                >
                  BSL {velero.healthyBsls}/{velero.totalBsls}
                </span>
              </div>
              <div className="flex flex-col divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
                {(velero.bsls ?? []).map((b) => {
                  const ok = b.phase.toLowerCase() === "available";
                  return (
                    <div key={b.name} className="flex flex-col gap-1 py-2.5 text-[length:var(--u5-fs-xs)]">
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate u5-mono font-medium text-[var(--u5-ink)]">
                          {b.name}{b.bucket ? ` (${b.bucket})` : ""}
                        </span>
                        <span className={`u5-mono shrink-0 whitespace-nowrap ${ok ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
                          {b.phase}
                        </span>
                      </div>
                      {b.message && <span className="text-[var(--u5-ink-3)]">{b.message}</span>}
                    </div>
                  );
                })}
                {(velero.recentBackups ?? []).slice(0, 4).map((bk) => (
                  <div key={bk.name} className="flex items-center justify-between gap-2 py-2 u5-mono text-[length:var(--u5-fs-xs)]">
                    <span className="truncate text-[var(--u5-ink-2)]">{bk.name}</span>
                    <span className={`shrink-0 whitespace-nowrap ${bk.phase === "Completed" ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                      {bk.phase}
                    </span>
                  </div>
                ))}
              </div>
            </section>
          )}

          {volumes.length > 0 && (
            <section className={`flex flex-col gap-2.5 ${velero ? "lg:col-span-7 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7" : "lg:col-span-12"}`}>
              <div className="flex items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {tr("Longhorn 分布式存储卷")} ({volumes.length})
                </span>
                <div className="flex shrink-0 items-center gap-3 u5-mono whitespace-nowrap text-[length:var(--u5-fs-xs)]">
                  <span className="text-[var(--u5-ok)]">{tr("已挂载")} {attachedCount}</span>
                  {degradedCount > 0 && <span className="text-[var(--u5-warn)]">{tr("降级")} {degradedCount}</span>}
                </div>
              </div>
              <div className="max-h-[240px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)]">
                {volumes.slice(0, 24).map((v) => {
                  const robTone =
                    v.robustness === "healthy"
                      ? "text-[var(--u5-ok)]"
                      : v.robustness === "degraded" || v.robustness === "faulted"
                        ? "text-[var(--u5-bad)]"
                        : "text-[var(--u5-ink-3)]";
                  return (
                    <div key={v.name} className="flex items-center justify-between gap-2 py-2 text-[length:var(--u5-fs-xs)]">
                      <div className="min-w-0">
                        <div className="truncate u5-mono text-[var(--u5-ink)]">
                          {v.namespace && v.pvc ? `${v.namespace}/${v.pvc}` : v.name}
                        </div>
                        <div className="u5-mono text-[var(--u5-ink-3)]">
                          {v.node || "-"} · {v.actualGb ?? 0}/{v.sizeGb ?? 0} GB
                        </div>
                      </div>
                      <div className="flex shrink-0 items-center gap-2.5 u5-mono whitespace-nowrap">
                        <span className="text-[var(--u5-ink-2)]">{v.state}</span>
                        <span className={robTone}>{v.robustness}</span>
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>
          )}
        </div>
      )}

      {workloads.length > 0 && (
        <section className="flex flex-col gap-2.5 border-t border-[var(--u5-hairline)] pt-5">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("工作负载控制 (Deployment / StatefulSet)")} ({workloads.length})
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("系统命名空间受白名单保护")}
            </span>
          </div>
          <div className="grid max-h-[280px] grid-cols-1 gap-x-8 divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)] md:grid-cols-2">
            {workloads.slice(0, 30).map((w) => {
              const key = `${w.kind}:${w.namespace}/${w.name}`;
              const healthy = w.ready >= w.desired;
              return (
                <div key={key} className="flex items-center justify-between gap-3 py-2 text-[length:var(--u5-fs-xs)]">
                  <div className="min-w-0">
                    <div className="truncate u5-mono font-medium text-[var(--u5-ink)]">
                      {w.namespace}/{w.name}
                    </div>
                    <div className="u5-mono text-[var(--u5-ink-3)]">
                      {w.kind} · <span className={healthy ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}>{w.ready}/{w.desired}</span>
                    </div>
                  </div>
                  {w.protected ? (
                    <span className="u5-badge min-w-[68px] shrink-0 justify-center bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("受保护")}</span>
                  ) : (
                    <button
                      type="button"
                      disabled={busyKey !== null}
                      onClick={() => void triggerRestart(w.kind, w.namespace, w.name)}
                      className={`u5-tactile u5-badge min-w-[68px] shrink-0 justify-center disabled:opacity-40 ${
                        armedKey === key
                          ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                          : "bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
                      }`}
                    >
                      {busyKey === key ? "…" : armedKey === key ? tr("确认执行") : tr("滚动重启")}
                    </button>
                  )}
                </div>
              );
            })}
          </div>
        </section>
      )}
    </div>
  );
}
