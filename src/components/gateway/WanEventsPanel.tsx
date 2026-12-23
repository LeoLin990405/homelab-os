import { tr } from "../../i18n/index.ts";
import { GatewayPanel, gatewayTime, useGatewayData } from "./GatewayTable";

const kinds = { redial: tr("PPPoE 重拨"), ipv4: tr("公网 IPv4 变化"), prefix: tr("IPv6 前缀变化"), failure: tr("连续探测失败"), gap: tr("无记录") };
interface WanEvent { kind: keyof typeof kinds; source: string; start: number; end?: number; endState?: string }

export function WanEventsPanel() {
  const { data, status } = useGatewayData<{ events: WanEvent[]; assignmentsKnown: boolean; since: number }>("/api/v1/gateway/wan-events");
  // Gaps are missing records, not faults: they are summarised, never listed as events.
  const events = (data?.events ?? []).filter(e => e.kind !== "gap");
  const gaps = (data?.events ?? []).filter(e => e.kind === "gap");
  const recordedFrom = gaps.reduce((t, e) => Math.max(t, e.end ?? 0), 0);
  return (
    <GatewayPanel title={tr("WAN 事件")} status={status}
      action={data && <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{recordedFrom ? tr("记录自 {0}", gatewayTime(recordedFrom)) : tr("24 小时")}</span>}>
      {data && (events.length ? (
        <div className="divide-y divide-[var(--u5-hairline)]">
          {events.map((e, i) => (
            <div key={i} className="flex min-h-11 flex-wrap items-center justify-between gap-2 px-4 py-2">
              <span className={"text-[length:var(--u5-fs-base)] font-medium " + (e.kind === "failure" ? "text-[var(--u5-bad)]" : "text-[var(--u5-ink)]")}>{kinds[e.kind]}</span>
              <span className="u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{gatewayTime(e.start)}{e.end ? " – " + gatewayTime(e.end) : ""}
                {e.endState === "ongoing" ? tr(" 至今") : e.endState === "missing" ? tr(" / 之后无记录") : e.endState === "recovered" ? tr(" / 已恢复") : ""}</span>
            </div>
          ))}
        </div>
      ) : <p className="px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("无事件")}</p>)}
    </GatewayPanel>
  );
}
