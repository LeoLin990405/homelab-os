import { tr } from "../../../i18n/index.ts";
import { IconCheck as Check } from "../../../components/v5/KubaiIcons";
import type { ProxyGroup, RegionPool } from "../../../types/network";
import { selectionPath } from "../../../engine/monitor";
import {
  cleanPolicyGroupName,
  isDirectTarget,
  proxyOptionPriority,
  sortOptionsForGroup,
} from "../ProxyHelpers";
import { latencyTextClass } from "../../../lib/signalTone";
import type { NodeMap } from "./types";

export function LatencyBadge({ nodeName, nodeMap }: { nodeName: string; nodeMap: NodeMap }) {
  const node = nodeMap.get(nodeName);
  if (node?.status === "tripped") {
    return <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-bad)]">{tr("超时")}</span>;
  }
  if (!node?.latencyMs) {
    if (isDirectTarget(nodeName)) {
      return <span className="u5-mono text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ok)]">{tr("直连")}</span>;
    }
    return <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">-</span>;
  }
  return (
    <span className={`u5-mono text-[length:var(--u5-fs-sm)] font-medium ${latencyTextClass(node.latencyMs)}`}>
      {Math.round(node.latencyMs)} ms
    </span>
  );
}

export function PolicyNodeGrid({
  group,
  colsClass,
  nodeMap,
  selectionMap,
  switchingGroupId,
  onPickOption,
}: {
  group: ProxyGroup;
  colsClass: string;
  nodeMap: NodeMap;
  selectionMap: Map<string, string>;
  switchingGroupId: string | null;
  onPickOption: (g: ProxyGroup, opt: string) => void;
}) {
  const sortedOpts = sortOptionsForGroup(group.options, nodeMap);
  return (
    <div className={`grid min-w-0 gap-2.5 ${colsClass}`}>
      {sortedOpts.map((opt) => {
        const active = opt === group.selected;
        const resolved = selectionPath(opt, selectionMap).at(-1) ?? opt;
        const node = nodeMap.get(resolved) ?? nodeMap.get(opt);
        const tier = proxyOptionPriority(opt);
        const canPick = group.mode === "select" && !active && node?.status !== "tripped" && !switchingGroupId;

        return (
          <button
            key={opt}
            type="button"
            disabled={!canPick && !active}
            aria-pressed={active}
            title={selectionPath(opt, selectionMap).join(" → ")}
            onClick={() => onPickOption(group, opt)}
            className={`flex min-w-0 flex-col justify-between gap-2 rounded-[var(--u5-r-panel)] border px-4 py-3 text-left transition ${
              active
                ? "border-[var(--u5-blue)] bg-[var(--u5-selected)]"
                : canPick
                  ? "border-[var(--u5-hairline)] bg-[var(--u5-surface)] hover:border-[var(--u5-blue)]/60 hover:bg-[var(--u5-hover)]"
                  : "border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 opacity-75"
            }`}
          >
            <div className="flex min-w-0 items-center justify-between gap-1.5">
              <span className="flex min-w-0 items-center gap-1.5">
                {tier === 0 && (
                  <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                    {tr("自建")}
                  </span>
                )}
                <span
                  className={`[overflow-wrap:anywhere] text-[length:var(--u5-fs-base)] font-medium ${
                    active ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)]"
                  }`}
                >
                  {cleanPolicyGroupName(opt)}
                </span>
              </span>
              {active && <Check size={14} className="shrink-0 text-[var(--u5-blue)]" />}
            </div>

            <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-2 gap-y-0.5 text-[length:var(--u5-fs-sm)]">
              <span
                className={`[overflow-wrap:anywhere] ${
                  isDirectTarget(resolved) && resolved !== opt
                    ? "text-[var(--u5-ok)]"
                    : "text-[var(--u5-ink-3)]"
                }`}
              >
                {resolved !== opt
                  ? cleanPolicyGroupName(resolved)
                  : node?.provider || (isDirectTarget(opt) ? tr("本地出口") : opt === "REJECT" ? tr("拦截") : tr("代理节点"))}
              </span>
              <span className="ml-auto shrink-0">
                <LatencyBadge nodeName={resolved} nodeMap={nodeMap} />
              </span>
            </div>
          </button>
        );
      })}
    </div>
  );
}

export function PolicyRegionsGrid({
  regionPools,
  selectionMap,
  nodeMap,
}: {
  regionPools: RegionPool[];
  selectionMap: Map<string, string>;
  nodeMap: NodeMap;
}) {
  return (
    <section className="grid min-w-0 grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3 2xl:grid-cols-4">
      {regionPools.map((rp) => {
        const bestLeaf = selectionPath(rp.bestNode, selectionMap).at(-1) || rp.bestNode;
        const availPct = rp.totalCount > 0 ? Math.min(100, (rp.availableCount / rp.totalCount) * 100) : 0;
        return (
          <div
            key={rp.id}
            className="flex min-w-0 flex-col gap-3 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4"
          >
            <div className="flex items-center justify-between gap-2">
              <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{rp.name}</span>
              <LatencyBadge nodeName={bestLeaf} nodeMap={nodeMap} />
            </div>
            <div className="u5-mono flex items-center justify-between gap-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
              <span className="truncate">{rp.bestNode || "-"}</span>
              <span className="shrink-0 text-[var(--u5-ink-3)]">
                {tr("{0} / {1} 可用", rp.availableCount, rp.totalCount)}
              </span>
            </div>
            <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
              <div className="h-full rounded-full bg-[var(--u5-blue)]" style={{ width: `${Math.max(4, availPct)}%` }} />
            </div>
          </div>
        );
      })}
    </section>
  );
}
