import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import type {
  ModelNodeCoolingAuto,
  ModelNodeSnapshot,
} from "../../engine/api/controlPlaneApi";

function autoStateBadge(auto?: ModelNodeCoolingAuto): { label: string; cls: string } {
  if (!auto) return { label: tr("遥测同步中"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
  switch (auto.state) {
    case "max_cooling":
      return { label: tr("极限双冷 · 全速排热"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
    case "load_boost":
      return { label: tr("双冷协同 · 强劲增压"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
    case "dew_guard":
      return { label: tr("防结露保护 · 内风扇护航"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    case "manual_hold":
      return {
        label: tr("手动锁定 ({0}m)", Math.max(1, Math.ceil((auto.manualHoldRemainingSec ?? 0) / 60))),
        cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]",
      };
    case "permission_needed":
      return { label: tr("水冷待授权限 · 内风扇可用"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    case "disabled":
      return { label: tr("双冷自动联动已暂停"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
    case "disconnected":
      return { label: tr("水冷断开 · 内风扇护航"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    default:
      return { label: tr("双冷静音巡航"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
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
    <div className="flex flex-col gap-1 border-t border-[var(--u5-hairline)] pt-2.5 text-[11px]">
      <div className="flex items-center justify-between text-[var(--u5-ink-3)]">
        <span className="font-medium text-[var(--u5-ink-2)]">{tr("最近双冷切档流水")}</span>
        <span className="u5-mono">{events.length} {tr("条")}</span>
      </div>
      {events.slice(0, 4).map((ev, idx) => (
        <div key={`${ev.ts}-${idx}`} className="flex items-center justify-between gap-2">
          <span className="min-w-0 truncate text-[var(--u5-ink-2)]">
            <span className="u5-mono mr-1.5 text-[var(--u5-ink-3)]">{fmtShortTime(ev.ts)}</span>
            <span className="mr-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-1 text-[11px]">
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
    <section className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span
            className={`h-2 w-2 rounded-full ${
              cooling?.connected || fan?.available ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]"
            }`}
          />
          <h2 className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
            {tr("M5 Max 温控与双冷协同驾驶舱")}
          </h2>
          <span className={`u5-badge ${badge.cls}`}>{badge.label}</span>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            disabled={Boolean(busy)}
            onClick={() => onToggleAuto(!(auto?.enabled ?? true))}
            className={`h-[28px] rounded-[var(--u5-r-xs)] border px-2.5 text-[11px] font-medium transition-colors disabled:opacity-50 ${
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
            className={`h-[28px] rounded-[var(--u5-r-xs)] border px-2.5 text-[11px] font-medium transition-colors disabled:opacity-50 ${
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
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[11px]"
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
        </div>
      </div>

      {/* 4 Hardware Thermal & Dual-Cooling Cards */}
      <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 p-3">
          <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("芯片核心温度 (CPU / GPU)")}</div>
          <div className="u5-mono mt-1 flex items-baseline gap-1.5 text-[18px] font-semibold text-[var(--u5-ink)]">
            <span>{cooling?.cpuTempC ? `${cooling.cpuTempC.toFixed(1)}°C` : fan?.cpuAvgC ? `${fan.cpuAvgC.toFixed(1)}°C` : "—"}</span>
            <span className="text-[12px] font-normal text-[var(--u5-ink-3)]">
              / {cooling?.gpuTempC ? `${cooling.gpuTempC.toFixed(1)}°C` : "—"}
            </span>
          </div>
          <div className="u5-mono mt-1 text-[11px] text-[var(--u5-ink-3)]">
            {tr("峰值")} {peakChipC > 0 ? `${peakChipC.toFixed(1)}°C` : "—"} · {tr("电池")}{" "}
            {fan?.batteryTempC ? `${fan.batteryTempC.toFixed(1)}°C` : "—"} · Load {(m5.cpuLoad1 ?? 0).toFixed(2)}
          </div>
        </div>

        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 p-3">
          <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("底部玄冰冷板 / 水温 / 露点差")}</div>
          <div className="u5-mono mt-1 flex items-baseline gap-1.5 text-[18px] font-semibold text-[var(--u5-ink)]">
            <span>
              {cooling?.leftPlateC?.toFixed(0) ?? "—"}/{cooling?.rightPlateC?.toFixed(0) ?? "—"}°C
            </span>
            <span
              className={`text-[12px] font-medium ${
                (cooling?.dewDeltaC ?? 0) >= (pol?.dewGuardDeltaC ?? 7)
                  ? "text-[var(--u5-warn)]"
                  : "text-[var(--u5-ok)]"
              }`}
            >
              Δ{(cooling?.dewDeltaC ?? 0).toFixed(1)}°C
            </span>
          </div>
          <div className="u5-mono mt-1 text-[11px] text-[var(--u5-ink-3)]">
            {tr("水温")} {cooling?.waterTempC?.toFixed(0) ?? "—"}°C · {tr("室温")}{" "}
            {cooling?.envTempC?.toFixed(0) ?? "—"}°C
          </div>
        </div>

        {/* M5 Internal SMC Dual Fans + Direct Controls */}
        <div className="flex flex-col justify-between rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 p-3">
          <div>
            <div className="flex items-center justify-between text-[11px] text-[var(--u5-ink-3)]">
              <span>{tr("本机双风扇 (SMC)")}</span>
              <span className="u5-mono text-[var(--u5-ink-2)]">
                {fan?.available ? fanPolicy.toUpperCase() : tr("未就绪")}
              </span>
            </div>
            <div className="u5-mono mt-1 text-[15px] font-semibold text-[var(--u5-ink)]">
              {f0 ? `${f0.rpm}` : "—"} / {f1 ? `${f1.rpm}` : "—"} <span className="text-[11px] font-normal text-[var(--u5-ink-3)]">RPM</span>
            </div>
          </div>
          <div className="mt-2 flex items-center gap-1">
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
                className={`flex-1 rounded-[var(--u5-r-xs)] border px-1.5 py-0.5 text-[11px] font-medium transition-colors disabled:opacity-50 ${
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
        <div className="flex flex-col justify-between rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 p-3">
          <div>
            <div className="flex items-center justify-between text-[11px] text-[var(--u5-ink-3)]">
              <span>{tr("底部冰暴龙王水冷")}</span>
              <span className="u5-mono text-[var(--u5-ink-2)]">
                {cooling?.connected ? `${cooling.fanPct ?? 0}% / ${cooling.pumpPct ?? 0}% / ${cooling.powerPct ?? 0}%` : tr("未连接")}
              </span>
            </div>
            <div className="u5-mono mt-1 truncate text-[14px] font-semibold text-[var(--u5-ink)]">
              {cooling?.connected ? cooling.presetLabel || cooling.modeTitle || tr("联控正常") : tr("BLE 断开")}
            </div>
          </div>
          <div className="mt-2 flex items-center gap-1">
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
                  className={`flex-1 rounded-[var(--u5-r-xs)] border px-1.5 py-0.5 text-[11px] font-medium transition-colors disabled:opacity-50 ${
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

      {/* One-Click Dual-Cooling Synergy Bar */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 px-3 py-2 text-[length:var(--u5-fs-xs)]">
        <div className="min-w-0 flex-1 text-[var(--u5-ink-2)]">
          <span className="font-medium text-[var(--u5-ink)]">{tr("双冷协同判定：")}</span>
          <span>{auto?.reason || tr("等待下一轮 15s 采样…")}</span>
          {pol && (
            <span className="u5-mono ml-2 text-[11px] text-[var(--u5-ink-3)]">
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
              className={`rounded-[var(--u5-r-xs)] border px-2.5 py-1 text-[11px] font-medium transition-colors disabled:opacity-50 ${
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
        <div className="flex flex-wrap items-end gap-3 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3 text-[11px]">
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
                onChange={(e) => setDraft((prev) => ({ ...prev, [f.key]: Number(e.target.value) || prev[f.key] }))}
                className="u5-mono h-[28px] w-[82px] rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 text-[var(--u5-ink)]"
              />
            </label>
          ))}
          <button
            type="button"
            disabled={Boolean(busy)}
            onClick={() => {
              onSaveThresholds(draft);
              setShowTuning(false);
            }}
            className="u5-btn u5-btn-primary h-[28px] px-3 text-[11px]"
          >
            {busy === "save" ? tr("保存中…") : tr("保存策略")}
          </button>
        </div>
      )}

      {needPerm && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-warn)]/35 bg-[var(--u5-warn-soft)]/50 px-3 py-2 text-[11px] text-[var(--u5-ink)]">
          <span className="font-semibold">{tr("一次性授权提示：")}</span>
          {tr("本机双风扇已通过 root 守护进程免密接管；若需后台自动点击切换水冷窗口，请在 M5「系统设置 → 隐私与安全性 → 辅助功能」勾选 ")}
          <code className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-1 py-0.5">/Users/leo/bin/homelab-spoke</code>
          {tr(" 与 ")}
          <code className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-1 py-0.5">/usr/bin/python3</code>
          {tr("。")}
        </div>
      )}

      {feedback && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-blue)]/25 bg-[var(--u5-blue-soft)]/40 px-3 py-1.5 text-[11px] text-[var(--u5-ink)]">
          {feedback}
        </div>
      )}

      {/* Recent Dual-Cooling Transition Log */}
      <CoolingTransitionLog events={auto?.recentEvents ?? []} />
    </section>
  );
}
