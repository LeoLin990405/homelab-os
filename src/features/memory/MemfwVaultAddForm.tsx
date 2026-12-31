import { useState, type FormEvent } from "react";
import { tr } from "../../i18n/index.ts";
import { InstrumentPanel } from "../../components/v5/UniFiPrimitives";
import { humanizeMemoryLayer } from "../../semantic/index.ts";
import type { MemfwLayer } from "./memfwApi";

export function MemfwVaultAddForm({
  busy,
  onCancel,
  onSubmit,
}: {
  busy: boolean;
  onCancel: () => void;
  onSubmit: (payload: { title: string; body: string; layer: MemfwLayer }) => Promise<boolean>;
}) {
  const [draft, setDraft] = useState<{ title: string; body: string; layer: MemfwLayer }>({
    title: "",
    body: "",
    layer: "current",
  });

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!draft.title.trim() || !draft.body.trim()) return;
    const ok = await onSubmit({
      title: draft.title.trim(),
      body: draft.body.trim(),
      layer: draft.layer,
    });
    if (ok) {
      setDraft({ title: "", body: "", layer: "current" });
    }
  };

  return (
    <InstrumentPanel
      title={tr("直接写入权威长期记忆")}
      subtitle={tr("跳过候选队列，立即落盘并进入语义召回")}
      tone="blue"
    >
      <form onSubmit={(e) => void handleSubmit(e)} className="flex flex-col gap-3">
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
            onClick={onCancel}
            className="u5-btn u5-btn-secondary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
          >
            {tr("取消")}
          </button>
          <button
            type="submit"
            disabled={busy}
            className="u5-btn u5-btn-primary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
          >
            {busy ? tr("写入中…") : tr("写入权威库")}
          </button>
        </div>
      </form>
    </InstrumentPanel>
  );
}
