import { tr } from "../../../i18n/index.ts";
import type { MihomoMode, NetworkSnapshot } from "../../../types/network";
import type { LiveTrafficAnalyticsResponse } from "../../../engine/liveAdapter";
import { TrafficRegions } from "../../../components/TrafficRegions";
import { RegionDetailsGrid } from "../../../components/v5/RegionDetailsGrid";
import {
  ActionEmptyState,
  CapsuleSeg,
  DualAreaChart,
  InstrumentPanel,
  InstrumentSkeleton,
  fmtMbps,
} from "../../../components/v5/UniFiPrimitives";
import {
  computeProtocolBreakdown,
  formatPeakMbpsLabel,
  type ProxySubTab,
} from "../ProxyHelpers";
import { ProxyOverviewRail } from "./ProxyOverviewRail";
import { ProxyRankTable } from "./ProxyRankTable";
import type { AnalyticsWin, AppCategoryItem, RankTab } from "./types";

export function ProxyOverviewDesktop({
  snap,
  analytics,
  analyticsWin,
  shownWin,
  refreshing,
  reportFailed,
  totalRules,
  proxyTotal,
  directTotal,
  proxySharePct,
  busyAction,
  coreNodesList,
  protocolBreakdown,
  appCategories,
  proxyDownSeries,
  proxyUpSeries,
  liveSpanLabel,
  chartStartClock,
  peakUpMbps,
  peakDownMbps,
  regionCode,
  setRegionCode,
  setAnalyticsWin,
  rankTab,
  setRankTab,
  rankQuery,
  setRankQuery,
  activeRankRows,
  totalPeriodBytes,
  onSubTabChange,
  onChangeMode,
  onRunDelayTest,
  onInspectFlows,
}: {
  snap: NetworkSnapshot;
  analytics: LiveTrafficAnalyticsResponse | null;
  analyticsWin: AnalyticsWin;
  shownWin: AnalyticsWin;
  refreshing: boolean;
  reportFailed: boolean;
  totalRules: number;
  proxyTotal: string;
  directTotal: string;
  proxySharePct: number | null;
  busyAction: string | null;
  coreNodesList: NetworkSnapshot["usNodes"];
  protocolBreakdown: ReturnType<typeof computeProtocolBreakdown>;
  appCategories: AppCategoryItem[];
  proxyDownSeries: number[];
  proxyUpSeries: number[];
  liveSpanLabel: string;
  chartStartClock: string;
  peakUpMbps: number;
  peakDownMbps: number;
  regionCode: { selected: string; hovered: string };
  setRegionCode: (fn: (prev: { selected: string; hovered: string }) => { selected: string; hovered: string }) => void;
  setAnalyticsWin: (w: AnalyticsWin) => void;
  rankTab: RankTab;
  setRankTab: (tab: RankTab) => void;
  rankQuery: string;
  setRankQuery: (q: string) => void;
  activeRankRows: NonNullable<LiveTrafficAnalyticsResponse["topDomains"]>;
  totalPeriodBytes: number;
  onSubTabChange: (tab: ProxySubTab) => void;
  onChangeMode: (mode: MihomoMode) => Promise<void>;
  onRunDelayTest: () => Promise<void>;
  onInspectFlows: (query: string) => void;
}) {
  const periodSwitcher = (
    <CapsuleSeg
      value={analyticsWin}
      onChange={setAnalyticsWin}
      options={[
        { id: "24h", label: "24H" },
        { id: "7d", label: tr("7 天") },
        { id: "30d", label: tr("30 天") },
        { id: "90d", label: tr("90 天") },
      ]}
    />
  );

  return (
    <div className="grid min-h-0 flex-1 grid-cols-[268px_minmax(0,1fr)] overflow-hidden bg-[var(--u5-canvas)] lg:grid-cols-[312px_minmax(0,1fr)] xl:grid-cols-[328px_minmax(0,1fr)]">
      <ProxyOverviewRail
        snap={snap}
        analyticsWin={shownWin}
        refreshing={refreshing}
        totalRules={totalRules}
        proxyTotal={proxyTotal}
        directTotal={directTotal}
        proxySharePct={proxySharePct}
        busyAction={busyAction}
        coreNodesList={coreNodesList}
        protocolBreakdown={protocolBreakdown}
        appCategories={appCategories}
        analyticsLoaded={Boolean(analytics)}
        reportFailed={reportFailed}
        onSubTabChange={onSubTabChange}
        onChangeMode={onChangeMode}
        onRunDelayTest={onRunDelayTest}
      />

      <main className="u5-pane-scroll flex min-h-0 min-w-0 flex-col gap-5 bg-[var(--u5-canvas)] px-4 py-5 lg:px-8">
        <InstrumentPanel
          title={tr("代理实时吞吐")}
          tone={snap.mihomo.online ? "blue" : "offline"}
          badge={liveSpanLabel}
          badgeTone="default"
          subtitle={tr("实时 {0}", fmtMbps(snap.mihomo.proxyRateMbps))}
          actions={
            <div className="u5-mono flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              <span className="text-[var(--u5-ink-3)]">{tr("峰值")}</span>
              <span className="text-[var(--rate-up)]">↑ {formatPeakMbpsLabel(peakUpMbps)}</span>
              <span className="text-[var(--u5-ink-3)]">/</span>
              <span className="text-[var(--rate-down)]">↓ {formatPeakMbpsLabel(peakDownMbps)}</span>
            </div>
          }
        >
          <div className="[&>div>div:nth-child(2)]:hidden">
            <DualAreaChart
              downSeries={proxyDownSeries}
              upSeries={proxyUpSeries}
              xLabels={[]}
              height={164}
            />
          </div>
          <div className="u5-mono flex items-center justify-between text-[length:var(--u5-fs-xs)] leading-none text-[var(--u5-ink-3)]">
            <span>{chartStartClock}</span>
            <span>{tr("现在")}</span>
          </div>
        </InstrumentPanel>

        <section className="flex flex-col gap-4 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4 shadow-[var(--u5-shadow-card)]">
          {analytics ? (
            <>
              <TrafficRegions
                data={analytics}
                bare
                expandable
                busy={refreshing}
                headerAction={periodSwitcher}
                activeCode={regionCode.hovered || regionCode.selected}
                onSelectCode={(selected) => setRegionCode((prev) => ({ ...prev, selected }))}
              />
              <RegionDetailsGrid
                data={analytics}
                selectedCode={regionCode.selected}
                onSelectCode={(selected) => setRegionCode((prev) => ({ ...prev, selected }))}
                onInspectDomain={onInspectFlows}
              />
            </>
          ) : (
            <div className="flex flex-col gap-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("访问地区")}</span>
                {periodSwitcher}
              </div>
              {reportFailed ? (
                <ActionEmptyState
                  title={tr("该时段统计暂不可用")}
                  detail={tr("网关尚未完成该周期的区域归因汇总，可切换其他时间窗口查看")}
                />
              ) : (
                <InstrumentSkeleton lines={4} minHeightClass="min-h-[180px]" />
              )}
            </div>
          )}
        </section>

        <ProxyRankTable
          rankTab={rankTab}
          setRankTab={setRankTab}
          rankQuery={rankQuery}
          setRankQuery={setRankQuery}
          activeRankRows={activeRankRows}
          totalPeriodBytes={totalPeriodBytes}
          analyticsWin={shownWin}
          refreshing={refreshing}
          onInspectFlows={onInspectFlows}
        />
      </main>
    </div>
  );
}
