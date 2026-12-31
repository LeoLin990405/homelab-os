import { useMemo } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeThermalHost } from "../../types/network";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";

export function MachinesOverviewStrip({
  nodes,
  thermalByHost,
}: {
  nodes: FleetNode[];
  thermalByHost: Map<string, SpokeThermalHost>;
}) {
  const stats = useMemo(() => {
    let online = 0;
    let standby = 0;
    let offlineAlert = 0;
    let failedUnits = 0;
    let hottestTemp: number | null = null;
    let hottestName = "";

    for (const n of nodes) {
      if (n.online) {
        online += 1;
        const th = thermalByHost.get(n.id.toLowerCase());
        const t = n.maxTempC ?? n.tempC ?? th?.cpuMaxC;
        if (typeof t === "number" && t > 0 && (hottestTemp === null || t > hottestTemp)) {
          hottestTemp = t;
          hottestName = n.name;
        }
        failedUnits += n.failedUnits ?? 0;
      } else if (n.powerMode === "on-demand") {
        standby += 1;
      } else {
        offlineAlert += 1;
      }
    }
    return { online, standby, offlineAlert, failedUnits, hottestTemp, hottestName };
  }, [nodes, thermalByHost]);

  return (
    <section className="grid grid-cols-1 gap-y-4 divide-[var(--u5-hairline)] border-b border-[var(--u5-hairline)] pb-5 sm:grid-cols-3 sm:divide-x">
      <ModernTooltip
        content={
          stats.offlineAlert > 0
            ? tr("有 {0} 台常驻设备未响应探活；按需休眠节点不计入异常离线", stats.offlineAlert)
            : tr("全部常驻节点在线；{0} 台按需设备处于休眠节能态", stats.standby)
        }
      >
        <div className="flex min-w-0 cursor-help flex-col gap-1 sm:pr-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全网设备在线")}</span>
          <div className="u5-mono flex items-baseline gap-1.5">
            <span
              className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${
                stats.offlineAlert > 0 ? "text-[var(--u5-bad)]" : "text-[var(--u5-ink)]"
              }`}
            >
              {stats.online}/{nodes.length}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {stats.offlineAlert > 0 ? tr("{0} 异常", stats.offlineAlert) : tr("常驻在线")}
            </span>
          </div>
          <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {stats.standby > 0 ? tr("另有 {0} 台按需休眠节能", stats.standby) : tr("全部设备均在运行中")}
          </span>
        </div>
      </ModernTooltip>

      <ModernTooltip
        content={
          stats.hottestTemp !== null
            ? tr("聚合全网 CPU/SoC 温度读数，达到 75°C 及以上触发高温提醒（当前峰值：{0}）", stats.hottestName)
            : tr("等待各主机上报 AppleSMC / hwmon 温度传感器读数")
        }
      >
        <div className="flex min-w-0 cursor-help flex-col gap-1 sm:px-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全网温控峰值")}</span>
          <div className="u5-mono flex items-baseline gap-1">
            <span
              className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${
                stats.hottestTemp !== null && stats.hottestTemp >= 75 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"
              }`}
            >
              {stats.hottestTemp !== null ? Math.round(stats.hottestTemp) : "—"}
            </span>
            {stats.hottestTemp !== null && (
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">°C</span>
            )}
          </div>
          <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {stats.hottestName
              ? `${stats.hottestTemp !== null && stats.hottestTemp >= 75 ? tr("温度偏高") : tr("散热平稳")} · ${stats.hottestName}`
              : tr("暂无温度传感读数")}
          </span>
        </div>
      </ModernTooltip>

      <ModernTooltip
        content={
          stats.failedUnits > 0
            ? tr("全网共发现 {0} 个失败的 systemd 守护服务，建议点击标红主机核查日志", stats.failedUnits)
            : tr("所有在线节点的 systemd 与后台守护进程均处于正常状态")
        }
      >
        <div className="flex min-w-0 cursor-help flex-col gap-1 sm:pl-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("系统服务健康")}</span>
          <div className="u5-mono flex items-baseline gap-1.5">
            <span
              className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${
                stats.failedUnits > 0 ? "text-[var(--u5-bad)]" : "text-[var(--u5-ink)]"
              }`}
            >
              {stats.failedUnits}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {stats.failedUnits > 0 ? tr("个异常服务") : tr("无失败单元")}
            </span>
          </div>
          <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {stats.failedUnits > 0 ? tr("点击标红设备核查日志") : tr("全网守护进程运行正常")}
          </span>
        </div>
      </ModernTooltip>
    </section>
  );
}
