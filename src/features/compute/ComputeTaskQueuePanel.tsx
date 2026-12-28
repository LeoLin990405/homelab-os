import { tr } from "../../i18n/index.ts";
import type { ComputeSchedulerSnapshot, ScheduledTask } from "../../engine/api/controlPlaneApi";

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

function TaskRow({ task, hostNameMap }: { task: ScheduledTask; hostNameMap: Record<string, string> }) {
  const st = taskStatusMeta(task.status);
  const hostLabel =
    task.assignedName ||
    (task.assignedHost ? hostNameMap[task.assignedHost.toLowerCase()] || task.assignedHost : "");
  const catLabel = testCategoryLabel(task.testResult?.category);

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
        <div className="flex shrink-0 items-center gap-2 u5-mono text-[var(--u5-ink-3)]">
          <span>
            {taskWeightLabel(task.weight)} · {tr("{0} 槽", task.needSlots)} · {task.needMemGb.toFixed(0)}G
          </span>
          {hostLabel && <span className="text-[var(--u5-ink-2)]">{hostLabel}</span>}
          {(task.status === "claimed" || task.status === "running" || task.status === "ready") && task.leaseExpiresAt && (
            <span>{formatLeaseRemaining(task.leaseExpiresAt)}</span>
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
          {task.progress && <span className="text-[var(--u5-blue)]">· {task.progress}</span>}
          {task.status === "queued" && <span>· {formatWaitReason(task.waitReason)}</span>}
          {task.summary && task.status !== "queued" && <span>· {task.summary}</span>}
        </div>
        {task.testResult && (
          <div className="flex shrink-0 items-center gap-1.5 u5-mono">
            <span className="text-[var(--u5-ok)]">{tr("过 {0}", task.testResult.passed)}</span>
            {task.testResult.failed > 0 && (
              <span className="text-[var(--u5-bad)]">{tr("败 {0}", task.testResult.failed)}</span>
            )}
            {catLabel && <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{catLabel}</span>}
          </div>
        )}
      </div>
    </div>
  );
}

export function ComputeTaskQueuePanel({
  scheduler,
  hostNameMap,
}: {
  scheduler?: ComputeSchedulerSnapshot;
  hostNameMap: Record<string, string>;
}) {
  if (!scheduler) return null;
  const active = [...(scheduler.activeLeases ?? []), ...(scheduler.readyTasks ?? [])];
  const queued = scheduler.queuedTasks ?? [];
  const recent = scheduler.recentTasks ?? [];
  const wakeableNames = (scheduler.wakeableNodes ?? []).map((n) => n.name).slice(0, 4);

  return (
    <section className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] pt-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("事务调度与认领队列")}
          </span>
          <span className="u5-mono u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
            {tr("剩余 {0}/{1} 并发槽位", scheduler.freeSlots, scheduler.totalSlots)}
          </span>
          {queued.length > 0 && (
            <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
              {tr("{0} 项排队等待", queued.length)}
            </span>
          )}
        </div>
        {wakeableNames.length > 0 && (
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("弹性休眠扩容池：{0}", wakeableNames.join(" / "))}
          </span>
        )}
      </div>

      <div className="grid grid-cols-1 gap-8 lg:grid-cols-12">
        <div className="flex flex-col gap-2 lg:col-span-6">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            {tr("在跑租约与排队任务")} ({active.length + queued.length})
          </span>
          {active.length === 0 && queued.length === 0 ? (
            <div className="border-y border-[var(--u5-hairline)] py-3.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("当前队列空闲。各 AI 可通过 MCP（homelab_task_submit / claim）原子认领空闲机器槽位，避免集中压在主力机。")}
            </div>
          ) : (
            <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)]">
              {active.map((t) => (
                <TaskRow key={t.id} task={t} hostNameMap={hostNameMap} />
              ))}
              {queued.map((t) => (
                <TaskRow key={t.id} task={t} hostNameMap={hostNameMap} />
              ))}
            </div>
          )}
        </div>

        <div className="flex flex-col gap-2 lg:col-span-6 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            {tr("近期调度结单与测试留证")} ({recent.length})
          </span>
          {recent.length === 0 ? (
            <div className="border-y border-[var(--u5-hairline)] py-3.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("暂无历史调度结单，任务完成后将自动释放槽位并沉淀结构化测试证据。")}
            </div>
          ) : (
            <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)]">
              {recent.slice(0, 8).map((t) => (
                <TaskRow key={t.id} task={t} hostNameMap={hostNameMap} />
              ))}
            </div>
          )}
        </div>
      </div>
    </section>
  );
}
