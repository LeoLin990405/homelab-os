import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  applyPowerMode,
  fetchPowerMode,
  type GlobalPowerMode,
  type PowerModeResponse,
} from "../../engine/api/powerModeApi";

export function PowerModePanel() {
  const [data, setData] = useState<PowerModeResponse | null>(null);
  const [armedMode, setArmedMode] = useState<GlobalPowerMode | null>(null);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  const load = useCallback(async (refresh = false) => {
    try {
      const res = await fetchPowerMode(refresh);
      setData(res);
      setErr("");
    } catch (e) {
      setErr(e instanceof Error ? e.message : tr("读取全网电源模式失败"));
    }
  }, []);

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

  return (
    <section className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-4 py-3.5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2.5">
          <span className={`h-2.5 w-2.5 shrink-0 rounded-full ${isLow ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-blue)]"}`} />
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("全网电源模式")}
          </span>
          <span
            className={`u5-mono rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-semibold ${
              isLow
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
            }`}
          >
            {isLow ? tr("低功耗休眠模式") : tr("全力工作模式")}
          </span>
          {typeof data.currentWatts === "number" && (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              {data.currentWatts.toFixed(1)} W
              {typeof data.deltaWatts === "number" && data.deltaWatts !== 0
                ? ` (${data.deltaWatts > 0 ? "+" : ""}${data.deltaWatts.toFixed(1)} W)`
                : ""}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("弹性节点")} {data.elasticOnline}/{data.elasticTotal}
          </span>
          {data.hddTotal > 0 && (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("机械盘休眠")} {data.hddStandby}/{data.hddTotal}
            </span>
          )}
          <span className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
            {tr("全闪常驻")}
          </span>
          <button
            type="button"
            disabled={busy}
            onClick={() => setArmedMode(armedMode === nextMode ? null : nextMode)}
            className={`u5-btn h-[28px] px-3 text-[length:var(--u5-fs-xs)] ${
              isLow ? "u5-btn-primary" : "u5-btn-secondary"
            }`}
          >
            {busy
              ? tr("切换执行中…")
              : isLow
                ? tr("一键唤醒全力模式")
                : tr("切换低功耗休眠")}
          </button>
        </div>
      </div>

      {armedMode && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-3 py-2.5 text-[length:var(--u5-fs-xs)]">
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

      {err && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{err}</div>}

      {data.elasticNodes.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
          {data.elasticNodes.map((n) => (
            <span
              key={n.id}
              className="inline-flex items-center gap-1.5 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2 py-0.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]"
              title={`${n.name} (${n.sleepMethod})`}
            >
              <span
                className={`h-1.5 w-1.5 rounded-full ${
                  n.online
                    ? "bg-[var(--u5-ok)]"
                    : n.standby
                      ? "bg-[var(--u5-offline)]"
                      : "bg-[var(--u5-bad)]"
                }`}
              />
              <span className="text-[var(--u5-ink)]">{n.name}</span>
              <span className="text-[var(--u5-ink-3)]">
                {n.online ? tr("在线") : n.standby ? tr("已休眠") : tr("离线")}
              </span>
            </span>
          ))}
        </div>
      )}

      {(data.lastRun?.length ?? 0) > 0 && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-[var(--u5-hairline)] pt-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span>
            {tr("最近切换步骤")} ({data.lastRun!.length}
            {stepErrors > 0 ? `, ${stepErrors} ${tr("异常")}` : ""})：
          </span>
          {data.lastRun!.slice(0, 6).map((s, i) => {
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
                className={s.status === "error" ? "text-[var(--u5-bad)]" : s.status === "ok" ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}
                title={s.detail || s.step}
              >
                {targetName} {stText}
              </span>
            );
          })}
        </div>
      )}
    </section>
  );
}
