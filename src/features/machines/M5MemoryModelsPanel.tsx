import { tr } from "../../i18n/index.ts";
import {
  ActionEmptyState,
  InstrumentPanel,
  KpiMetricTile,
  SegmentedCapacityBar,
  type CapacitySegment,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";
import type { ModelNodeSnapshot } from "../../engine/api/controlPlaneApi";

function pressureMeta(p?: string): { label: string; tone: TelemetryTone } {
  if (p === "critical") return { label: tr("内存紧缺"), tone: "bad" };
  if (p === "warn") return { label: tr("压力偏高"), tone: "warn" };
  return { label: tr("内存宽裕"), tone: "ok" };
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

  const memorySegments: CapacitySegment[] = [
    {
      id: "l0",
      label: tr("L0 常驻"),
      value: reservedGb,
      tone: "ok",
      displayValue: `${reservedGb.toFixed(1)} GB`,
    },
    {
      id: "gpu-lease",
      label: tr("动态 GPU 租约"),
      value: dynamicGb,
      tone: "warn",
      displayValue: `${dynamicGb.toFixed(1)} GB (${gb?.activeHeavy ?? 0}/${gb?.maxConcurrentHeavyJobs ?? 1})`,
    },
    {
      id: "active",
      label: tr("Active"),
      value: md?.activeGb ?? 0,
      tone: "blue",
      displayValue: md ? `${md.activeGb.toFixed(1)} GB` : "—",
    },
    {
      id: "wired",
      label: tr("Wired"),
      value: md?.wiredGb ?? 0,
      tone: "default",
      displayValue: md ? `${md.wiredGb.toFixed(1)} GB` : "—",
    },
    {
      id: "compressed",
      label: tr("Compressed"),
      value: md?.compressedGb ?? 0,
      tone: "bad",
      displayValue: md ? `${md.compressedGb.toFixed(1)} GB` : "—",
    },
    {
      id: "cached",
      label: tr("Cached"),
      value: md?.cachedGb ?? 0,
      tone: "offline",
      displayValue: md ? `${md.cachedGb.toFixed(1)} GB` : "—",
    },
  ];
  const segmentSum = memorySegments.reduce((acc, s) => acc + Math.max(0, s.value), 0);
  const barTotal = Math.max(totalMem, segmentSum);

  const topProcesses = (m5.topProcesses ?? []).slice(0, 6);
  const maxProcessRss = Math.max(1, ...topProcesses.map((p) => p.rssGb));

  const ollamaEngine = m5.engines.find((e) => e.kind === "ollama");
  const onlineEngines = m5.engines.filter((e) => e.status === "online").length;
  const installedList = m5.engines.flatMap((e) =>
    (e.installedModels ?? []).map((name) => ({ engineLabel: e.label, kind: e.kind, name })),
  );

  return (
    <div className="flex flex-col gap-4">
      {/* Unified Memory Deep Breakdown + Top 6 Processes */}
      <InstrumentPanel
        title={tr("M5 统一内存与显存预算 ({0} GB)", totalMem.toFixed(0))}
        tone={pMeta.tone}
        badge={pMeta.label}
        badgeTone={pMeta.tone}
        actions={
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            {m5.memoryUsedGb.toFixed(1)} GB / {totalMem.toFixed(0)} GB ({usedPct}%) · Swap {m5.swapUsedGb.toFixed(2)} GB
          </span>
        }
      >
        {/* Key Memory Budget KPIs */}
        <div className="grid grid-cols-2 gap-2.5 lg:grid-cols-4">
          <KpiMetricTile
            label={tr("统一内存已用")}
            value={m5.memoryUsedGb.toFixed(1)}
            unit={`/ ${totalMem.toFixed(0)} GB`}
            tone={usedPct >= 88 ? "bad" : usedPct >= 75 ? "warn" : "blue"}
            detail={`${usedPct}% · ${tr("空闲")} ${Math.max(0, totalMem - m5.memoryUsedGb).toFixed(1)} GB`}
          />
          <KpiMetricTile
            label={tr("L0 常驻预留")}
            value={reservedGb.toFixed(1)}
            unit="GB"
            tone="ok"
            detail={tr("常驻模型低延迟护航")}
          />
          <KpiMetricTile
            label={tr("动态 GPU 租约")}
            value={dynamicGb.toFixed(1)}
            unit="GB"
            tone={dynamicGb > 0 ? "warn" : "default"}
            detail={tr("重度任务 {0}/{1}", gb?.activeHeavy ?? 0, gb?.maxConcurrentHeavyJobs ?? 1)}
          />
          <KpiMetricTile
            label={tr("压缩与 Swap")}
            value={md ? md.compressedGb.toFixed(1) : m5.swapUsedGb.toFixed(2)}
            unit="GB"
            tone={m5.swapUsedGb >= 4 ? "warn" : "default"}
            detail={`Swap ${m5.swapUsedGb.toFixed(2)} GB · ${tr("缓存")} ${md ? `${md.cachedGb.toFixed(1)} GB` : "—"}`}
          />
        </div>

        {/* 128GB Unified Memory Segmented Bar */}
        <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 px-3.5 py-3">
          <SegmentedCapacityBar total={barTotal} segments={memorySegments} unit="GB" heightClass="h-3" />
        </div>

        {/* Top 6 Memory Consumers with Visual RSS Bars */}
        {topProcesses.length > 0 && (
          <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3">
            <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
              <span className="font-medium text-[var(--u5-ink-2)]">{tr("M5 内存占用 Top 6 进程")}</span>
              <span className="u5-mono text-[var(--u5-ink-3)]">{tr("按 RSS 占比可视化")}</span>
            </div>
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
              {topProcesses.map((p) => {
                const barRatio = Math.max(0.04, Math.min(1, p.rssGb / maxProcessRss));
                const highMem = p.rssGb >= 16;
                return (
                  <div
                    key={`${p.pid}-${p.name}`}
                    className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 px-3 py-2 text-[length:var(--u5-fs-xs)]"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="min-w-0 truncate font-medium text-[var(--u5-ink)]" title={`PID ${p.pid}`}>
                        {p.name}
                      </span>
                      <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                        <strong className={highMem ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"}>
                          {p.rssGb.toFixed(2)} GB
                        </strong>{" "}
                        · {p.cpuPct.toFixed(0)}%
                      </span>
                    </div>
                    <div className="u5-meter-track">
                      <div
                        className={`u5-meter-fill ${highMem ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]"}`}
                        style={{ transform: `scaleX(${barRatio})` }}
                      />
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </InstrumentPanel>

      {/* M5 Local Engines & Resident Models Control */}
      <InstrumentPanel
        title={tr("M5 本地模型与推理引擎控制")}
        tone={onlineEngines > 0 ? "ok" : "offline"}
        badge={tr("引擎 {0}/{1} 在线", onlineEngines, m5.engines.length)}
        badgeTone={onlineEngines > 0 ? "ok" : "offline"}
        subtitle={tr("驻留模型 {0}", m5.loadedModels.length)}
      >
        {/* Engine Status Strip */}
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
          {m5.engines.map((eng) => (
            <div
              key={eng.id}
              className="flex items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 px-3 py-2 text-[length:var(--u5-fs-xs)]"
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
                  <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {eng.port ? `:${eng.port}` : eng.kind} · {tr("驻留")} {eng.loadedCount} · {tr("已装")} {eng.installedCount}
                  </div>
                </div>
              </div>
              <div className="u5-mono shrink-0 text-right font-medium text-[var(--u5-ink-2)]">
                {eng.rssMb && eng.rssMb > 0 ? `${(eng.rssMb / 1024).toFixed(1)}G` : eng.latencyMs ? `${eng.latencyMs}ms` : eng.status}
              </div>
            </div>
          ))}
        </div>

        {/* Resident Models with 1-click Unload */}
        <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3">
          <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
            <span className="font-medium text-[var(--u5-ink-2)]">{tr("当前显存驻留模型")}</span>
            <span className="u5-mono text-[var(--u5-ink-3)]">
              {m5.loadedModels.length} {tr("个模型驻留")}
            </span>
          </div>
          {m5.loadedModels.length === 0 ? (
            <ActionEmptyState
              title={tr("当前无驻留模型")}
              detail={tr("M5 统一内存与显存空闲，按需请求本地推理时将自动拉起模型。")}
            />
          ) : (
            <div className="divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/25">
              {m5.loadedModels.map((lm) => {
                const canUnload = lm.engineKind === "ollama";
                const busyKey = `unload:${lm.name}`;
                const vramRatio = Math.max(0.03, Math.min(1, lm.vramGb / totalMem));
                return (
                  <div
                    key={`${lm.engineId}-${lm.name}`}
                    className="flex flex-wrap items-center justify-between gap-3 px-3 py-2.5 text-[length:var(--u5-fs-xs)]"
                  >
                    <div className="flex min-w-0 flex-1 items-center gap-2">
                      <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{lm.engineKind}</span>
                      <span className="truncate font-semibold text-[var(--u5-ink)]">{lm.name}</span>
                      {lm.quantization && (
                        <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">{lm.quantization}</span>
                      )}
                      {lm.processor && (
                        <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">· {lm.processor}</span>
                      )}
                    </div>
                    <div className="flex shrink-0 items-center gap-3">
                      {lm.vramGb > 0.05 && (
                        <div className="hidden w-[72px] sm:block">
                          <div className="u5-meter-track">
                            <div className="u5-meter-fill bg-[var(--u5-blue)]" style={{ transform: `scaleX(${vramRatio})` }} />
                          </div>
                        </div>
                      )}
                      <span className="u5-mono w-[56px] text-right font-semibold text-[var(--u5-ink)]">
                        {lm.vramGb > 0.05 ? `${lm.vramGb.toFixed(1)} GB` : "—"}
                      </span>
                      {canUnload && (
                        <button
                          type="button"
                          disabled={Boolean(busy)}
                          onClick={() => onUnloadOllama(lm.name, ollamaEngine?.port)}
                          className="u5-tactile rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)] hover:border-[var(--u5-warn)] hover:text-[var(--u5-warn)] disabled:opacity-50"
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
              <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">
                {tr("活跃调用方与 GPU 租约")} ({(gb?.leases ?? []).length + m5.activeCallers.length})
              </span>
              {(gb?.leases ?? []).map((l) => (
                <div
                  key={l.id}
                  className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-blue-soft)]/40 px-2.5 py-1.5 text-[length:var(--u5-fs-xs)]"
                >
                  <span className="truncate font-medium text-[var(--u5-ink)]">
                    {l.owner} · {l.model || l.workload}
                  </span>
                  <span className="u5-mono shrink-0 text-[var(--u5-blue)]">{l.estimatedVramGb.toFixed(1)} GB</span>
                </div>
              ))}
              {m5.activeCallers.slice(0, 6).map((c, idx) => (
                <div
                  key={`${c.appName}-${c.engineId}-${idx}`}
                  className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]/40 px-2.5 py-1.5 text-[length:var(--u5-fs-xs)]"
                >
                  <span className="truncate text-[var(--u5-ink)]">
                    {c.appName} → {c.modelName || c.engineId}
                  </span>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">{c.state}</span>
                </div>
              ))}
              {(gb?.leases ?? []).length === 0 && m5.activeCallers.length === 0 && (
                <ActionEmptyState
                  title={tr("当前无活跃模型调用或重度 GPU 租约")}
                  detail={tr("多模型调度租约空闲，随时可承接推理与向量化任务。")}
                />
              )}
            </div>

            <div className="flex flex-col gap-1.5">
              <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">
                {tr("本机已安装模型清单")} ({installedList.length})
              </span>
              {installedList.length === 0 ? (
                <ActionEmptyState title={tr("暂无已安装模型记录")} />
              ) : (
                <div className="flex flex-wrap gap-1.5">
                  {installedList.slice(0, 24).map((item) => (
                    <span
                      key={`${item.engineLabel}-${item.name}`}
                      className="u5-mono rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-2 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]"
                    >
                      {item.name}
                    </span>
                  ))}
                </div>
              )}
            </div>
          </div>
        )}
      </InstrumentPanel>
    </div>
  );
}
