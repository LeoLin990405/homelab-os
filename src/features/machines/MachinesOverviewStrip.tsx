import { useMemo } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeThermalHost } from "../../types/network";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import { KpiMetricTile } from "../../components/v5/UniFiPrimitives";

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
    <section className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
      <KpiMetricTile
        label={tr("全网设备在线")}
        value={`${stats.online}/${nodes.length}`}
        unit={stats.offlineAlert > 0 ? tr("{0} 异常", stats.offlineAlert) : tr("常驻在线")}
        tone={stats.offlineAlert > 0 ? "bad" : "ok"}
        detail={
          <ModernTooltip
            content={
              stats.offlineAlert > 0
                ? tr("有 {0} 台常驻设备未响应探活；按需休眠节点不计入异常离线", stats.offlineAlert)
                : tr("全部常驻节点在线；{0} 台按需设备处于休眠节能态", stats.standby)
            }
          >
            <span className="cursor-help">
              {stats.standby > 0 ? tr("另有 {0} 台按需休眠节能", stats.standby) : tr("全部设备均在运行中")}
            </span>
          </ModernTooltip>
        }
      />

      <KpiMetricTile
        label={tr("全网温控峰值")}
        value={stats.hottestTemp !== null ? Math.round(stats.hottestTemp) : "—"}
        unit={stats.hottestTemp !== null ? "°C" : undefined}
        tone={stats.hottestTemp !== null && stats.hottestTemp >= 75 ? "warn" : "default"}
        detail={
          <ModernTooltip
            content={
              stats.hottestTemp !== null
                ? tr("聚合全网 CPU/SoC 温度读数，达到 75°C 及以上触发高温提醒（当前峰值：{0}）", stats.hottestName)
                : tr("等待各主机上报 AppleSMC / hwmon 温度传感器读数")
            }
          >
            <span className="cursor-help">
              {stats.hottestName
                ? `${stats.hottestTemp !== null && stats.hottestTemp >= 75 ? tr("温度偏高") : tr("散热平稳")} · ${stats.hottestName}`
                : tr("暂无温度传感读数")}
            </span>
          </ModernTooltip>
        }
      />

      <KpiMetricTile
        label={tr("系统服务健康")}
        value={stats.failedUnits}
        unit={stats.failedUnits > 0 ? tr("个异常服务") : tr("无失败单元")}
        tone={stats.failedUnits > 0 ? "bad" : "ok"}
        detail={
          <ModernTooltip
            content={
              stats.failedUnits > 0
                ? tr("全网共发现 {0} 个失败的 systemd 守护服务，建议点击标红主机核查日志", stats.failedUnits)
                : tr("所有在线节点的 systemd 与后台守护进程均处于正常状态")
            }
          >
            <span className="cursor-help">
              {stats.failedUnits > 0 ? tr("点击标红设备查看详情并交由 AI 处理") : tr("全网守护进程运行正常")}
            </span>
          </ModernTooltip>
        }
      />

      <KpiMetricTile
        label={tr("运维协作模式")}
        value={tr("只读观测")}
        tone="blue"
        detail={
          <ModernTooltip content={tr("Web 看板专注低噪声态势观测，变更与重启等写操作由 AI 经 CLI 与 MCP 留痕执行")}>
            <span className="cursor-help">{tr("操作交由 AI 通过 CLI 与 MCP 统一执行")}</span>
          </ModernTooltip>
        }
      />
    </section>
  );
}
