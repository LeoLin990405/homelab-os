import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeSnapshot } from "../../types/network";
import { KnowledgeMemoryPanel } from "./KnowledgeMemoryPanel";
import { StorageTierRegistryPanel } from "./StorageTierRegistryPanel";
import { PowerModePanel } from "../power/PowerModePanel";
import { mergeNasNodes } from "./mergeNasNodes";
import { resolveMountLabel, resolveServiceOrProcess } from "../../semantic/index.ts";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";

function fmtSize(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)} GB`;
}

function formatAge(ageSec?: number): string {
  if (typeof ageSec !== "number" || ageSec < 0) return "";
  if (ageSec < 60) return tr("{0} 秒前", Math.round(ageSec));
  if (ageSec < 3600) return tr("{0} 分钟前", Math.round(ageSec / 60));
  return tr("{0} 小时前", Math.round(ageSec / 3600));
}

function explainRaidLevel(level?: string): string {
  const l = (level || "").trim().toLowerCase();
  if (!l) return tr("独立存储池，按当前挂载卷统计已用与总容量");
  if (l === "raid1" || l === "mirror") return tr("RAID 1 镜像阵列：双盘实时互为备份，允许任意单盘故障不丢数据");
  if (l === "raid5" || l === "raidz1" || l === "raidz") return tr("RAID 5 分布式校验：兼顾容量与容错，允许单块硬盘故障后重建");
  if (l === "raid6" || l === "raidz2") return tr("RAID 6 双重校验：最多允许同时两块硬盘故障，适合大容量归档");
  if (l === "raid10" || l === "raid1+0") return tr("RAID 10 镜像条带：兼具高读写吞吐与镜像容错能力");
  if (l === "raid0" || l === "stripe") return tr("RAID 0 条带模式：最大化吞吐与容量，无冗余容错，适合可重建热缓存");
  if (l === "basic" || l === "single") return tr("Basic 单盘模式：单块硬盘独立建卷，无跨盘冗余，故障需依赖外部备份");
  if (l === "linear" || l === "jbod") return tr("Linear / JBOD 串联模式：多盘顺序拼接扩容，无跨盘冗余");
  return tr("阵列模式 {0}：由 NAS 存储管理器维护底层卷与空间分配", level!.toUpperCase());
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

  let onlineNasCount = 0;
  let totalUsedGb = 0;
  let totalCapGb = 0;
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
    if (arrays.length > 0) {
      for (const arr of arrays) {
        totalUsedGb += arr.usedGb;
        totalCapGb += arr.totalGb;
      }
    } else {
      for (const v of volumes) {
        totalUsedGb += v.usedGb;
        totalCapGb += v.totalGb;
      }
    }
    const phys = (nas.disks ?? []).filter(
      (d) => !/^(md\d+|dm-\d+|loop\d+|zram\d+|mmcblk\d+)/i.test(d.name),
    );
    const disks = phys.length > 0 ? phys : (nas.disks ?? []);
    totalPhysicalDisks += disks.length;
    for (const d of disks) {
      if (d.powerState === "standby" || d.powerState === "sleeping") {
        totalStandbyHdds += 1;
        totalManagedHdds += 1;
      } else if (d.powerState === "active/idle" || d.powerState === "active") {
        totalManagedHdds += 1;
      }
    }
    for (const svc of nas.services ?? []) {
      totalServices += 1;
      if (svc.online) onlineServices += 1;
    }
  }

  const totalUsedPct = totalCapGb > 0 ? (totalUsedGb / totalCapGb) * 100 : 0;

  return (
    <section className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2.5">
          <span className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
            {tr("数据中心与存储分级")}
          </span>
          {spoke && (
            <ModernTooltip
              content={
                spoke.stale
                  ? tr("当前展示的是缓存遥测快照，后台正在等待下一轮多机健康拉取")
                  : tr("多机实时遥测通道在线，自动汇总各 NAS 存储池、盘位温度与检索服务状态")
              }
            >
              <span className={`u5-mono cursor-help text-[length:var(--u5-fs-xs)] font-medium ${spoke.stale ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"}`}>
                {spoke.stale
                  ? tr("遥测缓存陈旧 · {0}", formatAge(spoke.ageSec))
                  : tr("多机实时遥测 · {0}", formatAge(spoke.ageSec))}
              </span>
            </ModernTooltip>
          )}
        </div>
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("只读态势观测 · 文件归档与磁盘运维交由 AI 通过 CLI 与 MCP 执行")}
        </span>
      </div>

      <div className="u5-kpi-strip">
        <div className="u5-kpi-cell">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            {tr("NAS 节点在线")}
          </span>
          <div className="u5-mono flex items-baseline gap-1.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
            <span className={onlineNasCount === mergedNas.length ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}>
              {onlineNasCount}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] font-normal text-[var(--u5-ink-3)]">
              / {mergedNas.length} {tr("台")}
            </span>
          </div>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {onlineNasCount === mergedNas.length ? tr("全量存储节点可达") : tr("存在休眠或离线节点")}
          </span>
        </div>

        <div className="u5-kpi-cell">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            {tr("已纳管存储容量")}
          </span>
          <div className="u5-mono flex items-baseline gap-1.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
            <span>{totalCapGb > 0 ? fmtSize(totalUsedGb) : "—"}</span>
            {totalCapGb > 0 && (
              <span className="text-[length:var(--u5-fs-xs)] font-normal text-[var(--u5-ink-3)]">
                / {fmtSize(totalCapGb)}
              </span>
            )}
          </div>
          <span className={`u5-mono text-[length:var(--u5-fs-xs)] ${totalUsedPct >= 85 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-3)]"}`}>
            {totalCapGb > 0 ? tr("综合占用 {0}%", totalUsedPct.toFixed(1)) : tr("等待存储池上报")}
          </span>
        </div>

        <div className="u5-kpi-cell">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            {tr("物理硬盘与休眠")}
          </span>
          <div className="u5-mono flex items-baseline gap-1.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
            <span>{totalPhysicalDisks}</span>
            <span className="text-[length:var(--u5-fs-xs)] font-normal text-[var(--u5-ink-3)]">{tr("块")}</span>
          </div>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {totalManagedHdds > 0
              ? tr("机械盘休眠 {0}/{1}", totalStandbyHdds, totalManagedHdds)
              : tr("全闪阵列常驻运行")}
          </span>
        </div>

        <div className="u5-kpi-cell">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            {tr("核心检索与记忆服务")}
          </span>
          <div className="u5-mono flex items-baseline gap-1.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
            <span className={totalServices > 0 && onlineServices === totalServices ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink)]"}>
              {totalServices > 0 ? onlineServices : "—"}
            </span>
            {totalServices > 0 && (
              <span className="text-[length:var(--u5-fs-xs)] font-normal text-[var(--u5-ink-3)]">
                / {totalServices} {tr("在线")}
              </span>
            )}
          </div>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {totalServices === 0
              ? tr("当前节点无挂载服务")
              : onlineServices === totalServices
                ? tr("向量与存储服务正常")
                : tr("{0} 项服务待检查", totalServices - onlineServices)}
          </span>
        </div>
      </div>

      <PowerModePanel />

      {!hideKnowledge && <KnowledgeMemoryPanel initial={spoke?.knowledge} />}

      <StorageTierRegistryPanel tiers={spoke?.storageTiers} />

      <div
        className={`grid grid-cols-1 gap-4 ${
          mergedNas.length === 3 || mergedNas.length >= 5 ? "lg:grid-cols-3" : "lg:grid-cols-2"
        }`}
      >
        {mergedNas.map((nas) => {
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
            <article
              key={nas.profile}
              className="u5-precision-card flex min-w-0 flex-col gap-3.5"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-2">
                  <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${nas.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                  <span className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                    {prom?.name || nas.name || nas.profile.toUpperCase()}
                  </span>
                </div>
                <div className="flex shrink-0 items-center gap-2">
                  {allNvme && (
                    <ModernTooltip content={tr("全 NVMe 固态节点：无机械转盘，24 小时低功耗常驻承接热文件、知识库与向量检索")}>
                      <span className="u5-badge cursor-help bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                        {tr("全闪常驻")}
                      </span>
                    </ModernTooltip>
                  )}
                  {!allNvme && managedHdds.length > 0 && (
                    <ModernTooltip
                      content={
                        standbyHdds > 0
                          ? tr("已有 {0}/{1} 块机械硬盘进入停转休眠状态，可降低待机功耗、噪音与盘体磨损", standbyHdds, managedHdds.length)
                          : tr("当前 {0} 块机械硬盘均处于旋转读写/待命状态，空闲达阈值后将自动停转", managedHdds.length)
                      }
                    >
                      <span
                        className={`u5-badge cursor-help ${
                          standbyHdds > 0
                            ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                            : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                        }`}
                      >
                        {tr("机械盘休眠 {0}/{1}", standbyHdds, managedHdds.length)}
                      </span>
                    </ModernTooltip>
                  )}
                  {typeof nas.tempC === "number" && (
                    <ModernTooltip
                      content={
                        nas.tempC >= 70
                          ? tr("主机核心温度 {0}°C 偏高，建议检查风道或高负载容器", Math.round(nas.tempC))
                          : tr("主机当前核心温度 {0}°C，处于正常散热区间", Math.round(nas.tempC))
                      }
                    >
                      <span
                        className={`u5-mono cursor-help text-[length:var(--u5-fs-xs)] font-medium ${
                          nas.tempC >= 70 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"
                        }`}
                      >
                        {Math.round(nas.tempC)}°C
                      </span>
                    </ModernTooltip>
                  )}
                  {webHref && (
                    <a
                      href={webHref}
                      target="_blank"
                      rel="noreferrer"
                      className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] transition-colors hover:underline"
                    >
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
                <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {tr("核心检索与记忆服务")}
                  </span>
                  <div className="flex flex-wrap gap-1.5">
                    {nas.services!.map((svc) => {
                      const term = resolveServiceOrProcess(svc.name);
                      const tooltipText = svc.online
                        ? typeof svc.latencyMs === "number"
                          ? tr("{0}（{1}）运行正常，最近健康探测耗时 {2} ms", term.label, term.technical || svc.name, Math.round(svc.latencyMs))
                          : tr("{0}（{1}）运行正常", term.label, term.technical || svc.name)
                        : tr("{0}（{1}）当前未响应或已停止，请排查对应容器/服务日志", term.label, term.technical || svc.name);
                      return (
                        <ModernTooltip key={`${nas.profile}-${svc.name}`} content={tooltipText}>
                          <span
                            className={`inline-flex cursor-help items-center gap-1.5 whitespace-nowrap rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2 py-1 text-[length:var(--u5-fs-xs)] font-medium ${
                              svc.online ? "text-[var(--u5-ink)]" : "text-[var(--u5-bad)]"
                            }`}
                          >
                            <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${svc.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                            <span>{term.label}</span>
                            {typeof svc.latencyMs === "number" && (
                              <span className="u5-mono text-[var(--u5-ink-3)]">{Math.round(svc.latencyMs)}ms</span>
                            )}
                          </span>
                        </ModernTooltip>
                      );
                    })}
                  </div>
                </div>
              )}

              {arrays.length > 0 && (
                <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                    {tr("存储池与阵列容量")}
                  </span>
                  {arrays.map((arr) => {
                    const barColor = arr.usedPct >= 92 ? "bg-[var(--u5-bad)]" : arr.usedPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]";
                    const ratio = Math.min(1, Math.max(0.02, arr.usedPct / 100));
                    const poolLabel = arr.comment || (arr.mountpoint ? resolveMountLabel(arr.mountpoint) : arr.name);
                    const raidTip = arr.mountpoint
                      ? `${explainRaidLevel(arr.level)} · ${tr("挂载点")} ${arr.mountpoint}`
                      : explainRaidLevel(arr.level);
                    return (
                      <div key={arr.name} className="flex flex-col gap-1">
                        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                          <ModernTooltip content={raidTip}>
                            <span className="flex min-w-0 cursor-help items-center gap-1.5 truncate text-[var(--u5-ink)]">
                              <span className="truncate font-medium">{poolLabel}</span>
                              {arr.level && (
                                <span className="u5-badge shrink-0 bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                                  {arr.level.toUpperCase()}
                                </span>
                              )}
                            </span>
                          </ModernTooltip>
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
                <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3">
                  <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("存储空间占用")}</span>
                  {volumes.map((v) => {
                    const barColor = v.usedPct >= 92 ? "bg-[var(--u5-bad)]" : v.usedPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]";
                    const ratio = Math.min(1, Math.max(0.02, v.usedPct / 100));
                    return (
                      <div key={v.mount} className="flex flex-col gap-1">
                        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                          <ModernTooltip content={tr("文件系统挂载路径：{0}", v.mount)}>
                            <span className="cursor-help truncate text-[var(--u5-ink-2)]">{resolveMountLabel(v.mount)}</span>
                          </ModernTooltip>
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
            </article>
          );
        })}
      </div>
    </section>
  );
}
