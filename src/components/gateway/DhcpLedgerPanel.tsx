import { tr } from "../../i18n/index.ts";
import { DeviceIcon } from "../DeviceIcon";
import { useState } from "react";
import { GatewayPanel, MoreButton, gatewayTime, unknownSources, useGatewayData } from "./GatewayTable";
import { UniFiSelect } from "../v5/UniFiPrimitives";

const categories = { static: tr("静态保留"), dynamic: tr("动态租约"), observed: tr("自配或未知"), conflict: tr("冲突") };
interface Address {
  ip: string; mac?: string; name?: string; kind: keyof typeof categories; expires?: number; lastSeen?: number;
}
interface Pool { interface: string; start?: string; end?: string; lease?: string }
const PREVIEW = 10;

export function DhcpLedgerPanel() {
  const [filter, setFilter] = useState("");
  const [all, setAll] = useState(false);
  const { data, status } = useGatewayData<{ entries: Address[]; pools: Pool[]; sources: Record<string, boolean> }>("/api/v1/dhcp/ledger");
  const unknown = data && unknownSources(data.sources, { config: tr("DHCP 配置"), interfaces: tr("接口网段"), leases: tr("动态租约"), neighbors: tr("邻居表") });
  const entries = data?.entries.filter(r => !filter || r.kind === filter);
  return (
    <GatewayPanel title={tr("DHCP 台账")} status={status || unknown || ""} action={
      <UniFiSelect
        ariaLabel={tr("地址类别")}
        value={filter}
        onChange={setFilter}
        options={[
          { value: "", label: tr("全部类别") },
          ...Object.entries(categories).map(([key, label]) => ({ value: key, label })),
        ]}
      />
    }>
      {data && data.pools.length > 0 && (
        <div className="px-4 py-3 u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)] ui-hairline-b">
          {data.pools.map((p, i) => <div key={i} className="break-words">
            {tr("{0} 地址池 {1} / 租期 {2}", p.interface.toUpperCase(), p.start && p.end ? p.start + " – " + p.end : tr("未知"), p.lease || tr("未知"))}
          </div>)}
        </div>
      )}
      {entries && (entries.length ? (
        <div className="divide-y divide-[var(--u5-hairline)]">
          {(all ? entries : entries.slice(0, PREVIEW)).map(r => (
            <details key={r.ip + "/" + r.mac} className="px-4 py-2.5 text-[length:var(--u5-fs-sm)]">
              <summary className="cursor-pointer marker:text-[var(--u5-ink-3)]">
                <span className={`float-right ml-2 font-medium ${r.kind === "conflict" ? "text-[var(--u5-bad)]" : "text-[var(--u5-ink-2)]"}`}>{categories[r.kind]}</span>
                <span className="mr-1.5 inline-flex align-middle"><DeviceIcon mac={r.mac} ip={r.ip} name={r.name} size={22} /></span>
                <span className="font-medium [overflow-wrap:anywhere]">{r.name || tr("未知")}</span>
                <span className="mt-1 flex flex-wrap gap-x-2 u5-mono text-[var(--u5-ink-2)]">
                  <span className="[overflow-wrap:anywhere]">{r.ip}</span>
                  <span className="whitespace-nowrap">{r.mac || tr("MAC 未知")}</span>
                </span>
              </summary>
              <div className="mt-1 flex flex-wrap gap-x-3 text-[var(--u5-ink-3)]">
                <span>{tr("租约到期 {0}", r.expires == null ? "—" : r.expires === 0 ? tr("不过期") : gatewayTime(r.expires))}</span>
                {r.lastSeen ? <span>{tr("最后在线 {0}", gatewayTime(r.lastSeen))}</span> : null}
              </div>
            </details>
          ))}
        </div>
      ) : !unknown && <p className="px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("无匹配地址")}</p>)}
      {entries && entries.length > PREVIEW && <MoreButton open={all} count={entries.length} onClick={() => setAll(v => !v)} />}
    </GatewayPanel>
  );
}
