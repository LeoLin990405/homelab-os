import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeSnapshot } from "../../types/network";
import { KnowledgeMemoryPanel } from "./KnowledgeMemoryPanel";
import { StorageTierRegistryPanel } from "./StorageTierRegistryPanel";
import { PowerModePanel } from "../power/PowerModePanel";
import { mergeNasNodes } from "./mergeNasNodes";
import { resolveMountLabel, resolveServiceOrProcess } from "../../semantic/index.ts";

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
  const mergedNas = mergeNasNodes(spoke?.nas, fleetNodes);
  if (mergedNas.length === 0) return null;

  const fleetById = new Map((fleetNodes ?? []).map((n) => [n.id.toLowerCase(), n]));

  return (
    <section className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
            {tr("数据中心与存储分级")}
          </span>
          {spoke && (
            <span className={`u5-mono text-[length:var(--u5-fs-xs)] ${spoke.stale ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"}`}>
              {spoke.stale
                ? tr("遥测缓存陈旧 · {0}", formatAge(spoke.ageSec))
                : tr("多机实时遥测 · {0}", formatAge(spoke.ageSec))}
            </span>
          )}
        </div>
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("只读态势观测 · 文件归档与磁盘运维交由 AI 通过 CLI 与 MCP 执行")}
        </span>
      </div>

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
          const managedHdds = disks.filter(
            (d) => d.powerState === "standby" || d.powerState === "sleeping" || d.powerState === "active/idle" || d.powerState === "active",
          );
          const standbyHdds = managedHdds.filter((d) => d.powerState === "standby" || d.powerState === "sleeping").length;
          const allNvme =
            disks.length > 0 &&
            managedHdds.length === 0 &&
            disks.some((d) => /^nvme/i.test(d.name) || d.powerState === "nvme");

          return (
            <div
              key={nas.profile}
              className={`flex min-w-0 flex-col gap-3.5 py-5 ${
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
                <div className="flex shrink-0 items-center gap-2.5">
                  {allNvme && (
                    <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                      {tr("全闪常驻")}
                    </span>
                  )}
                  {!allNvme && managedHdds.length > 0 && (
                    <span
                      className={`u5-badge ${
                        standbyHdds > 0
                          ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                      }`}
                    >
                      {tr("机械盘休眠 {0}/{1}", standbyHdds, managedHdds.length)}
                    </span>
                  )}
                  {typeof nas.tempC === "number" && (
                    <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{Math.round(nas.tempC)}°C</span>
                  )}
                  {webHref && (
                    <a href={webHref} target="_blank" rel="noreferrer" className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
                      {isFnos ? tr("飞牛后台") : tr("管理后台")}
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
                {nas.dockerAvailable && <span className="text-[var(--u5-ok)]">{tr("容器")} {nas.dockerRunning ?? 0}/{nas.dockerTotal ?? 0}</span>}
                {disks.length > 0 && <span>{tr("物理盘 {0} 块", disks.length)}</span>}
              </div>

              {(nas.services?.length ?? 0) > 0 && (
                <div className="flex flex-col gap-1.5">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {tr("核心检索与记忆服务")}
                  </span>
                  <div className="flex flex-wrap gap-1.5">
                    {nas.services!.map((svc) => {
                      const term = resolveServiceOrProcess(svc.name);
                      return (
                        <span
                          key={`${nas.profile}-${svc.name}`}
                          title={term.technical || svc.name}
                          className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2 py-1 text-[length:var(--u5-fs-xs)] ${
                            svc.online ? "text-[var(--u5-ink)]" : "text-[var(--u5-bad)]"
                          }`}
                        >
                          <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${svc.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                          <span>{term.label}</span>
                          {typeof svc.latencyMs === "number" && (
                            <span className="u5-mono text-[var(--u5-ink-3)]">{Math.round(svc.latencyMs)}ms</span>
                          )}
                        </span>
                      );
                    })}
                  </div>
                </div>
              )}

              {arrays.length > 0 && (
                <div className="flex flex-col gap-2">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {tr("存储池与阵列容量")}
                  </span>
                  {arrays.map((arr) => {
                    const barColor = arr.usedPct >= 92 ? "bg-[var(--u5-bad)]" : arr.usedPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]";
                    const ratio = Math.min(1, Math.max(0.02, arr.usedPct / 100));
                    const poolLabel = arr.comment || (arr.mountpoint ? resolveMountLabel(arr.mountpoint) : arr.name);
                    return (
                      <div key={arr.name} className="flex flex-col gap-1">
                        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                          <span className="truncate text-[var(--u5-ink)]">
                            {poolLabel}
                            {arr.level ? ` (${arr.level.toUpperCase()})` : ""}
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

              {volumes.length > 0 && arrays.length === 0 && (
                <div className="flex flex-col gap-1.5">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("存储空间占用")}</span>
                  {volumes.map((v) => {
                    const barColor = v.usedPct >= 92 ? "bg-[var(--u5-bad)]" : v.usedPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]";
                    const ratio = Math.min(1, Math.max(0.02, v.usedPct / 100));
                    return (
                      <div key={v.mount} className="flex flex-col gap-1">
                        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                          <span className="truncate text-[var(--u5-ink-2)]">{resolveMountLabel(v.mount)}</span>
                          <span className="u5-mono shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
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
            </div>
          );
        })}
      </div>
    </section>
  );
}
