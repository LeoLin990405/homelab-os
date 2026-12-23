import { tr } from "../../i18n/index.ts";
import React from "react";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import { CapsuleSeg, UniFiSelect } from "../../components/v5/UniFiPrimitives";
import type { LiveClientAuditEvent, LiveClientAuditResponse } from "../../engine/liveAdapter";
import { EVENT_WINDOWS, eventDay, fmtUnixTime, type AuditWindow } from "./useClientLogs";

interface ClientEventLogSectionProps {
  isControlled: boolean;
  effectiveWindow: AuditWindow;
  eventWindow: AuditWindow;
  onEventWindowChange: (next: AuditWindow) => void;
  eventFilter: "all" | LiveClientAuditEvent["kind"];
  onEventFilterChange: (next: "all" | LiveClientAuditEvent["kind"]) => void;
  audit: LiveClientAuditResponse | null;
  auditLoading: boolean;
  auditError: string | null;
  filteredEvents: LiveClientAuditEvent[];
  visibleLimit: number;
  onLoadMore: () => void;
  renderEventList: (events: LiveClientAuditEvent[]) => React.ReactNode;
}

export function ClientEventLogSection({
  isControlled,
  effectiveWindow,
  eventWindow,
  onEventWindowChange,
  eventFilter,
  onEventFilterChange,
  audit,
  auditLoading,
  auditError,
  filteredEvents,
  visibleLimit,
  onLoadMore,
  renderEventList,
}: ClientEventLogSectionProps) {
  const shownEvents = filteredEvents.slice(0, visibleLimit);
  const groups: Array<{ day: string; events: LiveClientAuditEvent[] }> = [];
  for (const ev of shownEvents) {
    const day = eventDay(ev);
    const last = groups[groups.length - 1];
    if (!last || last.day !== day) groups.push({ day, events: [ev] });
    else last.events.push(ev);
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <UniFiSelect<"all" | LiveClientAuditEvent["kind"]>
          pill
          ariaLabel={tr("筛选事件类型")}
          value={eventFilter}
          onChange={onEventFilterChange}
          options={[
            { value: "all", label: tr("全部事件") },
            { value: "online", label: tr("仅看上线") },
            { value: "offline", label: tr("仅看离线") },
            { value: "roam", label: tr("仅看漫游") },
            { value: "ip_change", label: tr("仅看 IP 变更") },
          ]}
        />

        {!isControlled ? (
          <CapsuleSeg<AuditWindow>
            className="shrink-0 [&>button]:!px-2.5 sm:[&>button]:!px-3"
            value={eventWindow}
            onChange={onEventWindowChange}
            options={EVENT_WINDOWS.map((w) => ({ id: w, label: w }))}
          />
        ) : audit?.meta ? (
          <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {tr("首次 {0} / 上线 {1}", fmtUnixTime(audit.meta.firstSeen), fmtUnixTime(audit.meta.onlineSince))}
          </span>
        ) : null}
      </div>

      {!isControlled && audit?.meta && (
        <div className="u5-mono flex flex-wrap items-center justify-between gap-x-3 gap-y-1 px-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          <span>
            {tr("首次 {0} / 本次上线 {1}", fmtUnixTime(audit.meta.firstSeen), fmtUnixTime(audit.meta.onlineSince))}
          </span>
          <span>{tr("{0} 条记录", filteredEvents.length)}</span>
        </div>
      )}

      {auditError ? (
        <div className="u5-m-card bg-[var(--u5-bad-soft)] px-4 py-8 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-bad)]">
          {auditError}
        </div>
      ) : auditLoading && !audit ? (
        <div className="u5-m-card flex items-center justify-center gap-2 py-12 text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)] md:border md:border-[var(--u5-hairline)] md:shadow-none">
          <RefreshCw size={15} className="animate-spin text-[var(--u5-blue)]" />
          <span>{tr("读取中…")}</span>
        </div>
      ) : filteredEvents.length === 0 ? (
        <div className="u5-m-card px-4 py-12 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)] md:border md:border-[var(--u5-hairline)] md:shadow-none">
          <div>{tr("近 {0} 无事件", effectiveWindow)}</div>
          {effectiveWindow !== "90d" && (
            <button
              type="button"
              onClick={() => onEventWindowChange(effectiveWindow === "24h" ? "7d" : "90d")}
              className="mt-2 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline"
            >
              {tr("查看近 {0} →", effectiveWindow === "24h" ? tr("7 天") : tr("90 天"))}
            </button>
          )}
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          <div className="u5-m-card divide-y divide-[var(--u5-hairline)] px-4 md:border md:border-[var(--u5-hairline)] md:shadow-none">
            {groups.map((g) => (
              <div key={g.day} className="py-4">
                <div className="mb-3 flex items-center justify-between text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-3)]">
                  <span>{g.day}</span>
                  <span className="u5-mono">{tr("{0} 条", g.events.length)}</span>
                </div>
                {renderEventList(g.events)}
              </div>
            ))}
          </div>
          {filteredEvents.length > visibleLimit && (
            <button type="button" onClick={onLoadMore} className="u5-btn u5-btn-secondary mx-auto">
              {tr("展开更多 ({0})", filteredEvents.length - visibleLimit)}
            </button>
          )}
        </div>
      )}
    </div>
  );
}
