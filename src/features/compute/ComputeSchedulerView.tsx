import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  cancelManagedJob,
  fetchComputeCapacity,
  fetchManagedJobs,
  runManagedJob,
  type ComputeActiveProc,
  type ComputeCapacityResponse,
  type ComputeNodeCapacity,
  type ManagedJob,
} from "../../engine/api/controlPlaneApi";
import { UniFiSelect } from "../../components/v5/UniFiPrimitives";

function statusMeta(status: string): { label: string; badgeCls: string; dotCls: string } {
  switch (status) {
    case "idle":
      return { label: tr("空闲可派活"), badgeCls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]", dotCls: "bg-[var(--u5-ok)]" };
    case "busy":
      return { label: tr("运行中"), badgeCls: "bg-[var(--u5-selected)] text-[var(--u5-blue)]", dotCls: "bg-[var(--u5-blue)]" };
    case "hot":
      return { label: tr("高温避让"), badgeCls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]", dotCls: "bg-[var(--u5-bad)]" };
    case "standby":
      return { label: tr("按需休眠"), badgeCls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]", dotCls: "bg-[var(--u5-offline)]" };
    default:
      return { label: tr("离线"), badgeCls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]", dotCls: "bg-[var(--u5-bad)]" };
  }
}

function categoryLabel(cat?: string): string {
  switch (cat) {
    case "compile":
      return tr("编译");
    case "agent":
      return "Agent";
    case "inference":
      return tr("推理");
    default:
      return tr("高负载");
  }
}

function fmtDuration(ms?: number, startedAt?: number): string {
  const val = typeof ms === "number" && ms > 0 ? ms : startedAt ? Math.max(0, Date.now() - startedAt) : 0;
  if (val < 1000) return `${Math.round(val)}ms`;
  return `${(val / 1000).toFixed(1)}s`;
}

function RecommendedDispatchBanner({
  recommended,
  onPrefillHost,
  onOpenTerminal,
}: {
  recommended: ComputeNodeCapacity[];
  onPrefillHost: (hostId: string) => void;
  onOpenTerminal?: (hostId: string) => void;
}) {
  if (recommended.length === 0) return null;
  return (
    <section className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] border-l-2 border-l-[var(--u5-ok)] bg-[var(--u5-surface)] p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("当前最空闲可派活")}
        </span>
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("综合负载比、可用内存与温控余量实时推荐")}
        </span>
      </div>
      <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
        {recommended.slice(0, 3).map((n) => (
          <div
            key={n.id}
            className="flex flex-col justify-between gap-2.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3"
          >
            <div className="flex items-start justify-between gap-2">
              <div className="min-w-0">
                <div className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {n.name}
                </div>
                <div className="truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {n.id}
                  {n.os ? ` · ${n.os}` : ""}
                </div>
              </div>
              <span className="u5-mono u5-badge shrink-0 bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
                {tr("空闲分 {0}", Math.round(n.idleScore))}
              </span>
            </div>
            <div className="flex flex-wrap gap-x-3 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              {typeof n.memAvailGb === "number" && n.memAvailGb > 0 && (
                <span>{tr("可用")} {n.memAvailGb.toFixed(1)}G</span>
              )}
              {typeof n.loadRatio === "number" && (
                <span>{tr("负载比")} {(n.loadRatio * 100).toFixed(0)}%</span>
              )}
              {typeof n.tempC === "number" && n.tempC > 0 && <span>{Math.round(n.tempC)}°C</span>}
            </div>
            <div className="flex items-center gap-1.5 pt-1">
              <button
                type="button"
                onClick={() => onPrefillHost(n.id)}
                className="u5-btn u5-btn-primary h-[26px] px-2.5 text-[length:var(--u5-fs-xs)]"
              >
                {tr("派发作业")}
              </button>
              {onOpenTerminal && (
                <button
                  type="button"
                  onClick={() => onOpenTerminal(n.id)}
                  className="u5-btn u5-btn-secondary h-[26px] px-2.5 text-[length:var(--u5-fs-xs)]"
                >
                  {tr("免密终端")}
                </button>
              )}
            </div>
          </div>
        ))}
      </div>
    </section>
  );
}

function ComputeFleetMatrix({
  nodes,
  statusFilter,
  osFilter,
  onStatusFilter,
  onOsFilter,
  onSelectMachine,
  onPrefillHost,
}: {
  nodes: ComputeNodeCapacity[];
  statusFilter: string;
  osFilter: string;
  onStatusFilter: (v: string) => void;
  onOsFilter: (v: string) => void;
  onSelectMachine?: (id: string) => void;
  onPrefillHost: (hostId: string) => void;
}) {
  const filtered = useMemo(
    () =>
      nodes.filter((n) => {
        if (statusFilter !== "all" && n.status !== statusFilter) return false;
        if (osFilter !== "all" && (n.os ?? "").toLowerCase() !== osFilter) return false;
        return true;
      }),
    [nodes, statusFilter, osFilter],
  );

  return (
    <section className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("算力节点矩阵")} ({filtered.length}/{nodes.length})
        </span>
        <div className="flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)]">
          <div className="flex items-center gap-1">
            {[
              { id: "all", label: tr("全部") },
              { id: "idle", label: tr("空闲") },
              { id: "busy", label: tr("运行中") },
              { id: "hot", label: tr("高温避让") },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => onStatusFilter(item.id)}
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
                onClick={() => onOsFilter(item.id)}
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
        {filtered.map((n) => {
          const st = statusMeta(n.status);
          const availPct =
            n.memTotalGb && n.memTotalGb > 0 && typeof n.memAvailGb === "number"
              ? Math.max(0, Math.min(100, Math.round((n.memAvailGb / n.memTotalGb) * 100)))
              : null;
          return (
            <div
              key={n.id}
              className="flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5"
            >
              <div className="flex items-start justify-between gap-2">
                <button
                  type="button"
                  onClick={() => onSelectMachine?.(n.id)}
                  className="flex min-w-0 items-center gap-2 text-left hover:underline"
                >
                  <span className={`h-2 w-2 shrink-0 rounded-full ${st.dotCls}`} />
                  <div className="min-w-0">
                    <div className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                      {n.name}
                    </div>
                    <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {[n.role, n.os].filter(Boolean).join(" · ")}
                    </div>
                  </div>
                </button>
                <span className={`u5-badge shrink-0 ${st.badgeCls}`}>{st.label}</span>
              </div>

              <div className="flex flex-wrap items-center gap-x-3 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                <span>
                  {tr("负载")} {typeof n.load1 === "number" ? n.load1.toFixed(2) : "-"} / {n.cores}C
                </span>
                {typeof n.tempC === "number" && n.tempC > 0 && (
                  <span className={n.status === "hot" ? "text-[var(--u5-bad)]" : undefined}>
                    {Math.round(n.tempC)}°C
                  </span>
                )}
                <span className="text-[var(--u5-ink-3)]">{tr("空闲分 {0}", Math.round(n.idleScore))}</span>
              </div>

              {availPct !== null && (
                <div className="flex flex-col gap-1">
                  <div className="flex justify-between u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    <span>{tr("可用内存")}</span>
                    <span>
                      {n.memAvailGb!.toFixed(1)} / {n.memTotalGb!.toFixed(1)} GB ({availPct}%)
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

              {(n.activeProcs?.length ?? 0) > 0 && (
                <div className="flex flex-wrap gap-1">
                  {n.activeProcs!.slice(0, 4).map((p) => (
                    <span
                      key={`${n.id}-${p.pid}`}
                      className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
                    >
                      {p.name} {Math.round(p.cpuPct)}%
                    </span>
                  ))}
                </div>
              )}

              {n.online && (
                <div className="flex items-center justify-end gap-2 border-t border-[var(--u5-hairline)] pt-2">
                  <button
                    type="button"
                    onClick={() => onPrefillHost(n.id)}
                    className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
                  >
                    {tr("派发作业")}
                  </button>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}

function ManagedJobsSection({
  nodes,
  activeJobs,
  jobs,
  targetHost,
  onTargetHostChange,
  onJobsChanged,
  launcherRef,
}: {
  nodes: ComputeNodeCapacity[];
  activeJobs: ComputeActiveProc[];
  jobs: ManagedJob[];
  targetHost: string;
  onTargetHostChange: (host: string) => void;
  onJobsChanged: () => void;
  launcherRef: React.RefObject<HTMLDivElement | null>;
}) {
  const [cmd, setCmd] = useState("");
  const [label, setLabel] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [jobErr, setJobErr] = useState("");

  const hostOptions = useMemo(
    () => nodes.filter((n) => n.online).map((n) => ({ value: n.id, label: `${n.name} (${n.id})` })),
    [nodes],
  );

  const launchJob = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!targetHost || !cmd.trim() || submitting) return;
    setSubmitting(true);
    setJobErr("");
    try {
      const res = await runManagedJob({
        host: targetHost,
        cmd: cmd.trim(),
        label: label.trim() || undefined,
      });
      setCmd("");
      setLabel("");
      if (res.job?.id) setExpandedId(res.job.id);
      onJobsChanged();
    } catch (err) {
      setJobErr(err instanceof Error ? err.message : tr("作业派发失败"));
    } finally {
      setSubmitting(false);
    }
  };

  const handleCancel = async (id: string) => {
    setJobErr("");
    try {
      await cancelManagedJob(id);
      onJobsChanged();
    } catch (err) {
      setJobErr(err instanceof Error ? err.message : tr("中止作业失败"));
    }
  };

  return (
    <section className="grid grid-cols-1 gap-8 border-t border-[var(--u5-hairline)] pt-5 lg:grid-cols-12">
      {/* Auto-detected Heavy Compile / Agent Processes */}
      <div className="flex flex-col gap-3 lg:col-span-5">
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("活跃编译与 Agent 进程观测")} ({activeJobs.length})
        </span>
        {activeJobs.length === 0 ? (
          <div className="border-y border-[var(--u5-hairline)] py-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("当前集群未检测到高负载编译或 Agent 推理进程，算力充裕。")}
          </div>
        ) : (
          <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            {activeJobs.slice(0, 15).map((p, idx) => (
              <div key={`${p.hostId || idx}-${p.pid}`} className="flex items-center justify-between gap-2 py-2">
                <div className="flex min-w-0 items-center gap-2">
                  <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-blue)]">
                    {categoryLabel(p.category)}
                  </span>
                  <div className="min-w-0">
                    <div className="truncate u5-mono font-medium text-[var(--u5-ink)]">{p.name}</div>
                    <div className="truncate text-[var(--u5-ink-3)]">{p.hostName || p.hostId}</div>
                  </div>
                </div>
                <div className="flex shrink-0 items-center gap-2.5 u5-mono whitespace-nowrap">
                  <span className={p.cpuPct >= 50 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}>
                    CPU {p.cpuPct.toFixed(1)}%
                  </span>
                  <span className="text-[var(--u5-ink-3)]">MEM {p.memPct.toFixed(1)}%</span>
                  {typeof p.tempC === "number" && p.tempC > 0 && (
                    <span className="text-[var(--u5-ink-3)]">{Math.round(p.tempC)}°C</span>
                  )}
                </div>
              </div>
            ))}
          </div>
        )}
      </div>

      {/* Managed Remote Job Launcher & Live Stream */}
      <div
        ref={launcherRef}
        className="flex flex-col gap-3 lg:col-span-7 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7"
      >
        <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("远程受控作业派发与实时流")} ({jobs.length})
        </span>
        <form onSubmit={(e) => void launchJob(e)} className="flex flex-wrap items-center gap-2">
          <div className="w-full shrink-0 sm:w-[220px]">
            <UniFiSelect
              value={targetHost}
              onChange={onTargetHostChange}
              ariaLabel={tr("选择目标算力主机")}
              className="w-full"
              size="md"
              options={hostOptions.length > 0 ? hostOptions : [{ value: "", label: tr("无在线主机") }]}
            />
          </div>
          <input
            type="text"
            value={cmd}
            onChange={(e) => setCmd(e.target.value)}
            placeholder={tr("输入要派发的单行命令（如 pytest / cargo build）…")}
            className="h-[32px] min-w-[200px] flex-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
          />
          <input
            type="text"
            value={label}
            onChange={(e) => setLabel(e.target.value)}
            placeholder={tr("标签（可选）")}
            className="h-[32px] w-[110px] shrink-0 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
          />
          <button
            type="submit"
            disabled={submitting || !targetHost || !cmd.trim()}
            className="u5-btn u5-btn-primary h-[32px] shrink-0 px-3 text-[length:var(--u5-fs-xs)]"
          >
            {submitting ? tr("派发中…") : tr("派发运行")}
          </button>
        </form>

        {jobErr && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{jobErr}</div>}

        {jobs.length === 0 ? (
          <div className="border-y border-[var(--u5-hairline)] py-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("暂无托管远程作业记录")}
          </div>
        ) : (
          <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            {jobs.slice(0, 20).map((job) => {
              const isRunning = job.status === "running";
              const expanded = expandedId === job.id;
              const badgeCls =
                job.status === "ok"
                  ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                  : job.status === "running"
                    ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                    : job.status === "cancelled"
                      ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                      : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
              return (
                <div key={job.id} className="flex flex-col gap-2 py-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className={`u5-mono u5-badge shrink-0 ${badgeCls}`}>{job.status}</span>
                      <span className="u5-mono shrink-0 text-[var(--u5-blue)]">{job.host}</span>
                      <span className="truncate u5-mono font-medium text-[var(--u5-ink)]">
                        {job.label ? `${job.label}: ${job.cmd}` : job.cmd}
                      </span>
                    </div>
                    <div className="flex shrink-0 items-center gap-2 u5-mono">
                      <span className="text-[var(--u5-ink-3)]">{fmtDuration(job.durationMs, job.startedAt)}</span>
                      <button
                        type="button"
                        onClick={() => setExpandedId(expanded ? null : job.id)}
                        className="text-[var(--u5-blue)] hover:underline"
                      >
                        {expanded ? tr("收起输出") : tr("展开输出")}
                      </button>
                      {isRunning && (
                        <button
                          type="button"
                          onClick={() => void handleCancel(job.id)}
                          className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)] hover:opacity-80"
                        >
                          {tr("中止")}
                        </button>
                      )}
                    </div>
                  </div>
                  {expanded && (
                    <pre className="max-h-[220px] overflow-auto whitespace-pre-wrap break-all rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-2.5 u5-mono text-[var(--u5-ink)]">
                      {[job.stdout, job.stderr, job.error].filter(Boolean).join("\n") ||
                        (isRunning ? tr("作业正在运行中…") : tr("无输出"))}
                    </pre>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>
    </section>
  );
}

export function ComputeSchedulerView({
  onSelectMachine,
  onOpenTerminal,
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
  const [targetHost, setTargetHost] = useState("");
  const launcherRef = useRef<HTMLDivElement | null>(null);

  const loadAll = useCallback(() => {
    setLoading(true);
    setErr("");
    Promise.allSettled([fetchComputeCapacity(), fetchManagedJobs()])
      .then(([capRes, jobsRes]) => {
        if (capRes.status === "fulfilled") {
          setCapacity(capRes.value);
          setTargetHost((prev) => {
            if (prev) return prev;
            const rec = capRes.value.recommended?.[0]?.id;
            const firstOnline = capRes.value.nodes?.find((n) => n.online)?.id;
            return rec || firstOnline || "";
          });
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
  useEffect(() => {
    if (!hasRunningJob) return;
    const timer = window.setInterval(() => {
      fetchManagedJobs()
        .then((res) => setJobs(res.jobs ?? []))
        .catch((e) => console.warn("Failed to poll managed jobs", e));
    }, 3000);
    return () => window.clearInterval(timer);
  }, [hasRunningJob]);

  const handlePrefillHost = (hostId: string) => {
    setTargetHost(hostId);
    launcherRef.current?.scrollIntoView({ behavior: "smooth", block: "start" });
  };

  const sum = capacity?.summary;

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-3 border-b border-[var(--u5-hairline)] pb-4">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("算力空闲调度与远程作业监控")}
            </h1>
            <p className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("实时评估全网节点负载、可用内存与温控余量，一键推荐最空闲主机并派发托管远程作业")}
            </p>
          </div>
          <div className="flex items-center gap-2">
            {sum && (
              <span className="u5-mono u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
                {tr("{0} 空闲 / {1} 在线", sum.idle, sum.online)}
              </span>
            )}
            <button
              type="button"
              disabled={loading}
              onClick={loadAll}
              className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
            >
              {loading ? tr("加载中…") : tr("刷新状态")}
            </button>
          </div>
        </header>

        {err && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {err}
          </div>
        )}

        <RecommendedDispatchBanner
          recommended={capacity?.recommended ?? []}
          onPrefillHost={handlePrefillHost}
          onOpenTerminal={onOpenTerminal}
        />

        <ComputeFleetMatrix
          nodes={capacity?.nodes ?? []}
          statusFilter={statusFilter}
          osFilter={osFilter}
          onStatusFilter={setStatusFilter}
          onOsFilter={setOsFilter}
          onSelectMachine={onSelectMachine}
          onPrefillHost={handlePrefillHost}
        />

        <ManagedJobsSection
          nodes={capacity?.nodes ?? []}
          activeJobs={capacity?.activeJobs ?? []}
          jobs={jobs}
          targetHost={targetHost}
          onTargetHostChange={setTargetHost}
          onJobsChanged={loadAll}
          launcherRef={launcherRef}
        />
      </div>
    </div>
  );
}
