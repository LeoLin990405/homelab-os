import { tr } from "../../../i18n/index.ts";
import type { NetworkSnapshot } from "../../../types/network";

export function PolicyRulesView({ snap, compact }: { snap: NetworkSnapshot; compact: boolean }) {
  const mihomoEvents = snap.systemEvents.filter((e) => e.source === "mihomo").slice(0, 6);
  return (
    <div className="flex min-w-0 flex-col gap-6">
      {compact ? (
        <ul className="u5-m-card divide-y divide-[var(--u5-hairline)] px-3">
          {snap.ruleProviders.map((rp) => (
            <li key={rp.id} className="py-3 text-[length:var(--u5-fs-sm)]">
              <div className="flex items-baseline justify-between gap-2 font-medium">
                <span className="[overflow-wrap:anywhere]">{rp.name}</span>
                <span className="u5-mono shrink-0">{tr("{0} 条", rp.ruleCount.toLocaleString())}</span>
              </div>
              <div className="mt-1 flex flex-wrap justify-between gap-x-2 text-[var(--u5-ink-2)]">
                <span>
                  {rp.target || "—"} / {rp.behavior}
                </span>
                <span className="u5-mono">{rp.updatedAt || "—"}</span>
              </div>
            </li>
          ))}
        </ul>
      ) : (
        <div className="overflow-x-auto">
          <table className="u5-table">
            <thead>
              <tr>
                <th>{tr("规则集名称")}</th>
                <th>{tr("匹配类型")}</th>
                <th>{tr("默认指向")}</th>
                <th className="text-right">{tr("规则条数")}</th>
                <th className="text-right">{tr("最近更新")}</th>
              </tr>
            </thead>
            <tbody>
              {snap.ruleProviders.map((rp) => (
                <tr key={rp.id}>
                  <td className="u5-mono font-medium text-[var(--u5-ink)]">{rp.name}</td>
                  <td className="u5-mono text-[length:var(--u5-fs-sm)] uppercase text-[var(--u5-ink-2)]">{rp.behavior || "-"}</td>
                  <td className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)]">{rp.target || "-"}</td>
                  <td className="u5-mono text-right font-medium text-[var(--u5-ink)]">
                    {tr("{0} 条", rp.ruleCount.toLocaleString())}
                  </td>
                  <td className="u5-mono text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{rp.updatedAt || "-"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {mihomoEvents.length > 0 && (
        <section className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-4">
          <span className="u5-sec-title">{tr("近期智能切换记录")}</span>
          <div className="divide-y divide-[var(--u5-hairline)] text-[length:var(--u5-fs-sm)]">
            {mihomoEvents.map((ev) => (
              <div key={ev.id} className="flex items-center justify-between gap-3 py-2">
                <span className="truncate text-[var(--u5-ink)]">{ev.message}</span>
                <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{ev.time}</span>
              </div>
            ))}
          </div>
        </section>
      )}
    </div>
  );
}
