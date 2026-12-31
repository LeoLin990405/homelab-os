import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  cancelManagedJob,
  type ComputeActiveProc,
  type ManagedJob,
} from "../../engine/api/controlPlaneApi";
import {
  formatHumanJobDuration,
  resolveJobStatus,
  resolveManagedJobSummary,
  resolveServiceOrProcess,
  resolveWorkloadCategory,
} from "../../semantic/index.ts";
import { ActionEmptyState, InstrumentPanel } from "../../components/v5/UniFiPrimitives";

export function ComputeJobsPanel({
  activeJobs,
  jobs,
  hostNameMap,
  recommendedHostId,
  onJobsChanged,
}: {
  activeJobs: ComputeActiveProc[];
  jobs: ManagedJob[];
  hostNameMap: Record<string, string>;
  recommendedHostId: string;
  onJobsChanged: () => void;
}) {
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [jobErr, setJobErr] = useState("");
  const [copiedDispatch, setCopiedDispatch] = useState(false);

  const handleCancel = async (id: string) => {
    setJobErr("");
    try {
      await cancelManagedJob(id);
      onJobsChanged();
    } catch (err) {
      setJobErr(err instanceof Error ? err.message : tr("中止作业失败"));
    }
  };

  const handleCopyDispatch = () => {
    const cmd = `hl job run ${recommendedHostId || "flash"} "<cmd>"`;
    if (typeof navigator !== "undefined" && navigator.clipboard) {
      navigator.clipboard
        .writeText(cmd)
        .then(() => {
          setCopiedDispatch(true);
          window.setTimeout(() => setCopiedDispatch(false), 1800);
        })
        .catch((err) => console.warn("Failed to copy dispatch command", err));
    }
  };

  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
      <InstrumentPanel
        title={tr("活跃重型任务观测")}
        tone={activeJobs.length > 0 ? "blue" : "ok"}
        badge={String(activeJobs.length)}
        badgeTone={activeJobs.length > 0 ? "blue" : "ok"}
        className="lg:col-span-5"
      >
        {activeJobs.length === 0 ? (
          <ActionEmptyState
            title={tr("当前算力充裕")}
            detail={tr("当前集群未检测到高负载编译或模型推理进程，算力充裕。")}
          />
        ) : (
          <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            {activeJobs.slice(0, 15).map((p, idx) => {
              const procTerm = resolveServiceOrProcess(p.name);
              return (
                <div key={`${p.hostId || idx}-${p.pid}`} className="flex items-center justify-between gap-2 py-2.5">
                  <div className="flex min-w-0 items-center gap-2">
                    <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-blue)]">
                      {resolveWorkloadCategory(p.category)}
                    </span>
                    <div className="min-w-0">
                      <div className="truncate font-medium text-[var(--u5-ink)]" title={procTerm.technical || p.name}>
                        {procTerm.label}
                      </div>
                      <div className="truncate text-[var(--u5-ink-3)]">
                        {p.hostName || hostNameMap[(p.hostId || "").toLowerCase()] || p.hostId}
                      </div>
                    </div>
                  </div>
                  <div className="u5-mono flex shrink-0 items-center gap-2.5 whitespace-nowrap">
                    <span className={p.cpuPct >= 50 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}>
                      {tr("处理器")} {p.cpuPct.toFixed(0)}%
                    </span>
                    <span className="text-[var(--u5-ink-3)]">
                      {tr("内存")} {p.memPct.toFixed(1)}%
                    </span>
                    {typeof p.tempC === "number" && p.tempC > 0 && (
                      <span className="text-[var(--u5-ink-3)]">{Math.round(p.tempC)}°C</span>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </InstrumentPanel>

      <InstrumentPanel
        title={tr("远程作业执行记录")}
        tone={jobs.some((j) => j.status === "running") ? "blue" : "default"}
        badge={String(jobs.length)}
        badgeTone={jobs.some((j) => j.status === "running") ? "blue" : "default"}
        actions={
          <button
            type="button"
            onClick={handleCopyDispatch}
            className="u5-tactile text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
          >
            {copiedDispatch ? tr("已复制派发指令") : tr("复制给 AI 派发")}
          </button>
        }
        className="lg:col-span-7"
      >
        {jobErr && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {jobErr}
          </div>
        )}

        {jobs.length === 0 ? (
          <ActionEmptyState
            title={tr("远程作业执行记录")}
            detail={tr("暂无远程作业记录，可由 AI 通过 CLI 或 MCP 发起受控任务。")}
            actionLabel={copiedDispatch ? tr("已复制派发指令") : tr("复制给 AI 派发")}
            onAction={handleCopyDispatch}
          />
        ) : (
          <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            {jobs.slice(0, 20).map((job) => {
              const isRunning = job.status === "running";
              const expanded = expandedId === job.id;
              const st = resolveJobStatus(job.status);
              const hostLabel = job.hostName || hostNameMap[job.host.toLowerCase()] || job.host;
              const summary = resolveManagedJobSummary(job);
              return (
                <div key={job.id} className="flex flex-col gap-2 py-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className={`u5-badge shrink-0 ${st.badgeCls}`}>{st.label}</span>
                      <span className="shrink-0 font-medium text-[var(--u5-ink-2)]">{hostLabel}</span>
                      <span className="truncate font-medium text-[var(--u5-ink)]" title={summary.technical}>
                        {summary.title}
                      </span>
                    </div>
                    <div className="flex shrink-0 items-center gap-2.5">
                      <span className="u5-mono text-[var(--u5-ink-3)]">
                        {formatHumanJobDuration(job.durationMs, job.startedAt)}
                      </span>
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
                    <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-2.5">
                      <div className="u5-mono truncate text-[var(--u5-ink-3)]">
                        {tr("执行命令：{0}", summary.technical)}
                      </div>
                      <pre className="u5-mono max-h-[220px] overflow-auto whitespace-pre-wrap break-all text-[var(--u5-ink)]">
                        {[job.stdout, job.stderr, job.error].filter(Boolean).join("\n") ||
                          (isRunning ? tr("作业正在运行中…") : tr("无输出"))}
                      </pre>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </InstrumentPanel>
    </div>
  );
}
