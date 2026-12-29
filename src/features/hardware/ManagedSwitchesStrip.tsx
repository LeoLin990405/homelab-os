import { useCallback, useEffect, useState } from "react";
import { IconExternalLink as ExternalLink, IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import {
  fetchManagedSwitches,
  type ManagedSwitchItem,
  type ManagedSwitchPort,
} from "../../engine/api/controlPlaneApi";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";

function humanSwitchBadge(sw: ManagedSwitchItem): { label: string; cls: string } {
  if (!sw.online) {
    return { label: tr("离线"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
  }
  if (sw.authStatus === "authenticated") {
    return { label: tr("水星 CGI · 已接管"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
  }
  if (sw.authStatus === "credentials_required") {
    return { label: tr("在线 · 待配置凭据"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
  }
  return { label: tr("在线 · 认证异常"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
}

function shortSpeedTag(port: ManagedSwitchPort): { label: string; toneCls: string; dotCls: string } {
  if (!port.enabled) {
    return {
      label: tr("禁用"),
      toneCls: "border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 text-[var(--u5-ink-3)]",
      dotCls: "bg-[var(--u5-ink-3)]/40",
    };
  }
  if (!port.linkUp || port.speedMbps <= 0) {
    return {
      label: tr("未连"),
      toneCls: "border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 text-[var(--u5-ink-3)]",
      dotCls: "bg-[var(--u5-ink-3)]/35",
    };
  }
  if (port.speedMbps >= 2500) {
    return {
      label: port.speedMbps >= 10000 ? "10G" : port.speedMbps >= 5000 ? "5G" : "2.5G",
      toneCls: "border-[var(--u5-blue)]/35 bg-[var(--u5-blue-soft)]/70 text-[var(--u5-blue)]",
      dotCls: "bg-[var(--u5-blue)]",
    };
  }
  if (port.speedMbps >= 1000) {
    return {
      label: "1G",
      toneCls: "border-[var(--u5-ok)]/35 bg-[var(--u5-ok-soft)]/70 text-[var(--u5-ok)]",
      dotCls: "bg-[var(--u5-ok)]",
    };
  }
  return {
    label: `${port.speedMbps}M`,
    toneCls: "border-[var(--u5-warn)]/35 bg-[var(--u5-warn-soft)]/70 text-[var(--u5-warn)]",
    dotCls: "bg-[var(--u5-warn)]",
  };
}

function fmtCompactPkts(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "0";
  if (n >= 1e9) return `${(n / 1e9).toFixed(1)}G`;
  if (n >= 1e6) return `${(n / 1e6).toFixed(1)}M`;
  if (n >= 1e3) return `${(n / 1e3).toFixed(1)}K`;
  return String(Math.round(n));
}

export function ManagedSwitchesStrip() {
  const [switches, setSwitches] = useState<ManagedSwitchItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [loadErr, setLoadErr] = useState("");

  const load = useCallback(async (manual = false) => {
    if (manual) setRefreshing(true);
    try {
      const res = await fetchManagedSwitches();
      if (res?.ok && Array.isArray(res.switches)) {
        setSwitches(res.switches);
        setLoadErr("");
      }
    } catch (err) {
      setLoadErr(err instanceof Error ? err.message : tr("交换机实况读取失败"));
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void load(false);
  }, [load]);

  if (!loading && switches.length === 0 && !loadErr) return null;

  const onlineCount = switches.filter((s) => s.online).length;

  return (
    <section className="u5-precision-card">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-baseline gap-2">
          <span className="u5-sec-title">{tr("局域网网管交换机实时状态")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("{0}/{1} 台在线", onlineCount, switches.length)}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <span className="hidden text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] sm:inline">
            {tr("已接入本地 HTTP API 与系统工作台反向代理")}
          </span>
          <button
            type="button"
            onClick={() => void load(true)}
            disabled={refreshing}
            className="u5-btn u5-btn-ghost u5-btn-sm inline-flex items-center gap-1"
            aria-label={tr("刷新交换机状态")}
          >
            <RefreshCw size={13} className={refreshing ? "animate-spin" : ""} />
            <span>{tr("刷新")}</span>
          </button>
        </div>
      </div>

      {loadErr && switches.length === 0 ? (
        <div className="py-3 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{loadErr}</div>
      ) : loading && switches.length === 0 ? (
        <div className="grid grid-cols-1 gap-4 py-2 lg:grid-cols-2 lg:gap-6">
          {[0, 1].map((i) => (
            <div key={i} className="flex flex-col gap-2">
              <span className="u5-skel-line w-40" />
              <span className="u5-skel-line h-14 w-full rounded-[var(--u5-r-sm)]" />
            </div>
          ))}
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2 lg:gap-0 lg:divide-x lg:divide-[var(--u5-hairline)]">
          {switches.map((sw, idx) => {
            const badge = humanSwitchBadge(sw);
            const padCls = idx === 0 ? "lg:pr-5" : "lg:pl-5";
            const totalBadPkts = (sw.ports || []).reduce(
              (acc, p) => acc + (p.rxBadPkt || 0) + (p.txBadPkt || 0),
              0,
            );
            const openHref = sw.portalPath || sw.webUrl || `http://${sw.ip}/`;

            return (
              <div key={sw.id} className={`flex min-w-0 flex-col gap-2.5 ${padCls}`}>
                <div className="flex items-start justify-between gap-2">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span
                        className={`h-2 w-2 shrink-0 rounded-full ${
                          sw.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"
                        }`}
                      />
                      <span className="truncate text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
                        {sw.name || sw.id}
                      </span>
                    </div>
                    <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {[
                        sw.location,
                        sw.ip,
                        sw.firmware || (sw.firmwareYear ? `${sw.firmwareYear} 固件` : sw.model),
                      ]
                        .filter(Boolean)
                        .join(" · ")}
                    </div>
                  </div>
                  <div className="flex shrink-0 items-center gap-1.5">
                    <span className={`u5-badge ${badge.cls}`}>{badge.label}</span>
                    {sw.online && (
                      <ModernTooltip content={tr("通过系统工作台代理打开交换机管理页")}>
                        <a
                          href={openHref}
                          target="_blank"
                          rel="noreferrer"
                          className="u5-btn u5-btn-ghost u5-btn-sm inline-flex items-center gap-1 px-2"
                        >
                          <ExternalLink size={12} />
                          <span>{tr("后台")}</span>
                        </a>
                      </ModernTooltip>
                    )}
                  </div>
                </div>

                {sw.ports && sw.ports.length > 0 ? (
                  <div className="grid grid-cols-4 gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 p-2 sm:grid-cols-8">
                    {sw.ports.map((p) => {
                      const tag = shortSpeedTag(p);
                      const hasErr = p.rxBadPkt > 0 || p.txBadPkt > 0;
                      const tip = (
                        <div className="u5-mono flex flex-col gap-0.5 text-[length:var(--u5-fs-xs)]">
                          <div className="font-semibold">
                            {tr("端口 {0}", p.port)} · {p.speedActual}
                          </div>
                          <div>
                            TX {fmtCompactPkts(p.txGoodPkt)} / RX {fmtCompactPkts(p.rxGoodPkt)} pkts
                          </div>
                          {hasErr && (
                            <div className="text-[var(--u5-warn)]">
                              {tr("错包")}: TX {p.txBadPkt} / RX {p.rxBadPkt}
                            </div>
                          )}
                        </div>
                      );
                      return (
                        <ModernTooltip key={p.port} content={tip}>
                          <div
                            className={`flex flex-col items-center justify-center gap-0.5 rounded-[var(--u5-r-xs)] border px-1 py-1.5 text-center ${tag.toneCls}`}
                          >
                            <span className="u5-mono flex items-center gap-1 text-[length:var(--u5-fs-xs)] font-semibold leading-none">
                              <span className={`h-1.5 w-1.5 rounded-full ${tag.dotCls}`} />
                              P{p.port}
                            </span>
                            <span className="u5-mono text-[length:var(--u5-fs-xs)] leading-none">{tag.label}</span>
                          </div>
                        </ModernTooltip>
                      );
                    })}
                  </div>
                ) : (
                  <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/65 px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                    {sw.authStatus === "credentials_required"
                      ? tr("交换机 Web 接口在线，在主路由写入 0600 权限的 mercury.pass 后即可展示每口速率与错包统计")
                      : sw.error || tr("暂未获取到交换机端口明细")}
                  </div>
                )}

                <div className="u5-mono flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  <span>
                    {sw.maxPorts > 0
                      ? tr("{0}/{1} 口已连接", sw.portsUp, sw.maxPorts)
                      : sw.mac
                        ? `MAC ${sw.mac}`
                        : ""}
                    {totalBadPkts > 0 ? ` · ${tr("累计错包 {0}", totalBadPkts)}` : ""}
                  </span>
                  <span>{sw.hardware || sw.model || (sw.online ? tr("HTTP :80 在线") : tr("等待重连"))}</span>
                </div>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
