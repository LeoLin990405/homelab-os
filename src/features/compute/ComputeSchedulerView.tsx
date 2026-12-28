import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchComputeCapacity,
  fetchManagedJobs,
  type ComputeCapacityResponse,
  type ComputeNodeCapacity,
  type ManagedJob,
} from "../../engine/api/controlPlaneApi";
import {
  resolveComputeNodeStatus,
  resolveComputeRoleSummary,
  resolveServiceOrProcess,
} from "../../semantic/index.ts";
import { ComputeOverviewStrip } from "./ComputeOverviewStrip";
import { ComputeJobsPanel } from "./ComputeJobsPanel";
import { ComputeTaskQueuePanel } from "./ComputeTaskQueuePanel";

function formatCanAcceptLabel(canAccept?: string[]): string {
  if (!canAccept || canAccept.length === 0) return "";
  if (canAccept.includes("heavy")) return tr("可接轻/重任务");
  if (canAccept.includes("medium")) return tr("可接轻/中任务");
  if (canAccept.includes("light")) return tr("仅可接轻任务");
  if (canAccept.includes("full")) return tr("槽位已满");
  if (canAccept.includes("hot_backoff")) return tr("高温避让中");
  return "";
}

function ComputeNodeCard({
  node,
  isRecommended,
  onSelectMachine,
}: {
  node: ComputeNodeCapacity;
  isRecommended: boolean;
  onSelectMachine?: (id: string) => void;
}) {
  const st = resolveComputeNodeStatus(node.status, node.memTotalGb);
  const roleSummary = resolveComputeRoleSummary(node.role, node.os);
  const hasMem = typeof node.memTotalGb === "number" && node.memTotalGb > 0 && typeof node.memAvailGb === "number";
  const availPct = hasMem
    ? Math.max(0, Math.min(100, Math.round((node.memAvailGb! / node.memTotalGb!) * 100)))
    : null;

  return (
    <button
      type="button"
      onClick={() => onSelectMachine?.(node.id)}
      className="u5-tactile flex w-full flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4 text-left hover:border-[var(--u5-ink-3)]"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className={`h-2 w-2 shrink-0 rounded-full ${st.dotCls}`} />
          <div className="min-w-0">
            <div className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {node.name}
            </div>
            {roleSummary && (
              <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {roleSummary}
              </div>
            )}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          {isRecommended && (
            <span className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">
              {tr("首选")}
            </span>
          )}
          <span className={`u5-badge ${st.badgeCls}`}>{st.label}</span>
        </div>
      </div>

      {node.status === "standby" ? (
        <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("已进入按需休眠节能态，可由 AI 随时唤醒")}
        </div>
      ) : node.status === "unmonitored" ? (
        <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("暂未接入实时算力采集，点击查看设备状态")}
        </div>
      ) : !node.online ? (
        <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("当前离线，无法承接计算任务")}
        </div>
      ) : (
        <>
          <div className="flex flex-wrap items-center gap-x-3 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            <span>
              {tr("负载")} {typeof node.load1 === "number" ? node.load1.toFixed(2) : "—"} / {tr("{0} 核", node.cores)}
            </span>
            {typeof node.tempC === "number" && node.tempC > 0 && (
              <span className={node.status === "hot" ? "text-[var(--u5-bad)]" : undefined}>
                {Math.round(node.tempC)}°C
              </span>
            )}
            <span className="text-[var(--u5-ink-3)]">{tr("余量分 {0}", Math.round(node.idleScore))}</span>
            {typeof node.maxSlots === "number" && node.maxSlots > 0 && (
              <span
                className={
                  (node.freeSlots ?? 0) > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"
                }
              >
                {tr("槽位 {0}/{1}", node.freeSlots ?? 0, node.maxSlots)}
              </span>
            )}
            {formatCanAcceptLabel(node.canAccept) && (
              <span className="text-[var(--u5-ink-3)]">{formatCanAcceptLabel(node.canAccept)}</span>
            )}
          </div>

          {availPct !== null && (
            <div className="flex flex-col gap-1">
              <div className="flex justify-between u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                <span>
                  {node.reservedMemGb && node.reservedMemGb > 0
                    ? tr("剩余可分配内存（已预留 {0}G）", node.reservedMemGb.toFixed(0))
                    : tr("可用内存")}
                </span>
                <span>
                  {(node.remainingMemGb ?? node.memAvailGb!).toFixed(1)} / {node.memTotalGb!.toFixed(1)} GB ({availPct}%)
                </span>
              </div>
              <div className="u5-meter-track">
                <div
                  className={`u5-meter-fill ${availPct < 20 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]"}`}
                  style={{ transform: `scaleX(${Math.max(0.03, availPct / 100)})` }}
                />
              </div>
            </div>
          )}

          {typeof node.maxSlots === "number" && node.maxSlots > 0 && (
            <div className="flex flex-col gap-1">
              <div className="flex justify-between u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                <span>{tr("并发槽位余量")}</span>
                <span className={(node.freeSlots ?? 0) > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}>
                  {tr("空闲 {0} / 共 {1} 槽", node.freeSlots ?? 0, node.maxSlots)}
                </span>
              </div>
              <div className="u5-meter-track">
                <div
                  className={`u5-meter-fill ${(node.usedSlots ?? 0) >= node.maxSlots ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]"}`}
                  style={{
                    transform: `scaleX(${Math.max(0.03, Math.min(1, (node.usedSlots ?? 0) / node.maxSlots))})`,
                  }}
                />
              </div>
            </div>
          )}

          {(node.tools?.length ?? 0) > 0 && (
            <div className="flex flex-wrap gap-1">
              {node.tools!.slice(0, 6).map((tool) => (
                <span key={`${node.id}-t-${tool}`} className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                  {tool}
                </span>
              ))}
            </div>
          )}

          {(node.activeTasks?.length ?? 0) > 0 && (
            <div className="flex flex-wrap gap-1 pt-0.5">
              {node.activeTasks!.slice(0, 3).map((t) => (
                <span
                  key={`${node.id}-task-${t.id}`}
                  className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                >
                  {t.claimedBy || t.submittedBy} · {t.title}
                </span>
              ))}
            </div>
          )}

          {(node.activeProcs?.length ?? 0) > 0 && (
            <div className="flex flex-wrap gap-1 pt-0.5">
              {node.activeProcs!.slice(0, 4).map((p) => {
                const procTerm = resolveServiceOrProcess(p.name);
                return (
                  <span
                    key={`${node.id}-${p.pid}`}
                    title={procTerm.technical || p.name}
                    className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
                  >
                    {procTerm.label} {Math.round(p.cpuPct)}%
                  </span>
                );
              })}
            </div>
          )}
        </>
      )}
    </button>
  );
}

export function ComputeSchedulerView({
  onSelectMachine,
}: {
  onSelectMachine?: (id: string) => void;
  onOpenTerminal?: (hostId: string) => void;
}) {
  const [capacity, setCapacity] = useState<ComputeCapacityResponse | null>(null);
  const [jobs, setJobs] = useState<ManagedJob[]>([]);
  const [loading, setLoading] = useState(true);
  const [err, setErr] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const [osFilter, setOsFilter] = useState("all");

  const loadAll = useCallback(() => {
    setLoading(true);
    setErr("");
    Promise.allSettled([fetchComputeCapacity(), fetchManagedJobs()])
      .then(([capRes, jobsRes]) => {
        if (capRes.status === "fulfilled") {
          setCapacity(capRes.value);
        } else {
          setErr(capRes.reason instanceof Error ? capRes.reason.message : tr("加载算力态势失败"));
        }
        if (jobsRes.status === "fulfilled") {
          setJobs(jobsRes.value.jobs ?? []);
        } else if (capRes.status === "fulfilled" && capRes.value.managedJobs) {
          setJobs(capRes.value.managedJobs);
        }
      })
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    loadAll();
  }, [loadAll]);

  const hasRunningJob = jobs.some((j) => j.status === "running");
  const hasActiveScheduled =
    (capacity?.scheduler?.activeCount ?? 0) > 0 ||
    (capacity?.scheduler?.readyCount ?? 0) > 0 ||
    (capacity?.scheduler?.queuedCount ?? 0) > 0;
  useEffect(() => {
    if (!hasRunningJob && !hasActiveScheduled) return;
    const timer = window.setInterval(() => {
      if (hasRunningJob) {
        fetchManagedJobs()
          .then((res) => setJobs(res.jobs ?? []))
          .catch((e) => console.warn("Failed to poll managed jobs", e));
      }
      if (hasActiveScheduled) {
        fetchComputeCapacity()
          .then((res) => setCapacity(res))
          .catch((e) => console.warn("Failed to poll compute scheduler", e));
      }
    }, 4000);
    return () => window.clearInterval(timer);
  }, [hasRunningJob, hasActiveScheduled]);

  const nodes = capacity?.nodes ?? [];
  const recommended = capacity?.recommended ?? [];
  const recommendedIds = useMemo(() => new Set(recommended.slice(0, 3).map((n) => n.id)), [recommended]);

  const hostNameMap = useMemo(() => {
    const map: Record<string, string> = {};
    for (const n of nodes) {
      map[n.id.toLowerCase()] = n.name;
    }
    return map;
  }, [nodes]);

  const filteredNodes = useMemo(
    () =>
      nodes.filter((n) => {
        if (statusFilter !== "all" && n.status !== statusFilter) return false;
        if (osFilter !== "all" && (n.os ?? "").toLowerCase() !== osFilter) return false;
        return true;
      }),
    [nodes, statusFilter, osFilter],
  );

  const sum = capacity?.summary;

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-4">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("算力态势与作业看板")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("集中观测全网算力余量、重型任务与远程作业执行记录，作业派发交由 AI 通过 CLI 与 MCP 完成")}
            </p>
          </div>
          <button
            type="button"
            disabled={loading}
            onClick={loadAll}
            className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
          >
            {loading ? tr("加载中…") : tr("刷新")}
          </button>
        </header>

        <ComputeOverviewStrip
          nodes={nodes}
          recommended={recommended}
          activeJobs={capacity?.activeJobs ?? []}
          onlineCount={sum?.online ?? 0}
          idleCount={sum?.idle ?? 0}
          scheduler={capacity?.scheduler}
        />

        <ComputeTaskQueuePanel
          scheduler={capacity?.scheduler}
          hostNameMap={hostNameMap}
          onTasksChanged={loadAll}
        />

        {err && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {err}
          </div>
        )}

        <section className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("算力节点看板")} ({filteredNodes.length}/{nodes.length})
            </span>
            <div className="flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)]">
              <div className="flex flex-wrap items-center gap-1">
                {[
                  { id: "all", label: tr("全部") },
                  { id: "idle", label: tr("空闲") },
                  { id: "busy", label: tr("运行中") },
                  { id: "hot", label: tr("高温避让") },
                  { id: "standby", label: tr("按需休眠") },
                  { id: "unmonitored", label: tr("待接入") },
                ].map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => setStatusFilter(item.id)}
                    className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 ${
                      statusFilter === item.id
                        ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                        : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                    }`}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
              <div className="flex items-center gap-1 border-l border-[var(--u5-hairline)] pl-2">
                {[
                  { id: "all", label: tr("全部系统") },
                  { id: "linux", label: "Linux" },
                  { id: "macos", label: "macOS" },
                  { id: "windows", label: "Windows" },
                ].map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    onClick={() => setOsFilter(item.id)}
                    className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 ${
                      osFilter === item.id
                        ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                        : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                    }`}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
            </div>
          </div>

          <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
            {filteredNodes.map((n) => (
              <ComputeNodeCard
                key={n.id}
                node={n}
                isRecommended={recommendedIds.has(n.id)}
                onSelectMachine={onSelectMachine}
              />
            ))}
          </div>
        </section>

        <ComputeJobsPanel
          activeJobs={capacity?.activeJobs ?? []}
          jobs={jobs}
          hostNameMap={hostNameMap}
          recommendedHostId={recommended[0]?.id || nodes.find((n) => n.online)?.id || "flash"}
          onJobsChanged={loadAll}
        />
      </div>
    </div>
  );
}
