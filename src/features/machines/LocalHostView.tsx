import { useMemo } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode } from "../../types/network";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { MachineStatusPage } from "./MachineStatusPage";
import { M5WorkstationCockpit } from "./M5WorkstationCockpit";

const selectLocalSlice = (s: TelemetryState) => ({
  fleetNodes: s.snap.fleetNodes,
  spoke: s.snap.spoke,
});

export function LocalHostView({
  subTab,
  onSelectSubTab,
  onOpenMachine,
  onOpenMachines,
  onOpenTerminal,
}: {
  subTab?: string;
  onSelectSubTab?: (tab: string) => void;
  onOpenMachine: (machineId: string) => void;
  onOpenMachines: () => void;
  onOpenTerminal?: (hostId: string) => void;
}) {
  const { fleetNodes, spoke } = useTelemetrySlice(selectLocalSlice, shallowEqual);
  const list = useMemo(() => fleetNodes ?? [], [fleetNodes]);

  const localDetail = useMemo(
    () => (spoke?.hosts ?? []).find((h) => h.hostId.toLowerCase() === "m5") ?? (spoke?.hosts ?? [])[0],
    [spoke?.hosts],
  );

  const localNode = useMemo<FleetNode>(() => {
    const hit = list.find((n) => n.id.toLowerCase() === "m5");
    if (hit) return hit;
    return {
      id: localDetail?.hostId || "m5",
      name: localDetail?.hostname || "MacBook Pro M5",
      role: tr("本机主控工作站"),
      group: tr("桌面与分身"),
      host: localDetail?.localIp || localDetail?.tailscaleIp || "local",
      online: Boolean(localDetail),
    };
  }, [list, localDetail]);

  const thermal = useMemo(
    () => (spoke?.thermal ?? []).find((t) => t.host.toLowerCase() === localNode.id.toLowerCase()),
    [spoke?.thermal, localNode.id],
  );
  const ops = useMemo(
    () => (spoke?.ops ?? []).find((o) => o.host.toLowerCase() === localNode.id.toLowerCase()),
    [spoke?.ops, localNode.id],
  );

  const quickPeers = useMemo(
    () => list.filter((n) => ["m4a", "n305", "ha500", "leo-01"].includes(n.id.toLowerCase())),
    [list],
  );

  const activeTab = subTab === "models" || subTab === "system" ? subTab : "overview";

  return (
    <div className="flex flex-col gap-6">
      {activeTab !== "system" && (
        <header className="flex flex-wrap items-center justify-between gap-3 border-b border-[var(--u5-hairline)] pb-4">
          <div className="flex min-w-0 flex-col gap-1">
            <div className="flex flex-wrap items-baseline gap-x-2.5 gap-y-0.5">
              <div className="flex items-center gap-2">
                <span
                  className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                    localNode.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]"
                  }`}
                />
                <h1 className="text-[18px] font-semibold tracking-[-0.02em] text-[var(--u5-ink)]">
                  {localNode.name}
                </h1>
              </div>
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {activeTab === "models" ? tr("模型与内存深度视图") : tr("本机主控工作站")}
              </span>
            </div>
            <div className="u5-mono flex flex-wrap items-center gap-x-3 gap-y-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              <span>{localDetail?.localIp || localNode.host}</span>
              {localDetail?.tailscaleIp && <span>TS {localDetail.tailscaleIp}</span>}
              {localDetail?.os && <span>{localDetail.os}</span>}
              {localDetail?.cpuModel && <span>{localDetail.cpuModel}</span>}
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            {onSelectSubTab && activeTab === "overview" && (
              <button
                type="button"
                onClick={() => onSelectSubTab("system")}
                className="u5-btn u5-btn-secondary h-[28px] text-[length:var(--u5-fs-xs)]"
              >
                {tr("磁盘与系统服务")}
              </button>
            )}
            {onOpenTerminal && (
              <button
                type="button"
                onClick={() => onOpenTerminal(localNode.id)}
                className="u5-btn u5-btn-secondary h-[28px] text-[length:var(--u5-fs-xs)]"
              >
                {tr("打开本机终端")}
              </button>
            )}
            <button
              type="button"
              onClick={onOpenMachines}
              className="u5-btn u5-btn-secondary h-[28px] text-[length:var(--u5-fs-xs)]"
            >
              {list.length > 0 ? tr("全网 {0} 机", list.length) : tr("全部机器")}
            </button>
          </div>
        </header>
      )}

      {activeTab === "overview" && <M5WorkstationCockpit mode="overview" />}
      {activeTab === "models" && <M5WorkstationCockpit mode="models" />}
      {activeTab === "system" && (
        <MachineStatusPage
          node={localNode}
          hostDetail={localDetail}
          thermal={thermal}
          ops={ops}
          localMode
          onOpenTerminal={onOpenTerminal ? () => onOpenTerminal(localNode.id) : undefined}
          headerExtra={
            <div className="flex flex-wrap items-center gap-1.5">
              {quickPeers.map((p) => (
                <button
                  key={p.id}
                  type="button"
                  onClick={() => onOpenMachine(p.id)}
                  className="u5-btn u5-btn-secondary h-[28px] text-[length:var(--u5-fs-xs)]"
                >
                  {p.name}
                </button>
              ))}
              <button
                type="button"
                onClick={onOpenMachines}
                className="u5-btn u5-btn-secondary h-[28px] text-[length:var(--u5-fs-xs)]"
              >
                {list.length > 0 ? tr("查看全部 {0} 机", list.length) : tr("全部机器详情")}
              </button>
            </div>
          }
        />
      )}
    </div>
  );
}
