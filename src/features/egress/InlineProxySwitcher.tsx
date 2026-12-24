import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { ProxyGroup } from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";
import { telemetryStore } from "../../store/telemetryStore";

export function InlineProxySwitcher({
  groups,
  onSwitched,
}: {
  groups: ProxyGroup[];
  onSwitched: () => void;
}) {
  const [expandedGroup, setExpandedGroup] = useState<string | null>(null);
  const [busyNode, setBusyNode] = useState<string | null>(null);
  const [statusMsg, setStatusMsg] = useState<string>("");

  if (groups.length === 0) return null;

  const pickNode = async (group: string, node: string) => {
    setBusyNode(`${group}:${node}`);
    setStatusMsg("");
    try {
      await runControlPlaneAction("network.proxy_select", { group, node });
      setStatusMsg(tr("已切换 {0} 至 {1}，正在重测出口…", group, node));
      setExpandedGroup(null);
      await telemetryStore.refreshNow(true);
      onSwitched();
    } catch (err) {
      setStatusMsg(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusyNode(null);
    }
  };

  return (
    <section className="flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-4 py-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink-2)]">
            {tr("sing-box 同页节点快切")}
          </span>
          {groups.map((g) => {
            const isOpen = expandedGroup === g.name;
            return (
              <button
                key={g.id}
                type="button"
                onClick={() => setExpandedGroup(isOpen ? null : g.name)}
                className={`u5-tactile flex items-center gap-1.5 rounded-[var(--u5-r-xs)] border px-2.5 py-1 text-[length:var(--u5-fs-xs)] ${
                  isOpen
                    ? "border-[var(--u5-blue)] bg-[var(--u5-surface)] text-[var(--u5-blue)]"
                    : "border-[var(--u5-hairline)] bg-[var(--u5-surface)] text-[var(--u5-ink)] hover:border-[var(--u5-border-strong)]"
                }`}
              >
                <span className="u5-mono text-[var(--u5-ink-3)]">{g.name}</span>
                <span className="u5-mono font-semibold">{g.selected}</span>
              </button>
            );
          })}
        </div>
        {statusMsg && (
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)]">{statusMsg}</span>
        )}
      </div>

      {expandedGroup && (
        <div className="flex flex-wrap gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5">
          {(groups.find((g) => g.name === expandedGroup)?.options ?? []).map((opt) => {
            const current = groups.find((g) => g.name === expandedGroup)?.selected === opt;
            const key = `${expandedGroup}:${opt}`;
            return (
              <button
                key={opt}
                type="button"
                disabled={busyNode !== null}
                onClick={() => void pickNode(expandedGroup, opt)}
                className={`u5-tactile u5-mono rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] disabled:opacity-50 ${
                  current
                    ? "bg-[var(--u5-blue)] text-white"
                    : "bg-[var(--u5-surface)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {busyNode === key ? "…" : opt}
              </button>
            );
          })}
        </div>
      )}
    </section>
  );
}
