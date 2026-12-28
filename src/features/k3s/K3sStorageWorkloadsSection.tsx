import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { SpokeK3sSnapshot } from "../../types/network";

function humanVolumeState(state?: string): string {
  const s = (state || "").toLowerCase();
  if (s === "attached") return tr("已挂载");
  if (s === "detached") return tr("未挂载");
  if (s === "attaching") return tr("挂载中");
  if (s === "detaching") return tr("卸载中");
  return state || "—";
}

function humanRobustness(rob?: string): { label: string; cls: string } {
  const r = (rob || "").toLowerCase();
  if (r === "healthy") return { label: tr("健康"), cls: "text-[var(--u5-ok)]" };
  if (r === "degraded") return { label: tr("降级"), cls: "text-[var(--u5-warn)]" };
  if (r === "faulted") return { label: tr("故障"), cls: "text-[var(--u5-bad)]" };
  return { label: tr("待机"), cls: "text-[var(--u5-ink-3)]" };
}

function humanBackupPhase(phase?: string): { label: string; ok: boolean } {
  const p = (phase || "").toLowerCase();
  if (p === "available") return { label: tr("可用"), ok: true };
  if (p === "completed") return { label: tr("已完成"), ok: true };
  if (p === "inprogress") return { label: tr("备份中"), ok: true };
  if (p === "failed" || p === "partiallyfailed") return { label: tr("异常"), ok: false };
  return { label: phase || "—", ok: false };
}

export function K3sStorageWorkloadsSection({
  k3s,
  selectedNs,
}: {
  k3s: SpokeK3sSnapshot;
  selectedNs: string;
  onMessage?: (msg: string) => void;
}) {
  const [wlFilter, setWlFilter] = useState<"active" | "scaled0" | "all">("active");
  const [wlQuery, setWlQuery] = useState("");
  const [copiedCli, setCopiedCli] = useState(false);

  const volumes = k3s.longhorn ?? [];
  const velero = k3s.velero;
  const nsWorkloads = (k3s.workloads ?? []).filter(
    (w) => selectedNs === "all" || w.namespace === selectedNs,
  );
  const activeCount = nsWorkloads.filter((w) => w.desired > 0).length;
  const scaled0Count = nsWorkloads.filter((w) => w.desired === 0).length;
  const q = wlQuery.trim().toLowerCase();
  const workloads = nsWorkloads
    .filter((w) => {
      if (wlFilter === "active" && w.desired === 0) return false;
      if (wlFilter === "scaled0" && w.desired > 0) return false;
      if (!q) return true;
      return `${w.namespace}/${w.name} ${w.kind}`.toLowerCase().includes(q);
    })
    .sort((a, b) => {
      const aBad = a.desired > 0 && a.ready < a.desired ? 0 : a.desired > 0 ? 1 : 2;
      const bBad = b.desired > 0 && b.ready < b.desired ? 0 : b.desired > 0 ? 1 : 2;
      if (aBad !== bBad) return aBad - bBad;
      return `${a.namespace}/${a.name}`.localeCompare(`${b.namespace}/${b.name}`);
    });

  if (volumes.length === 0 && !velero && nsWorkloads.length === 0) {
    return null;
  }

  const attachedCount = volumes.filter((v) => v.state === "attached").length;
  const degradedCount = volumes.filter((v) => v.robustness === "degraded" || v.robustness === "faulted").length;

  const copyRolloutCmd = () => {
    const cmd = `hl action run compute.k3s_rollout_restart '{"namespace":"default","deployment":"<name>"}'`;
    if (typeof navigator !== "undefined" && navigator.clipboard) {
      navigator.clipboard
        .writeText(cmd)
        .then(() => {
          setCopiedCli(true);
          window.setTimeout(() => setCopiedCli(false), 1800);
        })
        .catch((err) => console.warn("Failed to copy k3s rollout CLI hint", err));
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
                  {tr("集群容灾备份")}
                </span>
                <span
                  className={`u5-mono whitespace-nowrap text-[length:var(--u5-fs-xs)] ${
                    velero.healthyBsls === velero.totalBsls && velero.totalBsls > 0
                      ? "text-[var(--u5-ok)]"
                      : "text-[var(--u5-warn)]"
                  }`}
                >
                  {tr("存储库 {0}/{1}", velero.healthyBsls, velero.totalBsls)}
                </span>
              </div>
              <div className="flex flex-col divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
                {(velero.bsls ?? []).map((b) => {
                  const ph = humanBackupPhase(b.phase);
                  return (
                    <div key={b.name} className="flex flex-col gap-1 py-2.5 text-[length:var(--u5-fs-xs)]">
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate font-medium text-[var(--u5-ink)]">
                          {b.name}{b.bucket ? ` (${b.bucket})` : ""}
                        </span>
                        <span className={`shrink-0 whitespace-nowrap ${ph.ok ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
                          {ph.label}
                        </span>
                      </div>
                      {b.message && <span className="text-[var(--u5-ink-3)]">{b.message}</span>}
                    </div>
                  );
                })}
                {(velero.recentBackups ?? []).slice(0, 4).map((bk) => {
                  const ph = humanBackupPhase(bk.phase);
                  return (
                    <div key={bk.name} className="flex items-center justify-between gap-2 py-2 text-[length:var(--u5-fs-xs)]">
                      <span className="truncate u5-mono text-[var(--u5-ink-2)]">{bk.name}</span>
                      <span className={`shrink-0 whitespace-nowrap ${ph.ok ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                        {ph.label}
                      </span>
                    </div>
                  );
                })}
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
                  const rob = humanRobustness(v.robustness);
                  return (
                    <div key={v.name} className="flex items-center justify-between gap-2 py-2 text-[length:var(--u5-fs-xs)]">
                      <div className="min-w-0">
                        <div className="truncate u5-mono text-[var(--u5-ink)]">
                          {v.namespace && v.pvc ? `${v.namespace}/${v.pvc}` : v.name}
                        </div>
                        <div className="u5-mono text-[var(--u5-ink-3)]">
                          {v.node || "—"} · {v.actualGb ?? 0}/{v.sizeGb ?? 0} GB
                        </div>
                      </div>
                      <div className="flex shrink-0 items-center gap-2.5 whitespace-nowrap">
                        <span className="text-[var(--u5-ink-2)]">{humanVolumeState(v.state)}</span>
                        <span className={rob.cls}>{rob.label}</span>
                      </div>
                    </div>
                  );
                })}
              </div>
            </section>
          )}
        </div>
      )}

      {nsWorkloads.length > 0 && (
        <section className="flex flex-col gap-2.5 border-t border-[var(--u5-hairline)] pt-5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-2.5">
              <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("集群工作负载状态")} ({workloads.length})
              </span>
              <button
                type="button"
                onClick={copyRolloutCmd}
                className="u5-tactile text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
              >
                {copiedCli ? tr("已复制重启指令") : tr("复制给 AI 滚动重启")}
              </button>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <input
                type="search"
                value={wlQuery}
                onChange={(e) => setWlQuery(e.target.value)}
                placeholder={tr("筛选工作负载")}
                className="u5-input h-[28px] w-[150px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
              />
              <div className="flex items-center gap-1 text-[length:var(--u5-fs-xs)]">
                {(
                  [
                    { id: "active", label: `${tr("运行中")} (${activeCount})` },
                    { id: "scaled0", label: `${tr("已缩容")} (${scaled0Count})` },
                    { id: "all", label: tr("全部") },
                  ] as const
                ).map((tab) => (
                  <button
                    key={tab.id}
                    type="button"
                    onClick={() => setWlFilter(tab.id)}
                    className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 ${
                      wlFilter === tab.id
                        ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                        : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                    }`}
                  >
                    {tab.label}
                  </button>
                ))}
              </div>
            </div>
          </div>
          <div className="grid max-h-[320px] grid-cols-1 gap-x-8 divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)] md:grid-cols-2">
            {workloads.slice(0, 40).map((w) => {
              const key = `${w.kind}:${w.namespace}/${w.name}`;
              const scaledZero = w.desired === 0;
              const healthy = !scaledZero && w.ready >= w.desired;
              return (
                <div key={key} className="flex items-center justify-between gap-3 py-2 text-[length:var(--u5-fs-xs)]">
                  <div className="min-w-0">
                    <div className="truncate u5-mono font-medium text-[var(--u5-ink)]">
                      {w.namespace}/{w.name}
                    </div>
                    <div className="text-[var(--u5-ink-3)]">
                      {w.kind === "StatefulSet" ? tr("有状态服务") : tr("无状态服务")} ·{" "}
                      <span className={`u5-mono ${scaledZero ? "text-[var(--u5-ink-3)]" : healthy ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                        {scaledZero ? tr("已缩容 0/0") : tr("副本 {0}/{1}", w.ready, w.desired)}
                      </span>
                    </div>
                  </div>
                  <span
                    className={`u5-badge shrink-0 ${
                      w.protected
                        ? "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                        : scaledZero
                          ? "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                          : healthy
                            ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                            : "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                    }`}
                  >
                    {w.protected ? tr("核心受保护") : scaledZero ? tr("已休眠缩容") : healthy ? tr("健康运行") : tr("副本不足")}
                  </span>
                </div>
              );
            })}
          </div>
        </section>
      )}
    </div>
  );
}
