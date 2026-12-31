import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  cancelScheduledTask,
  type ComputeSchedulerSnapshot,
  type ScheduledTask,
} from "../../engine/api/controlPlaneApi";
import {
  ActionEmptyState,
  InstrumentPanel,
  SegmentedCapacityBar,
} from "../../components/v5/UniFiPrimitives";

type QueueViewFilter = "all" | "active" | "recent";
type RecentReceiptFilter = "latest" | "all" | "failed";

function receiptGroupKey(t: ScheduledTask): string {
  const repo = (t.repo || "").trim().toLowerCase();
  if (!repo) return t.id;
  const title = t.title || "";
  const m = title.match(/\[(linux|windows|macos)\]/i);
  const rawOs = (m ? m[1] : t.needOs || "").trim().toLowerCase();
  const os = rawOs === "windows" || rawOs === "macos" ? rawOs : "linux";
  return `${repo}::${os}`;
}

function taskWeightLabel(weight: string): string {
  switch (weight) {
    case "heavy":
      return tr("重型");
    case "medium":
      return tr("中型");
    default:
      return tr("轻量");
  }
}

function taskStatusMeta(status: string): { label: string; cls: string } {
  switch (status) {
    case "running":
      return { label: tr("执行中"), cls: "bg-[var(--u5-selected)] text-[var(--u5-blue)]" };
    case "claimed":
      return { label: tr("已认领"), cls: "bg-[var(--u5-selected)] text-[var(--u5-blue)]" };
    case "ready":
      return { label: tr("待认领"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
    case "queued":
      return { label: tr("排队中"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    case "done":
      return { label: tr("已完成"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
    case "failed":
      return { label: tr("执行失败"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
    case "expired":
      return { label: tr("租约超时"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    case "cancelled":
      return { label: tr("已取消"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
    default:
      return { label: status, cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]" };
  }
}

function testCategoryLabel(cat?: string): string {
  switch (cat) {
    case "pass":
      return tr("全部通过");
    case "product":
      return tr("业务缺陷");
    case "contract":
      return tr("契约不符");
    case "env":
      return tr("环境缺失");
    case "flaky":
      return tr("偶发波动");
    case "unfrozen":
      return tr("测试被改动");
    default:
      return "";
  }
}

function manifestBadgeMeta(manifest?: string): { label: string; cls: string } | null {
  const m = (manifest || "").toLowerCase();
  if (m === "verified" || m === "ok") {
    return { label: tr("清单已校验"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
  }
  if (m === "mismatch" || m === "tampered" || m === "failed") {
    return { label: tr("防篡改拦截"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  }
  return null;
}

function formatLeaseRemaining(expiresAt?: number): string {
  if (!expiresAt) return "";
  const sec = Math.max(0, Math.round((expiresAt - Date.now()) / 1000));
  if (sec < 60) return tr("剩 {0} 秒", sec);
  return tr("剩 {0} 分钟", Math.ceil(sec / 60));
}

function formatWaitReason(reason?: string): string {
  if (!reason) return tr("等待空闲槽位");
  if (reason.includes("wakeable standby:")) {
    const hosts = reason.split("wakeable standby:")[1]?.replace(/\)\s*$/, "").trim() ?? "";
    return hosts ? tr("常驻槽位已满 · 可唤醒 {0}", hosts) : tr("常驻槽位已满 · 有休眠节点可唤醒");
  }
  if (reason.includes("has tools")) return tr("等待具备所需工具链的节点");
  if (reason.includes("slot capacity")) return tr("全部匹配节点槽位已满");
  if (reason.includes("memory")) return tr("匹配节点可用内存不足");
  if (reason.includes("reservation window")) return tr("原预留窗口过期，已重新排队");
  return tr("等待空闲算力释放");
}

function TaskRow({
  task,
  hostNameMap,
  cancelling,
  onCancel,
}: {
  task: ScheduledTask;
  hostNameMap: Record<string, string>;
  cancelling: boolean;
  onCancel?: (taskId: string) => void;
}) {
  const st = taskStatusMeta(task.status);
  const hostLabel =
    task.assignedName ||
    (task.assignedHost ? hostNameMap[task.assignedHost.toLowerCase()] || task.assignedHost : "");
  const catLabel = testCategoryLabel(task.testResult?.category);
  const manifestMeta = manifestBadgeMeta(task.testResult?.manifest);
  const canCancel =
    task.status === "queued" || task.status === "ready" || task.status === "claimed" || task.status === "running";

  return (
    <div className="flex flex-col gap-1.5 py-2.5 text-[length:var(--u5-fs-xs)]">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <span className={`u5-badge shrink-0 ${st.cls}`}>{st.label}</span>
          {task.status === "queued" && typeof task.queuePos === "number" && task.queuePos > 0 && (
            <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">#{task.queuePos}</span>
          )}
          <span className="truncate font-medium text-[var(--u5-ink)]">{task.title}</span>
          {task.repo && (
            <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{task.repo}</span>
          )}
        </div>
        <div className="u5-mono flex shrink-0 items-center gap-2 text-[var(--u5-ink-3)]">
          <span>
            {taskWeightLabel(task.weight)} · {tr("{0} 槽", task.needSlots)} · {task.needMemGb.toFixed(0)}G
          </span>
          {hostLabel && <span className="text-[var(--u5-ink-2)]">{hostLabel}</span>}
          {(task.status === "claimed" || task.status === "running" || task.status === "ready") && task.leaseExpiresAt && (
            <span>{formatLeaseRemaining(task.leaseExpiresAt)}</span>
          )}
          {canCancel && onCancel && (
            <button
              type="button"
              disabled={cancelling}
              onClick={() => onCancel(task.id)}
              className="u5-tactile rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] hover:border-[var(--u5-bad)] hover:text-[var(--u5-bad)] disabled:opacity-50"
            >
              {cancelling ? tr("取消中…") : tr("取消")}
            </button>
          )}
        </div>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 text-[var(--u5-ink-3)]">
        <div className="flex flex-wrap items-center gap-2">
          <span>
            {task.claimedBy
              ? tr("认领方：{0}", task.claimedBy)
              : tr("提交方：{0}", task.submittedBy)}
          </span>
          {task.progress &&
            (task.status === "running" || task.status === "claimed" || task.status === "ready") && (
              <span className="text-[var(--u5-blue)]">· {task.progress}</span>
            )}
          {task.status === "queued" && <span>· {formatWaitReason(task.waitReason)}</span>}
          {task.summary && task.status !== "queued" && <span>· {task.summary}</span>}
        </div>
        {task.testResult && (
          <div className="u5-mono flex shrink-0 flex-wrap items-center gap-1.5">
            <span className="text-[var(--u5-ok)]">{tr("过 {0}", task.testResult.passed)}</span>
            {task.testResult.failed > 0 && (
              <span className="text-[var(--u5-bad)]">{tr("败 {0}", task.testResult.failed)}</span>
            )}
            {catLabel && <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{catLabel}</span>}
            {manifestMeta && <span className={`u5-badge ${manifestMeta.cls}`}>{manifestMeta.label}</span>}
          </div>
        )}
      </div>

      {(task.testResult?.failures?.length ?? 0) > 0 && (
        <div className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-2.5 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
          {task.testResult!.failures!.slice(0, 3).join(" · ")}
        </div>
      )}
    </div>
  );
}

export function ComputeTaskQueuePanel({
  scheduler,
  hostNameMap,
  onTasksChanged,
}: {
  scheduler?: ComputeSchedulerSnapshot;
  hostNameMap: Record<string, string>;
  onTasksChanged?: () => void;
}) {
  const [view, setView] = useState<QueueViewFilter>("all");
  const [recentFilter, setRecentFilter] = useState<RecentReceiptFilter>("latest");
  const [cancellingId, setCancellingId] = useState<string | null>(null);
  const [cancelErr, setCancelErr] = useState("");

  if (!scheduler) return null;
  const active = [...(scheduler.activeLeases ?? []), ...(scheduler.readyTasks ?? [])];
  const queued = scheduler.queuedTasks ?? [];
  const recent = scheduler.recentTasks ?? [];
  const latestByGroup: ScheduledTask[] = [];
  const seenGroups = new Set<string>();
  for (const t of recent) {
    const k = receiptGroupKey(t);
    if (!seenGroups.has(k)) {
      seenGroups.add(k);
      latestByGroup.push(t);
    }
  }
  const unresolvedLatestCount = latestByGroup.filter((t) => t.status !== "done").length;
  const filteredRecent =
    recentFilter === "latest"
      ? latestByGroup
      : recentFilter === "failed"
        ? recent.filter((t) => t.status !== "done")
        : recent;
  const wakeableNames = (scheduler.wakeableNodes ?? []).map((n) => n.name).slice(0, 4);

  const handleCancel = async (taskId: string) => {
    setCancellingId(taskId);
    setCancelErr("");
    try {
      await cancelScheduledTask(taskId);
      onTasksChanged?.();
    } catch (e) {
      setCancelErr(e instanceof Error ? e.message : tr("取消任务失败"));
    } finally {
      setCancellingId(null);
    }
  };

  const showActive = view === "all" || view === "active";
  const showRecent = view === "all" || view === "recent";
  const spanCls = view === "all" ? "lg:col-span-6" : "lg:col-span-12";

  return (
    <InstrumentPanel
      title={tr("事务调度与认领队列")}
      tone={queued.length > 0 ? "warn" : active.length > 0 ? "blue" : "ok"}
      badge={tr("剩余 {0}/{1} 并发槽位", scheduler.freeSlots, scheduler.totalSlots)}
      badgeTone={scheduler.freeSlots > 0 ? "ok" : "warn"}
      subtitle={wakeableNames.length > 0 ? tr("弹性休眠扩容池：{0}", wakeableNames.join(" / ")) : undefined}
      actions={
        <div className="flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-xs)]">
          {queued.length > 0 && (
            <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
              {tr("{0} 项排队等待", queued.length)}
            </span>
          )}
          <div className="flex items-center gap-1">
            {(
              [
                { id: "all", label: tr("全部") },
                { id: "active", label: tr("在跑与排队") },
                { id: "recent", label: tr("近期留证") },
              ] as const
            ).map((opt) => (
              <button
                key={opt.id}
                type="button"
                onClick={() => setView(opt.id)}
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium transition-colors ${
                  view === opt.id
                    ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                    : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {opt.label}
              </button>
            ))}
          </div>
        </div>
      }
    >
      {scheduler.totalSlots > 0 && (
        <SegmentedCapacityBar
          total={scheduler.totalSlots}
          unit=""
          heightClass="h-2"
          segments={[
            {
              id: "used",
              label: tr("执行中"),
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
          ]}
        />
      )}

      {cancelErr && (
        <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
          {cancelErr}
        </div>
      )}

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
        {showActive && (
          <div className={`flex flex-col gap-2 ${spanCls}`}>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
              {tr("在跑租约与排队任务")} ({active.length + queued.length})
            </span>
            {active.length === 0 && queued.length === 0 ? (
              <ActionEmptyState
                title={tr("在跑租约与排队任务")}
                detail={tr("当前队列空闲。各 AI 可通过 MCP（homelab_task_submit / claim）原子认领空闲机器槽位，避免集中压在主力机。")}
              />
            ) : (
              <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)]">
                {active.map((t) => (
                  <TaskRow
                    key={t.id}
                    task={t}
                    hostNameMap={hostNameMap}
                    cancelling={cancellingId === t.id}
                    onCancel={(id) => void handleCancel(id)}
                  />
                ))}
                {queued.map((t) => (
                  <TaskRow
                    key={t.id}
                    task={t}
                    hostNameMap={hostNameMap}
                    cancelling={cancellingId === t.id}
                    onCancel={(id) => void handleCancel(id)}
                  />
                ))}
              </div>
            )}
          </div>
        )}

        {showRecent && (
          <div
            className={`flex flex-col gap-2 ${spanCls} ${
              view === "all" ? "lg:border-l lg:border-[var(--u5-hairline)] lg:pl-6" : ""
            }`}
          >
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <span className="u5-mono text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                  {tr("近期调度结单与测试留证")} ({filteredRecent.length}/{recent.length})
                </span>
                {latestByGroup.length > 0 && (
                  <span
                    className={`u5-badge ${
                      unresolvedLatestCount === 0
                        ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                        : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                    }`}
                  >
                    {unresolvedLatestCount === 0
                      ? tr("各仓最新全绿")
                      : tr("未修复 {0}", unresolvedLatestCount)}
                  </span>
                )}
              </div>
              <div className="flex items-center gap-1 text-[length:var(--u5-fs-xs)]">
                {(
                  [
                    { id: "latest", label: tr("按仓库最新") },
                    { id: "all", label: tr("全部历史") },
                    { id: "failed", label: tr("仅看异常") },
                  ] as const
                ).map((opt) => (
                  <button
                    key={opt.id}
                    type="button"
                    onClick={() => setRecentFilter(opt.id)}
                    className={`u5-tactile rounded-[var(--u5-r-xs)] px-1.5 py-0.5 font-medium ${
                      recentFilter === opt.id
                        ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                        : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                    }`}
                  >
                    {opt.label}
                  </button>
                ))}
              </div>
            </div>
            {filteredRecent.length === 0 ? (
              <ActionEmptyState
                title={tr("近期调度结单与测试留证")}
                detail={
                  recentFilter === "failed"
                    ? tr("近期留证无异常记录。")
                    : tr("暂无历史调度结单，任务完成后将自动释放槽位并沉淀结构化测试证据。")
                }
                actionLabel={recentFilter === "failed" ? tr("按仓库最新") : undefined}
                onAction={recentFilter === "failed" ? () => setRecentFilter("latest") : undefined}
              />
            ) : (
              <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)]">
                {filteredRecent.slice(0, view === "recent" ? 25 : 8).map((t) => (
                  <TaskRow
                    key={t.id}
                    task={t}
                    hostNameMap={hostNameMap}
                    cancelling={false}
                  />
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </InstrumentPanel>
  );
}
