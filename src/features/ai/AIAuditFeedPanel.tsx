import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  ActionEmptyState,
  InstrumentPanel,
  InstrumentSkeleton,
} from "../../components/v5/UniFiPrimitives";
import type { ActionAuditRecord } from "../../engine/api/controlPlaneApi";
import { compileAuditRecord } from "./aiHumanize";

type AuditFilter = "all" | "error" | "write" | "manual";

export function AIAuditFeedPanel({
  records,
  hostNameMap,
  loading,
}: {
  records: ActionAuditRecord[];
  hostNameMap: Record<string, string>;
  loading: boolean;
}) {
  const [filter, setFilter] = useState<AuditFilter>("all");
  const [query, setQuery] = useState("");
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const compiled = useMemo(() => {
    const now = Date.now();
    return records.map((rec) => ({
      rec,
      human: compileAuditRecord(rec, hostNameMap, now),
    }));
  }, [records, hostNameMap]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return compiled.filter(({ rec, human }) => {
      if (filter === "error" && !human.statusInfo.isError) return false;
      if (filter === "write" && rec.tier.toUpperCase() === "L0") return false;
      if (filter === "manual" && !human.isManualOrAi) return false;
      if (!q) return true;
      const hay = `${human.headline} ${human.targetLabel} ${human.actorLabel} ${human.executorLabel} ${rec.action} ${rec.target ?? ""} ${rec.error ?? ""}`.toLowerCase();
      return hay.includes(q);
    });
  }, [compiled, filter, query]);

  const errorCount = useMemo(() => compiled.filter((x) => x.human.statusInfo.isError).length, [compiled]);

  const copyDetail = async (rec: ActionAuditRecord, headline: string, targetLabel: string) => {
    const lines = [
      `${tr("动作")}: ${headline} (${rec.action})`,
      targetLabel ? `${tr("目标")}: ${targetLabel} (${rec.target})` : "",
      `${tr("状态")}: ${rec.status} (${rec.durationMs}ms)`,
      rec.error ? `${tr("错误")}: ${rec.error}` : "",
    ]
      .filter(Boolean)
      .join("\n");
    try {
      await navigator.clipboard.writeText(lines);
      setCopiedId(rec.id);
      window.setTimeout(() => setCopiedId((cur) => (cur === rec.id ? null : cur)), 1800);
    } catch (err) {
      console.warn("Failed to copy audit detail", err);
    }
  };

  const filterTabs: Array<{ id: AuditFilter; label: string }> = [
    { id: "all", label: tr("全部") },
    { id: "error", label: errorCount > 0 ? tr("仅异常 ({0})", errorCount) : tr("仅异常") },
    { id: "write", label: tr("写操作") },
    { id: "manual", label: tr("AI 与人工") },
  ];

  return (
    <InstrumentPanel
      title={tr("实时操作动态")}
      tone={errorCount > 0 ? "warn" : "ok"}
      badge={`${filtered.length}/${records.length}`}
      badgeTone={errorCount > 0 ? "warn" : "default"}
      actions={
        <div className="flex flex-wrap items-center gap-1 text-[length:var(--u5-fs-xs)]">
          {filterTabs.map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => setFilter(t.id)}
              className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium ${
                filter === t.id
                  ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                  : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>
      }
    >
      <input
        type="search"
        value={query}
        onChange={(e) => setQuery(e.target.value)}
        placeholder={tr("筛选动作名称、机器名、发起方或报错…")}
        className="h-[32px] w-full rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none transition-[border-color,box-shadow] duration-150 placeholder:text-[var(--u5-ink-3)] focus:border-[var(--u5-blue)] focus:shadow-[var(--u5-focus-ring)]"
      />

      {loading && records.length === 0 ? (
        <InstrumentSkeleton lines={5} minHeightClass="min-h-[200px]" />
      ) : filtered.length === 0 ? (
        <ActionEmptyState
          title={records.length === 0 ? tr("近期还没有通过控制面执行的动作记录") : tr("没有符合当前筛选条件的动态")}
          detail={records.length > 0 ? tr("可重置关键字或切换回「全部」查看近期执行流水。") : undefined}
          actionLabel={query || filter !== "all" ? tr("清除筛选") : undefined}
          onAction={
            query || filter !== "all"
              ? () => {
                  setQuery("");
                  setFilter("all");
                }
              : undefined
          }
        />
      ) : (
        <div className="max-h-[520px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)]">
          {filtered.map(({ rec, human }) => {
            const expanded = expandedId === rec.id;
            return (
              <div key={rec.id} className="py-2.5">
                <button
                  type="button"
                  onClick={() => setExpandedId(expanded ? null : rec.id)}
                  aria-expanded={expanded}
                  className="flex w-full items-start justify-between gap-3 text-left transition hover:opacity-85"
                >
                  <div className="flex min-w-0 items-start gap-2.5">
                    <span className={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${human.statusInfo.dotCls}`} />
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-sm)]">
                        <span className="font-medium text-[var(--u5-ink)]">{human.headline}</span>
                        {human.targetLabel && (
                          <span className="truncate rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)]">
                            {human.targetLabel}
                          </span>
                        )}
                        <span className={`u5-badge shrink-0 ${human.tierInfo.toneCls}`}>{human.tierInfo.label}</span>
                      </div>
                      <div className="mt-0.5 flex flex-wrap items-center gap-x-2 gap-y-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        <span>{tr("由 {0} 经 {1} 执行", human.actorLabel, human.executorLabel)}</span>
                        {human.timeLabel && <span className="u5-mono">{human.timeLabel}</span>}
                      </div>
                      {rec.error && !expanded && (
                        <div className="mt-1 line-clamp-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
                          {rec.error}
                        </div>
                      )}
                    </div>
                  </div>
                  <div className="flex shrink-0 flex-col items-end text-[length:var(--u5-fs-xs)]">
                    <span className={`font-medium ${human.statusInfo.toneCls}`}>{human.statusInfo.label}</span>
                    <span className="u5-mono text-[var(--u5-ink-3)]">{human.durationLabel}</span>
                  </div>
                </button>

                {expanded && (
                  <div className="mt-2 ml-4.5 flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="u5-mono text-[var(--u5-ink-3)]">
                        {rec.action}
                        {rec.target ? ` -> ${rec.target}` : ""}
                      </span>
                      <span className="u5-mono text-[var(--u5-ink-3)]">{human.exactTime}</span>
                    </div>
                    {rec.error && <div className="u5-mono break-all text-[var(--u5-bad)]">{rec.error}</div>}
                    <div className="flex items-center justify-end gap-3 pt-0.5">
                      <button
                        type="button"
                        onClick={() => void copyDetail(rec, human.headline, human.targetLabel)}
                        className="u5-tactile text-[var(--u5-blue)] hover:underline"
                      >
                        {copiedId === rec.id ? tr("已复制详情") : tr("复制给 AI 排查")}
                      </button>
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
