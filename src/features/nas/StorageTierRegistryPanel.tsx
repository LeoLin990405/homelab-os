import { tr } from "../../i18n/index.ts";
import type { SpokeStorageTier } from "../../types/network";
import { resolveStorageRoleLabel } from "../../semantic/index.ts";

function fmtGB(gb?: number): string {
  if (typeof gb !== "number" || gb < 0) return "-";
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${gb} GB`;
}

function tierBadge(t: SpokeStorageTier): { label: string; cls: string } {
  switch (t.state) {
    case "active_intake":
      return { label: tr("当前首选落盘"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
    case "accepting":
      return { label: tr("待命承接溢出"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
    case "overflow":
      return { label: tr("已达水位 · 溢出"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    case "readonly":
      return { label: tr("只读保护"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
    default:
      return { label: tr("离线"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  }
}

export function StorageTierRegistryPanel({ tiers }: { tiers?: SpokeStorageTier[] }) {
  if (!tiers || tiers.length === 0) return null;

  return (
    <section className="u5-cq-pane flex flex-col gap-3 border-b border-[var(--u5-hairline)] pb-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-0.5">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("分级存储与溢出路线")}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("按优先级与容量水位自动分流落盘，由 AI 按需调度归档，不做盲目定时同步")}
          </span>
        </div>
        <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
          {tr("已纳管 {0} 级存储", tiers.length)}
        </span>
      </div>

      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
        {tiers.map((t, idx) => {
          const badge = tierBadge(t);
          const pct = Math.max(0, Math.min(100, t.usedPct ?? 0));
          const barColor =
            t.state === "overflow"
              ? "bg-[var(--u5-warn)]"
              : t.state === "readonly" || !t.online
                ? "bg-[var(--u5-offline)]"
                : t.state === "active_intake"
                  ? "bg-[var(--u5-ok)]"
                  : "bg-[var(--u5-blue)]";
          const roleLabels = (t.roles ?? []).map(resolveStorageRoleLabel).join(" · ");
          return (
            <div
              key={t.id}
              className="flex flex-col justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 p-3 text-[length:var(--u5-fs-xs)]"
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span className="u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">
                      {tr("第 {0} 级", idx + 1)}
                    </span>
                    <span className="truncate font-semibold text-[var(--u5-ink)]">{t.name || t.id}</span>
                  </div>
                  {roleLabels && (
                    <div className="mt-0.5 truncate text-[var(--u5-ink-3)]">{roleLabels}</div>
                  )}
                </div>
                <span className={`shrink-0 whitespace-nowrap rounded px-1.5 py-0.5 font-medium ${badge.cls}`}>
                  {badge.label}
                </span>
              </div>

              <div className="flex flex-col gap-1">
                <div className="flex items-center justify-between u5-mono text-[var(--u5-ink-2)]">
                  <span>{t.online ? tr("已用 {0}% · 水位线 {1}%", pct, t.waterlinePct) : tr("暂未在线")}</span>
                  <span>{t.online ? tr("剩余 {0}", fmtGB(t.availGb)) : "—"}</span>
                </div>
                <div className="relative h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-hairline)]">
                  <div className={`h-full rounded-full ${barColor}`} style={{ width: `${pct}%` }} />
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}
