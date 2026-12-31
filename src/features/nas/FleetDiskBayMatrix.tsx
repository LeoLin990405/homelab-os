import { useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeSnapshot, StorageDrive } from "../../types/network";
import { fmtDiskRate, fmtGb, isValidNum } from "../../lib/format";
import {
  ActionEmptyState,
  DriveActivityLeds,
  InstrumentPanel,
  KpiMetricTile,
  PrecisionGauge,
  SegmentedCapacityBar,
} from "../../components/v5/UniFiPrimitives";
import {
  DriveIoSparkline,
  NvmeM2CadWireframe,
  Sata25HddCadWireframe,
  getDriveRootKey,
} from "../drive/DriveOverviewSection";
import {
  formatPowerOnHours,
  resolveDiskHealthLabel,
  type DiskPurposeKey,
} from "../../semantic/index.ts";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import {
  buildFleetDiskBays,
  explainDiskHealth,
  explainDiskPurpose,
  fmtBayCapacity,
  type UnifiedDiskBay,
} from "./fleetDiskBayHelpers";

function DiskBayCard({
  bay,
  history,
  isGwSelected,
  onSelectGatewayRoot,
  onOpenGatewayFiles,
}: {
  bay: UnifiedDiskBay;
  history?: { r: Array<number | undefined>; w: Array<number | undefined> };
  isGwSelected: boolean;
  onSelectGatewayRoot?: (root: "nvme" | "sata") => void;
  onOpenGatewayFiles?: (d: StorageDrive) => void;
}) {
  const isNvmeLike = bay.kind === "nvme" || bay.kind === "ssd";
  const healthMeta = resolveDiskHealthLabel(bay.health, bay.sleeping);
  const powerTime = formatPowerOnHours(bay.powerOnHours);
  const capLabel = fmtBayCapacity(bay.sizeGb);
  const gwRoot = bay.gatewayDrive ? getDriveRootKey(bay.gatewayDrive) : undefined;
  const usedPct =
    typeof bay.usedGb === "number" && typeof bay.sizeGb === "number" && bay.sizeGb > 0
      ? Math.min(100, Math.round((bay.usedGb / bay.sizeGb) * 100))
      : null;

  const rSeries =
    (history?.r.length ?? 0) >= 2
      ? history!.r
      : [undefined, isValidNum(bay.readMBs) && bay.readMBs >= 0 ? bay.readMBs : undefined];
  const wSeries =
    (history?.w.length ?? 0) >= 2
      ? history!.w
      : [undefined, isValidNum(bay.writeMBs) && bay.writeMBs >= 0 ? bay.writeMBs : undefined];

  const tempTip = bay.sleeping
    ? tr("机械硬盘已停转待机，为防止唤醒马达暂不读取盘体温度")
    : typeof bay.tempC === "number" && bay.tempC > 0
      ? bay.tempC >= 55
        ? tr("当前 SMART 盘温 {0}°C 偏高（建议维持在 50°C 以下以延长寿命）", Math.round(bay.tempC))
        : tr("当前 SMART 盘温 {0}°C，处于健康散热范围", Math.round(bay.tempC))
      : tr("暂未获取到该硬盘的温度传感器读数");

  return (
    <div
      onClick={bay.gatewayDrive && gwRoot && onSelectGatewayRoot ? () => onSelectGatewayRoot(gwRoot) : undefined}
      onDoubleClick={bay.gatewayDrive && onOpenGatewayFiles ? () => onOpenGatewayFiles(bay.gatewayDrive!) : undefined}
      className={`flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border bg-[var(--u5-subtle)]/35 px-4 py-3 transition-colors duration-150 ${
        isGwSelected ? "border-[var(--u5-blue)] bg-[var(--u5-selected)]/35" : "border-[var(--u5-hairline)]"
      } ${bay.gatewayDrive ? "cursor-pointer hover:border-[var(--u5-border-strong)]" : ""}`}
    >
      <div className="flex min-h-[44px] items-center justify-between gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{bay.hostName}</span>
            <ModernTooltip content={explainDiskPurpose(bay.purposeKey)}>
              <span className="u5-badge cursor-help bg-[var(--u5-selected)] text-[var(--u5-blue)]">
                {bay.purposeLabel}
              </span>
            </ModernTooltip>
            <DriveActivityLeds
              readMBs={bay.sleeping ? 0 : (bay.readMBs ?? 0)}
              writeMBs={bay.sleeping ? 0 : (bay.writeMBs ?? 0)}
              sleeping={bay.sleeping}
            />
          </div>
          <div className="flex flex-wrap items-baseline gap-x-2 text-[length:var(--u5-fs-xs)]">
            <span className="font-semibold text-[var(--u5-ink)]">
              {bay.kind === "nvme" ? tr("NVMe 固态") : bay.kind === "ssd" ? tr("SATA 固态") : tr("机械硬盘")} · {bay.device}
            </span>
            <ModernTooltip content={bay.gatewayDrive ? tr("{0} · 单击切换空间分析，双击进入文件浏览", bay.model) : bay.model}>
              <span className="u5-mono cursor-help truncate text-[var(--u5-ink-3)]">{bay.model}</span>
            </ModernTooltip>
          </div>
        </div>

        <div className="flex shrink-0 items-center justify-end">
          {isNvmeLike ? (
            <div className="h-[26px] w-[90px]">
              <NvmeM2CadWireframe active={!bay.sleeping} />
            </div>
          ) : (
            <div className="h-[42px] w-[60px]">
              <Sata25HddCadWireframe awake={!bay.sleeping} />
            </div>
          )}
        </div>
      </div>

      {usedPct !== null && bay.usedGb !== undefined && bay.sizeGb !== undefined && (
        <div className="flex flex-col gap-1">
          <div className="u5-mono flex justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>{tr("已用 {0} / {1}", fmtGb(bay.usedGb), fmtGb(bay.sizeGb))}</span>
            <span className="text-[var(--u5-blue)]">{usedPct}%</span>
          </div>
          <div className="u5-meter-track">
            <div
              className={`u5-meter-fill ${usedPct > 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]"}`}
              style={{ transform: `scaleX(${Math.max(0.03, usedPct / 100)})` }}
            />
          </div>
        </div>
      )}

      <DriveIoSparkline readSeries={rSeries} writeSeries={wSeries} standby={bay.sleeping} />

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--u5-hairline)] pt-2 text-[length:var(--u5-fs-xs)]">
        <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5">
          <span className={bay.sleeping ? "text-[var(--u5-ok)]" : bay.kind === "nvme" ? "text-[var(--u5-blue)]" : "text-[var(--u5-ok)]"}>
            {bay.sleeping ? tr("休眠停转") : bay.kind === "nvme" ? tr("全闪运行") : tr("旋转运行")}
          </span>
          {!bay.sleeping && (isValidNum(bay.readMBs) || isValidNum(bay.writeMBs)) && (
            <span className="u5-mono text-[var(--u5-ink-3)]">
              <span className="text-[var(--u5-ok)]">{tr("读")} {fmtDiskRate(bay.readMBs)}</span>{" "}
              <span className="text-[var(--u5-blue)]">{tr("写")} {fmtDiskRate(bay.writeMBs)}</span>
            </span>
          )}
          <ModernTooltip content={tempTip}>
            <span
              className={`u5-mono cursor-help font-medium ${
                bay.sleeping
                  ? "text-[var(--u5-ink-3)]"
                  : typeof bay.tempC === "number" && bay.tempC >= 55
                    ? "text-[var(--u5-warn)]"
                    : "text-[var(--u5-ink-2)]"
              }`}
            >
              {bay.sleeping ? tr("停转待机") : typeof bay.tempC === "number" && bay.tempC > 0 ? `${Math.round(bay.tempC)}°C` : "—"}
            </span>
          </ModernTooltip>
          {capLabel && <span className="u5-mono text-[var(--u5-ink-3)]">{capLabel}</span>}
        </div>
        <div className="flex items-center gap-2 whitespace-nowrap">
          {powerTime && (
            <ModernTooltip content={tr("SMART 累计通电时长：{0} 小时", Math.round(bay.powerOnHours ?? 0))}>
              <span className="u5-mono cursor-help text-[var(--u5-ink-3)]">{powerTime}</span>
            </ModernTooltip>
          )}
          <ModernTooltip content={explainDiskHealth(bay)}>
            <span className={`cursor-help font-medium ${healthMeta.toneCls}`}>{healthMeta.label}</span>
          </ModernTooltip>
        </div>
      </div>
    </div>
  );
}

export function FleetDiskBayMatrix({
  spoke,
  fleetNodes,
  gatewayDrives,
  gatewayLabel,
  diskIoHistory,
  activeGatewayRoot,
  onSelectGatewayRoot,
  onOpenGatewayFiles,
}: {
  spoke?: SpokeSnapshot;
  fleetNodes?: FleetNode[];
  gatewayDrives: StorageDrive[];
  gatewayLabel?: string;
  diskIoHistory?: Record<string, { r: Array<number | undefined>; w: Array<number | undefined> }>;
  activeGatewayRoot?: "nvme" | "sata";
  onSelectGatewayRoot?: (root: "nvme" | "sata") => void;
  onOpenGatewayFiles?: (d: StorageDrive) => void;
}) {
  const [purposeFilter, setPurposeFilter] = useState<"all" | DiskPurposeKey>("all");
  const [hostFilter, setHostFilter] = useState("all");
  const [fleetIoHistory, setFleetIoHistory] = useState<
    Record<string, { r: Array<number | undefined>; w: Array<number | undefined> }>
  >({});

  const bays = useMemo(
    () => buildFleetDiskBays({ spoke, fleetNodes, gatewayDrives, gatewayLabel }),
    [spoke, fleetNodes, gatewayDrives, gatewayLabel],
  );

  useEffect(() => {
    setFleetIoHistory((prev) => {
      const next: Record<string, { r: Array<number | undefined>; w: Array<number | undefined> }> = { ...prev };
      for (const b of bays) {
        if (b.gatewayDrive) continue;
        const cur = next[b.key] ?? { r: [], w: [] };
        const rSample = !b.sleeping && isValidNum(b.readMBs) && b.readMBs >= 0 ? +b.readMBs.toFixed(4) : undefined;
        const wSample = !b.sleeping && isValidNum(b.writeMBs) && b.writeMBs >= 0 ? +b.writeMBs.toFixed(4) : undefined;
        next[b.key] = {
          r: [...cur.r, rSample].slice(-24),
          w: [...cur.w, wSample].slice(-24),
        };
      }
      return next;
    });
  }, [bays]);

  const purposeTabs = useMemo(() => {
    const map = new Map<DiskPurposeKey, { key: DiskPurposeKey; label: string; count: number }>();
    for (const b of bays) {
      const cur = map.get(b.purposeKey);
      if (cur) cur.count += 1;
      else map.set(b.purposeKey, { key: b.purposeKey, label: b.purposeLabel, count: 1 });
    }
    return Array.from(map.values());
  }, [bays]);

  const hosts = useMemo(() => {
    const map = new Map<string, { id: string; name: string; count: number }>();
    for (const b of bays) {
      if (purposeFilter !== "all" && b.purposeKey !== purposeFilter) continue;
      const cur = map.get(b.hostId);
      if (cur) cur.count += 1;
      else map.set(b.hostId, { id: b.hostId, name: b.hostName, count: 1 });
    }
    return Array.from(map.values());
  }, [bays, purposeFilter]);

  const visibleBays = useMemo(
    () =>
      bays.filter((b) => {
        if (purposeFilter !== "all" && b.purposeKey !== purposeFilter) return false;
        if (hostFilter !== "all" && b.hostId !== hostFilter) return false;
        return true;
      }),
    [bays, purposeFilter, hostFilter],
  );

  const stats = useMemo(() => {
    let active = 0;
    let sleeping = 0;
    let nvme = 0;
    let activeHdd = 0;
    let maxTemp = 0;
    for (const b of bays) {
      if (b.sleeping) sleeping += 1;
      else active += 1;
      if (b.kind === "nvme" || b.kind === "ssd") nvme += 1;
      else if (!b.sleeping) activeHdd += 1;
      if (!b.sleeping && typeof b.tempC === "number" && b.tempC > maxTemp) {
        maxTemp = b.tempC;
      }
    }
    return { total: bays.length, active, sleeping, nvme, activeHdd, maxTemp };
  }, [bays]);

  if (bays.length === 0) return null;

  return (
    <InstrumentPanel
      title={tr("全网物理硬盘实时监控墙")}
      badge={tr("{0} 块物理盘", stats.total)}
      badgeTone="blue"
      tone={stats.maxTemp >= 55 ? "warn" : "ok"}
    >
      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <KpiMetricTile
          label={tr("固态介质 (NVMe / SSD)")}
          value={stats.nvme}
          unit={tr("块")}
          tone="blue"
          detail={tr("全闪常驻高吞吐通道")}
        />
        <KpiMetricTile
          label={tr("在线运行盘")}
          value={stats.active}
          unit={`/ ${stats.total}`}
          tone="ok"
          detail={tr("实时 SMART 与 I/O 遥测")}
        />
        <KpiMetricTile
          label={tr("休眠停转机械盘")}
          value={stats.sleeping}
          unit={tr("块")}
          tone={stats.sleeping > 0 ? "ok" : "offline"}
          detail={stats.sleeping > 0 ? tr("跳过轮询避免唤醒马达") : tr("当前无停转休眠盘")}
        />
        <PrecisionGauge
          label={tr("在线最高盘温")}
          value={Math.round(stats.maxTemp)}
          max={75}
          unit="°C"
          displayValue={stats.maxTemp > 0 ? `${Math.round(stats.maxTemp)}` : "—"}
          sublabel={stats.maxTemp >= 55 ? tr("超过 55°C 警戒线") : tr("处于 55°C 安全阈值内")}
          warnAt={50}
          badAt={58}
          tone={stats.maxTemp <= 0 ? "offline" : undefined}
        />
      </div>

      <SegmentedCapacityBar
        total={stats.total}
        heightClass="h-2"
        segments={[
          { id: "nvme", label: tr("固态介质"), value: stats.nvme, tone: "blue", displayValue: tr("{0} 块", stats.nvme) },
          { id: "hdd-active", label: tr("活跃机械盘"), value: stats.activeHdd, tone: "ok", displayValue: tr("{0} 块", stats.activeHdd) },
          { id: "hdd-sleep", label: tr("休眠停转"), value: stats.sleeping, tone: "warn", displayValue: tr("{0} 块", stats.sleeping) },
        ]}
      />

      <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3">
        <div className="flex flex-wrap items-center gap-1 text-[length:var(--u5-fs-xs)]">
          <span className="mr-1 text-[var(--u5-ink-3)]">{tr("按用途")}</span>
          <button
            type="button"
            onClick={() => {
              setPurposeFilter("all");
              setHostFilter("all");
            }}
            className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium ${
              purposeFilter === "all"
                ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
            }`}
          >
            {tr("全部用途")} ({stats.total})
          </button>
          {purposeTabs.map((p) => (
            <button
              key={p.key}
              type="button"
              onClick={() => {
                setPurposeFilter(p.key);
                setHostFilter("all");
              }}
              className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium ${
                purposeFilter === p.key
                  ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                  : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
              }`}
            >
              {p.label} ({p.count})
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-1 text-[length:var(--u5-fs-xs)]">
          <span className="mr-1 text-[var(--u5-ink-3)]">{tr("按机型")}</span>
          <button
            type="button"
            onClick={() => setHostFilter("all")}
            className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium ${
              hostFilter === "all"
                ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
            }`}
          >
            {tr("全部机型")}
          </button>
          {hosts.map((h) => (
            <button
              key={h.id}
              type="button"
              onClick={() => setHostFilter(h.id)}
              className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium ${
                hostFilter === h.id
                  ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                  : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
              }`}
            >
              {h.name} ({h.count})
            </button>
          ))}
        </div>
      </div>

      {visibleBays.length === 0 ? (
        <ActionEmptyState
          title={tr("当前筛选条件下暂无硬盘")}
          detail={tr("可重置用途与机型筛选以查看全网全部物理盘位")}
          actionLabel={tr("重置筛选")}
          onAction={() => {
            setPurposeFilter("all");
            setHostFilter("all");
          }}
        />
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {visibleBays.map((b) => {
            const gwRoot = b.gatewayDrive ? getDriveRootKey(b.gatewayDrive) : undefined;
            const history = b.gatewayDrive ? diskIoHistory?.[b.gatewayDrive.id] : fleetIoHistory[b.key];
            return (
              <DiskBayCard
                key={b.key}
                bay={b}
                history={history}
                isGwSelected={Boolean(gwRoot && activeGatewayRoot === gwRoot)}
                onSelectGatewayRoot={onSelectGatewayRoot}
                onOpenGatewayFiles={onOpenGatewayFiles}
              />
            );
          })}
        </div>
      )}
    </InstrumentPanel>
  );
}
