import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { SpokeSnapshot } from "../../types/network";
import { CapsuleSeg, OutlineSeg } from "../../components/v5/UniFiPrimitives";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";

const BROWSER_FLEET = [
  { id: "m5", label: "MacBook Pro M5", getRole: () => tr("日常交互 / 扫码 / 2FA") },
  { id: "m4a", label: "Mac mini M4a", getRole: () => tr("24×7 后台定时网页首选") },
  { id: "n305", label: "Win11 N305", getRole: () => tr("微信联动 / 独立第二账号") },
  { id: "nucbox", label: "Win11 NucBox", getRole: () => tr("网银与 Windows 专属插件") },
] as const;

export function SpokeHealthStrip({
  spoke,
  compact = false,
}: {
  spoke?: SpokeSnapshot;
  compact?: boolean;
}) {
  const [pane, setPane] = useState<"thermal" | "ops" | "browser">("thermal");
  const [busyNode, setBusyNode] = useState<string | null>(null);
  const [checkResults, setCheckResults] = useState<Record<string, { ok: boolean; text: string }>>({});
  const thermal = spoke?.thermal ?? [];
  const ops = spoke?.ops ?? [];
  if (thermal.length === 0 && ops.length === 0) return null;

  const opsByHost = new Map(ops.map((o) => [o.host.toLowerCase(), o]));

  const runBrowserCheck = async (nodeId: string) => {
    setBusyNode(nodeId);
    try {
      const rec = await runControlPlaneAction("ops.ego_check", { node: nodeId });
      const res = rec.result as { ready?: boolean; output?: string } | undefined;
      setCheckResults((prev) => ({
        ...prev,
        [nodeId]: { ok: Boolean(res?.ready), text: res?.ready ? tr("就绪") : tr("异常") },
      }));
    } catch (err) {
      setCheckResults((prev) => ({
        ...prev,
        [nodeId]: { ok: false, text: err instanceof Error ? err.message.slice(0, 32) : tr("异常") },
      }));
    } finally {
      setBusyNode(null);
    }
  };

  const opts = [
    { id: "thermal" as const, label: `${tr("硬件温控")} (${thermal.length})` },
    { id: "ops" as const, label: `${tr("三层运维态")} (${ops.length})` },
    { id: "browser" as const, label: `${tr("浏览器分身")} (${BROWSER_FLEET.length})` },
  ];

  return (
    <section className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] pt-5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <span className="u5-sec-title">{tr("Spoke 深度遥测")}</span>
          {spoke?.stale && (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]">
              {tr("缓存陈旧")}
            </span>
          )}
        </div>
        {compact ? (
          <OutlineSeg ariaLabel={tr("Spoke 遥测切换")} value={pane} onChange={setPane} options={opts} />
        ) : (
          <CapsuleSeg value={pane} onChange={setPane} options={opts} />
        )}
      </div>

      {pane === "thermal" && (
        <div className="grid grid-cols-1 gap-px overflow-hidden rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-hairline)] sm:grid-cols-2 lg:grid-cols-4">
          {thermal.map((t) => {
            const hot = (t.cpuMaxC ?? 0) >= 75 || (t.storageMaxC ?? 0) >= 60;
            return (
              <div key={t.host} className="flex flex-col gap-1.5 bg-[var(--u5-surface)] p-3">
                <div className="flex items-center justify-between gap-2">
                  <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                    {t.host}
                  </span>
                  <span
                    className={`u5-mono whitespace-nowrap text-[length:var(--u5-fs-xs)] ${
                      t.hardGuard && t.hardGuard !== "clear"
                        ? "text-[var(--u5-bad)]"
                        : hot
                          ? "text-[var(--u5-warn)]"
                          : "text-[var(--u5-ok)]"
                    }`}
                  >
                    {t.hardGuard || "clear"}
                  </span>
                </div>
                <div className="flex flex-wrap gap-x-3 gap-y-0.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  {typeof t.cpuMaxC === "number" && <span>CPU {Math.round(t.cpuMaxC)}°C</span>}
                  {typeof t.gpuMaxC === "number" && <span>GPU {Math.round(t.gpuMaxC)}°C</span>}
                  {typeof t.storageMaxC === "number" && <span>SSD {Math.round(t.storageMaxC)}°C</span>}
                  {typeof t.fanRpm === "number" && <span>{t.fanRpm} RPM</span>}
                  {typeof t.batteryPct === "number" && <span>{t.batteryPct}%</span>}
                </div>
                {t.driver && (
                  <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {t.driver}{t.policy ? ` · ${t.policy}` : ""}
                  </span>
                )}
              </div>
            );
          })}
        </div>
      )}

      {pane === "ops" && (
        <div className="grid grid-cols-1 gap-px overflow-hidden rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-hairline)] sm:grid-cols-2 lg:grid-cols-4">
          {ops.map((o) => {
            const hasDup = Boolean(o.detail && o.detail.includes("DUP!"));
            return (
              <div key={o.host} className="flex flex-col gap-1.5 bg-[var(--u5-surface)] p-3">
                <div className="flex items-center justify-between gap-2">
                  <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                    {o.host}
                  </span>
                  <span className={`h-2 w-2 rounded-full ${hasDup || o.locked ? "bg-[var(--u5-warn)]" : o.sshOk ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                </div>
                <div className="flex flex-wrap gap-x-2.5 gap-y-0.5 u5-mono text-[length:var(--u5-fs-xs)]">
                  <span className={o.sshOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>SSH</span>
                  <span className={hasDup ? "text-[var(--u5-warn)]" : o.crossdeskOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}>
                    {hasDup ? "CrossDesk DUP!" : "CrossDesk"}
                  </span>
                  {typeof o.egoOk === "boolean" && (
                    <span className={o.egoOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}>Ego</span>
                  )}
                  {o.locked === true && <span className="text-[var(--u5-warn)]">{tr("已锁屏")}</span>}
                </div>
                {o.detail && (
                  <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {o.detail}
                  </span>
                )}
              </div>
            );
          })}
        </div>
      )}

      {pane === "browser" && (
        <div className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] sm:grid-cols-2 lg:grid-cols-4 lg:divide-x lg:divide-y-0">
          {BROWSER_FLEET.map((b, idx) => {
            const o = opsByHost.get(b.id);
            const probe = checkResults[b.id];
            const ready = o?.sshOk && o?.egoOk && !o?.locked;
            return (
              <div key={b.id} className={`flex flex-col justify-between gap-2.5 py-3.5 ${idx > 0 ? "lg:pl-5" : ""} ${idx < 3 ? "lg:pr-5" : ""}`}>
                <div className="flex items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-2">
                    <span className={`h-2 w-2 shrink-0 rounded-full ${o?.locked ? "bg-[var(--u5-warn)]" : ready ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]"}`} />
                    <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{b.label}</span>
                  </div>
                  <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{b.id}</span>
                </div>
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{b.getRole()}</span>
                <div className="flex items-center justify-between gap-2 pt-1 text-[length:var(--u5-fs-xs)]">
                  <span className={`u5-mono whitespace-nowrap ${probe ? (probe.ok ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]") : o?.locked ? "text-[var(--u5-warn)]" : ready ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
                    {probe ? probe.text : o?.locked ? tr("已锁屏") : ready ? "Ego-lite OK" : tr("离线")}
                  </span>
                  <button
                    type="button"
                    disabled={busyNode !== null}
                    onClick={() => void runBrowserCheck(b.id)}
                    className="u5-tactile u5-badge min-w-[52px] justify-center bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-40"
                  >
                    {busyNode === b.id ? "…" : tr("测活")}
                  </button>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
