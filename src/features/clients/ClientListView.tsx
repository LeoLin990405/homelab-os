import { tr } from "../../i18n/index.ts";
import { Fragment, useMemo, useState } from "react";
import {
  IconChevronRight as ChevronRight,
  IconTimeMachine as TimeMachine,
  IconSearch as Search,
} from "../../components/v5/KubaiIcons";
import type { ApRadioNode, ClientDevice, NetworkSnapshot } from "../../types/network";
import { HardwareGlyph } from "../../components/HardwareGlyph";
import { deviceControlState, type ControlStatus } from "../../components/control/controlModel";
import { wifiSignalTextClass } from "../../lib/signalTone";
import { CapsuleSeg, InlineSparkline, MobileGlassHeader, OutlineSeg, SignalBars, fmtCompactRate, fmtGb } from "../../components/v5/UniFiPrimitives";
import type { ClientsSubTab } from "../../components/v5/ClientsV5";
import { groupClientsByMachine, type MachineClientGroup } from "./groupClientsByMachine";

interface ClientListViewProps {
  snap: NetworkSnapshot;
  compact: boolean;
  selectedClientId: string | null;
  control: ControlStatus | null;
  managedClient: (c: ClientDevice) => boolean;
  onSubTabChange: (tab: ClientsSubTab) => void;
  onOpenTimeline?: () => void;
  onSelectClient: (id: string) => void;
}

function BluetoothIcon({ size = 16.5, strokeWidth = 1.9 }: { size?: number; strokeWidth?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={strokeWidth}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d="m7 7 10 10-5 5V2l5 5L7 17" />
    </svg>
  );
}

function resolveClientUplink(c: ClientDevice, apNodes: ApRadioNode[]): string | undefined {
  if (c.uplinkLabel) return c.uplinkLabel;
  if (c.uplinkNodeId) {
    const matched = apNodes.find((a) => a.id === c.uplinkNodeId);
    if (matched?.name) return matched.name;
    if (c.uplinkNodeId === "router") return tr("主路由");
    return c.uplinkNodeId;
  }
  return undefined;
}

function shortenApName(raw?: string): string {
  if (!raw) return "";
  let s = raw.trim();
  const noParen = s.replace(/\s*[（(][^）)]*[）)]\s*$/, "").trim();
  if (noParen) s = noParen;
  const stripped = s
    .replace(/(?:[\s/_-]+(?:(?:wifi|wi-fi)\s*\d+|mesh|pro|max|plus|ultra|lite|router|ap|[a-z]{1,3}\d{2,5}[a-z0-9-]*))+$/i, "")
    .trim();
  return stripped || s;
}

function buildDesktopSubtitle(c: ClientDevice, displayName: string): string {
  const norm = (v?: string) => (v ?? "").trim().toLowerCase();
  const dNorm = norm(displayName);
  const ipNorm = norm(c.ip);
  const hostRaw = (c.hostname ?? "").trim();
  const hostNorm = norm(hostRaw);
  const hostBase = hostNorm.replace(/\.(lan|local)$/i, "");
  const modelRaw = (c.model ?? "").trim();
  const modelNorm = norm(modelRaw);

  const parts: string[] = [];
  const hostValid =
    hostRaw.length > 0 &&
    hostNorm !== ipNorm &&
    hostNorm !== dNorm &&
    hostBase !== dNorm;
  if (hostValid) {
    parts.push(hostRaw);
  }

  const modelValid =
    modelRaw.length > 0 &&
    modelNorm !== ipNorm &&
    modelNorm !== dNorm &&
    !dNorm.includes(modelNorm) &&
    (!hostValid || (modelNorm !== hostNorm && !hostNorm.includes(modelNorm)));
  if (modelValid) {
    parts.push(modelRaw);
  }

  if (parts.length === 0 && c.mac && norm(c.mac) !== dNorm && norm(c.mac) !== ipNorm) {
    parts.push(c.mac);
  }
  return parts.join("  ");
}

function formatMobileBand(c: ClientDevice): string {
  if (c.band === "wired") return tr("有线");
  if (c.band === "5g") return "5G";
  if (c.band === "2.4g") return "2.4G";
  if (c.band === "iot") return "IoT";
  return c.band ? c.band.toUpperCase() : "";
}

function isRawIPString(v?: string): boolean {
  const s = (v ?? "").trim();
  return /^\d{1,3}(\.\d{1,3}){3}$/.test(s);
}

function humanClientDisplayName(c: ClientDevice): string {
  const raw = (c.alias || c.name || "").trim();
  if (raw && !isRawIPString(raw)) return raw;
  const tail = c.ip?.split(".").pop() ?? "";
  if (c.model && !isRawIPString(c.model)) {
    return tail ? `${c.model} #${tail}` : c.model;
  }
  const bandLabel = c.band === "wired" ? tr("未命名有线设备") : tr("未命名无线设备");
  return tail ? `${bandLabel} #${tail}` : bandLabel;
}

function extractNicPortLabel(c: ClientDevice, fallbackIdx: number): string {
  const alias = (c.alias ?? "").trim();
  const m = alias.match(/[（(]([^）)]+)[）)]\s*$/);
  if (m && m[1].trim()) return m[1].trim();
  const band = formatMobileBand(c) || tr("有线");
  if (c.band === "wired" && typeof c.linkSpeedMbps === "number" && c.linkSpeedMbps > 0) {
    return c.linkSpeedMbps >= 1000 ? `${band} ${c.linkSpeedMbps / 1000}GbE` : `${band} ${c.linkSpeedMbps}M`;
  }
  return `${tr("网口 {0}", fallbackIdx + 1)} · ${band}`;
}

function ClientTableRow({
  client: c,
  apNodes,
  isSelected,
  isPaused,
  onSelect,
}: {
  client: ClientDevice;
  apNodes: ApRadioNode[];
  isSelected: boolean;
  isPaused: boolean;
  onSelect: () => void;
}) {
  const displayName = humanClientDisplayName(c);
  const subtitle = buildDesktopSubtitle(c, displayName);
  const uplinkText = resolveClientUplink(c, apNodes);
  const hasRx24 = typeof c.totalRxGb === "number" && Number.isFinite(c.totalRxGb);
  const hasTx24 = typeof c.totalTxGb === "number" && Number.isFinite(c.totalTxGb);
  const has24 = (hasRx24 && c.totalRxGb! > 0.0005) || (hasTx24 && c.totalTxGb! > 0.0005);
  const linkSpeed = c.linkSpeedMbps;

  return (
    <tr onClick={onSelect} className={`clickable ${isSelected ? "bg-[var(--u5-selected)]" : ""}`}>
      <td>
        <div className="flex min-w-0 items-center gap-2.5">
          <HardwareGlyph kind={c.kind} size="sm" />
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-1.5 font-medium text-[var(--u5-ink)]">
              <span className={`truncate ${c.online ? "" : "text-[var(--u5-ink-3)]"}`}>{displayName}</span>
              <span
                className={`inline-block h-1.5 w-1.5 shrink-0 rounded-full ${
                  c.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-border-strong)]"
                }`}
              />
              {isPaused && (
                <span className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">
                  {tr("已暂停")}
                </span>
              )}
            </div>
            {subtitle && (
              <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {subtitle}
              </div>
            )}
          </div>
        </div>
      </td>
      <td>
        <div className="u5-mono font-medium text-[var(--u5-blue)]">{c.ip}</div>
        {c.fixedIp && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("固定 IP")}</div>}
      </td>
      <td>
        <div className="text-[var(--u5-ink)]">{uplinkText || "—"}</div>
        <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {c.band === "wired"
            ? typeof linkSpeed === "number" && linkSpeed > 0
              ? tr("有线 {0}", linkSpeed >= 1000 ? `${linkSpeed / 1000}GbE` : `${linkSpeed}M`)
              : tr("有线直连")
            : c.ssid
              ? c.band && c.ssid.toLowerCase().includes(c.band.toLowerCase())
                ? c.ssid
                : c.band
                  ? `${c.ssid} ${c.band.toUpperCase()}`
                  : c.ssid
              : c.band
                ? c.band.toUpperCase()
                : "—"}
        </div>
      </td>
      <td className="u5-mono">
        {c.band === "wired" ? (
          <span className="text-[var(--u5-ink-2)]">{tr("100% 有线")}</span>
        ) : typeof c.signalDbm === "number" && c.signalDbm < 0 ? (
          <span className={`inline-flex items-center font-medium ${wifiSignalTextClass(c.signalDbm)}`}>
            <SignalBars dbm={c.signalDbm} />
            {c.signalDbm} dBm
          </span>
        ) : (
          <span className="text-[var(--u5-ink-3)]">-</span>
        )}
      </td>
      <td>
        <span
          className={`text-[length:var(--u5-fs-sm)] ${
            c.policy === "rule"
              ? "text-[var(--u5-ink-2)]"
              : c.policy === "direct"
                ? "text-[var(--u5-ok)]"
                : "text-[var(--u5-blue)]"
          }`}
        >
          {c.policy === "rule" ? tr("智能分流") : c.policy === "direct" ? tr("本地直连") : c.policy.toUpperCase()}
        </span>
      </td>
      <td className="u5-mono text-[length:var(--u5-fs-sm)]">
        {c.online ? (
          <div className="flex items-center gap-2">
            <InlineSparkline values={c.historyRx} upValues={c.historyTx ?? []} width={68} height={26} />
            <div className="flex min-w-[54px] flex-col leading-[1.35]">
              <span className="text-[var(--rate-up)]">↑ {fmtCompactRate(c.txMbps)}</span>
              <span className="text-[var(--rate-down)]">↓ {fmtCompactRate(c.rxMbps)}</span>
            </div>
          </div>
        ) : (
          <span className="text-[var(--u5-ink-3)]">-</span>
        )}
      </td>
      <td>
        {has24 ? (
          <div className="u5-mono flex flex-col items-end text-[length:var(--u5-fs-sm)] leading-[1.35]">
            <span className="text-[var(--u5-ink-2)]">
              <span className="mr-1 text-[var(--rate-up)]">↑</span>
              {fmtGb(c.totalTxGb)}
            </span>
            <span className="font-medium text-[var(--u5-ink)]">
              <span className="mr-1 font-normal text-[var(--rate-down)]">↓</span>
              {fmtGb(c.totalRxGb)}
            </span>
          </div>
        ) : (
          <div className="u5-mono text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">—</div>
        )}
      </td>
    </tr>
  );
}

function ClientMobileRow({
  client: c,
  apNodes,
  isPaused,
  onSelect,
}: {
  client: ClientDevice;
  apNodes: ApRadioNode[];
  isPaused: boolean;
  onSelect: () => void;
}) {
  const displayName = humanClientDisplayName(c);
  const uplinkText = resolveClientUplink(c, apNodes);
  const shortAp = shortenApName(uplinkText);
  const bandText = formatMobileBand(c);
  const mobileSub = [bandText, shortAp].filter(Boolean).join(" / ") || c.mac || "";
  const rightMetric = (() => {
    if (!c.online) {
      const hasTotal = typeof c.totalRxGb === "number" || typeof c.totalTxGb === "number";
      const total24 = hasTotal
        ? (typeof c.totalRxGb === "number" ? c.totalRxGb : 0) + (typeof c.totalTxGb === "number" ? c.totalTxGb : 0)
        : undefined;
      return (
        <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {total24 != null && total24 > 0.01 ? fmtGb(total24) : tr("离线")}
        </span>
      );
    }
    if (c.band === "wired") {
      const speed = c.linkSpeedMbps;
      const is25g = typeof speed === "number" && speed >= 2500;
      return (
        <span
          className={`u5-mono text-[length:var(--u5-fs-base)] font-medium ${
            is25g ? "text-[var(--u5-port-25g)]" : "text-[var(--u5-port-1g)]"
          }`}
        >
          {is25g ? "2.5GbE" : typeof speed === "number" && speed >= 1000 ? "GbE" : tr("有线")}
        </span>
      );
    }
    if (typeof c.signalDbm === "number" && c.signalDbm < 0) {
      return (
        <span className={`u5-mono text-[length:var(--u5-fs-base)] font-medium ${wifiSignalTextClass(c.signalDbm)}`}>
          {c.signalDbm} dBm
        </span>
      );
    }
    const liveRate =
      (typeof c.rxMbps === "number" && Number.isFinite(c.rxMbps) ? c.rxMbps : 0) +
      (typeof c.txMbps === "number" && Number.isFinite(c.txMbps) ? c.txMbps : 0);
    if (liveRate >= 0.05) {
      return <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{fmtCompactRate(liveRate)}</span>;
    }
    if (bandText) return null;
    return <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">—</span>;
  })();

  return (
    <button
      type="button"
      onClick={onSelect}
      className="flex min-h-[58px] w-full items-center gap-3 px-4 py-2.5 text-left active:bg-[var(--u5-hover)]"
    >
      <div
        className={`flex h-9 w-9 shrink-0 items-center justify-center rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)] ${
          c.online ? "" : "opacity-55"
        }`}
      >
        <HardwareGlyph kind={c.kind} size="sm" />
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5 text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink)]">
          <span className={`truncate ${c.online ? "" : "text-[var(--u5-ink-3)]"}`}>{displayName}</span>
          {isPaused && (
            <span className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">
              {tr("已暂停")}
            </span>
          )}
        </div>
        <div className="mt-0.5 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
          {mobileSub}
        </div>
      </div>
      <div className="flex shrink-0 items-center gap-1.5">
        {rightMetric}
        <ChevronRight size={15} className="text-[var(--u5-ink-3)]" />
      </div>
    </button>
  );
}

function MachineGroupRow({
  group,
  apNodes,
  expanded,
  selectedClientId,
  isClientPaused,
  onToggleExpand,
  onSelectClient,
}: {
  group: MachineClientGroup;
  apNodes: ApRadioNode[];
  expanded: boolean;
  selectedClientId: string | null;
  isClientPaused: (c: ClientDevice) => boolean;
  onToggleExpand: () => void;
  onSelectClient: (id: string) => void;
}) {
  const c = group.primary;
  const bandLabels = Array.from(new Set(group.nics.map((n) => formatMobileBand(n) || tr("有线"))));
  const nicSummary = group.nics.map((n, i) => extractNicPortLabel(n, i)).join(" · ");
  const onlineNics = group.nics.filter((n) => n.online).length;
  return (
    <Fragment>
      <tr onClick={onToggleExpand} className="clickable bg-[var(--u5-surface)]">
        <td>
          <div className="flex min-w-0 items-center gap-2.5">
            <HardwareGlyph kind={c.kind} size="sm" />
            <div className="min-w-0 flex-1">
              <div className="flex items-center gap-1.5 font-medium text-[var(--u5-ink)]">
                <span className={`truncate ${group.online ? "" : "text-[var(--u5-ink-3)]"}`}>{group.displayName}</span>
                <span
                  className={`inline-block h-1.5 w-1.5 shrink-0 rounded-full ${
                    group.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-border-strong)]"
                  }`}
                />
                <span className="u5-mono u5-badge bg-[var(--u5-selected)] text-[var(--u5-blue)]">
                  {tr("{0} 网口", group.nics.length)} {expanded ? "▾" : "▸"}
                </span>
              </div>
              <div
                className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]"
                title={group.nics.map((n) => n.ip).filter(Boolean).join(" · ")}
              >
                {nicSummary}
              </div>
            </div>
          </div>
        </td>
        <td>
          <div className="u5-mono font-medium text-[var(--u5-blue)]">{c.ip}</div>
          <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            +{group.nics.length - 1} IP ({onlineNics}/{group.nics.length})
          </div>
        </td>
        <td>
          <div className="text-[var(--u5-ink)]">{bandLabels.join(" + ")}</div>
          <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {resolveClientUplink(c, apNodes) || "—"}
          </div>
        </td>
        <td className="u5-mono">
          <span className="text-[var(--u5-ink-2)]">{tr("多网口聚合")}</span>
        </td>
        <td>
          <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
            {c.policy === "rule" ? tr("智能分流") : c.policy === "direct" ? tr("本地直连") : c.policy.toUpperCase()}
          </span>
        </td>
        <td className="u5-mono text-[length:var(--u5-fs-sm)]">
          {group.online ? (
            <div className="flex items-center gap-2">
              <InlineSparkline values={c.historyRx} upValues={c.historyTx ?? []} width={68} height={26} />
              <div className="flex min-w-[54px] flex-col leading-[1.35]">
                <span className="text-[var(--rate-up)]">↑ {fmtCompactRate(group.txMbps)}</span>
                <span className="text-[var(--rate-down)]">↓ {fmtCompactRate(group.rxMbps)}</span>
              </div>
            </div>
          ) : (
            <span className="text-[var(--u5-ink-3)]">-</span>
          )}
        </td>
        <td>
          {group.hasTraffic24h ? (
            <div className="u5-mono flex flex-col items-end text-[length:var(--u5-fs-sm)] leading-[1.35]">
              <span className="text-[var(--u5-ink-2)]">
                <span className="mr-1 text-[var(--rate-up)]">↑</span>
                {fmtGb(group.totalTxGb)}
              </span>
              <span className="font-medium text-[var(--u5-ink)]">
                <span className="mr-1 font-normal text-[var(--rate-down)]">↓</span>
                {fmtGb(group.totalRxGb)}
              </span>
            </div>
          ) : (
            <div className="u5-mono text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">—</div>
          )}
        </td>
      </tr>
      {expanded &&
        group.nics.map((nic, idx) => (
          <tr
            key={nic.id}
            onClick={() => onSelectClient(nic.id)}
            className={`clickable bg-[var(--u5-subtle)]/50 ${nic.id === selectedClientId ? "bg-[var(--u5-selected)]" : ""}`}
          >
            <td>
              <div className="flex min-w-0 items-center gap-2 pl-6">
                <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">└</span>
                <span
                  className={`inline-block h-1.5 w-1.5 shrink-0 rounded-full ${
                    nic.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-border-strong)]"
                  }`}
                />
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">
                    <span>{extractNicPortLabel(nic, idx)}</span>
                    {isClientPaused(nic) && (
                      <span className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">{tr("已暂停")}</span>
                    )}
                  </div>
                  <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{nic.mac}</div>
                </div>
              </div>
            </td>
            <td className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)]">
              {nic.ip}
              {nic.fixedIp && <div className="text-[var(--u5-ink-3)]">{tr("固定 IP")}</div>}
            </td>
            <td className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              <div>{resolveClientUplink(nic, apNodes) || "—"}</div>
              <div className="u5-mono text-[var(--u5-ink-3)]">
                {nic.band === "wired"
                  ? typeof nic.linkSpeedMbps === "number" && nic.linkSpeedMbps > 0
                    ? nic.linkSpeedMbps >= 1000
                      ? `${nic.linkSpeedMbps / 1000}GbE`
                      : `${nic.linkSpeedMbps}M`
                    : tr("有线直连")
                  : nic.ssid || nic.band?.toUpperCase() || "—"}
              </div>
            </td>
            <td className="u5-mono text-[length:var(--u5-fs-xs)]">
              {nic.band === "wired" ? (
                <span className="text-[var(--u5-ink-2)]">{tr("有线")}</span>
              ) : typeof nic.signalDbm === "number" && nic.signalDbm < 0 ? (
                <span className={wifiSignalTextClass(nic.signalDbm)}>{nic.signalDbm} dBm</span>
              ) : (
                <span className="text-[var(--u5-ink-3)]">-</span>
              )}
            </td>
            <td className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {nic.policy === "rule" ? tr("智能分流") : nic.policy === "direct" ? tr("本地直连") : nic.policy.toUpperCase()}
            </td>
            <td className="u5-mono text-[length:var(--u5-fs-xs)]">
              {nic.online ? (
                <div className="flex flex-col leading-[1.35]">
                  <span className="text-[var(--rate-up)]">↑ {fmtCompactRate(nic.txMbps)}</span>
                  <span className="text-[var(--rate-down)]">↓ {fmtCompactRate(nic.rxMbps)}</span>
                </div>
              ) : (
                <span className="text-[var(--u5-ink-3)]">-</span>
              )}
            </td>
            <td className="u5-mono text-right text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              {typeof nic.totalRxGb === "number" || typeof nic.totalTxGb === "number"
                ? fmtGb((nic.totalRxGb ?? 0) + (nic.totalTxGb ?? 0))
                : "—"}
            </td>
          </tr>
        ))}
    </Fragment>
  );
}

type ClientScope = "all" | "online" | "5g" | "2.4g" | "wired" | "managed";

export function ClientListView({
  snap,
  compact,
  selectedClientId,
  control,
  managedClient,
  onSubTabChange,
  onOpenTimeline,
  onSelectClient,
}: ClientListViewProps) {
  const [scope, setScope] = useState<ClientScope>("all");
  const [query, setQuery] = useState("");
  const [sortBy, setSortBy] = useState<"traffic" | "rate" | "name">("traffic");
  const [groupMode, setGroupMode] = useState<"machine" | "nic">("machine");
  const [expandedMachines, setExpandedMachines] = useState<Record<string, boolean>>({});

  const counts = useMemo(() => {
    const all = snap.clients.length;
    const online = snap.clients.filter((c) => c.online).length;
    const g5 = snap.clients.filter((c) => c.online && c.band === "5g").length;
    const g24 = snap.clients.filter((c) => c.online && (c.band === "2.4g" || c.band === "iot")).length;
    const wired = snap.clients.filter((c) => c.online && c.band === "wired").length;
    const managed = snap.clients.filter(managedClient).length;
    return { all, online, g5, g24, wired, managed };
  }, [snap.clients, managedClient]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return snap.clients
      .filter((c) => {
        if (scope === "online" && !c.online) return false;
        if (scope === "5g" && c.band !== "5g") return false;
        if (scope === "2.4g" && c.band !== "2.4g" && c.band !== "iot") return false;
        if (scope === "wired" && c.band !== "wired") return false;
        if (scope === "managed" && !managedClient(c)) return false;
        if (q) {
          const hay = `${c.alias || ""} ${c.name} ${c.hostname} ${c.ip} ${c.mac} ${c.model}`.toLowerCase();
          if (!hay.includes(q)) return false;
        }
        return true;
      })
      .sort((a, b) => {
        if (a.online !== b.online) return a.online ? -1 : 1;
        if (sortBy === "rate") {
          const score = (x: ClientDevice) =>
            typeof x.rxMbps === "number" || typeof x.txMbps === "number"
              ? (typeof x.rxMbps === "number" ? x.rxMbps : 0) + (typeof x.txMbps === "number" ? x.txMbps : 0)
              : -1;
          return score(b) - score(a);
        }
        if (sortBy === "name") return (a.alias || a.name).localeCompare(b.alias || b.name, "zh-CN");
        const traffic = (x: ClientDevice) =>
          typeof x.totalRxGb === "number" || typeof x.totalTxGb === "number"
            ? (typeof x.totalRxGb === "number" ? x.totalRxGb : 0) + (typeof x.totalTxGb === "number" ? x.totalTxGb : 0)
            : -1;
        return traffic(b) - traffic(a);
      });
  }, [snap.clients, scope, query, sortBy, managedClient]);

  const isClientPaused = (c: ClientDevice) =>
    control && c.mac ? deviceControlState(control, c.mac) === "paused" : Boolean(c.internetPaused);

  const machineGroups = useMemo(() => groupClientsByMachine(filtered), [filtered]);
  const multiNicCount = useMemo(
    () => machineGroups.filter((g) => g.nics.length >= 2).length,
    [machineGroups],
  );
  const toggleMachine = (key: string) =>
    setExpandedMachines((prev) => ({ ...prev, [key]: !prev[key] }));

  const onlineRows = filtered.filter((c) => c.online);
  const offlineRows = filtered.filter((c) => !c.online);

  return (
    <div className="mx-auto flex w-full max-w-[1440px] flex-col gap-4 px-4 py-4 lg:gap-6 lg:px-8 lg:py-6">
      <div className="flex flex-col gap-3 md:hidden">
        <MobileGlassHeader
          title={tr("网络终端")}
          right={
            <div className="u5-glass-pill">
              <button type="button" onClick={() => onSubTabChange("bluetooth")} aria-label={tr("蓝牙终端")} title={tr("蓝牙终端")}>
                <BluetoothIcon size={16.5} strokeWidth={1.9} />
              </button>
              <button type="button" onClick={() => onOpenTimeline?.()} aria-label={tr("时光机")} title={tr("时光机")}>
                <TimeMachine size={16.5} strokeWidth={1.9} />
              </button>
            </div>
          }
        />

        <div className="flex items-center gap-1.5">
          <div className="u5-search u5-search-raised min-w-0 flex-1">
            <Search size={15} className="shrink-0" />
            <input
                type="search"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={tr("搜索设备 / IP / MAC")}
            />
          </div>

          {(
            [
              ...(counts.g24 > 0 || scope === "2.4g" ? [{ id: "2.4g" as const, label: "2.4G", count: counts.g24 }] : []),
              { id: "managed" as const, label: tr("已管控"), count: counts.managed },
            ]
          ).map((chip) => {
            const active = scope === chip.id;
            return (
              <button
                key={chip.id}
                type="button"
                aria-pressed={active}
                onClick={() => setScope(active ? "all" : chip.id)}
                className={`inline-flex h-[var(--u5-ctrl-h)] shrink-0 items-center gap-1 rounded-[var(--u5-r-ctrl)] border px-2.5 text-[length:var(--u5-fs-sm)] whitespace-nowrap transition ${
                  active
                    ? "border-[var(--u5-blue)] bg-[var(--u5-selected)] font-medium text-[var(--u5-blue)]"
                    : "border-[var(--u5-border)] bg-[var(--u5-surface)] font-medium text-[var(--u5-ink-2)] active:bg-[var(--u5-hover)]"
                }`}
              >
                <span>{chip.label}</span>
                <span className="u5-mono text-[length:var(--u5-fs-xs)] opacity-75">{chip.count}</span>
              </button>
            );
          })}
        </div>

        <OutlineSeg<ClientScope>
          ariaLabel={tr("终端筛选")}
          value={scope}
          onChange={setScope}
          options={[
            { id: "all", label: tr("全部 ({0})", counts.all) },
            { id: "online", label: tr("在线 ({0})", counts.online) },
            ...(counts.g5 > 0 || scope === "5g" ? [{ id: "5g" as ClientScope, label: `5G (${counts.g5})` }] : []),
            { id: "wired", label: tr("有线 ({0})", counts.wired) },
          ]}
        />
      </div>

      <div className="hidden flex-wrap items-center justify-between gap-3 md:flex">
        <div className="flex flex-wrap items-center gap-2">
          <CapsuleSeg
            value={scope}
            onChange={setScope}
            options={[
              { id: "all", label: tr("全部 {0}", counts.all) },
              { id: "online", label: tr("在线 {0}", counts.online) },
              ...(counts.g5 > 0 || scope === "5g" ? [{ id: "5g" as ClientScope, label: `5G ${counts.g5}` }] : []),
              ...(counts.g24 > 0 || scope === "2.4g" ? [{ id: "2.4g" as ClientScope, label: `2.4G ${counts.g24}` }] : []),
              { id: "wired", label: tr("有线 {0}", counts.wired) },
              { id: "managed", label: tr("已管控 {0}", counts.managed) },
            ]}
          />

          <div className="u5-search w-[240px]">
            <Search size={13.5} />
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={tr("搜索设备名称 / IP / MAC")}
            />
          </div>
        </div>

        <div className="u5-mono flex items-center gap-4 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
          <span>
            {tr("全网上行")}{" "}<strong className="font-medium text-[var(--rate-up)]">{fmtCompactRate(snap.router.wan1UpMbps)}</strong>
          </span>
          <span>
            {tr("全网下行")}{" "}<strong className="font-medium text-[var(--rate-down)]">{fmtCompactRate(snap.router.wan1DownMbps)}</strong>
          </span>
          <button
            type="button"
            onClick={() => setGroupMode((m) => (m === "machine" ? "nic" : "machine"))}
            className="font-medium text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
          >
            {groupMode === "machine"
              ? multiNicCount > 0
                ? tr("按机器归队 ({0} 多网口)", multiNicCount)
                : tr("按机器归队")
              : tr("按网口平铺")}
          </button>
          <button
            type="button"
            onClick={() => setSortBy((s) => (s === "traffic" ? "rate" : s === "rate" ? "name" : "traffic"))}
            className="font-medium text-[var(--u5-blue)] hover:underline"
          >
            {sortBy === "traffic" ? tr("按累计流量 ▾") : sortBy === "rate" ? tr("按实时速率 ▾") : tr("按名称排序 ▾")}
          </button>
        </div>
      </div>

      {!compact && (
        <div className="overflow-x-auto">
          <table className="u5-tbl w-full table-fixed">
            <colgroup>
              <col style={{ width: "30%" }} />
              <col style={{ width: "12%" }} />
              <col style={{ width: "16%" }} />
              <col style={{ width: "10%" }} />
              <col style={{ width: "9%" }} />
              <col style={{ width: "13%" }} />
              <col style={{ width: "10%" }} />
            </colgroup>
            <thead>
              <tr>
                <th>{tr("终端设备")}</th>
                <th>{tr("IP 地址")}</th>
                <th>{tr("接入上联")}</th>
                <th>{tr("信号体验")}</th>
                <th>{tr("代理出口")}</th>
                <th>{tr("实时速率")}</th>
                <th className="text-right">{tr("累计流量")}</th>
              </tr>
            </thead>
            <tbody>
              {groupMode === "machine"
                ? machineGroups.map((g) =>
                    g.nics.length >= 2 ? (
                      <MachineGroupRow
                        key={g.key}
                        group={g}
                        apNodes={snap.apNodes}
                        expanded={Boolean(expandedMachines[g.key])}
                        selectedClientId={selectedClientId}
                        isClientPaused={isClientPaused}
                        onToggleExpand={() => toggleMachine(g.key)}
                        onSelectClient={onSelectClient}
                      />
                    ) : (
                      <ClientTableRow
                        key={g.primary.id}
                        client={g.primary}
                        apNodes={snap.apNodes}
                        isSelected={g.primary.id === selectedClientId}
                        isPaused={isClientPaused(g.primary)}
                        onSelect={() => onSelectClient(g.primary.id)}
                      />
                    ),
                  )
                : filtered.map((c) => (
                    <ClientTableRow
                      key={c.id}
                      client={c}
                      apNodes={snap.apNodes}
                      isSelected={c.id === selectedClientId}
                      isPaused={isClientPaused(c)}
                      onSelect={() => onSelectClient(c.id)}
                    />
                  ))}
            </tbody>
          </table>
        </div>
      )}

      {compact &&
        (filtered.length === 0 ? (
          <section className="u5-m-card px-4 py-12 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
            {tr("暂无匹配终端")}
          </section>
        ) : (
          <div className="flex flex-col gap-4">
            {onlineRows.length > 0 && (
              <section className="flex flex-col gap-2">
                <h2 className="px-1 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-3)]">{tr("在线")}</h2>
                <div className="u5-m-card divide-y divide-[var(--u5-hairline)]">
                  {onlineRows.map((c) => (
                    <ClientMobileRow
                      key={c.id}
                      client={c}
                      apNodes={snap.apNodes}
                      isPaused={isClientPaused(c)}
                      onSelect={() => onSelectClient(c.id)}
                    />
                  ))}
                </div>
              </section>
            )}
            {offlineRows.length > 0 && (
              <section className="flex flex-col gap-2">
                <h2 className="px-1 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-3)]">{tr("离线")}</h2>
                <div className="u5-m-card divide-y divide-[var(--u5-hairline)]">
                  {offlineRows.map((c) => (
                    <ClientMobileRow
                      key={c.id}
                      client={c}
                      apNodes={snap.apNodes}
                      isPaused={isClientPaused(c)}
                      onSelect={() => onSelectClient(c.id)}
                    />
                  ))}
                </div>
              </section>
            )}
          </div>
        ))}
    </div>
  );
}
