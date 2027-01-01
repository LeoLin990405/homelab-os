import { tr } from "../../../i18n/index.ts";
import {
  IconChevronDown as ChevronDown,
  IconRefresh as RefreshCw,
  IconSearch as Search,
  IconZap as Zap,
} from "../../../components/v5/KubaiIcons";
import { selectionPath } from "../../../engine/monitor";
import { fmtBytes } from "../../../lib/format";
import { AutopilotCard } from "../../../components/AutopilotCard";
import { CapsuleSeg, SafeModePicker } from "../../../components/v5/UniFiPrimitives";
import {
  POLICY_MODE_LABELS,
  cleanPolicyGroupName,
  isDirectTarget,
} from "../ProxyHelpers";
import { PolicyGroupIcon } from "../PolicyGroupIcon";
import { LatencyBadge, PolicyNodeGrid, PolicyRegionsGrid } from "./PolicyNodeGrid";
import { PolicyGroupTelemetryCard } from "./PolicyGroupTelemetryCard";
import { PolicyRulesView } from "./PolicyRulesView";
import type { PolicyViewSharedProps } from "./types";

export function PolicyDesktopView({
  snap,
  policySubView,
  setPolicySubView,
  policyQuery,
  setPolicyQuery,
  primaryPolicyGroups,
  internalPolicyGroups,
  filteredPolicyGroups,
  activePolicyGroup,
  setSelectedPolicyGroupId,
  showInternalGroups,
  setShowInternalGroups,
  regionPoolsList,
  totalRules,
  nodeMap,
  selectionMap,
  switchingGroupId,
  busyAction,
  analytics24h,
  analyticsLoading,
  onChangeMode,
  onRunDelayTest,
  onRunUpdateRules,
  onPickOption,
  onInspectFlows,
}: PolicyViewSharedProps) {
  const activeRoute = activePolicyGroup ? selectionPath(activePolicyGroup.selected, selectionMap) : [];
  const activeLeaf = activeRoute.at(-1) ?? activePolicyGroup?.selected ?? "";

  return (
    <div className="grid min-h-0 flex-1 grid-cols-[276px_minmax(0,1fr)] overflow-hidden bg-[var(--u5-canvas)]">
      <aside className="u5-sticky-rail flex min-h-0 flex-col gap-2.5 !overflow-hidden border-r border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3.5 py-3.5">
        <CapsuleSeg
          className="w-full [&>button]:flex-1"
          value={policySubView}
          onChange={setPolicySubView}
          options={[
            { id: "groups", label: tr("策略组##页签") },
            { id: "regions", label: tr("地区池##页签") },
            { id: "rules", label: tr("规则集##页签") },
          ]}
        />

        <SafeModePicker mode={snap.mihomo.mode} onConfirmMode={(next) => void onChangeMode(next)} />

        <div className="flex items-center gap-1.5">
          <div className="u5-search min-w-0 flex-1">
            <Search size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              value={policyQuery}
              onChange={(e) => {
                setPolicyQuery(e.target.value);
                if (policySubView !== "groups") setPolicySubView("groups");
              }}
              placeholder={tr("搜索策略组或节点")}
              aria-label={tr("搜索策略组或节点")}
            />
          </div>
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => void onRunDelayTest()}
            title={tr("全部测延迟")}
            className="u5-btn u5-btn-secondary shrink-0"
          >
            <Zap size={12} className={busyAction === "delay" ? "animate-pulse text-[var(--u5-blue)]" : ""} />
            <span>{busyAction === "delay" ? tr("测速中…") : tr("全部测延迟")}</span>
          </button>
        </div>

        <div className="-mx-2 flex min-h-0 flex-1 flex-col gap-0.5 overflow-y-auto overscroll-y-contain border-t border-[var(--u5-hairline)] px-1 pb-6 pt-2.5">
          <div className="mb-1 flex items-center justify-between px-2 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
            <span>{tr("核心策略组 ({0})", primaryPolicyGroups.length)}</span>
            <span>{tr("当前延迟")}</span>
          </div>
          {filteredPolicyGroups.map((g) => {
            const isSel = policySubView === "groups" && activePolicyGroup?.id === g.id;
            const leaf = selectionPath(g.selected, selectionMap).at(-1) ?? g.selected;
            const leafIsDirect = isDirectTarget(leaf);
            const displayName = cleanPolicyGroupName(g.name);
            return (
              <button
                key={g.id}
                type="button"
                onClick={() => {
                  setPolicySubView("groups");
                  setSelectedPolicyGroupId(g.id);
                }}
                aria-pressed={isSel}
                className={`flex w-full shrink-0 items-center justify-between gap-2 rounded-[var(--u5-r-sm)] px-2 py-1.5 text-left transition ${
                  isSel
                    ? "bg-[var(--u5-selected)] text-[var(--u5-ink)]"
                    : "text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                }`}
              >
                <div className="flex min-w-0 flex-1 items-center gap-2.5">
                  <PolicyGroupIcon name={g.name} active={isSel} />
                  <div className="min-w-0 flex-1">
                    <div
                      className={`truncate text-[length:var(--u5-fs-sm)] leading-[1.3] ${
                        isSel ? "font-medium text-[var(--u5-blue)]" : "font-medium text-[var(--u5-ink)]"
                      }`}
                    >
                      {displayName}
                    </div>
                    <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] leading-[1.2] text-[var(--u5-ink-3)]">
                      {leafIsDirect ? tr("WAN 直连") : cleanPolicyGroupName(leaf)}
                    </div>
                  </div>
                </div>
                <div className="shrink-0">
                  <LatencyBadge nodeName={leaf} nodeMap={nodeMap} />
                </div>
              </button>
            );
          })}

          {internalPolicyGroups.length > 0 && !policyQuery.trim() && (
            <button
              type="button"
              onClick={() => setShowInternalGroups((v) => !v)}
              className="mt-1 flex items-center justify-center gap-1 rounded-[var(--u5-r-sm)] py-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-blue)]"
            >
              <ChevronDown size={12} className={`transition-transform ${showInternalGroups ? "rotate-180" : ""}`} />
              <span>{showInternalGroups ? tr("收起底层分组") : tr("展开底层分组 ({0})", internalPolicyGroups.length)}</span>
            </button>
          )}
        </div>

        <div className="u5-mono flex items-center justify-between border-t border-[var(--u5-hairline)] pt-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span>
            {snap.mihomo.version}
            {typeof snap.mihomo.memoryMb === "number" && snap.mihomo.memoryMb > 0
              ? ` / ${fmtBytes(snap.mihomo.memoryMb * 1024 * 1024)}`
              : ""}
          </span>
          <span>{tr("{0} 条规则", totalRules.toLocaleString())}</span>
        </div>
      </aside>

      <main className="u5-pane-scroll flex min-h-0 min-w-0 flex-col gap-5 bg-[var(--u5-canvas)] px-8 py-6">
        <div className="flex flex-wrap items-center justify-between gap-3">
          {policySubView === "groups" && activePolicyGroup ? (
            <div className="flex min-w-0 flex-col gap-1">
              <div className="flex items-center gap-2.5">
                <PolicyGroupIcon name={activePolicyGroup.name} active />
                <span className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  {cleanPolicyGroupName(activePolicyGroup.name)}
                </span>
                <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                  {tr("{0} / {1} 项", POLICY_MODE_LABELS[activePolicyGroup.mode], activePolicyGroup.options.length)}
                </span>
                <LatencyBadge nodeName={activeLeaf} nodeMap={nodeMap} />
              </div>
              <div className="u5-mono truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                {tr("当前链路：")}
                <span className={isDirectTarget(activeLeaf) ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink)]"}>
                  {switchingGroupId === activePolicyGroup.id
                    ? tr("正在切换...")
                    : activeRoute.map((step) => cleanPolicyGroupName(step)).join(" → ") || "-"}
                </span>
              </div>
            </div>
          ) : (
            <div className="flex flex-col gap-0.5">
              <span className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {policySubView === "regions"
                  ? tr("地区节点池 ({0})", regionPoolsList.length)
                  : tr("规则集合与故障记录 ({0})", snap.ruleProviders.length)}
              </span>
              <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("{0} / {1} / 共 {2} 条分流规则", snap.mihomo.version, snap.mihomo.tunStack, totalRules.toLocaleString())}
              </span>
            </div>
          )}

          <div className="flex shrink-0 items-center gap-2">
            <button
              type="button"
              disabled={busyAction !== null}
              onClick={() => void onRunUpdateRules()}
              title={tr("更新分流规则")}
              className="u5-btn u5-btn-secondary"
            >
              <RefreshCw size={13} className={busyAction === "rules" ? "animate-spin text-[var(--u5-blue)]" : ""} />
              <span>{tr("更新规则")}</span>
            </button>
          </div>
        </div>

        <div className="rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-3.5 py-1 [&>section]:!gap-2 [&>section]:!border-b-0 [&>section]:!pb-0">
          <AutopilotCard variant="flat" />
        </div>

        {policySubView === "groups" && activePolicyGroup && (
          <>
            <section className="flex flex-col gap-3">
              <div className="flex items-center justify-between gap-2">
                <span className="u5-sec-title">{tr("候选节点 ({0})", activePolicyGroup.options.length)}</span>
                <button
                  type="button"
                  disabled={busyAction !== null}
                  onClick={() => void onRunDelayTest(activePolicyGroup.name)}
                  className="u5-btn u5-btn-secondary"
                >
                  <Zap
                    size={13}
                    className={busyAction === `delay:${activePolicyGroup.name}` ? "animate-pulse text-[var(--u5-blue)]" : ""}
                  />
                  <span>{busyAction === `delay:${activePolicyGroup.name}` ? tr("测延迟中...") : tr("本组测延迟")}</span>
                </button>
              </div>
              <PolicyNodeGrid
                group={activePolicyGroup}
                colsClass="grid-cols-2 md:grid-cols-3 xl:grid-cols-4 2xl:grid-cols-5"
                nodeMap={nodeMap}
                selectionMap={selectionMap}
                switchingGroupId={switchingGroupId}
                onPickOption={onPickOption}
              />
            </section>

            <PolicyGroupTelemetryCard
              group={activePolicyGroup}
              activeLeaf={activeLeaf}
              ruleProviders={snap.ruleProviders}
              flows={snap.flows}
              analytics24h={analytics24h}
              analyticsLoading={analyticsLoading}
              onOpenAllRules={() => setPolicySubView("rules")}
              onInspectFlows={onInspectFlows}
            />
          </>
        )}

        {policySubView === "regions" && (
          <PolicyRegionsGrid regionPools={regionPoolsList} selectionMap={selectionMap} nodeMap={nodeMap} />
        )}
        {policySubView === "rules" && <PolicyRulesView snap={snap} compact={false} />}
      </main>
    </div>
  );
}
