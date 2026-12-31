import { tr } from "../../i18n/index.ts";
import { useCallback, useEffect, useMemo, useState } from "react";
import type { NetworkSnapshot, StorageDrive } from "../../types/network";
import { useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { isValidNum } from "../../lib/format";
import { IconSearch as Search } from "../../components/v5/KubaiIcons";
import { DriveFileBrowser } from "../../components/DriveFileBrowser";
import { StorageDeepPanel } from "../../components/tools/StorageDeepPanel";
import { MobileGlassHeader, OutlineSeg } from "../../components/v5/UniFiPrimitives";
import {
  DesktopDriveSlimSwitcher,
  getDriveRootKey,
  isSystemOverlayDrive,
  MobileDriveSelector,
} from "./DriveOverviewSection";
import { DualNasPanel } from "../nas/DualNasPanel";
import { FleetDiskBayMatrix } from "../nas/FleetDiskBayMatrix";
import { ModernTooltip, notify } from "../../components/ui/RadixPrimitives";

const selectStorage = (s: TelemetryState) => s.snap.storage;
const selectGatewayIp = (s: TelemetryState) => s.snap.router.gatewayIp;
const selectRouterModel = (s: TelemetryState) => s.snap.router.model;
const selectDriveSpoke = (s: TelemetryState) => s.snap.spoke;
const selectDriveFleet = (s: TelemetryState) => s.snap.fleetNodes;

function useDataDrives(snap?: NetworkSnapshot): StorageDrive[] {
  const storeStorage = useTelemetrySlice(selectStorage);
  const storage = snap ? snap.storage : storeStorage;
  return useMemo(() => {
    const filtered = storage.filter((d) => !isSystemOverlayDrive(d));
    return filtered.length > 0 ? filtered : storage;
  }, [storage]);
}

function DriveFilesRootSwitcher({
  snap,
  fileRoot,
  onSelectFileRoot,
}: {
  snap?: NetworkSnapshot;
  fileRoot: "nvme" | "sata";
  onSelectFileRoot: (root: "nvme" | "sata") => void;
}) {
  const dataDrives = useDataDrives(snap);
  return (
    <>
      <MobileDriveSelector drives={dataDrives} activeRoot={fileRoot} onSelect={onSelectFileRoot} />
      <DesktopDriveSlimSwitcher drives={dataDrives} fileRoot={fileRoot} onSelectFileRoot={onSelectFileRoot} />
    </>
  );
}

function FleetDiskTelemetrySection({
  snap,
  usageRoot,
  onSelectUsageRoot,
  onOpenDriveFiles,
}: {
  snap?: NetworkSnapshot;
  usageRoot: "nvme" | "sata";
  onSelectUsageRoot: (root: "nvme" | "sata") => void;
  onOpenDriveFiles: (d: StorageDrive) => void;
}) {
  const dataDrives = useDataDrives(snap);
  const storeSpoke = useTelemetrySlice(selectDriveSpoke);
  const storeFleet = useTelemetrySlice(selectDriveFleet);
  const storeRouterModel = useTelemetrySlice(selectRouterModel);
  const spoke = snap ? snap.spoke : storeSpoke;
  const fleetNodes = snap ? snap.fleetNodes : storeFleet;
  const routerModel = snap ? snap.router.model : storeRouterModel;
  const [diskIoHistory, setDiskIoHistory] = useState<
    Record<string, { r: Array<number | undefined>; w: Array<number | undefined> }>
  >({});

  useEffect(() => {
    setDiskIoHistory((prev) => {
      const next: Record<string, { r: Array<number | undefined>; w: Array<number | undefined> }> = { ...prev };
      for (const d of dataDrives) {
        const cur = next[d.id] ?? { r: [], w: [] };
        const readSample = isValidNum(d.readMBs) && d.readMBs >= 0 ? +d.readMBs.toFixed(4) : undefined;
        const writeSample = isValidNum(d.writeMBs) && d.writeMBs >= 0 ? +d.writeMBs.toFixed(4) : undefined;
        next[d.id] = {
          r: [...cur.r, readSample].slice(-24),
          w: [...cur.w, writeSample].slice(-24),
        };
      }
      return next;
    });
  }, [dataDrives]);

  return (
    <FleetDiskBayMatrix
      spoke={spoke}
      fleetNodes={fleetNodes}
      gatewayDrives={dataDrives}
      gatewayLabel={routerModel}
      diskIoHistory={diskIoHistory}
      activeGatewayRoot={usageRoot}
      onSelectGatewayRoot={onSelectUsageRoot}
      onOpenGatewayFiles={onOpenDriveFiles}
    />
  );
}

function DriveSambaMountBar({ snap }: { snap?: NetworkSnapshot }) {
  const storeGatewayIp = useTelemetrySlice(selectGatewayIp);
  const gatewayIp = snap ? snap.router.gatewayIp : storeGatewayIp;
  const [copiedCmd, setCopiedCmd] = useState(false);
  const smbHost = gatewayIp || (typeof window !== "undefined" ? window.location.hostname : "homelab.local");
  const finderCmd = `open smb://${smbHost}`;

  const handleCopyFinderCmd = () => {
    if (typeof navigator !== "undefined" && navigator.clipboard) {
      navigator.clipboard
        .writeText(finderCmd)
        .then(() => {
          setCopiedCmd(true);
          notify.success(tr("已复制 Finder 挂载命令，可在终端直接运行"));
          window.setTimeout(() => setCopiedCmd(false), 1800);
        })
        .catch((err) => {
          console.warn("Failed to copy Finder mount command", err);
          notify.error(tr("复制失败，请检查浏览器剪贴板权限"));
        });
    } else {
      notify.error(tr("当前浏览器环境不支持自动写入剪贴板"));
    }
  };

  return (
    <div className="u5-precision-card mt-auto flex flex-wrap items-center justify-between gap-2 text-[length:var(--u5-fs-sm)]">
      <div className="flex items-center gap-2.5">
        <ModernTooltip content={tr("在 macOS 终端执行此命令即可通过 SMBv3 协议直接挂载主路由共享磁盘到访达")}>
          <span className="inline-flex h-5 w-5 cursor-help items-center justify-center rounded-full border border-[var(--u5-border-strong)] text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
            i
          </span>
        </ModernTooltip>
        <div>
          <div className="font-medium text-[var(--u5-ink)]">{tr("Finder 挂载")}</div>
          <div className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{finderCmd}</div>
        </div>
      </div>
      <button
        type="button"
        onClick={handleCopyFinderCmd}
        className="u5-btn u5-btn-secondary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
      >
        {copiedCmd ? tr("已复制命令") : tr("复制命令")}
      </button>
    </div>
  );
}

export type DriveSection = "usage" | "knowledge" | "files" | "wake" | "smart" | "samba";

export interface DriveV5Props {
  section: DriveSection;
  onSelectSection: (section: DriveSection) => void;
  onOpenMemory?: (tab?: "candidates" | "vault" | "pipeline") => void;
  snap?: NetworkSnapshot;
}

export function DriveV5({ snap, section, onSelectSection, onOpenMemory }: DriveV5Props) {
  const dataDrives = useDataDrives(snap);
  const storeSpoke = useTelemetrySlice(selectDriveSpoke);
  const storeFleet = useTelemetrySlice(selectDriveFleet);
  const spoke = snap ? snap.spoke : storeSpoke;
  const fleetNodes = snap ? snap.fleetNodes : storeFleet;
  const [usageRoot, setUsageRoot] = useState<"nvme" | "sata">("nvme");
  const [fileRoot, setFileRoot] = useState<"nvme" | "sata">("nvme");
  const [selectedNasProfile, setSelectedNasProfile] = useState<string | null>(null);
  const [showBayWall, setShowBayWall] = useState(false);
  const [showDirAnalysis, setShowDirAnalysis] = useState(false);

  const syncFileRoot = useCallback((root: string) => {
    if (root === "nvme" || root === "sata") setFileRoot(root);
  }, []);

  const openDriveFiles = useCallback((d: StorageDrive) => {
    setFileRoot(getDriveRootKey(d));
    onSelectSection("files");
  }, [onSelectSection]);

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-[var(--u5-m-bg)] md:overflow-hidden md:bg-[var(--u5-canvas)]">
      <main className="flex min-w-0 flex-1 flex-col bg-[var(--u5-m-bg)] md:min-h-0 md:overflow-y-auto md:overscroll-y-contain md:bg-[var(--u5-canvas)]">
        <div className="flex flex-col gap-3 px-4 pt-2 md:hidden">
          <MobileGlassHeader
            title={tr("共享存储")}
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
            ariaLabel={tr("存储功能切换")}
            value={section === "knowledge" ? "usage" : section}
            onChange={onSelectSection}
            options={[
              { id: "usage", label: tr("概览") },
              { id: "files", label: tr("文件") },
              { id: "wake", label: tr("休眠##页签") },
              { id: "smart", label: "SMART" },
              { id: "samba", label: tr("共享") },
            ]}
          />
        </div>

        <div role="tabpanel" className="mx-auto flex w-full max-w-[1320px] flex-1 flex-col gap-5 px-4 py-4 md:gap-6 md:px-8 md:py-6">
          {section === "usage" && (
            <>
              <DualNasPanel
                spoke={spoke}
                fleetNodes={fleetNodes}
                hideKnowledge
                selectedNasProfile={selectedNasProfile}
                onSelectNasProfile={setSelectedNasProfile}
              />

              {/* Progressive Disclosure Drawers for Deep Hardware / Directory Matrices */}
              <div className="flex flex-col divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
                <section className="py-3.5">
                  <button
                    type="button"
                    onClick={() => setShowBayWall((v) => !v)}
                    className="group flex w-full items-center justify-between gap-3 text-left"
                  >
                    <div className="flex items-center gap-2">
                      <span className="u5-mono w-3 text-[11px] text-[var(--u5-ink-3)] group-hover:text-[var(--u5-ink)]">
                        {showBayWall ? "▾" : "▸"}
                      </span>
                      <span className="text-[length:var(--u5-fs-md)] font-semibold tracking-[-0.015em] text-[var(--u5-ink)]">
                        {tr("全网物理硬盘盘位矩阵")}
                      </span>
                      <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {tr("含主路由 NVMe/SATA 与全部 NAS 实时 I/O 盘位视图")}
                      </span>
                    </div>
                    <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] group-hover:text-[var(--u5-ink)]">
                      {showBayWall ? tr("收起") : tr("展开明细")}
                    </span>
                  </button>
                  {showBayWall && (
                    <div className="mt-4">
                      <FleetDiskTelemetrySection
                        snap={snap}
                        usageRoot={usageRoot}
                        onSelectUsageRoot={setUsageRoot}
                        onOpenDriveFiles={openDriveFiles}
                      />
                    </div>
                  )}
                </section>

                <section className="py-3.5">
                  <button
                    type="button"
                    onClick={() => setShowDirAnalysis((v) => !v)}
                    className="group flex w-full items-center justify-between gap-3 text-left"
                  >
                    <div className="flex items-center gap-2">
                      <span className="u5-mono w-3 text-[11px] text-[var(--u5-ink-3)] group-hover:text-[var(--u5-ink)]">
                        {showDirAnalysis ? "▾" : "▸"}
                      </span>
                      <span className="text-[length:var(--u5-fs-md)] font-semibold tracking-[-0.015em] text-[var(--u5-ink)]">
                        {tr("主路由目录空间分析")}
                      </span>
                      <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {usageRoot === "nvme" ? "NVMe M.2" : 'SATA 2.5"'}
                      </span>
                    </div>
                    <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] group-hover:text-[var(--u5-ink)]">
                      {showDirAnalysis ? tr("收起") : tr("展开分析")}
                    </span>
                  </button>
                  {showDirAnalysis && (
                    <div className="mt-4">
                      <StorageDeepPanel
                        activeSection="usage"
                        selectedRoot={usageRoot}
                        onSelectRoot={setUsageRoot}
                        mountPoint={dataDrives.find((d) => getDriveRootKey(d) === usageRoot)?.mountPoint}
                      />
                    </div>
                  )}
                </section>
              </div>
            </>
          )}

          {section === "knowledge" && (
            <section className="u5-precision-card flex flex-col items-start gap-3">
              <div className="text-[length:var(--u5-fs-md)] font-semibold tracking-tight text-[var(--u5-ink)]">
                {tr("长期记忆与向量库已独立升级为「记忆工作台」")}
              </div>
              <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("可在独立工作台中直接审阅候选记忆、浏览检索权威库、调整记忆层级并触发 Dream 与全闪向量化流水线。")}
              </p>
              {onOpenMemory && (
                <button
                  type="button"
                  onClick={() => onOpenMemory("pipeline")}
                  className="u5-btn u5-btn-primary h-[30px] px-3 text-[length:var(--u5-fs-xs)]"
                >
                  {tr("立即打开记忆工作台")}
                </button>
              )}
            </section>
          )}

          {section === "files" && (
            <div className="flex flex-col gap-4">
              <DriveFilesRootSwitcher snap={snap} fileRoot={fileRoot} onSelectFileRoot={setFileRoot} />
              <DriveFileBrowser initialRoot={fileRoot} hideRootCards onRootRestored={syncFileRoot} />
            </div>
          )}

          {section === "wake" && (
            <section className="u5-precision-card flex flex-col gap-3">
              <div className="flex items-center gap-2.5">
                <span className="text-[length:var(--u5-fs-md)] font-semibold tracking-tight text-[var(--u5-ink)]">{tr("休眠与唤醒")}</span>
                <ModernTooltip content={tr("配置机械硬盘空闲停转时间（hd-idle）及手动唤醒，降低待机噪音与功耗")}>
                  <span className="u5-badge cursor-help bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">hd-idle</span>
                </ModernTooltip>
              </div>
              <StorageDeepPanel activeSection="wake" />
            </section>
          )}

          {section === "smart" && (
            <section className="u5-precision-card flex flex-col gap-3">
              <div className="flex items-center gap-2.5">
                <span className="text-[length:var(--u5-fs-md)] font-semibold tracking-tight text-[var(--u5-ink)]">{tr("SMART 健康")}</span>
                <ModernTooltip content={tr("读取硬盘内置自检传感器（温度、通电时长、重映射扇区与剩余寿命百分比）")}>
                  <span className="u5-badge cursor-help bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("硬件自检")}</span>
                </ModernTooltip>
              </div>
              <StorageDeepPanel activeSection="smart" />
            </section>
          )}

          {section === "samba" && (
            <div className="flex flex-1 flex-col gap-4 md:gap-5">
              <section className="u5-precision-card flex flex-col gap-3">
                <div className="flex items-center gap-2.5">
                  <span className="text-[length:var(--u5-fs-md)] font-semibold tracking-tight text-[var(--u5-ink)]">{tr("SMBv3 共享")}</span>
                  <ModernTooltip content={tr("局域网标准加密文件共享协议，支持 macOS 访达与 Windows 资源管理器直接挂载")}>
                    <span className="u5-badge cursor-help bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">{tr("局域网挂载")}</span>
                  </ModernTooltip>
                </div>
                <StorageDeepPanel activeSection="samba" />
              </section>

              <DriveSambaMountBar snap={snap} />
            </div>
          )}
        </div>
      </main>
    </div>
  );
}
