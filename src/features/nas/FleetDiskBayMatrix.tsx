import { useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeSnapshot, StorageDrive } from "../../types/network";
import { fmtDiskRate, fmtGb, isValidNum } from "../../lib/format";
import { DriveActivityLeds } from "../../components/v5/UniFiPrimitives";
import {
  DriveIoSparkline,
  NvmeM2CadWireframe,
  Sata25HddCadWireframe,
  getDriveRootKey,
} from "../drive/DriveOverviewSection";
import { mergeNasNodes } from "./mergeNasNodes";
import {
  formatPowerOnHours,
  resolveDiskHealthLabel,
  resolveDiskPurpose,
  type DiskPurposeKey,
} from "../../semantic/index.ts";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";

interface UnifiedDiskBay {
  key: string;
  hostId: string;
  hostName: string;
  purposeKey: DiskPurposeKey;
  purposeLabel: string;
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

function classifyDiskKind(name: string, model?: string, kind?: string, powerState?: string): "nvme" | "ssd" | "hdd" {
  const k = (kind || "").toLowerCase();
  if (k === "nvme" || k === "ssd" || k === "hdd") return k;
  const hay = `${name} ${model || ""} ${powerState || ""}`.toLowerCase();
  if (hay.includes("nvme") || hay.includes("apple ssd")) return "nvme";
  if (hay.includes("ssd") || hay.includes("solid state") || hay.includes("kingston") || hay.includes("samsung 8") || hay.includes("crucial mx")) {
    return "ssd";
  }
  return "hdd";
}

function fmtCapacity(gb?: number): string {
  if (typeof gb !== "number" || gb <= 0) return "";
  return gb >= 1000 ? `${(gb / 1000).toFixed(1)} TB` : `${Math.round(gb)} GB`;
}

function explainDiskPurpose(key: DiskPurposeKey): string {
  switch (key) {
    case "ai-flash":
      return tr("全闪存储层：承接热数据、知识库索引与向量检索，24 小时低延迟在线");
    case "nas-archive":
      return tr("NAS 温冷归档层：承接大容量 PDF 原件、备份与冷数据，空闲可自动休眠");
    case "compute":
      return tr("计算集群节点本地盘：用于容器镜像、编译缓存与弹性任务运行");
    case "gateway":
      return tr("主路由本机存储：用于局域网 SMBv3 共享、配置与边缘文件暂存");
    default:
      return tr("工作站/桌面节点本地固态硬盘");
  }
}

function explainDiskHealth(bay: UnifiedDiskBay): string {
  const h = (bay.health || "").trim().toUpperCase();
  if (h === "PASSED" || h === "OK" || h === "HEALTHY") {
    return isValidNum(bay.healthPct)
      ? tr("SMART 自检通过，当前评估剩余健康度 {0}%", bay.healthPct)
      : tr("SMART 硬件自检通过，未检测到坏道或临界告警");
  }
  if (h === "FAILED" || h === "BAD" || h === "WARN" || h === "WARNING") {
    return isValidNum(bay.healthPct)
      ? tr("SMART 检测到健康告警（评估剩余 {0}%），建议尽快检查盘体并备份数据", bay.healthPct)
      : tr("SMART 检测到硬件健康告警，建议立即排查并迁移关键数据");
  }
  if (bay.sleeping) {
    return tr("机械硬盘当前处于停转休眠状态，为避免唤醒盘片已跳过本轮 SMART 轮询");
  }
  return tr("当前设备未返回完整 SMART 指标（可能受限于桥接芯片或主机权限）");
}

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
  const capLabel = fmtCapacity(bay.sizeGb);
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
              <span className="cursor-help truncate u5-mono text-[var(--u5-ink-3)]">
                {bay.model}
              </span>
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
          <div className="flex justify-between u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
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
            <span className={`u5-mono cursor-help font-medium ${bay.sleeping ? "text-[var(--u5-ink-3)]" : typeof bay.tempC === "number" && bay.tempC >= 55 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}`}>
              {bay.sleeping ? tr("停转待机") : typeof bay.tempC === "number" && bay.tempC > 0 ? `${Math.round(bay.tempC)}°C` : "—"}
            </span>
          </ModernTooltip>
          {capLabel && <span className="u5-mono text-[var(--u5-ink-3)]">{capLabel}</span>}
        </div>
        <div className="flex items-center gap-2 whitespace-nowrap">
          {powerTime && (
            <ModernTooltip content={tr("SMART 累计通电时长：{0} 小时", Math.round(bay.powerOnHours ?? 0))}>
              <span className="cursor-help text-[var(--u5-ink-3)]">{powerTime}</span>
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

  const bays = useMemo<UnifiedDiskBay[]>(() => {
    const out: UnifiedDiskBay[] = [];
    const seenHosts = new Set<string>();
    const fleetById = new Map((fleetNodes ?? []).map((n) => [n.id.toLowerCase(), n]));

    // 1. All NAS physical disks
    const nasList = mergeNasNodes(spoke?.nas, fleetNodes);
    for (const nas of nasList) {
      const hid = nas.profile.toLowerCase();
      seenHosts.add(hid);
      const fn = fleetById.get(hid);
      const hostName = fn?.name || nas.name || nas.profile.toUpperCase();
      const purpose = resolveDiskPurpose({ hostId: hid, group: fn?.group, tags: fn?.tags });
      const rawDisks = (nas.disks ?? []).filter(
        (d) => !/^(md\d+|dm-\d+|loop\d+|zram\d+|mmcblk\d+)/i.test(d.name),
      );
      for (const d of rawDisks) {
        const kind = classifyDiskKind(d.name, d.model, undefined, d.powerState);
        const sleeping = !nas.online || d.powerState === "standby" || d.powerState === "sleeping";
        out.push({
          key: `nas:${hid}:${d.name}`,
          hostId: hid,
          hostName,
          purposeKey: purpose.key,
          purposeLabel: purpose.label,
          device: d.name,
          model: (d.model || d.name).trim(),
          kind,
          sleeping,
          tempC: d.tempC,
          sizeGb: d.sizeGb,
          health: d.health,
          powerOnHours: d.powerOnHours,
          readMBs: sleeping ? 0 : d.readMBs,
          writeMBs: sleeping ? 0 : d.writeMBs,
        });
      }
    }

    // 2. Non-NAS fleet hosts' NVMe / SSD disks (MacBook Pro M5, Mac mini M4a, NucBox, K3s, etc.)
    for (const hd of spoke?.hosts ?? []) {
      const hid = (hd.hostId || "").toLowerCase();
      if (!hid || seenHosts.has(hid)) continue;
      const fn = fleetById.get(hid);
      if (fn && !fn.online && fn.powerMode === "on-demand") continue;
      const hostName = fn?.name || hd.hostname || hd.hostId;
      const purpose = resolveDiskPurpose({ hostId: hid, group: fn?.group, tags: fn?.tags });
      const hostDisks = hd.disks ?? [];
      if (hostDisks.length > 0) {
        for (const d of hostDisks) {
          const kind = classifyDiskKind(d.name, d.model, d.kind, d.powerState);
          out.push({
            key: `host:${hid}:${d.name}`,
            hostId: hid,
            hostName,
            purposeKey: purpose.key,
            purposeLabel: purpose.label,
            device: d.name,
            model: (d.model || d.name).trim(),
            kind,
            sleeping: false,
            tempC: d.tempC ?? fn?.tempC,
            sizeGb: d.sizeGb ?? hd.diskTotalGb,
            usedGb: d.usedGb ?? hd.diskUsedGb,
            health: "PASSED",
            readMBs: d.readMBs,
            writeMBs: d.writeMBs,
          });
        }
      } else if (typeof hd.diskTotalGb === "number" && hd.diskTotalGb >= 64) {
        out.push({
          key: `host:${hid}:root`,
          hostId: hid,
          hostName,
          purposeKey: purpose.key,
          purposeLabel: purpose.label,
          device: "NVMe",
          model: hd.cpuModel ? `${hd.cpuModel.split(" ").slice(0, 3).join(" ")} SSD` : tr("内置高速固态"),
          kind: "nvme",
          sleeping: false,
          tempC: fn?.tempC,
          sizeGb: hd.diskTotalGb,
          usedGb: hd.diskUsedGb,
          health: "PASSED",
        });
      }
    }

    // 3. Gateway local physical drives
    const gwName = gatewayLabel || tr("主路由网关");
    const gwPurpose = resolveDiskPurpose({ hostId: "gateway", isGateway: true });
    for (const gd of gatewayDrives) {
      const isNvme = gd.interface.toLowerCase().includes("nvme");
      const sleeping = gd.state === "standby";
      out.push({
        key: `gw:${gd.id}`,
        hostId: "gateway",
        hostName: gwName,
        purposeKey: gwPurpose.key,
        purposeLabel: gwPurpose.label,
        device: isNvme ? "NVMe M.2" : 'SATA 2.5"',
        model: gd.model || gd.name,
        kind: isNvme ? "nvme" : "hdd",
        sleeping,
        tempC: isValidNum(gd.tempC) && gd.tempC > 0 ? gd.tempC : undefined,
        sizeGb: gd.totalGb,
        usedGb: gd.usedGb,
        health: isValidNum(gd.healthPct) && gd.healthPct >= 80 ? "PASSED" : isValidNum(gd.healthPct) ? "WARN" : undefined,
        healthPct: gd.healthPct,
        readMBs: sleeping ? 0 : gd.readMBs,
        writeMBs: sleeping ? 0 : gd.writeMBs,
        gatewayDrive: gd,
      });
    }
    return out;
  }, [spoke?.nas, spoke?.hosts, fleetNodes, gatewayDrives, gatewayLabel]);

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
    let maxTemp = 0;
    for (const b of bays) {
      if (b.sleeping) sleeping += 1;
      else active += 1;
      if (b.kind === "nvme") nvme += 1;
      if (!b.sleeping && typeof b.tempC === "number" && b.tempC > maxTemp) {
        maxTemp = b.tempC;
      }
    }
    return { total: bays.length, active, sleeping, nvme, maxTemp };
  }, [bays]);

  if (bays.length === 0) return null;

  return (
    <section className="u5-precision-card flex flex-col gap-4">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <div className="flex flex-wrap items-baseline gap-2.5">
          <span className="text-[length:var(--u5-fs-md)] font-semibold tracking-tight text-[var(--u5-ink)]">
            {tr("全网物理硬盘实时监控墙")} ({stats.total})
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)]">
            {tr("固态 {0} 块", stats.nvme)}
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
            <ModernTooltip
              content={
                stats.maxTemp >= 55
                  ? tr("当前在线硬盘最高盘温 {0}°C，超过 55°C 警戒线，请关注机箱散热", Math.round(stats.maxTemp))
                  : tr("当前在线硬盘最高盘温 {0}°C，处于 55°C 安全阈值以内", Math.round(stats.maxTemp))
              }
            >
              <span className={`u5-mono cursor-help text-[length:var(--u5-fs-xs)] font-medium ${stats.maxTemp >= 55 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-3)]"}`}>
                {tr("最高盘温 {0}°C", Math.round(stats.maxTemp))}
              </span>
            </ModernTooltip>
          )}
        </div>
      </div>

      <div className="flex flex-col gap-2">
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
    </section>
  );
}
