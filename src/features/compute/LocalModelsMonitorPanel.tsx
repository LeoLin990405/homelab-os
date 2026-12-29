import { useCallback, useEffect, useState } from "react";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import {
  fetchManagedModels,
  type ModelFleetResponse,
  type ModelNodeSnapshot,
} from "../../engine/api/controlPlaneApi";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";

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

function humanAgoSec(tsMs: number): string {
  if (!tsMs) return "—";
  const sec = Math.max(0, Math.round((Date.now() - tsMs) / 1000));
  if (sec < 60) return tr("{0} 秒前", sec);
  const min = Math.floor(sec / 60);
  if (min < 60) return tr("{0} 分钟前", min);
  return tr("{0} 小时前", Math.floor(min / 60));
}

function ModelNodeCard({ node }: { node: ModelNodeSnapshot }) {
  const memPct =
    node.memoryTotalGb > 0
      ? Math.max(0, Math.min(100, Math.round((node.memoryUsedGb / node.memoryTotalGb) * 100)))
      : 0;
  const pressure = humanPressureBadge(node.memoryPressure);
  const thermal = humanThermalBadge(node.thermalState);
  const totalVram = node.loadedModels.reduce((acc, m) => acc + (m.vramGb || 0), 0);
  const errCalls = node.recentCalls.filter((e) => e.statusCode >= 500 || Boolean(e.error));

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
        <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
          <div
            className={`h-full rounded-full ${
              memPct >= 88
                ? "bg-[var(--u5-bad)]"
                : memPct >= 75
                  ? "bg-[var(--u5-warn)]"
                  : "bg-[var(--u5-blue)]"
            }`}
            style={{ width: `${memPct}%` }}
          />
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
                const tip = eng.installedModels && eng.installedModels.length > 0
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
                        {eng.port ? (
                          <span className="u5-mono text-[var(--u5-ink-3)]">:{eng.port}</span>
                        ) : null}
                      </span>
                      <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                        {eng.status !== "online"
                          ? tr("异常")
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
              {node.loadedModels.map((m, idx) => (
                <div key={`${m.engineId}-${m.name}-${idx}`} className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                  <span className="u5-mono truncate font-medium text-[var(--u5-ink)]">{m.name}</span>
                  <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                    {m.vramGb > 0 ? `${m.vramGb.toFixed(2)} GB` : "—"}
                    {m.processor ? ` · ${m.processor}` : ""}
                  </span>
                </div>
              ))}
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
                    {c.rssMb ? `${Math.round(c.rssMb)}MB` : c.remoteHost || c.engineId}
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
  const sum = data?.summary;

  return (
    <section className="u5-precision-card flex flex-col gap-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-2">
          <span className="u5-sec-title">{tr("本地模型与推理实时监控")}</span>
          {sum && (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr(
                "{0}/{1} 节点在线 · {2} 引擎 · {3} 驻留模型 ({4} GB)",
                sum.onlineNodes,
                sum.totalNodes,
                sum.onlineEngines,
                sum.loadedModels,
                sum.totalVramGb.toFixed(1),
              )}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2">
          {sum && (sum.anomalyCount > 0 || sum.recentErrors > 0) ? (
            <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
              {tr("{0} 项异常 · {1} 次报错", sum.anomalyCount, sum.recentErrors)}
            </span>
          ) : sum && sum.onlineNodes > 0 ? (
            <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
              {tr("推理健康")}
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
            <ModelNodeCard key={n.nodeId} node={n} />
          ))}
        </div>
      )}
    </section>
  );
}
