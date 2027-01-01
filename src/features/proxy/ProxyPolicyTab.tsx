import { useEffect, useMemo, useState } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import type { MihomoMode, NetworkSnapshot, ProxyGroup } from "../../types/network";
import {
  fetchLiveTrafficAnalytics,
  type LiveTrafficAnalyticsResponse,
} from "../../engine/liveAdapter";
import { defaultExpanded, isInternalOrAutoGroup } from "../../engine/monitor";
import { isRegionPoolEntry, type ProxySubTab } from "./ProxyHelpers";
import { PolicyDesktopView } from "./policy/PolicyDesktopView";
import { PolicyMobileView } from "./policy/PolicyMobileView";
import type { PolicySubView, PolicyViewSharedProps } from "./policy/types";

interface ProxyPolicyTabProps {
  snap: NetworkSnapshot;
  compact: boolean;
  totalRules: number;
  busyAction: string | null;
  onSubTabChange: (tab: ProxySubTab) => void;
  onChangeMode: (mode: MihomoMode) => Promise<void>;
  onSelectProxy: (group: string, node: string) => Promise<void>;
  onRunDelayTest: (groupName?: string) => Promise<void>;
  onRunUpdateRules: () => Promise<void>;
  onInspectFlows?: (query: string) => void;
}

export function ProxyPolicyTab({
  snap,
  compact,
  totalRules,
  busyAction,
  onSubTabChange,
  onChangeMode,
  onSelectProxy,
  onRunDelayTest,
  onRunUpdateRules,
  onInspectFlows,
}: ProxyPolicyTabProps) {
  const [policySubView, setPolicySubView] = useState<PolicySubView>("groups");
  const [policyQuery, setPolicyQuery] = useState("");
  const [selectedPolicyGroupId, setSelectedPolicyGroupId] = useState("");
  const [openGroups, setOpenGroups] = useState<Record<string, boolean>>({});
  const [showInternalGroups, setShowInternalGroups] = useState(false);
  const [switchingGroupId, setSwitchingGroupId] = useState<string | null>(null);
  const [bulkOpen, setBulkOpen] = useState(false);
  const [analytics24h, setAnalytics24h] = useState<{ data: LiveTrafficAnalyticsResponse | null; loading: boolean }>({
    data: null,
    loading: true,
  });
  useDeferPageUpdate(bulkOpen || !!busyAction);

  useEffect(() => {
    if (compact) return;
    const ctrl = new AbortController();
    void fetchLiveTrafficAnalytics("24h", "", "", ctrl.signal).then((res) => {
      if (ctrl.signal.aborted) return;
      setAnalytics24h({ data: res && res.ok ? res : null, loading: false });
    });
    return () => ctrl.abort();
  }, [compact]);

  const nodeMap = useMemo(() => new Map(snap.usNodes.map((n) => [n.name, n])), [snap.usNodes]);
  const selectionMap = useMemo(
    () => new Map(snap.proxyGroups.map((g) => [g.name, g.selected])),
    [snap.proxyGroups],
  );
  const primaryPolicyGroups = useMemo(
    () => snap.proxyGroups.filter((g) => !isInternalOrAutoGroup(g)),
    [snap.proxyGroups],
  );
  const internalPolicyGroups = useMemo(
    () => snap.proxyGroups.filter(isInternalOrAutoGroup),
    [snap.proxyGroups],
  );
  const filteredPolicyGroups = useMemo(() => {
    const q = policyQuery.trim().toLowerCase();
    const base = showInternalGroups || q ? [...primaryPolicyGroups, ...internalPolicyGroups] : primaryPolicyGroups;
    if (!q) return base;
    return base.filter(
      (g) =>
        g.name.toLowerCase().includes(q) ||
        g.selected.toLowerCase().includes(q) ||
        g.options.some((opt) => opt.toLowerCase().includes(q)),
    );
  }, [primaryPolicyGroups, internalPolicyGroups, showInternalGroups, policyQuery]);

  const regionPoolsList = useMemo(() => {
    const filtered = snap.regionPools.filter(isRegionPoolEntry);
    return filtered.length > 0 ? filtered : snap.regionPools;
  }, [snap.regionPools]);

  const activePolicyGroup: ProxyGroup | null =
    filteredPolicyGroups.find((g) => g.id === selectedPolicyGroupId) ??
    filteredPolicyGroups.find((g) => defaultExpanded(g)) ??
    filteredPolicyGroups[0] ??
    null;

  const handlePickOption = (group: ProxyGroup, opt: string) => {
    if (switchingGroupId || group.mode !== "select" || group.selected === opt) return;
    setSwitchingGroupId(group.id);
    void onSelectProxy(group.name, opt).finally(() => {
      setSwitchingGroupId(null);
    });
  };

  const shared: PolicyViewSharedProps = {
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
    analytics24h: analytics24h.data,
    analyticsLoading: analytics24h.loading,
    onChangeMode,
    onRunDelayTest,
    onRunUpdateRules,
    onPickOption: handlePickOption,
    onInspectFlows,
  };

  return compact ? (
    <PolicyMobileView
      {...shared}
      openGroups={openGroups}
      setOpenGroups={setOpenGroups}
      bulkOpen={bulkOpen}
      setBulkOpen={setBulkOpen}
      onSubTabChange={onSubTabChange}
    />
  ) : (
    <PolicyDesktopView {...shared} />
  );
}
