import { useCallback, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  runModelAction,
  type ModelNodeSnapshot,
} from "../../engine/api/controlPlaneApi";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import {
  PrecisionGauge,
  SegmentedCapacityBar,
  type CapacitySegment,
} from "../../components/v5/UniFiPrimitives";
import { humanAgoSec } from "./ModelsRoutingBoard";

function humanPressureBadge(pressure?: string): { label: string; cls: string } {
  const p = (pressure || "normal").toLowerCase();
  if (p === "critical") return { label: tr("内存高压"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  if (p === "warn") return { label: tr("内存偏紧"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  return { label: tr("内存平稳"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
}

function humanThermalBadge(thermal?: string): { label: string; cls: string } | null {
  const t = (thermal || "nominal").toLowerCase();
  if (t === "critical") return { label: tr("严重热节流"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  if (t === "serious") return { label: tr("触发热节流"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  if (t === "fair") return { label: tr("温升注意"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  return null;
}

function humanCallerState(state: string): { label: string; cls: string } {
  if (state === "active") return { label: tr("实时调用"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
  if (state === "tunnel") return { label: tr("跨机隧道"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
  if (state === "preload") return { label: tr("常驻预载"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
  return { label: tr("近期调用"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
}

function ModelNodeCoolingSection({
  cooling,
  coolerBusy,
  onSelectMode,
}: {
  cooling: NonNullable<ModelNodeSnapshot["cooling"]>;
  coolerBusy: string;
  onSelectMode: (mode: "conservative" | "strong" | "const") => void;
}) {
  const hasCpu = typeof cooling.cpuTempC === "number" && cooling.cpuTempC > 0;
  const hasGpu = typeof cooling.gpuTempC === "number" && cooling.gpuTempC > 0;
  const hasDew = typeof cooling.dewDeltaC === "number";

  return (
    <div className="flex flex-col gap-2.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 p-3 text-[length:var(--u5-fs-xs)]">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
          <span className="inline-flex items-center gap-1.5 font-medium text-[var(--u5-ink)]">
            <span
              className={`h-1.5 w-1.5 rounded-full ${
                cooling.connected ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]"
              }`}
            />
            {cooling.deviceName || tr("外部水冷底座")}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("冷板")} {cooling.leftPlateC?.toFixed(0) ?? "—"}/{cooling.rightPlateC?.toFixed(0) ?? "—"}°C · {tr("水温")}{" "}
            {cooling.waterTempC?.toFixed(0) ?? "—"}°C · {tr("室温")} {cooling.envTempC?.toFixed(0) ?? "—"}°C
          </span>
        </div>
        <div className="u5-mono flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-xs)]">
          <span className="text-[var(--u5-ink-3)]">
            {tr("泵/扇")} {cooling.pumpPct ?? 0}% · {tr("制冷")} {cooling.powerPct ?? 0}%
          </span>
          {(cooling.dewDeltaC ?? 0) >= 7 ? (
            <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
              {tr("防结露 Δ{0}°C", cooling.dewDeltaC?.toFixed(1) ?? "")}
            </span>
          ) : (
            <span
              className={`u5-badge ${
                cooling.connected
                  ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                  : "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
              }`}
            >
              {cooling.connected
                ? cooling.presetLabel || cooling.modeTitle || tr("水冷联控正常")
                : tr("水冷未连接")}
            </span>
          )}
          {cooling.connected && (
            <div className="inline-flex items-center gap-1 pl-1">
              {(
                [
                  { key: "conservative", label: tr("保守") },
                  { key: "strong", label: tr("强劲") },
                  { key: "const", label: tr("恒温") },
                ] as const
              ).map((item) => {
                const active =
                  cooling.preset === item.key ||
                  (item.key === "conservative" && cooling.preset === "3stage-conservative") ||
                  (item.key === "strong" && cooling.preset === "3stage-strong");
                const busy = coolerBusy === item.key;
                return (
                  <button
                    key={item.key}
                    type="button"
                    disabled={Boolean(coolerBusy)}
                    onClick={() => onSelectMode(item.key)}
                    className={`rounded-[var(--u5-r-xs)] border px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium transition-colors disabled:opacity-50 ${
                      active
                        ? "border-[var(--u5-blue)] bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                        : "border-[var(--u5-hairline)] bg-[var(--u5-surface)] text-[var(--u5-ink-2)] hover:border-[var(--u5-blue)]/60 hover:text-[var(--u5-ink)]"
                    }`}
                  >
                    {busy ? "…" : item.label}
                  </button>
                );
              })}
            </div>
          )}
        </div>
      </div>

      {(hasCpu || hasGpu || hasDew) && (
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
          {hasCpu && (
            <PrecisionGauge
              label="CPU"
              value={cooling.cpuTempC ?? 0}
              max={100}
              unit="°C"
              warnAt={65}
              badAt={78}
              sublabel={`${tr("冷板")} ${cooling.leftPlateC?.toFixed(0) ?? "—"}°C`}
            />
          )}
          {hasGpu && (
            <PrecisionGauge
              label="GPU"
              value={cooling.gpuTempC ?? 0}
              max={100}
              unit="°C"
              warnAt={65}
              badAt={78}
              sublabel={`${tr("水温")} ${cooling.waterTempC?.toFixed(0) ?? "—"}°C`}
            />
          )}
          {hasDew && (
            <PrecisionGauge
              label="ΔT"
              value={Math.max(0, cooling.dewDeltaC ?? 0)}
              max={10}
              unit="°C"
              warnAt={6}
              badAt={7}
              sublabel={`${tr("室温")} ${cooling.envTempC?.toFixed(0) ?? "—"}°C`}
            />
          )}
        </div>
      )}
    </div>
  );
}

function ModelNodeRuntimeGrid({
  node,
  totalVram,
  unloading,
  onUnload,
}: {
  node: ModelNodeSnapshot;
  totalVram: number;
  unloading: string;
  onUnload: (modelName: string, engineId: string) => void;
}) {
  return (
    <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
      <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 p-2.5">
        <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("本地推理引擎")}</span>
          <span className="u5-mono text-[var(--u5-ink-3)]">{node.engines.length}</span>
        </div>
        {node.engines.length === 0 ? (
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("未检测到运行中的模型引擎")}</div>
        ) : (
          <div className="flex flex-col gap-1.5">
            {node.engines.map((eng) => {
              const tip =
                eng.installedModels && eng.installedModels.length > 0
                  ? `${tr("已安装模型")}: ${eng.installedModels.join(", ")}`
                  : eng.endpoint || eng.id;
              return (
                <ModernTooltip key={eng.id} content={tip}>
                  <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                    <span className="flex min-w-0 items-center gap-1.5">
                      <span
                        className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                          eng.status === "online" ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"
                        }`}
                      />
                      <span className="truncate font-medium text-[var(--u5-ink)]">{eng.label}</span>
                      {eng.port ? <span className="u5-mono text-[var(--u5-ink-3)]">:{eng.port}</span> : null}
                    </span>
                    <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                      {eng.status !== "online"
                        ? tr("异常")
                        : eng.rssMb && eng.rssMb >= 1024
                          ? `${(eng.rssMb / 1024).toFixed(1)}GB · ${eng.installedCount}`
                          : eng.latencyMs
                            ? `${eng.latencyMs}ms · ${eng.installedCount}`
                            : `${Math.round(eng.rssMb || 0)}MB`}
                    </span>
                  </div>
                </ModernTooltip>
              );
            })}
          </div>
        )}
      </div>

      <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 p-2.5">
        <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("当前驻留模型")}</span>
          <span className="u5-mono text-[var(--u5-ink-3)]">
            {node.loadedModels.length} · {totalVram.toFixed(1)} GB
          </span>
        </div>
        {node.loadedModels.length === 0 ? (
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("当前无大模型常驻显存（按需冷启动）")}
          </div>
        ) : (
          <div className="flex flex-col gap-1.5">
            {node.loadedModels.map((m, idx) => {
              const canUnload = m.engineKind === "ollama" && m.engineId.endsWith("-11444");
              return (
                <div
                  key={`${m.engineId}-${m.name}-${idx}`}
                  className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]"
                >
                  <span className="u5-mono truncate font-medium text-[var(--u5-ink)]">{m.name}</span>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <span className="u5-mono text-[var(--u5-ink-2)]">
                      {m.vramGb > 0 ? `${m.vramGb.toFixed(1)} GB` : "—"}
                    </span>
                    {canUnload && (
                      <button
                        type="button"
                        onClick={() => onUnload(m.name, m.engineId)}
                        disabled={unloading === m.name}
                        className="u5-btn u5-btn-ghost px-1.5 py-0 text-[length:var(--u5-fs-xs)]"
                      >
                        {unloading === m.name ? tr("卸载中") : tr("卸载")}
                      </button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}

function ModelNodeCallersPanel({
  node,
  errCallCount,
}: {
  node: ModelNodeSnapshot;
  errCallCount: number;
}) {
  const gb = node.gpuBudget;
  return (
    <>
      {gb && (gb.leases.length > 0 || gb.waiters.length > 0) && (
        <div className="flex flex-col gap-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-warn)]/30 bg-[var(--u5-warn-soft)]/50 px-2.5 py-2 text-[length:var(--u5-fs-xs)]">
          <div className="font-semibold text-[var(--u5-ink)]">{tr("活跃 GPU 租约与排队队列")}</div>
          {gb.leases.map((l) => (
            <div key={l.id} className="u5-mono flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
              <span className="truncate text-[var(--u5-ink)]">
                [P{l.priority}] {l.owner} → {l.model || l.workload}
              </span>
              <span className="shrink-0 text-[var(--u5-ink-2)]">{l.estimatedVramGb.toFixed(0)} GB</span>
            </div>
          ))}
          {gb.waiters.map((w) => (
            <div key={w.id} className="u5-mono flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span className="truncate">
                {tr("排队中")} [P{w.priority}] {w.owner} ({w.workload})
              </span>
              <span>PID {w.pid || "—"}</span>
            </div>
          ))}
        </div>
      )}

      {node.anomalies.length > 0 && (
        <div className="flex flex-col gap-1.5">
          {node.anomalies.map((a, idx) => (
            <div
              key={`${a.code}-${a.engineId || idx}`}
              className={`rounded-[var(--u5-r-xs)] border px-3 py-2 text-[length:var(--u5-fs-xs)] ${
                a.severity === "critical"
                  ? "border-[var(--u5-bad)]/30 bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                  : "border-[var(--u5-warn)]/30 bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
              }`}
            >
              <div className="font-semibold">{a.title}</div>
              <div className="mt-0.5 text-[var(--u5-ink-2)]">{a.summary}</div>
            </div>
          ))}
        </div>
      )}

      <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 p-2.5">
        <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("活跃调用归因（App → 模型）")}</span>
          <span className="u5-mono text-[var(--u5-ink-3)]">
            {tr("{0} 项", node.activeCallers.length)}
            {errCallCount > 0 ? ` · ${tr("近期 {0} 次报错", errCallCount)}` : ""}
          </span>
        </div>
        {node.activeCallers.length === 0 ? (
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("当前暂无活跃本地模型调用进程")}
          </div>
        ) : (
          <div className="flex flex-col gap-1">
            {node.activeCallers.slice(0, 6).map((c, idx) => {
              const st = humanCallerState(c.state);
              return (
                <div
                  key={`${c.appName}-${c.engineId}-${idx}`}
                  className="flex flex-wrap items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]"
                >
                  <div className="flex min-w-0 items-center gap-1.5">
                    <span className={`u5-badge shrink-0 ${st.cls}`}>{st.label}</span>
                    <span className="truncate font-medium text-[var(--u5-ink)]">{c.appName}</span>
                    <span className="text-[var(--u5-ink-3)]">→</span>
                    <span className="u5-mono truncate text-[var(--u5-ink-2)]">
                      {c.modelName || c.engineId}
                    </span>
                  </div>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">
                    {c.rssMb && c.rssMb >= 1024
                      ? `${(c.rssMb / 1024).toFixed(1)} GB`
                      : c.rssMb
                        ? `${Math.round(c.rssMb)}MB`
                        : c.remoteHost || c.engineId}
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </>
  );
}

export function ModelNodeCard({ node, onRefresh }: { node: ModelNodeSnapshot; onRefresh: () => void }) {
  const [unloading, setUnloading] = useState("");
  const [coolerBusy, setCoolerBusy] = useState("");
  const [unloadMsg, setUnloadMsg] = useState("");

  const memPct =
    node.memoryTotalGb > 0
      ? Math.max(0, Math.min(100, Math.round((node.memoryUsedGb / node.memoryTotalGb) * 100)))
      : 0;
  const gb = node.gpuBudget;
  const reservedGb = gb?.reservedTotalGb ?? 0;
  const dynamicGb = gb?.activeVramGb ?? 0;
  const freeGb = Math.max(0, node.memoryTotalGb - node.memoryUsedGb);
  const sysGb = Math.max(0, node.memoryUsedGb - reservedGb - dynamicGb);

  const pressure = humanPressureBadge(node.memoryPressure);
  const thermal = humanThermalBadge(node.thermalState);
  const totalVram = node.loadedModels.reduce((acc, m) => acc + (m.vramGb || 0), 0);
  const errCalls = node.recentCalls.filter((e) => e.statusCode >= 500 || Boolean(e.error));

  const memSegments: CapacitySegment[] = [
    ...(reservedGb > 0
      ? [
          {
            id: "l0",
            label: tr("L0 常驻"),
            value: reservedGb,
            tone: "ok" as const,
            displayValue: `${reservedGb.toFixed(0)}G`,
          },
        ]
      : []),
    ...(gb
      ? [
          {
            id: "dynamic",
            label: tr("动态租约"),
            value: dynamicGb,
            tone: "warn" as const,
            displayValue: `${dynamicGb.toFixed(1)}/${gb.maxTotalVramGb.toFixed(0)}G (${tr("重槽")} ${gb.activeHeavy}/${gb.maxConcurrentHeavyJobs})`,
          },
        ]
      : []),
    {
      id: "sys",
      label: tr("系统/应用"),
      value: sysGb,
      tone: memPct >= 88 ? "bad" : "blue",
      displayValue: `${sysGb.toFixed(1)}G`,
    },
    {
      id: "free",
      label: tr("空闲"),
      value: freeGb,
      tone: "offline",
      displayValue: `${freeGb.toFixed(1)}G`,
    },
  ];

  const handleUnload = useCallback(
    async (modelName: string, engineId: string) => {
      const port = engineId.endsWith("-11434") ? 11434 : 11444;
      setUnloading(modelName);
      setUnloadMsg("");
      try {
        const res = await runModelAction({ action: "unload_ollama", nodeId: node.nodeId, port, model: modelName });
        setUnloadMsg(res.message);
        onRefresh();
      } catch (err) {
        setUnloadMsg(err instanceof Error ? err.message : tr("卸载失败"));
      } finally {
        setUnloading("");
      }
    },
    [node.nodeId, onRefresh],
  );

  const handleCoolerMode = useCallback(
    async (mode: "conservative" | "strong" | "const") => {
      setCoolerBusy(mode);
      setUnloadMsg("");
      try {
        const res = await runModelAction({ action: "set_cooler_mode", nodeId: node.nodeId, model: mode });
        setUnloadMsg(res.message);
        onRefresh();
      } catch (err) {
        setUnloadMsg(err instanceof Error ? err.message : tr("水冷切档失败"));
      } finally {
        setCoolerBusy("");
      }
    },
    [node.nodeId, onRefresh],
  );

  return (
    <div className="flex min-w-0 flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <span
              className={`h-2 w-2 shrink-0 rounded-full ${
                node.stale
                  ? "bg-[var(--u5-offline)]"
                  : node.anomalies.length > 0
                    ? "bg-[var(--u5-warn)]"
                    : "bg-[var(--u5-ok)]"
              }`}
            />
            <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
              {node.hostName}
            </span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {node.nodeId}
            </span>
          </div>
          <div className="u5-mono mt-0.5 flex flex-wrap items-center gap-x-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>
              {tr("统一内存")} {node.memoryUsedGb.toFixed(1)}/{node.memoryTotalGb.toFixed(0)} GB ({memPct}%)
            </span>
            {node.swapUsedGb > 0 && <span>· Swap {node.swapUsedGb.toFixed(1)} GB</span>}
            {typeof node.cpuLoad1 === "number" && node.cpuLoad1 > 0 && (
              <span>· {tr("负载")} {node.cpuLoad1.toFixed(2)}</span>
            )}
            <span>· {humanAgoSec(node.receivedAt || node.collectedAt)}</span>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {node.stale ? (
            <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("探针离线")}</span>
          ) : (
            <span className={`u5-badge ${pressure.cls}`}>{pressure.label}</span>
          )}
          {thermal && <span className={`u5-badge ${thermal.cls}`}>{thermal.label}</span>}
        </div>
      </div>

      {node.memoryTotalGb > 0 && (
        <SegmentedCapacityBar total={node.memoryTotalGb} segments={memSegments} unit="GB" heightClass="h-2" />
      )}

      {node.cooling && (
        <ModelNodeCoolingSection
          cooling={node.cooling}
          coolerBusy={coolerBusy}
          onSelectMode={(mode) => void handleCoolerMode(mode)}
        />
      )}

      {unloadMsg && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-blue)]/25 bg-[var(--u5-blue-soft)]/40 px-2.5 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
          {unloadMsg}
        </div>
      )}

      <ModelNodeRuntimeGrid
        node={node}
        totalVram={totalVram}
        unloading={unloading}
        onUnload={(name, engineId) => void handleUnload(name, engineId)}
      />

      <ModelNodeCallersPanel node={node} errCallCount={errCalls.length} />
    </div>
  );
}
