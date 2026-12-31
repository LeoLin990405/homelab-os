import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type {
  ComputeActiveProc,
  ComputeNodeCapacity,
  ComputeSchedulerSnapshot,
} from "../../engine/api/controlPlaneApi";
import { ModernTooltip, notify } from "../../components/ui/RadixPrimitives";
import {
  InstrumentPanel,
  SegmentedCapacityBar,
  type CapacitySegment,
} from "../../components/v5/UniFiPrimitives";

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
    const usedGb = Math.max(0, totalGb - availGb);
    const availPct = totalGb > 0 ? Math.round((availGb / totalGb) * 100) : 0;
    return { totalGb, availGb, usedGb, availPct, monitored };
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
    if (typeof navigator === "undefined" || !navigator.clipboard) {
      notify.error(tr("当前环境不支持一键复制"));
      return;
    }
    navigator.clipboard
      .writeText(cmd)
      .then(() => {
        setCopiedCmd(cmd);
        notify.success(tr("已复制命令：{0}", cmd));
        window.setTimeout(() => setCopiedCmd((prev) => (prev === cmd ? null : prev)), 1800);
      })
      .catch((err) => {
        console.warn("Failed to copy CLI hint", err);
        notify.error(tr("复制命令失败"));
      });
  };

  const slotSegments = useMemo<CapacitySegment[]>(() => {
    if (!scheduler || scheduler.totalSlots <= 0) return [];
    return [
      {
        id: "used",
        label: tr("运行中"),
        value: scheduler.usedSlots,
        tone: scheduler.freeSlots === 0 ? "warn" : "default",
        displayValue: tr("{0} 槽", scheduler.usedSlots),
      },
      {
        id: "free",
        label: tr("空闲"),
        value: scheduler.freeSlots,
        tone: "offline",
        displayValue: tr("{0} 槽", scheduler.freeSlots),
      },
    ];
  }, [scheduler]);

  const memSegments = useMemo<CapacitySegment[]>(() => {
    if (memStats.totalGb <= 0) return [];
    return [
      {
        id: "used",
        label: tr("已用内存"),
        value: memStats.usedGb,
        tone: memStats.availPct < 20 ? "warn" : "default",
        displayValue: `${memStats.usedGb.toFixed(0)} GB`,
      },
      {
        id: "avail",
        label: tr("可用余量"),
        value: memStats.availGb,
        tone: "offline",
        displayValue: `${memStats.availGb.toFixed(0)} GB`,
      },
    ];
  }, [memStats]);

  const hasCapacityBars = slotSegments.length > 0 || memSegments.length > 0;

  return (
    <InstrumentPanel
      title={tr("全网算力与并发槽位总览")}
      badge={topNames ? tr("首选：{0}", topNames) : undefined}
      actions={
        <button
          type="button"
          onClick={() => setShowCli((v) => !v)}
          className="u5-btn u5-btn-secondary h-[26px] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]"
        >
          {showCli ? tr("收起 CLI ▾") : tr("CLI 调度参考 ▸")}
        </button>
      }
    >
      <div className="grid grid-cols-1 gap-y-4 divide-[var(--u5-hairline)] sm:grid-cols-3 sm:divide-x">
        <ModernTooltip
          content={
            scheduler
              ? tr(
                  "当前空闲并发槽位 {0}/{1}（已占用 {2} 槽，{3} 个在跑租约）",
                  scheduler.freeSlots,
                  scheduler.totalSlots,
                  scheduler.usedSlots,
                  scheduler.activeCount,
                )
              : tr("当前处于空闲可调度状态的在线算力节点数")
          }
        >
          <div className="flex min-w-0 cursor-help flex-col gap-1 sm:pr-5">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("空闲并发槽位")}</span>
            <div className="u5-mono flex items-baseline gap-1.5">
              <span
                className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${
                  (scheduler ? scheduler.freeSlots : idleCount) > 0 ? "text-[var(--u5-ink)]" : "text-[var(--u5-warn)]"
                }`}
              >
                {scheduler ? `${scheduler.freeSlots}/${scheduler.totalSlots}` : `${idleCount}/${onlineCount}`}
              </span>
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {scheduler ? tr("{0} 台就绪", idleCount) : tr("台可用")}
              </span>
            </div>
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {topNames ? tr("首选承接：{0}", topNames) : tr("暂无高余量空闲节点")}
            </span>
          </div>
        </ModernTooltip>

        <ModernTooltip content={tr("统计所有已接入采集的在线节点实时剩余可用内存")}>
          <div className="flex min-w-0 cursor-help flex-col gap-1 sm:px-5">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全网可用内存")}</span>
            <div className="u5-mono flex items-baseline gap-1.5">
              <span
                className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${
                  memStats.totalGb > 0 && memStats.availPct < 20 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"
                }`}
              >
                {memStats.totalGb > 0 ? memStats.availGb.toFixed(0) : "—"}
              </span>
              {memStats.totalGb > 0 && (
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  / {memStats.totalGb.toFixed(0)} GB ({memStats.availPct}%)
                </span>
              )}
            </div>
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {memStats.totalGb > 0 ? tr("覆盖 {0} 台已采集在线节点", memStats.monitored) : tr("等待节点上报")}
            </span>
          </div>
        </ModernTooltip>

        <ModernTooltip content={tr("实时识别全网正在运行的高负载编译、测试套件或本地模型推理进程")}>
          <div className="flex min-w-0 cursor-help flex-col gap-1 sm:pl-5">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("活跃重型任务")}</span>
            <div className="u5-mono flex items-baseline gap-1.5">
              <span className="text-[24px] font-semibold leading-none tracking-[-0.03em] text-[var(--u5-ink)]">
                {activeJobs.length}
              </span>
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {activeJobs.length > 0 ? tr("个高负载进程") : tr("算力空闲")}
              </span>
            </div>
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {activeHostSummary ? tr("分布节点：{0}", activeHostSummary) : tr("未检测到重型编译或推理")}
            </span>
          </div>
        </ModernTooltip>
      </div>

      {hasCapacityBars && (
        <div className="grid grid-cols-1 gap-4 pt-1 lg:grid-cols-2 lg:gap-8">
          {slotSegments.length > 0 && scheduler && (
            <SegmentedCapacityBar total={scheduler.totalSlots} segments={slotSegments} unit="" heightClass="h-1.5" />
          )}
          {memSegments.length > 0 && (
            <SegmentedCapacityBar total={memStats.totalGb} segments={memSegments} unit="GB" heightClass="h-1.5" />
          )}
        </div>
      )}

      {showCli && (
        <div className="grid grid-cols-1 gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3 md:grid-cols-3">
          {cliHints.map((item) => (
            <div
              key={item.cmd}
              className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2"
            >
              <div className="min-w-0">
                <div className="text-[11px] text-[var(--u5-ink-3)]">{item.label}</div>
                <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">{item.cmd}</div>
              </div>
              <button
                type="button"
                onClick={() => handleCopy(item.cmd)}
                className="shrink-0 text-[11px] font-medium text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
              >
                {copiedCmd === item.cmd ? tr("已复制") : tr("复制")}
              </button>
            </div>
          ))}
        </div>
      )}
    </InstrumentPanel>
  );
}
