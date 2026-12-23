import { tr } from "../../i18n/index.ts";
import { CloseButton } from "../ui/Primitives";
import { useMemo } from "react";
import type { LiveTrafficAnalyticsResponse } from "../../engine/liveAdapter";
import { fmtBpsRate, fmtBytes, fmtCount, trafficByRegion, type RegionTrafficRow } from "../../engine/regionTraffic";

/**
 * On-demand inline drill-down for a selected region from TrafficRegions.
 * Renders null when no region is selected, eliminating duplicate card grids below the map.
 */
export function RegionDetailsGrid({
  data,
  selectedCode,
  onSelectCode,
  onInspectDomain,
}: {
  data: LiveTrafficAnalyticsResponse;
  selectedCode: string;
  onSelectCode: (code: string) => void;
  onInspectDomain?: (domain: string) => void;
}) {
  const { rows } = useMemo(() => trafficByRegion(data), [data]);

  const selectedRow: RegionTrafficRow | null = useMemo(
    () => rows.find((r) => r.code === selectedCode) ?? null,
    [rows, selectedCode],
  );

  const regionDomains = useMemo(() => {
    if (!selectedRow) return [];
    return (data.topDomains ?? []).filter((d) => (d.country || "").toUpperCase() === selectedRow.code);
  }, [data.topDomains, selectedRow]);

  if (!selectedRow) return null;

  const selectedUpRate = fmtBpsRate(selectedRow.liveUpBps);
  const selectedDownRate = fmtBpsRate(selectedRow.liveDownBps);

  return (
    <section className="u5-tile-soft flex flex-col gap-3 p-4" aria-label={tr("选中区域详情")}>
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span aria-hidden="true" className="text-[length:var(--u5-fs-lg)] leading-none">
            {selectedRow.flag}
          </span>
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{selectedRow.label}</span>
          <span className="u5-badge u5-mono bg-[var(--u5-surface)] text-[var(--u5-ink-3)]">
            {selectedRow.code} / {data.window.toUpperCase()}
          </span>
        </div>
        <CloseButton label={tr("关闭区域详情")} onClick={() => onSelectCode("")} className="!bg-transparent" />
      </div>

      <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-surface)] px-3 py-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("累计流量")}</div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {fmtBytes(selectedRow.total)} ({selectedRow.sharePct.toFixed(1)}%)
          </div>
        </div>
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-surface)] px-3 py-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("代理 / 直连")}</div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-base)] font-medium">
            <span className="text-[var(--u5-blue)]">{fmtBytes(selectedRow.proxy)}</span>
            <span className="mx-1 text-[var(--u5-ink-3)]">/</span>
            <span className="text-[var(--u5-ok)]">{fmtBytes(selectedRow.direct)}</span>
          </div>
        </div>
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-surface)] px-3 py-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("上传 / 下载")}</div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-base)] font-medium">
            {selectedRow.hasDirSplit ? (
              <>
                <span className="text-[var(--rate-up)]">↑ {fmtBytes(selectedRow.up)}</span>
                <span className="mx-1 text-[var(--u5-ink-3)]">/</span>
                <span className="text-[var(--rate-down)]">↓ {fmtBytes(selectedRow.down)}</span>
              </>
            ) : (
              <span className="text-[var(--u5-ink-3)]">{tr("待新采样累计")}</span>
            )}
          </div>
        </div>
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-surface)] px-3 py-2">
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("实时速率 / 活跃")}</div>
          <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">
            {selectedUpRate || selectedDownRate ? (
              <span className="inline-flex items-center gap-1.5">
                <span className="text-[var(--rate-up)]">↑{selectedUpRate || "0"}</span>
                <span className="text-[var(--rate-down)]">↓{selectedDownRate || "0"}</span>
              </span>
            ) : selectedRow.activeConns > 0 ? (
              tr("{0} 条活跃连接", selectedRow.activeConns)
            ) : (
              tr("空闲")
            )}
          </div>
        </div>
      </div>

      {regionDomains.length > 0 ? (
        <div className="overflow-x-auto rounded-[var(--u5-r-sm)] bg-[var(--u5-surface)] px-3 py-1">
          <table className="u5-table w-full text-[length:var(--u5-fs-sm)]">
            <thead>
              <tr>
                <th>{tr("该区域热门域名")}</th>
                <th>{tr("命中规则")}</th>
                <th>{tr("出口")}</th>
                <th className="text-right">{tr("上传 / 下载")}</th>
                <th className="text-right">{tr("连接")}</th>
              </tr>
            </thead>
            <tbody>
              {regionDomains.slice(0, 12).map((d) => (
                <tr
                  key={d.key}
                  onClick={() => onInspectDomain?.(d.label || d.key)}
                  className={onInspectDomain ? "cursor-pointer" : undefined}
                >
                  <td className="u5-mono max-w-[220px] truncate font-medium text-[var(--u5-ink)]" title={d.label || d.key}>
                    {d.label || d.key}
                  </td>
                  <td className="u5-mono max-w-[140px] truncate text-[var(--u5-ink-2)]">{d.rule || "-"}</td>
                  <td>
                    <span
                      className={`u5-badge ${
                        d.isProxy
                          ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                          : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                      }`}
                    >
                      {d.egress || (d.isProxy ? tr("代理") : tr("直连"))}
                    </span>
                  </td>
                  <td className="u5-mono whitespace-nowrap text-right">
                    <span className="text-[var(--rate-up)]">↑{fmtBytes(d.up)}</span>{" "}
                    <span className="text-[var(--rate-down)]">↓{fmtBytes(d.down)}</span>
                  </td>
                  <td className="u5-mono whitespace-nowrap text-right text-[var(--u5-ink-2)]">
                    {fmtCount(d.conns)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {tr("该区域暂无进入 Top 50 的域名记录。")}
        </div>
      )}
    </section>
  );
}
