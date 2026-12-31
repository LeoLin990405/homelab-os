import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { ActionEmptyState, InstrumentPanel } from "../../components/v5/UniFiPrimitives";
import type { ActionSpecItem } from "../../engine/api/controlPlaneApi";
import {
  AI_ACTION_CATEGORIES,
  AI_ACTION_META,
  getActionCategory,
  getActionHumanSummary,
  getActionHumanTitle,
  translateCapability,
  translateTier,
  type AiActionCategory,
} from "./aiHumanize";

export function AICapabilityMapPanel({
  catalog,
  busyAction,
  onVerifyAction,
}: {
  catalog: ActionSpecItem[];
  busyAction: string | null;
  onVerifyAction: (actionName: string, title: string) => void;
}) {
  const [category, setCategory] = useState<AiActionCategory>("all");
  const [tierFilter, setTierFilter] = useState<"all" | "L0" | "L1" | "L2">("all");
  const [query, setQuery] = useState("");
  const [expandedName, setExpandedName] = useState<string | null>(null);
  const [copiedName, setCopiedName] = useState<string | null>(null);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return catalog.filter((item) => {
      if (tierFilter !== "all" && item.tier !== tierFilter) return false;
      if (category !== "all" && getActionCategory(item) !== category) return false;
      if (!q) return true;
      const title = getActionHumanTitle(item);
      const summary = getActionHumanSummary(item);
      const capLabel = translateCapability(item.capability);
      return `${title} ${summary} ${item.name} ${capLabel}`.toLowerCase().includes(q);
    });
  }, [catalog, category, tierFilter, query]);

  const copySnippet = async (name: string, cli: string) => {
    try {
      await navigator.clipboard.writeText(cli);
      setCopiedName(name);
      window.setTimeout(() => setCopiedName((cur) => (cur === name ? null : cur)), 1800);
    } catch (err) {
      console.warn("Failed to copy CLI command", err);
    }
  };

  const hasFilters = category !== "all" || tierFilter !== "all" || query.trim() !== "";

  return (
    <InstrumentPanel
      title={tr("AI 能力目录与权限边界")}
      tone="blue"
      badge={`${filtered.length}/${catalog.length}`}
      badgeTone="blue"
      actions={
        <div className="flex items-center gap-1 text-[length:var(--u5-fs-xs)]">
          {(["all", "L0", "L1", "L2"] as const).map((tier) => (
            <button
              key={tier}
              type="button"
              onClick={() => setTierFilter(tier)}
              className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium ${
                tierFilter === tier
                  ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                  : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
              }`}
            >
              {tier === "all" ? tr("全部") : tier === "L0" ? tr("安全查看") : tier === "L1" ? tr("受控操作") : tr("高危确认")}
            </button>
          ))}
        </div>
      }
    >
      <input
        type="search"
        value={query}
        onChange={(e) => setQuery(e.target.value)}
        placeholder={tr("搜索能力用途（如 内存、缓存、备份、风扇）…")}
        className="h-[32px] w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none transition-[border-color,box-shadow] duration-150 placeholder:text-[var(--u5-ink-3)] focus:border-[var(--u5-blue)] focus:shadow-[var(--u5-focus-ring)]"
      />

      <div className="flex flex-wrap items-center gap-1 text-[length:var(--u5-fs-xs)]">
        {AI_ACTION_CATEGORIES.map((c) => (
          <button
            key={c.id}
            type="button"
            onClick={() => setCategory(c.id)}
            className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium ${
              category === c.id
                ? "bg-[var(--u5-subtle)] text-[var(--u5-ink)]"
                : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
            }`}
          >
            {c.label()}
          </button>
        ))}
      </div>

      {filtered.length === 0 ? (
        <ActionEmptyState
          title={tr("没有匹配的白名单能力")}
          detail={hasFilters ? tr("可重置分级、分类或关键词查看全部受控能力。") : undefined}
          actionLabel={hasFilters ? tr("重置筛选") : undefined}
          onAction={
            hasFilters
              ? () => {
                  setCategory("all");
                  setTierFilter("all");
                  setQuery("");
                }
              : undefined
          }
        />
      ) : (
        <div className="max-h-[470px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)]">
          {filtered.map((item) => {
            const title = getActionHumanTitle(item);
            const summary = getActionHumanSummary(item);
            const tierInfo = translateTier(item.tier);
            const meta = AI_ACTION_META[item.name];
            const expanded = expandedName === item.name;
            const cliCmd = meta?.cliExample || `hl action run ${item.name}`;
            const canVerify = Boolean(meta?.quickVerify && item.tier === "L0");
            return (
              <div key={item.name} className="py-2.5">
                <button
                  type="button"
                  onClick={() => setExpandedName(expanded ? null : item.name)}
                  aria-expanded={expanded}
                  className="flex w-full items-start justify-between gap-3 text-left transition hover:opacity-85"
                >
                  <div className="min-w-0">
                    <div className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">{title}</div>
                    <div className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{summary}</div>
                  </div>
                  <span className={`u5-badge shrink-0 ${tierInfo.toneCls}`}>{tierInfo.label}</span>
                </button>

                {expanded && (
                  <div className="mt-2 flex flex-col gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-3 py-2 text-[length:var(--u5-fs-xs)]">
                    <div className="flex flex-wrap items-center justify-between gap-2 text-[var(--u5-ink-3)]">
                      <span>{tr("能力归属：{0}", translateCapability(item.capability))}</span>
                      <span className="u5-mono">{tr("超时上限 {0} 秒", item.timeoutSec)}</span>
                    </div>
                    <div className="u5-mono overflow-x-auto rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-2 py-1.5 text-[var(--u5-ink)]">
                      {cliCmd}
                    </div>
                    <div className="flex items-center justify-between gap-2">
                      <span className="u5-mono text-[var(--u5-ink-3)]">{item.name}</span>
                      <div className="flex items-center gap-3">
                        {canVerify && (
                          <button
                            type="button"
                            disabled={busyAction !== null}
                            onClick={() => onVerifyAction(item.name, title)}
                            className="u5-tactile text-[var(--u5-ok)] hover:underline disabled:opacity-50"
                          >
                            {busyAction === item.name ? tr("验证中…") : tr("验证连通")}
                          </button>
                        )}
                        <button
                          type="button"
                          onClick={() => void copySnippet(item.name, cliCmd)}
                          className="u5-tactile text-[var(--u5-blue)] hover:underline"
                        >
                          {copiedName === item.name ? tr("已复制命令") : tr("复制给 AI")}
                        </button>
                      </div>
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}
    </InstrumentPanel>
  );
}
