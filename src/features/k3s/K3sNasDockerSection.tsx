import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { SpokeNASSnapshot } from "../../types/network";
import {
  ActionEmptyState,
  InstrumentPanel,
  SegmentedCapacityBar,
} from "../../components/v5/UniFiPrimitives";

function humanContainerState(state?: string): { label: string; isRun: boolean } {
  const s = (state || "").toLowerCase();
  if (s === "running") return { label: tr("运行中"), isRun: true };
  if (s === "exited" || s === "stopped") return { label: tr("已停止"), isRun: false };
  if (s === "restarting") return { label: tr("重启中"), isRun: false };
  if (s === "paused") return { label: tr("已暂停"), isRun: false };
  return { label: state || tr("未知"), isRun: false };
}

export function K3sNasDockerSection({
  dockerNasList,
  hostNameMap,
}: {
  dockerNasList: SpokeNASSnapshot[];
  hostNameMap: Record<string, string>;
}) {
  const [copiedCli, setCopiedCli] = useState(false);

  const copyNasDockerCli = () => {
    const cmd = `hl action run nas.docker_action '{"profile":"ha500","container":"<name>","action":"restart"}'`;
    if (typeof navigator !== "undefined" && navigator.clipboard) {
      navigator.clipboard
        .writeText(cmd)
        .then(() => {
          setCopiedCli(true);
          window.setTimeout(() => setCopiedCli(false), 1800);
        })
        .catch((err) => console.warn("Failed to copy docker CLI hint", err));
    }
  };

  if (dockerNasList.length === 0) {
    return <ActionEmptyState title={tr("暂无已同步的 NAS Docker 容器")} />;
  }

  return (
    <div className="flex flex-col gap-4">
      {dockerNasList.map((nas) => {
        const running = nas.dockerRunning ?? 0;
        const total = nas.dockerTotal ?? nas.containers?.length ?? 0;
        const stopped = Math.max(0, total - running);
        const title = nas.name || hostNameMap[nas.profile.toLowerCase()] || nas.profile.toUpperCase();
        return (
          <InstrumentPanel
            key={nas.profile}
            title={title}
            tone={running > 0 ? "ok" : "offline"}
            badge={tr("{0}/{1} 运行中", running, total)}
            badgeTone={running > 0 ? "ok" : "default"}
            actions={
              <button
                type="button"
                onClick={copyNasDockerCli}
                className="u5-tactile text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
              >
                {copiedCli ? tr("已复制容器运维指令") : tr("复制给 AI 运维容器")}
              </button>
            }
          >
            {total > 0 && (
              <SegmentedCapacityBar
                total={total}
                unit=""
                heightClass="h-2"
                segments={[
                  { id: "run", label: tr("运行中"), value: running, tone: "ok", displayValue: String(running) },
                  { id: "stop", label: tr("已停止"), value: stopped, tone: "offline", displayValue: String(stopped) },
                ]}
              />
            )}
            <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2 lg:grid-cols-3">
              {(nas.containers ?? []).map((c) => {
                const st = humanContainerState(c.state);
                return (
                  <div
                    key={c.id || c.name}
                    className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 p-3.5"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-2">
                        <span className={`h-2 w-2 shrink-0 rounded-full ${st.isRun ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"}`} />
                        <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{c.name}</span>
                      </div>
                      <span
                        className={`u5-badge shrink-0 ${
                          st.isRun ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                        }`}
                      >
                        {st.label}
                      </span>
                    </div>
                    <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{c.image}</span>
                    {c.status && (
                      <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{c.status}</span>
                    )}
                  </div>
                );
              })}
            </div>
          </InstrumentPanel>
        );
      })}
    </div>
  );
}
