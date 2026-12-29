import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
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

export function MemfwVaultTab({ onMutated }: { onMutated: () => void }) {
  const [query, setQuery] = useState("");
  const [layerFilter, setLayerFilter] = useState("all");
  const [results, setResults] = useState<MemfwMemoryListItem[]>([]);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [detail, setDetail] = useState<MemfwMemoryDetail | null>(null);
  const [showAdd, setShowAdd] = useState(false);
  const [draft, setDraft] = useState<{ title: string; body: string; layer: MemfwLayer }>({
    title: "",
    body: "",
    layer: "current",
  });
  const [status, setStatus] = useState({ loading: true, busy: "", err: "", notice: "" });

  const runSearch = useCallback((q: string, layer: string) => {
    setStatus((s) => ({ ...s, loading: true, err: "" }));
    searchMemfwMemories({ query: q.trim(), layer, limit: 40 })
      .then((res) => {
        const list = res.results ?? [];
        setResults(list);
        setSelectedId((prev) => (prev && list.some((m) => m.id === prev) ? prev : (list[0]?.id ?? null)));
      })
      .catch((e) => setStatus((s) => ({ ...s, err: e instanceof Error ? e.message : tr("检索记忆失败") })))
      .finally(() => setStatus((s) => ({ ...s, loading: false })));
  }, []);

  useEffect(() => {
    runSearch(query, layerFilter);
  }, [layerFilter, runSearch]);

  useEffect(() => {
    if (!selectedId) {
      setDetail(null);
      return;
    }
    showMemfwMemory(selectedId)
      .then((d) => setDetail(d))
      .catch((e) => setStatus((s) => ({ ...s, err: e instanceof Error ? e.message : tr("读取记忆正文失败") })));
  }, [selectedId]);

  const handleLayerChange = async (nextLayer: MemfwLayer) => {
    if (!detail) return;
    setStatus((s) => ({ ...s, busy: "layer", err: "", notice: "" }));
    try {
      await setMemfwMemoryLayer(detail.id, nextLayer);
      setDetail((prev) => (prev ? { ...prev, layer: nextLayer } : prev));
      setResults((prev) => prev.map((r) => (r.id === detail.id ? { ...r, layer: nextLayer } : r)));
      setStatus((s) => ({ ...s, busy: "", notice: tr("已将该记忆调整至「{0}」层", humanizeMemoryLayer(nextLayer)) }));
      onMutated();
    } catch (e) {
      setStatus((s) => ({ ...s, busy: "", err: e instanceof Error ? e.message : tr("调整层级失败") }));
    }
  };

  const handleAddSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!draft.title.trim() || !draft.body.trim()) return;
    setStatus((s) => ({ ...s, busy: "add", err: "", notice: "" }));
    try {
      await addMemfwMemory({ title: draft.title.trim(), body: draft.body.trim(), layer: draft.layer });
      setDraft({ title: "", body: "", layer: "current" });
      setShowAdd(false);
      setStatus((s) => ({ ...s, busy: "", notice: tr("新记忆已直接写入权威库") }));
      runSearch(query, layerFilter);
      onMutated();
    } catch (err) {
      setStatus((s) => ({ ...s, busy: "", err: err instanceof Error ? err.message : tr("写入新记忆失败") }));
    }
  };

  return (
    <section className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <form
            className="flex items-center gap-1.5"
            onSubmit={(e) => {
              e.preventDefault();
              runSearch(query, layerFilter);
            }}
          >
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={tr("搜索已确认的长期记忆…")}
              className="h-[30px] w-[240px] rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
            />
            <button type="submit" className="u5-btn u5-btn-secondary h-[30px] px-3 text-[length:var(--u5-fs-xs)]">
              {tr("检索")}
            </button>
          </form>

          <div className="flex items-center gap-1">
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
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 text-[length:var(--u5-fs-xs)] ${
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
        <form
          onSubmit={(e) => void handleAddSubmit(e)}
          className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4"
        >
          <div className="flex flex-wrap items-center gap-2">
            <input
              type="text"
              required
              value={draft.title}
              onChange={(e) => setDraft((d) => ({ ...d, title: e.target.value }))}
              placeholder={tr("记忆标题（如：Homelab 算力分流规则）")}
              className="h-[32px] min-w-[240px] flex-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
            />
            <div className="flex items-center gap-1">
              {(["current", "consolidated", "anchor"] as const).map((lv) => (
                <button
                  key={lv}
                  type="button"
                  onClick={() => setDraft((d) => ({ ...d, layer: lv }))}
                  className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] ${
                    draft.layer === lv
                      ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                      : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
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
            className="w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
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
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
          <span>{status.err}</span>
          <button
            type="button"
            onClick={() => runSearch(query, layerFilter)}
            className="u5-btn u5-btn-secondary h-[24px] px-2 text-[length:var(--u5-fs-xs)]"
          >
            {tr("重试")}
          </button>
        </div>
      )}
      {status.notice && (
        <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-ok-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">
          {status.notice}
        </div>
      )}

      <div className="grid grid-cols-1 gap-6 border-t border-[var(--u5-hairline)] pt-4 lg:grid-cols-12">
        <div className="flex flex-col gap-1 lg:col-span-5">
          {status.loading ? (
            <div className="py-6 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("正在检索记忆库…")}</div>
          ) : results.length === 0 ? (
            <div className="py-6 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("未找到匹配的记忆条目")}</div>
          ) : (
            <div className="max-h-[540px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-y border-[var(--u5-hairline)]">
              {results.map((m) => {
                const active = m.id === selectedId;
                const mTitle = humanizeMemoryTitle(m.title);
                const tierText = humanizeMemoryTier(m.tier);
                return (
                  <button
                    key={m.id}
                    type="button"
                    onClick={() => setSelectedId(m.id)}
                    className={`flex w-full flex-col gap-1 px-3 py-2.5 text-left transition-colors ${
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
                      <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                        {humanizeMemoryLayer(m.layer)}
                      </span>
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

        <div className="lg:col-span-7 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-6">
          {detail ? (() => {
            const dTitle = humanizeMemoryTitle(detail.title);
            const dSummary = summarizeCandidateBody(detail.body || "");
            const metaLine = [
              dTitle.kindLabel,
              humanizeMemoryTier(detail.tier),
              humanizeMemoryPrivacy(detail.privacy),
            ].filter(Boolean);
            return (
              <div className="flex flex-col gap-3.5">
                <div className="flex flex-wrap items-start justify-between gap-2 border-b border-[var(--u5-hairline)] pb-3">
                  <div className="min-w-0">
                    <h2
                      title={dTitle.raw || detail.title}
                      className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]"
                    >
                      {dTitle.displayTitle}
                    </h2>
                    {metaLine.length > 0 && (
                      <div className="mt-1 flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        <span>{metaLine.join(" · ")}</span>
                      </div>
                    )}
                  </div>
                  <div className="flex items-center gap-1">
                    {(["current", "consolidated", "anchor"] as const).map((lv) => (
                      <button
                        key={lv}
                        type="button"
                        disabled={status.busy === "layer" || detail.layer === lv}
                        onClick={() => void handleLayerChange(lv)}
                        className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 text-[length:var(--u5-fs-xs)] font-medium ${
                          detail.layer === lv
                            ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                            : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                        }`}
                      >
                        {humanizeMemoryLayer(lv)}
                      </button>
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
                  <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3 text-[length:var(--u5-fs-xs)]">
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
                  <pre className="max-h-[380px] overflow-auto whitespace-pre-wrap break-words u5-mono text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink)]">
                    {detail.body || tr("无正文内容")}
                  </pre>
                </div>

                <details className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  <summary className="cursor-pointer hover:text-[var(--u5-ink-2)]">{tr("查看技术编号与原始名称")}</summary>
                  <div className="mt-1.5 flex flex-col gap-1 u5-mono">
                    <span>{tr("记忆编号：{0}", detail.id)}</span>
                    {dTitle.raw && <span>{tr("原始名称：{0}", dTitle.raw)}</span>}
                  </div>
                </details>
              </div>
            );
          })() : (
            <div className="py-8 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("在左侧选择一条记忆查看完整正文并管理层级")}
            </div>
          )}
        </div>
      </div>
    </section>
  );
}
