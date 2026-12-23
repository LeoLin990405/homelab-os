import { tr } from "../../i18n/index.ts";
import {
  IconActivity as Activity,
  IconTriangleAlert as AlertTriangle,
  IconChevronDown as ChevronDown,
  IconLock as Lock,
  IconLockOpen as Unlock,
} from "../../components/v5/KubaiIcons";
import { fmtBytes } from "../../lib/format";

export interface ProtocolProbeState {
  id: string;
  label: string;
  nodeName: string;
  port: number;
  status: "unknown" | "healthy" | "degraded" | "down" | "config_error";
  probeGroupOk: boolean;
  hasLiveness: boolean;
  reachable: boolean;
  hardDownConfirmed: boolean;
  livenessMs: number;
  livenessAt: number;
  livenessErr?: string;
  warmValid: boolean;
  warmTarget?: string;
  warmTtfbMs: number;
  warmBodyMbps: number;
  warmTotalMs: number;
  warmAt: number;
  warmErr?: string;
  coreEligible: boolean;
  bulkEligible: boolean;
  coreFailStreak: number;
  corePassStreak: number;
  bulkFailStreak: number;
  bulkPassStreak: number;
  passiveExempt?: boolean;
}

export interface HostAutopilotState {
  id: string;
  groupName: string;
  label: string;
  tier: string;
  status: "unknown" | "healthy" | "degraded" | "down" | "config_error";
  unknownLeaf?: boolean;
  manualProtocolOverride?: boolean;
  activeProtocol: string;
  activeNode: string;
  recommendedProtocol?: string;
  reachable: boolean;
  coreEligible: boolean;
  bulkEligible: boolean;
  monthlyBytes: number;
  protocols: Record<string, ProtocolProbeState>;
}

export interface LaneAutopilotState {
  id: string;
  groupName: string;
  label: string;
  liveNow: string;
  recommended: string;
  wouldSwitch: boolean;
  reason?: string;
  locked: boolean;
  externalOverride: boolean;
}

export interface AutopilotEvent {
  ts: number;
  time: string;
  kind: string;
  target: string;
  from?: string;
  to?: string;
  reason: string;
  applied: boolean;
  closedConns?: number;
}

export interface AutopilotSnapshot {
  ok: boolean;
  mode: "dry_run" | "active" | "paused";
  frozen: boolean;
  freezeReason?: string;
  monthKey: string;
  totalMonthlyMb: number;
  totalCapMb: number;
  perHostCapMb: number;
  budgetExhausted: boolean;
  busyWindow: boolean;
  probing: boolean;
  lastLivenessAt: number;
  lastWarmAt: number;
  hosts: HostAutopilotState[];
  lanes: LaneAutopilotState[];
  events: AutopilotEvent[];
}

export function fmtAgo(unixSec: number): string {
  if (!unixSec) return tr("待探测");
  const diff = Math.max(0, Math.floor(Date.now() / 1000) - unixSec);
  if (diff < 60) return tr("{0}s 前", diff);
  if (diff < 3600) return tr("{0}m 前", Math.floor(diff / 60));
  return tr("{0}h 前", Math.floor(diff / 3600));
}

export function AutopilotBanners({
  frozen,
  freezeReason,
  actionErr,
  isSidebar,
}: {
  frozen: boolean;
  freezeReason?: string;
  actionErr: string;
  isSidebar: boolean;
}) {
  return (
    <>
      {frozen && (
        <div
          className={
            "flex items-center gap-2 bg-[var(--u5-warn-soft)] text-[length:var(--u5-fs-sm)] text-[var(--u5-warn)] " +
            (isSidebar ? "mt-2 rounded-[var(--u5-r-sm)] px-2.5 py-1.5" : "px-3.5 py-2 sm:px-4")
          }
        >
          <AlertTriangle size={14} className="shrink-0" />
          <span>{freezeReason || tr("检测到公共异常，自动切换已冻结")}</span>
        </div>
      )}
      {actionErr && (
        <div
          role="alert"
          className={
            "flex items-center gap-2 bg-[var(--u5-bad-soft)] text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)] " +
            (isSidebar ? "mt-2 rounded-[var(--u5-r-sm)] px-2.5 py-1.5" : "px-3.5 py-2 sm:px-4")
          }
        >
          <AlertTriangle size={14} className="shrink-0" />
          <span>{actionErr}</span>
        </div>
      )}
    </>
  );
}

export function AutopilotLanesGrid({
  lanes,
  mode,
  variant,
  busy,
  onToggleLock,
}: {
  lanes: LaneAutopilotState[];
  mode: AutopilotSnapshot["mode"];
  variant: "default" | "sidebar" | "flat";
  busy: boolean;
  onToggleLock: (lane: LaneAutopilotState) => void;
}) {
  const isSidebar = variant === "sidebar";
  const isFlat = variant === "flat";
  return (
    <div
      className={
        isSidebar
          ? "grid grid-cols-2 gap-1.5 py-3"
          : isFlat
            ? "grid grid-cols-2 gap-2.5 lg:grid-cols-4"
            : "grid grid-cols-1 gap-2 p-3 sm:grid-cols-2 sm:p-4 lg:grid-cols-4"
      }
    >
      {lanes.map((lane) => {
        const isLocked = lane.locked || lane.externalOverride;
        const modeLabel = lane.externalOverride
          ? tr("手动")
          : lane.locked
            ? tr("已锁")
            : mode === "active"
              ? tr("托管")
              : mode === "dry_run"
                ? tr("观测")
                : tr("暂停");
        return (
          <div
            key={lane.id}
            title={lane.reason || lane.label}
            className={
              isFlat
                ? "flex min-w-0 flex-col justify-between rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)]/75 px-3.5 py-2.5"
                : "flex min-w-0 flex-col justify-between rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-3 py-2"
            }
          >
            <div className="flex items-center justify-between gap-1.5">
              <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{lane.groupName}</span>
              <button
                type="button"
                disabled={busy}
                onClick={() => onToggleLock(lane)}
                title={isLocked ? tr("点击解锁") : tr("点击锁定")}
                className={
                  "inline-flex min-h-8 shrink-0 items-center gap-1 rounded px-2 text-[length:var(--u5-fs-sm)] font-medium transition sm:min-h-7 " +
                  (isLocked
                    ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                    : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]")
                }
              >
                {isLocked ? <Lock size={11} /> : <Unlock size={11} />}
                {modeLabel}
              </button>
            </div>

            <div className="mt-1 flex min-w-0 flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-sm)]">
              <span className="truncate font-medium text-[var(--u5-ink)]">{lane.liveNow || "—"}</span>
              {lane.wouldSwitch && lane.recommended && (
                <span className="truncate font-medium text-[var(--u5-blue)]">→ {lane.recommended}</span>
              )}
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function AutopilotHostsGrid({
  hosts,
  variant,
}: {
  hosts: HostAutopilotState[];
  variant: "default" | "sidebar" | "flat";
}) {
  const isSidebar = variant === "sidebar";
  const isFlat = variant === "flat";
  return (
    <div
      className={
        isSidebar
          ? "grid grid-cols-1 gap-1.5 pb-3"
          : isFlat
            ? "grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4"
            : "grid grid-cols-1 gap-2 px-3 pb-3 sm:grid-cols-2 sm:px-4 sm:pb-4 lg:grid-cols-4"
      }
    >
      {hosts.map((host) => {
        const activeProto =
          !host.unknownLeaf && host.activeProtocol ? host.protocols[host.activeProtocol] : undefined;
        const status = host.unknownLeaf ? "config_error" : host.status || activeProto?.status || "unknown";
        const dotCls =
          status === "config_error"
            ? "bg-[var(--u5-warn)]"
            : status === "unknown"
              ? "bg-[var(--u5-ink-3)]"
              : status === "down"
                ? "bg-[var(--u5-bad)]"
                : host.coreEligible
                  ? "bg-[var(--u5-ok)]"
                  : host.bulkEligible
                    ? "bg-[var(--u5-warn)]"
                    : "bg-[var(--u5-bad)]";
        const statusText =
          status === "config_error"
            ? { cls: "text-[var(--u5-warn)]", text: tr("配置异常") }
            : status === "down"
              ? { cls: "text-[var(--u5-bad)]", text: tr("不可达") }
              : !activeProto?.warmValid
                ? { cls: "text-[var(--u5-ink-3)]", text: tr("待采样") }
                : host.coreEligible
                  ? { cls: "text-[var(--u5-ok)]", text: tr("Core / Bulk 合格") }
                  : host.bulkEligible
                    ? { cls: "text-[var(--u5-warn)]", text: tr("仅 Bulk 合格") }
                    : { cls: "text-[var(--u5-bad)]", text: tr("降级") };
        const showWarmVal = !!activeProto?.warmValid && status !== "down" && status !== "config_error";

        return (
          <div
            key={host.id}
            className={
              isFlat
                ? "min-w-0 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3.5 py-2.5"
                : "min-w-0 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] px-3 py-2.5"
            }
          >
            <div className="flex items-center justify-between gap-2">
              <div className="flex min-w-0 items-center gap-1.5">
                <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{host.groupName}</span>
                <span className={"h-2 w-2 shrink-0 rounded-full " + dotCls} />
              </div>
              <span className="shrink-0 u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {host.unknownLeaf || !activeProto ? tr("未知协议") : activeProto.label}
                {host.manualProtocolOverride ? tr(" (手动)") : ""}
                {!host.unknownLeaf && host.recommendedProtocol && host.recommendedProtocol !== host.activeProtocol
                  ? ` → ${host.recommendedProtocol.toUpperCase()}`
                  : ""}
              </span>
            </div>

            <div className="mt-2 grid grid-cols-2 gap-1.5 u5-mono text-[length:var(--u5-fs-sm)]">
              <div>
                <div className="text-[var(--u5-ink-3)]">TTFB</div>
                <div
                  className={
                    "font-semibold " +
                    (!showWarmVal
                      ? status === "down"
                        ? "text-[var(--u5-bad)]"
                        : "text-[var(--u5-ink-3)]"
                      : activeProto.warmTtfbMs < 320
                        ? "text-[var(--u5-ok)]"
                        : activeProto.warmTtfbMs < 550
                          ? "text-[var(--u5-warn)]"
                          : "text-[var(--u5-bad)]")
                  }
                >
                  {showWarmVal
                    ? `${activeProto.warmTtfbMs.toFixed(0)} ms`
                    : status === "down"
                      ? tr("不可达")
                      : status === "config_error"
                        ? tr("异常")
                        : activeProto?.hasLiveness && activeProto.reachable
                          ? `204 ${activeProto.livenessMs.toFixed(0)}ms`
                          : "—"}
                </div>
              </div>
              <div>
                <div className="text-[var(--u5-ink-3)]">{tr("吞吐")}</div>
                <div
                  className={
                    "font-semibold " +
                    (!showWarmVal
                      ? "text-[var(--u5-ink-3)]"
                      : activeProto.warmBodyMbps >= 6
                        ? "text-[var(--u5-ok)]"
                        : activeProto.warmBodyMbps >= 4
                          ? "text-[var(--u5-warn)]"
                          : "text-[var(--u5-bad)]")
                  }
                >
                  {showWarmVal ? `${activeProto.warmBodyMbps.toFixed(1)} Mbps` : "—"}
                </div>
              </div>
            </div>

            <div className="mt-2 flex items-center justify-between gap-2 text-[length:var(--u5-fs-sm)]">
              <span className={"truncate font-medium " + statusText.cls}>{statusText.text}</span>
              <span className="shrink-0 u5-mono text-[var(--u5-ink-3)]">{fmtBytes(host.monthlyBytes)}</span>
            </div>
          </div>
        );
      })}
    </div>
  );
}

export function AutopilotDecisionLog({
  events,
  variant,
  showLogs,
  onToggleLogs,
}: {
  events: AutopilotEvent[];
  variant: "default" | "sidebar" | "flat";
  showLogs: boolean;
  onToggleLogs: () => void;
}) {
  const isSidebar = variant === "sidebar";
  const isFlat = variant === "flat";
  return (
    <div className={isFlat ? "" : "ui-hairline-t"}>
      <button
        type="button"
        onClick={onToggleLogs}
        className={
          isFlat
            ? "flex min-h-7 w-full items-center justify-between rounded-[var(--u5-r-sm)] px-1 py-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)] transition hover:text-[var(--u5-ink)]"
            : "flex min-h-10 w-full items-center justify-between py-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] sm:min-h-8 " +
              (isSidebar ? "rounded-[var(--u5-r-sm)] px-1" : "px-3.5 sm:px-4")
        }
      >
        <span className="inline-flex items-center gap-1.5">
          <Activity size={12} />
          {tr("决策日志 ({0})", events.length)}
        </span>
        <ChevronDown size={13} className={"transition-transform " + (showLogs ? "rotate-180" : "")} />
      </button>
      {showLogs && (
        <div
          className={
            isFlat
              ? "mt-1 divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-panel)] bg-[var(--u5-subtle)]/50 px-3.5 py-1 text-[length:var(--u5-fs-sm)]"
              : "divide-y divide-[var(--u5-hairline)] px-3.5 pb-2 text-[length:var(--u5-fs-sm)] sm:px-4"
          }
        >
          {events.length === 0 ? (
            <div className="py-3 text-center text-[var(--u5-ink-3)]">{tr("暂无切换或异常事件记录")}</div>
          ) : (
            events.slice(0, 12).map((ev, i) => (
              <div key={`${ev.ts}-${i}`} className="flex flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 py-2">
                <div className="min-w-0 flex-1">
                  <span className="font-medium text-[var(--u5-ink)]">{ev.target}</span>
                  {ev.to && (
                    <span className="ml-1.5 u5-mono text-[var(--u5-blue)]">
                      {ev.from ? `${ev.from} → ${ev.to}` : `→ ${ev.to}`}
                    </span>
                  )}
                  <span className="ml-2 text-[var(--u5-ink-2)]">{ev.reason}</span>
                </div>
                <span className="shrink-0 u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{ev.time}</span>
              </div>
            ))
          )}
        </div>
      )}
    </div>
  );
}
