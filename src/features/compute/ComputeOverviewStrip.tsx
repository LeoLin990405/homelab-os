import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type {
  ComputeActiveProc,
  ComputeNodeCapacity,
  ComputeSchedulerSnapshot,
} from "../../engine/api/controlPlaneApi";

export function ComputeOverviewStrip({
  nodes,
  recommended,
  activeJobs,
  onlineCount,
  idleCount,
  scheduler,
}: {
  nodes: ComputeNodeCapacity[];
  recommended: ComputeNodeCapacity[];
  activeJobs: ComputeActiveProc[];
  onlineCount: number;
  idleCount: number;
  scheduler?: ComputeSchedulerSnapshot;
}) {
  const [showCli, setShowCli] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);

  const memStats = useMemo(() => {
    let totalGb = 0;
    let availGb = 0;
    let monitored = 0;
    for (const n of nodes) {
      if (n.online && typeof n.memTotalGb === "number" && n.memTotalGb > 0) {
        totalGb += n.memTotalGb;
        availGb += n.memAvailGb ?? 0;
        monitored += 1;
      }
    }
    const availPct = totalGb > 0 ? Math.round((availGb / totalGb) * 100) : 0;
    return { totalGb, availGb, availPct, monitored };
  }, [nodes]);

  const activeHostSummary = useMemo(() => {
    const names = Array.from(new Set(activeJobs.map((j) => j.hostName || j.hostId).filter(Boolean)));
    if (names.length === 0) return "";
    return names.slice(0, 2).join(" / ");
  }, [activeJobs]);

  const topHostId = recommended[0]?.id || nodes.find((n) => n.online)?.id || "flash";
  const topNames = recommended
    .slice(0, 2)
    .map((n) => n.name)
    .join(" / ");

  const cliHints = [
    { label: tr("查询全网算力余量"), cmd: "hl compute capacity" },
    { label: tr("向推荐节点派发托管作业"), cmd: `hl job run ${topHostId} "pytest"` },
    { label: tr("查看近期托管作业记录"), cmd: "hl jobs" },
  ];

  const handleCopy = (cmd: string) => {
    if (typeof navigator !== "undefined" && navigator.clipboard) {
      navigator.clipboard
        .writeText(cmd)
        .then(() => {
          setCopiedCmd(cmd);
          window.setTimeout(() => setCopiedCmd((prev) => (prev === cmd ? null : prev)), 1800);
        })
        .catch((err) => console.warn("Failed to copy CLI hint", err));
    }
  };

  return (
    <section className="flex flex-col gap-3">
      <div className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] sm:grid-cols-2 sm:divide-y-0 lg:grid-cols-4 lg:divide-x">
        <div className="flex flex-col gap-1 py-3.5 lg:pr-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("空闲可用节点")}</span>
          <div className="flex items-baseline gap-2">
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {scheduler ? `${scheduler.freeSlots}/${scheduler.totalSlots}` : `${idleCount}/${onlineCount}`}
            </span>
            <span className={`text-[length:var(--u5-fs-xs)] ${(scheduler ? scheduler.freeSlots : idleCount) > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
              {scheduler
                ? tr("并发槽位空闲 · {0} 台就绪", idleCount)
                : idleCount > 0
                  ? tr("算力充裕")
                  : tr("节点较忙")}
            </span>
          </div>
          <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {topNames ? tr("首选：{0}", topNames) : tr("暂无高余量空闲节点")}
          </div>
        </div>

        <div className="flex flex-col gap-1 py-3.5 lg:px-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全网可用内存")}</span>
          <div className="flex items-baseline gap-2">
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {memStats.totalGb > 0 ? `${memStats.availGb.toFixed(0)} GB` : "—"}
            </span>
            {memStats.totalGb > 0 && (
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">
                {tr("余量 {0}%", memStats.availPct)}
              </span>
            )}
          </div>
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {memStats.totalGb > 0
              ? tr("总计 {0} GB，覆盖 {1} 台已采集节点", memStats.totalGb.toFixed(0), memStats.monitored)
              : tr("等待节点上报内存读数")}
          </div>
        </div>

        <div className="flex flex-col gap-1 py-3.5 lg:px-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("活跃重型任务")}</span>
          <div className="flex items-baseline gap-2">
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {activeJobs.length}
            </span>
            <span className={`text-[length:var(--u5-fs-xs)] ${activeJobs.length > 0 ? "text-[var(--u5-blue)]" : "text-[var(--u5-ok)]"}`}>
              {activeJobs.length > 0 ? tr("个高负载进程") : tr("当前算力充裕")}
            </span>
          </div>
          <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {activeHostSummary ? tr("主要位于：{0}", activeHostSummary) : tr("未检测到重型编译或模型推理")}
          </div>
        </div>

        <div className="flex flex-col gap-1 py-3.5 lg:pl-5">
          <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>{tr("作业调度方式")}</span>
            <button
              type="button"
              onClick={() => setShowCli((v) => !v)}
              className="u5-tactile text-[var(--u5-blue)] hover:underline"
            >
              {showCli ? tr("收起命令") : tr("CLI 参考")}
            </button>
          </div>
          <div className="flex items-baseline gap-2">
            <span className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {tr("AI 托管调度")}
            </span>
          </div>
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("作业派发交由 AI 通过 CLI 与 MCP 执行")}
          </div>
        </div>
      </div>

      {showCli && (
        <div className="grid grid-cols-1 gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-3 md:grid-cols-3">
          {cliHints.map((item) => (
            <div
              key={item.cmd}
              className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-3 py-2"
            >
              <div className="min-w-0">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{item.label}</div>
                <div className="truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">{item.cmd}</div>
              </div>
              <button
                type="button"
                onClick={() => handleCopy(item.cmd)}
                className="u5-tactile shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
              >
                {copiedCmd === item.cmd ? tr("已复制") : tr("复制给 AI")}
              </button>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
