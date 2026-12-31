import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import {
  fetchManagedModels,
  runModelAction,
  type ModelNodeCoolingAuto,
  type ModelNodeSnapshot,
} from "../../engine/api/controlPlaneApi";

function autoStateBadge(auto?: ModelNodeCoolingAuto): { label: string; cls: string } {
  if (!auto) return { label: tr("遥测同步中"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
  switch (auto.state) {
    case "load_boost":
      return { label: tr("强劲增压 · 负载联动中"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
    case "dew_guard":
      return { label: tr("防结露硬保护接管"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    case "manual_hold":
      return {
        label: tr("手动锁定 ({0}m)", Math.max(1, Math.ceil((auto.manualHoldRemainingSec ?? 0) / 60))),
        cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]",
      };
    case "permission_needed":
      return { label: tr("待授辅助功能权限"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    case "disabled":
      return { label: tr("自动联动已暂停"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
    case "disconnected":
      return { label: tr("水冷 BLE 未连接"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    default:
      return { label: tr("节能巡航 · 自动护航"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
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

export function M5WorkstationCockpit() {
  const [m5, setM5] = useState<ModelNodeSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState("");
  const [feedback, setFeedback] = useState("");
  const [showTuning, setShowTuning] = useState(false);

  const [boostTemp, setBoostTemp] = useState("72");
  const [cooldownTemp, setCooldownTemp] = useState("56");
  const [boostLoad, setBoostLoad] = useState("10");
  const [dewDelta, setDewDelta] = useState("7.0");

  const load = useCallback(async (syncInputs = false) => {
    try {
      const snap = await fetchManagedModels();
      const found = (snap.nodes ?? []).find((n) => n.nodeId.toLowerCase() === "m5") ?? null;
      setM5(found);
      const pol = found?.cooling?.auto?.policy;
      if (syncInputs && pol) {
        setBoostTemp(String(pol.boostTempC));
        setCooldownTemp(String(pol.cooldownTempC));
        setBoostLoad(String(pol.boostLoad1));
        setDewDelta(String(pol.dewGuardDeltaC));
      }
    } catch {
      // Keep previous snapshot on transient network hiccup
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load(true);
    const id = window.setInterval(() => {
      if (document.visibilityState === "visible") void load(false);
    }, 10000);
    return () => window.clearInterval(id);
  }, [load]);

  const handleModeSwitch = useCallback(
    async (mode: "conservative" | "strong" | "const") => {
      setBusy(mode);
      setFeedback("");
      try {
        const res = await runModelAction({ action: "set_cooler_mode", nodeId: "m5", model: mode });
        setFeedback(res.message);
        await load(false);
      } catch (err) {
        setFeedback(err instanceof Error ? err.message : tr("水冷切档失败"));
      } finally {
        setBusy("");
      }
    },
    [load],
  );

  const handleToggleAuto = useCallback(
    async (nextEnabled: boolean) => {
      setBusy("auto");
      setFeedback("");
      try {
        const res = await runModelAction({
          action: "set_cooler_policy",
          nodeId: "m5",
          autoEnabled: nextEnabled,
          clearHold: nextEnabled,
        });
        setFeedback(res.message);
        await load(true);
      } catch (err) {
        setFeedback(err instanceof Error ? err.message : tr("策略更新失败"));
      } finally {
        setBusy("");
      }
    },
    [load],
  );

  const handleSaveThresholds = useCallback(async () => {
    setBusy("save");
    setFeedback("");
    try {
      const res = await runModelAction({
        action: "set_cooler_policy",
        nodeId: "m5",
        boostTempC: Number(boostTemp) || 72,
        cooldownTempC: Number(cooldownTemp) || 56,
        boostLoad1: Number(boostLoad) || 10,
        dewGuardDeltaC: Number(dewDelta) || 7,
      });
      setFeedback(res.message);
      setShowTuning(false);
      await load(true);
    } catch (err) {
      setFeedback(err instanceof Error ? err.message : tr("阈值保存失败"));
    } finally {
      setBusy("");
    }
  }, [boostLoad, boostTemp, cooldownTemp, dewDelta, load]);

  if (loading && !m5) {
    return (
      <section className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        {tr("正在加载 M5 Max 专属硬件与水冷联动驾驶舱…")}
      </section>
    );
  }
  if (!m5) return null;

  const cooling = m5.cooling;
  const auto = cooling?.auto;
  const pol = auto?.policy;
  const badge = autoStateBadge(auto);
  const gb = m5.gpuBudget;
  const totalMem = m5.memoryTotalGb || 128;
  const usedPct = Math.min(100, Math.round((m5.memoryUsedGb / totalMem) * 100));
  const reservedGb = gb?.reservedTotalGb ?? 0;
  const dynamicGb = gb?.activeVramGb ?? 0;
  const reservedPct = Math.min(100, Math.round((reservedGb / totalMem) * 100));
  const dynamicPct = Math.min(Math.max(0, 100 - reservedPct), Math.round((dynamicGb / totalMem) * 100));
  const sysPct = Math.max(0, usedPct - reservedPct - dynamicPct);
  const peakChipC = Math.max(
    cooling?.cpuHottestC ?? 0,
    cooling?.gpuHottestC ?? 0,
    cooling?.cpuTempC ?? 0,
    cooling?.gpuTempC ?? 0,
  );
  const needPerm =
    Boolean(auto?.accessibilityRequired) ||
    feedback.includes("-25211") ||
    feedback.includes("辅助功能");

  return (
    <section className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      {/* Header */}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span
            className={`h-2 w-2 rounded-full ${
              cooling?.connected ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]"
            }`}
          />
          <h2 className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
            {tr("M5 Max 专属驾驶舱 · 负载 × 水冷智能联动")}
          </h2>
          <span className={`u5-badge ${badge.cls}`}>{badge.label}</span>
        </div>
        <div className="flex items-center gap-1.5">
          {auto?.state === "manual_hold" && (
            <button
              type="button"
              disabled={Boolean(busy)}
              onClick={() => void handleToggleAuto(true)}
              className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[11px]"
            >
              {tr("恢复自动联动")}
            </button>
          )}
          <button
            type="button"
            disabled={Boolean(busy)}
            onClick={() => void handleToggleAuto(!(auto?.enabled ?? true))}
            className={`h-[28px] rounded-[var(--u5-r-xs)] border px-2.5 text-[11px] font-medium transition-colors disabled:opacity-50 ${
              auto?.enabled ?? true
                ? "border-[var(--u5-ok)]/40 bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : "border-[var(--u5-hairline)] bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
            }`}
          >
            {busy === "auto"
              ? tr("更新中…")
              : (auto?.enabled ?? true)
                ? tr("自动联动：开")
                : tr("自动联动：关")}
          </button>
          <button
            type="button"
            onClick={() => setShowTuning((v) => !v)}
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[11px]"
          >
            {showTuning ? tr("收起阈值") : tr("联动阈值")}
          </button>
          <button
            type="button"
            onClick={() => void load(false)}
            className="u5-btn u5-btn-secondary h-[28px] w-[28px] p-0"
            title={tr("立即刷新 M5 遥测")}
          >
            <RefreshCw className="h-3.5 w-3.5" />
          </button>
        </div>
      </div>

      {/* 4 Key Hardware Metric Tiles */}
      <div className="grid grid-cols-2 gap-2.5 lg:grid-cols-4">
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 p-3">
          <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("芯片实时温度 (CPU / GPU)")}</div>
          <div className="u5-mono mt-1 flex items-baseline gap-1.5 text-[18px] font-semibold text-[var(--u5-ink)]">
            <span>{cooling?.cpuTempC ? `${cooling.cpuTempC.toFixed(1)}°C` : "—"}</span>
            <span className="text-[12px] font-normal text-[var(--u5-ink-3)]">
              / {cooling?.gpuTempC ? `${cooling.gpuTempC.toFixed(1)}°C` : "—"}
            </span>
          </div>
          <div className="u5-mono mt-1 text-[11px] text-[var(--u5-ink-3)]">
            {tr("峰值")} {peakChipC > 0 ? `${peakChipC.toFixed(1)}°C` : "—"} · Load1{" "}
            {(m5.cpuLoad1 ?? 0).toFixed(2)}
          </div>
        </div>

        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 p-3">
          <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("玄冰冷板 / 水温 / 露点差")}</div>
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

        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 p-3">
          <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("水冷工况与当前档位")}</div>
          <div className="u5-mono mt-1 truncate text-[15px] font-semibold text-[var(--u5-ink)]">
            {cooling?.connected
              ? cooling.presetLabel || cooling.modeTitle || tr("联控正常")
              : tr("BLE 未连接")}
          </div>
          <div className="u5-mono mt-1 text-[11px] text-[var(--u5-ink-3)]">
            {tr("风扇")} {cooling?.fanPct ?? 0}% · {tr("水泵")} {cooling?.pumpPct ?? 0}% ·{" "}
            {tr("制冷")} {cooling?.powerPct ?? 0}%
          </div>
        </div>

        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 p-3">
          <div className="text-[11px] text-[var(--u5-ink-3)]">{tr("统一内存 & GPU 租约")}</div>
          <div className="u5-mono mt-1 flex items-baseline gap-1.5 text-[18px] font-semibold text-[var(--u5-ink)]">
            <span>{m5.memoryUsedGb.toFixed(1)}G</span>
            <span className="text-[12px] font-normal text-[var(--u5-ink-3)]">/ {totalMem.toFixed(0)}G</span>
          </div>
          <div className="mt-1.5 flex h-1.5 overflow-hidden rounded-full bg-[var(--u5-hairline)]">
            {reservedPct > 0 && <div className="bg-[var(--u5-ok)]" style={{ width: `${reservedPct}%` }} />}
            {dynamicPct > 0 && <div className="bg-[var(--u5-warn)]" style={{ width: `${dynamicPct}%` }} />}
            {sysPct > 0 && <div className="bg-[var(--u5-blue)]" style={{ width: `${sysPct}%` }} />}
          </div>
          <div className="u5-mono mt-1 text-[10px] text-[var(--u5-ink-3)]">
            L0 {reservedGb.toFixed(0)}G · {tr("重负载租约")} {gb?.activeHeavy ?? 0}/{gb?.maxConcurrentHeavyJobs ?? 1} ·{" "}
            {tr("模型")} {m5.loadedModels.length}
          </div>
        </div>
      </div>

      {/* Auto-governor status bar + Quick 3-mode switch */}
      <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/40 px-3 py-2 text-[length:var(--u5-fs-xs)]">
        <div className="min-w-0 flex-1 text-[var(--u5-ink-2)]">
          <span className="font-medium text-[var(--u5-ink)]">{tr("联动判定：")}</span>
          <span>{auto?.reason || tr("等待下一轮 15s 负载×温度采样…")}</span>
          {pol && (
            <span className="u5-mono ml-2 text-[11px] text-[var(--u5-ink-3)]">
              ({tr("升档")} ≥{pol.boostTempC}°C / Load≥{pol.boostLoad1} · {tr("回落")} ≤{pol.cooldownTempC}°C ·{" "}
              {tr("防结露")} Δ{pol.dewGuardDeltaC}°C)
            </span>
          )}
        </div>
        {cooling?.connected && (
          <div className="flex items-center gap-1.5">
            {(
              [
                { key: "conservative", label: tr("保守变温") },
                { key: "strong", label: tr("强劲变温") },
                { key: "const", label: tr("常温恒温") },
              ] as const
            ).map((item) => {
              const active =
                cooling.preset === item.key ||
                (item.key === "conservative" && cooling.preset === "3stage-conservative") ||
                (item.key === "strong" && cooling.preset === "3stage-strong");
              return (
                <button
                  key={item.key}
                  type="button"
                  disabled={Boolean(busy)}
                  onClick={() => void handleModeSwitch(item.key)}
                  className={`rounded-[var(--u5-r-xs)] border px-2.5 py-1 text-[11px] font-medium transition-colors disabled:opacity-50 ${
                    active
                      ? "border-[var(--u5-blue)] bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                      : "border-[var(--u5-hairline)] bg-[var(--u5-surface)] text-[var(--u5-ink-2)] hover:border-[var(--u5-blue)]/60 hover:text-[var(--u5-ink)]"
                  }`}
                >
                  {busy === item.key ? tr("切换中…") : item.label}
                </button>
              );
            })}
          </div>
        )}
      </div>

      {/* Threshold editor */}
      {showTuning && (
        <div className="flex flex-wrap items-end gap-3 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3 text-[11px]">
          <label className="flex flex-col gap-1 text-[var(--u5-ink-2)]">
            <span>{tr("升档温度 (°C)")}</span>
            <input
              type="number"
              min={55}
              max={92}
              step={1}
              value={boostTemp}
              onChange={(e) => setBoostTemp(e.target.value)}
              className="u5-mono h-[28px] w-[82px] rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 text-[var(--u5-ink)]"
            />
          </label>
          <label className="flex flex-col gap-1 text-[var(--u5-ink-2)]">
            <span>{tr("回落温度 (°C)")}</span>
            <input
              type="number"
              min={38}
              max={80}
              step={1}
              value={cooldownTemp}
              onChange={(e) => setCooldownTemp(e.target.value)}
              className="u5-mono h-[28px] w-[82px] rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 text-[var(--u5-ink)]"
            />
          </label>
          <label className="flex flex-col gap-1 text-[var(--u5-ink-2)]">
            <span>{tr("高负载阈值 (Load1)")}</span>
            <input
              type="number"
              min={2}
              max={32}
              step={0.5}
              value={boostLoad}
              onChange={(e) => setBoostLoad(e.target.value)}
              className="u5-mono h-[28px] w-[82px] rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 text-[var(--u5-ink)]"
            />
          </label>
          <label className="flex flex-col gap-1 text-[var(--u5-ink-2)]">
            <span>{tr("防结露红线 (Δ°C)")}</span>
            <input
              type="number"
              min={4}
              max={12}
              step={0.5}
              value={dewDelta}
              onChange={(e) => setDewDelta(e.target.value)}
              className="u5-mono h-[28px] w-[82px] rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2 text-[var(--u5-ink)]"
            />
          </label>
          <button
            type="button"
            disabled={Boolean(busy)}
            onClick={() => void handleSaveThresholds()}
            className="u5-btn u5-btn-primary h-[28px] px-3 text-[11px]"
          >
            {busy === "save" ? tr("保存中…") : tr("保存策略")}
          </button>
        </div>
      )}

      {needPerm && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-warn)]/35 bg-[var(--u5-warn-soft)]/50 px-3 py-2 text-[11px] text-[var(--u5-ink)]">
          <span className="font-semibold">{tr("一次性授权提示：")}</span>
          {tr("后台自动切档与网页遥控需要 macOS 辅助功能权限。请在 M5 打开「系统设置 → 隐私与安全性 → 辅助功能」，添加并勾选 ")}
          <code className="u5-mono rounded bg-[var(--u5-surface)] px-1 py-0.5">/Users/leo/bin/homelab-spoke</code>
          {tr(" 与 ")}
          <code className="u5-mono rounded bg-[var(--u5-surface)] px-1 py-0.5">/usr/bin/python3</code>
          {tr("（终端内直接执行 homelab-cooler 与 homelab-ci-local --boost 现已可用）。")}
        </div>
      )}

      {feedback && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-blue)]/25 bg-[var(--u5-blue-soft)]/40 px-3 py-1.5 text-[11px] text-[var(--u5-ink)]">
          {feedback}
        </div>
      )}

      {/* Active M5 Local Models + Recent Cooler Transitions */}
      <div className="grid grid-cols-1 gap-3 lg:grid-cols-2">
        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] p-3">
          <div className="flex items-center justify-between text-[11px]">
            <span className="font-semibold text-[var(--u5-ink)]">{tr("M5 常驻模型与本地算力引擎")}</span>
            <span className="u5-mono text-[var(--u5-ink-3)]">
              {m5.engines.filter((e) => e.status === "online").length}/{m5.engines.length} {tr("在线")}
            </span>
          </div>
          <div className="flex flex-col gap-1 text-[11px]">
            {m5.loadedModels.map((lm) => (
              <div key={`${lm.engineId}-${lm.name}`} className="flex items-center justify-between gap-2">
                <span className="truncate font-medium text-[var(--u5-ink)]">{lm.name}</span>
                <span className="u5-mono shrink-0 text-[var(--u5-ink-3)]">
                  {lm.vramGb > 0.1 ? `${lm.vramGb.toFixed(1)} GB` : lm.processor || lm.engineKind}
                </span>
              </div>
            ))}
            {m5.loadedModels.length === 0 && (
              <span className="text-[var(--u5-ink-3)]">{tr("当前无驻留模型")}</span>
            )}
          </div>
        </div>

        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] p-3">
          <div className="flex items-center justify-between text-[11px]">
            <span className="font-semibold text-[var(--u5-ink)]">{tr("最近温控切档流水")}</span>
            <span className="u5-mono text-[var(--u5-ink-3)]">
              {(auto?.recentEvents ?? []).length} {tr("条记录")}
            </span>
          </div>
          <div className="flex flex-col gap-1 text-[11px]">
            {(auto?.recentEvents ?? []).slice(0, 5).map((ev, idx) => (
              <div key={`${ev.ts}-${idx}`} className="flex items-center justify-between gap-2">
                <span className="min-w-0 truncate text-[var(--u5-ink-2)]">
                  <span className="u5-mono mr-1.5 text-[var(--u5-ink-3)]">{fmtShortTime(ev.ts)}</span>
                  <span className="mr-1 rounded bg-[var(--u5-subtle)] px-1 text-[10px]">
                    {ev.source === "auto" ? tr("自动") : tr("手动")}
                  </span>
                  {ev.label || ev.toMode} · {ev.reason || (ev.ok ? tr("已确认") : ev.error)}
                </span>
                <span className={`u5-mono shrink-0 ${ev.ok ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                  {ev.ok ? "OK" : tr("待授权")}
                </span>
              </div>
            ))}
            {(auto?.recentEvents ?? []).length === 0 && (
              <span className="text-[var(--u5-ink-3)]">
                {tr("水冷处于稳定保守巡航，升温或重载时将自动记录每次切档")}
              </span>
            )}
          </div>
        </div>
      </div>
    </section>
  );
}
