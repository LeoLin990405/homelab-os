import { tr } from "../../i18n/index.ts";
import { useCallback, useEffect, useMemo, useState } from "react";
import { IconSearch as Search } from "./KubaiIcons";
import type { NetworkSnapshot } from "../../types/network";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { fetchZoneFirewall, type ZoneFirewallRule } from "../../engine/policy6Api";
import { MobileGlassHeader, OutlineSeg } from "./UniFiPrimitives";
import { useDevicePolicies } from "./DevicePolicyEditor";
import {
  buildDeviceEntries,
  summarizeCell,
  zoneState,
  type PolicySubTab,
} from "../../features/policy/policyHelpers";
import { ZoneMatrixTab } from "../../features/policy/ZoneMatrixTab";
import { UnifiedPolicyTab } from "../../features/policy/UnifiedPolicyTab";
import { DevicePolicyTab } from "../../features/policy/DevicePolicyTab";

export type { PolicySubTab };
export { summarizeCell, zoneState };

const selectPolicySlice = (s: TelemetryState) => ({
  clients: s.snap.clients,
  firewallRules: s.snap.firewallRules,
});

interface PolicyV5Props {
  snap?: NetworkSnapshot;
  subTab: PolicySubTab;
  initialMac?: string;
  onSubTabChange: (tab: PolicySubTab) => void;
}

export function PolicyV5({ snap, subTab, initialMac = "", onSubTabChange }: PolicyV5Props) {
  const storeSlice = useTelemetrySlice(selectPolicySlice, shallowEqual);
  const clients = snap ? snap.clients : storeSlice.clients;
  const compact = useCompactLayout();
  const [zoneRead, setZoneRead] = useState<"loading" | "ok" | "failed">("loading");
  const [zoneRules, setZoneRules] = useState<ZoneFirewallRule[]>([]);
  const [iotCount, setIotCount] = useState(0);
  const [selectedMac, setSelectedMac] = useState(() => initialMac.toUpperCase());

  const source = useDevicePolicies(subTab !== "zones");
  const devPolicies = useMemo(() => source.data?.devices ?? [], [source.data]);

  const loadAll = useCallback(async (signal?: AbortSignal) => {
    const z = await fetchZoneFirewall(signal);
    if (signal?.aborted) return;
    if (z && Array.isArray(z.rules)) {
      setZoneRead("ok");
      setZoneRules(z.rules);
      setIotCount(z.iotCount);
    } else {
      setZoneRead("failed");
    }
  }, []);

  useEffect(() => {
    const ctl = new AbortController();
    void loadAll(ctl.signal);
    return () => ctl.abort();
  }, [loadAll]);

  const deviceEntries = useMemo(
    () => buildDeviceEntries(clients, devPolicies),
    [clients, devPolicies],
  );

  useEffect(() => {
    if (subTab !== "device" || !source.data || !deviceEntries.length) return;
    if (!selectedMac) setSelectedMac(deviceEntries[0].mac);
  }, [deviceEntries, selectedMac, source.data, subTab]);

  const mobilePolicyNav = compact ? (
    <div className="flex flex-col gap-3">
      <MobileGlassHeader
        title={tr("安全与管控")}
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
        ariaLabel={tr("策略页面切换")}
        value={subTab}
        onChange={onSubTabChange}
        options={[
          { id: "zones", label: tr("安全域") },
          { id: "unified", label: tr("策略总览") },
          { id: "device", label: tr("终端限速") },
        ]}
      />
    </div>
  ) : null;

  if (subTab === "zones" && zoneRead !== "ok") {
    return (
      <div role="tabpanel" aria-label={tr("安全域矩阵")} className="flex min-h-0 flex-1 flex-col">
        <div role="status" className="u5-page text-[length:var(--u5-fs-base)] text-[var(--u5-ink-2)]">
          {zoneRead === "loading" ? tr("正在读取安全域…") : tr("安全域状态未知，请刷新重试")}
        </div>
      </div>
    );
  }

  if (subTab === "zones") {
    return (
      <div role="tabpanel" aria-label={tr("安全域矩阵")} className="w-full">
        <ZoneMatrixTab
          compact={compact}
          mobilePolicyNav={mobilePolicyNav}
          zoneRules={zoneRules}
          iotCount={iotCount}
          onZoneRulesChange={setZoneRules}
        />
      </div>
    );
  }

  if (subTab === "unified") {
    return (
      <div role="tabpanel" aria-label={tr("策略总表")} className="w-full">
        <UnifiedPolicyTab
          compact={compact}
          mobilePolicyNav={mobilePolicyNav}
          zoneRead={zoneRead}
          zoneRules={zoneRules}
          devPolicies={devPolicies}
          source={source}
        />
      </div>
    );
  }

  return (
    <div role="tabpanel" aria-label={tr("设备限速")} className="flex min-h-0 flex-1 flex-col">
      <DevicePolicyTab
        compact={compact}
        mobilePolicyNav={mobilePolicyNav}
        deviceEntries={deviceEntries}
        devPolicies={devPolicies}
        selectedMac={selectedMac}
        onSelectMac={setSelectedMac}
        source={source}
      />
    </div>
  );
}
