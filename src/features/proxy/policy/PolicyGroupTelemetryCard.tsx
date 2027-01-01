import { tr } from "../../../i18n/index.ts";
import type { NetworkSnapshot, ProxyGroup } from "../../../types/network";
import type { LiveTrafficAnalyticsResponse } from "../../../engine/liveAdapter";
import { fmtBytes, fmtCount } from "../../../lib/format";
import { cleanPolicyGroupName } from "../ProxyHelpers";

function normalizeMatchKey(val: string | undefined): string {
  return cleanPolicyGroupName((val || "").trim()).toLowerCase();
}

export function PolicyGroupTelemetryCard({
  group,
  activeLeaf,
  ruleProviders,
  flows,
  analytics24h,
  analyticsLoading,
  onOpenAllRules,
  onInspectFlows,
}: {
  group: ProxyGroup;
  activeLeaf: string;
  ruleProviders: NetworkSnapshot["ruleProviders"];
  flows: NetworkSnapshot["flows"];
  analytics24h: LiveTrafficAnalyticsResponse | null;
  analyticsLoading: boolean;
  onOpenAllRules: () => void;
  onInspectFlows?: (query: string) => void;
}) {
  const rawKey = group.name.trim().toLowerCase();
  const cleanKey = normalizeMatchKey(group.name);
  const selectedKey = normalizeMatchKey(group.selected);
  const leafKey = normalizeMatchKey(activeLeaf);

  const matchesGroupTarget = (value: string | undefined) => {
    const raw = (value || "").trim().toLowerCase();
    const cleaned = normalizeMatchKey(value);
    if (!raw && !cleaned) return false;
    return (
      raw === rawKey ||
      cleaned === cleanKey ||
      (cleanKey.length >= 2 && (cleaned.includes(cleanKey) || cleanKey.includes(cleaned)))
    );
  };

  const matchedProviders = ruleProviders.filter((rp) => matchesGroupTarget(rp.target));
  const providerRuleSum = matchedProviders.reduce((sum, rp) => sum + (rp.ruleCount || 0), 0);

  const matchesEgressOrRule = (egress: string | undefined, rule: string | undefined) => {
    if (matchesGroupTarget(egress) || matchesGroupTarget(rule)) return true;
    const eClean = normalizeMatchKey(egress);
    return Boolean(eClean && (eClean === selectedKey || eClean === leafKey));
  };

  const allMatchedRules = (analytics24h?.topRules ?? []).filter((row) =>
    matchesEgressOrRule(row.egress, row.rule || row.label),
  );
  const matchedTopRules = allMatchedRules.slice(0, 8);
  const matchedRuleSetCount = allMatchedRules.filter((row) =>
    /^RuleSet\b/i.test(row.label || row.rule || row.key || ""),
  ).length;

  const matchedProxyRow = (analytics24h?.topProxies ?? []).find(
    (row) => matchesGroupTarget(row.label || row.key) || normalizeMatchKey(row.label || row.key) === leafKey,
  );

  const totalBytes =
    allMatchedRules.length > 0
      ? allMatchedRules.reduce((sum, r) => sum + r.total, 0)
      : (matchedProxyRow?.total ?? 0);
  const upBytes =
    allMatchedRules.length > 0
      ? allMatchedRules.reduce((sum, r) => sum + r.up, 0)
      : (matchedProxyRow?.up ?? 0);
  const downBytes =
    allMatchedRules.length > 0
      ? allMatchedRules.reduce((sum, r) => sum + r.down, 0)
      : (matchedProxyRow?.down ?? 0);
  const totalConns =
    allMatchedRules.length > 0
      ? allMatchedRules.reduce((sum, r) => sum + r.conns, 0)
      : (matchedProxyRow?.conns ?? 0);

  const liveFlowCount = flows.filter((f) => matchesEgressOrRule(f.egress, f.ruleMatched)).length;

  return (
    <section className="flex flex-col gap-3.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="u5-sec-title">{tr("相关命中规则与 24h 流量")}</span>
          <span className="u5-badge u5-mono bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
            {tr("{0} 条命中规则", allMatchedRules.length)}
          </span>
        </div>
        <button
          type="button"
          onClick={onOpenAllRules}
          className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline"
        >
          {tr("查看全部规则集")}
        </button>
      </div>

      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)]/75 px-3.5 py-2.5">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全部命中规则 24h 流量")}</div>
          <div className="u5-mono mt-1 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {totalBytes > 0 ? fmtBytes(totalBytes) : "—"}
          </div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {totalBytes > 0 ? (
              <>
                <span className="text-[var(--rate-up)]">↑ {fmtBytes(upBytes)}</span>
                <span className="mx-1">/</span>
                <span className="text-[var(--rate-down)]">↓ {fmtBytes(downBytes)}</span>
              </>
            ) : (
              tr("暂无 24h 统计记录")
            )}
          </div>
        </div>

        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)]/75 px-3.5 py-2.5">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全部命中规则连接")}</div>
          <div className="u5-mono mt-1 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {totalConns > 0 ? tr("{0} 次##连接", fmtCount(totalConns)) : "—"}
          </div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {liveFlowCount > 0 ? tr("当前活跃 {0} 条连接", liveFlowCount) : tr("当前无活跃连接")}
          </div>
        </div>

        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)]/75 px-3.5 py-2.5">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("直接绑定规则集")}</div>
          <div className="u5-mono mt-1 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("{0} 个", matchedProviders.length)}
          </div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {providerRuleSum > 0
              ? tr("共 {0} 条规则", providerRuleSum.toLocaleString())
              : matchedRuleSetCount > 0
                ? tr("相关命中 {0} 个规则集", matchedRuleSetCount)
                : "—"}
          </div>
        </div>
      </div>

      {matchedTopRules.length > 0 && (
        <div className="overflow-x-auto">
          <table className="u5-table w-full">
            <thead>
              <tr>
                <th>
                  {allMatchedRules.length > matchedTopRules.length
                    ? tr("命中规则（24H 前 {0} 条）", matchedTopRules.length)
                    : tr("命中规则 (24H)")}
                </th>
                <th>{tr("当前出口")}</th>
                <th className="text-right">{tr("上传 / 下载")}</th>
                <th className="text-right">{tr("连接")}</th>
                <th className="text-right">{tr("24h 流量")}</th>
              </tr>
            </thead>
            <tbody>
              {matchedTopRules.map((row) => {
                const label = row.label || row.rule || row.key;
                return (
                  <tr
                    key={row.key}
                    onClick={() => onInspectFlows?.(label)}
                    className={onInspectFlows ? "cursor-pointer" : undefined}
                  >
                    <td className="u5-mono max-w-[240px] truncate font-medium text-[var(--u5-ink)]" title={label}>
                      {label}
                    </td>
                    <td>
                      <span
                        className={`u5-badge ${
                          row.isProxy
                            ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                            : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                        }`}
                      >
                        {row.egress || (row.isProxy ? tr("代理") : tr("直连"))}
                      </span>
                    </td>
                    <td className="u5-mono whitespace-nowrap text-right text-[length:var(--u5-fs-sm)]">
                      <span className="text-[var(--rate-up)]">↑{fmtBytes(row.up)}</span>{" "}
                      <span className="text-[var(--rate-down)]">↓{fmtBytes(row.down)}</span>
                    </td>
                    <td className="u5-mono text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                      {row.conns > 0 ? fmtCount(row.conns) : "—"}
                    </td>
                    <td className="u5-mono text-right font-semibold text-[var(--u5-ink)]">{fmtBytes(row.total)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {matchedProviders.length > 0 && (
        <div className={matchedTopRules.length > 0 ? "border-t border-[var(--u5-hairline)] pt-3" : ""}>
          <div className="mb-1.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("关联规则集明细")}</div>
          <div className="overflow-x-auto">
            <table className="u5-table w-full">
              <thead>
                <tr>
                  <th>{tr("规则集名称")}</th>
                  <th>{tr("匹配类型")}</th>
                  <th className="text-right">{tr("规则条数")}</th>
                  <th className="text-right">{tr("最近更新")}</th>
                </tr>
              </thead>
              <tbody>
                {matchedProviders.map((rp) => (
                  <tr key={rp.id}>
                    <td className="u5-mono font-medium text-[var(--u5-ink)]">{rp.name}</td>
                    <td className="u5-mono text-[length:var(--u5-fs-sm)] uppercase text-[var(--u5-ink-2)]">
                      {rp.behavior || "-"}
                    </td>
                    <td className="u5-mono text-right font-medium text-[var(--u5-ink)]">
                      {tr("{0} 条", rp.ruleCount.toLocaleString())}
                    </td>
                    <td className="u5-mono text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                      {rp.updatedAt || "-"}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      {matchedTopRules.length === 0 && matchedProviders.length === 0 && (
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)]/50 px-4 py-4 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {analyticsLoading
            ? tr("正在加载该策略组近 24 小时命中数据…")
            : tr("近 24 小时暂无命中该策略组的规则记录，可点击右上角查看全部规则集。")}
        </div>
      )}
    </section>
  );
}
