import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode, SpokeOpsHost, SpokeSnapshot, SpokeThermalHost } from "../../types/network";
import {
  CapsuleSeg,
  InstrumentPanel,
  OutlineSeg,
  PrecisionGauge,
  SegmentedCapacityBar,
  type CapacitySegment,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import {
  resolveOpsDetailText,
  resolveThermalDriver,
  resolveThermalGuardStatus,
  resolveThermalPolicy,
} from "../../semantic/index.ts";

const BROWSER_ROLES: Array<{ id: string; fallbackName: string; getRole: () => string }> = [
  { id: "m5", fallbackName: "MacBook Pro M5", getRole: () => tr("日常交互 / 扫码 / 双重验证") },
  { id: "m4a", fallbackName: "Mac mini M4a", getRole: () => tr("全天候后台定时网页首选") },
  { id: "n305", fallbackName: "Windows N305", getRole: () => tr("微信联动 / 独立第二账号") },
  { id: "nucbox", fallbackName: "Omarchy NucBox (N100)", getRole: () => tr("独立浏览器分身与插件环境") },
];

function selectFleetContext(state: TelemetryState) {
  return {
    fleetNodes: state.snap.fleetNodes ?? [],
    routerModel: state.snap.router?.model ?? "",
  };
}

function buildFleetLookup(nodes: FleetNode[]): Map<string, FleetNode> {
  const map = new Map<string, FleetNode>();
  for (const n of nodes) {
    if (n.id) map.set(n.id.toLowerCase(), n);
  }
  return map;
}

function findFleetNode(map: Map<string, FleetNode>, host: string): FleetNode | undefined {
  const k = (host || "").trim().toLowerCase();
  if (!k) return undefined;
  return map.get(k) || map.get(k.replace(/-direct$/, ""));
}

function ThermalPane({
  thermal,
  fleetLookup,
  resolveHostName,
}: {
  thermal: SpokeThermalHost[];
  fleetLookup: Map<string, FleetNode>;
  resolveHostName: (host: string, fallback?: string) => string;
}) {
  const topGauges = useMemo(
    () =>
      thermal
        .filter((t) => typeof t.cpuMaxC === "number" && t.cpuMaxC > 0)
        .sort((a, b) => (b.cpuMaxC ?? 0) - (a.cpuMaxC ?? 0))
        .slice(0, 4),
    [thermal],
  );

  return (
    <div className="flex flex-col gap-3">
      {topGauges.length > 0 && (
        <div className="grid grid-cols-2 gap-2.5 lg:grid-cols-4">
          {topGauges.map((t) => {
            const sub = [
              typeof t.fanRpm === "number" ? tr("风扇 {0} 转", t.fanRpm) : null,
              typeof t.storageMaxC === "number" ? `${tr("硬盘")} ${Math.round(t.storageMaxC)}°C` : null,
            ]
              .filter(Boolean)
              .join(" · ");
            return (
              <PrecisionGauge
                key={t.host}
                label={resolveHostName(t.host)}
                value={Math.round(t.cpuMaxC!)}
                max={100}
                unit="°C"
                warnAt={75}
                badAt={85}
                sublabel={sub || resolveThermalPolicy(t.policy) || undefined}
              />
            );
          })}
        </div>
      )}

      <div className="grid grid-cols-1 gap-px overflow-hidden rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-hairline)] sm:grid-cols-2 lg:grid-cols-4">
        {thermal.map((t) => {
          const node = findFleetNode(fleetLookup, t.host);
          const displayName = resolveHostName(t.host);
          const hasReading =
            typeof t.cpuMaxC === "number" ||
            typeof t.gpuMaxC === "number" ||
            typeof t.storageMaxC === "number" ||
            typeof t.fanRpm === "number" ||
            typeof t.batteryPct === "number";
          const isStandby = Boolean(node && !node.online && node.powerMode === "on-demand");
          const isHot = (t.cpuMaxC ?? 0) >= 75 || (t.storageMaxC ?? 0) >= 60;
          const guard = resolveThermalGuardStatus({
            hardGuard: t.hardGuard,
            isHot,
            isStandby,
            hasReading,
          });
          const driverLabel = resolveThermalDriver(t.driver);
          const policyLabel = resolveThermalPolicy(t.policy);
          const footerText = [driverLabel, policyLabel].filter(Boolean).join(" · ");
          const rawFooter = [t.driver, t.policy].filter(Boolean).join(" · ");

          return (
            <div key={t.host} className="flex flex-col gap-1.5 bg-[var(--u5-surface)] p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]" title={t.host}>
                  {displayName}
                </span>
                <span className={`whitespace-nowrap text-[length:var(--u5-fs-xs)] font-medium ${guard.toneCls}`}>
                  {guard.label}
                </span>
              </div>

              {hasReading ? (
                <div className="u5-mono flex flex-wrap gap-x-3 gap-y-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  {typeof t.cpuMaxC === "number" && <span>{tr("处理器")} {Math.round(t.cpuMaxC)}°C</span>}
                  {typeof t.gpuMaxC === "number" && <span>{tr("显卡")} {Math.round(t.gpuMaxC)}°C</span>}
                  {typeof t.storageMaxC === "number" && <span>{tr("硬盘")} {Math.round(t.storageMaxC)}°C</span>}
                  {typeof t.fanRpm === "number" && <span>{tr("风扇 {0} 转", t.fanRpm)}</span>}
                  {typeof t.batteryPct === "number" && <span>{tr("电量 {0}%", t.batteryPct)}</span>}
                </div>
              ) : (
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {isStandby ? tr("设备已休眠，暂停温控采集") : tr("暂未读取到温度传感器数据")}
                </span>
              )}

              {footerText && (
                <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]" title={rawFooter}>
                  {footerText}
                </span>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

function OpsPane({
  ops,
  fleetLookup,
  resolveHostName,
}: {
  ops: SpokeOpsHost[];
  fleetLookup: Map<string, FleetNode>;
  resolveHostName: (host: string, fallback?: string) => string;
}) {
  let okCount = 0;
  let warnCount = 0;
  let standbyCount = 0;
  let badCount = 0;
  for (const o of ops) {
    const node = findFleetNode(fleetLookup, o.host);
    const isStandby = Boolean(node && !node.online && node.powerMode === "on-demand");
    const hasDup = Boolean(o.detail && o.detail.includes("DUP!"));
    if (isStandby) standbyCount++;
    else if (!o.sshOk) badCount++;
    else if (hasDup || o.locked) warnCount++;
    else okCount++;
  }
  const segments: CapacitySegment[] = [
    ...(okCount > 0 ? [{ id: "ok", label: tr("命令行正常"), value: okCount, tone: "ok" as TelemetryTone, displayValue: String(okCount) }] : []),
    ...(warnCount > 0 ? [{ id: "warn", label: tr("已锁屏"), value: warnCount, tone: "warn" as TelemetryTone, displayValue: String(warnCount) }] : []),
    ...(standbyCount > 0 ? [{ id: "standby", label: tr("按需休眠"), value: standbyCount, tone: "offline" as TelemetryTone, displayValue: String(standbyCount) }] : []),
    ...(badCount > 0 ? [{ id: "bad", label: tr("命令行断开"), value: badCount, tone: "bad" as TelemetryTone, displayValue: String(badCount) }] : []),
  ];

  return (
    <div className="flex flex-col gap-3">
      {ops.length > 0 && segments.length > 0 && (
        <SegmentedCapacityBar total={ops.length} segments={segments} unit="" heightClass="h-2" />
      )}
      <div className="grid grid-cols-1 gap-px overflow-hidden rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-hairline)] sm:grid-cols-2 lg:grid-cols-4">
        {ops.map((o) => {
          const node = findFleetNode(fleetLookup, o.host);
          const displayName = resolveHostName(o.host);
          const isStandby = Boolean(node && !node.online && node.powerMode === "on-demand");
          const hasDup = Boolean(o.detail && o.detail.includes("DUP!"));
          const detailText = resolveOpsDetailText(o.detail);
          const dotCls = isStandby
            ? "bg-[var(--u5-offline)]"
            : hasDup || o.locked
              ? "bg-[var(--u5-warn)]"
              : o.sshOk
                ? "bg-[var(--u5-ok)]"
                : "bg-[var(--u5-bad)]";

          return (
            <div key={o.host} className="flex flex-col gap-1.5 bg-[var(--u5-surface)] p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]" title={o.host}>
                  {displayName}
                </span>
                <span className={`h-2 w-2 shrink-0 rounded-full ${dotCls}`} />
              </div>

              {isStandby ? (
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {tr("按需休眠，唤醒后自动恢复通道")}
                </span>
              ) : (
                <>
                  <div className="flex flex-wrap gap-x-2.5 gap-y-0.5 text-[length:var(--u5-fs-xs)]">
                    <span className={o.sshOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>
                      {o.sshOk ? tr("命令行正常") : tr("命令行断开")}
                    </span>
                    <span className={hasDup ? "text-[var(--u5-warn)]" : o.crossdeskOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}>
                      {hasDup ? tr("远程桌面冲突") : o.crossdeskOk ? tr("远程桌面就绪") : tr("无远程桌面")}
                    </span>
                    {typeof o.egoOk === "boolean" && (
                      <span className={o.egoOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}>
                        {o.egoOk ? tr("分身在线") : tr("分身未启动")}
                      </span>
                    )}
                    {o.locked === true && <span className="text-[var(--u5-warn)]">{tr("已锁屏")}</span>}
                  </div>
                  {detailText && (
                    <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]" title={o.detail}>
                      {detailText}
                    </span>
                  )}
                </>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

export function SpokeHealthStrip({
  spoke,
  compact = false,
}: {
  spoke?: SpokeSnapshot;
  compact?: boolean;
}) {
  const { fleetNodes, routerModel } = useTelemetrySlice(selectFleetContext, shallowEqual);
  const [pane, setPane] = useState<"thermal" | "ops" | "browser">("thermal");
  const thermal = spoke?.thermal ?? [];
  const ops = useMemo(() => spoke?.ops ?? [], [spoke?.ops]);

  const fleetLookup = useMemo(() => buildFleetLookup(fleetNodes), [fleetNodes]);
  const opsByHost = useMemo(() => new Map(ops.map((o) => [o.host.toLowerCase(), o])), [ops]);

  const resolveHostName = (host: string, fallback?: string): string => {
    const node = findFleetNode(fleetLookup, host);
    if (node?.name) return node.name;
    const k = (host || "").trim().toLowerCase();
    if (routerModel && k && routerModel.toLowerCase().includes(k)) {
      return routerModel;
    }
    return fallback || host;
  };

  if (thermal.length === 0 && ops.length === 0) return null;

  const hasHot = thermal.some((t) => (t.cpuMaxC ?? 0) >= 75 || (t.storageMaxC ?? 0) >= 60);
  const panelTone: TelemetryTone = spoke?.stale || hasHot ? "warn" : "ok";

  const opts = [
    { id: "thermal" as const, label: `${tr("硬件温控")} (${thermal.length})` },
    { id: "ops" as const, label: `${tr("连通与控制通道")} (${ops.length})` },
    { id: "browser" as const, label: `${tr("浏览器分身")} (${BROWSER_ROLES.length})` },
  ];

  return (
    <InstrumentPanel
      title={tr("硬件温控与运维巡检")}
      tone={panelTone}
      badge={spoke?.stale ? tr("缓存陈旧") : undefined}
      badgeTone={spoke?.stale ? "warn" : "default"}
      actions={
        compact ? (
          <OutlineSeg ariaLabel={tr("巡检视角切换")} value={pane} onChange={setPane} options={opts} />
        ) : (
          <CapsuleSeg value={pane} onChange={setPane} options={opts} />
        )
      }
    >
      {pane === "thermal" && (
        <ThermalPane thermal={thermal} fleetLookup={fleetLookup} resolveHostName={resolveHostName} />
      )}

      {pane === "ops" && (
        <OpsPane ops={ops} fleetLookup={fleetLookup} resolveHostName={resolveHostName} />
      )}

      {pane === "browser" && (
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
          {BROWSER_ROLES.map((b) => {
            const node = findFleetNode(fleetLookup, b.id);
            const displayName = resolveHostName(b.id, b.fallbackName);
            const o = opsByHost.get(b.id);
            const isStandby = Boolean(node && !node.online && node.powerMode === "on-demand");
            const ready = !isStandby && Boolean(o?.sshOk && o?.egoOk && !o?.locked);
            const statusText = isStandby
              ? tr("按需休眠")
              : o?.locked
                ? tr("桌面已锁屏")
                : ready
                  ? tr("分身就绪")
                  : tr("未连接");
            const badgeCls = isStandby
              ? "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
              : o?.locked
                ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                : ready
                  ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                  : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]";

            return (
              <div
                key={b.id}
                className="flex flex-col justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 p-3"
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-2">
                    <span className={`h-2 w-2 shrink-0 rounded-full ${o?.locked ? "bg-[var(--u5-warn)]" : ready ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"}`} />
                    <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                      {displayName}
                    </span>
                  </div>
                  <span className={`u5-badge shrink-0 ${badgeCls}`}>{statusText}</span>
                </div>
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{b.getRole()}</span>
              </div>
            );
          })}
        </div>
      )}
    </InstrumentPanel>
  );
}
