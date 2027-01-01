import { tr } from "../../i18n/index.ts";
import type { FleetNode, NetworkSnapshot, ProxyGroup } from "../../types/network";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";

function fmtMem(used?: number, total?: number): string {
  if (typeof used !== "number" || typeof total !== "number" || total <= 0) return "-";
  return `${used.toFixed(1)}/${total.toFixed(1)}G`;
}

function pctOf(used?: number, total?: number): number {
  if (typeof used !== "number" || typeof total !== "number" || total <= 0) return 0;
  return Math.min(100, Math.max(2, Math.round((used / total) * 100)));
}

function daysUntilRenewal(isoDate?: string): number | null {
  if (!isoDate) return null;
  const ts = Date.parse(isoDate);
  if (!Number.isFinite(ts)) return null;
  return Math.ceil((ts - Date.now()) / 86400000);
}

export function VpsMaintenanceLedger({
  router,
  wanOnline,
  routerNodes,
  vpsNodes,
  activeProxySummary,
  onOpenMachines,
}: {
  router: NetworkSnapshot["router"];
  wanOnline: boolean;
  routerNodes: FleetNode[];
  vpsNodes: FleetNode[];
  activeProxySummary: ProxyGroup[];
  onOpenMachines: () => void;
}) {
  return (
    <section className="u5-precision-card grid grid-cols-1 gap-7 lg:grid-cols-12">
      <div className="flex flex-col gap-3 lg:col-span-4">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("家宽路由与无线基础设施")}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {router.wanIp || "-"}
          </span>
        </div>
        <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
          <div className="flex items-center justify-between gap-3 py-2.5 text-[length:var(--u5-fs-xs)]">
            <div className="min-w-0">
              <div className="truncate font-semibold text-[var(--u5-ink)]">{router.model}</div>
              <div className="truncate u5-mono text-[var(--u5-ink-3)]">
                {router.gatewayIp} · {router.publicState}
              </div>
            </div>
            <ModernTooltip
              content={
                wanOnline
                  ? tr("主路由公网拨号与上联链路正常")
                  : tr("主路由公网链路断开或探活异常，请检查光猫与拨号状态")
              }
            >
              <span
                className={`u5-mono shrink-0 cursor-help whitespace-nowrap font-medium ${
                  wanOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"
                }`}
              >
                {wanOnline ? tr("主路由在线") : tr("异常")}
              </span>
            </ModernTooltip>
          </div>
          {routerNodes.map((n) => (
            <div key={n.id} className="flex items-center justify-between gap-2 py-2.5 text-[length:var(--u5-fs-xs)]">
              <div className="min-w-0">
                <div className="truncate font-medium text-[var(--u5-ink)]">{n.name}</div>
                <div className="truncate u5-mono text-[var(--u5-ink-3)]">{n.role || n.host}</div>
              </div>
              <div className="flex shrink-0 items-center gap-3 u5-mono">
                {typeof n.tempC === "number" && (
                  <ModernTooltip content={tr("当前设备核心温度读数")}>
                    <span className={`cursor-help ${n.tempC >= 70 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-2)]"}`}>
                      {Math.round(n.tempC)}°C
                    </span>
                  </ModernTooltip>
                )}
                <span className={n.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>
                  {n.online ? (typeof n.latencyMs === "number" ? `${n.latencyMs.toFixed(0)}ms` : tr("在线")) : tr("离线")}
                </span>
              </div>
            </div>
          ))}
          {activeProxySummary.length > 0 && (
            <div className="flex flex-wrap gap-1.5 pt-3 text-[length:var(--u5-fs-xs)]">
              {activeProxySummary.map((g) => (
                <ModernTooltip key={g.id} content={tr("策略组 {0} 当前指向出口：{1}", g.name, g.selected)}>
                  <span className="u5-mono u5-badge cursor-help bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                    {g.name}: {g.selected}
                  </span>
                </ModernTooltip>
              ))}
            </div>
          )}
        </div>
      </div>

      <div className="flex flex-col gap-3 lg:col-span-8 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("云端 VPS 运维维护台账")} ({vpsNodes.filter((v) => v.online).length}/{vpsNodes.length})
          </span>
          <button type="button" onClick={onOpenMachines} className="u5-tactile text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline">
            {tr("全部机器详情")}
          </button>
        </div>
        <div className="overflow-x-auto border-t border-[var(--u5-hairline)]">
          <table className="u5-table">
            <thead>
              <tr>
                <th>{tr("节点")}</th>
                <th>{tr("延迟")}</th>
                <th>{tr("负载")}</th>
                <th>{tr("内存")}</th>
                <th>{tr("磁盘")}</th>
                <th>{tr("续费")}</th>
                <th className="text-right">{tr("健康")}</th>
              </tr>
            </thead>
            <tbody>
              {vpsNodes.map((v) => {
                const daysLeft = daysUntilRenewal(v.renewalDate);
                const renewTone =
                  daysLeft !== null && daysLeft <= 7
                    ? "text-[var(--u5-bad)]"
                    : daysLeft !== null && daysLeft <= 30
                      ? "text-[var(--u5-warn)]"
                      : "text-[var(--u5-ink-3)]";
                const diskPct = pctOf(v.diskUsedGb, v.diskTotalGb);
                return (
                  <tr key={v.id} className="border-b border-[var(--u5-hairline)] hover:bg-[var(--u5-hover)]">
                    <td className="px-2.5 py-2.5">
                      <div className="whitespace-nowrap text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">{v.name}</div>
                      <div className="max-w-[240px] truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {[v.provider, v.role || v.host].filter(Boolean).join(" · ")}
                      </div>
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {v.online && typeof v.latencyMs === "number" ? `${Math.round(v.latencyMs)}ms` : "-"}
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {typeof v.load1 === "number" ? v.load1.toFixed(2) : "-"}
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {fmtMem(v.memUsedGb, v.memTotalGb)}
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                      {diskPct > 0 ? (
                        <ModernTooltip
                          content={tr(
                            "系统盘已用 {0} / {1} GB（{2}%）",
                            v.diskUsedGb?.toFixed(1) ?? "0",
                            v.diskTotalGb?.toFixed(1) ?? "0",
                            diskPct,
                          )}
                        >
                          <div className="flex w-[64px] cursor-help flex-col gap-1">
                            <span>{diskPct}%</span>
                            <div className="u5-meter-track">
                              <div
                                className={`u5-meter-fill ${diskPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]"}`}
                                style={{ transform: `scaleX(${diskPct / 100})` }}
                              />
                            </div>
                          </div>
                        </ModernTooltip>
                      ) : (
                        "-"
                      )}
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-[length:var(--u5-fs-xs)]">
                      {v.renewalDate ? (
                        <ModernTooltip
                          content={tr(
                            "到期日期：{0}{1}",
                            v.renewalDate,
                            v.billingCycle ? ` (${v.billingCycle})` : "",
                          )}
                        >
                          <div className="flex cursor-help flex-col">
                            <span className={renewTone}>
                              {daysLeft !== null && daysLeft <= 0
                                ? tr("已到期")
                                : daysLeft !== null && daysLeft <= 30
                                  ? tr("剩 {0} 天", daysLeft)
                                  : v.renewalDate}
                            </span>
                            {v.billingCycle && <span className="text-[var(--u5-ink-3)]">{v.billingCycle}</span>}
                          </div>
                        </ModernTooltip>
                      ) : (
                        <span className="text-[var(--u5-ink-3)]">-</span>
                      )}
                    </td>
                    <td className="u5-mono whitespace-nowrap px-2.5 py-2.5 text-right text-[length:var(--u5-fs-xs)]">
                      {!v.online ? (
                        <ModernTooltip content={tr("VPS 探活无响应，代理出口或节点可能已停机")}>
                          <span className="u5-badge cursor-help bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">{tr("离线")}</span>
                        </ModernTooltip>
                      ) : (v.failedUnits ?? 0) > 0 ? (
                        <ModernTooltip content={tr("检测到 {0} 个 systemd 异常服务单元，建议点击机器详情排查", v.failedUnits!)}>
                          <span className="u5-badge cursor-help bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
                            {tr("异常单元 {0}", v.failedUnits!)}
                          </span>
                        </ModernTooltip>
                      ) : (
                        <ModernTooltip content={tr("在线探活与系统核心服务均运行正常")}>
                          <span className="u5-badge cursor-help bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">{tr("正常")}</span>
                        </ModernTooltip>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
    </section>
  );
}
