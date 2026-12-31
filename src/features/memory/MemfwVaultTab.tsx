import { useCallback, useEffect, useRef, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { InstrumentPanel } from "../../components/v5/UniFiPrimitives";
import { MobileDrawer, MobileDrawerContent, notify } from "../../components/ui/RadixPrimitives";
import { humanizeMemoryLayer } from "../../semantic/index.ts";
import {
  addMemfwMemory,
  searchMemfwMemories,
  setMemfwMemoryLayer,
  showMemfwMemory,
  type MemfwLayer,
  type MemfwMemoryDetail,
  type MemfwMemoryListItem,
} from "./memfwApi";
import { useBelowLg } from "./memfwUiHelpers";
import { MemfwVaultAddForm } from "./MemfwVaultAddForm";
import { MemfwVaultDetailPane } from "./MemfwVaultDetailPane";
import { MemfwVaultListColumn } from "./MemfwVaultListColumn";

export function MemfwVaultTab({ onMutated }: { onMutated: () => void }) {
  const isCompact = useCompactLayout();
  const isBelowLg = useBelowLg();
  const useDrawer = isCompact || isBelowLg;

  const [query, setQuery] = useState("");
  const queryRef = useRef("");
  const [layerFilter, setLayerFilter] = useState("all");
  const [listState, setListState] = useState<{
    results: MemfwMemoryListItem[];
    selectedId: string | null;
  }>({ results: [], selectedId: null });
  const [detailState, setDetailState] = useState<{
    detail: MemfwMemoryDetail | null;
    loading: boolean;
  }>({ detail: null, loading: false });
  const [panels, setPanels] = useState({ drawerOpen: false, showAdd: false });
  const [status, setStatus] = useState({ loading: true, busy: "", err: "" });

  const runSearch = useCallback((q: string, layer: string) => {
    setStatus((s) => ({ ...s, loading: true, err: "" }));
    searchMemfwMemories({ query: q.trim(), layer, limit: 40 })
      .then((res) => {
        const list = res.results ?? [];
        setListState((prev) => ({
          results: list,
          selectedId:
            prev.selectedId && list.some((m) => m.id === prev.selectedId)
              ? prev.selectedId
              : (list[0]?.id ?? null),
        }));
      })
      .catch((e) => {
        const msg = e instanceof Error ? e.message : tr("检索记忆失败");
        setStatus((s) => ({ ...s, err: msg }));
        notify.error(msg);
      })
      .finally(() => setStatus((s) => ({ ...s, loading: false })));
  }, []);

  useEffect(() => {
    setPanels((p) => ({ ...p, drawerOpen: false }));
    runSearch(queryRef.current, layerFilter);
  }, [layerFilter, runSearch]);

  useEffect(() => {
    if (!listState.selectedId) {
      setDetailState({ detail: null, loading: false });
      return;
    }
    let cancelled = false;
    setDetailState((prev) => ({ ...prev, loading: true }));
    showMemfwMemory(listState.selectedId)
      .then((d) => {
        if (!cancelled) setDetailState({ detail: d, loading: false });
      })
      .catch((e) => {
        if (cancelled) return;
        const msg = e instanceof Error ? e.message : tr("读取记忆正文失败");
        setStatus((s) => ({ ...s, err: msg }));
        setDetailState((prev) => ({ ...prev, loading: false }));
        notify.error(msg);
      });
    return () => {
      cancelled = true;
    };
  }, [listState.selectedId]);

  const handleQueryChange = (nextVal: string) => {
    queryRef.current = nextVal;
    setQuery(nextVal);
  };

  const handleLayerChange = async (nextLayer: MemfwLayer) => {
    const activeDetail = detailState.detail;
    if (!activeDetail) return;
    setStatus((s) => ({ ...s, busy: "layer", err: "" }));
    try {
      await setMemfwMemoryLayer(activeDetail.id, nextLayer);
      setDetailState((prev) =>
        prev.detail ? { ...prev, detail: { ...prev.detail, layer: nextLayer } } : prev,
      );
      setListState((prev) => ({
        ...prev,
        results: prev.results.map((r) => (r.id === activeDetail.id ? { ...r, layer: nextLayer } : r)),
      }));
      setStatus((s) => ({ ...s, busy: "" }));
      notify.success(tr("已将该记忆调整至「{0}」层", humanizeMemoryLayer(nextLayer)));
      onMutated();
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("调整记忆层级失败");
      setStatus((s) => ({ ...s, busy: "", err: msg }));
      notify.error(msg);
    }
  };

  const handleAddMemory = async (payload: { title: string; body: string; layer: MemfwLayer }) => {
    setStatus((s) => ({ ...s, busy: "add", err: "" }));
    try {
      await addMemfwMemory(payload);
      setPanels((p) => ({ ...p, showAdd: false }));
      setStatus((s) => ({ ...s, busy: "" }));
      notify.success(tr("新记忆已直接写入权威库"));
      runSearch(queryRef.current, layerFilter);
      onMutated();
      return true;
    } catch (err) {
      const msg = err instanceof Error ? err.message : tr("写入新记忆失败");
      setStatus((s) => ({ ...s, busy: "", err: msg }));
      notify.error(msg);
      return false;
    }
  };

  return (
    <section className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <form
            className="flex items-center gap-1.5"
            onSubmit={(e) => {
              e.preventDefault();
              runSearch(queryRef.current, layerFilter);
            }}
          >
            <input
              type="search"
              value={query}
              onChange={(e) => handleQueryChange(e.target.value)}
              placeholder={tr("搜索已确认的长期记忆…")}
              className="h-[30px] w-[220px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)] sm:w-[240px]"
            />
            <button type="submit" className="u5-btn u5-btn-secondary h-[30px] px-3 text-[length:var(--u5-fs-xs)]">
              {tr("检索")}
            </button>
          </form>

          <div className="flex flex-wrap items-center gap-1">
            {[
              { id: "all", label: tr("全部层级") },
              { id: "current", label: tr("近期活跃") },
              { id: "consolidated", label: tr("已沉淀") },
              { id: "anchor", label: tr("核心锚点") },
            ].map((item) => (
              <button
                key={item.id}
                type="button"
                onClick={() => setLayerFilter(item.id)}
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                  layerFilter === item.id
                    ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                    : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>

        <button
          type="button"
          onClick={() => setPanels((p) => ({ ...p, showAdd: !p.showAdd }))}
          className="u5-btn u5-btn-primary h-[30px] px-3 text-[length:var(--u5-fs-xs)]"
        >
          {panels.showAdd ? tr("收起新建") : tr("新建记忆")}
        </button>
      </div>

      {panels.showAdd && (
        <MemfwVaultAddForm
          busy={status.busy === "add"}
          onCancel={() => setPanels((p) => ({ ...p, showAdd: false }))}
          onSubmit={handleAddMemory}
        />
      )}

      {status.err && (
        <div
          role="alert"
          className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-bad-soft)] bg-[var(--u5-bad-soft)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]"
        >
          <span>{status.err}</span>
          <button
            type="button"
            onClick={() => runSearch(queryRef.current, layerFilter)}
            className="u5-btn u5-btn-secondary h-[24px] px-2 text-[length:var(--u5-fs-xs)]"
          >
            {tr("重试")}
          </button>
        </div>
      )}

      <div className="grid grid-cols-1 gap-5 lg:grid-cols-12">
        <MemfwVaultListColumn
          results={listState.results}
          loading={status.loading}
          selectedId={listState.selectedId}
          useDrawer={useDrawer}
          onSelect={(id) => {
            setListState((prev) => ({ ...prev, selectedId: id }));
            if (useDrawer) setPanels((p) => ({ ...p, drawerOpen: true }));
          }}
          onResetSearch={
            query || layerFilter !== "all"
              ? () => {
                  handleQueryChange("");
                  setLayerFilter("all");
                  runSearch("", "all");
                }
              : undefined
          }
        />

        <InstrumentPanel
          title={tr("记忆详情与层级治理")}
          tone={detailState.detail ? "ok" : "offline"}
          className="hidden min-h-[420px] lg:col-span-7 lg:flex"
        >
          <MemfwVaultDetailPane
            detail={detailState.detail}
            loading={detailState.loading && Boolean(listState.selectedId)}
            busyLayer={status.busy === "layer"}
            onLayerChange={(lv) => void handleLayerChange(lv)}
          />
        </InstrumentPanel>
      </div>

      <MobileDrawer
        open={useDrawer && panels.drawerOpen && Boolean(listState.selectedId)}
        onOpenChange={(open) => setPanels((p) => ({ ...p, drawerOpen: open }))}
      >
        <MobileDrawerContent>
          <MemfwVaultDetailPane
            detail={detailState.detail}
            loading={detailState.loading}
            busyLayer={status.busy === "layer"}
            inDrawer
            onLayerChange={(lv) => void handleLayerChange(lv)}
          />
        </MobileDrawerContent>
      </MobileDrawer>
    </section>
  );
}
