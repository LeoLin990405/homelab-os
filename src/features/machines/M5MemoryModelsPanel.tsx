import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  ActionEmptyState,
  InstrumentPanel,
  SegmentedCapacityBar,
  type CapacitySegment,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";
import type { ModelNodeSnapshot } from "../../engine/api/controlPlaneApi";

function pressureMeta(p?: string): { label: string; tone: TelemetryTone } {
  if (p === "critical") return { label: tr("内存紧缺"), tone: "bad" };
  if (p === "warn") return { label: tr("压力偏高"), tone: "warn" };
  return { label: tr("内存宽裕"), tone: "default" };
}

function M5UnifiedMemorySection({ m5 }: { m5: ModelNodeSnapshot }) {
  const [showProcesses, setShowProcesses] = useState(false);
  const totalMem = m5.memoryTotalGb || 128;
  const usedPct = Math.min(100, Math.round((m5.memoryUsedGb / totalMem) * 100));
  const gb = m5.gpuBudget;
  const reservedGb = gb?.reservedTotalGb ?? 0;
  const dynamicGb = gb?.activeVramGb ?? 0;
  const md = m5.memoryDetail;
  const pMeta = pressureMeta(m5.memoryPressure);

  const memorySegments: CapacitySegment[] = [
    { id: "l0", label: tr("L0 常驻"), value: reservedGb, tone: "default", displayValue: `${reservedGb.toFixed(1)} GB` },
    { id: "gpu-lease", label: tr("动态 GPU 租约"), value: dynamicGb, tone: "default", displayValue: `${dynamicGb.toFixed(1)} GB (${gb?.activeHeavy ?? 0}/${gb?.maxConcurrentHeavyJobs ?? 1})` },
    { id: "active", label: "Active", value: md?.activeGb ?? 0, tone: "default", displayValue: md ? `${md.activeGb.toFixed(1)} GB` : "—" },
    { id: "wired", label: "Wired", value: md?.wiredGb ?? 0, tone: "default", displayValue: md ? `${md.wiredGb.toFixed(1)} GB` : "—" },
    { id: "compressed", label: "Compressed", value: md?.compressedGb ?? 0, tone: m5.memoryPressure === "critical" || m5.swapUsedGb >= 4 ? "bad" : "default", displayValue: md ? `${md.compressedGb.toFixed(1)} GB` : "—" },
    { id: "cached", label: "Cached", value: md?.cachedGb ?? 0, tone: "offline", displayValue: md ? `${md.cachedGb.toFixed(1)} GB` : "—" },
  ];
  const segmentSum = memorySegments.reduce((acc, s) => acc + Math.max(0, s.value), 0);
  const barTotal = Math.max(totalMem, segmentSum);
  const topProcesses = (m5.topProcesses ?? []).slice(0, 6);
  const maxProcessRss = Math.max(1, ...topProcesses.map((p) => p.rssGb));

  return (
    <InstrumentPanel
      title={tr("统一内存与显存预算 ({0} GB)", totalMem.toFixed(0))}
      tone={pMeta.tone === "warn" || pMeta.tone === "bad" ? pMeta.tone : undefined}
      badge={pMeta.label}
      badgeTone={pMeta.tone}
      actions={
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {m5.memoryUsedGb.toFixed(1)} / {totalMem.toFixed(0)} GB ({usedPct}%) · Swap {m5.swapUsedGb.toFixed(2)} GB
        </span>
      }
    >
      <div className="grid grid-cols-2 gap-y-4 divide-[var(--u5-hairline)] sm:grid-cols-4 sm:divide-x">
        <div className="flex min-w-0 flex-col gap-1 sm:pr-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("统一内存已用")}</span>
          <div className="u5-mono flex items-baseline gap-1">
            <span className={`text-[22px] font-semibold leading-none tracking-[-0.03em] ${usedPct >= 88 ? "text-[var(--u5-bad)]" : usedPct >= 75 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"}`}>
              {m5.memoryUsedGb.toFixed(1)}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">/ {totalMem.toFixed(0)} GB</span>
          </div>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {usedPct}% · {tr("空闲")} {Math.max(0, totalMem - m5.memoryUsedGb).toFixed(1)} GB
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-1 sm:px-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("L0 常驻预留")}</span>
          <div className="u5-mono flex items-baseline gap-1">
            <span className="text-[22px] font-semibold leading-none tracking-[-0.03em] text-[var(--u5-ink)]">{reservedGb.toFixed(1)}</span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">GB</span>
          </div>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("常驻模型低延迟护航")}</span>
        </div>

        <div className="flex min-w-0 flex-col gap-1 sm:px-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("动态 GPU 租约")}</span>
          <div className="u5-mono flex items-baseline gap-1">
            <span className={`text-[22px] font-semibold leading-none tracking-[-0.03em] ${dynamicGb > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"}`}>
              {dynamicGb.toFixed(1)}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">GB</span>
          </div>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("重度任务 {0}/{1}", gb?.activeHeavy ?? 0, gb?.maxConcurrentHeavyJobs ?? 1)}
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-1 sm:pl-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("压缩与 Swap")}</span>
          <div className="u5-mono flex items-baseline gap-1">
            <span className={`text-[22px] font-semibold leading-none tracking-[-0.03em] ${m5.swapUsedGb >= 4 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"}`}>
              {md ? md.compressedGb.toFixed(1) : m5.swapUsedGb.toFixed(2)}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">GB</span>
          </div>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            Swap {m5.swapUsedGb.toFixed(2)} GB · {tr("缓存")} {md ? `${md.cachedGb.toFixed(1)} GB` : "—"}
          </span>
        </div>
      </div>

      <div className="pt-1">
        <SegmentedCapacityBar total={barTotal} segments={memorySegments} unit="GB" heightClass="h-1.5" />
      </div>

      {topProcesses.length > 0 && (
        <div className="pt-1">
          <button
            type="button"
            onClick={() => setShowProcesses((v) => !v)}
            className="flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] transition-colors hover:text-[var(--u5-ink)]"
          >
            <span className="u5-mono w-3 text-[11px]">{showProcesses ? "▾" : "▸"}</span>
            <span>{tr("内存占用 Top {0} 进程", topProcesses.length)}</span>
            <span className="u5-mono">
              ({topProcesses[0].name} {topProcesses[0].rssGb.toFixed(2)} GB)
            </span>
          </button>

          {showProcesses && (
            <div className="mt-2.5 divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3.5 py-1">
              {topProcesses.map((p) => {
                const barRatio = Math.max(0.04, Math.min(1, p.rssGb / maxProcessRss));
                const highMem = p.rssGb >= 16;
                return (
                  <div key={`${p.pid}-${p.name}`} className="flex items-center justify-between gap-4 py-2 text-[length:var(--u5-fs-xs)]">
                    <span className="min-w-0 flex-1 truncate font-medium text-[var(--u5-ink)]" title={`PID ${p.pid}`}>{p.name}</span>
                    <div className="hidden w-[110px] sm:block">
                      <div className="h-1 w-full overflow-hidden rounded-[2px] bg-[var(--u5-bar-track)]">
                        <div className={`h-full ${highMem ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-bar-1)]"}`} style={{ width: `${Math.round(barRatio * 100)}%` }} />
                      </div>
                    </div>
                    <span className="u5-mono w-[108px] shrink-0 text-right text-[var(--u5-ink-2)]">
                      <strong className={highMem ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"}>{p.rssGb.toFixed(2)} GB</strong> · {p.cpuPct.toFixed(0)}%
                    </span>
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}
    </InstrumentPanel>
  );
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
  const [selectedEngineId, setSelectedEngineId] = useState<string | null>(null);
  const [showInstalled, setShowInstalled] = useState(expandedModels);

  const totalMem = m5.memoryTotalGb || 128;
  const gb = m5.gpuBudget;
  const ollamaEngine = m5.engines.find((e) => e.kind === "ollama");
  const onlineEngines = m5.engines.filter((e) => e.status === "online").length;

  const visibleLoadedModels = selectedEngineId
    ? m5.loadedModels.filter((lm) => lm.engineId === selectedEngineId)
    : m5.loadedModels;

  const installedList = m5.engines
    .filter((e) => !selectedEngineId || e.id === selectedEngineId)
    .flatMap((e) => (e.installedModels ?? []).map((name) => ({ engineLabel: e.label, kind: e.kind, name })));

  return (
    <div className="flex flex-col gap-6">
      <M5UnifiedMemorySection m5={m5} />

      {/* Cross-Linked M5 Local Engines ↔ Resident & Installed Models */}
      <InstrumentPanel
        title={tr("本地推理引擎与驻留模型")}
        badge={tr("引擎 {0}/{1} 在线 · 驻留 {2}", onlineEngines, m5.engines.length, m5.loadedModels.length)}
        actions={
          <div className="flex items-center gap-2 text-[length:var(--u5-fs-xs)]">
            {selectedEngineId && (
              <button
                type="button"
                onClick={() => setSelectedEngineId(null)}
                className="rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] px-2 py-0.5 text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"
              >
                {tr("清除引擎联动 ×")}
              </button>
            )}
            <button
              type="button"
              onClick={() => setShowInstalled((v) => !v)}
              className="text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
            >
              {showInstalled ? tr("收起已装清单") : tr("已装模型 ({0})", installedList.length)}
            </button>
          </div>
        }
      >
        {/* Interactive Engine Filter Row */}
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {m5.engines.map((eng) => {
            const active = selectedEngineId === eng.id;
            return (
              <button
                key={eng.id}
                type="button"
                onClick={() => setSelectedEngineId((prev) => (prev === eng.id ? null : eng.id))}
                className={`flex items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border px-3 py-2 text-left text-[length:var(--u5-fs-xs)] transition-colors ${
                  active
                    ? "border-[var(--u5-ink)] bg-[var(--u5-subtle)]"
                    : "border-[var(--u5-hairline)] bg-transparent hover:border-[var(--u5-border-strong)] hover:bg-[var(--u5-hover)]/50"
                }`}
              >
                <div className="flex min-w-0 items-center gap-2">
                  <span
                    className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                      eng.status === "online"
                        ? "bg-[var(--u5-ok)]"
                        : eng.status === "degraded"
                          ? "bg-[var(--u5-warn)]"
                          : "bg-[var(--u5-offline)]"
                    }`}
                  />
                  <div className="min-w-0">
                    <div className="truncate font-medium text-[var(--u5-ink)]">{eng.label}</div>
                    <div className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
                      {eng.port ? `:${eng.port}` : eng.kind} · {tr("驻留")} {eng.loadedCount} · {tr("已装")} {eng.installedCount}
                    </div>
                  </div>
                </div>
                <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                  {eng.rssMb && eng.rssMb > 0 ? `${(eng.rssMb / 1024).toFixed(1)}G` : eng.latencyMs ? `${eng.latencyMs}ms` : eng.status}
                </span>
              </button>
            );
          })}
        </div>

        {/* Linked Resident Models Table */}
        <div className="flex flex-col gap-2 pt-1">
          {visibleLoadedModels.length === 0 ? (
            <ActionEmptyState
              title={selectedEngineId ? tr("当前选中引擎暂无显存驻留模型") : tr("当前无驻留模型")}
              detail={tr("M5 统一内存与显存空闲，按需请求本地推理时将自动拉起模型。")}
              actionLabel={selectedEngineId ? tr("显示全部引擎") : undefined}
              onAction={selectedEngineId ? () => setSelectedEngineId(null) : undefined}
            />
          ) : (
            <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
              {visibleLoadedModels.map((lm) => {
                const canUnload = lm.engineKind === "ollama";
                const busyKey = `unload:${lm.name}`;
                const vramRatio = Math.max(0.03, Math.min(1, lm.vramGb / totalMem));
                return (
                  <div
                    key={`${lm.engineId}-${lm.name}`}
                    className="flex flex-wrap items-center justify-between gap-3 py-2.5 text-[length:var(--u5-fs-xs)]"
                  >
                    <div className="flex min-w-0 flex-1 items-center gap-2.5">
                      <span className="u5-mono w-[52px] shrink-0 text-[11px] text-[var(--u5-ink-3)]">{lm.engineKind}</span>
                      <span className="truncate font-medium text-[var(--u5-ink)]">{lm.name}</span>
                      {lm.quantization && (
                        <span className="u5-mono shrink-0 text-[11px] text-[var(--u5-ink-3)]">{lm.quantization}</span>
                      )}
                      {lm.processor && (
                        <span className="u5-mono hidden shrink-0 text-[11px] text-[var(--u5-ink-3)] sm:inline">
                          · {lm.processor}
                        </span>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-3">
                      {lm.vramGb > 0.05 && (
                        <div className="hidden w-[72px] sm:block">
                          <div className="h-1 w-full overflow-hidden rounded-[2px] bg-[var(--u5-bar-track)]">
                            <div className="h-full bg-[var(--u5-bar-1)]" style={{ width: `${Math.round(vramRatio * 100)}%` }} />
                          </div>
                        </div>
                      )}
                      <span className="u5-mono w-[56px] text-right font-medium text-[var(--u5-ink)]">
                        {lm.vramGb > 0.05 ? `${lm.vramGb.toFixed(1)} GB` : "—"}
                      </span>
                      {canUnload && (
                        <button
                          type="button"
                          disabled={Boolean(busy)}
                          onClick={() => onUnloadOllama(lm.name, ollamaEngine?.port)}
                          className="u5-btn u5-btn-secondary h-[24px] px-2 text-[11px] hover:border-[var(--u5-warn)] hover:text-[var(--u5-warn)]"
                        >
                          {busy === busyKey ? tr("卸载中…") : tr("卸载")}
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          )}
        </div>

        {/* Nested Collapsible Drawer: GPU Leases + Active Callers + Installed Models */}
        {(showInstalled || (gb?.leases?.length ?? 0) > 0 || m5.activeCallers.length > 0) && (
          <div className="grid grid-cols-1 gap-4 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3.5 lg:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">
                {tr("活跃调用方与 GPU 租约")} ({(gb?.leases ?? []).length + m5.activeCallers.length})
              </span>
              {(gb?.leases ?? []).map((l) => (
                <div
                  key={l.id}
                  className="flex items-center justify-between gap-2 border-b border-[var(--u5-hairline)] py-1.5 text-[length:var(--u5-fs-xs)] last:border-b-0"
                >
                  <span className="truncate font-medium text-[var(--u5-ink)]">
                    {l.owner} · {l.model || l.workload}
                  </span>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">{l.estimatedVramGb.toFixed(1)} GB</span>
                </div>
              ))}
              {m5.activeCallers.slice(0, 6).map((c, idx) => (
                <div
                  key={`${c.appName}-${c.engineId}-${idx}`}
                  className="flex items-center justify-between gap-2 border-b border-[var(--u5-hairline)] py-1.5 text-[length:var(--u5-fs-xs)] last:border-b-0"
                >
                  <span className="truncate text-[var(--u5-ink)]">
                    {c.appName} → {c.modelName || c.engineId}
                  </span>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">{c.state}</span>
                </div>
              ))}
              {(gb?.leases ?? []).length === 0 && m5.activeCallers.length === 0 && (
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {tr("当前无活跃重度 GPU 租约")}
                </span>
              )}
            </div>

            {showInstalled && (
              <div className="flex flex-col gap-1.5">
                <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">
                  {tr("已安装模型清单")} ({installedList.length})
                </span>
                {installedList.length === 0 ? (
                  <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("暂无记录")}</span>
                ) : (
                  <div className="flex flex-wrap gap-1.5">
                    {installedList.slice(0, 24).map((item) => (
                      <span
                        key={`${item.engineLabel}-${item.name}`}
                        className="u5-mono rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 py-0.5 text-[11px] text-[var(--u5-ink-2)]"
                      >
                        {item.name}
                      </span>
                    ))}
                  </div>
                )}
              </div>
            )}
          </div>
        )}
      </InstrumentPanel>
    </div>
  );
}
