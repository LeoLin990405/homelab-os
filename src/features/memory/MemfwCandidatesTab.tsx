import { useCallback, useEffect, useRef, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { ActionEmptyState, InstrumentPanel } from "../../components/v5/UniFiPrimitives";
import { MobileDrawer, MobileDrawerContent, notify } from "../../components/ui/RadixPrimitives";
import {
  applyMemfwCandidate,
  applyMemfwCandidatesBatch,
  fetchMemfwCandidates,
  previewMemfwCandidate,
  rejectMemfwCandidate,
  type CandidateCategory,
  type MemfwCandidateItem,
} from "./memfwApi";
import { runChunkedBatchApply, useBelowLg } from "./memfwUiHelpers";
import { MemfwCandidateDetailPane } from "./MemfwCandidateDetailPane";
import { CandidateBatchBar, CandidateListColumn, CandidateToolbar } from "./MemfwCandidateListColumn";

interface CandidateListState {
  items: MemfwCandidateItem[];
  counts: { remember: number; nightly: number; approved: number; rejected: number };
  selectedPath: string | null;
  checkedPaths: string[];
  previewData: Record<string, unknown> | null;
}

export function MemfwCandidatesTab({
  onMutated,
  overviewCounts,
  forcedCategory,
  onCategorySync,
}: {
  onMutated: () => void;
  overviewCounts?: { remember: number; nightly: number; approved: number; rejected: number };
  forcedCategory?: CandidateCategory | null;
  onCategorySync?: (cat: CandidateCategory) => void;
}) {
  const isCompact = useCompactLayout();
  const isBelowLg = useBelowLg();
  const useDrawer = isCompact || isBelowLg;

  const [category, setCategory] = useState<CandidateCategory>("remember");
  const [query, setQuery] = useState("");
  const queryRef = useRef("");
  const [listState, setListState] = useState<CandidateListState>({
    items: [],
    counts: { remember: 0, nightly: 0, approved: 0, rejected: 0 },
    selectedPath: null,
    checkedPaths: [],
    previewData: null,
  });
  const [drawerOpen, setDrawerOpen] = useState(false);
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
        setListState((prev) => ({
          items: next,
          counts: res.counts ?? prev.counts,
          checkedPaths: prev.checkedPaths.filter((p) => next.some((it) => it.relativePath === p)),
          selectedPath:
            prev.selectedPath && next.some((it) => it.relativePath === prev.selectedPath)
              ? prev.selectedPath
              : (next[0]?.relativePath ?? null),
          previewData: null,
        }));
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
    if (forcedCategory && forcedCategory !== category) {
      setCategory(forcedCategory);
    }
  }, [forcedCategory, category]);

  useEffect(() => {
    setListState((prev) => ({ ...prev, checkedPaths: [] }));
    setDrawerOpen(false);
    loadList(category, queryRef.current);
  }, [category, loadList]);

  const { items, counts: loadedCounts, selectedPath, checkedPaths, previewData } = listState;
  const loadedTotal = loadedCounts.remember + loadedCounts.nightly + loadedCounts.approved + loadedCounts.rejected;
  const counts = loadedTotal > 0 || !overviewCounts ? loadedCounts : overviewCounts;
  const selected = items.find((it) => it.relativePath === selectedPath) ?? null;

  const handleQueryChange = (nextVal: string) => {
    queryRef.current = nextVal;
    setQuery(nextVal);
  };

  const toggleChecked = (path: string) => {
    setListState((prev) => ({
      ...prev,
      checkedPaths: prev.checkedPaths.includes(path)
        ? prev.checkedPaths.filter((p) => p !== path)
        : [...prev.checkedPaths, path],
    }));
  };

  const toggleSelectAll = () => {
    setListState((prev) => ({
      ...prev,
      checkedPaths:
        prev.checkedPaths.length === prev.items.length ? [] : prev.items.map((it) => it.relativePath),
    }));
  };

  const handleBatchApply = async (applyAll: boolean) => {
    const targets = applyAll ? items.map((it) => it.relativePath) : checkedPaths;
    if (targets.length === 0) return;
    setUiState((s) => ({ ...s, busy: "batch-apply", err: "", confirmBatch: false, progress: tr("正在批量写入 0 / {0} 条…", targets.length) }));
    try {
      const { appliedTotal, alreadyTotal, failedMsgs } = await runChunkedBatchApply(
        targets,
        applyMemfwCandidatesBatch,
        (start, end, total) => setUiState((s) => ({ ...s, progress: tr("正在提交批准第 {0}–{1} / {2} 条…", start, end, total) })),
      );
      const parts = [tr("已批量批准 {0} 条进入「已采纳」队列", appliedTotal)];
      if (alreadyTotal > 0) parts.push(tr("{0} 条已在已采纳队列中", alreadyTotal));
      if (failedMsgs.length > 0) parts.push(tr("{0} 条需人工复核", failedMsgs.length));
      setListState((prev) => ({ ...prev, checkedPaths: [] }));
      setDrawerOpen(false);
      setUiState((s) => ({ ...s, busy: "", progress: "", err: failedMsgs.length > 0 ? failedMsgs.slice(0, 3).join("; ") : "" }));
      if (failedMsgs.length > 0 && appliedTotal === 0) notify.error(failedMsgs[0] || tr("批量采纳失败"));
      else notify.success(parts.join(" · "));
      loadList(category, queryRef.current);
      onMutated();
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("批量采纳失败");
      setUiState((s) => ({ ...s, busy: "", progress: "", err: msg }));
      notify.error(msg);
    }
  };

  const runSimpleAction = async (
    busyKey: string,
    fn: () => Promise<string>,
    fallbackErr: string,
    reload = true,
  ) => {
    setUiState((s) => ({ ...s, busy: busyKey, err: "", confirmBatch: false }));
    try {
      const okMsg = await fn();
      setUiState((s) => ({ ...s, busy: "", confirmApply: false }));
      if (reload) {
        setDrawerOpen(false);
        loadList(category, queryRef.current);
        onMutated();
      }
      notify.success(okMsg);
    } catch (e) {
      const msg = e instanceof Error ? e.message : fallbackErr;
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
  const detailProps = selected
    ? {
        item: selected,
        busyAction: uiState.busy,
        previewData,
        confirmApply: uiState.confirmApply,
        onToggleConfirmApply: (v: boolean) => setUiState((s) => ({ ...s, confirmApply: v })),
        onPreview: () =>
          void runSimpleAction(
            "preview",
            async () => {
              const res = await previewMemfwCandidate(selected.relativePath);
              setListState((prev) => ({ ...prev, previewData: res }));
              return tr("已加载最新全文内容");
            },
            tr("读取全文失败"),
            false,
          ),
        onApply: () =>
          void runSimpleAction(
            "apply",
            async () => {
              const res = await applyMemfwCandidate(selected.relativePath);
              const memId = typeof res.applied_memory_id === "string" ? res.applied_memory_id : "";
              return memId ? tr("已写入权威记忆库（编号 {0}）", memId) : tr("已确认采纳入库");
            },
            tr("采纳入库失败"),
          ),
        onReject: () =>
          void runSimpleAction(
            "reject",
            async () => {
              await rejectMemfwCandidate({ relativePath: selected.relativePath });
              return tr("已无损归档至已驳回目录，原文件未删除");
            },
            tr("归档驳回失败"),
          ),
      }
    : null;

  return (
    <section className="flex flex-col gap-4">
      <CandidateToolbar
        category={category}
        catTabs={catTabs}
        query={query}
        busy={uiState.busy}
        nightlyCount={counts.nightly}
        onCategoryChange={(next) => {
          setCategory(next);
          onCategorySync?.(next);
        }}
        onQueryChange={handleQueryChange}
        onSearchSubmit={() => loadList(category, queryRef.current)}
        onBulkEmptyNightly={() =>
          void runSimpleAction(
            "bulk",
            async () => {
              const res = await rejectMemfwCandidate({ bulkEmptyNightly: true });
              return tr("已归档 {0} 份无新线索的空白夜间摘要", typeof res.moved === "number" ? res.moved : 0);
            },
            tr("批量归档失败"),
          )
        }
      />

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
          onBatchReject={() =>
            void runSimpleAction(
              "batch-reject",
              async () => {
                const res = await rejectMemfwCandidate({ relativePaths: checkedPaths });
                setListState((prev) => ({ ...prev, checkedPaths: [] }));
                return tr("已批量无损归档 {0} 条候选（原文件保留可恢复）", res.moved ?? 0);
              },
              tr("批量驳回失败"),
            )
          }
        />
      )}

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-12">
        <InstrumentPanel
          variant="cell"
          title={activeCategoryLabel}
          badge={useDrawer ? tr("共 {0} 条 · 点按审阅", items.length) : tr("共 {0} 条", items.length)}
          className="lg:col-span-5"
        >
          <CandidateListColumn
            category={category}
            items={items}
            loading={uiState.loading}
            busy={uiState.busy !== ""}
            selectedPath={selected?.relativePath ?? null}
            checkedPaths={checkedPaths}
            useDrawer={useDrawer}
            onToggleChecked={toggleChecked}
            onClearQuery={
              query
                ? () => {
                    handleQueryChange("");
                    loadList(category, "");
                  }
                : undefined
            }
            onSelect={(path) => {
              setListState((prev) => ({ ...prev, selectedPath: path, previewData: null }));
              setUiState((s) => ({ ...s, confirmApply: false }));
              if (useDrawer) setDrawerOpen(true);
            }}
          />
        </InstrumentPanel>

        <InstrumentPanel
          variant="cell"
          title={tr("候选全文核对与审阅")}
          className="hidden min-h-[420px] lg:col-span-7 lg:flex"
        >
          {detailProps ? (
            <MemfwCandidateDetailPane {...detailProps} />
          ) : (
            <div className="flex h-full min-h-[340px] items-center justify-center">
              <ActionEmptyState
                title={tr("尚未选择候选记录")}
                detail={tr("在左侧选择一条候选记录进行全文核对、采纳入库或驳回归档")}
              />
            </div>
          )}
        </InstrumentPanel>
      </div>

      <MobileDrawer
        open={useDrawer && drawerOpen && Boolean(detailProps)}
        onOpenChange={(open) => {
          setDrawerOpen(open);
          if (!open) setUiState((s) => ({ ...s, confirmApply: false }));
        }}
      >
        <MobileDrawerContent>
          {detailProps && <MemfwCandidateDetailPane {...detailProps} inDrawer />}
        </MobileDrawerContent>
      </MobileDrawer>
    </section>
  );
}
