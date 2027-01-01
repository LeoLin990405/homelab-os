import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  applyPowerMode,
  fetchElasticGovernor,
  fetchPowerMode,
  updateElasticGovernorPolicy,
  type ElasticGovernorResponse,
  type ElasticPolicy,
  type GlobalPowerMode,
  type PowerModeResponse,
} from "../../engine/api/powerModeApi";

export function PowerModePanel() {
  const [data, setData] = useState<PowerModeResponse | null>(null);
  const [gov, setGov] = useState<ElasticGovernorResponse | null>(null);
  const [armedMode, setArmedMode] = useState<GlobalPowerMode | null>(null);
  const [expanded, setExpanded] = useState(false);
  const [showSteps, setShowSteps] = useState(false);
  const [busy, setBusy] = useState(false);
  const [govBusy, setGovBusy] = useState(false);
  const [err, setErr] = useState("");

  const load = useCallback(async (refresh = false) => {
    try {
      const [resResult, govResult] = await Promise.allSettled([
        fetchPowerMode(refresh),
        fetchElasticGovernor(),
      ]);
      if (resResult.status === "rejected") {
        throw resResult.reason;
      }
      setData(resResult.value);
      if (govResult.status === "fulfilled" && govResult.value?.ok) {
        setGov(govResult.value);
      }
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : tr("读取全网电源模式失败"));
    }
  }, []);

  const toggleGovField = async (patch: Partial<ElasticPolicy>) => {
    if (!gov) return;
    setGovBusy(true);
    try {
      const next = await updateElasticGovernorPolicy({ ...gov.policy, ...patch });
      if (next?.ok) setGov(next);
    } catch (e) {
      setErr(e instanceof Error ? e.message : tr("更新弹性自治策略失败"));
    } finally {
      setGovBusy(false);
    }
  };

  useEffect(() => {
    void load(false);
    const id = window.setInterval(() => {
      if (document.visibilityState === "visible") {
        void load(false);
      }
    }, 30000);
    return () => window.clearInterval(id);
  }, [load]);

  const confirmSwitch = async (target: GlobalPowerMode) => {
    setBusy(true);
    setErr("");
    try {
      const res = await applyPowerMode(target, true);
      setData(res);
      setArmedMode(null);
    } catch (e) {
      setErr(e instanceof Error ? e.message : tr("切换全网电源模式失败"));
    } finally {
      setBusy(false);
    }
  };

  if (!data) return null;

  const isLow = data.mode === "low-power";
  const nextMode: GlobalPowerMode = isLow ? "full" : "low-power";
  const stepErrors = (data.lastRun ?? []).filter((s) => s.status === "error").length;
  const drawerOpen = expanded || Boolean(armedMode) || Boolean(err) || stepErrors > 0;
  const stepsExpanded = showSteps || stepErrors > 0;

  return (
    <section className="flex flex-col border-b border-[var(--u5-hairline)] pb-5">
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2.5">
        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          className="group flex min-w-0 flex-1 flex-wrap items-center gap-x-5 gap-y-1.5 text-left"
        >
          <span className="inline-flex items-center gap-2 text-[length:var(--u5-fs-md)] font-semibold tracking-[-0.015em] text-[var(--u5-ink)]">
            <span
              className="u5-mono inline-block w-3 text-[11px] text-[var(--u5-ink-3)] transition-transform duration-150 group-hover:text-[var(--u5-ink)]"
              aria-hidden="true"
            >
              {drawerOpen ? "▾" : "▸"}
            </span>
            {tr("全网电源模式")}
          </span>

          <span className="u5-mono inline-flex items-baseline gap-1 text-[length:var(--u5-fs-sm)]">
            <span className="font-semibold text-[var(--u5-ink)]">
              {typeof data.currentWatts === "number" ? `${data.currentWatts.toFixed(1)} W` : "—"}
            </span>
            {typeof data.deltaWatts === "number" && data.deltaWatts !== 0 && (
              <span className="text-[11px] text-[var(--u5-ink-3)]">
                ({data.deltaWatts > 0 ? "+" : ""}
                {data.deltaWatts.toFixed(0)}W)
              </span>
            )}
          </span>

          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {isLow ? tr("低功耗休眠") : tr("全力工作")}
          </span>

          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            {tr("弹性节点")} <strong className="font-medium text-[var(--u5-ink)]">{data.elasticOnline}/{data.elasticTotal}</strong>
          </span>

          {data.hddTotal > 0 && (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              {tr("机械休眠")} <strong className="font-medium text-[var(--u5-ink)]">{data.hddStandby}/{data.hddTotal}</strong>
            </span>
          )}

          {gov?.ok && (
            <span className="u5-mono inline-flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              <span className={`h-1.5 w-1.5 rounded-full ${gov.policy.enabled ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]"}`} />
              {gov.policy.enabled ? tr("弹性自治运行中") : tr("弹性自治已暂停")}
            </span>
          )}
        </button>

        <div className="flex shrink-0 items-center gap-2">
          <button
            type="button"
            onClick={() => setExpanded((v) => !v)}
            className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] transition-colors hover:text-[var(--u5-ink)]"
          >
            {drawerOpen ? tr("收起明细") : tr("展开 {0} 节点", data.elasticTotal)}
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => setArmedMode(armedMode === nextMode ? null : nextMode)}
            className={`u5-btn h-[28px] px-3 text-[length:var(--u5-fs-xs)] ${
              isLow ? "u5-btn-primary" : "u5-btn-secondary"
            }`}
          >
            {busy ? tr("切换执行中…") : isLow ? tr("一键唤醒全力模式") : tr("切换低功耗休眠")}
          </button>
        </div>
      </div>

      {drawerOpen && (
        <div className="mt-3.5 flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-4 py-3">
          {armedMode && (
            <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--u5-hairline)] pb-3 text-[length:var(--u5-fs-xs)]">
              <span className="text-[var(--u5-ink-2)]">
                {armedMode === "low-power"
                  ? tr("将优雅停机 K3s 节点、休眠弹性主机、切 M4a 低功耗并暂停机械盘容器使其停转；主路由、全闪 NAS 与插座监控保持常驻。")
                  : tr("将通过 WoL 唤醒全部弹性休眠节点、恢复 M4a 全速并重启机械盘 NAS 容器。")}
              </span>
              <div className="flex shrink-0 items-center gap-2">
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => setArmedMode(null)}
                  className="u5-btn u5-btn-secondary h-[26px] px-2.5 text-[length:var(--u5-fs-xs)]"
                >
                  {tr("取消")}
                </button>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void confirmSwitch(armedMode)}
                  className="u5-btn u5-btn-primary h-[26px] px-3 text-[length:var(--u5-fs-xs)]"
                >
                  {armedMode === "low-power" ? tr("确认进入低功耗") : tr("确认唤醒全网")}
                </button>
              </div>
            </div>
          )}

          {err && (
            <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-bad)]/25 bg-[var(--u5-bad-soft)] px-3 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
              {err}
            </div>
          )}

          {data.elasticNodes.length > 0 && (
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-x-5 gap-y-1.5 text-[length:var(--u5-fs-xs)]">
                {data.elasticNodes.map((n) => (
                  <span
                    key={n.id}
                    className="inline-flex items-center gap-1.5 whitespace-nowrap"
                    title={`${n.name} (${n.sleepMethod})`}
                  >
                    <span
                      className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                        n.online
                          ? "bg-[var(--u5-ok)]"
                          : n.standby
                            ? "border border-[var(--u5-border-strong)] bg-transparent"
                            : "bg-[var(--u5-bad)]"
                      }`}
                    />
                    <span className={`font-medium ${n.online ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-2)]"}`}>
                      {n.name}
                    </span>
                    <span className="text-[var(--u5-ink-3)]">
                      {n.online ? tr("在线") : n.standby ? tr("休眠") : tr("离线")}
                    </span>
                  </span>
                ))}
              </div>
              {(data.lastRun?.length ?? 0) > 0 && (
                <button
                  type="button"
                  onClick={() => setShowSteps((v) => !v)}
                  className="shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] transition-colors hover:text-[var(--u5-ink)]"
                >
                  {stepsExpanded
                    ? tr("收起切换流水")
                    : tr("切换流水 ({0}{1})", data.lastRun!.length, stepErrors > 0 ? ` · ${stepErrors} ${tr("异常")}` : "")}
                </button>
              )}
            </div>
          )}

          {gov?.ok && (
            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--u5-hairline)] pt-2.5 text-[length:var(--u5-fs-xs)]">
              <div className="flex flex-wrap items-center gap-x-4 gap-y-1.5 text-[var(--u5-ink-2)]">
                <span className="font-medium text-[var(--u5-ink)]">{tr("弹性潮汐自治")}</span>
                <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
                  {tr("空闲 {0}m 关机 · 防抖 {1}m · 温度红线 {2}°C / NVMe {3}°C",
                    Math.round(gov.policy.idleGraceSec / 60),
                    Math.round(gov.policy.minAwakeSec / 60),
                    Math.round(gov.policy.thermalAbortC),
                    Math.round(gov.policy.nvmeAbortC),
                  )}
                </span>
                {gov.plan.decisions.filter((d) => d.idleCountdownSec > 0).map((d) => (
                  <span key={d.id} className="u5-mono text-[11px] text-[var(--u5-ink-2)]">
                    {d.name || d.id}: {Math.ceil(d.idleCountdownSec / 60)}m → {tr("待休眠")}
                  </span>
                ))}
              </div>
              <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                <button
                  type="button"
                  disabled={govBusy}
                  onClick={() => void toggleGovField({ autoWake: !gov.policy.autoWake })}
                  className={`rounded-[var(--u5-r-xs)] border px-2 py-0.5 text-[11px] transition-colors ${
                    gov.policy.autoWake
                      ? "border-[var(--u5-ink)] bg-[var(--u5-ink)] text-[var(--u5-surface)]"
                      : "border-[var(--u5-border)] text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
                  }`}
                >
                  {tr("高并发唤醒")}
                </button>
                <button
                  type="button"
                  disabled={govBusy}
                  onClick={() => void toggleGovField({ autoSleep: !gov.policy.autoSleep })}
                  className={`rounded-[var(--u5-r-xs)] border px-2 py-0.5 text-[11px] transition-colors ${
                    gov.policy.autoSleep
                      ? "border-[var(--u5-ink)] bg-[var(--u5-ink)] text-[var(--u5-surface)]"
                      : "border-[var(--u5-border)] text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
                  }`}
                >
                  {tr("空闲自动关机")}
                </button>
                <button
                  type="button"
                  disabled={govBusy}
                  onClick={() => void toggleGovField({ enabled: !gov.policy.enabled })}
                  className="rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] px-2 py-0.5 text-[11px] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                >
                  {gov.policy.enabled ? tr("暂停自治") : tr("恢复自治")}
                </button>
              </div>
            </div>
          )}

          {stepsExpanded && (data.lastRun?.length ?? 0) > 0 && (
            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 border-t border-[var(--u5-hairline)] pt-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {data.lastRun!.map((s, i) => {
                const matchNode = data.elasticNodes.find((en) => en.id.toLowerCase() === s.target.toLowerCase());
                const targetName = matchNode?.name || s.target;
                const stText =
                  s.status === "ok"
                    ? tr("已完成")
                    : s.status === "skipped"
                      ? tr("已跳过")
                      : s.status === "error"
                        ? tr("异常")
                        : s.status;
                return (
                  <span
                    key={`${s.target}-${s.step}-${i}`}
                    className={
                      s.status === "error"
                        ? "text-[var(--u5-bad)]"
                        : s.status === "ok"
                          ? "text-[var(--u5-ink-2)]"
                          : "text-[var(--u5-ink-3)]"
                    }
                    title={s.detail || s.step}
                  >
                    {targetName} · {stText}
                  </span>
                );
              })}
            </div>
          )}
        </div>
      )}
    </section>
  );
}
