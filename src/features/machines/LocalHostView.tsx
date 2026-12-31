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
  onOpenMachine,
  onOpenMachines,
  onOpenTerminal,
}: {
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

  return (
    <div className="flex flex-col gap-5">
      <M5WorkstationCockpit />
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
                className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
              >
                {p.name}
              </button>
            ))}
            <button
              type="button"
              onClick={onOpenMachines}
              className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
            >
              {list.length > 0 ? tr("查看全部 {0} 机", list.length) : tr("全部机器详情")}
            </button>
          </div>
        }
      />
    </div>
  );
}
