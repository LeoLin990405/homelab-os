import { tr } from "../../i18n/index.ts";
import { ActionEmptyState, InstrumentSkeleton } from "../../components/v5/UniFiPrimitives";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import { humanizeMemoryTag, humanizeMemoryTitle } from "../../semantic/index.ts";
import type { CandidateCategory, MemfwCandidateItem } from "./memfwApi";
import { fmtTime } from "./memfwUiHelpers";

export function CandidateToolbar({
  category,
  catTabs,
  query,
  busy,
  nightlyCount,
  onCategoryChange,
  onQueryChange,
  onSearchSubmit,
  onBulkEmptyNightly,
}: {
  category: CandidateCategory;
  catTabs: Array<{ id: CandidateCategory; label: string; count: number }>;
  query: string;
  busy: string;
  nightlyCount: number;
  onCategoryChange: (cat: CandidateCategory) => void;
  onQueryChange: (val: string) => void;
  onSearchSubmit: () => void;
  onBulkEmptyNightly: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-2.5">
      <div className="flex flex-wrap items-center gap-1.5">
        {catTabs.map((t) => (
          <button
            key={t.id}
            type="button"
            onClick={() => onCategoryChange(t.id)}
            className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1.5 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
              category === t.id
                ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
            }`}
          >
            {t.label} <span className="u5-mono ml-1 opacity-75">{t.count}</span>
          </button>
        ))}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <form
          className="flex items-center gap-1.5"
          onSubmit={(e) => {
            e.preventDefault();
            onSearchSubmit();
          }}
        >
          <input
            type="search"
            value={query}
            onChange={(e) => onQueryChange(e.target.value)}
            placeholder={tr("筛选候选标题或正文…")}
            className="h-[30px] w-[190px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
          />
          <button type="submit" className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]">
            {tr("筛选")}
          </button>
        </form>
        {category === "nightly" && nightlyCount > 0 && (
          <ModernTooltip content={tr("一键归档所有无新线索的空白夜间摘要，原文件保留")} side="bottom">
            <button
              type="button"
              disabled={busy !== ""}
              onClick={onBulkEmptyNightly}
              className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]"
            >
              {busy === "bulk" ? tr("归档中…") : tr("归档空白摘要")}
            </button>
          </ModernTooltip>
        )}
      </div>
    </div>
  );
}

export function CandidateBatchBar({
  totalCount,
  checkedCount,
  busy,
  progress,
  confirmBatch,
  onToggleSelectAll,
  onToggleConfirmBatch,
  onBatchApply,
  onBatchReject,
}: {
  totalCount: number;
  checkedCount: number;
  busy: boolean;
  progress: string;
  confirmBatch: boolean;
  onToggleSelectAll: () => void;
  onToggleConfirmBatch: (v: boolean) => void;
  onBatchApply: (applyAll: boolean) => void;
  onBatchReject: () => void;
}) {
  if (totalCount === 0) return null;
  const targetCount = checkedCount > 0 ? checkedCount : totalCount;
  const allChecked = checkedCount === totalCount && totalCount > 0;

  return (
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] shadow-[var(--u5-shadow-card)]">
      <label className="flex cursor-pointer items-center gap-2 text-[var(--u5-ink-2)]">
        <input
          type="checkbox"
          checked={allChecked}
          disabled={busy}
          onChange={onToggleSelectAll}
          className="h-3.5 w-3.5 accent-[var(--u5-blue)]"
        />
        <span className="u5-mono">
          {checkedCount > 0
            ? tr("已勾选 {0} / {1} 条", checkedCount, totalCount)
            : tr("全选当前 {0} 条待审记忆", totalCount)}
        </span>
      </label>

      <div className="flex flex-wrap items-center gap-2">
        {progress && <span className="u5-mono text-[var(--u5-blue)]">{progress}</span>}
        {checkedCount > 0 && !confirmBatch && (
          <button
            type="button"
            disabled={busy}
            onClick={onBatchReject}
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]"
          >
            {tr("批量驳回 ({0})", checkedCount)}
          </button>
        )}
        {!confirmBatch ? (
          <button
            type="button"
            disabled={busy}
            onClick={() => onToggleConfirmBatch(true)}
            className="u5-btn u5-btn-primary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
          >
            {checkedCount > 0
              ? tr("批量采纳已选 ({0})", checkedCount)
              : tr("一键全部采纳 ({0})", totalCount)}
          </button>
        ) : (
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              disabled={busy}
              onClick={() => onBatchApply(checkedCount === 0)}
              className="u5-btn u5-btn-primary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
            >
              {busy ? tr("批量写入中…") : tr("确认批量写入 {0} 条", targetCount)}
            </button>
            <button
              type="button"
              disabled={busy}
              onClick={() => onToggleConfirmBatch(false)}
              className="u5-btn u5-btn-secondary h-[28px] px-2 text-[length:var(--u5-fs-xs)]"
            >
              {tr("取消")}
            </button>
          </div>
        )}
      </div>
    </div>
  );
}

export function CandidateListColumn({
  category,
  items,
  loading,
  busy,
  selectedPath,
  checkedPaths,
  useDrawer,
  onToggleChecked,
  onSelect,
  onClearQuery,
}: {
  category: CandidateCategory;
  items: MemfwCandidateItem[];
  loading: boolean;
  busy: boolean;
  selectedPath: string | null;
  checkedPaths: string[];
  useDrawer: boolean;
  onToggleChecked: (path: string) => void;
  onSelect: (path: string) => void;
  onClearQuery?: () => void;
}) {
  if (loading) {
    return <InstrumentSkeleton lines={5} minHeightClass="min-h-[220px]" />;
  }
  if (items.length === 0) {
    return (
      <ActionEmptyState
        title={tr("当前分类下没有候选记录")}
        detail={tr("可切换其他分类或清空关键词重新查看候选队列。")}
        actionLabel={onClearQuery ? tr("清空筛选") : undefined}
        onAction={onClearQuery}
      />
    );
  }
  return (
    <div className="max-h-[560px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)]">
      {items.map((it) => {
        const active = !useDrawer && it.relativePath === selectedPath;
        const checked = checkedPaths.includes(it.relativePath);
        const conflicts = (it.suggestions ?? []).filter((s) => s.kind === "conflicts").length;
        const itemTitle = humanizeMemoryTitle(it.title);
        return (
          <div
            key={it.relativePath}
            className={`flex items-start gap-2.5 px-2.5 py-3 transition-colors ${
              active ? "bg-[var(--u5-selected)]" : "hover:bg-[var(--u5-hover)]"
            }`}
          >
            {category === "remember" && (
              <input
                type="checkbox"
                checked={checked}
                disabled={busy}
                onChange={() => onToggleChecked(it.relativePath)}
                aria-label={tr("勾选 {0}", itemTitle.displayTitle)}
                className="mt-0.5 h-3.5 w-3.5 shrink-0 accent-[var(--u5-blue)]"
              />
            )}
            <button
              type="button"
              onClick={() => onSelect(it.relativePath)}
              className="flex min-w-0 flex-1 flex-col gap-1.5 text-left"
            >
              <div className="flex items-center justify-between gap-2">
                <span
                  title={itemTitle.raw || it.title}
                  className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]"
                >
                  {itemTitle.displayTitle}
                </span>
                <div className="flex shrink-0 items-center gap-1.5">
                  <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {fmtTime(it.updatedAt)}
                  </span>
                  {useDrawer && (
                    <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]" aria-hidden="true">
                      ›
                    </span>
                  )}
                </div>
              </div>
              <div className="flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {conflicts > 0 && (
                  <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
                    {tr("{0} 条可能冲突", conflicts)}
                  </span>
                )}
                {typeof it.signalCount === "number" && (
                  <span
                    className={`u5-badge ${
                      it.signalCount > 0
                        ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                        : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                    }`}
                  >
                    {it.signalCount > 0 ? tr("{0} 条新线索", it.signalCount) : tr("无新增线索")}
                  </span>
                )}
                {(it.tags ?? []).slice(0, 2).map((tag) => (
                  <span key={tag} title={tag} className="truncate">
                    {humanizeMemoryTag(tag)}
                  </span>
                ))}
              </div>
            </button>
          </div>
        );
      })}
    </div>
  );
}
