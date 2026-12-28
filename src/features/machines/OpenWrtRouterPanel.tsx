import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode } from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";
import {
  humanizeRouterIface,
  humanizeServiceOrProcess,
  isNoiseRouterIface,
} from "./machineHumanize";

interface RouterIface {
  name?: string;
  state?: string;
  addrs?: string[];
  ip?: string;
}

interface RouterWifi {
  interface?: string;
  iface?: string;
  ssid?: string;
  mode?: string;
  channel?: string | number;
  signal?: string | number;
  clients?: number;
}

interface RouterLease {
  hostname?: string;
  ip?: string;
  mac?: string;
  expires?: string;
}

interface RouterService {
  name: string;
  running?: boolean;
  state?: string;
}

interface RouterOverviewData {
  hostname?: string;
  model?: string;
  uptime?: string;
  load?: string;
  interfaces?: Array<RouterIface | string>;
  wifi?: Array<RouterWifi | string>;
  dhcpLeases?: Array<RouterLease | string>;
  services?: Array<RouterService | string>;
  logs?: string | string[];
}

export function isOpenWrtRouterNode(node: FleetNode): boolean {
  const os = (node.os ?? "").toLowerCase();
  if (os === "openwrt") return true;
  const tags = (node.tags ?? []).map((t) => t.toLowerCase());
  if (tags.includes("openwrt")) return true;
  if (tags.includes("router") && !tags.includes("modem") && !tags.includes("switch") && !tags.includes("ap")) {
    return true;
  }
  const id = node.id.toLowerCase();
  return id === "n100" || id === "r4s" || id === "datang" || id === "ap-main";
}

function normalizeService(item: RouterService | string): RouterService {
  if (typeof item === "string") return { name: item, state: "running", running: true };
  return item;
}

export function OpenWrtRouterPanel({ node }: { node: FleetNode }) {
  const [data, setData] = useState<RouterOverviewData | null>(null);
  const [loading, setLoading] = useState(false);
  const [showStopped, setShowStopped] = useState(false);
  const [errMsg, setErrMsg] = useState("");

  const loadOverview = useCallback(async () => {
    setLoading(true);
    setErrMsg("");
    try {
      const rec = await runControlPlaneAction("router.overview", { host: node.id });
      if (rec.result && typeof rec.result === "object") {
        setData(rec.result as RouterOverviewData);
      }
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : tr("读取路由器状态失败"));
    } finally {
      setLoading(false);
    }
  }, [node.id]);

  useEffect(() => {
    setData(null);
    setShowStopped(false);
    setErrMsg("");
    if (node.online) {
      void loadOverview();
    }
  }, [node.id, node.online, loadOverview]);

  const ifaces = (data?.interfaces ?? []).filter((item) => {
    if (typeof item === "string") return !isNoiseRouterIface(item, item);
    const ip = item.ip || (item.addrs ?? [])[0] || "";
    return !isNoiseRouterIface(item.name, ip);
  });
  const wifis = data?.wifi ?? [];
  const leases = data?.dhcpLeases ?? [];
  const allServices = (data?.services ?? []).map(normalizeService);
  const runningServices = allServices.filter((s) => s.running ?? s.state === "running");
  const stoppedServices = allServices.filter((s) => !(s.running ?? s.state === "running"));

  return (
    <section className="flex flex-col gap-4 border-t border-[var(--u5-hairline)] pt-5">
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("路由器运行概况")}
          </span>
          {data?.model && (
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{data.model}</span>
          )}
        </div>
        <button
          type="button"
          disabled={loading || !node.online}
          onClick={() => void loadOverview()}
          className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
        >
          {loading ? tr("刷新中…") : tr("刷新")}
        </button>
      </div>

      {errMsg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{errMsg}</div>}

      {data && (
        <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
          {/* Interfaces & Wi-Fi */}
          <div className="flex flex-col gap-4 lg:col-span-6">
            {ifaces.length > 0 && (
              <div className="flex flex-col gap-1.5">
                <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                  {tr("关键网络接口")} ({ifaces.length})
                </span>
                <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
                  {ifaces.slice(0, 8).map((item, idx) => {
                    if (typeof item === "string") {
                      return (
                        <div key={idx} className="py-2 text-[var(--u5-ink)]">
                          {item}
                        </div>
                      );
                    }
                    const human = humanizeRouterIface(item.name);
                    const addrText = item.ip || (item.addrs ?? []).join(", ") || item.state || "-";
                    return (
                      <div key={idx} className="flex items-center justify-between gap-2 py-2">
                        <div className="flex min-w-0 items-center gap-2">
                          <span className="font-medium text-[var(--u5-ink)]">{human.label}</span>
                          {human.technical && human.technical !== human.label && (
                            <span className="u5-mono text-[var(--u5-ink-3)]">{human.technical}</span>
                          )}
                        </div>
                        <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">{addrText}</span>
                      </div>
                    );
                  })}
                </div>
              </div>
            )}

            {wifis.length > 0 && (
              <div className="flex flex-col gap-1.5">
                <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                  {tr("无线网络")} ({wifis.length})
                </span>
                <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
                  {wifis.map((w, idx) => (
                    <div key={idx} className="flex items-center justify-between gap-2 py-2">
                      {typeof w === "string" ? (
                        <span className="truncate text-[var(--u5-ink)]">{w}</span>
                      ) : (
                        <>
                          <span className="truncate font-medium text-[var(--u5-ink)]">
                            {w.ssid || w.interface || w.iface || "-"}
                          </span>
                          <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">
                            {w.channel != null ? tr("信道 {0}", w.channel) : ""}
                            {typeof w.clients === "number" ? ` · ${tr("{0} 台终端", w.clients)}` : ""}
                          </span>
                        </>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>

          {/* Core Services & LAN Leases */}
          <div className="flex flex-col gap-4 lg:col-span-6 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-6">
            {allServices.length > 0 && (
              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                    {tr("路由核心功能")} ({runningServices.length} {tr("运行中")})
                  </span>
                  {stoppedServices.length > 0 && (
                    <button
                      type="button"
                      onClick={() => setShowStopped((v) => !v)}
                      className="u5-tactile text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
                    >
                      {showStopped
                        ? tr("收起未启用项")
                        : tr("未启用 ({0})", stoppedServices.length)}
                    </button>
                  )}
                </div>
                <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
                  {(showStopped ? [...runningServices, ...stoppedServices] : runningServices).map((svc) => {
                    const running = svc.running ?? svc.state === "running";
                    const human = humanizeServiceOrProcess(svc.name);
                    return (
                      <div key={svc.name} className="flex items-center justify-between gap-2 py-1.5">
                        <div className="flex min-w-0 items-center gap-2">
                          <span
                            className={`h-2 w-2 shrink-0 rounded-full ${
                              running ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"
                            }`}
                          />
                          <span className="truncate font-medium text-[var(--u5-ink)]">{human.label}</span>
                          {human.technical && human.technical !== human.label && (
                            <span className="u5-mono text-[var(--u5-ink-3)]">{human.technical}</span>
                          )}
                        </div>
                        <span className={`shrink-0 ${running ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
                          {running ? tr("运行中") : tr("未启用")}
                        </span>
                      </div>
                    );
                  })}
                </div>
              </div>
            )}

            {leases.length > 0 && (
              <div className="flex flex-col gap-1.5">
                <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                  {tr("下挂局域网设备")} ({leases.length})
                </span>
                <div className="max-h-[180px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
                  {leases.slice(0, 20).map((l, idx) => (
                    <div key={idx} className="flex items-center justify-between gap-2 py-1.5">
                      {typeof l === "string" ? (
                        <span className="truncate text-[var(--u5-ink)]">{l}</span>
                      ) : (
                        <>
                          <span className="truncate font-medium text-[var(--u5-ink)]">{l.hostname || l.mac || "-"}</span>
                          <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">{l.ip || "-"}</span>
                        </>
                      )}
                    </div>
                  ))}
                </div>
              </div>
            )}
          </div>
        </div>
      )}
    </section>
  );
}
