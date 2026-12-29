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
    <section className="u5-kpi-strip">
      <div className="u5-kpi-cell">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全网设备在线")}</span>
        <div className="flex items-baseline gap-2">
          <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
            {stats.online}/{nodes.length}
          </span>
          <ModernTooltip
            content={
              stats.offlineAlert > 0
                ? tr("有 {0} 台常驻设备未响应探活；按需休眠节点不计入异常离线", stats.offlineAlert)
                : tr("全部常驻节点在线；{0} 台按需设备处于休眠节能态", stats.standby)
            }
          >
            <span
              className={`cursor-help text-[length:var(--u5-fs-xs)] ${
                stats.offlineAlert > 0 ? "text-[var(--u5-bad)]" : "text-[var(--u5-ok)]"
              }`}
            >
              {stats.offlineAlert > 0 ? tr("{0} 台异常离线", stats.offlineAlert) : tr("常驻全部在线")}
            </span>
          </ModernTooltip>
        </div>
        <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {stats.standby > 0 ? tr("另有 {0} 台处于按需休眠节能态", stats.standby) : tr("全部设备均在运行中")}
        </div>
      </div>

      <div className="u5-kpi-cell">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全网温控峰值")}</span>
        <div className="flex items-baseline gap-2">
          <ModernTooltip
            content={
              stats.hottestTemp !== null
                ? tr("聚合全网 CPU/SoC 温度读数，达到 75°C 及以上触发高温提醒（当前峰值：{0}）", stats.hottestName)
                : tr("等待各主机上报 AppleSMC / hwmon 温度传感器读数")
            }
          >
            <span className="inline-flex cursor-help items-baseline gap-2">
              <span
                className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${
                  stats.hottestTemp !== null && stats.hottestTemp >= 75
                    ? "text-[var(--u5-warn)]"
                    : "text-[var(--u5-ink)]"
                }`}
              >
                {stats.hottestTemp !== null ? `${Math.round(stats.hottestTemp)}°C` : "—"}
              </span>
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {stats.hottestTemp !== null && stats.hottestTemp >= 75 ? tr("温度偏高") : tr("散热平稳")}
              </span>
            </span>
          </ModernTooltip>
        </div>
        <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {stats.hottestName ? tr("当前最高：{0}", stats.hottestName) : tr("暂无温度传感读数")}
        </div>
      </div>

      <div className="u5-kpi-cell">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("系统服务健康")}</span>
        <div className="flex items-baseline gap-2">
          <ModernTooltip
            content={
              stats.failedUnits > 0
                ? tr("全网共发现 {0} 个失败的 systemd 守护服务，建议点击标红主机核查日志", stats.failedUnits)
                : tr("所有在线节点的 systemd 与后台守护进程均处于正常状态")
            }
          >
            <span className="inline-flex cursor-help items-baseline gap-2">
              <span
                className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${
                  stats.failedUnits > 0 ? "text-[var(--u5-bad)]" : "text-[var(--u5-ok)]"
                }`}
              >
                {stats.failedUnits > 0 ? stats.failedUnits : 0}
              </span>
              <span
                className={`text-[length:var(--u5-fs-xs)] ${
                  stats.failedUnits > 0 ? "text-[var(--u5-bad)]" : "text-[var(--u5-ok)]"
                }`}
              >
                {stats.failedUnits > 0 ? tr("个异常服务") : tr("无失败单元")}
              </span>
            </span>
          </ModernTooltip>
        </div>
        <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {stats.failedUnits > 0 ? tr("点击标红设备查看详情并交由 AI 处理") : tr("全网守护进程运行正常")}
        </div>
      </div>

      <div className="u5-kpi-cell">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("运维协作模式")}</span>
        <div className="flex items-baseline gap-2">
          <ModernTooltip content={tr("Web 看板专注低噪声态势观测，变更与重启等写操作由 AI 经 CLI 与 MCP 留痕执行")}>
            <span className="cursor-help text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {tr("看板只读观测")}
            </span>
          </ModernTooltip>
        </div>
        <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("操作交由 AI 通过 CLI 与 MCP 统一执行")}
        </div>
      </div>
    </section>
  );
}
