import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import {
  InstrumentPanel,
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
      return { label: tr("双冷协同 · 强劲增压"), tone: "warn" };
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
      return { label: tr("双冷静音巡航"), tone: "default" };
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

export interface M5CoolingThresholds {
  boostTempC: number;
  maxTempC: number;
  cooldownTempC: number;
  boostLoad1: number;
  dewGuardDeltaC: number;
}

function M5CoolingManualDrawer({
  cooling,
  fanPolicy,
  busy,
  autoReason,
  onFanMode,
  onCoolerMode,
}: {
  cooling: ModelNodeSnapshot["cooling"];
  fanPolicy: string;
  busy: string;
  autoReason?: string;
  onFanMode: (mode: "auto" | "boost" | "max") => void;
  onCoolerMode: (mode: "conservative" | "strong" | "const") => void;
}) {
  const fan = cooling?.internalFan;
  return (
    <div className="grid grid-cols-1 gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3.5 md:grid-cols-2">
      <div className="flex flex-col gap-2">
        <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
          <span className="font-medium text-[var(--u5-ink)]">{tr("本机双风扇 (SMC)")}</span>
          <span className="u5-mono text-[var(--u5-ink-3)]">{fan?.available ? fanPolicy.toUpperCase() : tr("未就绪")}</span>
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
              className={`flex-1 rounded-[var(--u5-r-xs)] border px-2 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors disabled:opacity-50 ${
                fanPolicy === opt.k
                  ? "border-[var(--u5-ink)] bg-[var(--u5-ink)] text-[var(--u5-canvas)]"
                  : "border-[var(--u5-border)] bg-[var(--u5-surface)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
              }`}
            >
              {opt.label}
            </button>
          ))}
        </div>
      </div>

      <div className="flex flex-col gap-2">
        <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)]">
          <span className="font-medium text-[var(--u5-ink)]">{tr("底部冰暴水冷")}</span>
          <span className="u5-mono text-[var(--u5-ink-3)]">
            {cooling?.connected ? cooling.presetLabel || tr("联控正常") : tr("BLE 断开")}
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
                className={`flex-1 rounded-[var(--u5-r-xs)] border px-2 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors disabled:opacity-50 ${
                  active
                    ? "border-[var(--u5-ink)] bg-[var(--u5-ink)] text-[var(--u5-canvas)]"
                    : "border-[var(--u5-border)] bg-[var(--u5-surface)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {opt.label}
              </button>
            );
          })}
        </div>
      </div>

      <div className="col-span-full border-t border-[var(--u5-hairline)] pt-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        {tr("当前判定：")}
        <span className="text-[var(--u5-ink-2)]">{autoReason || tr("等待下一轮 15s 采样…")}</span>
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
    <div className="flex flex-wrap items-end gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3 text-[length:var(--u5-fs-xs)]">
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
            className="u5-mono h-[28px] w-[82px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2 text-[var(--u5-ink)]"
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
  const [drawerTab, setDrawerTab] = useState<"none" | "manual" | "log" | "tuning">("none");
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
  const autoOn = auto?.enabled ?? true;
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
  const events = auto?.recentEvents ?? [];
  const needPerm =
    Boolean(auto?.accessibilityRequired) ||
    feedback.includes("-25211") ||
    feedback.includes("辅助功能");

  const toggleDrawer = (target: "manual" | "log" | "tuning") => {
    if (target === "tuning" && drawerTab !== "tuning" && pol) {
      setDraft({
        boostTempC: pol.boostTempC ?? 65,
        maxTempC: pol.maxTempC ?? 78,
        cooldownTempC: pol.cooldownTempC ?? 54,
        boostLoad1: pol.boostLoad1 ?? 8,
        dewGuardDeltaC: pol.dewGuardDeltaC ?? 7,
      });
    }
    setDrawerTab((prev) => (prev === target ? "none" : target));
  };

  const maxFanRpm = Math.max(f0?.rpm ?? 0, f1?.rpm ?? 0);

  return (
    <InstrumentPanel
      title={tr("双冷协同温控")}
      tone={badge.tone === "warn" || badge.tone === "bad" ? badge.tone : undefined}
      badge={badge.label}
      badgeTone={badge.tone}
      actions={
        <>
          <button
            type="button"
            disabled={Boolean(busy)}
            onClick={() => onToggleAuto(!autoOn)}
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            <span className={`h-1.5 w-1.5 rounded-full ${autoOn ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"}`} />
            <span>{autoOn ? tr("双冷自动") : tr("自动暂停")}</span>
          </button>
          <button
            type="button"
            disabled={Boolean(busy)}
            onClick={() => onToggleFanLink(!fanLinkOn)}
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            <span className={`h-1.5 w-1.5 rounded-full ${fanLinkOn ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"}`} />
            <span>{tr("内风扇联动")}</span>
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
      {/* Unified 4-Column Hairline Telemetry Strip (Replaces 4 bulky boxed gauges) */}
      <div className="grid grid-cols-2 gap-y-4 divide-[var(--u5-hairline)] sm:grid-cols-4 sm:divide-x">
        <div className="flex min-w-0 flex-col gap-1 sm:pr-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("芯片峰值温度")}</span>
          <div className="u5-mono flex items-baseline gap-1">
            <span
              className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${
                peakChipC >= (pol?.maxTempC ?? 78)
                  ? "text-[var(--u5-bad)]"
                  : peakChipC >= (pol?.boostTempC ?? 65)
                    ? "text-[var(--u5-warn)]"
                    : "text-[var(--u5-ink)]"
              }`}
            >
              {peakChipC > 0 ? peakChipC.toFixed(1) : "—"}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">°C</span>
          </div>
          <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            CPU {cpuReadout} · GPU {gpuReadout} · Load {(m5.cpuLoad1 ?? 0).toFixed(2)}
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-1 sm:px-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("本机双风扇 (SMC)")}</span>
          <div className="u5-mono flex items-baseline gap-1">
            <span
              className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${
                maxFanRpm >= 6800
                  ? "text-[var(--u5-bad)]"
                  : maxFanRpm >= 5200
                    ? "text-[var(--u5-warn)]"
                    : "text-[var(--u5-ink)]"
              }`}
            >
              {f0 ? `${f0.rpm}` : "—"}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              / {f1 ? `${f1.rpm}` : "—"} RPM
            </span>
          </div>
          <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {fan?.available
              ? `${fanPolicy.toUpperCase()} · ${Math.round((maxFanRpm / 7826) * 100)}%${fan.batteryTempC ? ` · ${tr("电池")} ${fan.batteryTempC.toFixed(1)}°C` : ""}`
              : tr("SMC 未就绪")}
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-1 sm:px-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("底部冰暴水冷")}</span>
          <div className="u5-mono flex items-baseline gap-1.5">
            <span className="text-[24px] font-semibold leading-none tracking-[-0.03em] text-[var(--u5-ink)]">
              {cooling?.connected ? `${cooling.fanPct ?? 0}%` : "—"}
            </span>
            {cooling?.connected && (
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("泵")} {cooling.pumpPct ?? 0}% · {tr("制冷")} {cooling.powerPct ?? 0}%
              </span>
            )}
          </div>
          <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {cooling?.connected ? cooling.presetLabel || cooling.modeTitle || tr("联控正常") : tr("BLE 断开")}
          </span>
        </div>

        <div className="flex min-w-0 flex-col gap-1 sm:pl-5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("冷板露点差 ΔT")}</span>
          <div className="u5-mono flex items-baseline gap-1">
            <span
              className={`text-[24px] font-semibold leading-none tracking-[-0.03em] ${
                typeof cooling?.dewDeltaC === "number" && cooling.dewDeltaC >= (pol?.dewGuardDeltaC ?? 7)
                  ? "text-[var(--u5-bad)]"
                  : typeof cooling?.dewDeltaC === "number" && cooling.dewDeltaC >= 6
                    ? "text-[var(--u5-warn)]"
                    : "text-[var(--u5-ink)]"
              }`}
            >
              {typeof cooling?.dewDeltaC === "number" ? cooling.dewDeltaC.toFixed(1) : "—"}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">°C</span>
          </div>
          <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("冷板")} {cooling?.leftPlateC?.toFixed(0) ?? "—"}/{cooling?.rightPlateC?.toFixed(0) ?? "—"}° · {tr("水")} {cooling?.waterTempC?.toFixed(0) ?? "—"}° · {tr("室")} {cooling?.envTempC?.toFixed(0) ?? "—"}°
          </span>
        </div>
      </div>

      {/* Unified Synergy Control Row + Nested Drawer Triggers */}
      <div className="flex flex-wrap items-center justify-between gap-3 pt-1 text-[length:var(--u5-fs-xs)]">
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
              className={`u5-btn h-[26px] px-2.5 text-[length:var(--u5-fs-xs)] ${
                item.k === "max"
                  ? "u5-btn-secondary hover:border-[var(--u5-bad)]/40 hover:text-[var(--u5-bad)]"
                  : "u5-btn-secondary"
              }`}
            >
              {busy === `synergy:${item.k}` ? tr("切换中…") : item.label}
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-3 text-[var(--u5-ink-3)]">
          <button
            type="button"
            onClick={() => toggleDrawer("manual")}
            className={`font-medium transition-colors hover:text-[var(--u5-ink)] ${drawerTab === "manual" ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"}`}
          >
            {drawerTab === "manual" ? "▾ " : "▸ "}
            {tr("独立调速")}
          </button>
          <button
            type="button"
            onClick={() => toggleDrawer("tuning")}
            className={`font-medium transition-colors hover:text-[var(--u5-ink)] ${drawerTab === "tuning" ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"}`}
          >
            {drawerTab === "tuning" ? "▾ " : "▸ "}
            {tr("联动阈值")}
          </button>
          {events.length > 0 && (
            <button
              type="button"
              onClick={() => toggleDrawer("log")}
              className={`font-medium transition-colors hover:text-[var(--u5-ink)] ${drawerTab === "log" ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"}`}
            >
              {drawerTab === "log" ? "▾ " : "▸ "}
              {tr("切档流水 ({0})", events.length)}
            </button>
          )}
        </div>
      </div>

      {/* Nested Drawer: Manual Per-Device Controls */}
      {drawerTab === "manual" && (
        <M5CoolingManualDrawer
          cooling={cooling}
          fanPolicy={fanPolicy}
          busy={busy}
          autoReason={auto?.reason}
          onFanMode={onFanMode}
          onCoolerMode={onCoolerMode}
        />
      )}

      {/* Nested Drawer: Thresholds */}
      {drawerTab === "tuning" && (
        <M5CoolingThresholdEditor
          draft={draft}
          busy={busy}
          onChange={setDraft}
          onSave={() => {
            onSaveThresholds(draft);
            setDrawerTab("none");
          }}
        />
      )}

      {/* Nested Drawer: Transition Log */}
      {drawerTab === "log" && events.length > 0 && (
        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)]">
          {events.slice(0, 8).map((ev, idx) => (
            <div key={`${ev.ts}-${idx}`} className="flex items-center justify-between gap-2">
              <span className="min-w-0 truncate text-[var(--u5-ink-2)]">
                <span className="u5-mono mr-2 text-[var(--u5-ink-3)]">{fmtShortTime(ev.ts)}</span>
                <span className="mr-1.5 text-[var(--u5-ink-3)]">[{ev.source === "auto" ? tr("自动") : tr("手动")}]</span>
                {ev.label || ev.toMode} · {ev.reason || (ev.ok ? tr("已确认") : ev.error)}
              </span>
              <span className={`u5-mono shrink-0 ${ev.ok ? "text-[var(--u5-ink-3)]" : "text-[var(--u5-warn)]"}`}>
                {ev.ok ? "OK" : tr("待授权")}
              </span>
            </div>
          ))}
        </div>
      )}

      {needPerm && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-warn)]/30 bg-[var(--u5-warn-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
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
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-subtle)] px-3 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
          {feedback}
        </div>
      )}
    </InstrumentPanel>
  );
}
