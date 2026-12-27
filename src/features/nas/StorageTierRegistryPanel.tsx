import { tr } from "../../i18n/index.ts";
import type { SpokeStorageTier } from "../../types/network";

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
            {tr("动态分级存储注册表")}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("按 Tier 升序与水位线自动路由（无定时盲同步 · 新 NAS 注册即纳管）")}
          </span>
        </div>
        <span className="u5-mono rounded bg-[var(--u5-subtle)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          storage-registry.json · {tiers.length}
        </span>
      </div>

      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
        {tiers.map((t) => {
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
          return (
            <div
              key={t.id}
              className="flex flex-col justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 p-3 text-[length:var(--u5-fs-xs)]"
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <span className="u5-mono font-semibold text-[var(--u5-blue)]">T{t.tier}</span>
                    <span className="truncate font-semibold text-[var(--u5-ink)]">{t.id}</span>
                  </div>
                  <div className="truncate text-[var(--u5-ink-3)]">{t.name || t.basePath}</div>
                </div>
                <span className={`shrink-0 whitespace-nowrap rounded px-1.5 py-0.5 font-medium ${badge.cls}`}>
                  {badge.label}
                </span>
              </div>

              <div className="flex flex-col gap-1">
                <div className="flex items-center justify-between u5-mono text-[var(--u5-ink-2)]">
                  <span>{t.online ? `${pct}% / ${t.waterlinePct}%` : "-"}</span>
                  <span>{t.online ? `${tr("余")} ${fmtGB(t.availGb)}` : "-"}</span>
                </div>
                <div className="relative h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-hairline)]">
                  <div className={`h-full rounded-full ${barColor}`} style={{ width: `${pct}%` }} />
                </div>
              </div>

              <div className="flex flex-wrap items-center justify-between gap-1 border-t border-[var(--u5-hairline)] pt-1.5 u5-mono text-[var(--u5-ink-3)]">
                <span className="truncate">{t.basePath || "-"}</span>
                {t.roles && t.roles.length > 0 && (
                  <span className="shrink-0 text-[var(--u5-ink-2)]">{t.roles.join(",")}</span>
                )}
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}
