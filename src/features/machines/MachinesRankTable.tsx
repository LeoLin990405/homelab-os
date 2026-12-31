import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeHostDetail, SpokeNASSnapshot, SpokeThermalHost } from "../../types/network";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import { ActionEmptyState, InstrumentPanel } from "../../components/v5/UniFiPrimitives";

export type MachineSortKey = "load" | "mem" | "disk" | "temp" | "latency" | "services";

function formatDiskCompact(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(1)}T` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)}G`;
}

export function MachinesRankTable({
  nodes,
  sortBy,
  onChangeSort,
  hostDetailById,
  thermalByHost,
  nasById,
  onSelectMachine,
}: {
  nodes: FleetNode[];
  sortBy: MachineSortKey;
  onChangeSort: (k: MachineSortKey) => void;
  hostDetailById: Map<string, SpokeHostDetail>;
  thermalByHost: Map<string, SpokeThermalHost>;
  nasById: Map<string, SpokeNASSnapshot>;
  onSelectMachine: (id: string) => void;
}) {
  const rows = nodes.map((node) => {
    const lowId = node.id.toLowerCase();
    const hd = hostDetailById.get(lowId);
    const th = thermalByHost.get(lowId);
    const nas = nasById.get(lowId);
    const load = node.load1 ?? hd?.load1 ?? -1;
    const memUsed = node.memUsedGb ?? hd?.memUsedGb;
    const memTotal = node.memTotalGb ?? hd?.memTotalGb;
    const memPct = memUsed != null && memTotal != null && memTotal > 0 ? Math.min(100, Math.round((memUsed / memTotal) * 100)) : -1;
    const topVol = (node.volumes ?? [])[0];
    const diskUsed = topVol?.usedGb ?? node.diskUsedGb ?? hd?.diskUsedGb;
    const diskTotal = topVol?.totalGb ?? node.diskTotalGb ?? hd?.diskTotalGb;
    const diskPct =
      topVol?.usedPct != null
        ? Math.round(topVol.usedPct)
        : hd?.diskPct != null
          ? Math.round(hd.diskPct)
          : diskUsed != null && diskTotal != null && diskTotal > 0
            ? Math.min(100, Math.round((diskUsed / diskTotal) * 100))
            : -1;
    const isMac = lowId === "m5" || lowId === "m4a";
    const temp = isMac
      ? (th?.cpuAvgC ?? node.tempC ?? th?.cpuMaxC ?? -1)
      : (node.tempC ?? node.maxTempC ?? th?.cpuMaxC ?? -1);
    const latency = node.online && typeof node.latencyMs === "number" ? node.latencyMs : -1;
    const svcCount = Math.max(
      hd?.services?.length ?? 0,
      (node.services?.length ?? 0) + (nas?.services?.length ?? 0) + (nas?.containers?.length ?? 0),
    );
    return { node, load, memPct, memUsed, memTotal, diskPct, diskUsed, diskTotal, temp, latency, svcCount };
  });

  rows.sort((a, b) => {
    if (a.node.online !== b.node.online) return a.node.online ? -1 : 1;
    switch (sortBy) {
      case "load":
        return b.load - a.load;
      case "mem":
        return b.memPct - a.memPct;
      case "disk":
        return b.diskPct - a.diskPct;
      case "temp":
        return b.temp - a.temp;
      case "latency":
        return b.latency - a.latency;
      case "services":
        return b.svcCount - a.svcCount;
    }
  });

  const sortOptions: Array<{ id: MachineSortKey; label: string }> = [
    { id: "load", label: tr("按负载") },
    { id: "mem", label: tr("按内存") },
    { id: "disk", label: tr("按磁盘") },
    { id: "temp", label: tr("按温度") },
    { id: "latency", label: tr("按延迟") },
    { id: "services", label: tr("按服务数") },
  ];

  return (
    <InstrumentPanel
      title={tr("全网节点实时排行")}
      subtitle={tr("点击任意行进入该机专属状态页")}
      badge={tr("{0} 台", rows.length)}
      actions={
        <div className="flex flex-wrap items-center gap-1 text-[length:var(--u5-fs-xs)]">
          {sortOptions.map((opt) => (
            <button
              key={opt.id}
              type="button"
              onClick={() => onChangeSort(opt.id)}
              className={`u5-tactile rounded-[var(--u5-r-xs)] px-2 py-1 font-medium transition-colors ${
                sortBy === opt.id
                  ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                  : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
              }`}
            >
              {opt.label}
            </button>
          ))}
        </div>
      }
    >
      {rows.length === 0 ? (
        <ActionEmptyState
          title={tr("当前筛选条件下暂无节点")}
          detail={tr("请清空搜索关键词或切换全部分组以查看全部设备。")}
        />
      ) : (
        <div className="overflow-x-auto border-t border-[var(--u5-hairline)]">
          <table className="u5-table">
            <thead>
              <tr>
                <th>{tr("节点")}</th>
                <th>{tr("分组")}</th>
                <th>{tr("延迟")}</th>
                <th>{tr("负载")}</th>
                <th>{tr("内存")}</th>
                <th>{tr("磁盘")}</th>
                <th>{tr("温度")}</th>
                <th className="text-right">{tr("服务")}</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(({ node, load, memPct, memUsed, memTotal, diskPct, diskUsed, diskTotal, temp, latency, svcCount }) => {
                const isStandby = !node.online && node.powerMode === "on-demand";
                const lowId = node.id.toLowerCase();
                const isMac = lowId === "m5" || lowId === "m4a";
                const tempWarn = isMac ? temp >= 82 : temp >= 72;
                return (
                  <tr
                    key={node.id}
                    onClick={() => onSelectMachine(node.id)}
                    className="cursor-pointer border-b border-[var(--u5-hairline)] hover:bg-[var(--u5-hover)]"
                  >
                    <td className="px-2.5 py-2.5">
                      <div className="flex items-center gap-2">
                        <span
                          className={`h-2 w-2 shrink-0 rounded-full ${
                            node.online ? (tempWarn ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]") : isStandby ? "bg-[var(--u5-offline)]" : "bg-[var(--u5-bad)]"
                          }`}
                        />
                        <div className="min-w-0">
                          <div className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">{node.name}</div>
                          <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{node.host}</div>
                        </div>
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {node.group || "-"}
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)]">
                      <ModernTooltip
                        content={
                          node.online
                            ? tr("探活往返延迟；供电策略：{0}", node.powerMode === "on-demand" ? tr("按需唤醒") : tr("常驻在线"))
                            : isStandby
                              ? tr("按需休眠节点：当前低功耗待机，可由 AI 随时唤醒")
                              : tr("常驻节点离线：探活未响应")
                        }
                      >
                        <span className={`cursor-help ${node.online ? "text-[var(--u5-ok)]" : isStandby ? "text-[var(--u5-ink-3)]" : "text-[var(--u5-bad)]"}`}>
                          {node.online ? (latency >= 0 ? `${Math.round(latency)}ms` : tr("在线")) : isStandby ? tr("按需休眠") : tr("离线")}
                        </span>
                      </ModernTooltip>
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
                      {load >= 0 ? load.toFixed(2) : "-"}
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {memPct >= 0 ? (
                        <ModernTooltip
                          content={
                            memPct >= 85
                              ? tr("内存占用已达 {0}%，接近高水位，重型任务会自动避让该节点", memPct)
                              : tr("内存占用率 {0}%，余量充足", memPct)
                          }
                        >
                          <div className="flex min-w-[104px] cursor-help flex-col gap-1">
                            <span className={memPct >= 85 ? "text-[var(--u5-warn)]" : ""}>
                              {memPct}%{memUsed != null && memTotal != null ? ` (${memUsed.toFixed(1)}/${memTotal.toFixed(0)}G)` : ""}
                            </span>
                            <div className="u5-meter-track">
                              <div
                                className={`u5-meter-fill ${memPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]"}`}
                                style={{ transform: `scaleX(${Math.max(0.03, memPct / 100)})` }}
                              />
                            </div>
                          </div>
                        </ModernTooltip>
                      ) : (
                        "-"
                      )}
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {diskPct >= 0 ? (
                        <ModernTooltip
                          content={
                            diskPct >= 85
                              ? tr("主磁盘已用 {0}%，建议及时清理日志或迁移冷数据至归档层", diskPct)
                              : tr("主磁盘已用 {0}%，空间处于安全区间", diskPct)
                          }
                        >
                          <div className="flex min-w-[104px] cursor-help flex-col gap-1">
                            <span className={diskPct >= 85 ? "text-[var(--u5-warn)]" : ""}>
                              {diskPct}%{diskUsed != null && diskTotal != null ? ` (${formatDiskCompact(diskUsed)}/${formatDiskCompact(diskTotal)})` : ""}
                            </span>
                            <div className="u5-meter-track">
                              <div
                                className={`u5-meter-fill ${diskPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]"}`}
                                style={{ transform: `scaleX(${Math.max(0.03, diskPct / 100)})` }}
                              />
                            </div>
                          </div>
                        </ModernTooltip>
                      ) : (
                        "-"
                      )}
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)]">
                      {temp >= 0 ? (
                        <ModernTooltip
                          content={
                            isMac
                              ? tr("Apple Silicon 处理器平均温度（82°C 及以上触发温控预警）")
                              : tr("设备核心传感器温度（72°C 及以上触发温控预警）")
                          }
                        >
                          <span className={`cursor-help ${tempWarn ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}`}>
                            {Math.round(temp)}°C
                          </span>
                        </ModernTooltip>
                      ) : (
                        <span className="text-[var(--u5-ink-3)]">-</span>
                      )}
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-right text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {svcCount > 0 ? svcCount : "-"}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </InstrumentPanel>
  );
}
