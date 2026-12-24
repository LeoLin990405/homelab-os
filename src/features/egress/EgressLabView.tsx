import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { fetchEgressAudit, type EgressAuditResult } from "../../engine/api/controlPlaneApi";
import { InlineProxySwitcher } from "./InlineProxySwitcher";
import { VpsMaintenanceLedger } from "./VpsMaintenanceLedger";

const selectEgressSlice = (s: TelemetryState) => ({
  router: s.snap.router,
  wanOnline: s.snap.wanOnline,
  mihomo: s.snap.mihomo,
  proxyGroups: s.snap.proxyGroups,
  fleetNodes: s.snap.fleetNodes,
});

interface WebRTCProbeState {
  running: boolean;
  done: boolean;
  publicIps: string[];
  localIps: string[];
  error?: string;
}

function isPrivateIPv4(ip: string): boolean {
  return (
    ip.startsWith("10.") ||
    ip.startsWith("192.168.") ||
    ip.startsWith("127.") ||
    ip.startsWith("100.") ||
    /^172\.(1[6-9]|2\d|3[0-1])\./.test(ip)
  );
}

function gradeTone(grade?: string): string {
  if (grade === "A") return "text-[var(--u5-ok)]";
  if (grade === "B") return "text-[var(--u5-blue)]";
  if (grade === "C") return "text-[var(--u5-warn)]";
  return "text-[var(--u5-bad)]";
}

function laneLabel(lane: string): string {
  if (lane === "residential") return tr("住宅专线");
  if (lane === "direct") return tr("家宽直连");
  return tr("VPS 代理");
}

export function EgressLabView({
  onOpenProxy,
  onOpenMachines,
}: {
  onOpenProxy: () => void;
  onOpenMachines: () => void;
}) {
  const { router, wanOnline, mihomo, proxyGroups, fleetNodes } = useTelemetrySlice(selectEgressSlice, shallowEqual);
  const [audit, setAudit] = useState<EgressAuditResult | null>(null);
  const [loading, setLoading] = useState(true);
  const [errMsg, setErrMsg] = useState("");
  const [rtc, setRtc] = useState<WebRTCProbeState>({ running: false, done: false, publicIps: [], localIps: [] });

  const loadAudit = useCallback((force: boolean) => {
    setLoading(true);
    setErrMsg("");
    fetchEgressAudit(force)
      .then((res) => setAudit(res))
      .catch((err) => setErrMsg(err instanceof Error ? err.message : tr("探测失败")))
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    const ctrl = new AbortController();
    fetchEgressAudit(false, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) setAudit(res);
      })
      .catch((err) => {
        if (!ctrl.signal.aborted) setErrMsg(err instanceof Error ? err.message : tr("探测失败"));
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false);
      });
    return () => ctrl.abort();
  }, []);

  const runWebRTCLeakTest = useCallback(() => {
    if (typeof window === "undefined" || typeof RTCPeerConnection === "undefined") {
      setRtc({ running: false, done: true, publicIps: [], localIps: [], error: tr("当前浏览器不支持 WebRTC 探测") });
      return;
    }
    setRtc({ running: true, done: false, publicIps: [], localIps: [] });
    const pubs = new Set<string>();
    const locs = new Set<string>();
    const pc = new RTCPeerConnection({ iceServers: [{ urls: "stun:stun.cloudflare.com:3478" }] });
    pc.createDataChannel("probe");
    const finish = () => {
      try {
        pc.close();
      } catch (err) {
        console.warn("Close WebRTC probe failed", err);
      }
      setRtc({ running: false, done: true, publicIps: Array.from(pubs), localIps: Array.from(locs) });
    };
    const timer = window.setTimeout(finish, 3000);
    pc.onicecandidate = (ev) => {
      if (!ev.candidate) {
        window.clearTimeout(timer);
        finish();
        return;
      }
      const m = ev.candidate.candidate.match(/(\d{1,3}(?:\.\d{1,3}){3})/);
      if (m) {
        if (isPrivateIPv4(m[1])) locs.add(m[1]);
        else pubs.add(m[1]);
      }
    };
    void pc
      .createOffer()
      .then((o) => pc.setLocalDescription(o))
      .catch((err) => {
        window.clearTimeout(timer);
        setRtc({ running: false, done: true, publicIps: [], localIps: [], error: String(err) });
      });
  }, []);

  const nodes = useMemo(() => fleetNodes ?? [], [fleetNodes]);
  const vpsNodes = useMemo(
    () => nodes.filter((n) => (n.tags ?? []).includes("vps") || (n.group ?? "").includes("VPS")),
    [nodes],
  );
  const routerNodes = useMemo(
    () => nodes.filter((n) => (n.tags ?? []).includes("router") || (n.tags ?? []).includes("ap") || (n.group ?? "").includes("路由")),
    [nodes],
  );
  const activeProxySummary = useMemo(
    () => proxyGroups.filter((g) => ["auto", "ai", "ai-us", "bulk"].includes(g.name.toLowerCase())).slice(0, 4),
    [proxyGroups],
  );
  const primaryProxyIp = audit?.lanes.find((l) => l.id === "residential" && l.ip)?.ip ?? audit?.lanes.find((l) => l.id === "proxy" && l.ip)?.ip;

  return (
    <div className="u5-pane-scroll mx-auto flex w-full max-w-[1440px] flex-1 flex-col gap-6 px-4 py-5 md:px-8 md:py-7">
      <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--u5-hairline)] pb-5">
        <div className="flex flex-col gap-1">
          <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
            {tr("出口情报与家宽 VPS 运维")}
          </h1>
          <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {tr("三路出口纯净度画像、AI 分流连通验证、WebRTC 泄露体检与 7 台云端 VPS 维护台账")}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            type="button"
            disabled={loading}
            onClick={() => loadAudit(true)}
            className="h-[32px] rounded-[var(--u5-r-xs)] bg-[var(--u5-blue)] px-3.5 text-[length:var(--u5-fs-xs)] font-medium text-white transition hover:bg-[var(--u5-blue-hover)] disabled:opacity-50"
          >
            {loading ? tr("全项探测中…") : tr("重新全项探测")}
          </button>
          <button
            type="button"
            onClick={onOpenProxy}
            className="h-[32px] rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-surface)] px-3 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"
          >
            {tr("切换 sing-box 节点")}
          </button>
        </div>
      </header>

      {errMsg && (
        <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-bad)]/30 bg-[var(--u5-bad-soft)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
          {errMsg}
        </div>
      )}

      <InlineProxySwitcher groups={activeProxySummary} onSwitched={() => loadAudit(true)} />

      {/* Coffee IP Three-Lane Egress Portrait */}
      <section className="flex flex-col gap-3">
        <div className="flex items-center justify-between">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("三路出口实时画像")}
          </span>
          <a
            href={primaryProxyIp ? `https://ip.net.coffee/ip/${primaryProxyIp}` : "https://ip.net.coffee/"}
            target="_blank"
            rel="noopener noreferrer"
            className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
          >
            {tr("在 Net.Coffee 查看深度档案")}
          </a>
        </div>

        <div className="grid grid-cols-1 gap-4 lg:grid-cols-3">
          {(audit?.lanes ?? [
            { id: "direct", label: tr("家宽直连 (Direct)"), online: wanOnline },
            { id: "proxy", label: tr("VPS 代理出口 (Auto)"), online: mihomo.online },
            { id: "residential", label: tr("AI 住宅专线 (:7899)"), online: false },
          ]).map((lane) => (
            <div key={lane.id} className="u5-m-card flex flex-col justify-between gap-4 p-5">
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <span className={`h-2 w-2 shrink-0 rounded-full ${lane.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                    <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{lane.label}</span>
                  </div>
                  <div className="mt-2 u5-mono text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
                    {lane.ip || (loading ? tr("探测中…") : tr("未获取"))}
                  </div>
                </div>
                {lane.grade && (
                  <div className="flex flex-col items-end">
                    <span className={`u5-mono text-[length:var(--u5-fs-hero)] font-semibold leading-none ${gradeTone(lane.grade)}`}>
                      {lane.grade}
                    </span>
                    <span className="mt-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {lane.purityScore ?? "-"} / 100
                    </span>
                  </div>
                )}
              </div>

              <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-3 text-[length:var(--u5-fs-xs)]">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[var(--u5-ink-3)]">{tr("网络性质")}</span>
                  <span className="font-medium text-[var(--u5-ink)]">{lane.ipType || lane.error || "-"}</span>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[var(--u5-ink-3)]">{tr("归属地")}</span>
                  <span className="truncate text-[var(--u5-ink-2)]">
                    {[lane.country, lane.city].filter(Boolean).join(" ") || "-"}
                  </span>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[var(--u5-ink-3)]">ASN / ISP</span>
                  <span className="truncate u5-mono text-[var(--u5-ink-2)]">
                    {lane.asn ? `AS${lane.asn} ` : ""}{lane.org || lane.isp || "-"}
                  </span>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[var(--u5-ink-3)]">{tr("探测延迟 / 边缘")}</span>
                  <span className="u5-mono text-[var(--u5-ink-2)]">
                    {lane.latencyMs ? `${Math.round(lane.latencyMs)} ms` : "-"}
                    {lane.colo ? ` / CF-${lane.colo}` : ""}
                  </span>
                </div>
              </div>
            </div>
          ))}
        </div>
      </section>

      {/* Split-Routing Matrix + Privacy Leak & Home Broadband Guardrails */}
      <section className="grid grid-cols-1 gap-6 lg:grid-cols-12">
        <div className="flex flex-col gap-3 lg:col-span-7">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("AI 服务与全球分流连通实测")}
          </span>
          <div className="u5-m-card overflow-hidden">
            <div className="divide-y divide-[var(--u5-hairline)]">
              {(audit?.targets ?? []).map((t) => {
                const statusTone =
                  t.riskFlag
                    ? "text-[var(--u5-warn)]"
                    : t.reachable
                      ? "text-[var(--u5-ok)]"
                      : "text-[var(--u5-bad)]";
                return (
                  <div key={t.name} className="flex items-center justify-between gap-3 px-4 py-2.5 text-[length:var(--u5-fs-xs)]">
                    <div className="flex min-w-0 items-center gap-2.5">
                      <span className={`h-2 w-2 shrink-0 rounded-full ${t.reachable && !t.riskFlag ? "bg-[var(--u5-ok)]" : t.riskFlag ? "bg-[var(--u5-warn)]" : "bg-[var(--u5-bad)]"}`} />
                      <span className="font-medium text-[var(--u5-ink)]">{t.name}</span>
                      <span className="rounded-[4px] bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[var(--u5-ink-3)]">
                        {laneLabel(t.lane)}
                      </span>
                    </div>
                    <div className="flex shrink-0 items-center gap-3 u5-mono">
                      <span className={statusTone}>
                        {t.riskFlag ? `HTTP ${t.httpStatus} (${tr("风控")})` : t.httpStatus ? `HTTP ${t.httpStatus}` : tr("超时")}
                      </span>
                      <span className="w-[56px] text-right text-[var(--u5-ink-2)]">
                        {t.latencyMs ? `${Math.round(t.latencyMs)} ms` : "-"}
                      </span>
                    </div>
                  </div>
                );
              })}
              {!audit && (
                <div className="px-4 py-6 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {loading ? tr("正在并发探测 8 个核心分流目标…") : tr("暂无探测数据")}
                </div>
              )}
            </div>
          </div>
        </div>

        <div className="flex flex-col gap-3 lg:col-span-5">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("隐私防泄露与家宽护栏")}
          </span>
          <div className="u5-m-card flex flex-col gap-4 p-4">
            <div className="grid grid-cols-2 gap-2 text-[length:var(--u5-fs-xs)]">
              {[
                { label: tr("STUN / WebRTC 拦截"), ok: audit?.guardrails.stunReject },
                { label: tr("住宅专线端口 :7899"), ok: audit?.guardrails.resiProxyListening },
                { label: tr("双路由热备互检"), ok: audit?.guardrails.peerWatchActive },
                { label: tr("每周自动网络审计"), ok: audit?.guardrails.weeklyAuditActive },
              ].map((item) => (
                <div key={item.label} className="flex items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] px-2.5 py-2">
                  <span className="truncate text-[var(--u5-ink-2)]">{item.label}</span>
                  <span className={`u5-mono font-medium ${item.ok ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                    {item.ok ? tr("生效") : tr("未启用")}
                  </span>
                </div>
              ))}
            </div>

            <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">
                  {tr("浏览器端实时 WebRTC ICE 检测")}
                </span>
                <button
                  type="button"
                  disabled={rtc.running}
                  onClick={runWebRTCLeakTest}
                  className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline disabled:opacity-50"
                >
                  {rtc.running ? tr("检测中…") : tr("立即自查")}
                </button>
              </div>
              {rtc.done && (
                <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-3 py-2 u5-mono text-[length:var(--u5-fs-xs)]">
                  {rtc.error ? (
                    <span className="text-[var(--u5-warn)]">{rtc.error}</span>
                  ) : rtc.publicIps.length === 0 ? (
                    <span className="text-[var(--u5-ok)]">{tr("未检测到公网 IP 泄露（STUN 护栏工作正常）")}</span>
                  ) : (
                    <span className="text-[var(--u5-bad)]">
                      {tr("检测到公网候选 IP")} {rtc.publicIps.join(", ")}
                    </span>
                  )}
                </div>
              )}
            </div>

            <div className="flex flex-col gap-2 border-t border-[var(--u5-hairline)] pt-3">
              <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">
                {tr("Net.Coffee 专项复核入口")}
              </span>
              <div className="flex flex-wrap gap-1.5">
                {[
                  { label: tr("综合分流"), href: "https://ip.net.coffee/" },
                  { label: "Claude", href: "https://ip.net.coffee/claude/" },
                  { label: "ChatGPT", href: "https://ip.net.coffee/gpt/" },
                  { label: "WebRTC", href: "https://ip.net.coffee/webrtc/" },
                  { label: "DNS", href: "https://ip.net.coffee/dns/" },
                  { label: tr("全球 Ping"), href: "https://ip.net.coffee/ping/" },
                ].map((lnk) => (
                  <a
                    key={lnk.href}
                    href={lnk.href}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] transition hover:border-[var(--u5-blue)] hover:text-[var(--u5-blue)]"
                  >
                    {lnk.label}
                  </a>
                ))}
              </div>
            </div>
          </div>
        </div>
      </section>

      <VpsMaintenanceLedger
        router={router}
        wanOnline={wanOnline}
        routerNodes={routerNodes}
        vpsNodes={vpsNodes}
        activeProxySummary={activeProxySummary}
        onOpenMachines={onOpenMachines}
      />
    </div>
  );
}
