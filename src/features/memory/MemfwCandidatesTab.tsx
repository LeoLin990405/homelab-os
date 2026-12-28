import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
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
  onToggleConfirmApply,
  onPreview,
  onApply,
  onReject,
}: {
  item: MemfwCandidateItem;
  busyAction: string;
  previewData: Record<string, unknown> | null;
  confirmApply: boolean;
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

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--u5-hairline)] pb-3">
        <div className="flex min-w-0 flex-col gap-1">
          <div className="flex flex-wrap items-center gap-2">
            {humanTitle.kindLabel && (
              <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{humanTitle.kindLabel}</span>
            )}
            <h2
              title={humanTitle.raw || item.title}
              className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]"
            >
              {humanTitle.displayTitle}
            </h2>
            {isApplied && (
              <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
                {tr("已采纳入库")}
              </span>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>{humanizeCandidateCategory(item.category)}</span>
            {item.updatedAt && <span>· {fmtFullDate(item.updatedAt)}</span>}
            {typeof item.signalCount === "number" && (
              <span>· {item.signalCount > 0 ? tr("发现 {0} 条新线索", item.signalCount) : tr("无新增线索")}</span>
            )}
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={busyAction !== ""}
            onClick={onPreview}
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            {busyAction === "preview" ? tr("核对中…") : tr("核对全文")}
          </button>
          {canReject && (
            <button
              type="button"
              disabled={busyAction !== ""}
              onClick={onReject}
              className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]"
            >
              {busyAction === "reject" ? tr("归档中…") : tr("驳回归档")}
            </button>
          )}
          {canApply && !confirmApply && (
            <button
              type="button"
              disabled={busyAction !== ""}
              onClick={() => onToggleConfirmApply(true)}
              className="u5-btn u5-btn-primary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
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
                className="u5-btn u5-btn-primary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
              >
                {busyAction === "apply" ? tr("写入中…") : tr("确认写入记忆库")}
              </button>
              <button
                type="button"
                onClick={() => onToggleConfirmApply(false)}
                className="u5-btn u5-btn-secondary h-[28px] px-2 text-[length:var(--u5-fs-xs)]"
              >
                {tr("取消")}
              </button>
            </div>
          )}
        </div>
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
        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5 text-[length:var(--u5-fs-xs)]">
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
          <pre className="max-h-[280px] overflow-auto whitespace-pre-wrap break-words u5-mono text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink)]">
            {fullBody || tr("暂无正文预览，点击上方「核对全文」读取完整内容")}
          </pre>
        </div>
      </div>

      {(item.suggestions?.length ?? 0) > 0 && (
        <div className="flex flex-col gap-2">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            {tr("关联与可能冲突的旧记忆")} ({item.suggestions!.length})
          </span>
          <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            {item.suggestions!.slice(0, 6).map((s) => {
              const sHuman = humanizeMemoryTitle(s.title);
              return (
                <div key={`${s.memory_id}-${s.kind}`} className="flex items-center justify-between gap-2 py-2">
                  <div className="flex min-w-0 items-center gap-2">
                    <span
                      className={`u5-badge shrink-0 ${
                        s.kind === "conflicts"
                          ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
                      }`}
                    >
                      {humanizeSuggestionKind(s.kind)}
                    </span>
                    {sHuman.kindLabel && (
                      <span className="shrink-0 text-[var(--u5-ink-3)]">{sHuman.kindLabel}</span>
                    )}
                    <span title={s.title} className="truncate text-[var(--u5-ink)]">
                      {sHuman.displayTitle}
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      )}

      <details className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        <summary className="cursor-pointer hover:text-[var(--u5-ink-2)]">{tr("查看原始文件路径与编号")}</summary>
        <div className="mt-1.5 flex flex-col gap-1 u5-mono">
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
    <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2 text-[length:var(--u5-fs-xs)]">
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
  onToggleChecked,
  onSelect,
}: {
  category: CandidateCategory;
  items: MemfwCandidateItem[];
  loading: boolean;
  busy: boolean;
  selectedPath: string | null;
  checkedPaths: string[];
  onToggleChecked: (path: string) => void;
  onSelect: (path: string) => void;
}) {
  if (loading) {
    return <div className="py-6 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("正在加载候选列表…")}</div>;
  }
  if (items.length === 0) {
    return <div className="py-6 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("当前分类下没有候选记录")}</div>;
  }
  return (
    <div className="max-h-[540px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-y border-[var(--u5-hairline)]">
      {items.map((it) => {
        const active = it.relativePath === selectedPath;
        const checked = checkedPaths.includes(it.relativePath);
        const conflicts = (it.suggestions ?? []).filter((s) => s.kind === "conflicts").length;
        const itemTitle = humanizeMemoryTitle(it.title);
        return (
          <div
            key={it.relativePath}
            className={`flex items-start gap-2 px-3 py-2.5 transition-colors ${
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
              className="flex min-w-0 flex-1 flex-col gap-1 text-left"
            >
              <div className="flex items-center justify-between gap-2">
                <span
                  title={itemTitle.raw || it.title}
                  className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]"
                >
                  {itemTitle.displayTitle}
                </span>
                <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {fmtTime(it.updatedAt)}
                </span>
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
  const [category, setCategory] = useState<CandidateCategory>("remember");
  const [query, setQuery] = useState("");
  const [items, setItems] = useState<MemfwCandidateItem[]>([]);
  const [counts, setCounts] = useState({ remember: 0, nightly: 0, approved: 0, rejected: 0 });
  const [selectedPath, setSelectedPath] = useState<string | null>(null);
  const [checkedPaths, setCheckedPaths] = useState<string[]>([]);
  const [previewData, setPreviewData] = useState<Record<string, unknown> | null>(null);
  const [uiState, setUiState] = useState({
    loading: true,
    busy: "",
    err: "",
    notice: "",
    confirmApply: false,
    confirmBatch: false,
    progress: "",
  });

  const loadList = useCallback(
    (cat: CandidateCategory, q: string) => {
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
        .catch((e) => setUiState((s) => ({ ...s, err: e instanceof Error ? e.message : tr("读取候选列表失败") })))
        .finally(() =>
          setUiState((s) => ({ ...s, loading: false, confirmApply: false, confirmBatch: false, progress: "" })),
        );
    },
    [],
  );

  useEffect(() => {
    setCheckedPaths([]);
    loadList(category, query);
  }, [category, loadList]);

  const selected = items.find((it) => it.relativePath === selectedPath) ?? null;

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
      notice: "",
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
          progress: tr("正在提交批准第 {0}–{1} / {2} 条…", i + 1, Math.min(i + chunk.length, targets.length), targets.length),
        }));
        const res = await applyMemfwCandidatesBatch(chunk);
        appliedTotal += res.appliedCount ?? 0;
        alreadyTotal += res.alreadyAppliedCount ?? 0;
        for (const f of res.failed ?? []) {
          failedMsgs.push(f.error || f.relativePath);
        }
      }
      const parts = [tr("已批量批准 {0} 条进入「已采纳」队列（已同步至权威库）", appliedTotal)];
      if (alreadyTotal > 0) parts.push(tr("{0} 条已在已采纳队列中", alreadyTotal));
      if (failedMsgs.length > 0) parts.push(tr("{0} 条需人工复核", failedMsgs.length));
      parts.push(tr("后续整理、去重与写入权威库交由 AI 接手"));
      setCheckedPaths([]);
      setUiState((s) => ({
        ...s,
        busy: "",
        progress: "",
        notice: parts.join(" · "),
        err: failedMsgs.length > 0 ? failedMsgs.slice(0, 3).join("；") : "",
      }));
      loadList(category, query);
      onMutated();
    } catch (e) {
      setUiState((s) => ({
        ...s,
        busy: "",
        progress: "",
        err: e instanceof Error ? e.message : tr("批量采纳失败"),
      }));
    }
  };

  const handleBatchReject = async () => {
    if (checkedPaths.length === 0) return;
    setUiState((s) => ({ ...s, busy: "batch-reject", err: "", notice: "", confirmBatch: false }));
    try {
      const res = await rejectMemfwCandidate({ relativePaths: checkedPaths });
      const moved = res.moved ?? 0;
      setCheckedPaths([]);
      setUiState((s) => ({ ...s, busy: "", notice: tr("已批量无损归档 {0} 条候选（原文件保留可恢复）", moved) }));
      loadList(category, query);
      onMutated();
    } catch (e) {
      setUiState((s) => ({ ...s, busy: "", err: e instanceof Error ? e.message : tr("批量驳回失败") }));
    }
  };

  const handlePreview = async () => {
    if (!selected) return;
    setUiState((s) => ({ ...s, busy: "preview", err: "", notice: "" }));
    try {
      const res = await previewMemfwCandidate(selected.relativePath);
      setPreviewData(res);
    } catch (e) {
      setUiState((s) => ({ ...s, err: e instanceof Error ? e.message : tr("预检失败") }));
    } finally {
      setUiState((s) => ({ ...s, busy: "" }));
    }
  };

  const handleApply = async () => {
    if (!selected) return;
    setUiState((s) => ({ ...s, busy: "apply", err: "", notice: "" }));
    try {
      const res = await applyMemfwCandidate(selected.relativePath);
      const memId = typeof res.applied_memory_id === "string" ? res.applied_memory_id : "";
      setUiState((s) => ({
        ...s,
        busy: "",
        confirmApply: false,
        notice: memId ? tr("已写入权威记忆库（编号 {0}）", memId) : tr("已确认采纳入库"),
      }));
      loadList(category, query);
      onMutated();
    } catch (e) {
      setUiState((s) => ({ ...s, busy: "", err: e instanceof Error ? e.message : tr("采纳入库失败") }));
    }
  };

  const handleReject = async () => {
    if (!selected) return;
    setUiState((s) => ({ ...s, busy: "reject", err: "", notice: "" }));
    try {
      await rejectMemfwCandidate({ relativePath: selected.relativePath });
      setUiState((s) => ({ ...s, busy: "", notice: tr("已无损归档至已驳回目录，文件未删除") }));
      loadList(category, query);
      onMutated();
    } catch (e) {
      setUiState((s) => ({ ...s, busy: "", err: e instanceof Error ? e.message : tr("归档失败") }));
    }
  };

  const handleBulkEmptyNightly = async () => {
    setUiState((s) => ({ ...s, busy: "bulk", err: "", notice: "" }));
    try {
      const res = await rejectMemfwCandidate({ bulkEmptyNightly: true });
      const moved = typeof res.moved === "number" ? res.moved : 0;
      setUiState((s) => ({ ...s, busy: "", notice: tr("已归档 {0} 份 0 信号空白夜间摘要", moved) }));
      loadList(category, query);
      onMutated();
    } catch (e) {
      setUiState((s) => ({ ...s, busy: "", err: e instanceof Error ? e.message : tr("批量归档失败") }));
    }
  };

  const catTabs: Array<{ id: CandidateCategory; label: string; count: number }> = [
    { id: "remember", label: tr("待审记忆候选"), count: counts.remember },
    { id: "nightly", label: tr("夜间整理摘要"), count: counts.nightly },
    { id: "approved", label: tr("已采纳"), count: counts.approved },
    { id: "rejected", label: tr("已驳回"), count: counts.rejected },
  ];

  return (
    <section className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          {catTabs.map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => setCategory(t.id)}
              className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1.5 text-[length:var(--u5-fs-xs)] font-medium ${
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
              loadList(category, query);
            }}
          >
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={tr("筛选候选标题或正文…")}
              className="h-[30px] w-[190px] rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
            />
            <button type="submit" className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]">
              {tr("筛选")}
            </button>
          </form>
          {category === "nightly" && counts.nightly > 0 && (
            <button
              type="button"
              disabled={uiState.busy !== ""}
              onClick={() => void handleBulkEmptyNightly()}
              className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]"
            >
              {uiState.busy === "bulk" ? tr("归档中…") : tr("归档空白摘要")}
            </button>
          )}
        </div>
      </div>

      {uiState.err && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
          <span>{uiState.err}</span>
          <button
            type="button"
            onClick={() => loadList(category, query)}
            className="u5-btn u5-btn-secondary h-[24px] px-2 text-[length:var(--u5-fs-xs)]"
          >
            {tr("重试")}
          </button>
        </div>
      )}
      {uiState.notice && (
        <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-ok-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">
          {uiState.notice}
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

      <div className="grid grid-cols-1 gap-6 border-t border-[var(--u5-hairline)] pt-4 lg:grid-cols-12">
        <div className="flex flex-col gap-1 lg:col-span-5">
          <CandidateListColumn
            category={category}
            items={items}
            loading={uiState.loading}
            busy={uiState.busy !== ""}
            selectedPath={selected?.relativePath ?? null}
            checkedPaths={checkedPaths}
            onToggleChecked={toggleChecked}
            onSelect={(path) => {
              setSelectedPath(path);
              setPreviewData(null);
              setUiState((s) => ({ ...s, confirmApply: false, notice: "" }));
            }}
          />
        </div>

        <div className="lg:col-span-7 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-6">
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
            <div className="py-8 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("在左侧选择一条候选记录进行预检、采纳入库或归档驳回")}
            </div>
          )}
        </div>
      </div>
    </section>
  );
}
