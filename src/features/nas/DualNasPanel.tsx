import { Fragment, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeNASSnapshot, SpokeSnapshot, SpokeStorageTier } from "../../types/network";
import { KnowledgeMemoryPanel } from "./KnowledgeMemoryPanel";
import { StorageTierRegistryPanel } from "./StorageTierRegistryPanel";
import { PowerModePanel } from "../power/PowerModePanel";
import { mergeNasNodes } from "./mergeNasNodes";
import { filterPhysicalNasDisks, fmtNasSize } from "./NasNodeCard";
import { resolveMountLabel, resolveServiceOrProcess } from "../../semantic/index.ts";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import {
  InstrumentPanel,
  SegmentedCapacityBar,
  type CapacitySegment,
} from "../../components/v5/UniFiPrimitives";

function formatAge(ageSec?: number): string {
  if (typeof ageSec !== "number" || ageSec < 0) return "";
  if (ageSec < 60) return tr("{0} 秒前", Math.round(ageSec));
  if (ageSec < 3600) return tr("{0} 分钟前", Math.round(ageSec / 60));
  return tr("{0} 小时前", Math.round(ageSec / 3600));
}

function fmtCompact(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(1)}T` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(0)}G`;
}

type NasStorageClass = "nvme" | "hdd" | "cold";

function classifyNasNode(nas: SpokeNASSnapshot): NasStorageClass {
  const disks = filterPhysicalNasDisks(nas);
  const managedHdds = disks.filter(
    (d) =>
      d.powerState === "standby" ||
      d.powerState === "sleeping" ||
      d.powerState === "active/idle" ||
      d.powerState === "active",
  );
  const isAllNvme =
    disks.length > 0 &&
    managedHdds.length === 0 &&
    disks.some((d) => /^nvme/i.test(d.name) || d.powerState === "nvme");
  if (isAllNvme) return "nvme";
  if (!nas.online || /gen8|cold|archive|backup/i.test(`${nas.profile} ${nas.name || ""}`)) return "cold";
  return "hdd";
}

function resolveTierHostProfile(tier: SpokeStorageTier, mergedNas: SpokeNASSnapshot[]): string | null {
  const hay = `${tier.id} ${tier.name || ""} ${tier.basePath || ""}`.toLowerCase();
  for (const nas of mergedNas) {
    const p = nas.profile.toLowerCase();
    if (hay.includes(p)) return nas.profile;
    if (p === "flash" && hay.includes("全闪")) return nas.profile;
    if (p === "ha500" && hay.includes("ha500")) return nas.profile;
    if (p === "gen8" && hay.includes("gen8")) return nas.profile;
    if (p === "q2c" && (hay.includes("q2c") || hay.includes("极空间"))) return nas.profile;
    if (p === "xiaobao" && (hay.includes("xiaobao") || hay.includes("小宝"))) return nas.profile;
  }
  return null;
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
    for (const d of disks) {
      if (d.powerState === "standby" || d.powerState === "sleeping") {
        totalStandbyHdds += 1;
        totalManagedHdds += 1;
      } else if (d.powerState === "active/idle" || d.powerState === "active") {
        totalManagedHdds += 1;
      }
    }

    const cls = classifyNasNode(nas);
    if (cls === "nvme") nvmeUsedGb += nodeUsed;
    else if (cls === "cold") coldArchiveUsedGb += nodeUsed;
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

type NodeInspectorTab = "pools" | "disks" | "tiers";

function NasNodeInspectorDrawer({
  nas,
  prom,
  disks,
  hostedTiers,
  inspectorTab,
  onSelectTab,
}: {
  nas: SpokeNASSnapshot;
  prom?: FleetNode;
  disks: ReturnType<typeof filterPhysicalNasDisks>;
  hostedTiers: SpokeStorageTier[];
  inspectorTab: NodeInspectorTab;
  onSelectTab: (tab: NodeInspectorTab) => void;
}) {
  const arrays = nas.arrays ?? [];
  const volumes = prom?.volumes ?? [];

  return (
    <tr className="bg-[var(--u5-subtle)]">
      <td colSpan={6} className="px-4 py-3.5">
        <div className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--u5-hairline)] pb-2">
            <div className="flex items-center gap-1">
              {(
                [
                  ["pools", tr("存储池与服务 ({0})", arrays.length || volumes.length)],
                  ["disks", tr("本机物理盘位 ({0})", disks.length)],
                  ["tiers", tr("承接分级路线 ({0})", hostedTiers.length)],
                ] as const
              ).map(([tabId, tabLabel]) => (
                <button
                  key={tabId}
                  type="button"
                  onClick={() => onSelectTab(tabId)}
                  className={`rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                    inspectorTab === tabId
                      ? "bg-[var(--u5-surface)] text-[var(--u5-ink)] ring-1 ring-[var(--u5-border)]"
                      : "text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
                  }`}
                >
                  {tabLabel}
                </button>
              ))}
            </div>
            <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
              {tr("已同步联动筛选下方分级路由表")}
            </span>
          </div>

          {inspectorTab === "pools" && (
            <div className="flex flex-col gap-3">
              {arrays.length > 0 && (
                <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
                  {arrays.map((arr) => {
                    const barColor =
                      arr.usedPct >= 92 ? "bg-[var(--u5-bad)]" : arr.usedPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-bar-1)]";
                    const poolLabel = arr.comment || (arr.mountpoint ? resolveMountLabel(arr.mountpoint) : arr.name);
                    return (
                      <div key={arr.name} className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2">
                        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                          <span className="truncate font-medium text-[var(--u5-ink)]">
                            {poolLabel}
                            {arr.level && <span className="u5-mono ml-1.5 text-[11px] font-normal text-[var(--u5-ink-3)]">{arr.level.toUpperCase()}</span>}
                          </span>
                          <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                            {fmtNasSize(arr.usedGb)} / {fmtNasSize(arr.totalGb)} ({arr.usedPct.toFixed(1)}%)
                          </span>
                        </div>
                        <div className="h-1 w-full overflow-hidden rounded-[2px] bg-[var(--u5-bar-track)]">
                          <div className={`h-full ${barColor}`} style={{ width: `${Math.max(arr.usedPct, 1)}%` }} />
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}

              {arrays.length === 0 && volumes.length > 0 && (
                <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
                  {volumes.map((v) => (
                    <div key={v.mount} className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2">
                      <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                        <span className="truncate font-medium text-[var(--u5-ink)]">{resolveMountLabel(v.mount)}</span>
                        <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                          {fmtNasSize(v.usedGb)} / {fmtNasSize(v.totalGb)} ({v.usedPct.toFixed(1)}%)
                        </span>
                      </div>
                      <div className="h-1 w-full overflow-hidden rounded-[2px] bg-[var(--u5-bar-track)]">
                        <div className="h-full bg-[var(--u5-bar-1)]" style={{ width: `${Math.max(v.usedPct, 1)}%` }} />
                      </div>
                    </div>
                  ))}
                </div>
              )}

              {(nas.services?.length ?? 0) > 0 && (
                <div className="flex flex-wrap items-center gap-x-5 gap-y-1.5 pt-1 text-[length:var(--u5-fs-xs)]">
                  <span className="text-[var(--u5-ink-3)]">{tr("核心检索服务")}</span>
                  {nas.services!.map((svc) => {
                    const term = resolveServiceOrProcess(svc.name);
                    return (
                      <ModernTooltip
                        key={svc.name}
                        content={
                          svc.online
                            ? tr("{0}（{1}）健康探测正常", term.label, term.technical || svc.name)
                            : tr("{0}（{1}）未响应", term.label, term.technical || svc.name)
                        }
                      >
                        <span className="inline-flex cursor-help items-center gap-1.5">
                          <span className={`h-1.5 w-1.5 rounded-full ${svc.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                          <span className="font-medium text-[var(--u5-ink)]">{term.label}</span>
                          {typeof svc.latencyMs === "number" && (
                            <span className="u5-mono text-[var(--u5-ink-3)]">{Math.round(svc.latencyMs)}ms</span>
                          )}
                        </span>
                      </ModernTooltip>
                    );
                  })}
                </div>
              )}
            </div>
          )}

          {inspectorTab === "disks" && (
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
              {disks.length === 0 ? (
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("当前节点未上报物理盘明细")}</span>
              ) : (
                disks.map((d) => {
                  const sleeping = d.powerState === "standby" || d.powerState === "sleeping";
                  const isNvme = /^nvme/i.test(d.name) || d.powerState === "nvme";
                  return (
                    <div key={d.name} className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2 text-[length:var(--u5-fs-xs)]">
                      <div className="min-w-0">
                        <div className="u5-mono flex items-center gap-1.5 font-medium text-[var(--u5-ink)]">
                          <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${sleeping ? "border border-[var(--u5-border-strong)] bg-transparent" : "bg-[var(--u5-ok)]"}`} />
                          <span>/dev/{d.name}</span>
                          <span className="font-normal text-[var(--u5-ink-3)]">{isNvme ? "NVMe" : sleeping ? tr("休眠") : tr("运行")}</span>
                        </div>
                        <div className="mt-0.5 truncate text-[11px] text-[var(--u5-ink-3)]">{d.model || tr("物理磁盘")}</div>
                      </div>
                      <div className="u5-mono shrink-0 text-right">
                        <div className={`font-medium ${!sleeping && typeof d.tempC === "number" && d.tempC >= 50 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"}`}>
                          {sleeping ? tr("停转") : typeof d.tempC === "number" && d.tempC > 0 ? `${Math.round(d.tempC)}°C` : "—"}
                        </div>
                        {typeof d.sizeGb === "number" && d.sizeGb > 0 && (
                          <div className="text-[11px] text-[var(--u5-ink-3)]">{fmtCompact(d.sizeGb)}</div>
                        )}
                      </div>
                    </div>
                  );
                })
              )}
            </div>
          )}

          {inspectorTab === "tiers" && (
            <div className="flex flex-col gap-1.5 text-[length:var(--u5-fs-xs)]">
              {hostedTiers.length === 0 ? (
                <span className="text-[var(--u5-ink-3)]">{tr("该节点当前未绑定自动溢出存储分级")}</span>
              ) : (
                hostedTiers.map((t) => (
                  <div key={t.id} className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3 py-2">
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="u5-mono font-medium text-[var(--u5-ink-2)]">T{t.tier}</span>
                      <span className="truncate font-medium text-[var(--u5-ink)]">{t.name || t.id}</span>
                      <span className="u5-mono hidden truncate text-[11px] text-[var(--u5-ink-3)] sm:inline">{t.basePath}</span>
                    </div>
                    <span className="u5-mono text-[var(--u5-ink-2)]">
                      {t.online ? `${Math.round(t.usedPct ?? 0)}% · ${tr("水位")} ${t.waterlinePct}%` : tr("休眠")}
                    </span>
                  </div>
                ))
              )}
            </div>
          )}
        </div>
      </td>
    </tr>
  );
}

function NasFleetSummaryBand({
  spoke,
  mergedCount,
  summary,
  tierSegments,
  activeSegment,
  onClearSegment,
  onSelectSegment,
}: {
  spoke?: SpokeSnapshot;
  mergedCount: number;
  summary: ReturnType<typeof summarizeNasFleet>;
  tierSegments: CapacitySegment[];
  activeSegment: NasStorageClass | null;
  onClearSegment: () => void;
  onSelectSegment: (id: string) => void;
}) {
  return (
    <InstrumentPanel
      title={tr("数据中心与存储总览")}
      tone={spoke?.stale ? "warn" : undefined}
      badge={spoke ? (spoke.stale ? tr("遥测陈旧 · {0}", formatAge(spoke.ageSec)) : tr("更新于 {0}", formatAge(spoke.ageSec))) : undefined}
      badgeTone={spoke?.stale ? "warn" : "default"}
      actions={
        activeSegment ? (
          <button
            type="button"
            onClick={onClearSegment}
            className="rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"
          >
            {tr("已按分层联动筛选 ×")}
          </button>
        ) : undefined
      }
    >
      <div className="grid grid-cols-2 gap-y-4 divide-[var(--u5-hairline)] sm:grid-cols-4 sm:divide-x">
        <div className="flex min-w-0 flex-col gap-1 sm:pr-5">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("NAS 节点在线")}</span>
          <div className="u5-mono flex items-baseline gap-1.5 whitespace-nowrap">
            <span className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${summary.onlineNasCount === mergedCount ? "text-[var(--u5-ink)]" : "text-[var(--u5-warn)]"}`}>
              {summary.onlineNasCount}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">/ {mergedCount} {tr("台")}</span>
          </div>
          <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {summary.onlineNasCount === mergedCount ? tr("全量存储节点可达") : tr("存在休眠或离线节点")}
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-1 sm:px-5">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("已纳管存储容量")}</span>
          <div className="u5-mono flex items-baseline gap-1.5 whitespace-nowrap">
            <span className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${summary.totalUsedPct >= 92 ? "text-[var(--u5-bad)]" : summary.totalUsedPct >= 85 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"}`}>
              {summary.totalCapGb > 0 ? fmtNasSize(summary.totalUsedGb) : "—"}
            </span>
            {summary.totalCapGb > 0 && (
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">/ {fmtNasSize(summary.totalCapGb)}</span>
            )}
          </div>
          <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {summary.totalCapGb > 0 ? tr("综合占用 {0}%", summary.totalUsedPct.toFixed(1)) : tr("等待存储池上报")}
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-1 sm:px-5">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("物理硬盘与休眠")}</span>
          <div className="u5-mono flex items-baseline gap-1.5 whitespace-nowrap">
            <span className="text-[24px] font-semibold leading-none tracking-[-0.03em] text-[var(--u5-ink)]">{summary.totalPhysicalDisks}</span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("块")}</span>
          </div>
          <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {summary.totalManagedHdds > 0 ? tr("机械盘休眠 {0}/{1}", summary.totalStandbyHdds, summary.totalManagedHdds) : tr("全闪阵列常驻运行")}
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-1 sm:pl-5">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("检索与记忆服务")}</span>
          <div className="u5-mono flex items-baseline gap-1.5 whitespace-nowrap">
            <span className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${summary.totalServices === 0 ? "text-[var(--u5-ink-3)]" : summary.onlineServices === summary.totalServices ? "text-[var(--u5-ink)]" : "text-[var(--u5-warn)]"}`}>
              {summary.totalServices > 0 ? summary.onlineServices : "—"}
            </span>
            {summary.totalServices > 0 && (
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">/ {summary.totalServices} {tr("在线")}</span>
            )}
          </div>
          <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {summary.totalServices === 0
              ? tr("当前节点无挂载服务")
              : summary.onlineServices === summary.totalServices
                ? tr("向量与存储服务正常")
                : tr("{0} 项服务待检查", summary.totalServices - summary.onlineServices)}
          </span>
        </div>
      </div>

      {tierSegments.length > 0 && (
        <div className="pt-1">
          <SegmentedCapacityBar
            total={summary.totalCapGb}
            segments={tierSegments}
            heightClass="h-1.5"
            activeSegmentId={activeSegment}
            onSelectSegment={onSelectSegment}
          />
        </div>
      )}
    </InstrumentPanel>
  );
}

export function DualNasPanel({
  spoke,
  fleetNodes,
  hideKnowledge = false,
  selectedNasProfile: controlledNasProfile,
  onSelectNasProfile: controlledOnSelectNas,
}: {
  spoke?: SpokeSnapshot;
  fleetNodes?: FleetNode[];
  hideKnowledge?: boolean;
  selectedNasProfile?: string | null;
  onSelectNasProfile?: (profile: string | null) => void;
}) {
  const [localNasProfile, setLocalNasProfile] = useState<string | null>(null);
  const [activeSegment, setActiveSegment] = useState<NasStorageClass | null>(null);
  const [inspectorTab, setInspectorTab] = useState<NodeInspectorTab>("pools");

  const selectedNasProfile = controlledNasProfile !== undefined ? controlledNasProfile : localNasProfile;
  const setSelectedNasProfile = (profile: string | null) => {
    setLocalNasProfile(profile);
    controlledOnSelectNas?.(profile);
  };

  const mergedNas = useMemo(() => mergeNasNodes(spoke?.nas, fleetNodes), [spoke?.nas, fleetNodes]);
  const fleetById = useMemo(
    () => new Map((fleetNodes ?? []).map((n) => [n.id.toLowerCase(), n])),
    [fleetNodes],
  );
  const summary = useMemo(() => summarizeNasFleet(mergedNas, fleetById), [mergedNas, fleetById]);

  if (mergedNas.length === 0) return null;

  const tierSegments: CapacitySegment[] = [];
  if (summary.totalCapGb > 0) {
    if (summary.nvmeUsedGb > 0) {
      tierSegments.push({
        id: "nvme",
        label: tr("全闪 NVMe 热层"),
        value: summary.nvmeUsedGb,
        tone: "default",
        displayValue: fmtNasSize(summary.nvmeUsedGb),
      });
    }
    if (summary.hddStandbyUsedGb > 0) {
      tierSegments.push({
        id: "hdd",
        label: tr("机械盘温归档层"),
        value: summary.hddStandbyUsedGb,
        tone: "default",
        displayValue: fmtNasSize(summary.hddStandbyUsedGb),
      });
    }
    if (summary.coldArchiveUsedGb > 0) {
      tierSegments.push({
        id: "cold",
        label: tr("冷备归档层"),
        value: summary.coldArchiveUsedGb,
        tone: "default",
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

  const visibleNas = activeSegment
    ? mergedNas.filter((n) => classifyNasNode(n) === activeSegment)
    : mergedNas;

  const selectedNasObj = selectedNasProfile
    ? mergedNas.find((n) => n.profile.toLowerCase() === selectedNasProfile.toLowerCase())
    : undefined;
  const selectedNasName = selectedNasObj
    ? fleetById.get(selectedNasObj.profile.toLowerCase())?.name || selectedNasObj.name || selectedNasObj.profile.toUpperCase()
    : undefined;

  const handleSegmentClick = (segId: string) => {
    if (segId !== "nvme" && segId !== "hdd" && segId !== "cold") return;
    setSelectedNasProfile(null);
    setActiveSegment((prev) => (prev === segId ? null : segId));
  };

  const handleToggleNasRow = (profile: string) => {
    if (selectedNasProfile?.toLowerCase() === profile.toLowerCase()) {
      setSelectedNasProfile(null);
    } else {
      setActiveSegment(null);
      setInspectorTab("pools");
      setSelectedNasProfile(profile);
    }
  };

  const tierBandFromSegment =
    activeSegment === "nvme" ? "hot" : activeSegment === "hdd" ? "warm" : activeSegment === "cold" ? "cold" : null;

  return (
    <section className="flex flex-col gap-6">
      <NasFleetSummaryBand
        spoke={spoke}
        mergedCount={mergedNas.length}
        summary={summary}
        tierSegments={tierSegments}
        activeSegment={activeSegment}
        onClearSegment={() => setActiveSegment(null)}
        onSelectSegment={handleSegmentClick}
      />

      <PowerModePanel />

      <InstrumentPanel
        title={tr("NAS 节点总览")}
        badge={
          selectedNasName
            ? tr("已展开：{0}（联动下方分级）", selectedNasName)
            : tr("{0} 台节点 · 点击任意行展开阵列与盘位", visibleNas.length)
        }
        actions={
          selectedNasProfile ? (
            <button
              type="button"
              onClick={() => setSelectedNasProfile(null)}
              className="rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
            >
              {tr("收起并恢复全量")}
            </button>
          ) : undefined
        }
      >
        <div className="-mx-1 overflow-x-auto px-1">
          <table className="w-full border-collapse text-left text-[length:var(--u5-fs-xs)]">
            <thead>
              <tr className="border-b border-[var(--u5-hairline)] text-[var(--u5-ink-3)]">
                <th className="py-2 pr-4 font-medium">{tr("节点")}</th>
                <th className="w-[175px] py-2 pr-4 font-medium">{tr("存储池占用")}</th>
                <th className="w-[110px] py-2 pr-4 font-medium">{tr("温度 / 负载")}</th>
                <th className="hidden w-[120px] py-2 pr-4 font-medium md:table-cell">{tr("内存 / 容器")}</th>
                <th className="hidden w-[125px] py-2 pr-4 font-medium sm:table-cell">{tr("硬盘休眠")}</th>
                <th className="w-[82px] py-2 text-right font-medium">{tr("入口")}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--u5-hairline)]">
              {visibleNas.map((nas) => {
                const prom = fleetById.get(nas.profile.toLowerCase());
                const title = prom?.name || nas.name || nas.profile.toUpperCase();
                const arrays = nas.arrays ?? [];
                const volumes = prom?.volumes ?? [];
                const disks = filterPhysicalNasDisks(nas);
                const webHref = prom?.webUrl && /^https?:\/\//i.test(prom.webUrl) ? prom.webUrl : undefined;
                const isFnos = nas.kind !== "ssh";

                const nodeUsedGb = arrays.length > 0
                  ? arrays.reduce((s, a) => s + a.usedGb, 0)
                  : volumes.reduce((s, v) => s + v.usedGb, 0);
                const nodeTotalGb = arrays.length > 0
                  ? arrays.reduce((s, a) => s + a.totalGb, 0)
                  : volumes.reduce((s, v) => s + v.totalGb, 0);
                const nodeUsedPct = nodeTotalGb > 0 ? (nodeUsedGb / nodeTotalGb) * 100 : 0;

                const managedHdds = disks.filter(
                  (d) =>
                    d.powerState === "standby" ||
                    d.powerState === "sleeping" ||
                    d.powerState === "active/idle" ||
                    d.powerState === "active",
                );
                const standbyHdds = managedHdds.filter(
                  (d) => d.powerState === "standby" || d.powerState === "sleeping",
                ).length;
                const allNvme =
                  disks.length > 0 &&
                  managedHdds.length === 0 &&
                  disks.some((d) => /^nvme/i.test(d.name) || d.powerState === "nvme");

                const memPct =
                  typeof nas.memUsedGb === "number" && typeof nas.memTotalGb === "number" && nas.memTotalGb > 0
                    ? Math.round((nas.memUsedGb / nas.memTotalGb) * 100)
                    : null;

                const maxDiskTemp = disks.reduce((max, d) => {
                  const awake = d.powerState !== "standby" && d.powerState !== "sleeping";
                  return awake && typeof d.tempC === "number" && d.tempC > max ? d.tempC : max;
                }, 0);

                const isSelected = selectedNasProfile?.toLowerCase() === nas.profile.toLowerCase();
                const hostedTiers = (spoke?.storageTiers ?? []).filter(
                  (t) => resolveTierHostProfile(t, mergedNas)?.toLowerCase() === nas.profile.toLowerCase(),
                );

                return (
                  <Fragment key={nas.profile}>
                    <tr
                      onClick={() => handleToggleNasRow(nas.profile)}
                      className={`cursor-pointer transition-colors duration-100 hover:bg-[var(--u5-hover)]/65 ${
                        isSelected ? "bg-[var(--u5-subtle)]" : ""
                      }`}
                    >
                      <td className="py-2.5 pr-4 align-middle">
                        <div className="flex items-center gap-2">
                          <span className="w-2.5 text-[11px] text-[var(--u5-ink-3)]" aria-hidden="true">
                            {isSelected ? "▾" : "▸"}
                          </span>
                          <span
                            className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                              nas.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"
                            }`}
                          />
                          <div className="min-w-0">
                            <div className="truncate font-medium text-[var(--u5-ink)]">{title}</div>
                            {nas.cpuModel && (
                              <div className="truncate text-[11px] text-[var(--u5-ink-3)]">{nas.cpuModel}</div>
                            )}
                          </div>
                        </div>
                      </td>

                      <td className="py-2.5 pr-4 align-middle">
                        <div className="flex flex-col gap-1">
                          <div className="u5-mono flex items-baseline justify-between gap-2 text-[11px]">
                            <span
                              className={`font-medium ${
                                nodeUsedPct >= 92
                                  ? "text-[var(--u5-bad)]"
                                  : nodeUsedPct >= 85
                                    ? "text-[var(--u5-warn)]"
                                    : "text-[var(--u5-ink)]"
                              }`}
                            >
                              {nodeTotalGb > 0 ? `${nodeUsedPct.toFixed(1)}%` : "—"}
                            </span>
                            <span className="text-[var(--u5-ink-3)]">
                              {nodeTotalGb > 0 ? `${fmtCompact(nodeUsedGb)}/${fmtCompact(nodeTotalGb)}` : "—"}
                            </span>
                          </div>
                          <div className="h-1 w-full overflow-hidden rounded-[2px] bg-[var(--u5-bar-track)]">
                            <div
                              className={`h-full ${
                                nodeUsedPct >= 92
                                  ? "bg-[var(--u5-bad)]"
                                  : nodeUsedPct >= 85
                                    ? "bg-[var(--u5-warn)]"
                                    : "bg-[var(--u5-bar-1)]"
                              }`}
                              style={{ width: `${nodeTotalGb > 0 ? Math.max(nodeUsedPct, 1) : 0}%` }}
                            />
                          </div>
                        </div>
                      </td>

                      <td className="u5-mono py-2.5 pr-4 align-middle whitespace-nowrap">
                        <div
                          className={`font-medium ${
                            typeof nas.tempC === "number" && nas.tempC >= 82
                              ? "text-[var(--u5-bad)]"
                              : typeof nas.tempC === "number" && nas.tempC >= 70
                                ? "text-[var(--u5-warn)]"
                                : "text-[var(--u5-ink)]"
                          }`}
                        >
                          {typeof nas.tempC === "number" ? `${Math.round(nas.tempC)}°C` : "—"}
                          {maxDiskTemp > 0 && (
                            <span className="ml-1.5 font-normal text-[var(--u5-ink-3)]">
                              / {tr("盘")} {Math.round(maxDiskTemp)}°
                            </span>
                          )}
                        </div>
                        <div className="text-[11px] text-[var(--u5-ink-3)]">
                          {typeof nas.load1 === "number" ? `${tr("负载")} ${nas.load1.toFixed(2)}` : "—"}
                        </div>
                      </td>

                      <td className="u5-mono hidden py-2.5 pr-4 align-middle whitespace-nowrap md:table-cell">
                        <div className="font-medium text-[var(--u5-ink)]">
                          {memPct !== null ? `${memPct}%` : "—"}
                          {typeof nas.memUsedGb === "number" && typeof nas.memTotalGb === "number" && (
                            <span className="ml-1 font-normal text-[var(--u5-ink-3)]">
                              ({nas.memUsedGb.toFixed(1)}/{nas.memTotalGb.toFixed(0)}G)
                            </span>
                          )}
                        </div>
                        <div className="text-[11px] text-[var(--u5-ink-3)]">
                          {nas.dockerAvailable ? `${tr("容器")} ${nas.dockerRunning ?? 0}/${nas.dockerTotal ?? 0}` : tr("无容器")}
                        </div>
                      </td>

                      <td className="u5-mono hidden py-2.5 pr-4 align-middle whitespace-nowrap sm:table-cell">
                        <div className="text-[var(--u5-ink-2)]">
                          {allNvme
                            ? tr("全闪常驻")
                            : managedHdds.length > 0
                              ? tr("休眠 {0}/{1}", standbyHdds, managedHdds.length)
                              : tr("{0} 块盘", disks.length)}
                        </div>
                        <div className="text-[11px] text-[var(--u5-ink-3)]">
                          {hostedTiers.length > 0 ? tr("关联 {0} 级路线", hostedTiers.length) : tr("共 {0} 块物理盘", disks.length)}
                        </div>
                      </td>

                      <td className="py-2.5 text-right align-middle whitespace-nowrap">
                        {webHref ? (
                          <a
                            href={webHref}
                            target="_blank"
                            rel="noreferrer"
                            onClick={(e) => e.stopPropagation()}
                            className="u5-btn u5-btn-secondary inline-flex h-[24px] items-center px-2 text-[11px] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                          >
                            {isFnos ? tr("飞牛后台") : tr("管理后台")}
                          </a>
                        ) : (
                          <span className="text-[var(--u5-ink-3)]">—</span>
                        )}
                      </td>
                    </tr>

                    {isSelected && (
                      <NasNodeInspectorDrawer
                        nas={nas}
                        prom={prom}
                        disks={disks}
                        hostedTiers={hostedTiers}
                        inspectorTab={inspectorTab}
                        onSelectTab={setInspectorTab}
                      />
                    )}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>
      </InstrumentPanel>

      {!hideKnowledge && <KnowledgeMemoryPanel initial={spoke?.knowledge} />}

      <StorageTierRegistryPanel
        tiers={spoke?.storageTiers}
        selectedNasProfile={selectedNasProfile}
        selectedNasName={selectedNasName}
        tierBandOverride={tierBandFromSegment}
        onClearLinkFilter={() => {
          setSelectedNasProfile(null);
          setActiveSegment(null);
        }}
        onSelectNasProfile={(profile) => {
          setActiveSegment(null);
          setInspectorTab("pools");
          setSelectedNasProfile(profile);
        }}
        resolveTierHostProfile={(tier) => resolveTierHostProfile(tier, mergedNas)}
      />
    </section>
  );
}
