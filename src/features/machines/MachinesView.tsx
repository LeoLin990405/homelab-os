import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { shallowEqual, telemetryStore, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { CapsuleSeg, OutlineSeg } from "../../components/v5/UniFiPrimitives";
import { ModernTooltip, notify } from "../../components/ui/RadixPrimitives";
import { SpokeHealthStrip } from "../overview/SpokeHealthStrip";
import { DiscoveryPanel } from "./DiscoveryPanel";
import { MachinesOverviewStrip } from "./MachinesOverviewStrip";
import { MachineStatusPage } from "./MachineStatusPage";
import { MachinesRankTable, type MachineSortKey } from "./MachinesRankTable";
import { RemoteDesktopView } from "../portal/RemoteDesktopView";
import { SystemUpdatesView } from "../updates/SystemUpdatesView";
import { EnergyView } from "../energy/EnergyView";
import type { FleetNode, SpokeHostDetail, SpokeNASSnapshot, SpokeThermalHost } from "../../types/network";

function powerStateHint(node: FleetNode, isStandby: boolean): string {
  if (node.online) {
    if (node.powerMode === "on-demand") {
      return tr("按需供电节点当前处于唤醒运行态，空闲后可再次休眠节能");
    }
    return tr("常驻在线节点，实时响应主路由心跳与指标采集");
  }
  if (isStandby) {
    return tr("按需休眠节点：平时低功耗待机不计入故障，需要算力或备份时可由 AI 自动唤醒");
  }
  return tr("常驻节点离线：探活未响应，请排查电源、网线或 Tailscale 连通性");
}

function MachineCardItem({
  node,
  th,
  hd,
  nas,
  onSelect,
}: {
  node: FleetNode;
  th?: SpokeThermalHost;
  hd?: SpokeHostDetail;
  nas?: SpokeNASSnapshot;
  onSelect: () => void;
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
      className="u5-tactile flex cursor-pointer flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5 text-left transition-colors hover:border-[var(--u5-border-strong)] hover:bg-[var(--u5-hover)]"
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
        <ModernTooltip content={powerStateHint(node, isStandby)}>
          <span
            className={`u5-mono u5-badge shrink-0 whitespace-nowrap ${
              node.online
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : isStandby
                  ? "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                  : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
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
        </ModernTooltip>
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
                <ModernTooltip
                  content={
                    hot >= 70
                      ? tr("当前核心温度 {0}°C，已超过 70°C 提醒线，建议留意散热与风扇策略", Math.round(hot))
                      : tr("当前核心温度 {0}°C，散热处于正常区间", Math.round(hot))
                  }
                >
                  <span className={hot >= 70 ? "cursor-help text-[var(--u5-warn)]" : "cursor-help"}>
                    {Math.round(hot)}°C
                  </span>
                </ModernTooltip>
              )}
              {svcCount > 0 && (
                <span className="text-[var(--u5-ink-3)]">
                  {tr("服务")} {svcCount}
                </span>
              )}
              {(node.failedUnits ?? 0) > 0 && (
                <ModernTooltip content={tr("该主机有 {0} 个 systemd 服务单元异常退出，点击进入详情查看", node.failedUnits!)}>
                  <span className="cursor-help text-[var(--u5-bad)]">{tr("异常单元 {0}", node.failedUnits!)}</span>
                </ModernTooltip>
              )}
              {node.crossdeskId && (
                <ModernTooltip content={tr("已绑定 CrossDesk 远程桌面，可在带外 GUI 通道接管操作")}>
                  <span className="cursor-help text-[var(--u5-ink-3)]">{tr("远程桌面")}</span>
                </ModernTooltip>
              )}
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
            <span className="truncate">{node.role || tr("网络端点监控")}</span>
            <span className="shrink-0 text-[var(--u5-ok)]">{tr("探活正常")}</span>
          </div>
        )
      ) : (
        isStandby && (
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("按需休眠中，需要时可由 AI 唤醒")}
          </div>
        )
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
  const [refreshing, setRefreshing] = useState(false);

  const handleRefreshFleet = async () => {
    setRefreshing(true);
    try {
      await telemetryStore.refreshNow(true);
      if (telemetryStore.getState().liveOffline) {
        notify.error(tr("刷新设备态势失败，请检查网关遥测连接"));
      } else {
        notify.success(tr("全网设备实时态势已刷新"));
      }
    } catch (err) {
      notify.error(tr("刷新失败：{0}", err instanceof Error ? err.message : tr("未知错误")));
    } finally {
      setRefreshing(false);
    }
  };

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

  const normalizeGroupLabel = (raw?: string) => {
    const val = (raw || "").trim();
    if (!val) return tr("其他节点");
    if (val.toLowerCase() === "iot") return tr("智能家居 / IoT");
    return val;
  };

  const groups = useMemo(() => {
    const out: string[] = [];
    for (const n of list) {
      const g = normalizeGroupLabel(n.group);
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
      if (groupFilter !== "all" && normalizeGroupLabel(n.group) !== groupFilter) return false;
      if (!q) return true;
      return [n.id, n.name, n.role, n.host, n.group, n.provider].filter(Boolean).join(" ").toLowerCase().includes(q);
    });
  }, [list, groupFilter, query]);

  const groupedVisible = useMemo(() => {
    const out: Array<{ label: string; items: typeof visible }> = [];
    const byName = new Map<string, typeof visible>();
    for (const n of visible) {
      const g = normalizeGroupLabel(n.group);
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
        <header className="flex flex-wrap items-end justify-between gap-3">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("全网设备看板")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("集中观测家庭服务器、NAS、桌面节点与云端 VPS 的实时态势，点击卡片查看详情")}
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-2">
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
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-0.5 font-medium transition-colors ${
                  viewMode === "cards" ? "bg-[var(--u5-surface)] text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"
                }`}
              >
                {tr("卡片")}
              </button>
              <button
                type="button"
                onClick={() => setViewMode("rank")}
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-0.5 font-medium transition-colors ${
                  viewMode === "rank" ? "bg-[var(--u5-surface)] text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"
                }`}
              >
                {tr("排行表")}
              </button>
            </div>
            <button
              type="button"
              disabled={refreshing}
              onClick={() => void handleRefreshFleet()}
              className="u5-btn u5-btn-secondary h-[28px] text-[length:var(--u5-fs-xs)]"
            >
              {refreshing ? tr("刷新中…") : tr("刷新")}
            </button>
          </div>
        </header>

        <MachinesOverviewStrip nodes={list} thermalByHost={thermalByHost} />

        <div className="max-w-full overflow-x-auto">
          {compact ? (
            <OutlineSeg ariaLabel={tr("机器分组筛选")} value={groupFilter} onChange={setGroupFilter} options={options} />
          ) : (
            <CapsuleSeg value={groupFilter} onChange={setGroupFilter} options={options} />
          )}
        </div>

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
          <div className="flex flex-col gap-5">
            {groupedVisible.map((grp) => (
              <section key={grp.label} className="u5-precision-card flex flex-col gap-3">
                <div className="flex items-center justify-between border-b border-[var(--u5-hairline)] pb-2 text-[length:var(--u5-fs-xs)]">
                  <span className="font-semibold text-[var(--u5-ink)]">{grp.label}</span>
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
