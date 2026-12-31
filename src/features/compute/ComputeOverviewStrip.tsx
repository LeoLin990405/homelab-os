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
  KpiMetricTile,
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

  const slotTone = (scheduler ? scheduler.freeSlots : idleCount) > 0 ? "ok" : "warn";
  const slotSegments = useMemo<CapacitySegment[]>(() => {
    if (!scheduler || scheduler.totalSlots <= 0) return [];
    return [
      {
        id: "used",
        label: tr("运行中"),
        value: scheduler.usedSlots,
        tone: scheduler.freeSlots === 0 ? "warn" : "blue",
        displayValue: tr("{0} 槽", scheduler.usedSlots),
      },
      {
        id: "free",
        label: tr("空闲"),
        value: scheduler.freeSlots,
        tone: "ok",
        displayValue: tr("{0} 槽", scheduler.freeSlots),
      },
    ];
  }, [scheduler]);

  const memSegments = useMemo<CapacitySegment[]>(() => {
    if (memStats.totalGb <= 0) return [];
    return [
      {
        id: "used",
        label: tr("内存占用"),
        value: memStats.usedGb,
        tone: memStats.availPct < 20 ? "warn" : "blue",
        displayValue: `${memStats.usedGb.toFixed(0)} GB`,
      },
      {
        id: "avail",
        label: tr("可用内存"),
        value: memStats.availGb,
        tone: "ok",
        displayValue: `${memStats.availGb.toFixed(0)} GB`,
      },
    ];
  }, [memStats]);

  const hasCapacityBars = slotSegments.length > 0 || memSegments.length > 0;

  return (
    <section className="flex flex-col gap-3">
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <ModernTooltip
          content={
            scheduler
              ? tr(
                  "当前空闲并发槽位 {0}/{1}（已占用 {2} 槽，{3} 个在跑租约）。槽位受租约保护，避免多个 AI 并行压垮同一节点",
                  scheduler.freeSlots,
                  scheduler.totalSlots,
                  scheduler.usedSlots,
                  scheduler.activeCount,
                )
              : tr("当前处于空闲可调度状态的在线算力节点数")
          }
        >
          <div className="h-full cursor-help">
            <KpiMetricTile
              label={tr("空闲可用节点")}
              value={scheduler ? `${scheduler.freeSlots}/${scheduler.totalSlots}` : `${idleCount}/${onlineCount}`}
              unit={
                scheduler
                  ? tr("并发槽位空闲 · {0} 台就绪", idleCount)
                  : idleCount > 0
                    ? tr("算力充裕")
                    : tr("节点较忙")
              }
              tone={slotTone}
              detail={topNames ? tr("首选：{0}", topNames) : tr("暂无高余量空闲节点")}
              className="h-full"
            />
          </div>
        </ModernTooltip>

        <ModernTooltip
          content={tr("统计所有已接入采集的在线节点实时剩余可用内存，用于评估重型编译与测试的承接能力")}
        >
          <div className="h-full cursor-help">
            <KpiMetricTile
              label={tr("全网可用内存")}
              value={memStats.totalGb > 0 ? memStats.availGb.toFixed(0) : "—"}
              unit={memStats.totalGb > 0 ? `GB · ${tr("余量 {0}%", memStats.availPct)}` : undefined}
              tone={memStats.totalGb > 0 ? (memStats.availPct < 20 ? "warn" : "ok") : "offline"}
              detail={
                memStats.totalGb > 0
                  ? tr("总计 {0} GB，覆盖 {1} 台已采集节点", memStats.totalGb.toFixed(0), memStats.monitored)
                  : tr("等待节点上报内存读数")
              }
              className="h-full"
            />
          </div>
        </ModernTooltip>

        <ModernTooltip
          content={tr("实时识别全网正在运行的高负载编译、测试套件或本地模型推理进程")}
        >
          <div className="h-full cursor-help">
            <KpiMetricTile
              label={tr("活跃重型任务")}
              value={activeJobs.length}
              unit={activeJobs.length > 0 ? tr("个高负载进程") : tr("当前算力充裕")}
              tone={activeJobs.length > 0 ? "blue" : "ok"}
              detail={activeHostSummary ? tr("主要位于：{0}", activeHostSummary) : tr("未检测到重型编译或模型推理")}
              className="h-full"
            />
          </div>
        </ModernTooltip>

        <div className="flex min-h-[84px] flex-col justify-between gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 px-3.5 py-3">
          <div className="flex items-center justify-between gap-2">
            <span className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
              {tr("作业调度方式")}
            </span>
            <button
              type="button"
              onClick={() => setShowCli((v) => !v)}
              className="u5-tactile shrink-0 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
            >
              {showCli ? tr("收起命令") : tr("CLI 参考")}
            </button>
          </div>
          <ModernTooltip content={tr("由调度器按余量分、温度与槽位租约自动分流任务，避免多路并发冲撞")}>
            <div className="cursor-help text-[18px] font-semibold leading-none tracking-[-0.02em] text-[var(--u5-ink)]">
              {tr("AI 托管调度")}
            </div>
          </ModernTooltip>
          <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("作业派发交由 AI 通过 CLI 与 MCP 执行")}
          </div>
        </div>
      </div>

      {hasCapacityBars && (
        <div className="grid grid-cols-1 gap-3 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-4 py-3 shadow-[var(--u5-shadow-card)] lg:grid-cols-2 lg:gap-6">
          {slotSegments.length > 0 && scheduler && (
            <div className="flex flex-col gap-1.5">
              <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                <span className="font-medium text-[var(--u5-ink-2)]">{tr("并发槽位余量")}</span>
                <span className="u5-mono text-[var(--u5-ink-3)]">
                  {tr("剩余 {0}/{1} 并发槽位", scheduler.freeSlots, scheduler.totalSlots)}
                </span>
              </div>
              <SegmentedCapacityBar total={scheduler.totalSlots} segments={slotSegments} unit="" />
            </div>
          )}
          {memSegments.length > 0 && (
            <div className="flex flex-col gap-1.5">
              <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                <span className="font-medium text-[var(--u5-ink-2)]">{tr("全网可用内存")}</span>
                <span className="u5-mono text-[var(--u5-ink-3)]">
                  {memStats.availGb.toFixed(0)} / {memStats.totalGb.toFixed(0)} GB ({memStats.availPct}%)
                </span>
              </div>
              <SegmentedCapacityBar total={memStats.totalGb} segments={memSegments} unit="GB" />
            </div>
          )}
        </div>
      )}

      {showCli && (
        <InstrumentPanel title={tr("CLI 参考")} tone="blue">
          <div className="grid grid-cols-1 gap-2.5 md:grid-cols-3">
            {cliHints.map((item) => (
              <div
                key={item.cmd}
                className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/65 px-3 py-2"
              >
                <div className="min-w-0">
                  <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{item.label}</div>
                  <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">{item.cmd}</div>
                </div>
                <button
                  type="button"
                  onClick={() => handleCopy(item.cmd)}
                  className="u5-tactile shrink-0 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
                >
                  {copiedCmd === item.cmd ? tr("已复制") : tr("复制给 AI")}
                </button>
              </div>
            ))}
          </div>
        </InstrumentPanel>
      )}
    </section>
  );
}
