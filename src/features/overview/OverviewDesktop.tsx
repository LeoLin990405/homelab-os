import { tr } from "../../i18n/index.ts";
import type { ClientDevice, NetworkSnapshot } from "../../types/network";
import type { PingProbeItem } from "../../engine/policy6Api";
import { KpiMetricTile, fmtGb, fmtMbps, type TelemetryTone } from "../../components/v5/UniFiPrimitives";
import {
  OverviewThroughputPanel,
  OverviewWanSection,
  type LiveAppItem,
  type OverviewChartSeries,
} from "./OverviewWanSection";
import { OverviewClientsSection, type SignalDot } from "./OverviewClientsSection";
import { FleetNodesCard } from "./FleetNodesCard";

export interface OverviewDesktopProps {
  snap: NetworkSnapshot;
  sidebarTab: "wan1" | "tailscale";
  onSidebarTabChange: (tab: "wan1" | "tailscale") => void;
  wifiBand: "2.4G" | "5G";
  onWifiBandChange: (band: "2.4G" | "5G") => void;
  pings: PingProbeItem[] | null;
  onlineClients: ClientDevice[];
  wifiClients: ClientDevice[];
  activeTiles: ClientDevice[];
  topRateClients: ClientDevice[];
  upPorts: number;
  runningDocker: number;
  liveApps: LiveAppItem[];
  chartSeries: OverviewChartSeries;
  total24hGb: number;
  proxySharePct: number;
  signalDots: SignalDot[];
  nvmeDrive: NetworkSnapshot["storage"][number] | undefined;
  sataDrive: NetworkSnapshot["storage"][number] | undefined;
  usLatency: number | undefined;
  measuredWifiCount: number;
  strongWifiCount: number;
  mediumWifiCount: number;
  criticalWifiCount: number;
  weakWifiCount: number;
  clientRate: (c: ClientDevice) => number;
  clientVolume: (c: ClientDevice) => number;
  volumeText: (c: ClientDevice) => string;
  onOpenClients: () => void;
  onOpenClientDetail: (id: string) => void;
  onOpenTopology: () => void;
  onOpenFloorplan: () => void;
  onOpenHardware: () => void;
  onOpenRadio: () => void;
  onOpenProxy: () => void;
  onOpenPolicy?: () => void;
  onOpenSpeed: () => void;
  onOpenDocker: () => void;
  onOpenDrive: () => void;
  onOpenEvents: () => void;
}

export function OverviewDesktop({
  snap,
  sidebarTab,
  onSidebarTabChange,
  wifiBand,
  onWifiBandChange,
  pings,
  onlineClients,
  wifiClients,
  activeTiles,
  topRateClients,
  upPorts,
  runningDocker,
  liveApps,
  chartSeries,
  total24hGb,
  proxySharePct,
  signalDots,
  nvmeDrive,
  sataDrive,
  usLatency,
  measuredWifiCount,
  strongWifiCount,
  mediumWifiCount,
  criticalWifiCount,
  weakWifiCount,
  clientRate,
  clientVolume,
  volumeText,
  onOpenClients,
  onOpenClientDetail,
  onOpenTopology,
  onOpenFloorplan,
  onOpenHardware,
  onOpenRadio,
  onOpenProxy,
  onOpenPolicy,
  onOpenSpeed,
  onOpenDocker,
  onOpenDrive,
  onOpenEvents,
}: OverviewDesktopProps) {
  const cpuLoad = typeof snap.router.cpuLoadPct === "number" ? snap.router.cpuLoadPct : null;
  const cpuTone: TelemetryTone =
    cpuLoad === null ? "default" : cpuLoad >= 80 ? "bad" : cpuLoad >= 60 ? "warn" : "blue";
  const uptimeVal =
    snap.wanUptime !== null ? snap.wanUptime.toFixed(2) : snap.wanOnline ? "100" : "0";
  const sparkPoints = chartSeries.down.slice(-24);
  const tileBtnCls =
    "u5-tactile block w-full text-left rounded-[var(--u5-r-sm)] focus-visible:outline-none focus-visible:shadow-[var(--u5-focus-ring)]";

  return (
    <div className="grid min-h-0 flex-1 grid-cols-[308px_minmax(0,1fr)] overflow-hidden bg-[var(--u5-canvas)] xl:grid-cols-[328px_minmax(0,1fr)]">
      <OverviewWanSection
        snap={snap}
        sidebarTab={sidebarTab}
        onSidebarTabChange={onSidebarTabChange}
        pings={pings}
        upPorts={upPorts}
        onlineCount={onlineClients.length}
        runningDocker={runningDocker}
        total24hGb={total24hGb}
        proxySharePct={proxySharePct}
        usLatency={usLatency}
        liveApps={liveApps}
        nvmeDrive={nvmeDrive}
        sataDrive={sataDrive}
        onOpenHardware={onOpenHardware}
        onOpenRadio={onOpenRadio}
        onOpenClients={onOpenClients}
        onOpenDocker={onOpenDocker}
        onOpenProxy={onOpenProxy}
        onOpenSpeed={onOpenSpeed}
        onOpenDrive={onOpenDrive}
        onOpenEvents={onOpenEvents}
      />

      <div className="u5-pane-scroll flex min-h-0 min-w-0 flex-col justify-start gap-6 bg-[var(--u5-canvas)] px-7 py-5">
        <section className="grid grid-cols-2 gap-3 xl:grid-cols-4">
          <button type="button" onClick={onOpenSpeed} className={tileBtnCls}>
            <KpiMetricTile
              className="h-full bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)] transition-colors hover:bg-[var(--u5-hover)]"
              label={tr("24 小时流量")}
              value={fmtGb(total24hGb)}
              tone="blue"
              sparkline={sparkPoints}
              detail={
                <span className="inline-flex items-center gap-2">
                  <span className="text-[var(--rate-up)]">↑ {fmtMbps(snap.router.wan1UpMbps)}</span>
                  <span className="text-[var(--rate-down)]">↓ {fmtMbps(snap.router.wan1DownMbps)}</span>
                </span>
              }
            />
          </button>

          <button type="button" onClick={onOpenClients} className={tileBtnCls}>
            <KpiMetricTile
              className="h-full bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)] transition-colors hover:bg-[var(--u5-hover)]"
              label={tr("在线终端")}
              value={onlineClients.length}
              unit={tr("台")}
              tone={weakWifiCount > 0 ? "warn" : "ok"}
              detail={`Wi-Fi ${wifiClients.length} · ${tr("弱信号")} ${weakWifiCount}`}
            />
          </button>

          <button type="button" onClick={onOpenHardware} className={tileBtnCls}>
            <KpiMetricTile
              className="h-full bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)] transition-colors hover:bg-[var(--u5-hover)]"
              label={tr("网关核心负载")}
              value={cpuLoad !== null ? cpuLoad.toFixed(0) : "—"}
              unit={cpuLoad !== null ? "%" : undefined}
              tone={cpuTone}
              detail={
                [
                  typeof snap.router.tempC === "number" && snap.router.tempC > 0
                    ? `${Math.round(snap.router.tempC)}°C`
                    : null,
                  typeof snap.router.memUsedGb === "number" && typeof snap.router.memTotalGb === "number"
                    ? `${snap.router.memUsedGb.toFixed(1)}/${snap.router.memTotalGb.toFixed(1)}G`
                    : null,
                ]
                  .filter(Boolean)
                  .join(" · ") || "—"
              }
            />
          </button>

          <button type="button" onClick={onOpenProxy} className={tileBtnCls}>
            <KpiMetricTile
              className="h-full bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)] transition-colors hover:bg-[var(--u5-hover)]"
              label={tr("24h 线路健康")}
              value={uptimeVal}
              unit="%"
              tone={snap.wanOnline ? "ok" : "bad"}
              detail={`${tr("({0}% 代理)", proxySharePct)} · ${snap.mihomo.activeConnections} ${tr("连接")}`}
            />
          </button>
        </section>

        <OverviewThroughputPanel snap={snap} chartSeries={chartSeries} total24hGb={total24hGb} />
        <OverviewClientsSection
          snap={snap}
          onlineClients={onlineClients}
          wifiClients={wifiClients}
          activeTiles={activeTiles}
          topRateClients={topRateClients}
          wifiBand={wifiBand}
          onWifiBandChange={onWifiBandChange}
          signalDots={signalDots}
          measuredWifiCount={measuredWifiCount}
          strongWifiCount={strongWifiCount}
          mediumWifiCount={mediumWifiCount}
          criticalWifiCount={criticalWifiCount}
          weakWifiCount={weakWifiCount}
          proxySharePct={proxySharePct}
          clientRate={clientRate}
          clientVolume={clientVolume}
          volumeText={volumeText}
          onOpenClients={onOpenClients}
          onOpenClientDetail={onOpenClientDetail}
          onOpenTopology={onOpenTopology}
          onOpenFloorplan={onOpenFloorplan}
          onOpenRadio={onOpenRadio}
          onOpenPolicy={onOpenPolicy}
          onOpenEvents={onOpenEvents}
        />
        <FleetNodesCard nodes={snap.fleetNodes} />
      </div>
    </div>
  );
}
