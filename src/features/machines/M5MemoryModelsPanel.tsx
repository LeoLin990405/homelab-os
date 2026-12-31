import { tr } from "../../i18n/index.ts";
import type { ModelNodeSnapshot } from "../../engine/api/controlPlaneApi";

function pressureMeta(p?: string): { label: string; cls: string } {
  if (p === "critical") return { label: tr("内存紧缺"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  if (p === "warn") return { label: tr("压力偏高"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  return { label: tr("内存宽裕"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
}

export function M5MemoryModelsPanel({
  m5,
  busy,
  expandedModels,
  onUnloadOllama,
}: {
  m5: ModelNodeSnapshot;
  busy: string;
  expandedModels: boolean;
  onUnloadOllama: (model: string, port?: number) => void;
}) {
  const totalMem = m5.memoryTotalGb || 128;
  const usedPct = Math.min(100, Math.round((m5.memoryUsedGb / totalMem) * 100));
  const gb = m5.gpuBudget;
  const reservedGb = gb?.reservedTotalGb ?? 0;
  const dynamicGb = gb?.activeVramGb ?? 0;
  const md = m5.memoryDetail;
  const pMeta = pressureMeta(m5.memoryPressure);

  const reservedPct = Math.min(100, Math.round((reservedGb / totalMem) * 100));
  const dynamicPct = Math.min(Math.max(0, 100 - reservedPct), Math.round((dynamicGb / totalMem) * 100));
  const sysPct = Math.max(0, usedPct - reservedPct - dynamicPct);

  const ollamaEngine = m5.engines.find((e) => e.kind === "ollama");
  const installedList = m5.engines.flatMap((e) =>
    (e.installedModels ?? []).map((name) => ({ engineLabel: e.label, kind: e.kind, name })),
  );

  return (
    <div className="flex flex-col gap-4">
      {/* Unified Memory Deep Breakdown + Top Processes */}
      <section className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <h3 className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("M5 统一内存与显存预算 ({0} GB)", totalMem.toFixed(0))}
            </h3>
            <span className={`u5-badge ${pMeta.cls}`}>{pMeta.label}</span>
          </div>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            {m5.memoryUsedGb.toFixed(1)} GB / {totalMem.toFixed(0)} GB ({usedPct}%) · Swap {m5.swapUsedGb.toFixed(2)} GB
          </span>
        </div>

        {/* Segmented Unified Memory Bar */}
        <div className="flex h-2.5 overflow-hidden rounded-full bg-[var(--u5-subtle)]">
          {reservedPct > 0 && <div className="bg-[var(--u5-ok)]" style={{ width: `${reservedPct}%` }} title={tr("L0 常驻模型预留")} />}
          {dynamicPct > 0 && <div className="bg-[var(--u5-warn)]" style={{ width: `${dynamicPct}%` }} title={tr("动态租约模型显存")} />}
          {sysPct > 0 && <div className="bg-[var(--u5-blue)]" style={{ width: `${sysPct}%` }} title={tr("系统与应用内存")} />}
        </div>

        {/* Memory Breakdown Chips */}
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6">
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-2.5 py-2">
            <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("L0 常驻预留")}</div>
            <div className="u5-mono mt-0.5 text-[14px] font-semibold text-[var(--u5-ok)]">{reservedGb.toFixed(1)} GB</div>
          </div>
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-2.5 py-2">
            <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("动态 GPU 租约")}</div>
            <div className="u5-mono mt-0.5 text-[14px] font-semibold text-[var(--u5-warn)]">
              {dynamicGb.toFixed(1)} GB ({gb?.activeHeavy ?? 0}/{gb?.maxConcurrentHeavyJobs ?? 1})
            </div>
          </div>
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-2.5 py-2">
            <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("活跃 Active")}</div>
            <div className="u5-mono mt-0.5 text-[14px] font-semibold text-[var(--u5-ink)]">
              {md ? `${md.activeGb.toFixed(1)} GB` : "—"}
            </div>
          </div>
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-2.5 py-2">
            <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("联动 Wired")}</div>
            <div className="u5-mono mt-0.5 text-[14px] font-semibold text-[var(--u5-ink)]">
              {md ? `${md.wiredGb.toFixed(1)} GB` : "—"}
            </div>
          </div>
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-2.5 py-2">
            <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("压缩内存")}</div>
            <div className="u5-mono mt-0.5 text-[14px] font-semibold text-[var(--u5-ink)]">
              {md ? `${md.compressedGb.toFixed(1)} GB` : "—"}
            </div>
          </div>
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-2.5 py-2">
            <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("文件缓存")}</div>
            <div className="u5-mono mt-0.5 text-[14px] font-semibold text-[var(--u5-ink)]">
              {md ? `${md.cachedGb.toFixed(1)} GB` : "—"}
            </div>
          </div>
        </div>

        {/* Top Memory Consumers */}
        {(m5.topProcesses ?? []).length > 0 && (
          <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5">
            <span className="text-[11px] font-medium text-[var(--u5-ink-3)]">{tr("M5 内存占用 Top 进程")}</span>
            <div className="grid grid-cols-1 gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
              {(m5.topProcesses ?? []).slice(0, 6).map((p) => (
                <div
                  key={`${p.pid}-${p.name}`}
                  className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]/40 px-2.5 py-1.5 text-[11px]"
                >
                  <span className="min-w-0 truncate font-medium text-[var(--u5-ink)]" title={`PID ${p.pid}`}>
                    {p.name}
                  </span>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                    {p.rssGb.toFixed(2)} GB · {p.cpuPct.toFixed(0)}%
                  </span>
                </div>
              ))}
            </div>
          </div>
        )}
      </section>

      {/* M5 Local Engines & Resident Models Control */}
      <section className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("M5 本地模型与推理引擎控制")}
          </h3>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("引擎")} {m5.engines.filter((e) => e.status === "online").length}/{m5.engines.length} {tr("在线")} ·{" "}
            {tr("驻留模型")} {m5.loadedModels.length}
          </span>
        </div>

        {/* Engine Status Strip */}
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {m5.engines.map((eng) => (
            <div
              key={eng.id}
              className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 px-3 py-2 text-[11px]"
            >
              <div className="flex min-w-0 items-center gap-2">
                <span
                  className={`h-2 w-2 shrink-0 rounded-full ${
                    eng.status === "online"
                      ? "bg-[var(--u5-ok)]"
                      : eng.status === "degraded"
                        ? "bg-[var(--u5-warn)]"
                        : "bg-[var(--u5-offline)]"
                  }`}
                />
                <div className="min-w-0">
                  <div className="truncate font-semibold text-[var(--u5-ink)]">{eng.label}</div>
                  <div className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
                    {eng.port ? `:${eng.port}` : eng.kind} · {tr("驻留")} {eng.loadedCount} · {tr("已装")} {eng.installedCount}
                  </div>
                </div>
              </div>
              <div className="u5-mono shrink-0 text-right text-[var(--u5-ink-2)]">
                {eng.rssMb && eng.rssMb > 0 ? `${(eng.rssMb / 1024).toFixed(1)}G` : eng.latencyMs ? `${eng.latencyMs}ms` : eng.status}
              </div>
            </div>
          ))}
        </div>

        {/* Resident Models with 1-click Unload */}
        <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5">
          <span className="text-[11px] font-medium text-[var(--u5-ink-3)]">{tr("当前显存驻留模型")}</span>
          {m5.loadedModels.length === 0 ? (
            <div className="py-2 text-[11px] text-[var(--u5-ink-3)]">{tr("当前无驻留模型，M5 显存空闲。")}</div>
          ) : (
            <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)]">
              {m5.loadedModels.map((lm) => {
                const canUnload = lm.engineKind === "ollama";
                const busyKey = `unload:${lm.name}`;
                return (
                  <div key={`${lm.engineId}-${lm.name}`} className="flex flex-wrap items-center justify-between gap-2 py-2 text-[length:var(--u5-fs-xs)]">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{lm.engineKind}</span>
                      <span className="truncate font-semibold text-[var(--u5-ink)]">{lm.name}</span>
                      {lm.quantization && (
                        <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">{lm.quantization}</span>
                      )}
                      {lm.processor && (
                        <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">· {lm.processor}</span>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-2">
                      <span className="u5-mono font-medium text-[var(--u5-ink)]">
                        {lm.vramGb > 0.05 ? `${lm.vramGb.toFixed(1)} GB` : "—"}
                      </span>
                      {canUnload && (
                        <button
                          type="button"
                          disabled={Boolean(busy)}
                          onClick={() => onUnloadOllama(lm.name, ollamaEngine?.port)}
                          className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 py-0.5 text-[11px] text-[var(--u5-ink-2)] hover:border-[var(--u5-warn)] hover:text-[var(--u5-warn)] disabled:opacity-50"
                        >
                          {busy === busyKey ? tr("卸载中…") : tr("卸载释放")}
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>

        {/* Expanded View: GPU Leases + Active Callers + Installed Models */}
        {expandedModels && (
          <div className="grid grid-cols-1 gap-3 border-t border-[var(--u5-hairline)] pt-3 lg:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <span className="text-[11px] font-medium text-[var(--u5-ink-3)]">
                {tr("活跃调用方与 GPU 租约")} ({(gb?.leases ?? []).length + m5.activeCallers.length})
              </span>
              {(gb?.leases ?? []).map((l) => (
                <div key={l.id} className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-blue-soft)]/40 px-2.5 py-1.5 text-[11px]">
                  <span className="truncate font-medium text-[var(--u5-ink)]">{l.owner} · {l.model || l.workload}</span>
                  <span className="u5-mono shrink-0 text-[var(--u5-blue)]">{l.estimatedVramGb.toFixed(1)} GB</span>
                </div>
              ))}
              {m5.activeCallers.slice(0, 6).map((c, idx) => (
                <div key={`${c.appName}-${c.engineId}-${idx}`} className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]/40 px-2.5 py-1.5 text-[11px]">
                  <span className="truncate text-[var(--u5-ink)]">{c.appName} → {c.modelName || c.engineId}</span>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">{c.state}</span>
                </div>
              ))}
              {(gb?.leases ?? []).length === 0 && m5.activeCallers.length === 0 && (
                <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("当前无活跃模型调用或重度 GPU 租约。")}</span>
              )}
            </div>

            <div className="flex flex-col gap-1.5">
              <span className="text-[11px] font-medium text-[var(--u5-ink-3)]">
                {tr("本机已安装模型清单")} ({installedList.length})
              </span>
              <div className="flex flex-wrap gap-1.5">
                {installedList.slice(0, 24).map((item) => (
                  <span
                    key={`${item.engineLabel}-${item.name}`}
                    className="u5-mono rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-2 py-0.5 text-[11px] text-[var(--u5-ink-2)]"
                  >
                    {item.name}
                  </span>
                ))}
                {installedList.length === 0 && (
                  <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("暂无已安装模型记录")}</span>
                )}
              </div>
            </div>
          </div>
        )}
      </section>
    </div>
  );
}
