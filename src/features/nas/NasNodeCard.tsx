import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeNASSnapshot } from "../../types/network";
import { resolveMountLabel, resolveServiceOrProcess } from "../../semantic/index.ts";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import { InstrumentPanel } from "../../components/v5/UniFiPrimitives";

export function fmtNasSize(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)} GB`;
}

function fmtNasCompact(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(1)}T` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(0)}G`;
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

export function filterPhysicalNasDisks(nas: SpokeNASSnapshot) {
  const phys = (nas.disks ?? []).filter(
    (d) => !/^(md\d+|dm-\d+|loop\d+|zram\d+|mmcblk\d+)/i.test(d.name),
  );
  return phys.length > 0 ? phys : (nas.disks ?? []);
}

export function NasNodeCard({
  nas,
  prom,
}: {
  nas: SpokeNASSnapshot;
  prom?: FleetNode;
}) {
  const volumes = prom?.volumes ?? [];
  const arrays = nas.arrays ?? [];
  const disks = filterPhysicalNasDisks(nas);
  const webHref = prom?.webUrl && /^https?:\/\//i.test(prom.webUrl) ? prom.webUrl : undefined;
  const isFnos = nas.kind !== "ssh";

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

  const nodeUsedGb = arrays.length > 0
    ? arrays.reduce((s, a) => s + a.usedGb, 0)
    : volumes.reduce((s, v) => s + v.usedGb, 0);
  const nodeTotalGb = arrays.length > 0
    ? arrays.reduce((s, a) => s + a.totalGb, 0)
    : volumes.reduce((s, v) => s + v.totalGb, 0);
  const nodeUsedPct = nodeTotalGb > 0 ? (nodeUsedGb / nodeTotalGb) * 100 : 0;

  const memPct =
    typeof nas.memUsedGb === "number" && typeof nas.memTotalGb === "number" && nas.memTotalGb > 0
      ? (nas.memUsedGb / nas.memTotalGb) * 100
      : null;

  const maxDiskTemp = disks.reduce((max, d) => {
    const awake = d.powerState !== "standby" && d.powerState !== "sleeping";
    return awake && typeof d.tempC === "number" && d.tempC > max ? d.tempC : max;
  }, 0);

  const diskSummary = allNvme
    ? tr("全闪常驻")
    : managedHdds.length > 0
      ? tr("机械休眠 {0}/{1}", standbyHdds, managedHdds.length)
      : disks.length > 0
        ? tr("物理盘 {0} 块", disks.length)
        : undefined;

  return (
    <InstrumentPanel
      variant="cell"
      title={prom?.name || nas.name || nas.profile.toUpperCase()}
      subtitle={nas.cpuModel}
      tone={nas.online ? undefined : "bad"}
      badge={diskSummary}
      actions={
        webHref ? (
          <a
            href={webHref}
            target="_blank"
            rel="noreferrer"
            className="u5-btn u5-btn-secondary inline-flex h-[26px] items-center px-2.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
          >
            {isFnos ? tr("飞牛后台") : tr("管理后台")}
          </a>
        ) : undefined
      }
      className="min-w-0"
    >
      <div className="grid grid-cols-2 gap-y-3 divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] py-3 sm:grid-cols-4 sm:divide-x">
        <div className="flex min-w-0 flex-col gap-0.5 sm:pr-3">
          <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("存储池")}</span>
          <span
            className={`u5-mono text-[16px] font-semibold leading-tight tracking-[-0.02em] ${
              nodeUsedPct >= 92
                ? "text-[var(--u5-bad)]"
                : nodeUsedPct >= 85
                  ? "text-[var(--u5-warn)]"
                  : "text-[var(--u5-ink)]"
            }`}
          >
            {nodeTotalGb > 0 ? `${nodeUsedPct.toFixed(1)}%` : "—"}
          </span>
          <span className="u5-mono truncate text-[11px] text-[var(--u5-ink-3)]">
            {nodeTotalGb > 0 ? `${fmtNasCompact(nodeUsedGb)}/${fmtNasCompact(nodeTotalGb)}` : tr("无池数据")}
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-0.5 sm:px-3">
          <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("主机温度")}</span>
          <span
            className={`u5-mono text-[16px] font-semibold leading-tight tracking-[-0.02em] ${
              typeof nas.tempC !== "number"
                ? "text-[var(--u5-ink-3)]"
                : nas.tempC >= 82
                  ? "text-[var(--u5-bad)]"
                  : nas.tempC >= 70
                    ? "text-[var(--u5-warn)]"
                    : "text-[var(--u5-ink)]"
            }`}
          >
            {typeof nas.tempC === "number" ? `${Math.round(nas.tempC)}°C` : "—"}
          </span>
          <span className="u5-mono truncate text-[11px] text-[var(--u5-ink-3)]">
            {typeof nas.load1 === "number" ? `${tr("负载")} ${nas.load1.toFixed(2)}` : tr("散热正常")}
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-0.5 sm:px-3">
          <span className="text-[11px] text-[var(--u5-ink-3)]">
            {maxDiskTemp > 0 ? tr("最高盘温") : tr("物理硬盘")}
          </span>
          <span
            className={`u5-mono text-[16px] font-semibold leading-tight tracking-[-0.02em] ${
              maxDiskTemp >= 58
                ? "text-[var(--u5-bad)]"
                : maxDiskTemp >= 50
                  ? "text-[var(--u5-warn)]"
                  : "text-[var(--u5-ink)]"
            }`}
          >
            {maxDiskTemp > 0 ? `${Math.round(maxDiskTemp)}°C` : disks.length > 0 ? `${disks.length}` : "—"}
          </span>
          <span className="u5-mono truncate text-[11px] text-[var(--u5-ink-3)]">
            {disks.length > 0 ? tr("共 {0} 块盘", disks.length) : tr("未上报盘位")}
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-0.5 sm:pl-3">
          <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("内存与容器")}</span>
          <span
            className={`u5-mono text-[16px] font-semibold leading-tight tracking-[-0.02em] ${
              memPct === null
                ? "text-[var(--u5-ink-3)]"
                : memPct >= 94
                  ? "text-[var(--u5-bad)]"
                  : memPct >= 85
                    ? "text-[var(--u5-warn)]"
                    : "text-[var(--u5-ink)]"
            }`}
          >
            {memPct !== null ? `${Math.round(memPct)}%` : "—"}
          </span>
          <span className="u5-mono truncate text-[11px] text-[var(--u5-ink-3)]">
            {typeof nas.memUsedGb === "number" && typeof nas.memTotalGb === "number"
              ? `${nas.memUsedGb.toFixed(1)}/${nas.memTotalGb.toFixed(0)}G${nas.dockerAvailable ? ` · ${nas.dockerRunning ?? 0}/${nas.dockerTotal ?? 0}` : ""}`
              : nas.dockerAvailable
                ? `${tr("容器")} ${nas.dockerRunning ?? 0}/${nas.dockerTotal ?? 0}`
                : "—"}
          </span>
        </div>
      </div>

      {(nas.services?.length ?? 0) > 0 && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[length:var(--u5-fs-xs)]">
          <span className="text-[var(--u5-ink-3)]">{tr("检索服务")}</span>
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
                  className={`inline-flex cursor-help items-center gap-1.5 whitespace-nowrap ${
                    svc.online ? "text-[var(--u5-ink)]" : "text-[var(--u5-bad)]"
                  }`}
                >
                  <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${svc.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                  <span className="font-medium">{term.label}</span>
                  {typeof svc.latencyMs === "number" && (
                    <span className="u5-mono text-[var(--u5-ink-3)]">{Math.round(svc.latencyMs)}ms</span>
                  )}
                </span>
              </ModernTooltip>
            );
          })}
        </div>
      )}

      {arrays.length > 0 && (
        <div className="flex flex-col gap-2">
          {arrays.map((arr) => {
            const barColor =
              arr.usedPct >= 92
                ? "bg-[var(--u5-bad)]"
                : arr.usedPct >= 85
                  ? "bg-[var(--u5-warn)]"
                  : "bg-[var(--u5-bar-1)]";
            const ratio = Math.min(1, Math.max(0.015, arr.usedPct / 100));
            const poolLabel = arr.comment || (arr.mountpoint ? resolveMountLabel(arr.mountpoint) : arr.name);
            const raidTip = arr.mountpoint
              ? `${explainRaidLevel(arr.level)} · ${tr("挂载点")} ${arr.mountpoint}`
              : explainRaidLevel(arr.level);
            return (
              <div key={arr.name} className="flex flex-col gap-1">
                <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                  <ModernTooltip content={raidTip}>
                    <span className="flex min-w-0 cursor-help items-center gap-2 truncate text-[var(--u5-ink)]">
                      <span className="truncate font-medium">{poolLabel}</span>
                      {arr.level && (
                        <span className="u5-mono shrink-0 text-[11px] text-[var(--u5-ink-3)]">
                          {arr.level.toUpperCase()}
                        </span>
                      )}
                    </span>
                  </ModernTooltip>
                  <span className="u5-mono shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
                    {fmtNasSize(arr.usedGb)} / {fmtNasSize(arr.totalGb)} ({arr.usedPct.toFixed(1)}%)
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
        <div className="flex flex-col gap-2">
          {volumes.map((v) => {
            const barColor =
              v.usedPct >= 92
                ? "bg-[var(--u5-bad)]"
                : v.usedPct >= 85
                  ? "bg-[var(--u5-warn)]"
                  : "bg-[var(--u5-bar-1)]";
            const ratio = Math.min(1, Math.max(0.015, v.usedPct / 100));
            return (
              <div key={v.mount} className="flex flex-col gap-1">
                <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
                  <ModernTooltip content={tr("文件系统挂载路径：{0}", v.mount)}>
                    <span className="cursor-help truncate text-[var(--u5-ink-2)]">{resolveMountLabel(v.mount)}</span>
                  </ModernTooltip>
                  <span className="u5-mono shrink-0 whitespace-nowrap text-[var(--u5-ink-2)]">
                    {fmtNasSize(v.usedGb)} / {fmtNasSize(v.totalGb)} ({v.usedPct.toFixed(1)}%)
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
    </InstrumentPanel>
  );
}
