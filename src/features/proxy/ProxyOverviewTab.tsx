import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useRef, useState } from "react";
import type { MihomoMode, NetworkSnapshot } from "../../types/network";
import {
  fetchLiveTrafficAnalytics,
  type LiveTrafficAnalyticsResponse,
} from "../../engine/liveAdapter";
import { fmtGb, rateSpanLabel } from "../../components/v5/UniFiPrimitives";
import {
  computeProtocolBreakdown,
  coreNodesForOverview,
  formatChartStartClock,
  windowTotals,
  type ProxySubTab,
} from "./ProxyHelpers";
import { ProxyOverviewMobile } from "./overview/ProxyOverviewMobile";
import { ProxyOverviewDesktop } from "./overview/ProxyOverviewDesktop";
import type { AnalyticsWin, AppCategoryItem, RankTab } from "./overview/types";

interface ProxyOverviewTabProps {
  snap: NetworkSnapshot;
  compact: boolean;
  totalRules: number;
  busyAction: string | null;
  onSubTabChange: (tab: ProxySubTab) => void;
  onChangeMode: (mode: MihomoMode) => Promise<void>;
  onRunDelayTest: () => Promise<void>;
  onInspectFlows: (query: string) => void;
}

export function ProxyOverviewTab({
  snap,
  compact,
  totalRules,
  busyAction,
  onSubTabChange,
  onChangeMode,
  onRunDelayTest,
  onInspectFlows,
}: ProxyOverviewTabProps) {
  const [analyticsWin, setAnalyticsWin] = useState<AnalyticsWin>("24h");
  const [reportState, setReportState] = useState<{ data: LiveTrafficAnalyticsResponse | null; failed: boolean }>({
    data: null,
    failed: false,
  });
  const reportCache = useRef(new Map<AnalyticsWin, LiveTrafficAnalyticsResponse>());
  const [rankTab, setRankTab] = useState<RankTab>("domains");
  const [rankQuery, setRankQuery] = useState("");
  const [regionCode, setRegionCode] = useState({ selected: "", hovered: "" });

  useEffect(() => {
    setRegionCode({ selected: "", hovered: "" });
    // Keep the previous period on screen until the new one is ready; a period seen before shows at once.
    const cached = reportCache.current.get(analyticsWin);
    setReportState((prev) => ({ data: cached ?? prev.data, failed: false }));
    const ctrl = new AbortController();
    void fetchLiveTrafficAnalytics(analyticsWin, "", "", ctrl.signal).then((res) => {
      if (ctrl.signal.aborted) return;
      if (res && windowTotals(res, analyticsWin)) {
        reportCache.current.set(analyticsWin, res);
        setReportState({ data: res, failed: false });
      } else if (!cached) setReportState({ data: null, failed: true });
    });
    return () => ctrl.abort();
  }, [analyticsWin]);

  // Labels follow the period the figures belong to, not the one still loading.
  const shownWin = (reportState.data?.window as AnalyticsWin | undefined) ?? analyticsWin;
  const refreshing = shownWin !== analyticsWin;
  const totals = windowTotals(reportState.data, shownWin);
  const analytics = totals ? reportState.data : null;

  const protocolBreakdown = useMemo(() => computeProtocolBreakdown(snap.flows), [snap.flows]);
  const proxyDownSeries = useMemo(() => snap.mihomo.proxyRates.map((r) => (r.down * 8) / 1e6), [snap.mihomo.proxyRates]);
  const proxyUpSeries = useMemo(() => snap.mihomo.proxyRates.map((r) => (r.up * 8) / 1e6), [snap.mihomo.proxyRates]);
  const coreNodesList = useMemo(() => coreNodesForOverview(snap.usNodes), [snap.usNodes]);
  const liveSpanLabel = rateSpanLabel(snap.mihomo.proxyRates) || tr("近 40 分钟");
  const chartStartClock = useMemo(
    () => formatChartStartClock(snap.mihomo.proxyRates, snap.sampledAt),
    [snap.mihomo.proxyRates, snap.sampledAt],
  );
  const peakUpMbps = useMemo(
    () => (proxyUpSeries.length > 0 ? Math.max(...proxyUpSeries.filter(Number.isFinite), 0) : -1),
    [proxyUpSeries],
  );
  const peakDownMbps = useMemo(
    () => (proxyDownSeries.length > 0 ? Math.max(...proxyDownSeries.filter(Number.isFinite), 0) : -1),
    [proxyDownSeries],
  );

  const activeRankRows = useMemo(() => {
    const rawRankRows =
      rankTab === "domains"
        ? analytics?.topDomains ?? []
        : rankTab === "rules"
          ? analytics?.topRules ?? []
          : rankTab === "proxies"
            ? analytics?.topProxies ?? []
            : analytics?.topClients ?? [];
    const q = rankQuery.trim().toLowerCase();
    if (!q) return rawRankRows;
    return rawRankRows.filter((r) =>
      `${r.label || ""} ${r.key} ${r.rule || ""} ${r.egress || ""} ${r.country || ""}`.toLowerCase().includes(q),
    );
  }, [analytics, rankTab, rankQuery]);

  const totalPeriodBytes = useMemo(() => {
    if (analytics?.summary) {
      const sumTotal = (analytics.summary.totalUp || 0) + (analytics.summary.totalDown || 0);
      if (sumTotal > 0) return sumTotal;
    }
    return Math.max(1, activeRankRows.reduce((acc, r) => acc + r.total, 0));
  }, [analytics, activeRankRows]);

  const proxyTotal = totals ? fmtGb(totals.proxy) : "—";
  const directTotal = totals ? fmtGb(totals.direct) : "—";
  const proxySharePct =
    totals && totals.proxy + totals.direct > 0
      ? Math.round((totals.proxy / (totals.proxy + totals.direct)) * 1000) / 10
      : null;

  const appCategories: AppCategoryItem[] =
    analytics?.appInsights?.categories && analytics.appInsights.categories.length > 0
      ? analytics.appInsights.categories.slice(0, 6).map((c) => ({
          id: c.id,
          label: c.label,
          gb: c.total / 1073741824,
        }))
      : [];

  if (compact) {
    return (
      <ProxyOverviewMobile
        snap={snap}
        analytics={analytics}
        analyticsWin={analyticsWin}
        shownWin={shownWin}
        setAnalyticsWin={setAnalyticsWin}
        reportFailed={reportState.failed}
        proxyTotal={proxyTotal}
        directTotal={directTotal}
        proxyDownSeries={proxyDownSeries}
        proxyUpSeries={proxyUpSeries}
        liveSpanLabel={liveSpanLabel}
        chartStartClock={chartStartClock}
        peakUpMbps={peakUpMbps}
        peakDownMbps={peakDownMbps}
        totalPeriodBytes={totalPeriodBytes}
        selectedRegionCode={regionCode.selected}
        setSelectedRegionCode={(selected) => setRegionCode((prev) => ({ ...prev, selected }))}
        rankTab={rankTab}
        setRankTab={setRankTab}
        onSubTabChange={onSubTabChange}
        onInspectFlows={onInspectFlows}
      />
    );
  }

  return (
    <ProxyOverviewDesktop
      snap={snap}
      analytics={analytics}
      analyticsWin={analyticsWin}
      shownWin={shownWin}
      refreshing={refreshing}
      reportFailed={reportState.failed}
      totalRules={totalRules}
      proxyTotal={proxyTotal}
      directTotal={directTotal}
      proxySharePct={proxySharePct}
      busyAction={busyAction}
      coreNodesList={coreNodesList}
      protocolBreakdown={protocolBreakdown}
      appCategories={appCategories}
      proxyDownSeries={proxyDownSeries}
      proxyUpSeries={proxyUpSeries}
      liveSpanLabel={liveSpanLabel}
      chartStartClock={chartStartClock}
      peakUpMbps={peakUpMbps}
      peakDownMbps={peakDownMbps}
      regionCode={regionCode}
      setRegionCode={setRegionCode}
      setAnalyticsWin={setAnalyticsWin}
      rankTab={rankTab}
      setRankTab={setRankTab}
      rankQuery={rankQuery}
      setRankQuery={setRankQuery}
      activeRankRows={activeRankRows}
      totalPeriodBytes={totalPeriodBytes}
      onSubTabChange={onSubTabChange}
      onChangeMode={onChangeMode}
      onRunDelayTest={onRunDelayTest}
      onInspectFlows={onInspectFlows}
    />
  );
}
