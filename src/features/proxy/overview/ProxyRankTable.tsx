import { tr } from "../../../i18n/index.ts";
import { DeviceIcon } from "../../../components/DeviceIcon";
import { IconSearch as Search } from "../../../components/v5/KubaiIcons";
import type { LiveTrafficAnalyticsResponse } from "../../../engine/liveAdapter";
import { fmtBytes, fmtCount, regionFlag, regionLabel } from "../../../engine/regionTraffic";
import {
  ActionEmptyState,
  CapsuleSeg,
  InstrumentPanel,
} from "../../../components/v5/UniFiPrimitives";
import { TargetLabel } from "../ProxyFlowsTab";
import type { AnalyticsWin, RankTab } from "./types";

export function ProxyRankTable({
  rankTab,
  setRankTab,
  rankQuery,
  setRankQuery,
  activeRankRows,
  totalPeriodBytes,
  analyticsWin,
  refreshing,
  onInspectFlows,
}: {
  rankTab: RankTab;
  setRankTab: (tab: RankTab) => void;
  rankQuery: string;
  setRankQuery: (q: string) => void;
  activeRankRows: NonNullable<LiveTrafficAnalyticsResponse["topDomains"]>;
  totalPeriodBytes: number;
  analyticsWin: AnalyticsWin;
  refreshing: boolean;
  onInspectFlows: (query: string) => void;
}) {
  return (
    <InstrumentPanel
      title={tr("周期流量排行")}
      badge={analyticsWin.toUpperCase()}
      actions={
        <div className="flex flex-wrap items-center gap-2.5">
          <CapsuleSeg
            className="[&>button]:!px-3.5"
            value={rankTab}
            onChange={(next) => {
              setRankTab(next);
              setRankQuery("");
            }}
            options={[
              { id: "domains", label: tr("热门域名") },
              { id: "rules", label: tr("规则命中") },
              { id: "proxies", label: tr("出口节点") },
              { id: "clients", label: tr("活跃终端") },
            ]}
          />
          <div className="u5-search w-[220px]">
            <Search size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              value={rankQuery}
              onChange={(e) => setRankQuery(e.target.value)}
              placeholder={tr("筛选当前排行")}
              aria-label={tr("筛选流量排行")}
            />
          </div>
        </div>
      }
    >

      <div aria-busy={refreshing} className="u5-swap overflow-x-auto">
        <table className="u5-table u5-ranks w-full table-fixed">
          <colgroup>
            <col />
            {rankTab === "domains" && <col className="w-[96px] xl:w-[106px]" />}
            <col className={rankTab === "domains" ? "w-[16%] xl:w-[14%]" : "w-[18%] xl:w-[15%]"} />
            <col className={rankTab === "domains" ? "w-[12%] xl:w-[14%]" : "w-[14%] xl:w-[16%]"} />
            <col className="w-[140px] xl:w-[156px]" />
            <col className="w-[58px] xl:w-[68px]" />
            <col className="w-[82px] xl:w-[90px]" />
          </colgroup>
          <thead>
            <tr>
              <th>
                {rankTab === "domains"
                  ? tr("目标域名")
                  : rankTab === "rules"
                    ? tr("命中规则")
                    : rankTab === "proxies"
                      ? tr("出口节点 / 策略")
                      : tr("局域网终端")}
              </th>
              {rankTab === "domains" && <th title={tr("直连按目标 IP，代理按出口节点归因")}>{tr("归属地区")}</th>}
              <th>{tr("路由方式")}</th>
              <th>{tr("流量占比")}</th>
              <th className="text-right">{tr("上传 / 下载")}</th>
              <th className="text-right">{tr("连接")}</th>
              <th className="text-right">{tr("{0} 累计", analyticsWin.toUpperCase())}</th>
            </tr>
          </thead>
          <tbody>
            {activeRankRows.length === 0 ? (
              <tr>
                <td colSpan={rankTab === "domains" ? 7 : 6} className="py-4">
                  <ActionEmptyState
                    title={tr("暂无当前周期排行数据")}
                    detail={rankQuery ? tr("未找到匹配「{0}」的流量记录", rankQuery) : tr("当前统计周期内尚无流量排行条目")}
                    actionLabel={rankQuery ? tr("清除筛选") : undefined}
                    onAction={rankQuery ? () => setRankQuery("") : undefined}
                  />
                </td>
              </tr>
            ) : (
              activeRankRows.slice(0, 15).map((row) => {
                const pct = totalPeriodBytes > 0 ? Math.min(100, (row.total / totalPeriodBytes) * 100) : 0;
                const filterTarget = row.label || row.key;
                const flag = row.country ? regionFlag(row.country) : "";
                return (
                  <tr key={row.key} onClick={() => onInspectFlows(filterTarget)} className="cursor-pointer">
                    <td className="u5-mono truncate font-medium text-[var(--u5-ink)]" title={filterTarget}>
                      {rankTab === "domains" ? (
                        <TargetLabel text={filterTarget} />
                      ) : rankTab === "clients" ? (
                        <span className="flex min-w-0 items-center gap-2">
                          <DeviceIcon mac={row.key} ip={row.key} name={filterTarget} size={22} />
                          <span className="truncate">{filterTarget}</span>
                        </span>
                      ) : (
                        <span className="block truncate">{filterTarget}</span>
                      )}
                    </td>
                    {rankTab === "domains" && (
                      <td
                        className="whitespace-nowrap text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]"
                        title={row.country ? (row.isProxy ? tr("{0}（出口归因）", regionLabel(row.country)) : regionLabel(row.country)) : undefined}
                      >
                        {row.country ? (
                          <span className="inline-flex items-center gap-1.5">
                            {flag && <span aria-hidden="true" className="text-[length:var(--u5-fs-base)] leading-none">{flag}</span>}
                            <span>{regionLabel(row.country)}</span>
                          </span>
                        ) : (
                          <span className="text-[var(--u5-ink-3)]">-</span>
                        )}
                      </td>
                    )}
                    <td>
                      <span
                        className={`u5-badge max-w-full whitespace-normal [overflow-wrap:anywhere] ${
                          row.isProxy
                            ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                            : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                        }`}
                      >
                        {row.egress || (row.isProxy ? tr("代理") : tr("直连"))}
                      </span>
                    </td>
                    <td>
                      <div className="h-[5px] w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
                        <div
                          className="h-full rounded-full"
                          style={{
                            width: `${pct.toFixed(1)}%`,
                            minWidth: row.total > 0 ? "2px" : undefined,
                            background: row.isProxy ? "var(--u5-blue)" : "var(--u5-ok)",
                          }}
                        />
                      </div>
                    </td>
                    <td className="u5-mono whitespace-nowrap text-right text-[length:var(--u5-fs-sm)]">
                      <span className="text-[var(--rate-up)]">↑{fmtBytes(row.up)}</span>{" "}
                      <span className="text-[var(--rate-down)]">↓{fmtBytes(row.down)}</span>
                    </td>
                    <td className="u5-mono text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                      {row.conns > 0 ? fmtCount(row.conns) : "-"}
                    </td>
                    <td className="u5-mono text-right font-semibold text-[var(--u5-ink)]">{fmtBytes(row.total)}</td>
                  </tr>
                );
              })
            )}
          </tbody>
        </table>
      </div>
    </InstrumentPanel>
  );
}
