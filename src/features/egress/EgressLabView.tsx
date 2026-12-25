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

function gradeStroke(grade?: string): string {
  if (grade === "A") return "var(--u5-ok)";
  if (grade === "B") return "var(--u5-blue)";
  if (grade === "C") return "var(--u5-warn)";
  return "var(--u5-bad)";
}

function laneLabel(lane: string): string {
  if (lane === "residential") return tr("住宅专线");
  if (lane === "direct") return tr("家宽直连");
  return tr("VPS 代理");
}

function PurityRing({ score, grade }: { score?: number; grade?: string }) {
  const pct = Math.max(0, Math.min(100, score ?? 0));
  const r = 20;
  const circ = 2 * Math.PI * r;
  const dash = (pct / 100) * circ;
  return (
    <div className="relative flex h-12 w-12 shrink-0 items-center justify-center">
      <svg viewBox="0 0 48 48" className="h-12 w-12 -rotate-90" aria-hidden="true">
        <circle cx="24" cy="24" r={r} fill="none" stroke="var(--u5-hairline)" strokeWidth="3.2" />
        <circle
          cx="24"
          cy="24"
          r={r}
          fill="none"
          stroke={gradeStroke(grade)}
          strokeWidth="3.2"
          strokeLinecap="round"
          strokeDasharray={`${dash.toFixed(1)} ${circ.toFixed(1)}`}
        />
      </svg>
      <span className={`u5-mono absolute text-[length:var(--u5-fs-md)] font-semibold ${gradeTone(grade)}`}>
        {grade || "-"}
      </span>
    </div>
  );
}

function TargetProbeRow({ t, maxLatency }: { t: EgressAuditResult["targets"][number]; maxLatency: number }) {
  const isCfChallenge = t.riskFlag === "cf_challenge";
  const isHardBlock = t.riskFlag === "blocked";
  const isWarnRisk = Boolean(t.riskFlag) && !isCfChallenge && !isHardBlock;
  const statusTone = isHardBlock
    ? "text-[var(--u5-bad)]"
    : isWarnRisk
      ? "text-[var(--u5-warn)]"
      : isCfChallenge
        ? "text-[var(--u5-blue)]"
        : t.reachable
          ? "text-[var(--u5-ok)]"
          : "text-[var(--u5-bad)]";
  const dotTone = isHardBlock
    ? "bg-[var(--u5-bad)]"
    : isWarnRisk
      ? "bg-[var(--u5-warn)]"
      : isCfChallenge
        ? "bg-[var(--u5-blue)]"
        : t.reachable
          ? "bg-[var(--u5-ok)]"
          : "bg-[var(--u5-bad)]";
  const barTone = isHardBlock
    ? "bg-[var(--u5-bad)]"
    : isWarnRisk
      ? "bg-[var(--u5-warn)]"
      : t.reachable
        ? "bg-[var(--u5-blue)]"
        : "bg-[var(--u5-bad)]";
  const statusLabel = isCfChallenge
    ? `HTTP ${t.httpStatus} (${tr("CF 质询")})`
    : isHardBlock
      ? `HTTP ${t.httpStatus} (${tr("IP 封禁")})`
      : isWarnRisk
        ? `HTTP ${t.httpStatus} (${tr("限流")})`
        : t.httpStatus
          ? `HTTP ${t.httpStatus}`
          : tr("超时");
  const barPct = t.latencyMs ? Math.min(100, Math.max(4, (t.latencyMs / maxLatency) * 100)) : 0;

  return (
    <div
      title={isCfChallenge ? tr("裸 HTTP 探针触发 Cloudflare 浏览器 JS 质询，非 IP 封禁；请结合 API 端点验证真实连通性") : undefined}
      className="grid grid-cols-12 items-center gap-2 py-2.5 text-[length:var(--u5-fs-xs)]"
    >
      <div className="col-span-5 flex min-w-0 items-center gap-2">
        <span className={`h-2 w-2 shrink-0 rounded-full ${dotTone}`} />
        <span className="truncate font-medium text-[var(--u5-ink)]">{t.name}</span>
        <span className="shrink-0 rounded-[4px] bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[var(--u5-ink-3)]">
          {laneLabel(t.lane)}
        </span>
      </div>
      <div className="col-span-3 hidden sm:block">
        <div className="u5-meter-track">
          <div className={`u5-meter-fill ${barTone}`} style={{ transform: `scaleX(${barPct / 100})` }} />
        </div>
      </div>
      <div className="col-span-7 flex items-center justify-end gap-3 u5-mono sm:col-span-4">
        <span className={`whitespace-nowrap ${statusTone}`}>{statusLabel}</span>
        <span className="w-[52px] shrink-0 whitespace-nowrap text-right text-[var(--u5-ink-2)]">
          {t.latencyMs ? `${Math.round(t.latencyMs)} ms` : "-"}
        </span>
      </div>
    </div>
  );
}

let cachedEgressAudit: EgressAuditResult | null = null;

export function EgressLabView({
  onOpenProxy,
  onOpenMachines,
}: {
  onOpenProxy: () => void;
  onOpenMachines: () => void;
}) {
  const { router, wanOnline, mihomo, proxyGroups, fleetNodes } = useTelemetrySlice(selectEgressSlice, shallowEqual);
  const [audit, setAudit] = useState<EgressAuditResult | null>(() => cachedEgressAudit);
  const [loading, setLoading] = useState(() => !cachedEgressAudit);
  const [errMsg, setErrMsg] = useState("");
  const [copiedIp, setCopiedIp] = useState<string | null>(null);
  const [rtc, setRtc] = useState<WebRTCProbeState>({ running: false, done: false, publicIps: [], localIps: [] });

  const loadAudit = useCallback((force: boolean) => {
    setLoading(true);
    setErrMsg("");
    fetchEgressAudit(force)
      .then((res) => {
        cachedEgressAudit = res;
        setAudit(res);
      })
      .catch((err) => setErrMsg(err instanceof Error ? err.message : tr("探测失败")))
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    const ctrl = new AbortController();
    fetchEgressAudit(false, ctrl.signal)
      .then((res) => {
        if (!ctrl.signal.aborted) {
          cachedEgressAudit = res;
          setAudit(res);
        }
      })
      .catch((err) => {
        if (!ctrl.signal.aborted && !cachedEgressAudit) {
          setErrMsg(err instanceof Error ? err.message : tr("探测失败"));
        }
      })
      .finally(() => {
        if (!ctrl.signal.aborted) setLoading(false);
      });
    return () => ctrl.abort();
  }, []);

  const copyIP = (ip?: string) => {
    if (!ip) return;
    void navigator.clipboard?.writeText(ip);
    setCopiedIp(ip);
    window.setTimeout(() => setCopiedIp((cur) => (cur === ip ? null : cur)), 1800);
  };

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
  const maxLatency = Math.max(400, ...(audit?.targets ?? []).map((t) => t.latencyMs ?? 0));

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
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
              className="u5-btn u5-btn-primary h-[30px] min-w-[104px] text-[length:var(--u5-fs-xs)]"
            >
              {loading ? tr("全项探测中…") : tr("重新全项探测")}
            </button>
            <button
              type="button"
              onClick={onOpenProxy}
              className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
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

        {/* Unified 3-Lane Purity Instrument */}
        <section className="flex flex-col gap-3">
          <div className="flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("三路出口实时画像")}</span>
            <a
              href={primaryProxyIp ? `https://ip.net.coffee/ip/${primaryProxyIp}` : "https://ip.net.coffee/"}
              target="_blank"
              rel="noopener noreferrer"
              className="text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
            >
              {tr("在 Net.Coffee 查看深度档案")}
            </a>
          </div>

          <div className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] lg:grid-cols-3 lg:divide-x lg:divide-y-0">
            {(audit?.lanes ?? [
              { id: "direct", label: tr("家宽直连 (Direct)"), online: wanOnline },
              { id: "proxy", label: tr("VPS 代理出口 (Auto)"), online: mihomo.online },
              { id: "residential", label: tr("AI 住宅专线 (:7899)"), online: false },
            ]).map((lane, idx) => (
              <div key={lane.id} className={`flex flex-col justify-between gap-4 py-4 lg:py-5 ${idx > 0 ? "lg:pl-6" : ""} ${idx < 2 ? "lg:pr-6" : ""}`}>
                <div className="flex items-center justify-between gap-3">
                  <div className="min-w-0">
                    <div className="flex items-center gap-2">
                      <span className={`h-2 w-2 shrink-0 rounded-full ${lane.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                      <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{lane.label}</span>
                    </div>
                    <button
                      type="button"
                      onClick={() => copyIP(lane.ip)}
                      className="u5-tactile mt-1.5 inline-flex max-w-full items-center gap-2 text-left u5-mono text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)] hover:text-[var(--u5-blue)]"
                      title={lane.ip ? tr("复制 IP") : undefined}
                    >
                      <span className="truncate">{lane.ip || (loading ? tr("探测中…") : tr("未获取"))}</span>
                      {copiedIp && copiedIp === lane.ip && (
                        <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">{tr("已复制")}</span>
                      )}
                    </button>
                  </div>
                  <PurityRing score={lane.purityScore} grade={lane.grade} />
                </div>

                <div className="flex flex-col gap-1.5 text-[length:var(--u5-fs-xs)]">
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

        <InlineProxySwitcher groups={activeProxySummary} onSwitched={() => loadAudit(true)} />

        {/* Split-Routing Matrix + Privacy Guardrails */}
        <section className="grid grid-cols-1 gap-8 lg:grid-cols-12">
          <div className="flex flex-col gap-3 lg:col-span-7">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("AI 服务与全球分流连通实测")}
            </span>
            <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)]">
              {(audit?.targets ?? []).map((t) => (
                <TargetProbeRow key={t.name} t={t} maxLatency={maxLatency} />
              ))}
              {!audit && (
                <div className="py-6 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {loading ? tr("正在并发探测 8 个核心分流目标…") : tr("暂无探测数据")}
                </div>
              )}
            </div>
          </div>

          <div className="flex flex-col gap-4 lg:col-span-5 lg:border-l lg:border-[var(--u5-hairline)] lg:pl-7">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("隐私防泄露与家宽护栏")}
            </span>
            <div className="divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
              {[
                { label: tr("STUN / WebRTC 拦截"), ok: audit?.guardrails.stunReject },
                { label: tr("住宅专线端口 :7899"), ok: audit?.guardrails.resiProxyListening },
                { label: tr("双路由热备互检"), ok: audit?.guardrails.peerWatchActive },
                { label: tr("每周自动网络审计"), ok: audit?.guardrails.weeklyAuditActive },
              ].map((item) => (
                <div key={item.label} className="flex items-center justify-between gap-3 py-2.5">
                  <div className="flex min-w-0 items-center gap-2">
                    <span
                      className={`h-2 w-2 shrink-0 rounded-full ${
                        !audit ? "bg-[var(--u5-subtle)]" : item.ok ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]"
                      }`}
                    />
                    <span className="text-[var(--u5-ink)]">{item.label}</span>
                  </div>
                  <span
                    className={`u5-mono shrink-0 whitespace-nowrap font-medium ${
                      !audit ? "text-[var(--u5-ink-3)]" : item.ok ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"
                    }`}
                  >
                    {!audit ? tr("检测中…") : item.ok ? tr("生效") : tr("未启用")}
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
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("Net.Coffee 专项复核入口")}</span>
              <div className="flex flex-wrap gap-1.5 text-[length:var(--u5-fs-xs)]">
                {[
                  { label: tr("综合分流"), url: "https://ip.net.coffee/" },
                  { label: "WebRTC", url: "https://webrtc.net.coffee/" },
                  { label: "DNS", url: "https://dns.net.coffee/" },
                  { label: tr("全球 Ping"), url: "https://ping.net.coffee/" },
                ].map((lnk) => (
                  <a
                    key={lnk.label}
                    href={lnk.url}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="u5-tactile rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] px-2.5 py-1 text-[var(--u5-ink-2)] hover:border-[var(--u5-blue)] hover:text-[var(--u5-blue)]"
                  >
                    {lnk.label}
                  </a>
                ))}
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
    </div>
  );
}
