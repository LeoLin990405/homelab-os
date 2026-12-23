import { tr } from "../../i18n/index.ts";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import {
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconSearch as Search,
} from "../../components/v5/KubaiIcons";
import { toggleAntiRandomMac, type DevicePolicyRecord } from "../../engine/policy6Api";
import { HardwareGlyph } from "../../components/HardwareGlyph";
import { ToggleSwitch } from "../../components/ui/Primitives";
import {
  DevicePolicyEditor,
  policyState,
  policySummary,
  type useDevicePolicies,
} from "../../components/v5/DevicePolicyEditor";
import { noticeClass, type DeviceEntry, type PolicyNotice } from "./policyHelpers";

function DevicePolicyRow({
  entry,
  active,
  source,
  onSelect,
}: {
  entry: DeviceEntry;
  active: boolean;
  source: ReturnType<typeof useDevicePolicies>;
  onSelect: () => void;
}) {
  const p = entry.policy;
  return (
    <button
      type="button"
      onClick={onSelect}
      className={`flex min-h-[52px] w-full items-center justify-between gap-2.5 border-b border-[var(--u5-hairline)] px-3 py-2 text-left transition last:border-b-0 ${
        active
          ? "bg-[var(--u5-selected)]"
          : "bg-transparent hover:bg-[var(--u5-hover)]"
      }`}
    >
      <div className="flex min-w-0 flex-1 items-center gap-2.5">
        <HardwareGlyph kind={entry.client.kind} size="xs" />
        <div className="min-w-0 flex-1">
          <div
            className={`truncate text-[length:var(--u5-fs-sm)] font-medium ${
              active ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)]"
            }`}
          >
            {entry.client.alias || entry.client.name}
          </div>
          <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {entry.configured
              ? `${source.failed ? tr("未确认") : policyState(source.data, p)} / ${policySummary(p)}`
              : entry.client.ip}
          </div>
        </div>
      </div>
      {entry.client.online ? (
        <span aria-label={tr("在线")} className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--u5-ok)]" />
      ) : (
        <span className="shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("离线")}</span>
      )}
    </button>
  );
}

function DevicePolicySidebar({
  devPoliciesCount,
  devSearch,
  onDevSearchChange,
  filteredDevices,
  selectedMac,
  onSelectMac,
  source,
  notice,
}: {
  devPoliciesCount: number;
  devSearch: string;
  onDevSearchChange: (q: string) => void;
  filteredDevices: DeviceEntry[];
  selectedMac: string | undefined;
  onSelectMac: (mac: string) => void;
  source: ReturnType<typeof useDevicePolicies>;
  notice: ReactNode;
}) {
  const configuredList = filteredDevices.filter((e) => e.configured);
  const otherList = filteredDevices.filter((e) => !e.configured);

  return (
    <aside className="u5-sticky-rail flex min-h-0 flex-col gap-3 !overflow-hidden border-r border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      <div className="flex items-center justify-between px-0.5">
        <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{tr("管控终端")}</span>
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("{0} 台已配置", devPoliciesCount)}</span>
      </div>

      <div className="u5-search w-full">
        <Search size={14} />
        <input
          type="text"
          value={devSearch}
          onChange={(e) => onDevSearchChange(e.target.value)}
          placeholder={tr("搜索设备名称或 IP")}
        />
      </div>

      <div className="-mx-4 flex min-h-0 flex-1 flex-col overflow-y-auto overscroll-y-contain pb-6">
        {configuredList.length > 0 && (
          <div className="flex flex-col">
            <div className="px-4 py-1.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
              {tr("已配置 ({0})", configuredList.length)}
            </div>
            <div className="border-y border-[var(--u5-hairline)] px-1">
              {configuredList.map((entry) => (
                <DevicePolicyRow
                  key={entry.mac}
                  entry={entry}
                  active={entry.mac === selectedMac}
                  source={source}
                  onSelect={() => onSelectMac(entry.mac)}
                />
              ))}
            </div>
          </div>
        )}

        {otherList.length > 0 && (
          <div className="flex flex-col">
            <div className="px-4 pt-3 pb-1.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
              {tr("其他终端 ({0})", otherList.length)}
            </div>
            <div className="border-t border-[var(--u5-hairline)] px-1">
              {otherList.map((entry) => (
                <DevicePolicyRow
                  key={entry.mac}
                  entry={entry}
                  active={entry.mac === selectedMac}
                  source={source}
                  onSelect={() => onSelectMac(entry.mac)}
                />
              ))}
            </div>
          </div>
        )}

        {filteredDevices.length === 0 && (
          <div className="px-4 py-8 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {tr("未找到匹配终端")}
          </div>
        )}
      </div>
      <div className="border-t border-[var(--u5-hairline)]">{notice}</div>
    </aside>
  );
}

interface DevicePolicyTabProps {
  compact: boolean;
  mobilePolicyNav: ReactNode;
  deviceEntries: DeviceEntry[];
  devPolicies: DevicePolicyRecord[];
  selectedMac: string;
  onSelectMac: (mac: string) => void;
  source: ReturnType<typeof useDevicePolicies>;
}

export function DevicePolicyTab({
  compact,
  mobilePolicyNav,
  deviceEntries,
  devPolicies,
  selectedMac,
  onSelectMac,
  source,
}: DevicePolicyTabProps) {
  const [devSearch, setDevSearch] = useState("");
  const [devNotice, setDevNotice] = useState<PolicyNotice | null>(null);
  const [savingDev, setSavingDev] = useState(false);
  const [mobilePickerOpen, setMobilePickerOpen] = useState(false);
  const mobilePickerRef = useRef<HTMLDivElement>(null);
  useDeferPageUpdate(savingDev);

  useEffect(() => {
    if (!mobilePickerOpen) return;
    const onDown = (e: PointerEvent) => {
      if (mobilePickerRef.current && !mobilePickerRef.current.contains(e.target as Node)) {
        setMobilePickerOpen(false);
      }
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setMobilePickerOpen(false);
    };
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("pointerdown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [mobilePickerOpen]);

  const antiRandomMac = source.data?.antiRandomMac ?? false;

  const filteredDevices = useMemo(() => {
    const q = devSearch.trim().toLowerCase();
    if (!q) return deviceEntries;
    return deviceEntries.filter(
      (e) =>
        (e.client.alias || e.client.name).toLowerCase().includes(q) ||
        e.client.ip.toLowerCase().includes(q) ||
        e.mac.toLowerCase().includes(q),
    );
  }, [deviceEntries, devSearch]);

  const handleToggleAntiRandom = async () => {
    if (savingDev) return;
    setSavingDev(true);
    try {
      const next = !antiRandomMac;
      const res = await toggleAntiRandomMac(next);
      if (res.ok) {
        await source.refresh();
        setDevNotice({ tone: "ok", text: res.kernelMessage || tr("已更新") });
      } else {
        setDevNotice({ tone: "err", text: tr("更新提醒失败") });
      }
    } finally {
      setSavingDev(false);
    }
  };

  const selectedEntry = selectedMac ? deviceEntries.find((e) => e.mac === selectedMac) : deviceEntries[0];
  const savedRecord =
    selectedEntry && source.data?.devices
      ? source.data.devices.find((d) => d.mac.toUpperCase() === selectedEntry.mac.toUpperCase())
      : undefined;
  const inlineState = savedRecord ? (source.failed ? tr("状态未知") : policyState(source.data, savedRecord)) : null;
  const inlineRuntime = savedRecord ? source.data?.runtime?.[savedRecord.mac] : undefined;

  const notice = (
    <div className="flex flex-wrap items-center justify-between gap-2 pt-3 text-[length:var(--u5-fs-sm)]">
      <span>{tr("陌生设备私有 MAC 提醒")}</span>
      <ToggleSwitch
        checked={antiRandomMac}
        disabled={!source.data?.armed || source.failed || savingDev}
        ariaLabel={tr("陌生设备私有 MAC 提醒")}
        onChange={() => void handleToggleAntiRandom()}
      />
      {devNotice && (
        <span role="status" className={noticeClass(devNotice.tone)}>
          {devNotice.text}
        </span>
      )}
    </div>
  );

  const inlineStateCls =
    inlineState === tr("已停用")
      ? "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
      : inlineState === tr("临时放行") || inlineState === tr("已启用") || inlineState === tr("限速中")
        ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
        : "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]";

  const editor = !source.data ? (
    <button type="button" className="u5-btn" onClick={source.refresh}>
      {source.failed ? tr("读取失败，重试") : tr("正在读取设备策略")}
    </button>
  ) : selectedEntry ? (
    <div
      className={
        compact
          ? "u5-m-card !overflow-visible min-w-0 p-4"
          : "w-full max-w-[740px] min-w-0 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-5"
      }
    >
      {compact ? (
        <div ref={mobilePickerRef} className="relative mb-3">
          <button
            type="button"
            aria-label={tr("选择管控终端")}
            aria-haspopup="listbox"
            aria-expanded={mobilePickerOpen}
            onClick={() => setMobilePickerOpen((v) => !v)}
            className="-mx-2 -mt-1 flex w-[calc(100%+16px)] min-w-0 items-center justify-between gap-2.5 rounded-[var(--u5-r-sm)] px-2 py-1.5 text-left transition active:bg-[var(--u5-hover)]"
          >
            <div className="flex min-w-0 flex-1 items-center gap-3">
              <HardwareGlyph kind={selectedEntry.client.kind} size="sm" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                    {selectedEntry.client.alias || selectedEntry.client.name}
                  </span>
                  {inlineState && (
                    <span
                      className={`u5-badge shrink-0 rounded-[var(--u5-r-xs)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${inlineStateCls}`}
                    >
                      {inlineState}
                    </span>
                  )}
                </div>
                <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {selectedEntry.mac} / {selectedEntry.client.ip} ({selectedEntry.client.online ? tr("在线") : tr("离线")})
                  {inlineRuntime?.usedBytes != null ? tr(" / 已用 {0} GB", (inlineRuntime.usedBytes / 1e9).toFixed(2)) : ""}
                </div>
              </div>
            </div>
            <ChevronDown
              size={16}
              className={`shrink-0 text-[var(--u5-ink-3)] transition-transform ${mobilePickerOpen ? "rotate-180" : ""}`}
            />
          </button>

          {mobilePickerOpen && deviceEntries.length > 0 && (
            <div
              role="listbox"
              aria-label={tr("可选管控终端")}
              className="absolute inset-x-0 top-full z-40 mt-2 max-h-[280px] overflow-y-auto rounded-[var(--u5-r-panel)] border border-[var(--u5-border)] bg-[var(--u5-surface)] p-1.5 shadow-[0_12px_32px_rgba(15,23,42,0.14)]"
            >
              {deviceEntries.map((entry) => {
                const isSel = entry.mac === selectedEntry.mac;
                return (
                  <button
                    key={entry.mac}
                    type="button"
                    role="option"
                    aria-selected={isSel}
                    onClick={() => {
                      onSelectMac(entry.mac);
                      setMobilePickerOpen(false);
                    }}
                    className={`flex w-full items-center justify-between gap-2.5 rounded-[var(--u5-r-sm)] px-2.5 py-2 text-left transition ${
                      isSel ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]" : "text-[var(--u5-ink)] active:bg-[var(--u5-hover)]"
                    }`}
                  >
                    <div className="flex min-w-0 flex-1 items-center gap-2.5">
                      <HardwareGlyph kind={entry.client.kind} size="xs" />
                      <div className="min-w-0 flex-1">
                        <div className={"truncate text-[length:var(--u5-fs-sm)] font-medium"}>
                          {entry.client.alias || entry.client.name}
                        </div>
                        <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {entry.configured
                            ? `${source.failed ? tr("未确认") : policyState(source.data, entry.policy)} / ${policySummary(entry.policy)}`
                            : entry.client.ip}
                        </div>
                      </div>
                    </div>
                    {isSel ? (
                      <Check size={14} className="shrink-0 text-[var(--u5-blue)]" />
                    ) : entry.client.online ? (
                      <span aria-label={tr("在线")} className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--u5-ok)]" />
                    ) : (
                      <span className="shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("离线")}</span>
                    )}
                  </button>
                );
              })}
            </div>
          )}
        </div>
      ) : (
        <div className="mb-3 flex min-w-0 items-center justify-between gap-3">
          <div className="flex min-w-0 items-center gap-3">
            <HardwareGlyph kind={selectedEntry.client.kind} size="sm" />
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <span className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                  {selectedEntry.client.alias || selectedEntry.client.name}
                </span>
                {inlineState && (
                  <span
                    className={`u5-badge shrink-0 rounded-[var(--u5-r-xs)] px-2 py-0.5 text-[length:var(--u5-fs-xs)] font-medium ${inlineStateCls}`}
                  >
                    {inlineState}
                  </span>
                )}
              </div>
              <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                {selectedEntry.mac} / {selectedEntry.client.ip}
              </div>
            </div>
          </div>
          {inlineRuntime?.usedBytes != null && (
            <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("今日已用 {0} GB", (inlineRuntime.usedBytes / 1e9).toFixed(2))}
            </span>
          )}
        </div>
      )}
      <DevicePolicyEditor key={selectedEntry.mac} client={selectedEntry.client} source={source} hideStatus />
    </div>
  ) : (
    <p role="status">{selectedMac ? tr("设备不在列表") : tr("暂无可选终端")}</p>
  );

  if (compact) {
    return (
      <div className="flex min-w-0 flex-col gap-4 px-4 py-4">
        {mobilePolicyNav}
        {editor}
        <div className="u5-m-card px-4 pb-3">{notice}</div>
      </div>
    );
  }

  return (
    <div className="grid min-h-0 flex-1 grid-cols-[284px_minmax(0,1fr)] overflow-hidden bg-[var(--u5-canvas)]">
      <DevicePolicySidebar
        devPoliciesCount={devPolicies.length}
        devSearch={devSearch}
        onDevSearchChange={setDevSearch}
        filteredDevices={filteredDevices}
        selectedMac={selectedEntry?.mac}
        onSelectMac={onSelectMac}
        source={source}
        notice={notice}
      />
      <div className="u5-pane-scroll flex min-h-0 min-w-0 flex-col items-start gap-4 px-6 py-5">
        {editor}
      </div>
    </div>
  );
}
