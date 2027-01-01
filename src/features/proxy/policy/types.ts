import type { MihomoMode, NetworkSnapshot, ProxyGroup, RegionPool } from "../../../types/network";
import type { LiveTrafficAnalyticsResponse } from "../../../engine/liveAdapter";
import type { ProxySubTab } from "../ProxyHelpers";

export type NodeMap = Map<string, NetworkSnapshot["usNodes"][number]>;
export type PolicySubView = "groups" | "regions" | "rules";

export interface PolicyViewSharedProps {
  snap: NetworkSnapshot;
  policySubView: PolicySubView;
  setPolicySubView: (v: PolicySubView) => void;
  policyQuery: string;
  setPolicyQuery: (q: string) => void;
  primaryPolicyGroups: ProxyGroup[];
  internalPolicyGroups: ProxyGroup[];
  filteredPolicyGroups: ProxyGroup[];
  activePolicyGroup: ProxyGroup | null;
  setSelectedPolicyGroupId: (id: string) => void;
  showInternalGroups: boolean;
  setShowInternalGroups: (fn: (v: boolean) => boolean) => void;
  regionPoolsList: RegionPool[];
  totalRules: number;
  nodeMap: NodeMap;
  selectionMap: Map<string, string>;
  switchingGroupId: string | null;
  busyAction: string | null;
  analytics24h: LiveTrafficAnalyticsResponse | null;
  analyticsLoading: boolean;
  onChangeMode: (mode: MihomoMode) => Promise<void>;
  onRunDelayTest: (groupName?: string) => Promise<void>;
  onRunUpdateRules: () => Promise<void>;
  onPickOption: (g: ProxyGroup, opt: string) => void;
  onInspectFlows?: (query: string) => void;
}
export type { ProxySubTab };
