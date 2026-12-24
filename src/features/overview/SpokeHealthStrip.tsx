import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { SpokeSnapshot } from "../../types/network";
import { CapsuleSeg, OutlineSeg } from "../../components/v5/UniFiPrimitives";

export function SpokeHealthStrip({
  spoke,
  compact = false,
}: {
  spoke?: SpokeSnapshot;
  compact?: boolean;
}) {
  const [pane, setPane] = useState<"thermal" | "ops">("thermal");
  const thermal = spoke?.thermal ?? [];
  const ops = spoke?.ops ?? [];
  if (thermal.length === 0 && ops.length === 0) return null;

  const opts = [
    { id: "thermal" as const, label: `${tr("硬件温控")} (${thermal.length})` },
    { id: "ops" as const, label: `${tr("三层运维态")} (${ops.length})` },
  ];

  return (
    <section className="flex flex-col gap-3">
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
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
          {thermal.map((t) => {
            const hot = (t.cpuMaxC ?? 0) >= 75 || (t.storageMaxC ?? 0) >= 60;
            return (
              <div key={t.host} className="u5-m-card flex flex-col gap-1.5 p-3">
                <div className="flex items-center justify-between gap-2">
                  <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                    {t.host}
                  </span>
                  <span
                    className={`u5-mono text-[length:var(--u5-fs-xs)] ${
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
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
          {ops.map((o) => (
            <div key={o.host} className="u5-m-card flex flex-col gap-1.5 p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                  {o.host}
                </span>
                <span className={`h-2 w-2 rounded-full ${o.sshOk ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
              </div>
              <div className="flex flex-wrap gap-x-2.5 gap-y-0.5 u5-mono text-[length:var(--u5-fs-xs)]">
                <span className={o.sshOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>SSH</span>
                <span className={o.crossdeskOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}>CrossDesk</span>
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
          ))}
        </div>
      )}
    </section>
  );
}
