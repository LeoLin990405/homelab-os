import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeNASSnapshot } from "../../types/network";
import { resolveMountLabel, resolveServiceOrProcess } from "../../semantic/index.ts";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import {
  InstrumentPanel,
  PrecisionGauge,
  SegmentedCapacityBar,
  type CapacitySegment,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";

export function fmtNasSize(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)} GB`;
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

  const badgeLabel = allNvme
    ? tr("全闪常驻")
    : managedHdds.length > 0
      ? tr("机械盘休眠 {0}/{1}", standbyHdds, managedHdds.length)
      : undefined;
  const badgeTone: TelemetryTone = allNvme ? "blue" : standbyHdds > 0 ? "ok" : "default";

  const poolSegments: CapacitySegment[] = [];
  if (nodeTotalGb > 0) {
    const freeGb = Math.max(0, nodeTotalGb - nodeUsedGb);
    poolSegments.push({
      id: "used",
      label: allNvme ? tr("全闪已用") : tr("存储池已用"),
      value: nodeUsedGb,
      tone: nodeUsedPct >= 92 ? "bad" : nodeUsedPct >= 85 ? "warn" : allNvme ? "blue" : "ok",
      displayValue: `${fmtNasSize(nodeUsedGb)} (${nodeUsedPct.toFixed(1)}%)`,
    });
    poolSegments.push({
      id: "free",
      label: tr("可用余量"),
      value: freeGb,
      tone: "offline",
      displayValue: fmtNasSize(freeGb),
    });
  }

  return (
    <InstrumentPanel
      title={prom?.name || nas.name || nas.profile.toUpperCase()}
      subtitle={nas.cpuModel}
      tone={nas.online ? "ok" : "bad"}
      badge={badgeLabel}
      badgeTone={badgeTone}
      actions={
        webHref ? (
          <a
            href={webHref}
            target="_blank"
            rel="noreferrer"
            className="u5-btn u5-btn-secondary inline-flex h-[26px] items-center px-2.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)]"
          >
            {isFnos ? tr("飞牛后台") : tr("管理后台")}
          </a>
        ) : undefined
      }
      className="min-w-0"
    >
      {(typeof nas.tempC === "number" || nodeTotalGb > 0 || maxDiskTemp > 0 || memPct !== null) && (
        <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-3">
          {nodeTotalGb > 0 && (
            <PrecisionGauge
              label={tr("存储池占用")}
              value={nodeUsedPct}
              max={100}
              unit="%"
              displayValue={nodeUsedPct.toFixed(1)}
              sublabel={`${fmtNasSize(nodeUsedGb)} / ${fmtNasSize(nodeTotalGb)}`}
              warnAt={85}
              badAt={92}
            />
          )}
          {typeof nas.tempC === "number" && (
            <PrecisionGauge
              label={tr("主机核心温度")}
              value={Math.round(nas.tempC)}
              max={95}
              unit="°C"
              sublabel={nas.tempC >= 70 ? tr("风道负载偏高") : tr("散热正常")}
              warnAt={70}
              badAt={82}
            />
          )}
          {maxDiskTemp > 0 ? (
            <PrecisionGauge
              label={tr("最高盘温")}
              value={Math.round(maxDiskTemp)}
              max={75}
              unit="°C"
              sublabel={tr("物理盘 {0} 块", disks.length)}
              warnAt={50}
              badAt={58}
            />
          ) : memPct !== null && typeof nas.memUsedGb === "number" && typeof nas.memTotalGb === "number" ? (
            <PrecisionGauge
              label={tr("内存占用")}
              value={memPct}
              max={100}
              unit="%"
              displayValue={memPct.toFixed(0)}
              sublabel={`${nas.memUsedGb.toFixed(1)}/${nas.memTotalGb.toFixed(1)}G`}
              warnAt={85}
              badAt={94}
            />
          ) : null}
        </div>
      )}

      <div className="u5-mono flex flex-wrap gap-x-4 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
        {typeof nas.load1 === "number" && <span>{tr("负载")} {nas.load1.toFixed(2)}</span>}
        {typeof nas.memUsedGb === "number" && typeof nas.memTotalGb === "number" && (
          <span>{tr("内存")} {nas.memUsedGb.toFixed(1)}/{nas.memTotalGb.toFixed(1)}G</span>
        )}
        {nas.dockerAvailable && (
          <span className="text-[var(--u5-ok)]">
            {tr("容器")} {nas.dockerRunning ?? 0}/{nas.dockerTotal ?? 0}
          </span>
        )}
        {disks.length > 0 && <span>{tr("物理盘 {0} 块", disks.length)}</span>}
      </div>

      {poolSegments.length > 0 && (
        <SegmentedCapacityBar total={nodeTotalGb} segments={poolSegments} heightClass="h-2" />
      )}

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
        <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3">
          <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            {tr("存储空间占用")}
          </span>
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
