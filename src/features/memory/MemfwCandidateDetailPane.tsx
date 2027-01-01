import { tr } from "../../i18n/index.ts";
import {
  MobileDrawerClose,
  MobileDrawerDescription,
  MobileDrawerTitle,
  ModernTooltip,
} from "../../components/ui/RadixPrimitives";
import {
  humanizeCandidateCategory,
  humanizeMemoryTag,
  humanizeMemoryTitle,
  humanizeSuggestionKind,
  summarizeCandidateBody,
} from "../../semantic/index.ts";
import type { MemfwCandidateItem } from "./memfwApi";
import { fmtFullDate } from "./memfwUiHelpers";

export function MemfwCandidateDetailPane({
  item,
  busyAction,
  previewData,
  confirmApply,
  inDrawer = false,
  onToggleConfirmApply,
  onPreview,
  onApply,
  onReject,
}: {
  item: MemfwCandidateItem;
  busyAction: string;
  previewData: Record<string, unknown> | null;
  confirmApply: boolean;
  inDrawer?: boolean;
  onToggleConfirmApply: (v: boolean) => void;
  onPreview: () => void;
  onApply: () => void;
  onReject: () => void;
}) {
  const isApplied = item.status === "applied" || Boolean(item.applied_memory_id);
  const canApply = item.category === "remember" && !isApplied;
  const canReject = (item.category === "remember" || item.category === "nightly") && !isApplied;
  const rawMd = typeof previewData?.rawMarkdown === "string" ? previewData.rawMarkdown : null;
  const fullBody = rawMd || (typeof previewData?.body === "string" ? previewData.body : item.body) || "";
  const humanTitle = humanizeMemoryTitle(item.title);
  const conflictCount = (item.suggestions ?? []).filter((s) => s.kind === "conflicts").length;
  const summary = summarizeCandidateBody(fullBody, {
    category: item.category,
    signalCount: item.signalCount,
    conflictCount,
  });

  const metaParts = [
    humanizeCandidateCategory(item.category),
    item.updatedAt ? fmtFullDate(item.updatedAt) : "",
    typeof item.signalCount === "number"
      ? item.signalCount > 0
        ? tr("发现 {0} 条新线索", item.signalCount)
        : tr("无新增线索")
      : "",
  ].filter(Boolean);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--u5-hairline)] pb-3.5">
        <div className="flex min-w-0 flex-1 flex-col gap-1.5">
          <div className="flex flex-wrap items-center gap-2">
            {humanTitle.kindLabel && (
              <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{humanTitle.kindLabel}</span>
            )}
            {inDrawer ? (
              <MobileDrawerTitle
                title={humanTitle.raw || item.title}
                className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]"
              >
                {humanTitle.displayTitle}
              </MobileDrawerTitle>
            ) : (
              <h2
                title={humanTitle.raw || item.title}
                className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]"
              >
                {humanTitle.displayTitle}
              </h2>
            )}
            {isApplied && (
              <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
                {tr("已采纳入库")}
              </span>
            )}
          </div>
          {inDrawer ? (
            <MobileDrawerDescription className="u5-mono flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {metaParts.join(" · ")}
            </MobileDrawerDescription>
          ) : (
            <div className="u5-mono flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span>{metaParts.join(" · ")}</span>
            </div>
          )}
        </div>

        {inDrawer && (
          <MobileDrawerClose asChild>
            <button
              type="button"
              className="u5-btn u5-btn-secondary h-[28px] shrink-0 px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {tr("关闭")}
            </button>
          </MobileDrawerClose>
        )}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <ModernTooltip content={tr("从磁盘重新读取候选完整原文与最新字段")} side="top">
          <button
            type="button"
            disabled={busyAction !== ""}
            onClick={onPreview}
            className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            {busyAction === "preview" ? tr("核对中…") : tr("核对全文")}
          </button>
        </ModernTooltip>
        {canReject && (
          <ModernTooltip content={tr("移入已驳回目录，原文件完整保留不删除")} side="top">
            <button
              type="button"
              disabled={busyAction !== ""}
              onClick={onReject}
              className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]"
            >
              {busyAction === "reject" ? tr("归档中…") : tr("驳回归档")}
            </button>
          </ModernTooltip>
        )}
        {canApply && !confirmApply && (
          <button
            type="button"
            disabled={busyAction !== ""}
            onClick={() => onToggleConfirmApply(true)}
            className="u5-btn u5-btn-primary h-[30px] px-3 text-[length:var(--u5-fs-xs)]"
          >
            {tr("采纳入库")}
          </button>
        )}
        {canApply && confirmApply && (
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              disabled={busyAction !== ""}
              onClick={onApply}
              className="u5-btn u5-btn-primary h-[30px] px-3 text-[length:var(--u5-fs-xs)]"
            >
              {busyAction === "apply" ? tr("写入中…") : tr("确认写入记忆库")}
            </button>
            <button
              type="button"
              onClick={() => onToggleConfirmApply(false)}
              className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {tr("取消")}
            </button>
          </div>
        )}
      </div>

      {(item.tags?.length ?? 0) > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {item.tags!.map((tag) => (
            <span key={tag} title={tag} className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
              {humanizeMemoryTag(tag)}
            </span>
          ))}
        </div>
      )}

      {summary.bullets.length > 0 && (
        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3.5 text-[length:var(--u5-fs-xs)]">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("要点解读")}</span>
          {summary.bullets.map((b) => (
            <div key={`${b.label}-${b.text}`} className="flex gap-2 leading-relaxed">
              <span className="shrink-0 text-[var(--u5-ink-3)]">{b.label}:</span>
              <span className="text-[var(--u5-ink-2)]">{b.text}</span>
            </div>
          ))}
        </div>
      )}

      <div className="flex flex-col gap-1.5">
        <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
          {summary.isTechnicalLog ? tr("原始英文任务记录") : tr("完整记录正文")}
        </span>
        <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3.5">
          <pre
            className={`${
              inDrawer ? "max-h-[42dvh]" : "max-h-[300px]"
            } u5-mono overflow-auto whitespace-pre-wrap break-words text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink)]`}
          >
            {fullBody || tr("暂无正文预览，点击上方「核对全文」读取完整内容")}
          </pre>
        </div>
      </div>

      {(item.suggestions?.length ?? 0) > 0 && (
        <div className="flex flex-col gap-2">
          <div className="flex items-center justify-between gap-2">
            <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
              {tr("关联与可能冲突的旧记忆")}
            </span>
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("共 {0} 条", item.suggestions!.length)}
            </span>
          </div>
          <div className="flex flex-col gap-2">
            {item.suggestions!.slice(0, 6).map((s) => {
              const sHuman = humanizeMemoryTitle(s.title);
              const isConflict = s.kind === "conflicts";
              const pct = typeof s.score === "number" ? Math.min(100, Math.round(s.score * 100)) : 0;
              return (
                <div
                  key={`${s.memory_id}-${s.kind}`}
                  className={`flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border px-3 py-2.5 text-[length:var(--u5-fs-xs)] ${
                    isConflict
                      ? "border-[var(--u5-warn-soft)] bg-[var(--u5-warn-soft)]"
                      : "border-[var(--u5-hairline)] bg-[var(--u5-canvas)]"
                  }`}
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex min-w-0 flex-1 items-center gap-2">
                      <span
                        className={`u5-badge shrink-0 ${
                          isConflict
                            ? "bg-[var(--u5-surface)] text-[var(--u5-warn)]"
                            : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
                        }`}
                      >
                        {humanizeSuggestionKind(s.kind)}
                      </span>
                      {sHuman.kindLabel && (
                        <span className="shrink-0 text-[var(--u5-ink-3)]">{sHuman.kindLabel}</span>
                      )}
                      <span title={s.title} className="truncate font-medium text-[var(--u5-ink)]">
                        {sHuman.displayTitle}
                      </span>
                    </div>
                    {pct > 0 && (
                      <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {tr("相关度 {0}%", pct)}
                      </span>
                    )}
                  </div>
                  {pct > 0 && (
                    <div className="h-1 w-full overflow-hidden rounded-full bg-[var(--u5-pill-track)]">
                      <div
                        className={`h-full rounded-full ${isConflict ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]"}`}
                        style={{ width: `${Math.max(4, pct)}%` }}
                      />
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      )}

      <details className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        <summary className="cursor-pointer hover:text-[var(--u5-ink-2)]">{tr("查看原始文件路径与编号")}</summary>
        <div className="u5-mono mt-1.5 flex flex-col gap-1 break-all">
          <span>{item.relativePath}</span>
          {item.applied_memory_id && <span>{tr("入库编号：{0}", item.applied_memory_id)}</span>}
        </div>
      </details>
    </div>
  );
}
