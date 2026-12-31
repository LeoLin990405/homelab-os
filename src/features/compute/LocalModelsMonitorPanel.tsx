import { useCallback, useEffect, useState } from "react";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import {
  fetchManagedModels,
  runModelAction,
  type ModelFleetResponse,
  type ModelNodeSnapshot,
} from "../../engine/api/controlPlaneApi";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import {
  ConnectedClientsAndFeed,
  RoutingWorkflowBoard,
  humanAgoSec,
} from "./ModelsRoutingBoard";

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

function ModelNodeCard({ node, onRefresh }: { node: ModelNodeSnapshot; onRefresh: () => void }) {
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

  const reservedPct =
    node.memoryTotalGb > 0 && reservedGb > 0
      ? Math.min(100, Math.round((reservedGb / node.memoryTotalGb) * 100))
      : 0;
  const dynamicPct =
    node.memoryTotalGb > 0 && dynamicGb > 0
      ? Math.min(Math.max(0, 100 - reservedPct), Math.round((dynamicGb / node.memoryTotalGb) * 100))
      : 0;
  const sysPct = Math.max(0, memPct - reservedPct - dynamicPct);

  const pressure = humanPressureBadge(node.memoryPressure);
  const thermal = humanThermalBadge(node.thermalState);
  const totalVram = node.loadedModels.reduce((acc, m) => acc + (m.vramGb || 0), 0);
  const errCalls = node.recentCalls.filter((e) => e.statusCode >= 500 || Boolean(e.error));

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
                  ? "bg-[var(--u5-ink-3)]"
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
        <div className="flex flex-col gap-1.5">
          <div className="flex h-2 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
            {reservedPct > 0 && (
              <div className="h-full bg-[var(--u5-ok)]" style={{ width: `${reservedPct}%` }} />
            )}
            {dynamicPct > 0 && (
              <div className="h-full bg-[var(--u5-warn)]" style={{ width: `${dynamicPct}%` }} />
            )}
            {sysPct > 0 && (
              <div
                className={`h-full ${memPct >= 88 ? "bg-[var(--u5-bad)]" : "bg-[var(--u5-blue)]"}`}
                style={{ width: `${sysPct}%` }}
              />
            )}
          </div>
          <div className="u5-mono flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[10px] text-[var(--u5-ink-3)]">
            {reservedGb > 0 && (
              <span className="inline-flex items-center gap-1">
                <span className="h-1.5 w-1.5 rounded-full bg-[var(--u5-ok)]" />
                {tr("L0 常驻")} {reservedGb.toFixed(0)}G
              </span>
            )}
            {gb && (
              <span className="inline-flex items-center gap-1">
                <span className="h-1.5 w-1.5 rounded-full bg-[var(--u5-warn)]" />
                {tr("动态租约")} {dynamicGb.toFixed(1)}/{gb.maxTotalVramGb.toFixed(0)}G ({tr("重槽")} {gb.activeHeavy}/{gb.maxConcurrentHeavyJobs})
              </span>
            )}
            <span className="inline-flex items-center gap-1">
              <span className="h-1.5 w-1.5 rounded-full bg-[var(--u5-blue)]" />
              {tr("系统/应用")} {sysGb.toFixed(1)}G
            </span>
            <span>
              {tr("空闲")} {freeGb.toFixed(1)}G
            </span>
          </div>
        </div>
      )}

      {node.cooling && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/70 px-3 py-2 text-[length:var(--u5-fs-xs)]">
          <div className="flex flex-wrap items-center gap-x-2.5 gap-y-1">
            <span className="inline-flex items-center gap-1.5 font-medium text-[var(--u5-ink)]">
              <span
                className={`h-1.5 w-1.5 rounded-full ${
                  node.cooling.connected ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]"
                }`}
              />
              {node.cooling.deviceName || tr("外部水冷底座")}
            </span>
            <span className="u5-mono text-[11px] text-[var(--u5-ink-2)]">
              CPU {node.cooling.cpuTempC?.toFixed(1) ?? "—"}°C
              {node.cooling.gpuTempC ? ` · GPU ${node.cooling.gpuTempC.toFixed(1)}°C` : ""}
            </span>
            <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
              {tr("冷板")} {node.cooling.leftPlateC?.toFixed(0) ?? "—"}/{node.cooling.rightPlateC?.toFixed(0) ?? "—"}°C · {tr("水温")}{" "}
              {node.cooling.waterTempC?.toFixed(0) ?? "—"}°C · {tr("室温")} {node.cooling.envTempC?.toFixed(0) ?? "—"}°C
            </span>
          </div>
          <div className="u5-mono flex flex-wrap items-center gap-1.5 text-[11px]">
            <span className="text-[var(--u5-ink-3)]">
              {tr("泵/扇")} {node.cooling.pumpPct ?? 0}% · {tr("制冷")} {node.cooling.powerPct ?? 0}%
            </span>
            {(node.cooling.dewDeltaC ?? 0) >= 7 ? (
              <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
                {tr("防结露 Δ{0}°C", node.cooling.dewDeltaC?.toFixed(1) ?? "")}
              </span>
            ) : (
              <span
                className={`u5-badge ${
                  node.cooling.connected
                    ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                    : "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                }`}
              >
                {node.cooling.connected
                  ? node.cooling.presetLabel || node.cooling.modeTitle || tr("水冷联控正常")
                  : tr("水冷未连接")}
              </span>
            )}
            {node.cooling.connected && (
              <div className="inline-flex items-center gap-1 pl-1">
                {(
                  [
                    { key: "conservative", label: tr("保守") },
                    { key: "strong", label: tr("强劲") },
                    { key: "const", label: tr("恒温") },
                  ] as const
                ).map((item) => {
                  const active =
                    node.cooling?.preset === item.key ||
                    (item.key === "conservative" && node.cooling?.preset === "3stage-conservative") ||
                    (item.key === "strong" && node.cooling?.preset === "3stage-strong");
                  const busy = coolerBusy === item.key;
                  return (
                    <button
                      key={item.key}
                      type="button"
                      disabled={Boolean(coolerBusy)}
                      onClick={() => void handleCoolerMode(item.key)}
                      className={`rounded border px-1.5 py-0.5 text-[10px] font-medium transition-colors disabled:opacity-50 ${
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
      )}

      {gb && (gb.leases.length > 0 || gb.waiters.length > 0) && (
        <div className="flex flex-col gap-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-warn)]/30 bg-[var(--u5-warn-soft)]/50 px-2.5 py-2 text-[length:var(--u5-fs-xs)]">
          <div className="font-semibold text-[var(--u5-ink)]">{tr("活跃 GPU 租约与排队队列")}</div>
          {gb.leases.map((l) => (
            <div key={l.id} className="u5-mono flex items-center justify-between gap-2 text-[11px]">
              <span className="truncate text-[var(--u5-ink)]">
                [P{l.priority}] {l.owner} → {l.model || l.workload}
              </span>
              <span className="shrink-0 text-[var(--u5-ink-2)]">{l.estimatedVramGb.toFixed(0)} GB</span>
            </div>
          ))}
          {gb.waiters.map((w) => (
            <div key={w.id} className="u5-mono flex items-center justify-between gap-2 text-[11px] text-[var(--u5-ink-3)]">
              <span className="truncate">
                {tr("排队中")} [P{w.priority}] {w.owner} ({w.workload})
              </span>
              <span>PID {w.pid || "—"}</span>
            </div>
          ))}
        </div>
      )}

      {unloadMsg && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-blue)]/25 bg-[var(--u5-blue-soft)]/40 px-2.5 py-1.5 text-[11px] text-[var(--u5-ink)]">
          {unloadMsg}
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
                            ? `${(eng.rssMb / 1024).toFixed(1)}GB · ${eng.installedCount} 模型`
                            : eng.latencyMs
                              ? `${eng.latencyMs}ms · ${eng.installedCount} 模型`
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
                          onClick={() => void handleUnload(m.name, m.engineId)}
                          disabled={unloading === m.name}
                          className="u5-btn u5-btn-ghost px-1.5 py-0 text-[10px]"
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

      <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 p-2.5">
        <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("活跃调用归因（App → 模型）")}</span>
          <span className="u5-mono text-[var(--u5-ink-3)]">
            {tr("{0} 项", node.activeCallers.length)}
            {errCalls.length > 0 ? ` · ${tr("近期 {0} 次报错", errCalls.length)}` : ""}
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
    </div>
  );
}

export function LocalModelsMonitorPanel() {
  const [data, setData] = useState<ModelFleetResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [loadErr, setLoadErr] = useState("");

  const load = useCallback(async (manual = false) => {
    if (manual) setRefreshing(true);
    try {
      const res = await fetchManagedModels();
      if (res?.ok) {
        setData(res);
        setLoadErr("");
      }
    } catch (err) {
      setLoadErr(err instanceof Error ? err.message : tr("本地模型实况读取失败"));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void load(false);
    const id = window.setInterval(() => {
      void load(false);
    }, 15000);
    return () => window.clearInterval(id);
  }, [load]);

  const nodes = data?.nodes ?? [];
  const routing = data?.routing ?? [];
  const connectedClients = data?.connectedClients ?? [];
  const recentRoutes = data?.recentRoutes ?? [];
  const sum = data?.summary;

  const totalMemFreeGb = nodes
    .filter((n) => !n.stale)
    .reduce((acc, n) => acc + Math.max(0, n.memoryTotalGb - n.memoryUsedGb), 0);
  const totalActiveLeases = nodes
    .filter((n) => !n.stale)
    .reduce((acc, n) => acc + (n.gpuBudget?.leases?.length ?? 0), 0);
  const totalWaiters = nodes
    .filter((n) => !n.stale)
    .reduce((acc, n) => acc + (n.gpuBudget?.waiters?.length ?? 0), 0);

  return (
    <section className="u5-precision-card flex flex-col gap-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-2">
          <span className="u5-sec-title">{tr("本地模型与跨机算力调度")}</span>
        </div>
        <div className="flex items-center gap-2">
          {sum && (sum.anomalyCount > 0 || sum.recentErrors > 0) ? (
            <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
              {tr("{0} 项异常 · {1} 次报错", sum.anomalyCount, sum.recentErrors)}
            </span>
          ) : sum && sum.onlineNodes > 0 ? (
            <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
              {tr("全网算力健康")}
            </span>
          ) : null}
          <button
            type="button"
            onClick={() => void load(true)}
            disabled={refreshing}
            className="u5-btn u5-btn-ghost u5-btn-sm inline-flex items-center gap-1"
            aria-label={tr("刷新本地模型监控")}
          >
            <RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />
            <span>{tr("刷新")}</span>
          </button>
        </div>
      </div>

      {sum && (
        <div className="grid grid-cols-2 gap-2.5 lg:grid-cols-4">
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 px-3 py-2">
            <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("在线算力节点 / 引擎")}</div>
            <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
              {sum.onlineNodes}/{sum.totalNodes} · {sum.onlineEngines} {tr("引擎")}
            </div>
          </div>
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 px-3 py-2">
            <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("全网空闲统一内存")}</div>
            <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
              {totalMemFreeGb.toFixed(1)} GB
              <span className="ml-1.5 text-[11px] font-normal text-[var(--u5-ink-3)]">
                ({tr("驻留")} {sum.totalVramGb.toFixed(1)}G)
              </span>
            </div>
          </div>
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 px-3 py-2">
            <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("活跃 GPU 租约 / 排队")}</div>
            <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
              {totalActiveLeases} {tr("占槽")} · {totalWaiters} {tr("排队")}
            </div>
          </div>
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 px-3 py-2">
            <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("已接入 AI 客户端")}</div>
            <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
              {connectedClients.length} {tr("个")}
              <span className="ml-1.5 text-[11px] font-normal text-[var(--u5-ink-3)]">
                ({recentRoutes.length} {tr("条流水")})
              </span>
            </div>
          </div>
        </div>
      )}

      {routing.length > 0 && (
        <RoutingWorkflowBoard lanes={routing} policy={data?.policy} onRefresh={() => void load(true)} />
      )}

      <ConnectedClientsAndFeed
        clients={connectedClients}
        events={recentRoutes}
        onRefresh={() => void load(true)}
      />

      {loadErr && nodes.length === 0 ? (
        <div className="py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{loadErr}</div>
      ) : loading && nodes.length === 0 ? (
        <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
          {[0, 1].map((i) => (
            <div key={i} className="flex flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] p-4">
              <span className="u5-skel-line w-40" />
              <span className="u5-skel-line h-16 w-full rounded-[var(--u5-r-xs)]" />
            </div>
          ))}
        </div>
      ) : nodes.length === 0 ? (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-3 py-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          {tr("暂无本地模型节点上报数据，等待 M5 / M4a 采集探针首次推送（15 秒周期）")}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 xl:grid-cols-2">
          {nodes.map((n) => (
            <ModelNodeCard key={n.nodeId} node={n} onRefresh={() => void load(true)} />
          ))}
        </div>
      )}
    </section>
  );
}
