import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeSnapshot, StorageDrive } from "../../types/network";
import { fmtGb, isValidNum } from "../../lib/format";
import { DriveActivityLeds } from "../../components/v5/UniFiPrimitives";
import {
  DriveIoSparkline,
  NvmeM2CadWireframe,
  Sata25HddCadWireframe,
  getDriveRootKey,
} from "../drive/DriveOverviewSection";
import { mergeNasNodes } from "./mergeNasNodes";
import { formatPowerOnHours, resolveDiskHealthLabel } from "../../semantic/index.ts";

interface UnifiedDiskBay {
  key: string;
  hostId: string;
  hostName: string;
  device: string;
  model: string;
  kind: "nvme" | "ssd" | "hdd";
  sleeping: boolean;
  tempC?: number;
  sizeGb?: number;
  usedGb?: number;
  health?: string;
  healthPct?: number;
  powerOnHours?: number;
  readMBs?: number;
  writeMBs?: number;
  gatewayDrive?: StorageDrive;
}

function classifyDiskKind(name: string, model?: string, powerState?: string): "nvme" | "ssd" | "hdd" {
  const hay = `${name} ${model || ""} ${powerState || ""}`.toLowerCase();
  if (hay.includes("nvme")) return "nvme";
  if (hay.includes("ssd") || hay.includes("solid state") || hay.includes("kingston") || hay.includes("samsung 8") || hay.includes("crucial mx")) {
    return "ssd";
  }
  return "hdd";
}

function fmtCapacity(gb?: number): string {
  if (typeof gb !== "number" || gb <= 0) return "";
  return gb >= 1000 ? `${(gb / 1000).toFixed(1)} TB` : `${Math.round(gb)} GB`;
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
  const [hostFilter, setHostFilter] = useState("all");

  const bays = useMemo<UnifiedDiskBay[]>(() => {
    const out: UnifiedDiskBay[] = [];
    const nasList = mergeNasNodes(spoke?.nas, fleetNodes);
    for (const nas of nasList) {
      const hostName = nas.name || nas.profile.toUpperCase();
      const rawDisks = (nas.disks ?? []).filter(
        (d) => !/^(md\d+|dm-\d+|loop\d+|zram\d+|mmcblk\d+)/i.test(d.name),
      );
      for (const d of rawDisks) {
        const kind = classifyDiskKind(d.name, d.model, d.powerState);
        const sleeping =
          !nas.online ||
          d.powerState === "standby" ||
          d.powerState === "sleeping";
        out.push({
          key: `${nas.profile}:${d.name}`,
          hostId: nas.profile.toLowerCase(),
          hostName,
          device: d.name,
          model: (d.model || d.name).trim(),
          kind,
          sleeping,
          tempC: d.tempC,
          sizeGb: d.sizeGb,
          health: d.health,
          powerOnHours: d.powerOnHours,
        });
      }
    }

    const gwName = gatewayLabel || tr("主路由网关");
    for (const gd of gatewayDrives) {
      const isNvme = gd.interface.toLowerCase().includes("nvme");
      const sleeping = gd.state === "standby";
      out.push({
        key: `gw:${gd.id}`,
        hostId: "gateway",
        hostName: gwName,
        device: isNvme ? "NVMe M.2" : 'SATA 2.5"',
        model: gd.model || gd.name,
        kind: isNvme ? "nvme" : "hdd",
        sleeping,
        tempC: isValidNum(gd.tempC) && gd.tempC > 0 ? gd.tempC : undefined,
        sizeGb: gd.totalGb,
        usedGb: gd.usedGb,
        health: isValidNum(gd.healthPct) && gd.healthPct >= 80 ? "PASSED" : isValidNum(gd.healthPct) ? "WARN" : undefined,
        healthPct: gd.healthPct,
        readMBs: gd.readMBs,
        writeMBs: gd.writeMBs,
        gatewayDrive: gd,
      });
    }
    return out;
  }, [spoke?.nas, fleetNodes, gatewayDrives, gatewayLabel]);

  const hosts = useMemo(() => {
    const map = new Map<string, { id: string; name: string; count: number }>();
    for (const b of bays) {
      const cur = map.get(b.hostId);
      if (cur) cur.count += 1;
      else map.set(b.hostId, { id: b.hostId, name: b.hostName, count: 1 });
    }
    return Array.from(map.values());
  }, [bays]);

  const visibleBays = useMemo(
    () => (hostFilter === "all" ? bays : bays.filter((b) => b.hostId === hostFilter)),
    [bays, hostFilter],
  );

  const stats = useMemo(() => {
    let active = 0;
    let sleeping = 0;
    let healthy = 0;
    let maxTemp = 0;
    for (const b of bays) {
      if (b.sleeping) sleeping += 1;
      else active += 1;
      if (b.health === "PASSED" || b.health === "OK" || (typeof b.healthPct === "number" && b.healthPct >= 80)) {
        healthy += 1;
      }
      if (!b.sleeping && typeof b.tempC === "number" && b.tempC > maxTemp) {
        maxTemp = b.tempC;
      }
    }
    return { total: bays.length, active, sleeping, healthy, maxTemp };
  }, [bays]);

  if (bays.length === 0) return null;

  return (
    <section className="flex flex-col gap-3.5 border-t border-[var(--u5-hairline)] pt-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-2.5">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("全网物理硬盘实时监控墙")} ({stats.total})
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">
            {tr("运行 {0} 块", stats.active)}
          </span>
          {stats.sleeping > 0 && (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("休眠停转 {0} 块", stats.sleeping)}
            </span>
          )}
          {stats.maxTemp > 0 && (
            <span className={`u5-mono text-[length:var(--u5-fs-xs)] ${stats.maxTemp >= 55 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-3)]"}`}>
              {tr("最高盘温 {0}°C", Math.round(stats.maxTemp))}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1 text-[length:var(--u5-fs-xs)]">
          <button
            type="button"
            onClick={() => setHostFilter("all")}
            className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 ${
              hostFilter === "all"
                ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
            }`}
          >
            {tr("全部盘位")} ({stats.total})
          </button>
          {hosts.map((h) => (
            <button
              key={h.id}
              type="button"
              onClick={() => setHostFilter(h.id)}
              className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 ${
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

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
        {visibleBays.map((b) => {
          const isNvmeLike = b.kind === "nvme" || b.kind === "ssd";
          const healthMeta = resolveDiskHealthLabel(b.health, b.sleeping);
          const powerTime = formatPowerOnHours(b.powerOnHours);
          const capLabel = fmtCapacity(b.sizeGb);
          const gwRoot = b.gatewayDrive ? getDriveRootKey(b.gatewayDrive) : undefined;
          const isGwSelected = Boolean(gwRoot && activeGatewayRoot === gwRoot);
          const usedPct =
            typeof b.usedGb === "number" && typeof b.sizeGb === "number" && b.sizeGb > 0
              ? Math.min(100, Math.round((b.usedGb / b.sizeGb) * 100))
              : null;

          return (
            <div
              key={b.key}
              onClick={b.gatewayDrive && gwRoot && onSelectGatewayRoot ? () => onSelectGatewayRoot(gwRoot) : undefined}
              onDoubleClick={b.gatewayDrive && onOpenGatewayFiles ? () => onOpenGatewayFiles(b.gatewayDrive!) : undefined}
              className={`flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border bg-[var(--u5-surface)] px-4 py-3 transition ${
                isGwSelected
                  ? "border-[var(--u5-blue)]"
                  : "border-[var(--u5-hairline)]"
              } ${b.gatewayDrive ? "cursor-pointer hover:border-[var(--u5-ink-3)]" : ""}`}
            >
              <div className="flex min-h-[44px] items-center justify-between gap-3">
                <div className="flex min-w-0 flex-1 flex-col gap-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">{b.hostName}</span>
                    <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                      {b.kind === "nvme" ? tr("NVMe 固态") : b.kind === "ssd" ? tr("SATA 固态") : tr("机械硬盘")} · {b.device}
                    </span>
                    <DriveActivityLeds
                      readMBs={b.sleeping ? 0 : (b.readMBs ?? 0.2)}
                      writeMBs={b.sleeping ? 0 : (b.writeMBs ?? 0.1)}
                      sleeping={b.sleeping}
                    />
                  </div>
                  <div className="truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]" title={b.model}>
                    {b.model}
                  </div>
                </div>

                <div className="flex shrink-0 items-center justify-end">
                  {isNvmeLike ? (
                    <div className="h-[26px] w-[92px]">
                      <NvmeM2CadWireframe active={!b.sleeping} />
                    </div>
                  ) : (
                    <div className="h-[42px] w-[60px]">
                      <Sata25HddCadWireframe awake={!b.sleeping} />
                    </div>
                  )}
                </div>
              </div>

              {usedPct !== null && b.usedGb !== undefined && b.sizeGb !== undefined && (
                <div className="flex flex-col gap-1">
                  <div className="flex justify-between u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    <span>{tr("已用 {0} / {1}", fmtGb(b.usedGb), fmtGb(b.sizeGb))}</span>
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

              {b.gatewayDrive && (
                <DriveIoSparkline
                  readSeries={
                    (diskIoHistory?.[b.gatewayDrive.id]?.r.length ?? 0) >= 2
                      ? diskIoHistory![b.gatewayDrive.id].r
                      : [undefined, isValidNum(b.readMBs) && b.readMBs >= 0 ? b.readMBs : undefined]
                  }
                  writeSeries={
                    (diskIoHistory?.[b.gatewayDrive.id]?.w.length ?? 0) >= 2
                      ? diskIoHistory![b.gatewayDrive.id].w
                      : [undefined, isValidNum(b.writeMBs) && b.writeMBs >= 0 ? b.writeMBs : undefined]
                  }
                  standby={b.sleeping}
                />
              )}

              <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--u5-hairline)] pt-2 text-[length:var(--u5-fs-xs)]">
                <div className="flex flex-wrap items-center gap-x-2.5 gap-y-0.5">
                  <span className={b.sleeping ? "text-[var(--u5-ok)]" : b.kind === "nvme" ? "text-[var(--u5-blue)]" : "text-[var(--u5-ok)]"}>
                    {b.sleeping ? tr("休眠停转") : b.kind === "nvme" ? tr("全闪运行") : tr("旋转运行")}
                  </span>
                  <span className={`u5-mono font-medium ${b.sleeping ? "text-[var(--u5-ink-3)]" : typeof b.tempC === "number" && b.tempC >= 55 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}`}>
                    {b.sleeping ? tr("停转待机") : typeof b.tempC === "number" && b.tempC > 0 ? `${Math.round(b.tempC)}°C` : "—"}
                  </span>
                  {capLabel && <span className="u5-mono text-[var(--u5-ink-3)]">{capLabel}</span>}
                </div>
                <div className="flex items-center gap-2.5 whitespace-nowrap">
                  {powerTime && <span className="text-[var(--u5-ink-3)]">{powerTime}</span>}
                  <span className={`font-medium ${healthMeta.toneCls}`}>{healthMeta.label}</span>
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}
