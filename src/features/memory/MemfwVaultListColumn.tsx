import { tr } from "../../i18n/index.ts";
import {
  ActionEmptyState,
  InstrumentPanel,
  InstrumentSkeleton,
} from "../../components/v5/UniFiPrimitives";
import {
  humanizeMemoryLayer,
  humanizeMemoryTier,
  humanizeMemoryTitle,
} from "../../semantic/index.ts";
import type { MemfwMemoryListItem } from "./memfwApi";

export function MemfwVaultListColumn({
  results,
  loading,
  selectedId,
  useDrawer,
  onSelect,
  onResetSearch,
}: {
  results: MemfwMemoryListItem[];
  loading: boolean;
  selectedId: string | null;
  useDrawer: boolean;
  onSelect: (id: string) => void;
  onResetSearch?: () => void;
}) {
  return (
    <InstrumentPanel
      title={tr("权威记忆目录")}
      badge={useDrawer ? tr("共 {0} 条 · 点按查看", results.length) : tr("共 {0} 条", results.length)}
      badgeTone="default"
      className="lg:col-span-5"
    >
      {loading ? (
        <InstrumentSkeleton lines={5} minHeightClass="min-h-[240px]" />
      ) : results.length === 0 ? (
        <ActionEmptyState
          title={tr("未找到匹配的记忆条目")}
          detail={tr("可切换全部层级或清空关键词重新检索权威记忆库。")}
          actionLabel={onResetSearch ? tr("重置检索") : undefined}
          onAction={onResetSearch}
        />
      ) : (
        <div className="max-h-[560px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)]">
          {results.map((m) => {
            const active = !useDrawer && m.id === selectedId;
            const mTitle = humanizeMemoryTitle(m.title);
            const tierText = humanizeMemoryTier(m.tier);
            const pct = typeof m.score === "number" ? Math.min(100, Math.round(m.score * 100)) : null;
            return (
              <button
                key={m.id}
                type="button"
                onClick={() => onSelect(m.id)}
                className={`flex w-full flex-col gap-1.5 px-2.5 py-3 text-left transition-colors ${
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
                  {pct !== null && <span className="u5-mono">{tr("匹配度 {0}%", pct)}</span>}
                </div>
                {pct !== null && pct > 0 && (
                  <div className="h-1 w-full overflow-hidden rounded-full bg-[var(--u5-pill-track)]">
                    <div
                      className={`h-full rounded-full ${pct >= 70 ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-blue)]"}`}
                      style={{ width: `${Math.max(4, pct)}%` }}
                    />
                  </div>
                )}
              </button>
            );
          })}
        </div>
      )}
    </InstrumentPanel>
  );
}
