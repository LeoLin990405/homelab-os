import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeSnapshot } from "../../types/network";
import {
  ActionEmptyState,
  CapsuleSeg,
  InstrumentPanel,
  KpiMetricTile,
  OutlineSeg,
  SegmentedCapacityBar,
  fmtUptimeZh,
  type CapacitySegment,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";
import { SpokeHealthStrip } from "./SpokeHealthStrip";

interface NodeAlert {
  nodeId: string;
  nodeName: string;
  severity: "critical" | "warn";
  text: string;
}

function safeWebUrl(raw?: string): string | undefined {
  if (!raw) return undefined;
  return /^https?:\/\//i.test(raw) ? raw : undefined;
}

function collectNodeAlerts(node: FleetNode): NodeAlert[] {
  const alerts: NodeAlert[] = [];
  if (!node.online) {
    if (node.powerMode === "on-demand") return alerts;
    alerts.push({ nodeId: node.id, nodeName: node.name, severity: "critical", text: tr("离线节点") });
    return alerts;
  }
  for (const v of node.volumes ?? []) {
    if (v.usedPct >= 85) {
      alerts.push({
        nodeId: node.id,
        nodeName: node.name,
        severity: v.usedPct >= 92 ? "critical" : "warn",
        text: `${tr("磁盘高占用")} ${v.mount} ${v.usedPct.toFixed(0)}%`,
      });
    }
  }
  const hot = node.maxTempC ?? node.tempC;
  if (typeof hot === "number" && hot >= 70) {
    alerts.push({
      nodeId: node.id,
      nodeName: node.name,
      severity: hot >= 80 ? "critical" : "warn",
      text: `${tr("温度偏高")} ${Math.round(hot)}°C`,
    });
  }
  if ((node.failedUnits ?? 0) > 0) {
    alerts.push({
      nodeId: node.id,
      nodeName: node.name,
      severity: "warn",
      text: tr("异常单元 {0}", node.failedUnits!),
    });
  }
  return alerts;
}

function formatNodeMetrics(node: FleetNode): string {
  const parts: string[] = [];
  if (typeof node.load1 === "number") parts.push(`${tr("负载")} ${node.load1.toFixed(2)}`);
  if (typeof node.memUsedGb === "number" && typeof node.memTotalGb === "number" && node.memTotalGb > 0) {
    parts.push(`${tr("内存")} ${node.memUsedGb.toFixed(1)}/${node.memTotalGb.toFixed(1)}G`);
  }
  if (typeof node.tempC === "number" && node.tempC > 0) parts.push(`${Math.round(node.tempC)}°C`);
  if (typeof node.maxTempC === "number" && node.maxTempC >= 70 && (!node.tempC || node.maxTempC - node.tempC >= 8)) {
    parts.push(`${tr("热点")} ${Math.round(node.maxTempC)}°C`);
  }
  const topVol = (node.volumes ?? []).reduce<{ mount: string; usedPct: number } | undefined>(
    (best, cur) => (!best || cur.usedPct > best.usedPct ? cur : best),
    undefined,
  );
  if (topVol && topVol.usedPct >= 75) {
    parts.push(`${topVol.mount} ${Math.round(topVol.usedPct)}%`);
  } else if (typeof node.diskUsedGb === "number" && typeof node.diskTotalGb === "number" && node.diskTotalGb > 0) {
    parts.push(`${tr("存储")} ${Math.round(node.diskUsedGb)}/${Math.round(node.diskTotalGb)}G`);
  }
  return parts.join(" / ");
}

function groupNodes(nodes: FleetNode[]): Array<{ label: string; items: FleetNode[] }> {
  const groups: Array<{ label: string; items: FleetNode[] }> = [];
  const byGroup = new Map<string, FleetNode[]>();
  for (const node of nodes) {
    const g = node.group || tr("其他节点");
    let bucket = byGroup.get(g);
    if (!bucket) {
      bucket = [];
      byGroup.set(g, bucket);
      groups.push({ label: g, items: bucket });
    }
    bucket.push(node);
  }
  return groups;
}

function formatGbSize(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(1)}T` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)}G`;
}

export function FleetNodesCard({
  nodes,
  compact = false,
}: {
  nodes?: FleetNode[];
  compact?: boolean;
}) {
  if (!nodes || nodes.length === 0) return null;
  const onlineCount = nodes.filter((n) => n.online).length;
  const standbyCount = nodes.filter((n) => !n.online && n.powerMode === "on-demand").length;
  const offlineCount = Math.max(0, nodes.length - onlineCount - standbyCount);
  const warnCount = nodes.filter((n) => n.online && collectNodeAlerts(n).length > 0).length;
  const healthyCount = Math.max(0, onlineCount - warnCount);
  const groups = groupNodes(nodes);
  const showGroupHeadings = groups.length > 1;
  const panelTone: TelemetryTone = offlineCount > 0 ? "bad" : warnCount > 0 ? "warn" : "ok";

  const segments: CapacitySegment[] = [
    ...(healthyCount > 0 ? [{ id: "ok", label: tr("在线"), value: healthyCount, tone: "ok" as TelemetryTone, displayValue: String(healthyCount) }] : []),
    ...(warnCount > 0 ? [{ id: "warn", label: tr("告警"), value: warnCount, tone: "warn" as TelemetryTone, displayValue: String(warnCount) }] : []),
    ...(standbyCount > 0 ? [{ id: "standby", label: tr("按需休眠"), value: standbyCount, tone: "offline" as TelemetryTone, displayValue: String(standbyCount) }] : []),
    ...(offlineCount > 0 ? [{ id: "offline", label: tr("离线"), value: offlineCount, tone: "bad" as TelemetryTone, displayValue: String(offlineCount) }] : []),
  ];

  return (
    <InstrumentPanel
      title={tr("全网 Homelab 节点")}
      tone={panelTone}
      badge={tr("{0}/{1} 在线", onlineCount, nodes.length)}
      badgeTone={panelTone}
    >
      {segments.length > 0 && (
        <SegmentedCapacityBar total={nodes.length} segments={segments} unit="" heightClass="h-2" />
      )}

      <div className="flex flex-col gap-3.5">
        {groups.map((grp) => (
          <div key={grp.label} className="flex flex-col gap-2">
            {showGroupHeadings && (
              <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                <span className="font-medium">{grp.label}</span>
                <span className="u5-mono">
                  {grp.items.filter((i) => i.online).length}/{grp.items.length}
                </span>
              </div>
            )}
            <div className={compact ? "grid grid-cols-1 gap-2" : "grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-3"}>
              {grp.items.map((node) => {
                const href = safeWebUrl(node.webUrl);
                const isStandby = !node.online && node.powerMode === "on-demand";
                const metricsLine = node.online ? formatNodeMetrics(node) : "";
                const nodeAlerts = collectNodeAlerts(node);
                const hasWarn = nodeAlerts.length > 0 && node.online;
                const latencyText = node.online
                  ? typeof node.latencyMs === "number"
                    ? `${node.latencyMs.toFixed(node.latencyMs < 10 ? 1 : 0)} ms`
                    : tr("在线")
                  : isStandby
                    ? tr("按需休眠")
                    : tr("离线");
                const body = (
                  <div className="flex flex-col gap-1 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 px-3 py-2 transition-colors hover:bg-[var(--u5-hover)]">
                    <div className="flex items-center justify-between gap-2.5">
                      <div className="flex min-w-0 items-center gap-2.5">
                        <span
                          className={`h-2 w-2 shrink-0 rounded-full ${
                            !node.online
                              ? isStandby
                                ? "bg-[var(--u5-offline)]"
                                : "bg-[var(--u5-bad)]"
                              : hasWarn
                                ? "bg-[var(--u5-warn)]"
                                : "bg-[var(--u5-ok)]"
                          }`}
                        />
                        <div className="min-w-0">
                          <div className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                            {node.name}
                          </div>
                          <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                            {[node.role, node.host].filter(Boolean).join(" / ")}
                          </div>
                        </div>
                      </div>
                      <span
                        className={`u5-mono shrink-0 text-[length:var(--u5-fs-xs)] font-medium ${
                          node.online ? "text-[var(--u5-ok)]" : isStandby ? "text-[var(--u5-ink-3)]" : "text-[var(--u5-bad)]"
                        }`}
                      >
                        {latencyText}
                      </span>
                    </div>
                    {metricsLine && (
                      <div className="u5-mono truncate pl-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                        {metricsLine}
                      </div>
                    )}
                  </div>
                );

                return href ? (
                  <a key={node.id} href={href} target="_blank" rel="noopener noreferrer" className="block no-underline">
                    {body}
                  </a>
                ) : (
                  <div key={node.id}>{body}</div>
                );
              })}
            </div>
          </div>
        ))}
      </div>
    </InstrumentPanel>
  );
}

function FleetNodeDetailCard({ node }: { node: FleetNode }) {
  const href = safeWebUrl(node.webUrl);
  const isStandby = !node.online && node.powerMode === "on-demand";
  const nodeAlerts = collectNodeAlerts(node);
  const hasMem =
    typeof node.memUsedGb === "number" && typeof node.memTotalGb === "number" && node.memTotalGb > 0;
  const memPct = hasMem ? Math.min(100, (node.memUsedGb! / node.memTotalGb!) * 100) : undefined;
  const hotTemp = node.maxTempC ?? node.tempC;

  const card = (
    <div className="flex h-full flex-col gap-2.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5 shadow-[var(--u5-shadow-card)] transition-colors hover:bg-[var(--u5-hover)]">
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <span
            className={`mt-0.5 h-2.5 w-2.5 shrink-0 rounded-full ${
              !node.online
                ? isStandby
                  ? "bg-[var(--u5-offline)]"
                  : "bg-[var(--u5-bad)]"
                : nodeAlerts.length > 0
                  ? "bg-[var(--u5-warn)]"
                  : "bg-[var(--u5-ok)]"
            }`}
          />
          <div className="min-w-0">
            <div className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {node.name}
            </div>
            <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {[node.role, node.host].filter(Boolean).join(" / ")}
            </div>
          </div>
        </div>
        <span
          className={`u5-mono shrink-0 text-[length:var(--u5-fs-xs)] font-medium ${
            node.online ? "text-[var(--u5-ok)]" : isStandby ? "text-[var(--u5-ink-3)]" : "text-[var(--u5-bad)]"
          }`}
        >
          {node.online
            ? typeof node.latencyMs === "number"
              ? `${node.latencyMs.toFixed(node.latencyMs < 10 ? 1 : 0)} ms`
              : tr("在线")
            : isStandby
              ? tr("按需休眠")
              : tr("离线")}
        </span>
      </div>

      {node.online && (
        <>
          {(typeof node.load1 === "number" || typeof hotTemp === "number" || (node.uptimeSec ?? 0) > 0) && (
            <div className="u5-mono flex flex-wrap items-center gap-x-3 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              {typeof node.load1 === "number" && (
                <span>
                  {tr("负载")} <strong className="text-[var(--u5-ink)]">{node.load1.toFixed(2)}</strong>
                </span>
              )}
              {typeof node.tempC === "number" && node.tempC > 0 && (
                <span className={node.tempC >= 70 ? "text-[var(--u5-warn)]" : undefined}>
                  {Math.round(node.tempC)}°C
                </span>
              )}
              {typeof node.maxTempC === "number" &&
                node.maxTempC >= 70 &&
                (!node.tempC || node.maxTempC - node.tempC >= 8) && (
                  <span className="font-medium text-[var(--u5-warn)]">
                    {tr("热点")} {Math.round(node.maxTempC)}°C
                  </span>
                )}
              {(node.uptimeSec ?? 0) > 0 && (
                <span className="text-[var(--u5-ink-3)]">{fmtUptimeZh(node.uptimeSec)}</span>
              )}
              {(node.failedUnits ?? 0) > 0 && (
                <span className="font-medium text-[var(--u5-bad)]">
                  {tr("异常单元 {0}", node.failedUnits!)}
                </span>
              )}
            </div>
          )}

          {hasMem && memPct !== undefined && (
            <SegmentedCapacityBar
              total={node.memTotalGb!}
              heightClass="h-1.5"
              segments={[
                {
                  id: "used",
                  label: tr("内存"),
                  value: node.memUsedGb!,
                  tone: memPct >= 85 ? "warn" : "blue",
                  displayValue: `${node.memUsedGb!.toFixed(1)}/${node.memTotalGb!.toFixed(1)}G (${Math.round(memPct)}%)`,
                },
              ]}
            />
          )}

          {(node.volumes ?? []).length > 0 && (
            <div className="flex flex-col gap-1.5">
              {node.volumes!.map((vol) => (
                <div key={vol.mount} className="flex flex-col gap-0.5">
                  <div className="u5-mono flex items-center justify-between text-[length:var(--u5-fs-xs)]">
                    <span className="truncate text-[var(--u5-ink-3)]">{vol.mount}</span>
                    <span
                      className={`font-medium ${
                        vol.usedPct >= 92
                          ? "text-[var(--u5-bad)]"
                          : vol.usedPct >= 85
                            ? "text-[var(--u5-warn)]"
                            : "text-[var(--u5-ink-2)]"
                      }`}
                    >
                      {formatGbSize(vol.usedGb)} / {formatGbSize(vol.totalGb)} ({Math.round(vol.usedPct)}%)
                    </span>
                  </div>
                  <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-pill-track)]">
                    <div
                      className={`h-full rounded-full ${
                        vol.usedPct >= 92
                          ? "bg-[var(--u5-bad)]"
                          : vol.usedPct >= 85
                            ? "bg-[var(--u5-warn)]"
                            : "bg-[var(--u5-ok)]"
                      }`}
                      style={{ width: `${Math.max(2, Math.min(100, vol.usedPct))}%` }}
                    />
                  </div>
                </div>
              ))}
            </div>
          )}
        </>
      )}
    </div>
  );

  return href ? (
    <a href={href} target="_blank" rel="noopener noreferrer" className="block no-underline">
      {card}
    </a>
  ) : (
    <div>{card}</div>
  );
}

export function FleetDashboardView({
  nodes,
  spoke,
  compact,
}: {
  nodes?: FleetNode[];
  spoke?: SpokeSnapshot;
  compact: boolean;
}) {
  const [filter, setFilter] = useState<string>("all");
  const list = useMemo(() => nodes ?? [], [nodes]);
  const allGroups = useMemo(() => groupNodes(list), [list]);
  const allAlerts = useMemo(() => list.flatMap((n) => collectNodeAlerts(n)), [list]);
  const onlineCount = useMemo(() => list.filter((n) => n.online).length, [list]);
  const peakTemp = useMemo(() => {
    let max = 0;
    for (const n of list) {
      const t = n.maxTempC ?? n.tempC ?? 0;
      if (t > max) max = t;
    }
    return max;
  }, [list]);
  const aggMem = useMemo(() => {
    let used = 0;
    let total = 0;
    for (const n of list) {
      if (n.online && typeof n.memUsedGb === "number" && typeof n.memTotalGb === "number") {
        used += n.memUsedGb;
        total += n.memTotalGb;
      }
    }
    return { used, total };
  }, [list]);

  const filterOptions = useMemo(() => {
    const opts = [{ id: "all", label: tr("全部") }];
    if (allAlerts.length > 0) opts.push({ id: "alerts", label: tr("仅看异常") });
    for (const g of allGroups) opts.push({ id: g.label, label: g.label });
    return opts;
  }, [allAlerts.length, allGroups]);

  const visibleGroups = useMemo(() => {
    if (filter === "all") return allGroups;
    if (filter === "alerts") {
      return groupNodes(list.filter((n) => collectNodeAlerts(n).length > 0));
    }
    return allGroups.filter((g) => g.label === filter);
  }, [allGroups, filter, list]);

  if (list.length === 0) {
    return (
      <div className="p-6">
        <ActionEmptyState title={tr("暂无已配置的集群节点")} detail={tr("等待全网节点遥测上报")} />
      </div>
    );
  }

  return (
    <div className="u5-pane-scroll flex min-h-0 flex-1 flex-col gap-5 bg-[var(--u5-canvas)] px-4 py-4 md:px-7 md:py-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <h2 className="u5-sec-title">{tr("全网 Homelab 节点")}</h2>
          <span className="u5-mono u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
            {tr("{0}/{1} 在线", onlineCount, list.length)}
          </span>
        </div>
        <div className="max-w-full overflow-x-auto">
          {compact ? (
            <OutlineSeg ariaLabel={tr("全网集群")} value={filter} onChange={setFilter} options={filterOptions} />
          ) : (
            <CapsuleSeg value={filter} onChange={setFilter} options={filterOptions} />
          )}
        </div>
      </div>

      <section className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <KpiMetricTile
          className="bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)]"
          label={tr("在线节点")}
          value={`${onlineCount}/${list.length}`}
          tone={onlineCount === list.length ? "ok" : "blue"}
          detail={tr("共 {0} 个分组", allGroups.length)}
        />
        <KpiMetricTile
          className="bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)]"
          label={tr("最高温度")}
          value={peakTemp > 0 ? Math.round(peakTemp) : "—"}
          unit={peakTemp > 0 ? "°C" : undefined}
          tone={peakTemp >= 80 ? "bad" : peakTemp >= 70 ? "warn" : "ok"}
          detail={tr("全网实时热点")}
        />
        <KpiMetricTile
          className="bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)]"
          label={tr("聚合内存")}
          value={aggMem.total > 0 ? `${Math.round((aggMem.used / aggMem.total) * 100)}` : "—"}
          unit={aggMem.total > 0 ? "%" : undefined}
          tone="blue"
          detail={aggMem.total > 0 ? `${aggMem.used.toFixed(0)} / ${aggMem.total.toFixed(0)} GB` : "—"}
        />
        <KpiMetricTile
          className="bg-[var(--u5-surface)] shadow-[var(--u5-shadow-card)]"
          label={tr("健康告警")}
          value={allAlerts.length}
          tone={allAlerts.some((a) => a.severity === "critical") ? "bad" : allAlerts.length > 0 ? "warn" : "ok"}
          detail={allAlerts.length > 0 ? tr("点击筛选仅看异常") : tr("全部正常")}
        />
      </section>

      {allAlerts.length > 0 && (
        <InstrumentPanel title={tr("健康告警")} tone="warn" badge={String(allAlerts.length)} badgeTone="warn">
          <div className="flex flex-wrap gap-2">
            {allAlerts.map((a, idx) => (
              <span
                key={`${a.nodeId}-${idx}`}
                className={`u5-mono u5-badge ${
                  a.severity === "critical"
                    ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                    : "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                }`}
              >
                {a.nodeName}: {a.text}
              </span>
            ))}
          </div>
        </InstrumentPanel>
      )}

      {filter === "all" && <SpokeHealthStrip spoke={spoke} compact={compact} />}

      {visibleGroups.length === 0 ? (
        <ActionEmptyState
          title={tr("全部正常，无异常节点")}
          actionLabel={tr("查看全部")}
          onAction={() => setFilter("all")}
        />
      ) : (
        visibleGroups.map((grp) => (
          <section key={grp.label} className="flex flex-col gap-2.5">
            <div className="flex items-center justify-between border-b border-[var(--u5-hairline)] pb-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span className="font-semibold text-[var(--u5-ink-2)]">{grp.label}</span>
              <span className="u5-mono">
                {grp.items.filter((i) => i.online).length}/{grp.items.length}
              </span>
            </div>
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
              {grp.items.map((node) => (
                <FleetNodeDetailCard key={node.id} node={node} />
              ))}
            </div>
          </section>
        ))
      )}
    </div>
  );
}
