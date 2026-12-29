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
  humanizeMemoryLayer,
  humanizeMemoryPrivacy,
  humanizeMemoryTag,
  humanizeMemoryTier,
  humanizeMemoryTitle,
  summarizeCandidateBody,
} from "../../semantic/index.ts";
import {
  addMemfwMemory,
  searchMemfwMemories,
  setMemfwMemoryLayer,
  showMemfwMemory,
  type MemfwLayer,
  type MemfwMemoryDetail,
  type MemfwMemoryListItem,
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

const LAYER_TOOLTIPS: Record<MemfwLayer, string> = {
  current: "当前阶段活跃参考，会随日常对话持续演进",
  consolidated: "经过验证的稳定长期知识，适合跨会话复用",
  anchor: "最高优先级核心规则与偏好，每次召回优先加载",
};

function VaultDetailSkeleton({ inDrawer }: { inDrawer?: boolean }) {
  return (
    <div className="flex flex-col gap-4" aria-busy="true" aria-label={tr("正在读取记忆正文")}>
      {inDrawer && (
        <>
          <MobileDrawerTitle className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("正在读取记忆详情…")}
          </MobileDrawerTitle>
          <MobileDrawerDescription className="sr-only">
            {tr("正在从权威记忆库加载完整正文")}
          </MobileDrawerDescription>
        </>
      )}
      <div className="flex flex-col gap-2 border-b border-[var(--u5-hairline)] pb-3.5">
        <span className="u5-skel-line h-4 w-2/3" />
        <span className="u5-skel-line w-1/3" />
      </div>
      <div className="flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-4">
        <span className="u5-skel-line w-full" />
        <span className="u5-skel-line w-5/6" />
        <span className="u5-skel-line w-4/5" />
        <span className="u5-skel-line w-2/3" />
      </div>
    </div>
  );
}

function VaultMemoryDetailPane({
  detail,
  loading,
  busyLayer,
  inDrawer = false,
  onLayerChange,
}: {
  detail: MemfwMemoryDetail | null;
  loading: boolean;
  busyLayer: boolean;
  inDrawer?: boolean;
  onLayerChange: (nextLayer: MemfwLayer) => void;
}) {
  if (loading) {
    return <VaultDetailSkeleton inDrawer={inDrawer} />;
  }
  if (!detail) {
    return (
      <div className="flex h-full min-h-[340px] items-center justify-center text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        {tr("在左侧选择一条记忆查看完整正文并管理层级")}
      </div>
    );
  }

  const dTitle = humanizeMemoryTitle(detail.title);
  const dSummary = summarizeCandidateBody(detail.body || "");
  const metaLine = [
    dTitle.kindLabel,
    humanizeMemoryTier(detail.tier),
    humanizeMemoryPrivacy(detail.privacy),
  ].filter(Boolean);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--u5-hairline)] pb-3.5">
        <div className="min-w-0 flex-1">
          {inDrawer ? (
            <MobileDrawerTitle
              title={dTitle.raw || detail.title}
              className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]"
            >
              {dTitle.displayTitle}
            </MobileDrawerTitle>
          ) : (
            <h2
              title={dTitle.raw || detail.title}
              className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]"
            >
              {dTitle.displayTitle}
            </h2>
          )}
          {inDrawer ? (
            <MobileDrawerDescription className="mt-1 flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {metaLine.length > 0 ? metaLine.join(" · ") : tr("长期记忆")}
            </MobileDrawerDescription>
          ) : (
            metaLine.length > 0 && (
              <div className="mt-1 flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                <span>{metaLine.join(" · ")}</span>
              </div>
            )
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

      <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-2">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("记忆层级")}</span>
        <div className="flex flex-wrap items-center gap-1.5">
          {(["current", "consolidated", "anchor"] as const).map((lv) => (
            <ModernTooltip key={lv} content={tr(LAYER_TOOLTIPS[lv])} side="top">
              <button
                type="button"
                disabled={busyLayer || detail.layer === lv}
                onClick={() => onLayerChange(lv)}
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                  detail.layer === lv
                    ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                    : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {humanizeMemoryLayer(lv)}
              </button>
            </ModernTooltip>
          ))}
        </div>
      </div>

      {(detail.tags?.length ?? 0) > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {detail.tags!.map((tag) => (
            <span key={tag} title={tag} className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
              {humanizeMemoryTag(tag)}
            </span>
          ))}
        </div>
      )}

      {dSummary.bullets.length > 0 && (
        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3.5 text-[length:var(--u5-fs-xs)]">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("要点解读")}</span>
          {dSummary.bullets.map((b) => (
            <div key={`${b.label}-${b.text}`} className="flex gap-2 leading-relaxed">
              <span className="shrink-0 text-[var(--u5-ink-3)]">{b.label}：</span>
              <span className="text-[var(--u5-ink-2)]">{b.text}</span>
            </div>
          ))}
        </div>
      )}

      <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3.5">
        <pre
          className={`${
            inDrawer ? "max-h-[46dvh]" : "max-h-[380px]"
          } overflow-auto whitespace-pre-wrap break-words u5-mono text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink)]`}
        >
          {detail.body || tr("无正文内容")}
        </pre>
      </div>

      <details className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        <summary className="cursor-pointer hover:text-[var(--u5-ink-2)]">{tr("查看技术编号与原始名称")}</summary>
        <div className="mt-1.5 flex flex-col gap-1 u5-mono break-all">
          <span>{tr("记忆编号：{0}", detail.id)}</span>
          {dTitle.raw && <span>{tr("原始名称：{0}", dTitle.raw)}</span>}
        </div>
      </details>
    </div>
  );
}

export function MemfwVaultTab({ onMutated }: { onMutated: () => void }) {
  const isCompact = useCompactLayout();
  const isBelowLg = useBelowLg();
  const useDrawer = isCompact || isBelowLg;

  const [query, setQuery] = useState("");
  const queryRef = useRef("");
  const [layerFilter, setLayerFilter] = useState("all");
  const [results, setResults] = useState<MemfwMemoryListItem[]>([]);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const [detail, setDetail] = useState<MemfwMemoryDetail | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [showAdd, setShowAdd] = useState(false);
  const [draft, setDraft] = useState<{ title: string; body: string; layer: MemfwLayer }>({
    title: "",
    body: "",
    layer: "current",
  });
  const [status, setStatus] = useState({ loading: true, busy: "", err: "" });

  const runSearch = useCallback((q: string, layer: string) => {
    setStatus((s) => ({ ...s, loading: true, err: "" }));
    searchMemfwMemories({ query: q.trim(), layer, limit: 40 })
      .then((res) => {
        const list = res.results ?? [];
        setResults(list);
        setSelectedId((prev) => (prev && list.some((m) => m.id === prev) ? prev : (list[0]?.id ?? null)));
      })
      .catch((e) => {
        const msg = e instanceof Error ? e.message : tr("检索记忆失败");
        setStatus((s) => ({ ...s, err: msg }));
        notify.error(msg);
      })
      .finally(() => setStatus((s) => ({ ...s, loading: false })));
  }, []);

  useEffect(() => {
    setDrawerOpen(false);
    runSearch(queryRef.current, layerFilter);
  }, [layerFilter, runSearch]);

  useEffect(() => {
    if (!selectedId) {
      setDetail(null);
      setDetailLoading(false);
      return;
    }
    let cancelled = false;
    setDetailLoading(true);
    showMemfwMemory(selectedId)
      .then((d) => {
        if (!cancelled) setDetail(d);
      })
      .catch((e) => {
        if (cancelled) return;
        const msg = e instanceof Error ? e.message : tr("读取记忆正文失败");
        setStatus((s) => ({ ...s, err: msg }));
        notify.error(msg);
      })
      .finally(() => {
        if (!cancelled) setDetailLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [selectedId]);

  const handleQueryChange = (nextVal: string) => {
    queryRef.current = nextVal;
    setQuery(nextVal);
  };

  const handleLayerChange = async (nextLayer: MemfwLayer) => {
    if (!detail) return;
    setStatus((s) => ({ ...s, busy: "layer", err: "" }));
    try {
      await setMemfwMemoryLayer(detail.id, nextLayer);
      setDetail((prev) => (prev ? { ...prev, layer: nextLayer } : prev));
      setResults((prev) => prev.map((r) => (r.id === detail.id ? { ...r, layer: nextLayer } : r)));
      setStatus((s) => ({ ...s, busy: "" }));
      notify.success(tr("已将该记忆调整至「{0}」层", humanizeMemoryLayer(nextLayer)));
      onMutated();
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("调整记忆层级失败");
      setStatus((s) => ({ ...s, busy: "", err: msg }));
      notify.error(msg);
    }
  };

  const handleAddSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!draft.title.trim() || !draft.body.trim()) return;
    setStatus((s) => ({ ...s, busy: "add", err: "" }));
    try {
      await addMemfwMemory({ title: draft.title.trim(), body: draft.body.trim(), layer: draft.layer });
      setDraft({ title: "", body: "", layer: "current" });
      setShowAdd(false);
      setStatus((s) => ({ ...s, busy: "" }));
      notify.success(tr("新记忆已直接写入权威库"));
      runSearch(queryRef.current, layerFilter);
      onMutated();
    } catch (err) {
      const msg = err instanceof Error ? err.message : tr("写入新记忆失败");
      setStatus((s) => ({ ...s, busy: "", err: msg }));
      notify.error(msg);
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
          onClick={() => setShowAdd((v) => !v)}
          className="u5-btn u5-btn-primary h-[30px] px-3 text-[length:var(--u5-fs-xs)]"
        >
          {showAdd ? tr("收起新建") : tr("新建记忆")}
        </button>
      </div>

      {showAdd && (
        <form onSubmit={(e) => void handleAddSubmit(e)} className="u5-precision-card flex flex-col gap-3">
          <div className="flex flex-wrap items-center gap-2">
            <input
              type="text"
              required
              value={draft.title}
              onChange={(e) => setDraft((d) => ({ ...d, title: e.target.value }))}
              placeholder={tr("记忆标题（如：Homelab 算力分流规则）")}
              className="h-[32px] min-w-[220px] flex-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-canvas)] px-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
            />
            <div className="flex items-center gap-1">
              {(["current", "consolidated", "anchor"] as const).map((lv) => (
                <button
                  key={lv}
                  type="button"
                  onClick={() => setDraft((d) => ({ ...d, layer: lv }))}
                  className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                    draft.layer === lv
                      ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                      : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                  }`}
                >
                  {humanizeMemoryLayer(lv)}
                </button>
              ))}
            </div>
          </div>
          <textarea
            required
            rows={4}
            value={draft.body}
            onChange={(e) => setDraft((d) => ({ ...d, body: e.target.value }))}
            placeholder={tr("输入要沉淀的长期记忆正文（支持 Markdown）…")}
            className="w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-canvas)] p-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
          />
          <div className="flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setShowAdd(false)}
              className="u5-btn u5-btn-secondary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
            >
              {tr("取消")}
            </button>
            <button
              type="submit"
              disabled={status.busy === "add"}
              className="u5-btn u5-btn-primary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
            >
              {status.busy === "add" ? tr("写入中…") : tr("写入权威库")}
            </button>
          </div>
        </form>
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
        <div className="u5-precision-card !p-0 flex flex-col overflow-hidden lg:col-span-5">
          <div className="flex items-center justify-between gap-2 border-b border-[var(--u5-hairline)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)]">
            <span className="font-medium text-[var(--u5-ink)]">{tr("权威记忆目录")}</span>
            <span className="text-[var(--u5-ink-3)]">
              {useDrawer ? tr("共 {0} 条 · 点按查看", results.length) : tr("共 {0} 条", results.length)}
            </span>
          </div>

          {status.loading ? (
            <div className="divide-y divide-[var(--u5-hairline)]" aria-busy="true" aria-label={tr("正在检索记忆库")}>
              {[0, 1, 2, 3].map((idx) => (
                <div key={idx} className="flex flex-col gap-2 px-4 py-3.5">
                  <div className="flex items-center justify-between gap-3">
                    <span className="u5-skel-line w-3/5" />
                    <span className="u5-skel-line w-12" />
                  </div>
                  <span className="u5-skel-line w-2/5" />
                </div>
              ))}
            </div>
          ) : results.length === 0 ? (
            <div className="px-4 py-10 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("未找到匹配的记忆条目")}
            </div>
          ) : (
            <div className="max-h-[560px] divide-y divide-[var(--u5-hairline)] overflow-y-auto">
              {results.map((m) => {
                const active = !useDrawer && m.id === selectedId;
                const mTitle = humanizeMemoryTitle(m.title);
                const tierText = humanizeMemoryTier(m.tier);
                return (
                  <button
                    key={m.id}
                    type="button"
                    onClick={() => {
                      setSelectedId(m.id);
                      if (useDrawer) setDrawerOpen(true);
                    }}
                    className={`flex w-full flex-col gap-1.5 px-3.5 py-3 text-left transition-colors ${
                      active ? "bg-[var(--u5-selected)]" : "hover:bg-[var(--u5-hover)]"
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span
                        title={mTitle.raw || m.title}
                        className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]"
                      >
                        {mTitle.displayTitle}
                      </span>
                      <div className="flex shrink-0 items-center gap-1.5">
                        <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                          {humanizeMemoryLayer(m.layer)}
                        </span>
                        {useDrawer && (
                          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]" aria-hidden="true">
                            ›
                          </span>
                        )}
                      </div>
                    </div>
                    <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      <span>{[mTitle.kindLabel, tierText].filter(Boolean).join(" · ") || tr("长期记忆")}</span>
                      {typeof m.score === "number" && (
                        <span className="u5-mono">{tr("匹配度 {0}%", Math.min(100, Math.round(m.score * 100)))}</span>
                      )}
                    </div>
                  </button>
                );
              })}
            </div>
          )}
        </div>

        <div className="u5-precision-card hidden min-h-[420px] lg:col-span-7 lg:block">
          <VaultMemoryDetailPane
            detail={detail}
            loading={detailLoading && Boolean(selectedId)}
            busyLayer={status.busy === "layer"}
            onLayerChange={(lv) => void handleLayerChange(lv)}
          />
        </div>
      </div>

      <MobileDrawer
        open={useDrawer && drawerOpen && Boolean(selectedId)}
        onOpenChange={setDrawerOpen}
      >
        <MobileDrawerContent>
          <VaultMemoryDetailPane
            detail={detail}
            loading={detailLoading}
            busyLayer={status.busy === "layer"}
            inDrawer
            onLayerChange={(lv) => void handleLayerChange(lv)}
          />
        </MobileDrawerContent>
      </MobileDrawer>
    </section>
  );
}
