import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import {
  InstrumentPanel,
  PrecisionGauge,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";
import type {
  ModelNodeCoolingAuto,
  ModelNodeSnapshot,
} from "../../engine/api/controlPlaneApi";

function autoStateBadge(auto?: ModelNodeCoolingAuto): { label: string; tone: TelemetryTone } {
  if (!auto) return { label: tr("遥测同步中"), tone: "offline" };
  switch (auto.state) {
    case "max_cooling":
      return { label: tr("极限双冷 · 全速排热"), tone: "bad" };
    case "load_boost":
      return { label: tr("双冷协同 · 强劲增压"), tone: "blue" };
    case "dew_guard":
      return { label: tr("防结露保护 · 内风扇护航"), tone: "warn" };
    case "manual_hold":
      return {
        label: tr("手动锁定 ({0}m)", Math.max(1, Math.ceil((auto.manualHoldRemainingSec ?? 0) / 60))),
        tone: "default",
      };
    case "permission_needed":
      return { label: tr("水冷待授权限 · 内风扇可用"), tone: "warn" };
    case "disabled":
      return { label: tr("双冷自动联动已暂停"), tone: "offline" };
    case "disconnected":
      return { label: tr("水冷断开 · 内风扇护航"), tone: "warn" };
    default:
      return { label: tr("双冷静音巡航"), tone: "ok" };
  }
}

function fmtShortTime(tsMs: number): string {
  if (!tsMs) return "—";
  const d = new Date(tsMs);
  const hh = String(d.getHours()).padStart(2, "0");
  const mm = String(d.getMinutes()).padStart(2, "0");
  const ss = String(d.getSeconds()).padStart(2, "0");
  return `${hh}:${mm}:${ss}`;
}

function CoolingTransitionLog({ events }: { events: NonNullable<ModelNodeCoolingAuto["recentEvents"]> }) {
  if (events.length === 0) return null;
  return (
    <div className="flex flex-col gap-1 border-t border-[var(--u5-hairline)] pt-2.5 text-[length:var(--u5-fs-xs)]">
      <div className="flex items-center justify-between text-[var(--u5-ink-3)]">
        <span className="font-medium text-[var(--u5-ink-2)]">{tr("最近双冷切档流水")}</span>
        <span className="u5-mono">
          {events.length} {tr("条")}
        </span>
      </div>
      {events.slice(0, 4).map((ev, idx) => (
        <div key={`${ev.ts}-${idx}`} className="flex items-center justify-between gap-2">
          <span className="min-w-0 truncate text-[var(--u5-ink-2)]">
            <span className="u5-mono mr-1.5 text-[var(--u5-ink-3)]">{fmtShortTime(ev.ts)}</span>
            <span className="mr-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-1 text-[length:var(--u5-fs-xs)]">
              {ev.source === "auto" ? tr("自动") : tr("手动")}
            </span>
            {ev.label || ev.toMode} · {ev.reason || (ev.ok ? tr("已确认") : ev.error)}
          </span>
          <span className={`u5-mono shrink-0 ${ev.ok ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
            {ev.ok ? "OK" : tr("待授权")}
          </span>
        </div>
      ))}
    </div>
  );
}

export interface M5CoolingThresholds {
  boostTempC: number;
  maxTempC: number;
  cooldownTempC: number;
  boostLoad1: number;
  dewGuardDeltaC: number;
}

function M5DirectControlsDeck({
  cooling,
  fanPolicy,
  busy,
  onFanMode,
  onCoolerMode,
}: {
  cooling: ModelNodeSnapshot["cooling"];
  fanPolicy: string;
  busy: string;
  onFanMode: (mode: "auto" | "boost" | "max") => void;
  onCoolerMode: (mode: "conservative" | "strong" | "const") => void;
}) {
  const fan = cooling?.internalFan;
  const f0 = fan?.fans?.[0];
  const f1 = fan?.fans?.[1];

  return (
    <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2">
      {/* M5 Internal SMC Dual Fans + Direct Controls */}
      <div className="flex flex-col justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 px-3.5 py-2.5">
        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
          <div className="flex items-center gap-2">
            <span className="font-medium text-[var(--u5-ink)]">{tr("本机双风扇 (SMC)")}</span>
            <span className="u5-mono text-[var(--u5-ink-3)]">
              {f0 ? `${f0.rpm}` : "—"} / {f1 ? `${f1.rpm}` : "—"} RPM
            </span>
          </div>
          <span className="u5-mono u5-badge bg-[var(--u5-surface)] text-[var(--u5-ink-2)]">
            {fan?.available ? fanPolicy.toUpperCase() : tr("未就绪")}
          </span>
        </div>
        <div className="flex items-center gap-1.5">
          {(
            [
              { k: "auto", label: tr("自动") },
              { k: "boost", label: tr("增压") },
              { k: "max", label: tr("满速") },
            ] as const
          ).map((opt) => (
            <button
              key={opt.k}
              type="button"
              disabled={Boolean(busy) || !fan?.available}
              onClick={() => onFanMode(opt.k)}
              className={`u5-tactile flex-1 rounded-[var(--u5-r-xs)] border px-2 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors disabled:opacity-50 ${
                fanPolicy === opt.k
                  ? "border-[var(--u5-blue)] bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                  : "border-[var(--u5-hairline)] bg-[var(--u5-surface)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
              }`}
            >
              {opt.label}
            </button>
          ))}
        </div>
      </div>

      {/* Bottom Liquid Cooler + Direct Controls */}
      <div className="flex flex-col justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 px-3.5 py-2.5">
        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
          <div className="flex min-w-0 items-center gap-2">
            <span className="shrink-0 font-medium text-[var(--u5-ink)]">{tr("底部冰暴龙王水冷")}</span>
            <span className="u5-mono truncate text-[var(--u5-ink-3)]">
              {cooling?.connected ? cooling.presetLabel || cooling.modeTitle || tr("联控正常") : tr("BLE 断开")}
            </span>
          </div>
          <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
            {cooling?.connected ? `${cooling.fanPct ?? 0}% / ${cooling.pumpPct ?? 0}% / ${cooling.powerPct ?? 0}%` : tr("未连接")}
          </span>
        </div>
        <div className="flex items-center gap-1.5">
          {(
            [
              { k: "conservative", label: tr("保守") },
              { k: "strong", label: tr("强劲") },
              { k: "const", label: tr("常温") },
            ] as const
          ).map((opt) => {
            const active =
              cooling?.preset === opt.k ||
              (opt.k === "conservative" && cooling?.preset === "3stage-conservative") ||
              (opt.k === "strong" && cooling?.preset === "3stage-strong");
            return (
              <button
                key={opt.k}
                type="button"
                disabled={Boolean(busy) || !cooling?.connected}
                onClick={() => onCoolerMode(opt.k)}
                className={`u5-tactile flex-1 rounded-[var(--u5-r-xs)] border px-2 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors disabled:opacity-50 ${
                  active
                    ? "border-[var(--u5-blue)] bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                    : "border-[var(--u5-hairline)] bg-[var(--u5-surface)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {opt.label}
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}

function M5CoolingThresholdEditor({
  draft,
  busy,
  onChange,
  onSave,
}: {
  draft: M5CoolingThresholds;
  busy: string;
  onChange: (updater: (prev: M5CoolingThresholds) => M5CoolingThresholds) => void;
  onSave: () => void;
}) {
  return (
    <div className="flex flex-wrap items-end gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3 text-[length:var(--u5-fs-xs)]">
      {(
        [
          { key: "boostTempC", label: tr("协同增压 (°C)"), min: 52, max: 90, step: 1 },
          { key: "maxTempC", label: tr("极限双冷 (°C)"), min: 60, max: 96, step: 1 },
          { key: "cooldownTempC", label: tr("回落温度 (°C)"), min: 38, max: 80, step: 1 },
          { key: "boostLoad1", label: tr("负载阈值 (Load1)"), min: 2, max: 32, step: 0.5 },
          { key: "dewGuardDeltaC", label: tr("防结露红线 (Δ°C)"), min: 4, max: 12, step: 0.5 },
        ] as const
      ).map((f) => (
        <label key={f.key} className="flex flex-col gap-1 text-[var(--u5-ink-2)]">
          <span>{f.label}</span>
          <input
            type="number"
            min={f.min}
            max={f.max}
            step={f.step}
            value={draft[f.key]}
            onChange={(e) => onChange((prev) => ({ ...prev, [f.key]: Number(e.target.value) || prev[f.key] }))}
            className="u5-mono h-[28px] w-[82px] rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 text-[var(--u5-ink)]"
          />
        </label>
      ))}
      <button
        type="button"
        disabled={Boolean(busy)}
        onClick={onSave}
        className="u5-btn u5-btn-primary h-[28px] px-3 text-[length:var(--u5-fs-xs)]"
      >
        {busy === "save" ? tr("保存中…") : tr("保存策略")}
      </button>
    </div>
  );
}

export function M5DualCoolingCard({
  m5,
  busy,
  feedback,
  onRefresh,
  onSynergy,
  onFanMode,
  onCoolerMode,
  onToggleAuto,
  onToggleFanLink,
  onSaveThresholds,
}: {
  m5: ModelNodeSnapshot;
  busy: string;
  feedback: string;
  onRefresh: () => void;
  onSynergy: (preset: "eco" | "boost" | "max" | "auto") => void;
  onFanMode: (mode: "auto" | "boost" | "max") => void;
  onCoolerMode: (mode: "conservative" | "strong" | "const") => void;
  onToggleAuto: (enabled: boolean) => void;
  onToggleFanLink: (enabled: boolean) => void;
  onSaveThresholds: (t: M5CoolingThresholds) => void;
}) {
  const cooling = m5.cooling;
  const auto = cooling?.auto;
  const pol = auto?.policy;
  const fan = cooling?.internalFan;
  const [showTuning, setShowTuning] = useState(false);
  const [draft, setDraft] = useState<M5CoolingThresholds>({
    boostTempC: pol?.boostTempC ?? 65,
    maxTempC: pol?.maxTempC ?? 78,
    cooldownTempC: pol?.cooldownTempC ?? 54,
    boostLoad1: pol?.boostLoad1 ?? 8,
    dewGuardDeltaC: pol?.dewGuardDeltaC ?? 7,
  });

  const badge = autoStateBadge(auto);
  const fanChannels = fan?.fans ?? [];
  const f0 = fanChannels[0];
  const f1 = fanChannels[1];
  const fanPolicy = (fan?.policy || "auto").toLowerCase();
  const fanLinkOn = pol?.fanLinkEnabled !== false;
  const peakChipC = Math.max(
    cooling?.cpuHottestC ?? 0,
    cooling?.gpuHottestC ?? 0,
    cooling?.cpuTempC ?? 0,
    fan?.cpuMaxC ?? 0,
  );
  const cpuReadout = cooling?.cpuTempC
    ? `${cooling.cpuTempC.toFixed(0)}°`
    : fan?.cpuAvgC
      ? `${fan.cpuAvgC.toFixed(0)}°`
      : "—";
  const gpuReadout = cooling?.gpuTempC ? `${cooling.gpuTempC.toFixed(0)}°` : "—";
  const needPerm =
    Boolean(auto?.accessibilityRequired) ||
    feedback.includes("-25211") ||
    feedback.includes("辅助功能");

  const openTuning = () => {
    if (!showTuning && pol) {
      setDraft({
        boostTempC: pol.boostTempC ?? 65,
        maxTempC: pol.maxTempC ?? 78,
        cooldownTempC: pol.cooldownTempC ?? 54,
        boostLoad1: pol.boostLoad1 ?? 8,
        dewGuardDeltaC: pol.dewGuardDeltaC ?? 7,
      });
    }
    setShowTuning((v) => !v);
  };

  return (
    <InstrumentPanel
      title={tr("M5 Max 温控与双冷协同驾驶舱")}
      tone={cooling?.connected || fan?.available ? "ok" : "warn"}
      badge={badge.label}
      badgeTone={badge.tone}
      actions={
        <>
          <button
            type="button"
            disabled={Boolean(busy)}
            onClick={() => onToggleAuto(!(auto?.enabled ?? true))}
            className={`u5-tactile h-[28px] rounded-[var(--u5-r-xs)] border px-2.5 text-[length:var(--u5-fs-xs)] font-medium transition-colors disabled:opacity-50 ${
              auto?.enabled ?? true
                ? "border-[var(--u5-ok)]/40 bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : "border-[var(--u5-hairline)] bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
            }`}
          >
            {(auto?.enabled ?? true) ? tr("双冷自动：开") : tr("双冷自动：关")}
          </button>
          <button
            type="button"
            disabled={Boolean(busy)}
            onClick={() => onToggleFanLink(!fanLinkOn)}
            className={`u5-tactile h-[28px] rounded-[var(--u5-r-xs)] border px-2.5 text-[length:var(--u5-fs-xs)] font-medium transition-colors disabled:opacity-50 ${
              fanLinkOn
                ? "border-[var(--u5-blue)]/40 bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                : "border-[var(--u5-hairline)] bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
            }`}
          >
            {fanLinkOn ? tr("内风扇联动：开") : tr("内风扇联动：关")}
          </button>
          <button
            type="button"
            onClick={openTuning}
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            {showTuning ? tr("收起阈值") : tr("联动阈值")}
          </button>
          <button
            type="button"
            onClick={onRefresh}
            className="u5-btn u5-btn-secondary h-[28px] w-[28px] p-0"
            title={tr("立即刷新 M5 遥测")}
          >
            <RefreshCw className="h-3.5 w-3.5" />
          </button>
        </>
      }
    >
      {/* 4 Precision SVG Gauges */}
      <div className="grid grid-cols-2 gap-2.5 lg:grid-cols-4">
        <PrecisionGauge
          label={tr("CPU / GPU 峰值温度")}
          value={peakChipC}
          max={100}
          unit="°C"
          displayValue={peakChipC > 0 ? peakChipC.toFixed(1) : "—"}
          warnAt={pol?.boostTempC ?? 65}
          badAt={pol?.maxTempC ?? 78}
          tone={peakChipC > 0 ? undefined : "offline"}
          sublabel={`CPU ${cpuReadout} / GPU ${gpuReadout} · Load ${(m5.cpuLoad1 ?? 0).toFixed(2)}`}
        />
        <PrecisionGauge
          label={tr("左风扇 F0 (SMC)")}
          value={f0?.rpm ?? 0}
          max={7826}
          unit="RPM"
          displayValue={f0 ? String(f0.rpm) : "—"}
          warnAt={5200}
          badAt={6800}
          tone={f0 ? undefined : "offline"}
          sublabel={
            fan?.available
              ? `${fanPolicy.toUpperCase()} · ${Math.round(((f0?.rpm ?? 0) / 7826) * 100)}%`
              : tr("SMC 未就绪")
          }
        />
        <PrecisionGauge
          label={tr("右风扇 F1 (SMC)")}
          value={f1?.rpm ?? 0}
          max={7826}
          unit="RPM"
          displayValue={f1 ? String(f1.rpm) : "—"}
          warnAt={5200}
          badAt={6800}
          tone={f1 ? undefined : "offline"}
          sublabel={
            fan?.batteryTempC
              ? `${tr("电池")} ${fan.batteryTempC.toFixed(1)}°C · ${Math.round(((f1?.rpm ?? 0) / 7826) * 100)}%`
              : `${Math.round(((f1?.rpm ?? 0) / 7826) * 100)}%`
          }
        />
        <PrecisionGauge
          label={tr("冷板露点差 ΔT")}
          value={cooling?.dewDeltaC ?? 0}
          max={10}
          unit="°C"
          displayValue={typeof cooling?.dewDeltaC === "number" ? cooling.dewDeltaC.toFixed(1) : "—"}
          warnAt={6}
          badAt={pol?.dewGuardDeltaC ?? 7}
          tone={typeof cooling?.dewDeltaC === "number" ? undefined : "offline"}
          sublabel={`${tr("冷板")} ${cooling?.leftPlateC?.toFixed(0) ?? "—"}/${cooling?.rightPlateC?.toFixed(0) ?? "—"}°C · ${tr("水")} ${cooling?.waterTempC?.toFixed(0) ?? "—"}°C · ${tr("室")} ${cooling?.envTempC?.toFixed(0) ?? "—"}°C`}
        />
      </div>

      {/* Direct Fan & Liquid Cooler Controls */}
      <M5DirectControlsDeck
        cooling={cooling}
        fanPolicy={fanPolicy}
        busy={busy}
        onFanMode={onFanMode}
        onCoolerMode={onCoolerMode}
      />

      {/* One-Click Dual-Cooling Synergy Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 px-3 py-2 text-[length:var(--u5-fs-xs)]">
        <div className="min-w-0 flex-1 text-[var(--u5-ink-2)]">
          <span className="font-medium text-[var(--u5-ink)]">{tr("双冷协同判定：")}</span>
          <span>{auto?.reason || tr("等待下一轮 15s 采样…")}</span>
          {pol && (
            <span className="u5-mono ml-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              ({tr("增压")} ≥{pol.boostTempC}°C · {tr("极限")} ≥{pol.maxTempC ?? 78}°C · {tr("回落")} ≤{pol.cooldownTempC}°C · Δ{pol.dewGuardDeltaC}°C)
            </span>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {(
            [
              { k: "eco", label: tr("静音巡航") },
              { k: "boost", label: tr("协同增压") },
              { k: "max", label: tr("极限双冷 MAX") },
              { k: "auto", label: tr("恢复自动") },
            ] as const
          ).map((item) => (
            <button
              key={item.k}
              type="button"
              disabled={Boolean(busy)}
              onClick={() => onSynergy(item.k)}
              className={`u5-tactile rounded-[var(--u5-r-xs)] border px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors disabled:opacity-50 ${
                item.k === "max"
                  ? "border-[var(--u5-bad)]/40 bg-[var(--u5-bad-soft)]/60 text-[var(--u5-bad)] hover:bg-[var(--u5-bad-soft)]"
                  : item.k === "boost"
                    ? "border-[var(--u5-blue)]/40 bg-[var(--u5-blue-soft)]/60 text-[var(--u5-blue)] hover:bg-[var(--u5-blue-soft)]"
                    : "border-[var(--u5-hairline)] bg-[var(--u5-surface)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
              }`}
            >
              {busy === `synergy:${item.k}` ? tr("切换中…") : item.label}
            </button>
          ))}
        </div>
      </div>

      {/* Threshold Editor */}
      {showTuning && (
        <M5CoolingThresholdEditor
          draft={draft}
          busy={busy}
          onChange={setDraft}
          onSave={() => {
            onSaveThresholds(draft);
            setShowTuning(false);
          }}
        />
      )}

      {needPerm && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-warn)]/35 bg-[var(--u5-warn-soft)]/50 px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
          <span className="font-semibold">{tr("一次性授权提示：")}</span>
          {tr("本机双风扇已通过 root 守护进程免密接管；若需后台自动点击切换水冷窗口，请在 M5「系统设置 → 隐私与安全性 → 辅助功能」勾选 ")}
          <code className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-1 py-0.5">~/bin/homelab-spoke</code>
          {tr("、")}
          <code className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-1 py-0.5">/usr/bin/osascript</code>
          {tr(" 与 ")}
          <code className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-1 py-0.5">/usr/bin/python3</code>
          {tr("。")}
        </div>
      )}

      {feedback && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-blue)]/25 bg-[var(--u5-blue-soft)]/40 px-3 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
          {feedback}
        </div>
      )}

      {/* Recent Dual-Cooling Transition Log */}
      <CoolingTransitionLog events={auto?.recentEvents ?? []} />
    </InstrumentPanel>
  );
}
