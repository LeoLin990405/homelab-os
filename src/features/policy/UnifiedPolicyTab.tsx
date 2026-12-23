import { tr } from "../../i18n/index.ts";
import { CapsuleSeg } from "../../components/v5/UniFiPrimitives";
import { useState, type ReactNode } from "react";
import { IconSearch as Search } from "../../components/v5/KubaiIcons";
import type { DevicePolicyRecord, ZoneFirewallRule } from "../../engine/policy6Api";
import { RecoveryStatus } from "../../components/v5/MobileConsoleV6";
import { policyState, policySummary, type useDevicePolicies } from "../../components/v5/DevicePolicyEditor";
import {
  displayProtoPort,
  displayZoneRuleName,
  zoneActionBadgeClass,
  zoneActionLabel,
  zoneShortZh,
  zoneState,
  zoneStatusBadgeClass,
  zoneStatusTone,
} from "./policyHelpers";

interface UnifiedPolicyTabProps {
  compact: boolean;
  mobilePolicyNav: ReactNode;
  zoneRead: "loading" | "ok" | "failed";
  zoneRules: ZoneFirewallRule[];
  devPolicies: DevicePolicyRecord[];
  source: ReturnType<typeof useDevicePolicies>;
}

function unifiedStatusTone(status: string, kind: "zone" | "device", zoneTone?: "ok" | "warn" | "muted"): "ok" | "warn" | "muted" {
  if (kind === "zone" && zoneTone) return zoneTone;
  if (status === tr("已停用")) return "muted";
  if (status === tr("已生效") || status === tr("限速中") || status === tr("已启用") || status === tr("临时放行")) return "ok";
  return "warn";
}

export function UnifiedPolicyTab({
  compact,
  mobilePolicyNav,
  zoneRead,
  zoneRules,
  devPolicies,
  source,
}: UnifiedPolicyTabProps) {
  const [unifiedFilter, setUnifiedFilter] = useState<"all" | "zone" | "device">("all");
  const [unifiedSearch, setUnifiedSearch] = useState("");

  const unifiedRows = [
    ...zoneRules.map((r) => {
      const actionZh = zoneActionLabel(r.action);
      const displayName = displayZoneRuleName(r);
      return {
        id: r.id,
        kind: "zone" as const,
        kindLabel: tr("安全域"),
        name: displayName,
        target: `${zoneShortZh(r.srcZone)} → ${zoneShortZh(r.dstZone)}`,
        zoneAction: r.action,
        protoPort: r.protoPort && r.protoPort !== "ALL" ? displayProtoPort(r) : "",
        action: r.protoPort && r.protoPort !== "ALL" ? `${actionZh} (${displayProtoPort(r)})` : actionZh,
        mobileAction: actionZh,
        status: zoneState(r),
        tone: unifiedStatusTone(zoneState(r), "zone", zoneStatusTone(r)),
      };
    }),
    ...devPolicies.map((d) => {
      const st = source.failed ? tr("未确认") : policyState(source.data, d);
      const summary = policySummary(d);
      return {
        id: `dev-${d.mac}`,
        kind: "device" as const,
        kindLabel: tr("终端管控"),
        name: tr("{0} 限速与排期", d.name || d.mac),
        target: d.ip || d.mac,
        zoneAction: null as ZoneFirewallRule["action"] | null,
        protoPort: "",
        action: summary,
        mobileAction: summary,
        status: st,
        tone: unifiedStatusTone(st, "device"),
      };
    }),
  ].filter((row) => {
    if (unifiedFilter !== "all" && row.kind !== unifiedFilter) return false;
    const q = unifiedSearch.trim().toLowerCase();
    if (!q) return true;
    return (
      row.name.toLowerCase().includes(q) ||
      row.target.toLowerCase().includes(q) ||
      row.action.toLowerCase().includes(q)
    );
  });

  return (
    <div className="u5-page">
      {mobilePolicyNav}
      {compact ? (
        <div className="flex flex-col gap-3">
          <div className="grid w-full grid-cols-3 border-b border-[var(--u5-hairline)]" role="tablist" aria-label={tr("策略类型筛选")}>
            {(
              [
                { id: "all", label: tr("全部 {0}", zoneRules.length + devPolicies.length) },
                { id: "zone", label: tr("安全域 {0}", zoneRules.length) },
                { id: "device", label: tr("终端管控 {0}", devPolicies.length) },
              ] as const
            ).map((item) => {
              const active = unifiedFilter === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => setUnifiedFilter(item.id)}
                  className={`-mb-px border-b-2 py-2 text-center text-[length:var(--u5-fs-sm)] transition ${
                    active
                      ? "border-[var(--u5-blue)] font-medium text-[var(--u5-blue)]"
                      : "border-transparent font-medium text-[var(--u5-ink-2)]"
                  }`}
                >
                  {item.label}
                </button>
              );
            })}
          </div>
          <div className="u5-search u5-search-raised w-full">
            <Search size={14} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              type="search"
              value={unifiedSearch}
              onChange={(e) => setUnifiedSearch(e.target.value)}
              placeholder={tr("搜索策略名称、设备或域")}
              aria-label={tr("搜索统一策略")}
            />
          </div>
          {zoneRead === "failed" && <span role="status">{tr("安全域状态未知")}</span>}
          <RecoveryStatus />
        </div>
      ) : (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex w-full flex-wrap items-center gap-2 sm:w-auto">
            <CapsuleSeg
              value={unifiedFilter}
              onChange={setUnifiedFilter}
              options={[
                { id: "all", label: tr("全部 {0}", zoneRules.length + devPolicies.length) },
                { id: "zone", label: tr("安全域 {0}", zoneRules.length) },
                { id: "device", label: tr("终端管控 {0}", devPolicies.length) },
              ]}
            />
            <div className="u5-search w-full sm:w-60">
              <Search size={14} />
              <input
                type="text"
                value={unifiedSearch}
                onChange={(e) => setUnifiedSearch(e.target.value)}
                placeholder={tr("搜索策略名称、设备或域")}
              />
            </div>
          </div>
          {zoneRead === "failed" && <span role="status">{tr("安全域状态未知")}</span>}
          <RecoveryStatus />
        </div>
      )}

      {compact ? (
        <section className="u5-m-card divide-y divide-[var(--u5-hairline)] overflow-hidden">
          {unifiedRows.length === 0 ? (
            <div className="py-8 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("暂无匹配策略")}</div>
          ) : (
            unifiedRows.map((row) => (
              <div key={row.id} className="flex flex-col gap-1.5 px-4 py-3">
                <div className="flex items-start justify-between gap-2">
                  <span className="line-clamp-2 text-[length:var(--u5-fs-base)] font-medium leading-snug text-[var(--u5-ink)]">
                    {row.name}
                  </span>
                  <span
                    className={`u5-badge mt-0.5 shrink-0 rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${zoneStatusBadgeClass(row.tone)}`}
                  >
                    {row.status}
                  </span>
                </div>
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {row.zoneAction && (
                    <span
                      className={`u5-badge rounded-[var(--u5-r-xs)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${zoneActionBadgeClass(row.zoneAction)}`}
                    >
                      {row.mobileAction}
                    </span>
                  )}
                  <span className="shrink-0 text-[var(--u5-ink-3)]">{row.kindLabel}</span>
                  <span className="u5-mono truncate text-[var(--u5-ink-3)]">
                    {row.kind === "zone" ? row.target : `${row.target} / ${row.mobileAction}`}
                  </span>
                </div>
              </div>
            ))
          )}
        </section>
      ) : (
        <table className="u5-table">
          <thead>
            <tr>
              <th>{tr("策略名称")}</th>
              <th>{tr("类型")}</th>
              <th>{tr("作用对象")}</th>
              <th>{tr("执行动作")}</th>
              <th className="text-right">{tr("状态")}</th>
            </tr>
          </thead>
          <tbody>
            {unifiedRows.map((row) => (
              <tr key={row.id}>
                <td className="font-medium text-[var(--u5-ink)]">{row.name}</td>
                <td className="whitespace-nowrap text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                  {row.kindLabel}
                </td>
                <td className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{row.target}</td>
                <td>
                  {row.zoneAction ? (
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span
                        className={`u5-badge rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${zoneActionBadgeClass(row.zoneAction)}`}
                      >
                        {row.mobileAction}
                      </span>
                      {row.protoPort && (
                        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{row.protoPort}</span>
                      )}
                    </div>
                  ) : (
                    <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{row.action}</span>
                  )}
                </td>
                <td className="text-right">
                  <span
                    className={`u5-badge rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${zoneStatusBadgeClass(row.tone)}`}
                  >
                    {row.status}
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}
