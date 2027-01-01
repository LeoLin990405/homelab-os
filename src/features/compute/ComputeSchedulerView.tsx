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
import { ModernTooltip, notify } from "../../components/ui/RadixPrimitives";
import {
  ActionEmptyState,
  InstrumentPanel,
  InstrumentSkeleton,
  SegmentedCapacityBar,
  type CapacitySegment,
} from "../../components/v5/UniFiPrimitives";
import { ComputeOverviewStrip } from "./ComputeOverviewStrip";
import { ComputeJobsPanel } from "./ComputeJobsPanel";
import { ComputeTaskQueuePanel } from "./ComputeTaskQueuePanel";
import { LocalModelsMonitorPanel } from "./LocalModelsMonitorPanel";
import { WorkQueueMonitorPanel } from "./WorkQueueMonitorPanel";

function formatCanAcceptLabel(canAccept?: string[]): string {
  if (!canAccept || canAccept.length === 0) return "";
  if (canAccept.includes("heavy")) return tr("可接轻/重任务");
  if (canAccept.includes("medium")) return tr("可接轻/中任务");
  if (canAccept.includes("light")) return tr("仅可接轻任务");
  if (canAccept.includes("full")) return tr("槽位已满");
  if (canAccept.includes("hot_backoff")) return tr("高温避让中");
  return "";
}

function explainCanAccept(canAccept?: string[]): string {
  if (!canAccept || canAccept.length === 0) return "";
  if (canAccept.includes("heavy")) {
    return tr("内存与并发槽位充裕，可直接承接全量测试、编译构建等重型作业");
  }
  if (canAccept.includes("medium")) {
    return tr("当前余量适合承接轻量与中型任务，重型编译会优先分流到更空闲节点");
  }
  if (canAccept.includes("light")) {
    return tr("可用余量有限，仅允许轻量脚本或快速检查接入，避免抢占核心资源");
  }
  if (canAccept.includes("full")) {
    return tr("所有并发槽位均已被活跃租约占满，新任务将排队等待释放");
  }
  if (canAccept.includes("hot_backoff")) {
    return tr("节点温度偏高，调度器自动暂停派发新重型任务直至散热回落");
  }
  return tr("调度器根据可用内存、槽位与温度自动判定的任务准入等级");
}

function explainNodeStatus(node: ComputeNodeCapacity): string {
  if (node.reasons && node.reasons.length > 0) {
    return node.reasons.join("; ");
  }
  switch (node.status) {
    case "idle":
      return tr("节点空闲且散热平稳，可随时承接分流任务");
    case "busy":
      return tr("节点正有高负载进程或任务租约运行中");
    case "hot":
      return tr("节点当前温度较高，触发高温保护避让策略");
    case "standby":
      return tr("按需休眠节点，需要扩容时可由 AI 自动唤醒");
    case "unmonitored":
      return tr("尚未接入实时算力采集探针");
    default:
      return tr("节点离线，暂不参与算力调度");
  }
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
  const remainingGb = hasMem ? Math.max(0, node.remainingMemGb ?? node.memAvailGb!) : 0;
  const reservedGb = hasMem ? Math.max(0, node.reservedMemGb ?? 0) : 0;
  const usedGb = hasMem ? Math.max(0, node.memTotalGb! - remainingGb - reservedGb) : 0;
  const availPct = hasMem
    ? Math.max(0, Math.min(100, Math.round((node.memAvailGb! / node.memTotalGb!) * 100)))
    : null;

  const memSegments: CapacitySegment[] = hasMem
    ? [
        {
          id: "used",
          label: tr("内存占用"),
          value: usedGb,
          tone: availPct !== null && availPct < 20 ? "warn" : "blue",
          displayValue: `${usedGb.toFixed(1)}G`,
        },
        ...(reservedGb > 0
          ? [
              {
                id: "reserved",
                label: tr("剩余可分配内存（已预留 {0}G）", reservedGb.toFixed(0)),
                value: reservedGb,
                tone: "warn" as const,
                displayValue: `${reservedGb.toFixed(0)}G`,
              },
            ]
          : []),
        {
          id: "free",
          label: tr("空闲"),
          value: remainingGb,
          tone: "ok",
          displayValue: `${remainingGb.toFixed(1)}G`,
        },
      ]
    : [];

  return (
    <button
      type="button"
      onClick={() => onSelectMachine?.(node.id)}
      className="u5-tactile flex w-full flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 p-4 text-left transition-colors hover:border-[var(--u5-border-strong)] hover:bg-[var(--u5-hover)]"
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
            <ModernTooltip content={tr("综合余量分与可用槽位靠前，调度器将优先向该节点分流新作业")}>
              <span className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">
                {tr("首选")}
              </span>
            </ModernTooltip>
          )}
          <ModernTooltip content={explainNodeStatus(node)}>
            <span className={`u5-badge ${st.badgeCls}`}>{st.label}</span>
          </ModernTooltip>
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
          <div className="u5-mono flex flex-wrap items-center gap-x-3 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            <span>
              {tr("负载")} {typeof node.load1 === "number" ? node.load1.toFixed(2) : "—"} / {tr("{0} 核", node.cores)}
            </span>
            {typeof node.tempC === "number" && node.tempC > 0 && (
              <ModernTooltip
                content={
                  node.status === "hot"
                    ? tr("当前温度 {0}°C 已触发高温避让，暂缓派发重型计算", Math.round(node.tempC))
                    : tr("当前节点核心温度 {0}°C，散热正常", Math.round(node.tempC))
                }
              >
                <span className={node.status === "hot" ? "cursor-help text-[var(--u5-bad)]" : "cursor-help"}>
                  {Math.round(node.tempC)}°C
                </span>
              </ModernTooltip>
            )}
            <ModernTooltip content={tr("综合 CPU 负载、可用内存与温控余量计算的实时空闲评分（满分 100）")}>
              <span className="cursor-help text-[var(--u5-ink-3)]">{tr("余量分 {0}", Math.round(node.idleScore))}</span>
            </ModernTooltip>
            {typeof node.maxSlots === "number" && node.maxSlots > 0 && (
              <ModernTooltip
                content={tr(
                  "空闲 {0} 槽 / 已占 {1} 槽 / 总容量 {2} 槽。每个槽位由事务租约保护防止超卖",
                  node.freeSlots ?? 0,
                  node.usedSlots ?? 0,
                  node.maxSlots,
                )}
              >
                <span
                  className={`cursor-help ${
                    (node.freeSlots ?? 0) > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"
                  }`}
                >
                  {tr("槽位 {0}/{1}", node.freeSlots ?? 0, node.maxSlots)}
                </span>
              </ModernTooltip>
            )}
            {formatCanAcceptLabel(node.canAccept) && (
              <ModernTooltip content={explainCanAccept(node.canAccept)}>
                <span className="cursor-help text-[var(--u5-ink-3)]">{formatCanAcceptLabel(node.canAccept)}</span>
              </ModernTooltip>
            )}
          </div>

          {availPct !== null && (
            <div className="flex flex-col gap-1">
              <div className="u5-mono flex justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                <span>{tr("可用内存")}</span>
                <span>
                  {remainingGb.toFixed(1)} / {node.memTotalGb!.toFixed(1)} GB ({availPct}%)
                </span>
              </div>
              <SegmentedCapacityBar total={node.memTotalGb!} segments={memSegments} unit="GB" heightClass="h-2" />
            </div>
          )}

          {typeof node.maxSlots === "number" && node.maxSlots > 0 && (
            <div className="flex flex-col gap-1">
              <div className="u5-mono flex justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                <span>{tr("并发槽位余量")}</span>
                <span className={(node.freeSlots ?? 0) > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}>
                  {tr("空闲 {0} / 共 {1} 槽", node.freeSlots ?? 0, node.maxSlots)}
                </span>
              </div>
              <SegmentedCapacityBar
                total={node.maxSlots}
                unit=""
                heightClass="h-1.5"
                segments={[
                  {
                    id: "used",
                    label: tr("运行中"),
                    value: node.usedSlots ?? 0,
                    tone: (node.usedSlots ?? 0) >= node.maxSlots ? "warn" : "blue",
                    displayValue: tr("{0} 槽", node.usedSlots ?? 0),
                  },
                  {
                    id: "free",
                    label: tr("空闲"),
                    value: node.freeSlots ?? 0,
                    tone: "ok",
                    displayValue: tr("{0} 槽", node.freeSlots ?? 0),
                  },
                ]}
              />
            </div>
          )}

          {(node.tools?.length ?? 0) > 0 && (
            <div className="flex flex-wrap gap-1">
              {node.tools!.slice(0, 6).map((tool) => (
                <span key={`${node.id}-t-${tool}`} className="u5-mono u5-badge bg-[var(--u5-surface)] text-[var(--u5-ink-3)]">
                  {tool}
                </span>
              ))}
            </div>
          )}

          {(node.activeTasks?.length ?? 0) > 0 && (
            <div className="flex flex-wrap gap-1 pt-0.5">
              {node.activeTasks!.slice(0, 3).map((t) => (
                <ModernTooltip
                  key={`${node.id}-task-${t.id}`}
                  content={tr("活跃调度租约：{0}（提交/认领方：{1}）", t.title, t.claimedBy || t.submittedBy)}
                >
                  <span className="u5-badge cursor-help bg-[var(--u5-selected)] text-[var(--u5-blue)]">
                    {t.claimedBy || t.submittedBy} · {t.title}
                  </span>
                </ModernTooltip>
              ))}
            </div>
          )}

          {(node.activeProcs?.length ?? 0) > 0 && (
            <div className="flex flex-wrap gap-1 pt-0.5">
              {node.activeProcs!.slice(0, 4).map((p) => {
                const procTerm = resolveServiceOrProcess(p.name);
                return (
                  <ModernTooltip
                    key={`${node.id}-${p.pid}`}
                    content={tr("进程 {0}（PID {1}），处理器占用 {2}%", procTerm.technical || p.name, p.pid, Math.round(p.cpuPct))}
                  >
                    <span className="u5-mono u5-badge cursor-help bg-[var(--u5-surface)] text-[var(--u5-ink-2)]">
                      {procTerm.label} {Math.round(p.cpuPct)}%
                    </span>
                  </ModernTooltip>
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

  const loadAll = useCallback((manual = false) => {
    setLoading(true);
    setErr("");
    Promise.allSettled([fetchComputeCapacity(), fetchManagedJobs()])
      .then(([capRes, jobsRes]) => {
        if (capRes.status === "fulfilled") {
          setCapacity(capRes.value);
          if (manual) {
            notify.success(tr("算力态势与作业队列已刷新"));
          }
        } else {
          const msg = capRes.reason instanceof Error ? capRes.reason.message : tr("加载算力态势失败");
          setErr(msg);
          if (manual) {
            notify.error(tr("刷新算力态势失败：{0}", msg));
          }
        }
        if (jobsRes.status === "fulfilled") {
          setJobs(jobsRes.value.jobs ?? []);
        } else if (capRes.status === "fulfilled" && capRes.value.managedJobs) {
          setJobs(capRes.value.managedJobs);
        }
      })
      .finally(() => setLoading(false));
  }, []);

  const handleTasksChanged = useCallback(() => {
    notify.success(tr("调度任务状态已更新"));
    loadAll(false);
  }, [loadAll]);

  const handleJobsChanged = useCallback(() => {
    notify.success(tr("托管作业列表已更新"));
    loadAll(false);
  }, [loadAll]);

  useEffect(() => {
    loadAll(false);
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

  const nodes = useMemo(() => capacity?.nodes ?? [], [capacity?.nodes]);
  const recommended = useMemo(() => capacity?.recommended ?? [], [capacity?.recommended]);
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
            onClick={() => loadAll(true)}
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

        <LocalModelsMonitorPanel />

        <WorkQueueMonitorPanel />

        {capacity?.scheduler && (
          <ComputeTaskQueuePanel
            scheduler={capacity.scheduler}
            hostNameMap={hostNameMap}
            onTasksChanged={handleTasksChanged}
          />
        )}

        {err && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {err}
          </div>
        )}

        <InstrumentPanel
          title={tr("算力节点看板")}
          tone={(sum?.idle ?? 0) > 0 ? "ok" : "warn"}
          badge={`${filteredNodes.length}/${nodes.length}`}
          badgeTone={(sum?.idle ?? 0) > 0 ? "ok" : "default"}
          actions={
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
                    className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium transition-colors ${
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
                    className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium transition-colors ${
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
          }
        >
          {loading && nodes.length === 0 ? (
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
              {[0, 1, 2].map((idx) => (
                <InstrumentSkeleton key={idx} lines={4} minHeightClass="min-h-[140px]" />
              ))}
            </div>
          ) : filteredNodes.length === 0 ? (
            <ActionEmptyState
              title={tr("暂无高余量空闲节点")}
              actionLabel={statusFilter !== "all" || osFilter !== "all" ? tr("清空筛选") : tr("刷新")}
              onAction={() => {
                if (statusFilter !== "all" || osFilter !== "all") {
                  setStatusFilter("all");
                  setOsFilter("all");
                } else {
                  loadAll(true);
                }
              }}
            />
          ) : (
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
          )}
        </InstrumentPanel>

        <ComputeJobsPanel
          activeJobs={capacity?.activeJobs ?? []}
          jobs={jobs}
          hostNameMap={hostNameMap}
          recommendedHostId={recommended[0]?.id || nodes.find((n) => n.online)?.id || "flash"}
          onJobsChanged={handleJobsChanged}
        />
      </div>
    </div>
  );
}
