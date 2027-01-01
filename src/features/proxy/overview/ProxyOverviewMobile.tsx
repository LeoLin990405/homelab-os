import { tr } from "../../../i18n/index.ts";
import { IconSearch as Search } from "../../../components/v5/KubaiIcons";
import type { NetworkSnapshot } from "../../../types/network";
import type { LiveTrafficAnalyticsResponse } from "../../../engine/liveAdapter";
import { TrafficRegions } from "../../../components/TrafficRegions";
import { RegionDetailsGrid } from "../../../components/v5/RegionDetailsGrid";
import { fmtBytes } from "../../../engine/regionTraffic";
import {
  DualAreaChart,
  MobileGlassHeader,
  OutlineSeg,
  fmtMbps,
} from "../../../components/v5/UniFiPrimitives";
import { formatPeakMbpsLabel, type ProxySubTab } from "../ProxyHelpers";
import { TargetLabel } from "../ProxyFlowsTab";
import type { AnalyticsWin, RankTab } from "./types";

export function ProxyOverviewMobile({
  snap,
  analytics,
  analyticsWin,
  shownWin,
  setAnalyticsWin,
  reportFailed,
  proxyTotal,
  directTotal,
  proxyDownSeries,
  proxyUpSeries,
  liveSpanLabel,
  chartStartClock,
  peakUpMbps,
  peakDownMbps,
  totalPeriodBytes,
  selectedRegionCode,
  setSelectedRegionCode,
  rankTab,
  setRankTab,
  onSubTabChange,
  onInspectFlows,
}: {
  snap: NetworkSnapshot;
  analytics: LiveTrafficAnalyticsResponse | null;
  analyticsWin: AnalyticsWin;
  shownWin: AnalyticsWin;
  setAnalyticsWin: (w: AnalyticsWin) => void;
  reportFailed: boolean;
  proxyTotal: string;
  directTotal: string;
  proxyDownSeries: number[];
  proxyUpSeries: number[];
  liveSpanLabel: string;
  chartStartClock: string;
  peakUpMbps: number;
  peakDownMbps: number;
  totalPeriodBytes: number;
  selectedRegionCode: string;
  setSelectedRegionCode: (c: string) => void;
  rankTab: RankTab;
  setRankTab: (t: RankTab) => void;
  onSubTabChange: (tab: ProxySubTab) => void;
  onInspectFlows: (query: string) => void;
}) {
  const refreshing = shownWin !== analyticsWin;
  const mobileRankList = rankTab === "rules" ? analytics?.topRules ?? [] : analytics?.topDomains ?? [];

  const mobileRegionSubHeader = (
    <>
      <OutlineSeg
        ariaLabel={tr("代理统计周期")}
        value={analyticsWin}
        onChange={setAnalyticsWin}
        options={[
          { id: "24h", label: "24H" },
          { id: "7d", label: tr("7 天") },
          { id: "30d", label: tr("30 天") },
          { id: "90d", label: tr("90 天") },
        ]}
      />
      <div aria-busy={refreshing} className="u5-swap grid grid-cols-2 gap-2">
        <div className="flex items-center justify-between gap-2 rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-3 py-2">
          <span className="inline-flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--u5-blue)]" />
            {tr("代理累计")}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-blue)]">{proxyTotal}</span>
        </div>
        <div className="flex items-center justify-between gap-2 rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-3 py-2">
          <span className="inline-flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            <span className="h-2 w-2 shrink-0 rounded-full bg-[var(--u5-ok)]" />
            {tr("直连累计")}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ok)]">{directTotal}</span>
        </div>
      </div>
      {reportFailed && (
        <span role="status" className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
          {tr("该时段统计暂不可用")}
        </span>
      )}
    </>
  );

  return (
    <div className="flex w-full flex-col gap-3.5 px-4 py-3">
      <MobileGlassHeader
        title={tr("代理与连接")}
        right={
          <button
            type="button"
            onClick={() => window.dispatchEvent(new CustomEvent("homelab:open-search"))}
            aria-label={tr("全局搜索")}
            className="u5-glass-btn"
          >
            <Search size={17} strokeWidth={1.9} />
          </button>
        }
      />
      <OutlineSeg
        ariaLabel={tr("代理页面切换")}
        value="overview"
        onChange={onSubTabChange}
        options={[
          { id: "overview", label: tr("流向") },
          { id: "policy", label: tr("策略") },
          { id: "flows", label: tr("连接") },
          { id: "mobile", label: tr("手机") },
        ]}
      />

      <section className="u5-m-card flex flex-col gap-2.5 p-4">
        <div className="flex items-center justify-between gap-2">
          <span className="u5-sec-title">{tr("代理实时吞吐")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-blue)]">
            {tr("实时代理 {0}", fmtMbps(snap.mihomo.proxyRateMbps))}
          </span>
        </div>
        <div className="u5-mono flex flex-wrap items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span>{liveSpanLabel}</span>
          <span className="inline-flex items-center gap-1.5">
            <span>{tr("峰值")}</span>
            <span className="text-[var(--rate-up)]">↑ {formatPeakMbpsLabel(peakUpMbps)}</span>
            <span>/</span>
            <span className="text-[var(--rate-down)]">↓ {formatPeakMbpsLabel(peakDownMbps)}</span>
          </span>
        </div>
        <div className="[&>div>div:nth-child(2)]:hidden">
          <DualAreaChart
            downSeries={proxyDownSeries}
            upSeries={proxyUpSeries}
            xLabels={[]}
            height={108}
          />
        </div>
        <div className="u5-mono flex items-center justify-between text-[length:var(--u5-fs-xs)] leading-none text-[var(--u5-ink-3)]">
          <span>{chartStartClock}</span>
          <span>{tr("现在")}</span>
        </div>
      </section>

      <section className="u5-m-card flex flex-col gap-3 p-4">
        {analytics ? (
          <>
            <TrafficRegions
              data={analytics}
              bare
              expandable
              busy={refreshing}
              hideWindowBadge
              subHeader={mobileRegionSubHeader}
              activeCode={selectedRegionCode}
              onSelectCode={setSelectedRegionCode}
            />
            <RegionDetailsGrid
              data={analytics}
              selectedCode={selectedRegionCode}
              onSelectCode={setSelectedRegionCode}
              onInspectDomain={onInspectFlows}
            />
          </>
        ) : (
          <div className="flex flex-col gap-2.5">
            <h2 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("访问地区")}</h2>
            {mobileRegionSubHeader}
            <div className="py-8 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {reportFailed ? tr("该时段统计暂不可用") : tr("正在加载…")}
            </div>
          </div>
        )}
      </section>

      <section className="u5-m-card flex flex-col gap-3 p-4">
        <div className="flex items-center justify-between gap-2">
          <div className="w-[186px]">
            <OutlineSeg
              ariaLabel={tr("热门排行切换")}
              value={rankTab === "rules" ? "rules" : "domains"}
              onChange={(next) => setRankTab(next)}
              options={[
                { id: "domains", label: tr("热门域名") },
                { id: "rules", label: tr("规则命中") },
              ]}
            />
          </div>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{shownWin.toUpperCase()}</span>
        </div>
        <div aria-busy={refreshing} className="u5-swap flex flex-col gap-2.5">
          {mobileRankList.slice(0, 8).map((row) => {
            const sharePct = totalPeriodBytes > 0 ? Math.min(100, (row.total / totalPeriodBytes) * 100) : 0;
            return (
              <button
                key={row.key}
                type="button"
                onClick={() => onInspectFlows(row.label || row.key)}
                className="flex flex-col gap-1 text-left"
              >
                <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-sm)]">
                  <span className="u5-mono min-w-0 flex-1 font-medium text-[var(--u5-ink)]">
                    <TargetLabel text={row.label || row.key} />
                  </span>
                  <span className="u5-mono shrink-0 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{fmtBytes(row.total)}</span>
                </div>
                <div className="h-[4px] w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
                  <div
                    className="h-full rounded-full"
                    style={{
                      width: `${sharePct.toFixed(1)}%`,
                      minWidth: row.total > 0 ? "2px" : undefined,
                      background: row.isProxy ? "var(--u5-blue)" : "var(--u5-ok)",
                    }}
                  />
                </div>
              </button>
            );
          })}
        </div>
      </section>
    </div>
  );
}
