import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useState } from "react";
import {
  IconChevronRight as ChevronRight,
  IconCircleX as XCircle,
  IconSearch as Search,
} from "../../components/v5/KubaiIcons";
import type { LiveFlow, NetworkSnapshot } from "../../types/network";
import { inferDeviceKind } from "../../engine/liveAdapter";
import { HardwareGlyph, type GlyphKind } from "../../components/HardwareGlyph";
import { CapsuleSeg, CenteredModal, MobileGlassHeader, ModalHeader, OutlineSeg, fmtCompactRate } from "../../components/v5/UniFiPrimitives";
import {
  canCloseFlow,
  flowTarget,
  formatMiddleEllipsis,
  resolveFlowClientDisplay,
  type ProxySubTab,
} from "./ProxyHelpers";

function splitTargetHostPort(text: string): { host: string; port: string } {
  const m = text.match(/^(\[[^\]]+\]|[^:]+)(:\d+)$/);
  if (m) return { host: m[1], port: m[2] };
  return { host: text, port: "" };
}

function formatCompactHost(host: string, maxLen: number): string {
  if (host.length <= maxLen) return host;
  if (host.startsWith("[") || (host.includes(":") && !host.includes("."))) {
    return formatMiddleEllipsis(host, maxLen);
  }
  const labels = host.split(".");
  if (labels.length >= 3) {
    const lastTwo = labels.slice(-2).join(".");
    const isMultiTld = labels.length >= 4 && /^(?:co|com|org|net|gov|edu)\.[a-z]{2}$/i.test(lastTwo);
    const rootDomain = isMultiTld ? labels.slice(-3).join(".") : lastTwo;
    const prefixBudget = maxLen - rootDomain.length - 1;
    if (prefixBudget >= 4) {
      const rawPrefix = host.slice(0, prefixBudget).replace(/\.+$/, "");
      const prefix = rawPrefix.length >= 3 ? rawPrefix : host.slice(0, prefixBudget);
      return `${prefix}…${rootDomain}`;
    }
  }
  return formatMiddleEllipsis(host, maxLen);
}

export function TargetLabel({ text, compact = false }: { text: string; compact?: boolean }) {
  const { host, port } = splitTargetHostPort(text);
  const displayHost = formatCompactHost(host, compact ? 19 : 34);
  return (
    <span className="flex min-w-0 items-baseline text-left" title={text}>
      <span className="min-w-0 truncate">{displayHost}</span>
      {port && <span className="shrink-0">{port}</span>}
    </span>
  );
}

function egressBadgeClass(action: LiveFlow["action"]): string {
  if (action === "proxy") return "u5-badge whitespace-nowrap rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]";
  if (action === "block") return "u5-badge whitespace-nowrap rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
  return "u5-badge whitespace-nowrap rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
}

function FlowDetailModal({
  selectedFlow,
  selectedFlowClosed,
  flowsStale,
  onClose,
  onTerminateFlow,
}: {
  selectedFlow: LiveFlow | null;
  selectedFlowClosed: boolean;
  flowsStale: boolean;
  onClose: () => void;
  onTerminateFlow: (id: string) => Promise<void>;
}) {
  const modalClient = selectedFlow ? resolveFlowClientDisplay(selectedFlow.clientName, selectedFlow.clientIp) : null;
  const modalSubtitle = selectedFlow && modalClient
    ? `${modalClient.title}${modalClient.subtitle ? ` (${modalClient.subtitle})` : ""}  ${selectedFlow.protocol}`
    : "";

  return (
    <CenteredModal open={Boolean(selectedFlow)} onClose={onClose} maxWidth={560}>
      {selectedFlow && (
        <>
          <ModalHeader
            title={
              <span className="flex flex-wrap items-center gap-2 whitespace-normal [overflow-wrap:anywhere]">
                <span>{flowTarget(selectedFlow.destination, selectedFlow.port)}</span>
                {selectedFlowClosed ? (
                  <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                    {tr("连接已结束")}
                  </span>
                ) : flowsStale ? (
                  <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
                    {tr("快照已过期")}
                  </span>
                ) : null}
              </span>
            }
            subtitle={modalSubtitle}
            onClose={onClose}
          />
          <div className="flex flex-col gap-3 px-5 pb-5 text-[length:var(--u5-fs-sm)] [overflow-wrap:anywhere]">
            <div className="grid grid-cols-2 gap-2.5">
              <div className="u5-tile-soft p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("命中规则")}</div>
                <div className="u5-mono mt-1 font-medium text-[var(--u5-ink)]">{selectedFlow.ruleMatched || "MATCH"}</div>
              </div>
              <div className="u5-tile-soft p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("出口节点")}</div>
                <div className="mt-1 font-medium text-[var(--u5-blue)]">{selectedFlow.egress}</div>
              </div>
              <div className="u5-tile-soft p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("累计流量")}</div>
                <div className="u5-mono mt-1 font-medium text-[var(--u5-ink)]">
                  {selectedFlow.totalMb >= 1024
                    ? `${(selectedFlow.totalMb / 1024).toFixed(2)} GB`
                    : `${selectedFlow.totalMb.toFixed(2)} MB`}
                </div>
              </div>
              <div className="u5-tile-soft p-3">
                <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("实时速率")}</div>
                <div className="u5-mono mt-1 font-medium text-[var(--u5-blue)]">
                  {selectedFlowClosed
                    ? tr("已断开")
                    : selectedFlow.rateMbps >= 0.001
                      ? fmtCompactRate(selectedFlow.rateMbps)
                      : tr("空闲")}
                </div>
              </div>
            </div>
            {canCloseFlow(selectedFlow) && (
              <div className="flex justify-end pt-1">
                <button
                  type="button"
                  disabled={selectedFlowClosed || flowsStale}
                  onClick={() => {
                    if (selectedFlowClosed || flowsStale) return;
                    void onTerminateFlow(selectedFlow.id);
                    onClose();
                  }}
                  className="u5-btn u5-btn-danger disabled:cursor-not-allowed"
                >
                  <XCircle size={14} />
                  {selectedFlowClosed ? tr("连接已结束") : flowsStale ? tr("快照已过期") : tr("立即断开连接")}
                </button>
              </div>
            )}
          </div>
        </>
      )}
    </CenteredModal>
  );
}

interface ProxyFlowsTabProps {
  snap: NetworkSnapshot;
  compact: boolean;
  flowQuery: string;
  onFlowQueryChange: (q: string) => void;
  onSubTabChange: (tab: ProxySubTab) => void;
  onTerminateFlow: (id: string) => Promise<void>;
}

export function ProxyFlowsTab({
  snap,
  compact,
  flowQuery,
  onFlowQueryChange,
  onSubTabChange,
  onTerminateFlow,
}: ProxyFlowsTabProps) {
  const [flowFilter, setFlowFilter] = useState<"all" | "proxy" | "allow" | "block">("all");
  const [selectedFlowId, setSelectedFlowId] = useState<string | null>(null);
  const [closedFallback, setClosedFallback] = useState<LiveFlow | null>(null);

  const openFlow = (f: LiveFlow) => {
    setSelectedFlowId(f.id);
    setClosedFallback(f);
  };

  const closeFlowModal = () => {
    setSelectedFlowId(null);
    setClosedFallback(null);
  };

  const liveSelectedFlow = useMemo(
    () => (selectedFlowId ? snap.flows.find((f) => f.id === selectedFlowId) ?? null : null),
    [selectedFlowId, snap.flows],
  );

  useEffect(() => {
    if (liveSelectedFlow) {
      setClosedFallback(liveSelectedFlow);
    }
  }, [liveSelectedFlow]);

  const selectedFlow = useMemo<LiveFlow | null>(() => {
    if (!selectedFlowId) return null;
    if (liveSelectedFlow) return liveSelectedFlow;
    return closedFallback?.id === selectedFlowId ? closedFallback : null;
  }, [selectedFlowId, liveSelectedFlow, closedFallback]);

  const selectedFlowClosed = Boolean(selectedFlowId && !liveSelectedFlow);
  const flowsStale = snap.freshness === "stale" || snap.flowsFreshness === "stale";

  const flowCounts = useMemo(() => {
    let proxy = 0;
    let allow = 0;
    let block = 0;
    for (const f of snap.flows) {
      if (f.action === "proxy") proxy += 1;
      else if (f.action === "allow") allow += 1;
      else if (f.action === "block") block += 1;
    }
    return { all: snap.flows.length, proxy, allow, block };
  }, [snap.flows]);

  const filteredFlows = useMemo(() => {
    const q = flowQuery.trim().toLowerCase();
    return snap.flows.filter((f) => {
      if (flowFilter !== "all" && f.action !== flowFilter) return false;
      if (q) {
        const hay = `${f.clientName} ${f.clientIp} ${f.destination} ${f.ruleMatched} ${f.egress} ${f.protocol}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [snap.flows, flowQuery, flowFilter]);

  const clientIndex = useMemo(() => {
    const byId = new Map<string, GlyphKind>();
    const byIp = new Map<string, GlyphKind>();
    for (const c of snap.clients) {
      if (c.id) byId.set(c.id, c.kind);
      if (c.ip) byIp.set(c.ip, c.kind);
    }
    return { byId, byIp };
  }, [snap.clients]);

  const resolveGlyph = (f: LiveFlow, title: string): GlyphKind => {
    const matchedKind =
      (f.clientId ? clientIndex.byId.get(f.clientId) : undefined) ??
      (f.clientIp ? clientIndex.byIp.get(f.clientIp) : undefined);
    return matchedKind ?? (f.clientIp ? inferDeviceKind(title, "", "", f.clientIp) : "gateway");
  };

  return (
    <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-3.5 px-4 py-3 lg:gap-6 lg:px-8 lg:py-6">
      {compact && (
        <div className="flex flex-col gap-3">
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
            value="flows"
            onChange={onSubTabChange}
            options={[
              { id: "overview", label: tr("流向") },
              { id: "policy", label: tr("策略") },
              { id: "flows", label: tr("连接") },
              { id: "mobile", label: tr("手机") },
            ]}
          />
        </div>
      )}

      <div className="flex flex-wrap items-center justify-between gap-2.5">
        {compact ? (
          <div className="grid w-full max-sm:grid-cols-4 border-b border-[var(--u5-hairline)]" role="tablist" aria-label={tr("连接路由筛选")}>
            {(
              [
                { id: "all", label: tr("全部 {0}", flowCounts.all) },
                { id: "proxy", label: tr("代理 {0}", flowCounts.proxy) },
                { id: "allow", label: tr("直连 {0}", flowCounts.allow) },
                { id: "block", label: tr("拦截 {0}", flowCounts.block) },
              ] as const
            ).map((item) => {
              const active = flowFilter === item.id;
              return (
                <button
                  key={item.id}
                  type="button"
                  role="tab"
                  aria-selected={active}
                  onClick={() => setFlowFilter(item.id)}
                  className={`-mb-px border-b-2 py-2 text-center text-[length:var(--u5-fs-sm)] transition ${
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
        ) : (
          <CapsuleSeg
            className="max-w-full max-sm:w-full max-sm:[&>button]:flex-1 max-sm:[&>button]:!px-0"
            value={flowFilter}
            onChange={setFlowFilter}
            options={[
              { id: "all", label: tr("全部 ({0})", flowCounts.all) },
              { id: "proxy", label: tr("代理 ({0})", flowCounts.proxy) },
              { id: "allow", label: tr("直连 ({0})", flowCounts.allow) },
              { id: "block", label: tr("拦截 ({0})", flowCounts.block) },
            ]}
          />
        )}

        <div
          className={`u5-search w-full sm:w-[252px] ${
            compact ? "u5-search-raised" : ""
          }`}
        >
          <Search size={compact ? 15 : 14} className="shrink-0 text-[var(--u5-ink-3)]" />
          <input
            type="search"
            value={flowQuery}
            onChange={(e) => onFlowQueryChange(e.target.value)}
            placeholder={tr("搜索域名 / 终端 / 出口节点")}
            aria-label={tr("搜索实时连接")}
          />
        </div>
      </div>

      {flowsStale && (
        <div
          role="status"
          className="flex items-center gap-2 rounded-[var(--u5-r-ctrl)] bg-[var(--u5-warn-soft)] px-3.5 py-2 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-warn)]"
        >
          <span>{tr("连接流快照已过期，已暂停断开操作以防误关新连接")}</span>
        </div>
      )}

      {compact ? (
        <section className="u5-m-card flex flex-col divide-y divide-[var(--u5-border)]">
          {filteredFlows.length === 0 ? (
            <div className="py-10 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">{tr("暂无匹配的活跃连接")}</div>
          ) : (
            filteredFlows.slice(0, 60).map((f) => {
              const client = resolveFlowClientDisplay(f.clientName, f.clientIp);
              const showAddrOnly = client.title === tr("未知设备") && Boolean(client.subtitle);
              const mobileClientLabel = showAddrOnly ? formatMiddleEllipsis(client.subtitle, 22) : client.title;
              return (
                <button
                  key={f.id}
                  type="button"
                  onClick={() => openFlow(f)}
                  className="flex w-full items-center justify-between gap-2.5 px-4 py-3 text-left active:bg-[var(--u5-hover)]"
                >
                  <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)]">
                    <HardwareGlyph kind={resolveGlyph(f, client.title)} size="xs" />
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="u5-mono truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                      <TargetLabel text={flowTarget(f.destination, f.port)} compact />
                    </div>
                    <div className="mt-0.5 flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      <span
                        className={`truncate ${showAddrOnly ? "u5-mono" : ""}`}
                        title={client.subtitle ? `${client.title} (${client.subtitle})` : client.title}
                      >
                        {mobileClientLabel}
                      </span>
                      <span className="shrink-0">{f.protocol}</span>
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <div className="flex flex-col items-end gap-1">
                      <span className={egressBadgeClass(f.action)}>{f.egress}</span>
                      <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                        {f.totalMb >= 1024 ? `${(f.totalMb / 1024).toFixed(2)} GB` : `${f.totalMb.toFixed(1)} MB`}
                      </span>
                    </div>
                    <ChevronRight size={14} className="shrink-0 text-[var(--u5-ink-3)]" />
                  </div>
                </button>
              );
            })
          )}
        </section>
      ) : (
        <div className="overflow-x-auto">
          <table className="u5-table w-full table-fixed">
            <colgroup>
              <col style={{ width: "18%" }} />
              <col style={{ width: "27%" }} />
              <col style={{ width: "8%" }} />
              <col style={{ width: "21%" }} />
              <col style={{ width: "12%" }} />
              <col style={{ width: "8%" }} />
              <col style={{ width: "6%" }} />
            </colgroup>
            <thead>
              <tr>
                <th>{tr("终端")}</th>
                <th>{tr("目标地址")}</th>
                <th>{tr("协议")}</th>
                <th>{tr("命中规则")}</th>
                <th>{tr("出口")}</th>
                <th className="text-right">{tr("流量")}</th>
                <th className="text-right">{tr("操作")}</th>
              </tr>
            </thead>
            <tbody>
              {filteredFlows.length === 0 ? (
                <tr>
                  <td colSpan={7} className="py-10 text-center text-[var(--u5-ink-3)]">
                    {tr("暂无匹配的活跃连接")}
                  </td>
                </tr>
              ) : (
                filteredFlows.slice(0, 80).map((f) => {
                  const client = resolveFlowClientDisplay(f.clientName, f.clientIp);
                  const formattedSub = client.subtitle ? formatMiddleEllipsis(client.subtitle, 24) : "";
                  return (
                    <tr
                      key={f.id}
                      tabIndex={0}
                      aria-label={tr("查看连接详情 {0}", flowTarget(f.destination, f.port))}
                      onClick={() => openFlow(f)}
                      onKeyDown={(e) => {
                        if (e.target !== e.currentTarget) return;
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          openFlow(f);
                        }
                      }}
                      className="group cursor-pointer focus-visible:outline-2 focus-visible:outline-offset-[-2px] focus-visible:outline-[var(--u5-blue)]"
                    >
                      <td>
                        <div className="flex min-w-0 items-center gap-2">
                          <HardwareGlyph kind={resolveGlyph(f, client.title)} size="xs" />
                          <div className="min-w-0 flex-1">
                            <div className="truncate font-medium text-[var(--u5-ink)]">{client.title}</div>
                            {formattedSub && (
                              <div
                                className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]"
                                title={client.subtitle}
                              >
                                {formattedSub}
                              </div>
                            )}
                          </div>
                        </div>
                      </td>
                      <td>
                        <div className="u5-mono truncate font-medium text-[var(--u5-ink)]">
                          <TargetLabel text={flowTarget(f.destination, f.port)} />
                        </div>
                      </td>
                      <td className="u5-mono whitespace-nowrap text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{f.protocol}</td>
                      <td className="u5-mono truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{f.ruleMatched || "MATCH"}</td>
                      <td>
                        <span className={egressBadgeClass(f.action)}>{f.egress}</span>
                      </td>
                      <td className="u5-mono whitespace-nowrap text-right">
                        <div>{f.totalMb >= 1024 ? `${(f.totalMb / 1024).toFixed(2)} GB` : `${f.totalMb.toFixed(1)} MB`}</div>
                        {f.rateMbps >= 0.05 && (
                          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)]">{fmtCompactRate(f.rateMbps)}</div>
                        )}
                      </td>
                      <td className="text-right">
                        {canCloseFlow(f) && (
                          <button
                            type="button"
                            disabled={flowsStale}
                            onClick={(e) => {
                              e.stopPropagation();
                              if (flowsStale) return;
                              void onTerminateFlow(f.id);
                            }}
                            className="whitespace-nowrap rounded-[var(--u5-r-xs)] px-2 py-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)] transition-colors group-hover:text-[var(--u5-bad)] hover:bg-[var(--u5-bad-soft)] hover:text-[var(--u5-bad)] focus-visible:bg-[var(--u5-bad-soft)] focus-visible:text-[var(--u5-bad)] disabled:cursor-not-allowed disabled:opacity-40"
                          >
                            {tr("断开")}
                          </button>
                        )}
                      </td>
                    </tr>
                  );
                })
              )}
            </tbody>
          </table>
        </div>
      )}

      <FlowDetailModal
        selectedFlow={selectedFlow}
        selectedFlowClosed={selectedFlowClosed}
        flowsStale={flowsStale}
        onClose={closeFlowModal}
        onTerminateFlow={onTerminateFlow}
      />
    </div>
  );
}
