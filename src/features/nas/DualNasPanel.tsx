import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeNASSnapshot, SpokeSnapshot } from "../../types/network";
import { KnowledgeMemoryPanel } from "./KnowledgeMemoryPanel";
import { StorageTierRegistryPanel } from "./StorageTierRegistryPanel";
import { PowerModePanel } from "../power/PowerModePanel";
import { mergeNasNodes } from "./mergeNasNodes";
import { NasNodeCard, filterPhysicalNasDisks, fmtNasSize } from "./NasNodeCard";
import {
  InstrumentPanel,
  KpiMetricTile,
  SegmentedCapacityBar,
  type CapacitySegment,
} from "../../components/v5/UniFiPrimitives";

function formatAge(ageSec?: number): string {
  if (typeof ageSec !== "number" || ageSec < 0) return "";
  if (ageSec < 60) return tr("{0} 秒前", Math.round(ageSec));
  if (ageSec < 3600) return tr("{0} 分钟前", Math.round(ageSec / 60));
  return tr("{0} 小时前", Math.round(ageSec / 3600));
}

function summarizeNasFleet(mergedNas: SpokeNASSnapshot[], fleetById: Map<string, FleetNode>) {
  let onlineNasCount = 0;
  let totalUsedGb = 0;
  let totalCapGb = 0;
  let nvmeUsedGb = 0;
  let hddStandbyUsedGb = 0;
  let coldArchiveUsedGb = 0;
  let totalPhysicalDisks = 0;
  let totalStandbyHdds = 0;
  let totalManagedHdds = 0;
  let totalServices = 0;
  let onlineServices = 0;

  for (const nas of mergedNas) {
    if (nas.online) onlineNasCount += 1;
    const prom = fleetById.get(nas.profile.toLowerCase());
    const arrays = nas.arrays ?? [];
    const volumes = prom?.volumes ?? [];
    let nodeUsed = 0;
    let nodeCap = 0;
    if (arrays.length > 0) {
      for (const arr of arrays) {
        nodeUsed += arr.usedGb;
        nodeCap += arr.totalGb;
      }
    } else {
      for (const v of volumes) {
        nodeUsed += v.usedGb;
        nodeCap += v.totalGb;
      }
    }
    totalUsedGb += nodeUsed;
    totalCapGb += nodeCap;

    const disks = filterPhysicalNasDisks(nas);
    totalPhysicalDisks += disks.length;
    let nodeManagedHdds = 0;
    let nodeStandbyHdds = 0;
    for (const d of disks) {
      if (d.powerState === "standby" || d.powerState === "sleeping") {
        nodeStandbyHdds += 1;
        nodeManagedHdds += 1;
      } else if (d.powerState === "active/idle" || d.powerState === "active") {
        nodeManagedHdds += 1;
      }
    }
    totalStandbyHdds += nodeStandbyHdds;
    totalManagedHdds += nodeManagedHdds;

    const isAllNvme =
      disks.length > 0 &&
      nodeManagedHdds === 0 &&
      disks.some((d) => /^nvme/i.test(d.name) || d.powerState === "nvme");
    const isColdBackup = !nas.online || /gen8|cold|archive|backup/i.test(`${nas.profile} ${nas.name || ""}`);

    if (isAllNvme) nvmeUsedGb += nodeUsed;
    else if (isColdBackup) coldArchiveUsedGb += nodeUsed;
    else hddStandbyUsedGb += nodeUsed;

    for (const svc of nas.services ?? []) {
      totalServices += 1;
      if (svc.online) onlineServices += 1;
    }
  }

  return {
    onlineNasCount,
    totalUsedGb,
    totalCapGb,
    totalUsedPct: totalCapGb > 0 ? (totalUsedGb / totalCapGb) * 100 : 0,
    nvmeUsedGb,
    hddStandbyUsedGb,
    coldArchiveUsedGb,
    totalPhysicalDisks,
    totalStandbyHdds,
    totalManagedHdds,
    totalServices,
    onlineServices,
  };
}

export function DualNasPanel({
  spoke,
  fleetNodes,
  hideKnowledge = false,
}: {
  spoke?: SpokeSnapshot;
  fleetNodes?: FleetNode[];
  hideKnowledge?: boolean;
}) {
  const mergedNas = mergeNasNodes(spoke?.nas, fleetNodes);
  if (mergedNas.length === 0) return null;

  const fleetById = new Map((fleetNodes ?? []).map((n) => [n.id.toLowerCase(), n]));
  const summary = summarizeNasFleet(mergedNas, fleetById);

  const tierSegments: CapacitySegment[] = [];
  if (summary.totalCapGb > 0) {
    if (summary.nvmeUsedGb > 0) {
      tierSegments.push({
        id: "nvme",
        label: tr("全闪 NVMe 热层"),
        value: summary.nvmeUsedGb,
        tone: "blue",
        displayValue: fmtNasSize(summary.nvmeUsedGb),
      });
    }
    if (summary.hddStandbyUsedGb > 0) {
      tierSegments.push({
        id: "hdd",
        label: tr("机械盘温归档层"),
        value: summary.hddStandbyUsedGb,
        tone: "ok",
        displayValue: fmtNasSize(summary.hddStandbyUsedGb),
      });
    }
    if (summary.coldArchiveUsedGb > 0) {
      tierSegments.push({
        id: "cold",
        label: tr("冷备归档层"),
        value: summary.coldArchiveUsedGb,
        tone: "warn",
        displayValue: fmtNasSize(summary.coldArchiveUsedGb),
      });
    }
    const freeGb = Math.max(0, summary.totalCapGb - summary.totalUsedGb);
    tierSegments.push({
      id: "free",
      label: tr("可用余量"),
      value: freeGb,
      tone: "offline",
      displayValue: fmtNasSize(freeGb),
    });
  }

  return (
    <section className="flex flex-col gap-4">
      <InstrumentPanel
        title={tr("数据中心与存储分级")}
        subtitle={tr("只读态势观测 · 文件归档与磁盘运维交由 AI 通过 CLI 与 MCP 执行")}
        tone={spoke?.stale ? "warn" : "ok"}
        badge={
          spoke
            ? spoke.stale
              ? tr("遥测缓存陈旧 · {0}", formatAge(spoke.ageSec))
              : tr("多机实时遥测 · {0}", formatAge(spoke.ageSec))
            : undefined
        }
        badgeTone={spoke?.stale ? "warn" : "ok"}
      >
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <KpiMetricTile
            label={tr("NAS 节点在线")}
            value={summary.onlineNasCount}
            unit={`/ ${mergedNas.length} ${tr("台")}`}
            tone={summary.onlineNasCount === mergedNas.length ? "ok" : "warn"}
            detail={summary.onlineNasCount === mergedNas.length ? tr("全量存储节点可达") : tr("存在休眠或离线节点")}
          />
          <KpiMetricTile
            label={tr("已纳管存储容量")}
            value={summary.totalCapGb > 0 ? fmtNasSize(summary.totalUsedGb) : "—"}
            unit={summary.totalCapGb > 0 ? `/ ${fmtNasSize(summary.totalCapGb)}` : undefined}
            tone={summary.totalUsedPct >= 92 ? "bad" : summary.totalUsedPct >= 85 ? "warn" : "blue"}
            detail={
              summary.totalCapGb > 0
                ? tr("综合占用 {0}%", summary.totalUsedPct.toFixed(1))
                : tr("等待存储池上报")
            }
          />
          <KpiMetricTile
            label={tr("物理硬盘与休眠")}
            value={summary.totalPhysicalDisks}
            unit={tr("块")}
            tone={summary.totalStandbyHdds > 0 ? "ok" : "blue"}
            detail={
              summary.totalManagedHdds > 0
                ? tr("机械盘休眠 {0}/{1}", summary.totalStandbyHdds, summary.totalManagedHdds)
                : tr("全闪阵列常驻运行")
            }
          />
          <KpiMetricTile
            label={tr("核心检索与记忆服务")}
            value={summary.totalServices > 0 ? summary.onlineServices : "—"}
            unit={summary.totalServices > 0 ? `/ ${summary.totalServices} ${tr("在线")}` : undefined}
            tone={
              summary.totalServices === 0
                ? "offline"
                : summary.onlineServices === summary.totalServices
                  ? "ok"
                  : "warn"
            }
            detail={
              summary.totalServices === 0
                ? tr("当前节点无挂载服务")
                : summary.onlineServices === summary.totalServices
                  ? tr("向量与存储服务正常")
                  : tr("{0} 项服务待检查", summary.totalServices - summary.onlineServices)
            }
          />
        </div>

        {tierSegments.length > 0 && (
          <div className="border-t border-[var(--u5-hairline)] pt-3">
            <SegmentedCapacityBar total={summary.totalCapGb} segments={tierSegments} heightClass="h-2.5" />
          </div>
        )}
      </InstrumentPanel>

      <PowerModePanel />

      {!hideKnowledge && <KnowledgeMemoryPanel initial={spoke?.knowledge} />}

      <StorageTierRegistryPanel tiers={spoke?.storageTiers} />

      <div
        className={`grid grid-cols-1 gap-4 ${
          mergedNas.length === 3 || mergedNas.length >= 5 ? "lg:grid-cols-3" : "lg:grid-cols-2"
        }`}
      >
        {mergedNas.map((nas) => (
          <NasNodeCard
            key={nas.profile}
            nas={nas}
            prom={fleetById.get(nas.profile.toLowerCase())}
          />
        ))}
      </div>
    </section>
  );
}
