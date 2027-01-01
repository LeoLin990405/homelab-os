import { tr } from "../../../i18n/index.ts";
import {
  IconChevronDown as ChevronDown,
  IconChevronRight as ChevronRight,
  IconRefresh as RefreshCw,
  IconSearch as Search,
  IconZap as Zap,
  IconMore as MoreHorizontal,
} from "../../../components/v5/KubaiIcons";
import { selectionPath } from "../../../engine/monitor";
import { MobileGlassHeader, OutlineSeg, SafeModePicker } from "../../../components/v5/UniFiPrimitives";
import {
  POLICY_MODE_LABELS,
  cleanPolicyGroupName,
  isDirectTarget,
  type ProxySubTab,
} from "../ProxyHelpers";
import { PolicyGroupIcon } from "../PolicyGroupIcon";
import { ProxyMobileAutopilotRow } from "../ProxyMobileAutopilotRow";
import { LatencyBadge, PolicyNodeGrid, PolicyRegionsGrid } from "./PolicyNodeGrid";
import { PolicyRulesView } from "./PolicyRulesView";
import type { PolicyViewSharedProps } from "./types";

export function PolicyMobileView({
  snap,
  policySubView,
  setPolicySubView,
  policyQuery,
  setPolicyQuery,
  primaryPolicyGroups,
  internalPolicyGroups,
  filteredPolicyGroups,
  showInternalGroups,
  setShowInternalGroups,
  regionPoolsList,
  nodeMap,
  selectionMap,
  switchingGroupId,
  busyAction,
  openGroups,
  setOpenGroups,
  bulkOpen,
  setBulkOpen,
  onSubTabChange,
  onChangeMode,
  onRunDelayTest,
  onRunUpdateRules,
  onPickOption,
}: PolicyViewSharedProps & {
  openGroups: Record<string, boolean>;
  setOpenGroups: (val: Record<string, boolean> | ((prev: Record<string, boolean>) => Record<string, boolean>)) => void;
  bulkOpen: boolean;
  setBulkOpen: (v: boolean) => void;
  onSubTabChange: (tab: ProxySubTab) => void;
}) {
  return (
    <div className="flex w-full flex-col gap-2.5 px-4 py-2.5">
      <MobileGlassHeader
        title={tr("代理与连接")}
        right={
          <button
            type="button"
            onClick={() => window.dispatchEvent(new CustomEvent("homelab:open-search"))}
            aria-label={tr("全局搜索")}
            className="u5-glass-btn"
          >
            <Search size={17} strokeWidth={1.9} />
          </button>
        }
      />
      <OutlineSeg
        ariaLabel={tr("代理页面切换")}
        value="policy"
        onChange={onSubTabChange}
        options={[
          { id: "overview", label: tr("流向") },
          { id: "policy", label: tr("策略") },
          { id: "flows", label: tr("连接") },
          { id: "mobile", label: tr("手机") },
        ]}
      />

      <div className="flex items-center gap-2">
        <SafeModePicker mode={snap.mihomo.mode} compact onConfirmMode={(next) => void onChangeMode(next)} />
        {policySubView === "groups" ? (
          <div className="u5-search u5-search-raised min-w-0 flex-1">
            <Search size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
            <input
              value={policyQuery}
              onChange={(e) => {
                setPolicyQuery(e.target.value);
                setOpenGroups({});
              }}
              placeholder={tr("搜索策略组或节点")}
              aria-label={tr("搜索策略组或节点")}
            />
          </div>
        ) : (
          <div className="flex-1" />
        )}
        <button
          type="button"
          className={`u5-btn u5-btn-secondary u5-btn-icon shrink-0 ${bulkOpen ? "!border-[var(--u5-blue)] !text-[var(--u5-blue)]" : ""}`}
          aria-expanded={bulkOpen}
          aria-label={tr("更多操作")}
          onClick={() => setBulkOpen(!bulkOpen)}
        >
          <MoreHorizontal size={16} strokeWidth={1.9} aria-hidden="true" />
          <span className="sr-only">{tr("更多操作")}</span>
        </button>
      </div>

      {bulkOpen && (
        <div className="flex items-center justify-end gap-2">
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => void onRunUpdateRules()}
            className="u5-btn u5-btn-secondary shrink-0"
          >
            <RefreshCw size={13} className={busyAction === "rules" ? "animate-spin" : ""} />
            <span>{tr("更新规则")}</span>
          </button>
          <button
            type="button"
            disabled={busyAction !== null}
            onClick={() => void onRunDelayTest()}
            className="u5-btn u5-btn-primary shrink-0"
          >
            <Zap size={13} />
            <span>{busyAction === "delay" ? tr("测延迟中...") : tr("全部测延迟")}</span>
          </button>
        </div>
      )}

      <div className="flex items-center justify-between gap-2 border-b border-[var(--u5-hairline)]" role="tablist" aria-label={tr("策略子视图")}>
        {(
          [
            { id: "groups", label: tr("策略组 {0}", primaryPolicyGroups.length) },
            { id: "regions", label: tr("地区池 {0}", regionPoolsList.length) },
            { id: "rules", label: tr("规则集 {0}", snap.ruleProviders.length) },
          ] as const
        ).map((item) => {
          const active = policySubView === item.id;
          return (
            <button
              key={item.id}
              type="button"
              role="tab"
              aria-selected={active}
              onClick={() => setPolicySubView(item.id)}
              className={`-mb-px flex-1 border-b-2 py-1.5 text-center text-[length:var(--u5-fs-sm)] transition ${
                active
                  ? "border-[var(--u5-blue)] font-medium text-[var(--u5-blue)]"
                  : "border-transparent font-medium text-[var(--u5-ink-2)]"
              }`}
            >
              {item.label}
            </button>
          );
        })}
      </div>

      {policySubView === "groups" && (
        <section className="u5-m-card divide-y divide-[var(--u5-hairline)] overflow-hidden">
          {!policyQuery.trim() && <ProxyMobileAutopilotRow />}
          {filteredPolicyGroups.map((g) => {
            const expanded = Object.hasOwn(openGroups, g.id) ? openGroups[g.id] : Boolean(policyQuery.trim());
            const route = selectionPath(g.selected, selectionMap);
            const leaf = route.at(-1) || g.selected;
            const leafIsDirect = isDirectTarget(leaf);
            const groupTesting = busyAction === `delay:${g.name}`;
            const displayName = cleanPolicyGroupName(g.name);

            return (
              <div key={g.id} className="flex min-w-0 flex-col">
                <button
                  type="button"
                  aria-expanded={expanded}
                  onClick={() => setOpenGroups((prev) => ({ ...prev, [g.id]: !expanded }))}
                  className="flex w-full min-w-0 items-center justify-between gap-2.5 px-4 py-3 text-left active:bg-[var(--u5-hover)]"
                >
                  <div className="flex min-w-0 flex-1 items-center gap-2.5">
                    <PolicyGroupIcon name={g.name} active={expanded} compact />
                    <div className="min-w-0 flex-1">
                      <div className="flex items-center gap-2">
                        <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
                          {displayName}
                        </span>
                        <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {POLICY_MODE_LABELS[g.mode]} / {g.options.length}
                        </span>
                      </div>
                      <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)] [overflow-wrap:anywhere]">
                        {switchingGroupId === g.id
                          ? tr("正在切换…")
                          : expanded
                            ? route.map((step) => cleanPolicyGroupName(step)).join(" → ") || "—"
                            : leafIsDirect
                              ? tr("WAN 直连")
                              : cleanPolicyGroupName(leaf)}
                      </div>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-2">
                    {!expanded && (
                      <span className="whitespace-nowrap">
                        <LatencyBadge nodeName={leaf} nodeMap={nodeMap} />
                      </span>
                    )}
                    <ChevronRight
                      size={14}
                      className={`shrink-0 text-[var(--u5-ink-3)] transition-transform ${
                        expanded ? "rotate-90 text-[var(--u5-blue)]" : ""
                      }`}
                    />
                  </div>
                </button>
                {expanded && (
                  <div className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/35 px-4 py-3">
                    <div className="flex items-center justify-between gap-2">
                      <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("当前：{0}", leaf)}</span>
                      <button
                        type="button"
                        disabled={busyAction !== null}
                        onClick={() => void onRunDelayTest(g.name)}
                        className="u5-btn u5-btn-secondary shrink-0"
                      >
                        <Zap size={11} className={groupTesting ? "animate-pulse text-[var(--u5-blue)]" : ""} />
                        <span>{groupTesting ? tr("测延迟中…") : tr("测延迟")}</span>
                      </button>
                    </div>
                    <PolicyNodeGrid
                      group={g}
                      colsClass="grid-cols-2"
                      nodeMap={nodeMap}
                      selectionMap={selectionMap}
                      switchingGroupId={switchingGroupId}
                      onPickOption={onPickOption}
                    />
                  </div>
                )}
              </div>
            );
          })}
          {internalPolicyGroups.length > 0 && !policyQuery.trim() && (
            <button
              type="button"
              onClick={() => setShowInternalGroups((v) => !v)}
              className="flex w-full items-center justify-center gap-1.5 py-2.5 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-2)]"
            >
              <ChevronDown size={13} className={`transition-transform ${showInternalGroups ? "rotate-180" : ""}`} />
              <span>{showInternalGroups ? tr("收起底层分组") : tr("展开底层与自动分组 ({0})", internalPolicyGroups.length)}</span>
            </button>
          )}
        </section>
      )}

      {policySubView === "regions" && (
        <PolicyRegionsGrid regionPools={regionPoolsList} selectionMap={selectionMap} nodeMap={nodeMap} />
      )}
      {policySubView === "rules" && <PolicyRulesView snap={snap} compact />}
    </div>
  );
}
