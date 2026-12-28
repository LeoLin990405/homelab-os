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
import { KnowledgeMemoryPanel } from "../nas/KnowledgeMemoryPanel";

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

  return (
    <div className="u5-m-card mt-auto flex flex-wrap items-center justify-between gap-2 p-4 text-[length:var(--u5-fs-sm)] md:!rounded-none md:!border-0 md:!border-t md:!border-[var(--u5-hairline)] md:!bg-transparent md:px-0 md:pb-0 md:pt-4 md:!shadow-none">
      <div className="flex items-center gap-2.5">
        <span className="inline-flex h-5 w-5 items-center justify-center rounded-full bg-[var(--u5-blue)] text-[length:var(--u5-fs-xs)] font-bold text-white">
          i
        </span>
        <div>
          <div className="font-medium text-[var(--u5-ink)]">{tr("Finder 挂载")}</div>
          <div className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{finderCmd}</div>
        </div>
      </div>
      <button
        type="button"
        onClick={() => {
          try {
            void navigator.clipboard.writeText(finderCmd);
            setCopiedCmd(true);
            window.setTimeout(() => setCopiedCmd(false), 1800);
          } catch (err) {
            console.warn("Failed to copy Finder mount command", err);
          }
        }}
        className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-blue)] hover:underline"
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
  snap?: NetworkSnapshot;
}

export function DriveV5({ snap, section, onSelectSection }: DriveV5Props) {
  const dataDrives = useDataDrives(snap);
  const storeSpoke = useTelemetrySlice(selectDriveSpoke);
  const storeFleet = useTelemetrySlice(selectDriveFleet);
  const spoke = snap ? snap.spoke : storeSpoke;
  const fleetNodes = snap ? snap.fleetNodes : storeFleet;
  const [usageRoot, setUsageRoot] = useState<"nvme" | "sata">("nvme");
  const [fileRoot, setFileRoot] = useState<"nvme" | "sata">("nvme");

  const syncFileRoot = useCallback((root: string) => {
    if (root === "nvme" || root === "sata") setFileRoot(root);
  }, []);

  const openDriveFiles = useCallback((d: StorageDrive) => {
    setFileRoot(getDriveRootKey(d));
    onSelectSection("files");
  }, [onSelectSection]);

  return (
    <div className="flex min-h-0 flex-1 flex-col bg-[var(--u5-m-bg)] md:flex-row md:overflow-hidden md:bg-[var(--u5-canvas)]">
      <aside className="u5-sticky-rail u5-pane-scroll hidden w-[232px] shrink-0 flex-col gap-4 border-r border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-4 py-4 md:flex">
        <div className="flex flex-col gap-1">
          <div className="pb-1 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("视图与运维")}</div>
          {(
            [
              { id: "usage", label: tr("NAS 与分级") },
              { id: "knowledge", label: tr("知识与向量库") },
              { id: "files", label: tr("在线文件管理") },
              { id: "wake", label: tr("休眠与唤醒") },
              { id: "smart", label: tr("SMART 健康") },
              { id: "samba", label: tr("SMBv3 共享") },
            ] as const
          ).map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => onSelectSection(item.id)}
              className={`u5-side-item !-mx-2.5 !w-[calc(100%+20px)] !px-2.5 ${section === item.id ? "active" : ""}`}
            >
              <span>{item.label}</span>
            </button>
          ))}
        </div>

      </aside>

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
            value={section}
            onChange={onSelectSection}
            options={[
              { id: "usage", label: tr("概览") },
              { id: "knowledge", label: tr("向量库") },
              { id: "files", label: tr("文件") },
              { id: "wake", label: tr("休眠##页签") },
              { id: "smart", label: "SMART" },
              { id: "samba", label: tr("共享") },
            ]}
          />
        </div>

        <div role="tabpanel" className="mx-auto flex w-full max-w-[1320px] flex-1 flex-col gap-4 px-4 py-4 md:gap-6 md:px-8 md:py-6">
          {section === "usage" && (
            <>
              <DualNasPanel spoke={spoke} fleetNodes={fleetNodes} hideKnowledge />

              <FleetDiskTelemetrySection
                snap={snap}
                usageRoot={usageRoot}
                onSelectUsageRoot={setUsageRoot}
                onOpenDriveFiles={openDriveFiles}
              />

              <section className="u5-m-card flex flex-col gap-3 p-4 md:!rounded-none md:!border-0 md:!bg-transparent md:p-0 md:!shadow-none">
                <StorageDeepPanel
                  activeSection="usage"
                  selectedRoot={usageRoot}
                  onSelectRoot={setUsageRoot}
                  hideRootSwitcher
                  mountPoint={dataDrives.find((d) => getDriveRootKey(d) === usageRoot)?.mountPoint}
                  header={
                    <div className="flex flex-wrap items-baseline gap-x-2 gap-y-0.5">
                      <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("目录空间分析")}</span>
                      <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                        {usageRoot === "nvme" ? "NVMe M.2" : 'SATA 2.5"'}
                      </span>
                    </div>
                  }
                />
              </section>
            </>
          )}

          {section === "knowledge" && (
            <KnowledgeMemoryPanel initial={spoke?.knowledge} />
          )}

          {section === "files" && (
            <div className="flex flex-col gap-4">
              <DriveFilesRootSwitcher snap={snap} fileRoot={fileRoot} onSelectFileRoot={setFileRoot} />
              <DriveFileBrowser initialRoot={fileRoot} hideRootCards onRootRestored={syncFileRoot} />
            </div>
          )}

          {section === "wake" && (
            <section className="u5-m-card flex flex-col gap-3 p-4 md:!rounded-none md:!border-0 md:!bg-transparent md:p-0 md:!shadow-none">
              <div className="flex items-baseline gap-2.5">
                <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("休眠与唤醒")}</span>
              </div>
              <StorageDeepPanel activeSection="wake" />
            </section>
          )}

          {section === "smart" && (
            <section className="u5-m-card flex flex-col gap-3 p-4 md:!rounded-none md:!border-0 md:!bg-transparent md:p-0 md:!shadow-none">
              <div className="flex items-baseline gap-2.5">
                <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("SMART 健康")}</span>
              </div>
              <StorageDeepPanel activeSection="smart" />
            </section>
          )}

          {section === "samba" && (
            <div className="flex flex-1 flex-col gap-4 md:gap-5">
              <section className="u5-m-card flex flex-col gap-3 p-4 md:!rounded-none md:!border-0 md:!bg-transparent md:p-0 md:!shadow-none">
                <div className="flex items-baseline gap-2.5">
                  <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("SMBv3 共享")}</span>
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
