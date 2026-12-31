import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeSnapshot, StorageDrive } from "../../types/network";
import { isValidNum } from "../../lib/format";
import { mergeNasNodes } from "./mergeNasNodes";
import { resolveDiskPurpose, type DiskPurposeKey } from "../../semantic/index.ts";

export interface UnifiedDiskBay {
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

export function classifyDiskKind(
  name: string,
  model?: string,
  kind?: string,
  powerState?: string,
): "nvme" | "ssd" | "hdd" {
  const k = (kind || "").toLowerCase();
  if (k === "nvme" || k === "ssd" || k === "hdd") return k;
  const hay = `${name} ${model || ""} ${powerState || ""}`.toLowerCase();
  if (hay.includes("nvme") || hay.includes("apple ssd")) return "nvme";
  if (
    hay.includes("ssd") ||
    hay.includes("solid state") ||
    hay.includes("kingston") ||
    hay.includes("samsung 8") ||
    hay.includes("crucial mx")
  ) {
    return "ssd";
  }
  return "hdd";
}

export function fmtBayCapacity(gb?: number): string {
  if (typeof gb !== "number" || gb <= 0) return "";
  return gb >= 1000 ? `${(gb / 1000).toFixed(1)} TB` : `${Math.round(gb)} GB`;
}

export function explainDiskPurpose(key: DiskPurposeKey): string {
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

export function explainDiskHealth(bay: UnifiedDiskBay): string {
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

export function buildFleetDiskBays({
  spoke,
  fleetNodes,
  gatewayDrives,
  gatewayLabel,
}: {
  spoke?: SpokeSnapshot;
  fleetNodes?: FleetNode[];
  gatewayDrives: StorageDrive[];
  gatewayLabel?: string;
}): UnifiedDiskBay[] {
  const out: UnifiedDiskBay[] = [];
  const seenHosts = new Set<string>();
  const fleetById = new Map((fleetNodes ?? []).map((n) => [n.id.toLowerCase(), n]));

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
}
