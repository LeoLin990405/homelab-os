import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { FleetNode } from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";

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
  const [busyKey, setBusyKey] = useState<string | null>(null);
  const [armedSvc, setArmedSvc] = useState<string | null>(null);
  const [showLogs, setShowLogs] = useState(false);
  const [feedback, setFeedback] = useState<{ ok: boolean; text: string } | null>(null);

  const loadOverview = useCallback(async () => {
    setBusyKey("overview");
    setFeedback(null);
    try {
      const rec = await runControlPlaneAction("router.overview", { host: node.id });
      if (rec.result && typeof rec.result === "object") {
        setData(rec.result as RouterOverviewData);
      }
    } catch (err) {
      setFeedback({ ok: false, text: err instanceof Error ? err.message : tr("读取 OpenWrt 路由状态失败") });
    } finally {
      setBusyKey(null);
    }
  }, [node.id]);

  useEffect(() => {
    setData(null);
    setArmedSvc(null);
    setShowLogs(false);
    setFeedback(null);
    if (node.online) {
      void loadOverview();
    }
  }, [node.id, node.online, loadOverview]);

  useEffect(() => {
    if (!armedSvc) return;
    const t = window.setTimeout(() => setArmedSvc(null), 5000);
    return () => window.clearTimeout(t);
  }, [armedSvc]);

  const restartService = async (serviceName: string) => {
    if (armedSvc !== serviceName) {
      setArmedSvc(serviceName);
      return;
    }
    setArmedSvc(null);
    setBusyKey(`svc:${serviceName}`);
    setFeedback(null);
    try {
      await runControlPlaneAction("router.service_restart", { host: node.id, service: serviceName });
      setFeedback({ ok: true, text: tr("已重启路由服务 {0}", serviceName) });
      await loadOverview();
    } catch (err) {
      setFeedback({ ok: false, text: err instanceof Error ? err.message : tr("操作失败") });
      setBusyKey(null);
    }
  };

  const ifaces = data?.interfaces ?? [];
  const wifis = data?.wifi ?? [];
  const leases = data?.dhcpLeases ?? [];
  const services = (data?.services ?? []).map(normalizeService);
  const logText = Array.isArray(data?.logs) ? data.logs.join("\n") : data?.logs || "";

  return (
    <section className="flex flex-col gap-4 border-t border-[var(--u5-hairline)] pt-5">
      <div className="flex flex-wrap items-center justify-between gap-2.5">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("OpenWrt 原生路由管理")}
          </span>
          <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">
            {tr("免 LuCI 密码 · SSH 原生")}
          </span>
        </div>
        <div className="flex items-center gap-2">
          {logText && (
            <button
              type="button"
              onClick={() => setShowLogs((v) => !v)}
              className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {showLogs ? tr("隐藏日志") : tr("查看 logread")}
            </button>
          )}
          <button
            type="button"
            disabled={busyKey !== null || !node.online}
            onClick={() => void loadOverview()}
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            {busyKey === "overview" ? tr("拉取中…") : tr("刷新路由态势")}
          </button>
        </div>
      </div>

      {feedback && (
        <div
          className={`flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] px-3 py-2 text-[length:var(--u5-fs-xs)] ${
            feedback.ok
              ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
              : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
          }`}
        >
          <span className="u5-mono">{feedback.text}</span>
          <button type="button" onClick={() => setFeedback(null)} className="hover:underline">
            {tr("关闭")}
          </button>
        </div>
      )}

      {data && (
        <>
          {(data.hostname || data.model || data.uptime || data.load) && (
            <div className="flex flex-wrap gap-x-4 gap-y-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-3 py-2 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              {data.hostname && <span className="font-medium text-[var(--u5-ink)]">{data.hostname}</span>}
              {data.model && <span>{data.model}</span>}
              {data.uptime && <span>{tr("运行")} {data.uptime}</span>}
              {data.load && <span>{tr("负载")} {data.load}</span>}
            </div>
          )}

          <div className="grid grid-cols-1 gap-6 lg:grid-cols-12">
            {/* Interfaces & Wi-Fi */}
            <div className="flex flex-col gap-4 lg:col-span-6">
              {ifaces.length > 0 && (
                <div className="flex flex-col gap-1.5">
                  <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                    {tr("路由网络接口")} ({ifaces.length})
                  </span>
                  <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] u5-mono text-[length:var(--u5-fs-xs)]">
                    {ifaces.slice(0, 10).map((item, idx) => (
                      <div key={idx} className="flex items-center justify-between gap-2 py-1.5">
                        {typeof item === "string" ? (
                          <span className="truncate text-[var(--u5-ink)]">{item}</span>
                        ) : (
                          <>
                            <span className="font-medium text-[var(--u5-ink)]">{item.name || "-"}</span>
                            <span className="truncate text-[var(--u5-ink-2)]">
                              {item.ip || (item.addrs ?? []).join(", ") || item.state || "-"}
                            </span>
                          </>
                        )}
                      </div>
                    ))}
                  </div>
                </div>
              )}

              {wifis.length > 0 && (
                <div className="flex flex-col gap-1.5">
                  <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                    {tr("Wi-Fi 射频与接入客户端")} ({wifis.length})
                  </span>
                  <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] u5-mono text-[length:var(--u5-fs-xs)]">
                    {wifis.map((w, idx) => (
                      <div key={idx} className="flex items-center justify-between gap-2 py-1.5">
                        {typeof w === "string" ? (
                          <span className="truncate text-[var(--u5-ink)]">{w}</span>
                        ) : (
                          <>
                            <span className="truncate font-medium text-[var(--u5-ink)]">
                              {w.ssid || w.interface || w.iface || "-"}
                            </span>
                            <span className="shrink-0 text-[var(--u5-ink-2)]">
                              {w.channel != null ? `CH ${w.channel}` : ""}
                              {typeof w.clients === "number" ? ` · ${w.clients} ${tr("客户端")}` : ""}
                            </span>
                          </>
                        )}
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>

            {/* Services & DHCP Leases */}
            <div className="flex flex-col gap-4 lg:col-span-6 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-6">
              {services.length > 0 && (
                <div className="flex flex-col gap-1.5">
                  <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                    {tr("init.d 路由服务")} ({services.length})
                  </span>
                  <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
                    {services.slice(0, 12).map((svc) => {
                      const isArmed = armedSvc === svc.name;
                      const running = svc.running ?? svc.state === "running";
                      return (
                        <div key={svc.name} className="flex items-center justify-between gap-2 py-1.5 u5-mono">
                          <div className="flex min-w-0 items-center gap-2">
                            <span
                              className={`h-2 w-2 shrink-0 rounded-full ${
                                running ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-ink-3)]"
                              }`}
                            />
                            <span className="truncate font-medium text-[var(--u5-ink)]">{svc.name}</span>
                          </div>
                          <button
                            type="button"
                            disabled={busyKey !== null}
                            onClick={() => void restartService(svc.name)}
                            className={`u5-tactile u5-badge shrink-0 disabled:opacity-40 ${
                              isArmed
                                ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                                : "bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)]"
                            }`}
                          >
                            {busyKey === `svc:${svc.name}` ? "…" : isArmed ? tr("确认重启") : tr("重启服务")}
                          </button>
                        </div>
                      );
                    })}
                  </div>
                </div>
              )}

              {leases.length > 0 && (
                <div className="flex flex-col gap-1.5">
                  <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                    {tr("活跃 DHCP 租约")} ({leases.length})
                  </span>
                  <div className="max-h-[180px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)] u5-mono text-[length:var(--u5-fs-xs)]">
                    {leases.slice(0, 20).map((l, idx) => (
                      <div key={idx} className="flex items-center justify-between gap-2 py-1.5">
                        {typeof l === "string" ? (
                          <span className="truncate text-[var(--u5-ink)]">{l}</span>
                        ) : (
                          <>
                            <span className="truncate text-[var(--u5-ink)]">{l.hostname || l.mac || "-"}</span>
                            <span className="shrink-0 text-[var(--u5-ink-2)]">{l.ip || "-"}</span>
                          </>
                        )}
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </div>
          </div>

          {showLogs && logText && (
            <pre className="max-h-[260px] overflow-auto whitespace-pre-wrap break-all rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
              {logText}
            </pre>
          )}
        </>
      )}
    </section>
  );
}
