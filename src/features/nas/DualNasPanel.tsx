import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeSnapshot } from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";
import { StructuredResultView } from "../../components/v5/StructuredResultView";
import { KnowledgeMemoryPanel } from "./KnowledgeMemoryPanel";
import { StorageTierRegistryPanel } from "./StorageTierRegistryPanel";
import { PowerModePanel } from "../power/PowerModePanel";
import { mergeNasNodes } from "./mergeNasNodes";

function fmtSize(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)} GB`;
}

function formatAge(ageSec?: number): string {
  if (typeof ageSec !== "number" || ageSec < 0) return "";
  if (ageSec < 60) return tr("{0} 秒前", Math.round(ageSec));
  if (ageSec < 3600) return tr("{0} 分钟前", Math.round(ageSec / 60));
  return tr("{0} 小时前", Math.round(ageSec / 3600));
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
  const [inspectTitle, setInspectTitle] = useState("");
  const [inspectData, setInspectData] = useState<unknown>(null);
  const [inspectErr, setInspectErr] = useState("");
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [fileQuery, setFileQuery] = useState("");

  const mergedNas = mergeNasNodes(spoke?.nas, fleetNodes);
  if (mergedNas.length === 0) return null;

  const fnosSearchable = mergedNas.filter((n) => n.kind !== "ssh");
  const fleetById = new Map((fleetNodes ?? []).map((n) => [n.id.toLowerCase(), n]));

  const inspectDisk = async (profile: string, disk: string) => {
    const key = `${profile}:${disk}`;
    setBusyKey(key);
    setInspectErr("");
    setInspectData(null);
    try {
      const rec = await runControlPlaneAction("nas.storage", { profile, disk, smart: false });
      setInspectTitle(`${profile.toUpperCase()} / ${disk}`);
      setInspectData(rec.result ?? rec);
    } catch (err) {
      setInspectErr(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyKey(null);
    }
  };

  const searchFiles = async (profile: string) => {
    const q = fileQuery.trim();
    if (!q) return;
    const key = `search:${profile}`;
    setBusyKey(key);
    setInspectErr("");
    setInspectData(null);
    try {
      const rec = await runControlPlaneAction("nas.files", { profile, query: q });
      setInspectTitle(`${profile.toUpperCase()} · ${tr("文件检索")} "${q}"`);
      setInspectData(rec.result ?? rec);
    } catch (err) {
      setInspectErr(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyKey(null);
    }
  };

  return (
    <section className="flex flex-col gap-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2.5">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("NAS 存储中心")} ({mergedNas.length})
          </span>
          {spoke && (
            <span className={`u5-mono text-[length:var(--u5-fs-xs)] ${spoke.stale ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"}`}>
              {spoke.stale
                ? tr("遥测缓存陈旧 · {0}", formatAge(spoke.ageSec))
                : tr("多机实时遥测 · {0}", formatAge(spoke.ageSec))}
            </span>
          )}
        </div>
        {fnosSearchable.length > 0 && (
          <div className="flex items-center gap-2">
            <input
              type="search"
              value={fileQuery}
              onChange={(e) => setFileQuery(e.target.value)}
              placeholder={tr("跨 NAS 只读搜文件")}
              className="u5-input h-[28px] w-[176px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
            />
            {fnosSearchable.map((n) => (
              <button
                key={`srch-${n.profile}`}
                type="button"
                disabled={busyKey !== null || !fileQuery.trim()}
                onClick={() => void searchFiles(n.profile)}
                className="u5-btn u5-btn-secondary h-[28px] px-2.5 u5-mono text-[length:var(--u5-fs-xs)]"
              >
                {n.profile.toUpperCase()}
              </button>
            ))}
          </div>
        )}
      </div>

      {inspectErr && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{inspectErr}</div>}
      {inspectData != null && (
        <StructuredResultView title={inspectTitle} data={inspectData} onClose={() => setInspectData(null)} />
      )}

      <PowerModePanel />

      {!hideKnowledge && <KnowledgeMemoryPanel initial={spoke?.knowledge} />}

      <StorageTierRegistryPanel tiers={spoke?.storageTiers} />

      <div
        className={`grid grid-cols-1 border-b border-[var(--u5-hairline)] ${
          mergedNas.length === 3 || mergedNas.length >= 5 ? "lg:grid-cols-3" : "lg:grid-cols-2"
        }`}
      >
        {mergedNas.map((nas, idx) => {
          const cols = mergedNas.length === 3 || mergedNas.length >= 5 ? 3 : 2;
          const colIdx = idx % cols;
          const rowIdx = Math.floor(idx / cols);
          const prom = fleetById.get(nas.profile.toLowerCase());
          const volumes = prom?.volumes ?? [];
          const arrays = nas.arrays ?? [];
          const physicalDisks = (nas.disks ?? []).filter(
            (d) => !/^(md\d+|dm-\d+|loop\d+|zram\d+|mmcblk\d+)/i.test(d.name),
          );
          const disks = physicalDisks.length > 0 ? physicalDisks : (nas.disks ?? []);
          const webHref = prom?.webUrl && /^https?:\/\//i.test(prom.webUrl) ? prom.webUrl : undefined;
          const isFnos = nas.kind !== "ssh";
          const hddDisks = disks.filter((d) => !/^nvme/i.test(d.name));
          const standbyHdds = hddDisks.filter((d) => d.powerState === "standby" || d.powerState === "sleeping").length;
          const allNvme = disks.length > 0 && hddDisks.length === 0;

          return (
            <div
              key={nas.profile}
              className={`flex min-w-0 flex-col gap-4 py-5 ${
                idx > 0 ? "border-t border-[var(--u5-hairline)]" : ""
              } ${
                rowIdx === 0 ? "lg:border-t-0" : "lg:border-t lg:border-[var(--u5-hairline)]"
              } ${
                colIdx > 0 ? "lg:border-l lg:border-[var(--u5-hairline)] lg:pl-5" : ""
              } ${
                colIdx < cols - 1 ? "lg:pr-5" : ""
              }`}
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${nas.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                  <span className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                    {prom?.name || nas.name || nas.profile.toUpperCase()}
                  </span>
                </div>
                <div className="flex shrink-0 items-center gap-3">
                  {allNvme && (
                    <span className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-blue-soft)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)]">
                      {tr("全闪常驻")}
                    </span>
                  )}
                  {!allNvme && hddDisks.length > 0 && (
                    <span
                      className={`u5-mono rounded-[var(--u5-r-xs)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] ${
                        standbyHdds > 0
                          ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                      }`}
                    >
                      {tr("休眠")} {standbyHdds}/{hddDisks.length}
                    </span>
                  )}
                  {typeof nas.tempC === "number" && (
                    <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{Math.round(nas.tempC)}°C</span>
                  )}
                  {webHref && (
                    <a href={webHref} target="_blank" rel="noreferrer" className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
                      {isFnos ? "fnOS" : tr("管理后台")}
                    </a>
                  )}
                </div>
              </div>

              {nas.cpuModel && <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{nas.cpuModel}</span>}

              <div className="flex flex-wrap gap-x-4 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                {typeof nas.load1 === "number" && <span>{tr("负载")} {nas.load1.toFixed(2)}</span>}
                {typeof nas.memUsedGb === "number" && typeof nas.memTotalGb === "number" && (
                  <span>{tr("内存")} {nas.memUsedGb.toFixed(1)}/{nas.memTotalGb.toFixed(1)}G</span>
                )}
                {nas.dockerAvailable && <span className="text-[var(--u5-ok)]">Docker {nas.dockerRunning ?? 0}/{nas.dockerTotal ?? 0}</span>}
                {typeof nas.appsTotal === "number" && (
                  <span>
                    {tr("应用")} {nas.appsTotal}
                    {(nas.appsUpgradeable ?? 0) > 0 ? ` (${tr("可更新")} ${nas.appsUpgradeable})` : ""}
                  </span>
                )}
              </div>

              {(nas.services?.length ?? 0) > 0 && (
                <div className="flex flex-col gap-1.5">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {tr("AI 记忆与核心服务探活")}
                  </span>
                  <div className="flex flex-wrap gap-1.5">
                    {nas.services!.map((svc) => (
                      <span
                        key={`${nas.profile}-${svc.name}`}
                        className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2 py-1 u5-mono text-[length:var(--u5-fs-xs)] ${
                          svc.online ? "text-[var(--u5-ink)]" : "text-[var(--u5-bad)]"
                        }`}
                      >
                        <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${svc.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                        <span>{svc.name}</span>
                        {typeof svc.latencyMs === "number" && (
                          <span className="text-[var(--u5-ink-3)]">{Math.round(svc.latencyMs)}ms</span>
                        )}
                      </span>
                    ))}
                  </div>
                </div>
              )}

              {arrays.length > 0 && (
                <div className="flex flex-col gap-2">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {isFnos ? tr("fnOS 存储池 / RAID") : tr("存储池 / 数据卷")}
                  </span>
                  {arrays.map((arr) => {
                    const mdState = (arr.md ?? []).map((m) => `${m.name}:${m.state}`).join(", ");
                    const barColor = arr.usedPct >= 92 ? "bg-[var(--u5-bad)]" : arr.usedPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]";
                    const ratio = Math.min(1, Math.max(0.02, arr.usedPct / 100));
                    return (
                      <div key={arr.name} className="flex flex-col gap-1">
                        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                          <span className="truncate text-[var(--u5-ink)]">
                            {arr.comment || arr.mountpoint || arr.name}
                            {arr.level ? ` (${arr.level.toUpperCase()})` : ""}
                            {mdState ? ` · ${mdState}` : ""}
                          </span>
                          <span className="u5-mono shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
                            {fmtSize(arr.usedGb)} / {fmtSize(arr.totalGb)} ({arr.usedPct.toFixed(1)}%)
                          </span>
                        </div>
                        <div className="u5-meter-track">
                          <div className={`u5-meter-fill ${barColor}`} style={{ transform: `scaleX(${ratio})` }} />
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}

              {volumes.length > 0 && (
                <div className="flex flex-col gap-1.5">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("实时挂载卷")}</span>
                  {volumes.map((v) => {
                    const barColor = v.usedPct >= 92 ? "bg-[var(--u5-bad)]" : v.usedPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]";
                    const ratio = Math.min(1, Math.max(0.02, v.usedPct / 100));
                    return (
                      <div key={v.mount} className="flex flex-col gap-1">
                        <div className="flex items-center justify-between gap-2 u5-mono text-[length:var(--u5-fs-xs)]">
                          <span className="truncate text-[var(--u5-ink-2)]">{v.mount}</span>
                          <span className="shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
                            {fmtSize(v.usedGb)} / {fmtSize(v.totalGb)} ({v.usedPct.toFixed(1)}%)
                          </span>
                        </div>
                        <div className="u5-meter-track">
                          <div className={`u5-meter-fill ${barColor}`} style={{ transform: `scaleX(${ratio})` }} />
                        </div>
                      </div>
                    );
                  })}
                </div>
              )}

              {disks.length > 0 && (
                <div className="flex flex-col gap-1.5">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {tr("物理磁盘")} ({disks.length})
                  </span>
                  <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
                    {disks.slice(0, 10).map((d) => {
                      const dKey = `${nas.profile}:${d.name}`;
                      return (
                        <div key={d.name} className="flex items-center justify-between gap-3 py-2 text-[length:var(--u5-fs-xs)]">
                          <div className="flex min-w-0 items-center gap-2">
                            <span className="shrink-0 u5-mono font-medium text-[var(--u5-ink)]">{d.name}</span>
                            {d.model && <span className="truncate u5-mono text-[var(--u5-ink-2)]">{d.model}</span>}
                          </div>
                          <div className="flex shrink-0 items-center gap-2.5 u5-mono whitespace-nowrap">
                            {d.powerState && (
                              <span
                                className={
                                  d.powerState === "standby" || d.powerState === "sleeping"
                                    ? "text-[var(--u5-ok)]"
                                    : d.powerState === "nvme"
                                      ? "text-[var(--u5-blue)]"
                                      : "text-[var(--u5-ink-3)]"
                                }
                              >
                                {d.powerState === "standby" || d.powerState === "sleeping"
                                  ? tr("休眠")
                                  : d.powerState === "nvme"
                                    ? "NVMe"
                                    : tr("活动")}
                              </span>
                            )}
                            {d.health && (
                              <span className={d.health === "PASSED" ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>
                                {d.health}
                              </span>
                            )}
                            {typeof d.tempC === "number" && <span className="text-[var(--u5-ink-2)]">{Math.round(d.tempC)}°C</span>}
                            {typeof d.powerOnHours === "number" && (
                              <span className="text-[var(--u5-ink-3)]">{d.powerOnHours}h</span>
                            )}
                            <button
                              type="button"
                              disabled={busyKey !== null}
                              onClick={() => void inspectDisk(nas.profile, d.name)}
                              className="u5-tactile min-w-[44px] text-right text-[var(--u5-blue)] hover:underline disabled:opacity-40"
                            >
                              {busyKey === dKey ? "…" : tr("查健康")}
                            </button>
                          </div>
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}
            </div>
          );
        })}
      </div>
    </section>
  );
}
