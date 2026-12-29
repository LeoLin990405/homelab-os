import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { tr } from "../../i18n/index.ts";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import {
  MobileDrawer,
  MobileDrawerClose,
  MobileDrawerContent,
  MobileDrawerDescription,
  MobileDrawerTitle,
  ModernTooltip,
  notify,
} from "../../components/ui/RadixPrimitives";
import {
  humanizeCandidateCategory,
  humanizeMemoryTag,
  humanizeMemoryTitle,
  humanizeSuggestionKind,
  summarizeCandidateBody,
} from "../../semantic/index.ts";
import {
  applyMemfwCandidate,
  applyMemfwCandidatesBatch,
  fetchMemfwCandidates,
  previewMemfwCandidate,
  rejectMemfwCandidate,
  type CandidateCategory,
  type MemfwCandidateItem,
} from "./memfwApi";

function subscribeBelowLg(onChange: () => void) {
  if (typeof window === "undefined") return () => {};
  const mq = window.matchMedia("(min-width: 64rem)");
  mq.addEventListener("change", onChange);
  return () => mq.removeEventListener("change", onChange);
}

function useBelowLg(): boolean {
  return useSyncExternalStore(
    subscribeBelowLg,
    () => (typeof window !== "undefined" ? !window.matchMedia("(min-width: 64rem)").matches : false),
    () => false,
  );
}

function fmtTime(ms?: number): string {
  if (!ms) return "";
  return new Date(ms).toLocaleDateString([], { month: "2-digit", day: "2-digit" });
}

function fmtFullDate(ms?: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

function CandidateDetailPane({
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
            <MobileDrawerDescription className="flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {metaParts.join(" · ")}
            </MobileDrawerDescription>
          ) : (
            <div className="flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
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
              <span className="shrink-0 text-[var(--u5-ink-3)]">{b.label}：</span>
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
            } overflow-auto whitespace-pre-wrap break-words u5-mono text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink)]`}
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
              return (
                <div
                  key={`${s.memory_id}-${s.kind}`}
                  className={`flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border px-3 py-2.5 text-[length:var(--u5-fs-xs)] ${
                    isConflict
                      ? "border-[var(--u5-warn-soft)] bg-[var(--u5-warn-soft)]"
                      : "border-[var(--u5-hairline)] bg-[var(--u5-canvas)]"
                  }`}
                >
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
                  {typeof s.score === "number" && s.score > 0 && (
                    <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {tr("相关度 {0}%", Math.min(100, Math.round(s.score * 100)))}
                    </span>
                  )}
                </div>
              );
            })}
          </div>
        </div>
      )}

      <details className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        <summary className="cursor-pointer hover:text-[var(--u5-ink-2)]">{tr("查看原始文件路径与编号")}</summary>
        <div className="mt-1.5 flex flex-col gap-1 u5-mono break-all">
          <span>{item.relativePath}</span>
          {item.applied_memory_id && <span>{tr("入库编号：{0}", item.applied_memory_id)}</span>}
        </div>
      </details>
    </div>
  );
}

function CandidateBatchBar({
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
    <div className="u5-precision-card !px-3.5 !py-2.5 flex flex-wrap items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
      <label className="flex cursor-pointer items-center gap-2 text-[var(--u5-ink-2)]">
        <input
          type="checkbox"
          checked={allChecked}
          disabled={busy}
          onChange={onToggleSelectAll}
          className="h-3.5 w-3.5 accent-[var(--u5-blue)]"
        />
        <span>
          {checkedCount > 0
            ? tr("已勾选 {0} / {1} 条", checkedCount, totalCount)
            : tr("全选当前 {0} 条待审记忆", totalCount)}
        </span>
      </label>

      <div className="flex flex-wrap items-center gap-2">
        {progress && <span className="text-[var(--u5-blue)]">{progress}</span>}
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

function CandidateListColumn({
  category,
  items,
  loading,
  busy,
  selectedPath,
  checkedPaths,
  useDrawer,
  onToggleChecked,
  onSelect,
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
}) {
  if (loading) {
    return (
      <div className="divide-y divide-[var(--u5-hairline)]" aria-busy="true" aria-label={tr("正在加载候选列表")}>
        {[0, 1, 2, 3].map((idx) => (
          <div key={idx} className="flex flex-col gap-2 px-4 py-3.5">
            <div className="flex items-center justify-between gap-3">
              <span className="u5-skel-line w-3/5" />
              <span className="u5-skel-line w-10" />
            </div>
            <div className="flex items-center gap-2">
              <span className="u5-skel-line w-16" />
              <span className="u5-skel-line w-20" />
            </div>
          </div>
        ))}
      </div>
    );
  }
  if (items.length === 0) {
    return (
      <div className="px-4 py-10 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        {tr("当前分类下没有候选记录")}
      </div>
    );
  }
  return (
    <div className="max-h-[560px] divide-y divide-[var(--u5-hairline)] overflow-y-auto">
      {items.map((it) => {
        const active = !useDrawer && it.relativePath === selectedPath;
        const checked = checkedPaths.includes(it.relativePath);
        const conflicts = (it.suggestions ?? []).filter((s) => s.kind === "conflicts").length;
        const itemTitle = humanizeMemoryTitle(it.title);
        return (
          <div
            key={it.relativePath}
            className={`flex items-start gap-2.5 px-3.5 py-3 transition-colors ${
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

export function MemfwCandidatesTab({ onMutated }: { onMutated: () => void }) {
  const isCompact = useCompactLayout();
  const isBelowLg = useBelowLg();
  const useDrawer = isCompact || isBelowLg;

  const [category, setCategory] = useState<CandidateCategory>("remember");
  const [query, setQuery] = useState("");
  const queryRef = useRef("");
  const [items, setItems] = useState<MemfwCandidateItem[]>([]);
  const [counts, setCounts] = useState({ remember: 0, nightly: 0, approved: 0, rejected: 0 });
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [checkedPaths, setCheckedPaths] = useState<string[]>([]);
  const [previewData, setPreviewData] = useState<Record<string, unknown> | null>(null);
  const [uiState, setUiState] = useState({
    loading: true,
    busy: "",
    err: "",
    confirmApply: false,
    confirmBatch: false,
    progress: "",
  });

  const loadList = useCallback((cat: CandidateCategory, q: string) => {
    setUiState((s) => ({ ...s, loading: true, err: "" }));
    fetchMemfwCandidates({ category: cat, query: q, limit: 60 })
      .then((res) => {
        const next = res.items ?? [];
        setItems(next);
        if (res.counts) setCounts(res.counts);
        setCheckedPaths((prev) => prev.filter((p) => next.some((it) => it.relativePath === p)));
        setSelectedPath((prev) =>
          prev && next.some((it) => it.relativePath === prev) ? prev : (next[0]?.relativePath ?? null),
        );
        setPreviewData(null);
      })
      .catch((e) => {
        const msg = e instanceof Error ? e.message : tr("读取候选列表失败");
        setUiState((s) => ({ ...s, err: msg }));
        notify.error(msg);
      })
      .finally(() =>
        setUiState((s) => ({ ...s, loading: false, confirmApply: false, confirmBatch: false, progress: "" })),
      );
  }, []);

  useEffect(() => {
    setCheckedPaths([]);
    setDrawerOpen(false);
    loadList(category, queryRef.current);
  }, [category, loadList]);

  const selected = items.find((it) => it.relativePath === selectedPath) ?? null;

  const handleQueryChange = (nextVal: string) => {
    queryRef.current = nextVal;
    setQuery(nextVal);
  };

  const toggleChecked = (path: string) => {
    setCheckedPaths((prev) => (prev.includes(path) ? prev.filter((p) => p !== path) : [...prev, path]));
  };

  const toggleSelectAll = () => {
    if (checkedPaths.length === items.length) {
      setCheckedPaths([]);
    } else {
      setCheckedPaths(items.map((it) => it.relativePath));
    }
  };

  const handleBatchApply = async (applyAll: boolean) => {
    const targets = applyAll ? items.map((it) => it.relativePath) : checkedPaths;
    if (targets.length === 0) return;
    setUiState((s) => ({
      ...s,
      busy: "batch-apply",
      err: "",
      confirmBatch: false,
      progress: tr("正在批量写入 0 / {0} 条…", targets.length),
    }));
    let appliedTotal = 0;
    let alreadyTotal = 0;
    const failedMsgs: string[] = [];
    const chunkSize = 20;
    try {
      for (let i = 0; i < targets.length; i += chunkSize) {
        const chunk = targets.slice(i, i + chunkSize);
        setUiState((s) => ({
          ...s,
          progress: tr(
            "正在提交批准第 {0}–{1} / {2} 条…",
            i + 1,
            Math.min(i + chunk.length, targets.length),
            targets.length,
          ),
        }));
        const res = await applyMemfwCandidatesBatch(chunk);
        appliedTotal += res.appliedCount ?? 0;
        alreadyTotal += res.alreadyAppliedCount ?? 0;
        for (const f of res.failed ?? []) {
          failedMsgs.push(f.error || f.relativePath);
        }
      }
      const parts = [tr("已批量批准 {0} 条进入「已采纳」队列", appliedTotal)];
      if (alreadyTotal > 0) parts.push(tr("{0} 条已在已采纳队列中", alreadyTotal));
      if (failedMsgs.length > 0) parts.push(tr("{0} 条需人工复核", failedMsgs.length));
      setCheckedPaths([]);
      setDrawerOpen(false);
      setUiState((s) => ({
        ...s,
        busy: "",
        progress: "",
        err: failedMsgs.length > 0 ? failedMsgs.slice(0, 3).join("；") : "",
      }));
      if (failedMsgs.length > 0 && appliedTotal === 0) {
        notify.error(failedMsgs[0] || tr("批量采纳失败"));
      } else {
        notify.success(parts.join(" · "));
      }
      loadList(category, queryRef.current);
      onMutated();
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("批量采纳失败");
      setUiState((s) => ({
        ...s,
        busy: "",
        progress: "",
        err: msg,
      }));
      notify.error(msg);
    }
  };

  const handleBatchReject = async () => {
    if (checkedPaths.length === 0) return;
    setUiState((s) => ({ ...s, busy: "batch-reject", err: "", confirmBatch: false }));
    try {
      const res = await rejectMemfwCandidate({ relativePaths: checkedPaths });
      const moved = res.moved ?? 0;
      setCheckedPaths([]);
      setDrawerOpen(false);
      setUiState((s) => ({ ...s, busy: "" }));
      notify.success(tr("已批量无损归档 {0} 条候选（原文件保留可恢复）", moved));
      loadList(category, queryRef.current);
      onMutated();
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("批量驳回失败");
      setUiState((s) => ({ ...s, busy: "", err: msg }));
      notify.error(msg);
    }
  };

  const handlePreview = async () => {
    if (!selected) return;
    setUiState((s) => ({ ...s, busy: "preview", err: "" }));
    try {
      const res = await previewMemfwCandidate(selected.relativePath);
      setPreviewData(res);
      notify.success(tr("已加载最新全文内容"));
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("读取全文失败");
      setUiState((s) => ({ ...s, err: msg }));
      notify.error(msg);
    } finally {
      setUiState((s) => ({ ...s, busy: "" }));
    }
  };

  const handleApply = async () => {
    if (!selected) return;
    setUiState((s) => ({ ...s, busy: "apply", err: "" }));
    try {
      const res = await applyMemfwCandidate(selected.relativePath);
      const memId = typeof res.applied_memory_id === "string" ? res.applied_memory_id : "";
      setUiState((s) => ({
        ...s,
        busy: "",
        confirmApply: false,
      }));
      setDrawerOpen(false);
      notify.success(memId ? tr("已写入权威记忆库（编号 {0}）", memId) : tr("已确认采纳入库"));
      loadList(category, queryRef.current);
      onMutated();
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("采纳入库失败");
      setUiState((s) => ({ ...s, busy: "", err: msg }));
      notify.error(msg);
    }
  };

  const handleReject = async () => {
    if (!selected) return;
    setUiState((s) => ({ ...s, busy: "reject", err: "" }));
    try {
      await rejectMemfwCandidate({ relativePath: selected.relativePath });
      setUiState((s) => ({ ...s, busy: "" }));
      setDrawerOpen(false);
      notify.success(tr("已无损归档至已驳回目录，原文件未删除"));
      loadList(category, queryRef.current);
      onMutated();
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("归档驳回失败");
      setUiState((s) => ({ ...s, busy: "", err: msg }));
      notify.error(msg);
    }
  };

  const handleBulkEmptyNightly = async () => {
    setUiState((s) => ({ ...s, busy: "bulk", err: "" }));
    try {
      const res = await rejectMemfwCandidate({ bulkEmptyNightly: true });
      const moved = typeof res.moved === "number" ? res.moved : 0;
      setUiState((s) => ({ ...s, busy: "" }));
      notify.success(tr("已归档 {0} 份无新线索的空白夜间摘要", moved));
      loadList(category, queryRef.current);
      onMutated();
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("批量归档失败");
      setUiState((s) => ({ ...s, busy: "", err: msg }));
      notify.error(msg);
    }
  };

  const catTabs: Array<{ id: CandidateCategory; label: string; count: number }> = [
    { id: "remember", label: tr("待审记忆候选"), count: counts.remember },
    { id: "nightly", label: tr("夜间整理摘要"), count: counts.nightly },
    { id: "approved", label: tr("已采纳"), count: counts.approved },
    { id: "rejected", label: tr("已驳回"), count: counts.rejected },
  ];

  const activeCategoryLabel = catTabs.find((t) => t.id === category)?.label ?? tr("候选列表");

  return (
    <section className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-1.5">
          {catTabs.map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => setCategory(t.id)}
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
              loadList(category, queryRef.current);
            }}
          >
            <input
              type="search"
              value={query}
              onChange={(e) => handleQueryChange(e.target.value)}
              placeholder={tr("筛选候选标题或正文…")}
              className="h-[30px] w-[190px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
            />
            <button type="submit" className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]">
              {tr("筛选")}
            </button>
          </form>
          {category === "nightly" && counts.nightly > 0 && (
            <ModernTooltip content={tr("一键归档所有无新线索的空白夜间摘要，原文件保留")} side="bottom">
              <button
                type="button"
                disabled={uiState.busy !== ""}
                onClick={() => void handleBulkEmptyNightly()}
                className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]"
              >
                {uiState.busy === "bulk" ? tr("归档中…") : tr("归档空白摘要")}
              </button>
            </ModernTooltip>
          )}
        </div>
      </div>

      {uiState.err && (
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-bad-soft)] bg-[var(--u5-bad-soft)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]"
        >
          <span>{uiState.err}</span>
          <button
            type="button"
            onClick={() => loadList(category, queryRef.current)}
            className="u5-btn u5-btn-secondary h-[24px] px-2 text-[length:var(--u5-fs-xs)]"
          >
            {tr("重试")}
          </button>
        </div>
      )}

      {category === "remember" && !uiState.loading && items.length > 0 && (
        <CandidateBatchBar
          totalCount={items.length}
          checkedCount={checkedPaths.length}
          busy={uiState.busy !== ""}
          progress={uiState.progress}
          confirmBatch={uiState.confirmBatch}
          onToggleSelectAll={toggleSelectAll}
          onToggleConfirmBatch={(v) => setUiState((s) => ({ ...s, confirmBatch: v }))}
          onBatchApply={(applyAll) => void handleBatchApply(applyAll)}
          onBatchReject={() => void handleBatchReject()}
        />
      )}

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-12">
        <div className="u5-precision-card !p-0 flex flex-col overflow-hidden lg:col-span-5">
          <div className="flex items-center justify-between gap-2 border-b border-[var(--u5-hairline)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)]">
            <span className="font-medium text-[var(--u5-ink)]">{activeCategoryLabel}</span>
            <span className="text-[var(--u5-ink-3)]">
              {useDrawer ? tr("共 {0} 条 · 点按审阅", items.length) : tr("共 {0} 条", items.length)}
            </span>
          </div>
          <CandidateListColumn
            category={category}
            items={items}
            loading={uiState.loading}
            busy={uiState.busy !== ""}
            selectedPath={selected?.relativePath ?? null}
            checkedPaths={checkedPaths}
            useDrawer={useDrawer}
            onToggleChecked={toggleChecked}
            onSelect={(path) => {
              setSelectedPath(path);
              setPreviewData(null);
              setUiState((s) => ({ ...s, confirmApply: false }));
              if (useDrawer) setDrawerOpen(true);
            }}
          />
        </div>

        <div className="u5-precision-card hidden min-h-[420px] lg:col-span-7 lg:block">
          {selected ? (
            <CandidateDetailPane
              item={selected}
              busyAction={uiState.busy}
              previewData={previewData}
              confirmApply={uiState.confirmApply}
              onToggleConfirmApply={(v) => setUiState((s) => ({ ...s, confirmApply: v }))}
              onPreview={() => void handlePreview()}
              onApply={() => void handleApply()}
              onReject={() => void handleReject()}
            />
          ) : (
            <div className="flex h-full min-h-[340px] items-center justify-center text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("在左侧选择一条候选记录进行全文核对、采纳入库或驳回归档")}
            </div>
          )}
        </div>
      </div>

      <MobileDrawer
        open={useDrawer && drawerOpen && Boolean(selected)}
        onOpenChange={(open) => {
          setDrawerOpen(open);
          if (!open) setUiState((s) => ({ ...s, confirmApply: false }));
        }}
      >
        <MobileDrawerContent>
          {selected && (
            <CandidateDetailPane
              item={selected}
              busyAction={uiState.busy}
              previewData={previewData}
              confirmApply={uiState.confirmApply}
              inDrawer
              onToggleConfirmApply={(v) => setUiState((s) => ({ ...s, confirmApply: v }))}
              onPreview={() => void handlePreview()}
              onApply={() => void handleApply()}
              onReject={() => void handleReject()}
            />
          )}
        </MobileDrawerContent>
      </MobileDrawer>
    </section>
  );
}
