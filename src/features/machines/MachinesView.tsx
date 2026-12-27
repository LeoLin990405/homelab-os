import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { CapsuleSeg, OutlineSeg } from "../../components/v5/UniFiPrimitives";
import { SpokeHealthStrip } from "../overview/SpokeHealthStrip";
import { DiscoveryPanel } from "./DiscoveryPanel";
import { MachineStatusPage } from "./MachineStatusPage";
import { MachinesRankTable, type MachineSortKey } from "./MachinesRankTable";
import { RemoteDesktopView } from "../portal/RemoteDesktopView";
import { SystemUpdatesView } from "../updates/SystemUpdatesView";
import { EnergyView } from "../energy/EnergyView";
import type { FleetNode, SpokeHostDetail, SpokeNASSnapshot, SpokeThermalHost } from "../../types/network";

function MachineCardItem({
  node,
  th,
  hd,
  nas,
  onSelect,
  onOpenTerminal,
  onOpenPortal,
}: {
  node: FleetNode;
  th?: SpokeThermalHost;
  hd?: SpokeHostDetail;
  nas?: SpokeNASSnapshot;
  onSelect: () => void;
  onOpenTerminal?: () => void;
  onOpenPortal?: () => void;
}) {
  const isStandby = !node.online && node.powerMode === "on-demand";
  const hot = node.maxTempC ?? node.tempC ?? th?.cpuMaxC;
  const memUsed = node.memUsedGb ?? hd?.memUsedGb;
  const memTotal = node.memTotalGb ?? hd?.memTotalGb;
  const memPct =
    typeof memUsed === "number" && typeof memTotal === "number" && memTotal > 0
      ? Math.min(100, Math.round((memUsed / memTotal) * 100))
      : null;
  const topVol =
    (node.volumes ?? [])[0] ??
    (hd?.diskTotalGb && hd.diskTotalGb > 0
      ? {
          mount: "/",
          usedGb: hd.diskUsedGb ?? 0,
          totalGb: hd.diskTotalGb,
          usedPct: hd.diskPct ?? Math.round(((hd.diskUsedGb ?? 0) / hd.diskTotalGb) * 100),
        }
      : undefined);
  const svcCount = Math.max(
    hd?.services?.length ?? 0,
    (node.services?.length ?? 0) + (nas?.services?.length ?? 0) + (nas?.containers?.length ?? 0),
  );
  const hasMetrics =
    typeof (node.load1 ?? hd?.load1) === "number" ||
    typeof hot === "number" ||
    memPct !== null ||
    Boolean(topVol) ||
    svcCount > 0;
  const canTerm = Boolean(onOpenTerminal && node.online && !(node.tags ?? []).includes("ap"));
  const canWeb = Boolean(onOpenPortal && node.webUrl && /^https?:\/\//i.test(node.webUrl));

  return (
    <div
      role="button"
      tabIndex={0}
      onClick={onSelect}
      onKeyDown={(e) => {
        if (e.key === "Enter" || e.key === " ") {
          e.preventDefault();
          onSelect();
        }
      }}
      className="u5-tactile flex cursor-pointer flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5 text-left hover:border-[var(--u5-border-strong)] hover:bg-[var(--u5-hover)]"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="flex min-w-0 items-center gap-2">
          <span
            className={`mt-0.5 h-2 w-2 shrink-0 rounded-full ${
              node.online
                ? typeof hot === "number" && hot >= 70
                  ? "bg-[var(--u5-warn)]"
                  : "bg-[var(--u5-ok)]"
                : isStandby
                  ? "bg-[var(--u5-offline)]"
                  : "bg-[var(--u5-bad)]"
            }`}
          />
          <div className="min-w-0">
            <div className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {node.name}
            </div>
            <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]" title={node.host}>
              {[
                node.role || node.group || node.host,
                (node.interfaces?.length ?? 0) >= 2 ? tr("{0} 网口", node.interfaces!.length) : "",
                node.provider,
              ]
                .filter(Boolean)
                .join(" · ")}
            </div>
          </div>
        </div>
        <span
          className={`u5-mono shrink-0 whitespace-nowrap text-[length:var(--u5-fs-xs)] ${
            node.online ? "text-[var(--u5-ok)]" : isStandby ? "text-[var(--u5-ink-3)]" : "text-[var(--u5-bad)]"
          }`}
        >
          {node.online
            ? typeof node.latencyMs === "number"
              ? `${node.latencyMs.toFixed(0)}ms`
              : tr("在线")
            : isStandby
              ? tr("按需休眠")
              : tr("离线")}
        </span>
      </div>

      {node.online ? (
        hasMetrics ? (
          <div className="flex flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              {typeof (node.load1 ?? hd?.load1) === "number" && (
                <span>
                  {tr("负载")} {(node.load1 ?? hd!.load1!).toFixed(2)}
                </span>
              )}
              {typeof hot === "number" && (
                <span className={hot >= 70 ? "text-[var(--u5-warn)]" : undefined}>{Math.round(hot)}°C</span>
              )}
              {svcCount > 0 && (
                <span className="text-[var(--u5-ink-3)]">
                  {tr("服务")} {svcCount}
                </span>
              )}
              {(node.failedUnits ?? 0) > 0 && (
                <span className="text-[var(--u5-bad)]">{tr("异常单元 {0}", node.failedUnits!)}</span>
              )}
              {node.crossdeskId && <span className="text-[var(--u5-ink-3)]">CD</span>}
            </div>

            {(memPct !== null || topVol) && (
              <div className="grid grid-cols-2 gap-2.5 pt-0.5">
                {memPct !== null && (
                  <div className="flex flex-col gap-1">
                    <div className="flex justify-between u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      <span>{tr("内存")}</span>
                      <span>{memPct}%</span>
                    </div>
                    <div className="u5-meter-track">
                      <div
                        className={`u5-meter-fill ${memPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-blue)]"}`}
                        style={{ transform: `scaleX(${Math.max(0.03, memPct / 100)})` }}
                      />
                    </div>
                  </div>
                )}
                {topVol && (
                  <div className="flex flex-col gap-1">
                    <div className="flex justify-between gap-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      <span className="truncate">{topVol.mount === "/" ? tr("系统盘") : topVol.mount}</span>
                      <span className="shrink-0 whitespace-nowrap">
                        {formatGb(topVol.usedGb)}/{formatGb(topVol.totalGb)}
                      </span>
                    </div>
                    <div className="u5-meter-track">
                      <div
                        className={`u5-meter-fill ${topVol.usedPct >= 85 ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-ok)]"}`}
                        style={{ transform: `scaleX(${Math.max(0.03, Math.min(1, topVol.usedPct / 100))})` }}
                      />
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>
        ) : (
          <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span className="truncate">{node.role || tr("网络 / Web 端点探活")}</span>
            <span className="u5-mono shrink-0 text-[var(--u5-ok)]">HTTP OK</span>
          </div>
        )
      ) : (
        isStandby &&
        node.mac && (
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("点击进入状态页 / WoL 唤醒")}
          </div>
        )
      )}

      {(canTerm || canWeb) && (
        <div className="flex items-center gap-1.5 border-t border-[var(--u5-hairline)] pt-2">
          {canTerm && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onOpenTerminal?.();
              }}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
            >
              {tr("终端")}
            </button>
          )}
          {canWeb && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onOpenPortal?.();
              }}
              className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
            >
              {tr("工作台")}
            </button>
          )}
        </div>
      )}
    </div>
  );
}

const selectMachinesSlice = (s: TelemetryState) => ({
  fleetNodes: s.snap.fleetNodes,
  spoke: s.snap.spoke,
});

function formatGb(gb: number): string {
  return gb >= 1024 ? `${(gb / 1024).toFixed(1)}T` : `${gb >= 100 ? Math.round(gb) : gb.toFixed(1)}G`;
}

export function MachinesView({
  compact,
  tab = "main",
  machineId,
  autoTriageMachine,
  onClearAutoTriage,
  onSelectMachine,
  onOpenPortal,
  onOpenTerminal,
}: {
  compact: boolean;
  tab?: string;
  machineId?: string | null;
  autoTriageMachine?: string | null;
  onClearAutoTriage?: () => void;
  onSelectMachine: (id: string | null) => void;
  onOpenPortal?: (appId: string) => void;
  onOpenTerminal?: (hostId: string) => void;
}) {
  const { fleetNodes, spoke } = useTelemetrySlice(selectMachinesSlice, shallowEqual);
  const [groupFilter, setGroupFilter] = useState("all");
  const [query, setQuery] = useState("");
  const [viewMode, setViewMode] = useState<"cards" | "rank">("cards");
  const [sortBy, setSortBy] = useState<MachineSortKey>("load");

  const list = useMemo(() => fleetNodes ?? [], [fleetNodes]);
  const thermalByHost = useMemo(() => {
    const m = new Map<string, NonNullable<NonNullable<typeof spoke>["thermal"]>[number]>();
    for (const t of spoke?.thermal ?? []) {
      const k = t.host.toLowerCase();
      m.set(k, t);
      if (k.endsWith("-direct")) m.set(k.slice(0, -7), t);
    }
    return m;
  }, [spoke?.thermal]);
  const opsByHost = useMemo(() => {
    const m = new Map<string, NonNullable<NonNullable<typeof spoke>["ops"]>[number]>();
    for (const o of spoke?.ops ?? []) {
      const k = o.host.toLowerCase();
      m.set(k, o);
      if (k.endsWith("-direct")) m.set(k.slice(0, -7), o);
    }
    return m;
  }, [spoke?.ops]);
  const hostDetailById = useMemo(
    () => new Map((spoke?.hosts ?? []).map((h) => [h.hostId.toLowerCase(), h])),
    [spoke?.hosts],
  );
  const nasById = useMemo(
    () => new Map((spoke?.nas ?? []).map((n) => [n.profile.toLowerCase(), n])),
    [spoke?.nas],
  );

  const groups = useMemo(() => {
    const out: string[] = [];
    for (const n of list) {
      const g = n.group || tr("其他节点");
      if (!out.includes(g)) out.push(g);
    }
    return out;
  }, [list]);

  const options = useMemo(
    () => [{ id: "all", label: tr("全部") }, ...groups.map((g) => ({ id: g, label: g }))],
    [groups],
  );

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    return list.filter((n) => {
      if (groupFilter !== "all" && (n.group || tr("其他节点")) !== groupFilter) return false;
      if (!q) return true;
      return [n.id, n.name, n.role, n.host, n.group, n.provider].filter(Boolean).join(" ").toLowerCase().includes(q);
    });
  }, [list, groupFilter, query]);

  const groupedVisible = useMemo(() => {
    const out: Array<{ label: string; items: typeof visible }> = [];
    const byName = new Map<string, typeof visible>();
    for (const n of visible) {
      const g = n.group || tr("其他节点");
      let bucket = byName.get(g);
      if (!bucket) {
        bucket = [];
        byName.set(g, bucket);
        out.push({ label: g, items: bucket });
      }
      bucket.push(n);
    }
    return out;
  }, [visible]);

  const activeNode = useMemo(
    () => (machineId ? list.find((n) => n.id.toLowerCase() === machineId.toLowerCase()) ?? null : null),
    [list, machineId],
  );

  if (tab === "desktop" && !activeNode) {
    return <RemoteDesktopView compact={compact} onOpenTerminal={onOpenTerminal} />;
  }

  if (tab === "updates" && !activeNode) {
    return <SystemUpdatesView onSelectMachine={onSelectMachine} onOpenTerminal={onOpenTerminal} />;
  }

  if (tab === "energy" && !activeNode) {
    return <EnergyView onOpenPortal={onOpenPortal} />;
  }

  if (activeNode) {
    const lowId = activeNode.id.toLowerCase();
    const attachedLonghorn = (spoke?.k3s?.longhorn ?? []).filter(
      (lv) => lv.node && (lv.node.toLowerCase() === lowId || lv.node.toLowerCase().includes(lowId)),
    );
    return (
      <MachineStatusPage
        node={activeNode}
        hostDetail={hostDetailById.get(lowId)}
        thermal={thermalByHost.get(lowId)}
        ops={opsByHost.get(lowId)}
        nas={nasById.get(lowId)}
        longhorn={attachedLonghorn}
        autoTriage={Boolean(autoTriageMachine && autoTriageMachine.toLowerCase() === lowId)}
        onConsumedAutoTriage={onClearAutoTriage}
        onOpenPortal={onOpenPortal ? () => onOpenPortal(activeNode.id) : undefined}
        onOpenTerminal={onOpenTerminal ? () => onOpenTerminal(activeNode.id) : undefined}
        onBack={() => onSelectMachine(null)}
      />
    );
  }

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--u5-hairline)] pb-4">
          <div className="flex items-center gap-3">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("全网机器矩阵")}
            </h1>
            <span className="u5-mono u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
              {tr("{0}/{1} 在线", list.filter((n) => n.online).length, list.length)}
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-2.5">
            <input
              type="search"
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder={tr("筛选主机 / IP / 角色")}
              className="u5-input h-[28px] w-[180px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
            />
            <div className="flex items-center gap-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-0.5 text-[length:var(--u5-fs-xs)]">
              <button
                type="button"
                onClick={() => setViewMode("cards")}
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-0.5 font-medium ${
                  viewMode === "cards" ? "bg-[var(--u5-surface)] text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"
                }`}
              >
                {tr("卡片")}
              </button>
              <button
                type="button"
                onClick={() => setViewMode("rank")}
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-0.5 font-medium ${
                  viewMode === "rank" ? "bg-[var(--u5-surface)] text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"
                }`}
              >
                {tr("排行表")}
              </button>
            </div>
            <div className="max-w-full overflow-x-auto">
              {compact ? (
                <OutlineSeg ariaLabel={tr("机器分组筛选")} value={groupFilter} onChange={setGroupFilter} options={options} />
              ) : (
                <CapsuleSeg value={groupFilter} onChange={setGroupFilter} options={options} />
              )}
            </div>
          </div>
        </header>

        <DiscoveryPanel />

        {viewMode === "rank" ? (
          <MachinesRankTable
            nodes={visible}
            sortBy={sortBy}
            onChangeSort={setSortBy}
            hostDetailById={hostDetailById}
            thermalByHost={thermalByHost}
            nasById={nasById}
            onSelectMachine={onSelectMachine}
          />
        ) : (
          <div className="flex flex-col gap-6">
          {groupedVisible.map((grp) => (
            <section key={grp.label} className="flex flex-col gap-2.5">
              <div className="flex items-center justify-between border-b border-[var(--u5-hairline)] pb-1.5 text-[length:var(--u5-fs-xs)]">
                <span className="font-semibold text-[var(--u5-ink-2)]">{grp.label}</span>
                <span className="u5-mono text-[var(--u5-ink-3)]">
                  {grp.items.filter((i) => i.online).length}/{grp.items.length}
                </span>
              </div>

              <div className="grid grid-cols-1 gap-2.5 md:grid-cols-2 xl:grid-cols-3">
                {grp.items.map((node) => {
                  const lowId = node.id.toLowerCase();
                  return (
                    <MachineCardItem
                      key={node.id}
                      node={node}
                      th={thermalByHost.get(lowId)}
                      hd={hostDetailById.get(lowId)}
                      nas={nasById.get(lowId)}
                      onSelect={() => onSelectMachine(node.id)}
                      onOpenTerminal={onOpenTerminal ? () => onOpenTerminal(node.id) : undefined}
                      onOpenPortal={onOpenPortal ? () => onOpenPortal(node.id) : undefined}
                    />
                  );
                })}
              </div>
            </section>
          ))}
        </div>
        )}

        {groupFilter === "all" && !query.trim() && <SpokeHealthStrip spoke={spoke} compact={compact} />}
      </div>
    </div>
  );
}
