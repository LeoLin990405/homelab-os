import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useState } from "react";
import { IconRefresh as RotateCw } from "../../components/v5/KubaiIcons";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { getDriveRootKey } from "./DriveOverviewSection";
import { Button, StatusPulseDot, ToggleSwitch } from "../../components/ui/Primitives";
import {
  ActionEmptyState,
  CapsuleSeg,
  InstrumentSkeleton,
  KpiMetricTile,
  PrecisionGauge,
  UniFiSelect,
} from "../../components/v5/UniFiPrimitives";
import {
  errorText,
  fmtBytes,
  fmtTime,
  getJSON,
  postJSON,
  type SmartAttr,
  type SmartReport,
  type WakeReport,
} from "../../components/tools/toolsApi";

export type DiskRoot = "nvme" | "sata";

export const ROOTS = [
  { id: "nvme", label: "NVMe" },
  { id: "sata", label: tr("机械盘") },
] as const;

export const POWER: Record<string, string> = {
  active: tr("运行中"),
  standby: tr("休眠"),
  unknown: tr("状态未知"),
};

interface HdIdleConfig {
  available: boolean;
  enabled: boolean;
  disk: string;
  idleMinutes: number;
  running: boolean;
}

const IDLE_MINUTE_OPTIONS = [5, 10, 15, 30, 60] as const;

function parseFirstNumber(raw?: string): number | null {
  if (!raw) return null;
  const m = raw.replace(/,/g, "").match(/-?\d+(?:\.\d+)?/);
  if (!m) return null;
  const n = Number(m[0]);
  return Number.isFinite(n) ? n : null;
}

function summarizeSmartAttrs(attrs: SmartAttr[]) {
  let tempC: number | null = null;
  let healthPct: number | null = null;
  let powerOnHours: number | null = null;
  let failedCount = 0;

  for (const a of attrs) {
    if (a.failed) failedCount += 1;
    const name = a.name.toLowerCase();
    if (tempC === null && (name.includes("temperature") || name.includes("温度"))) {
      const n = parseFirstNumber(a.raw);
      if (n !== null && n > 0 && n < 120) tempC = n;
    }
    if (healthPct === null && (name.includes("percentage used") || name.includes("wear"))) {
      const used = parseFirstNumber(a.raw);
      if (used !== null && used >= 0 && used <= 100) healthPct = Math.max(0, 100 - used);
    }
    if (healthPct === null && (name.includes("available spare") || name.includes("health") || name.includes("剩余寿命"))) {
      const pct = parseFirstNumber(a.raw);
      if (pct !== null && pct >= 0 && pct <= 100) healthPct = pct;
    }
    if (powerOnHours === null && (name.includes("power on hours") || name.includes("power_on_hours") || name.includes("通电"))) {
      const hrs = parseFirstNumber(a.raw);
      if (hrs !== null && hrs >= 0) powerOnHours = hrs;
    }
  }
  return { tempC, healthPct, powerOnHours, failedCount };
}

export function WakeList({ report }: { report: WakeReport }) {
  if (report.events.length === 0) {
    return (
      <ActionEmptyState
        title={tr("本次运行以来没有唤醒记录")}
        detail={tr("机械硬盘处于静默省电状态，暂无异常进程触发盘片唤醒")}
      />
    );
  }
  return (
    <div className="tool-list">
      {report.events.map((ev) => (
        <div key={ev.ts} className="tool-row">
          <div className="main">
            <div className="u5-mono text-[length:var(--u5-fs-base)] text-[var(--u5-ink)]">
              {fmtTime(ev.ts)}
              {ev.inferred ? tr(" / 推测") : ""}
            </div>
            <div className="meta [overflow-wrap:anywhere]">
              {ev.internal
                ? `HomeLab ${ev.internal}`
                : ev.holders.length > 0
                  ? tr("占用进程 {0}", ev.holders.join(" / "))
                  : tr("未发现占用进程")}
            </div>
          </div>
          <div className="u5-mono shrink-0 text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            <div>{tr("读 {0} 次 / {1}", ev.reads, fmtBytes(ev.readKb * 1024))}</div>
            <div>{tr("写 {0} 次 / {1}", ev.writes, fmtBytes(ev.writeKb * 1024))}</div>
          </div>
        </div>
      ))}
    </div>
  );
}

export function WakeSection({ hdIdleEndpoint = "/api/v1/system/hd-idle" }: { hdIdleEndpoint?: string }) {
  const [report, setReport] = useState<WakeReport | null>(null);
  const [hdIdle, setHdIdle] = useState<HdIdleConfig | null>(null);
  const [savingIdle, setSavingIdle] = useState(false);
  useDeferPageUpdate(savingIdle);
  const [feedback, setFeedback] = useState<{ msg: string; error: string }>({ msg: "", error: "" });
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const ctrl = new AbortController();
    getJSON<WakeReport>("/api/v1/tools/storage/wake", ctrl.signal)
      .then(setReport)
      .catch((e) => {
        if (!ctrl.signal.aborted) setFeedback((f) => ({ ...f, error: errorText(e) }));
      });
    getJSON<HdIdleConfig>(hdIdleEndpoint, ctrl.signal)
      .then((cfg) => {
        if (!ctrl.signal.aborted) setHdIdle(cfg);
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) console.warn("Failed to load hd-idle config", err);
      });
    return () => ctrl.abort();
  }, [reload, hdIdleEndpoint]);

  const updateHdIdle = async (nextEnabled: boolean, nextMinutes: number) => {
    if (savingIdle) return;
    setSavingIdle(true);
    setFeedback({ msg: "", error: "" });
    try {
      const res = await postJSON<{ ok: boolean; config: HdIdleConfig }>(hdIdleEndpoint, {
        enabled: nextEnabled,
        idleMinutes: nextMinutes,
      });
      if (res.config) setHdIdle(res.config);
      setFeedback({
        msg: nextEnabled ? tr("已启用 {0} 分钟空闲休眠", nextMinutes) : tr("已停用空闲自动休眠"),
        error: "",
      });
    } catch (e) {
      setFeedback({ msg: "", error: errorText(e) });
    } finally {
      setSavingIdle(false);
    }
  };

  return (
    <div className="tool-stack">
      <div className="tool-bar">
        <StatusPulseDot
          tone={report?.state === "active" ? "green" : report?.state === "standby" ? "amber" : "muted"}
          pulse={false}
          size="xs"
        />
        <span className="text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">
          {report ? POWER[report.state] ?? POWER.unknown : "—"}
        </span>
        <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {tr("最近读写 {0}", fmtTime(report?.lastIoAt))}
        </span>
        <Button
          variant="ghost"
          className="ml-auto tool-touch"
          onClick={() => setReload((n) => n + 1)}
          aria-label={tr("刷新唤醒记录")}
        >
          <RotateCw size={13} />
        </Button>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <KpiMetricTile
          label={tr("磁盘电源状态")}
          value={report ? POWER[report.state] ?? POWER.unknown : "—"}
          tone={report?.state === "standby" ? "ok" : report?.state === "active" ? "blue" : "offline"}
          detail={tr("最近读写 {0}", fmtTime(report?.lastIoAt))}
        />
        <KpiMetricTile
          label={tr("本次运行唤醒次数")}
          value={report ? report.events.length : "—"}
          unit={report ? tr("次") : undefined}
          tone={report && report.events.length > 0 ? "warn" : "ok"}
          detail={tr("用于定位异常唤醒进程")}
        />
        <KpiMetricTile
          label={tr("自动停转策略")}
          value={hdIdle?.available ? (hdIdle.enabled ? `${hdIdle.idleMinutes}` : tr("关闭")) : "—"}
          unit={hdIdle?.available && hdIdle.enabled ? tr("分钟") : undefined}
          tone={hdIdle?.enabled ? "ok" : "offline"}
          detail={hdIdle?.available ? hdIdle.disk : tr("未检测到 hd-idle")}
        />
      </div>

      {hdIdle?.available && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 px-3 py-2 text-[length:var(--u5-fs-sm)]">
          <div className="flex items-center gap-2">
            <span className="font-medium text-[var(--u5-ink)]">{tr("机械盘自动休眠")}</span>
            <span className="u5-mono font-code text-[var(--u5-ink-3)]">{hdIdle.disk}</span>
          </div>
          <div className="flex items-center gap-2">
            <UniFiSelect
              ariaLabel={tr("空闲休眠时长")}
              disabled={savingIdle}
              value={String(
                IDLE_MINUTE_OPTIONS.includes(hdIdle.idleMinutes as (typeof IDLE_MINUTE_OPTIONS)[number])
                  ? hdIdle.idleMinutes
                  : 10,
              )}
              onChange={(v) => void updateHdIdle(hdIdle.enabled, Number(v))}
              options={IDLE_MINUTE_OPTIONS.map((m) => ({ value: String(m), label: tr("{0} 分钟", m) }))}
            />
            <ToggleSwitch
              checked={hdIdle.enabled}
              ariaLabel={tr("切换机械盘自动休眠")}
              onChange={() => {
                if (!savingIdle) void updateHdIdle(!hdIdle.enabled, hdIdle.idleMinutes);
              }}
            />
          </div>
        </div>
      )}
      {feedback.msg && (
        <div className="tool-note" role="status">
          {feedback.msg}
        </div>
      )}
      {feedback.error && (
        <ActionEmptyState
          title={tr("休眠记录读取失败")}
          detail={feedback.error}
          actionLabel={tr("重试")}
          onAction={() => setReload((n) => n + 1)}
        />
      )}
      {!report && !feedback.error && <InstrumentSkeleton lines={3} minHeightClass="min-h-[96px]" />}
      {report && <WakeList report={report} />}
    </div>
  );
}

const selectGatewayStorage = (s: TelemetryState) => s.snap.storage;

function humanizeSmartError(raw: string): string {
  if (/invalid disk/i.test(raw)) {
    return tr("当前主路由未挂载该类型的本地磁盘，机械盘健康请查看上方 NAS 磁盘矩阵");
  }
  return raw;
}

export function SmartSection() {
  const storage = useTelemetrySlice(selectGatewayStorage);
  const availableRoots = useMemo(() => {
    if (!storage || storage.length === 0) return [ROOTS[0]];
    const mounted = new Set<DiskRoot>();
    for (const d of storage) {
      mounted.add(getDriveRootKey(d));
    }
    const matched = ROOTS.filter((r) => mounted.has(r.id));
    return matched.length > 0 ? matched : [ROOTS[0]];
  }, [storage]);

  const [disk, setDisk] = useState<DiskRoot>("nvme");
  const activeDisk: DiskRoot = availableRoots.some((r) => r.id === disk) ? disk : availableRoots[0].id;
  const [report, setReport] = useState<SmartReport | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [reload, setReload] = useState(0);

  useEffect(() => {
    const ctrl = new AbortController();
    setReport(null);
    setError("");
    setLoading(true);
    getJSON<SmartReport>(`/api/v1/tools/storage/smart?disk=${activeDisk}`, ctrl.signal)
      .then(setReport)
      .catch((e) => {
        if (!ctrl.signal.aborted) setError(humanizeSmartError(errorText(e)));
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false);
      });
    return () => ctrl.abort();
  }, [activeDisk, reload]);

  const smartSummary = useMemo(() => summarizeSmartAttrs(report?.attrs ?? []), [report?.attrs]);

  return (
    <div className="tool-stack">
      <div className="tool-bar">
        {availableRoots.length > 1 ? (
          <CapsuleSeg options={availableRoots} value={activeDisk} onChange={setDisk} />
        ) : (
          <div className="flex flex-wrap items-center gap-2">
            <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink)]">
              {availableRoots[0].label}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("主路由仅挂载本地 NVMe；NAS 机械盘健康请查看上方磁盘矩阵")}
            </span>
          </div>
        )}
        <Button
          variant="ghost"
          className="ml-auto tool-touch"
          disabled={loading}
          onClick={() => setReload((n) => n + 1)}
          aria-label={tr("重新读取")}
        >
          <RotateCw size={13} className={loading ? "animate-spin" : ""} />
        </Button>
      </div>

      {loading && !report && !error && <InstrumentSkeleton lines={4} minHeightClass="min-h-[120px]" />}

      {error && (
        <ActionEmptyState
          title={tr("SMART 遥测读取失败")}
          detail={error}
          actionLabel={tr("重新读取")}
          onAction={() => setReload((n) => n + 1)}
        />
      )}

      {report && report.state !== "active" && (
        <div className="tool-note" data-tone="warn">
          {tr("机械盘{0}，未读取属性以免唤醒。{1}", POWER[report.state] ?? POWER.unknown, report.attrs.length > 0 ? tr("下方为 {0} 的读数。", fmtTime(report.readAt)) : "")}
        </div>
      )}

      {report && report.attrs.length > 0 && (
        <>
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <PrecisionGauge
              label={tr("盘体温度")}
              value={smartSummary.tempC ?? 0}
              max={75}
              unit="°C"
              displayValue={smartSummary.tempC !== null ? `${Math.round(smartSummary.tempC)}` : "—"}
              sublabel={tr("读取于 {0}", fmtTime(report.readAt))}
              warnAt={50}
              badAt={58}
              tone={smartSummary.tempC === null ? "offline" : undefined}
            />
            <PrecisionGauge
              label={tr("评估剩余健康度")}
              value={smartSummary.healthPct ?? 100}
              max={100}
              unit="%"
              displayValue={smartSummary.healthPct !== null ? `${Math.round(smartSummary.healthPct)}` : "—"}
              sublabel={smartSummary.failedCount > 0 ? tr("{0} 项超阈值", smartSummary.failedCount) : tr("全部传感器正常")}
              tone={
                smartSummary.healthPct === null
                  ? "offline"
                  : smartSummary.failedCount > 0 || smartSummary.healthPct < 60
                    ? "bad"
                    : smartSummary.healthPct < 80
                      ? "warn"
                      : "ok"
              }
            />
            <KpiMetricTile
              label={tr("累计通电与传感器")}
              value={smartSummary.powerOnHours !== null ? Math.round(smartSummary.powerOnHours).toLocaleString("en-US") : report.attrs.length}
              unit={smartSummary.powerOnHours !== null ? tr("小时") : tr("项指标")}
              tone={smartSummary.failedCount > 0 ? "bad" : "ok"}
              detail={tr("共采集 {0} 项 SMART 属性", report.attrs.length)}
            />
          </div>

          <div className="tool-list">
            {report.attrs.map((a) => (
              <div key={`${a.id ?? ""}${a.name}`} className="tool-row">
                <div className="main">
                  <div
                    className={`text-[length:var(--u5-fs-base)] [overflow-wrap:anywhere] ${
                      a.failed ? "text-[var(--u5-bad)]" : "text-[var(--u5-ink)]"
                    }`}
                  >
                    {a.name}
                    {a.failed ? tr(" / 已超阈值") : ""}
                  </div>
                  {a.value && (
                    <div className="u5-mono meta">
                      {tr("当前 {0} / 最差 {1} / 阈值 {2}", a.value, a.worst, a.thresh)}
                    </div>
                  )}
                </div>
                <span className="u5-mono tool-mono shrink-0 text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)]">
                  {a.raw}
                </span>
              </div>
            ))}
          </div>
        </>
      )}

      {report && report.attrs.length === 0 && !error && (
        <ActionEmptyState
          title={tr("暂无可展示的 SMART 属性")}
          detail={tr("磁盘处于休眠或桥接芯片未透传 SMART 读数")}
          actionLabel={tr("重新读取")}
          onAction={() => setReload((n) => n + 1)}
        />
      )}
    </div>
  );
}
