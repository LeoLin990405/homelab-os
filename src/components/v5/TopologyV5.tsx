import { tr } from "../../i18n/index.ts";
import { useCallback, useEffect, useMemo, useState } from "react";
import { IconSearch as Search } from "./KubaiIcons";
import type { ClientDevice, NetworkSnapshot } from "../../types/network";
import { createLiveBaseSnapshot } from "../../engine/liveAdapter";
import { fetchHomeTopology, type HomeTopologyResponse } from "../../engine/api/controlPlaneApi";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { HomeFloorplan } from "../HomeFloorplan";
import { UniFiFlowTopology, type TopologyGroupBy } from "../UniFiFlowTopology";
import { HomeFullTopologyView } from "../../features/topology/HomeFullTopologyView";
import { pruneTreeByZone, type HomeZoneScope } from "../../features/topology/homeFlowBuilder";
import { extractTopologyZones } from "../../features/topology/topologyScopeHelpers";
import { TopologyOverviewStrip, type TopologyUnifiedView } from "../../features/topology/TopologyOverviewStrip";
import { CapsuleSeg, UniFiCheckbox } from "./UniFiPrimitives";

export type TopologySubTab = "flow" | "floorplan";

const BASE_SNAP = createLiveBaseSnapshot();

const selectTopologySlice = (s: TelemetryState) => ({
  router: s.snap.router,
  apNodes: s.snap.apNodes,
  clients: s.snap.clients,
  flows: s.snap.flows,
  ports: s.snap.ports,
  wanOnline: s.snap.wanOnline,
  mihomo: s.snap.mihomo,
  proxyGroups: s.snap.proxyGroups,
  freshness: s.snap.freshness,
});

interface TopologyV5Props {
  snap?: NetworkSnapshot;
  subTab: TopologySubTab;
  onSubTabChange: (tab: TopologySubTab) => void;
  onSelectClient: (id: string) => void;
  onSelectMachine?: (id: string) => void;
  onOpenTerminal?: (hostId: string) => void;
}

type ScopeFilter =
  | "zone:all"
  | "zone:upstairs"
  | "zone:fttr"
  | "zone:vps"
  | `zone:router:${string}`
  | "wired"
  | "5g"
  | "2.4g"
  | "iot"
  | `ap:${string}`;

function isApInfra(c: ClientDevice): boolean {
  return c.kind === "router-ap" || c.kind === "mesh-ap";
}

export function TopologyV5({
  snap: snapProp,
  subTab,
  onSubTabChange,
  onSelectClient,
  onSelectMachine,
  onOpenTerminal,
}: TopologyV5Props) {
  const storeSlice = useTelemetrySlice(selectTopologySlice, shallowEqual);
  const snap = useMemo<NetworkSnapshot>(
    () => snapProp ?? { ...BASE_SNAP, ...storeSlice },
    [snapProp, storeSlice],
  );
  const compact = useCompactLayout();
  const [query, setQuery] = useState("");
  const [viewMode, setViewMode] = useState<"visual" | "list">("visual");
  const groupBy: TopologyGroupBy = "type";
  const [scope, setScope] = useState<ScopeFilter>("zone:all");
  const [filters, setFilters] = useState({ showOnline: true, showOffline: false, onlyActiveRate: false });
  const [homeState, setHomeState] = useState<{ data: HomeTopologyResponse | null; loading: boolean; err: string }>({
    data: null,
    loading: false,
    err: "",
  });

  const loadHomeTopo = useCallback((silent = false) => {
    if (!silent) {
      setHomeState((prev) => ({ ...prev, loading: true, err: "" }));
    }
    fetchHomeTopology()
      .then((data) => setHomeState({ data, loading: false, err: "" }))
      .catch((err) => {
        console.warn("Failed to load full-home topology", err);
        setHomeState((prev) => ({
          ...prev,
          loading: false,
          err: silent && prev.data ? prev.err : err instanceof Error ? err.message : tr("加载全家全景拓扑失败"),
        }));
      });
  }, []);

  // Dynamically refresh full-home topology whenever any client roams between APs, switches wired/Wi-Fi, or changes online state.
  const clientPlacementSig = useMemo(
    () =>
      snap.clients
        .map((c) => `${c.mac}:${c.online ? 1 : 0}:${c.uplinkNodeId || ""}:${c.band || ""}`)
        .sort()
        .join("|"),
    [snap.clients],
  );

  useEffect(() => {
    if (snapProp) return;
    loadHomeTopo(false);
    const timer = window.setInterval(() => loadHomeTopo(true), 15000);
    return () => window.clearInterval(timer);
  }, [snapProp, loadHomeTopo]);

  useEffect(() => {
    if (snapProp || !clientPlacementSig) return;
    const t = window.setTimeout(() => loadHomeTopo(true), 400);
    return () => window.clearTimeout(t);
  }, [snapProp, clientPlacementSig, loadHomeTopo]);

  const homeTree = homeState.data?.root ?? homeState.data?.tree ?? null;

  const nonInfraClients = useMemo(() => snap.clients.filter((c) => !isApInfra(c)), [snap.clients]);

  const counts = useMemo(() => {
    const visible = nonInfraClients.filter((c) => (c.online ? filters.showOnline : filters.showOffline));
    const apCounts: Record<string, number> = {};
    for (const ap of snap.apNodes) {
      apCounts[ap.id] = visible.filter((c) => c.uplinkNodeId === ap.id).length;
    }
    return {
      onlineTotal: nonInfraClients.filter((c) => c.online).length,
      offlineTotal: nonInfraClients.filter((c) => !c.online).length,
      visibleTotal: visible.length,
      g5: visible.filter((c) => c.band === "5g").length,
      g24: visible.filter((c) => c.band === "2.4g").length,
      iot: visible.filter((c) => c.band === "iot").length,
      wired: visible.filter((c) => c.band === "wired").length,
      apCounts,
    };
  }, [nonInfraClients, snap.apNodes, filters.showOnline, filters.showOffline]);

  const zoneOptions = useMemo(() => {
    if (!homeTree) {
      return [{ id: "zone:all" as ScopeFilter, label: tr("全屋全景"), count: counts.visibleTotal }];
    }
    return extractTopologyZones(homeTree, snap.router.gatewayIp, {
      allLabel: tr("全屋全景"),
      primaryFallback: tr("主路由区域"),
      modemFallback: tr("FTTR 光猫与节点"),
      vpsLabel: tr("云端出口 VPS"),
    }) as Array<{ id: ScopeFilter; label: string; count: number }>;
  }, [homeTree, snap.router.gatewayIp, counts.visibleTotal]);

  const linkOptions = useMemo(() => {
    const raw: Array<{ id: ScopeFilter; label: string; count: number }> = [
      { id: "wired", label: tr("有线直连"), count: counts.wired },
      { id: "5g", label: "5 GHz", count: counts.g5 },
      { id: "2.4g", label: "2.4 GHz", count: counts.g24 },
      { id: "iot", label: tr("IoT 专网"), count: counts.iot },
      ...snap.apNodes.map((ap) => ({
        id: `ap:${ap.id}` as ScopeFilter,
        label: ap.name || ap.id,
        count: counts.apCounts[ap.id] ?? 0,
      })),
    ];
    return raw.filter((item) => item.count > 0 || scope === item.id);
  }, [counts, snap.apNodes, scope]);

  const selectedApId = scope.startsWith("ap:") ? scope.slice(3) : null;
  const zoneScope: HomeZoneScope = scope.startsWith("zone:") ? (scope.slice(5) as HomeZoneScope) : "all";
  const bandFilter: "all" | "wired" | "5g" | "2.4g" | "iot" =
    scope === "wired" || scope === "5g" || scope === "2.4g" || scope === "iot" ? scope : "all";
  const useHomeVisual = Boolean(homeTree) && !selectedApId && bandFilter === "all";

  const scopedHomeData = useMemo<HomeTopologyResponse | null>(() => {
    if (!homeState.data) return null;
    if (!homeTree || zoneScope === "all") return homeState.data;
    const pruned = pruneTreeByZone(homeTree, zoneScope, snap.router.gatewayIp);
    return { ...homeState.data, root: pruned, tree: pruned };
  }, [homeState.data, homeTree, zoneScope, snap.router.gatewayIp]);

  const scopedSnap = useMemo(() => {
    if (!selectedApId) return snap;
    return {
      ...snap,
      clients: snap.clients.filter((c) => isApInfra(c) || c.uplinkNodeId === selectedApId),
    };
  }, [snap, selectedApId]);

  const activeUnifiedView: TopologyUnifiedView = subTab === "floorplan" ? "floorplan" : viewMode;
  const handleUnifiedViewChange = (next: TopologyUnifiedView) => {
    if (next === "floorplan") {
      onSubTabChange("floorplan");
    } else {
      if (subTab !== "flow") onSubTabChange("flow");
      setViewMode(next);
    }
  };

  return (
    <div className={`flex flex-col ${subTab === "flow" && !compact ? "min-h-0 flex-1 overflow-hidden" : ""}`}>
      {/* Desktop Unified Executive Dashboard Strip */}
      {!compact && (
        <TopologyOverviewStrip
          snap={snap}
          homeTree={homeTree}
          onlineClients={counts.onlineTotal}
          activeView={activeUnifiedView}
          onChangeView={handleUnifiedViewChange}
          onRefresh={loadHomeTopo}
          loading={homeState.loading}
        />
      )}

      {/* Mobile Mode & View Strip */}
      <div className="flex items-center justify-between gap-2 px-4 pt-3 pb-2 md:hidden">
        <CapsuleSeg
          value={subTab}
          onChange={onSubTabChange}
          options={[
            { id: "flow", label: tr("拓扑图") },
            { id: "floorplan", label: tr("户型图") },
          ]}
        />
        {subTab === "flow" && (
          <CapsuleSeg
            value={viewMode}
            onChange={setViewMode}
            options={[
              { id: "visual", label: tr("图形拓扑") },
              { id: "list", label: tr("层级清单") },
            ]}
          />
        )}
      </div>

      {subTab === "floorplan" ? (
        <div className="mx-auto w-full max-w-[1440px]">
          <HomeFloorplan snap={snap} onSelectClient={onSelectClient} />
        </div>
      ) : !compact ? (
        <div className="flex min-h-0 flex-1 overflow-hidden bg-[var(--u5-canvas)]">
          {/* Left Filter & View Mode Sidebar */}
          <aside className="u5-pane-scroll flex w-[192px] lg:w-[232px] shrink-0 flex-col gap-4 border-r border-[var(--u5-border)] bg-[var(--u5-surface)] p-4">
            <div className="u5-search">
              <Search size={14} className="shrink-0 text-[var(--u5-ink-3)]" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={tr("筛选终端名称 / IP")}
                aria-label={tr("筛选拓扑终端")}
              />
            </div>

            {/* Network Zones (Full-Home Topology Branches) */}
            <div className="flex flex-col gap-0.5">
              <div className="px-3 pb-1 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                {tr("网络分区")}
              </div>
              {zoneOptions.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  title={item.label}
                  onClick={() => setScope(item.id)}
                  className={`u5-side-item ${scope === item.id ? "active" : ""}`}
                >
                  <span className="truncate">{item.label}</span>
                  <span className="u5-mono ml-auto text-[length:var(--u5-fs-sm)] opacity-75">{item.count}</span>
                </button>
              ))}
            </div>

            {/* Active Link Mediums & APs (only non-empty or selected) */}
            {linkOptions.length > 0 && (
              <div className="flex flex-col gap-0.5 border-t border-[var(--u5-border)] pt-3">
                <div className="px-3 pb-1 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                  {tr("链路与无线")}
                </div>
                {linkOptions.map((item) => (
                  <button
                    key={item.id}
                    type="button"
                    title={item.label}
                    onClick={() => setScope(item.id)}
                    className={`u5-side-item ${scope === item.id ? "active" : ""}`}
                  >
                    <span className="truncate">{item.label}</span>
                    <span className="u5-mono ml-auto text-[length:var(--u5-fs-sm)] opacity-75">{item.count}</span>
                  </button>
                ))}
              </div>
            )}

            {/* Online / Offline / Active Rate Toggles */}
            <div className="flex flex-col gap-2.5 border-t border-[var(--u5-border)] px-2 pt-3">
              <div className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                {tr("终端状态筛选")}
              </div>
              <div
                onClick={() => setFilters((f) => ({ ...f, showOnline: !f.showOnline }))}
                className="flex cursor-pointer select-none items-center justify-between text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
              >
                <span className="inline-flex items-center gap-2">
                  <UniFiCheckbox
                    checked={filters.showOnline}
                    onChange={(v) => setFilters((f) => ({ ...f, showOnline: v }))}
                    ariaLabel={tr("显示在线设备")}
                  />
                  <span>{tr("在线终端 ({0})", counts.onlineTotal)}</span>
                </span>
                <span className="h-2 w-2 rounded-full bg-[var(--u5-ok)]" />
              </div>
              <div
                onClick={() => setFilters((f) => ({ ...f, showOffline: !f.showOffline }))}
                className="flex cursor-pointer select-none items-center justify-between text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
              >
                <span className="inline-flex items-center gap-2">
                  <UniFiCheckbox
                    checked={filters.showOffline}
                    onChange={(v) => setFilters((f) => ({ ...f, showOffline: v }))}
                    ariaLabel={tr("显示离线设备")}
                  />
                  <span>{tr("离线终端 ({0})", counts.offlineTotal)}</span>
                </span>
                <span className="h-2 w-2 rounded-full bg-[var(--u5-offline)]" />
              </div>
              <div
                onClick={() => setFilters((f) => ({ ...f, onlyActiveRate: !f.onlyActiveRate }))}
                className="flex cursor-pointer select-none items-center justify-between pt-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
              >
                <span className="inline-flex items-center gap-2">
                  <UniFiCheckbox
                    checked={filters.onlyActiveRate}
                    onChange={(v) => setFilters((f) => ({ ...f, onlyActiveRate: v }))}
                    ariaLabel={tr("仅看实时活跃流量")}
                  />
                  <span>{tr("仅看实时活跃流量")}</span>
                </span>
              </div>
            </div>

            <div className="mt-auto space-y-1.5 border-t border-[var(--u5-border)] px-2 pt-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <div className="flex items-center gap-2">
                <span className="h-2 w-2 rounded-full bg-[var(--rate-up)]" />
                <span>{tr("上行流速粒子")}</span>
              </div>
              <div className="flex items-center gap-2">
                <span className="h-2 w-2 rounded-full bg-[var(--rate-down)]" />
                <span>{tr("下行流速粒子")}</span>
              </div>
            </div>
          </aside>

          {/* Right Pane: Full-Home Visual Flow Canvas OR Embedded Hierarchical List */}
          <div className="flex min-w-0 flex-1 flex-col overflow-hidden bg-[var(--u5-canvas)]">
            {viewMode === "list" ? (
              <HomeFullTopologyView
                externalData={scopedHomeData}
                externalLoading={homeState.loading}
                externalErr={homeState.err}
                externalQuery={query}
                onExternalRefresh={loadHomeTopo}
                onSelectMachine={onSelectMachine}
                onOpenTerminal={onOpenTerminal}
              />
            ) : (
              <UniFiFlowTopology
                snap={scopedSnap}
                homeTopology={useHomeVisual ? homeTree : null}
                zoneScope={zoneScope}
                groupBy={groupBy}
                bandFilter={bandFilter}
                query={query}
                showOnline={filters.showOnline}
                showOffline={filters.showOffline}
                onlyActiveRate={filters.onlyActiveRate}
                onSelectClient={onSelectClient}
                onSelectMachine={onSelectMachine}
              />
            )}
          </div>
        </div>
      ) : viewMode === "list" ? (
        <HomeFullTopologyView
          externalData={scopedHomeData}
          externalLoading={homeState.loading}
          externalErr={homeState.err}
          externalQuery={query}
          onExternalRefresh={loadHomeTopo}
          onSelectMachine={onSelectMachine}
          onOpenTerminal={onOpenTerminal}
        />
      ) : (
        <div className="flex h-[calc(100dvh-132px-env(safe-area-inset-top)-env(safe-area-inset-bottom))] min-h-[420px] flex-col bg-[var(--u5-canvas)]">
          <UniFiFlowTopology
            snap={snap}
            groupBy={groupBy}
            bandFilter="all"
            query=""
            onSelectClient={onSelectClient}
          />
        </div>
      )}
    </div>
  );
}
