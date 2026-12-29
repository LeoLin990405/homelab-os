import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { fetchEgressAudit, type EgressAuditResult } from "../../engine/api/controlPlaneApi";
import { ModernTooltip, notify } from "../../components/ui/RadixPrimitives";
import { InlineProxySwitcher } from "./InlineProxySwitcher";
import { EgressOverviewStrip } from "./EgressOverviewStrip";
import { VpsMaintenanceLedger } from "./VpsMaintenanceLedger";
import { resolveEgressLane } from "../../semantic";
import {
  ClaudeTrustPanel,
  MultiLanePingPanel,
  PrivacyLeakLabPanel,
  SplitRoutingMatrixPanel,
  type WebRTCProbeState,
} from "./NativeCoffeePanels";

const selectEgressSlice = (s: TelemetryState) => ({
  router: s.snap.router,
  wanOnline: s.snap.wanOnline,
  mihomo: s.snap.mihomo,
  proxyGroups: s.snap.proxyGroups,
  fleetNodes: s.snap.fleetNodes,
});

type EgressSection = "overview" | "split" | "privacy" | "ping";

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

function lanePurityExplain(score?: number, grade?: string): string {
  if (!grade) return tr("出口纯净度尚未完成评分，点击右上角「重新检测」触发探测");
  const s = typeof score === "number" ? Math.round(score) : 0;
  if (grade === "A") return tr("纯净度 {0} 分（A 级）：自然住宅/高信誉出口，适合对风控敏感的 AI 站点", s);
  if (grade === "B") return tr("纯净度 {0} 分（B 级）：可用度良好，部分严格服务可能触发额外人机校验", s);
  if (grade === "C") return tr("纯净度 {0} 分（C 级）：机房或共享出口特征明显，建议仅用于常规浏览或下载", s);
  return tr("纯净度 {0} 分（{1} 级）：风控风险较高或出口异常，请核查节点健康状态", s, grade);
}

function ipTypeExplain(ipType?: string): string {
  const s = (ipType || "").toLowerCase();
  if (s.includes("住宅") || s.includes("家宽") || s.includes("residential") || s.includes("isp")) {
    return tr("住宅/宽带类 IP：归属普通终端运营商，目标站点信任度高，不易触发 AI 风控");
  }
  if (s.includes("机房") || s.includes("数据中心") || s.includes("hosting") || s.includes("datacenter") || s.includes("dc")) {
    return tr("机房/数据中心 IP：带宽稳定、延迟低，适合常规代理与开发下载，但高敏 AI 站易限流");
  }
  return tr("识别当前出口公网 IP 属于家庭宽带、双 ISP 住宅还是云厂商机房网段");
}

function PurityRing({ score, grade }: { score?: number; grade?: string }) {
  const pct = Math.max(0, Math.min(100, score ?? 0));
  const r = 20;
  const circ = 2 * Math.PI * r;
  const dash = (pct / 100) * circ;
  return (
    <ModernTooltip content={lanePurityExplain(score, grade)}>
      <div className="relative flex h-12 w-12 shrink-0 cursor-help items-center justify-center">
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
    </ModernTooltip>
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
  const [section, setSection] = useState<EgressSection>("overview");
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
        if (force) {
          notify.success(tr("三路出口与纯净度检测已更新"));
        }
      })
      .catch((err) => {
        const msg = err instanceof Error ? err.message : tr("探测失败");
        setErrMsg(msg);
        if (force) {
          notify.error(tr("出口检测失败：{0}", msg));
        }
      })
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
    if (typeof navigator === "undefined" || !navigator.clipboard) {
      notify.error(tr("当前环境不支持一键复制"));
      return;
    }
    navigator.clipboard
      .writeText(ip)
      .then(() => {
        setCopiedIp(ip);
        notify.success(tr("已复制出口 IP：{0}", ip));
        window.setTimeout(() => setCopiedIp((cur) => (cur === ip ? null : cur)), 1800);
      })
      .catch((err) => {
        console.warn("Failed to copy egress IP", err);
        notify.error(tr("复制出口 IP 失败"));
      });
  };

  const runWebRTCLeakTest = useCallback((announce = false) => {
    if (typeof window === "undefined" || typeof RTCPeerConnection === "undefined") {
      const errText = tr("当前浏览器不支持 WebRTC 探测");
      setRtc({ running: false, done: true, publicIps: [], localIps: [], error: errText });
      if (announce) notify.error(errText);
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
      const pubList = Array.from(pubs);
      const locList = Array.from(locs);
      setRtc({ running: false, done: true, publicIps: pubList, localIps: locList });
      if (announce) {
        if (pubList.length === 0) {
          notify.success(tr("WebRTC 探测完成：未暴露公网直连 IP"));
        } else {
          notify.error(tr("WebRTC 探测发现 {0} 个公网候选地址，请核查 STUN 拦截", pubList.length));
        }
      }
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
        const msg = String(err);
        setRtc({ running: false, done: true, publicIps: [], localIps: [], error: msg });
        if (announce) notify.error(tr("WebRTC 探测失败：{0}", msg));
      });
  }, []);

  // Automatically run browser-side WebRTC self-check when opening the Privacy tab
  useEffect(() => {
    if (section === "privacy" && !rtc.done && !rtc.running) {
      runWebRTCLeakTest(false);
    }
  }, [section, rtc.done, rtc.running, runWebRTCLeakTest]);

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

  const sectionItems: Array<{ id: EgressSection; label: string }> = [
    { id: "overview", label: tr("三路出口与纯净度") },
    { id: "split", label: tr("全球分流矩阵") },
    { id: "privacy", label: tr("隐私防泄露") },
    { id: "ping", label: tr("三路延迟实测") },
  ];

  const humanLaneLabel = (id: string, fallback: string) => resolveEgressLane(id, fallback);

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-4">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("网络出口与纯净度看板")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("集中观测家宽直连、常规代理与 AI 专线状态、全球分流连通性与防泄露体检")}
            </p>
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={loading}
              onClick={() => loadAudit(true)}
              className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
            >
              {loading ? tr("检测中…") : tr("重新检测")}
            </button>
          </div>
        </header>

        <EgressOverviewStrip
          audit={audit}
          wanOnline={wanOnline}
          loading={loading}
          onSelectSection={setSection}
        />

        {/* Calm Sub-Section Switcher */}
        <nav className="flex flex-wrap items-center gap-1" aria-label={tr("诊断模块")}>
          {sectionItems.map((it) => {
            const on = section === it.id;
            return (
              <button
                key={it.id}
                type="button"
                onClick={() => setSection(it.id)}
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                  on
                    ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                    : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {it.label}
              </button>
            );
          })}
        </nav>

        {errMsg && (
          <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-bad)]/30 bg-[var(--u5-bad-soft)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {errMsg}
          </div>
        )}

        {section === "overview" && (
          <>
            {/* Unified 3-Lane Purity Instrument */}
            <section className="u5-precision-card flex flex-col gap-3">
              <div className="flex items-center justify-between">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">{tr("三路出口实时画像")}</span>
                <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {audit?.checkedAt ? new Date(audit.checkedAt).toLocaleTimeString() : ""}
                </span>
              </div>

              <div className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] lg:grid-cols-3 lg:divide-x lg:divide-y-0">
                {(audit?.lanes ?? [
                  { id: "direct", label: tr("家宽直连"), online: wanOnline },
                  { id: "proxy", label: tr("常规代理出口"), online: mihomo.online },
                  { id: "residential", label: tr("AI 住宅专线"), online: false },
                ]).map((lane, idx) => (
                  <div key={lane.id} className={`flex flex-col justify-between gap-4 pt-4 pb-2 lg:pt-4 lg:pb-1 ${idx > 0 ? "lg:pl-6" : ""} ${idx < 2 ? "lg:pr-6" : ""}`}>
                    <div className="flex items-center justify-between gap-3">
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <span className={`h-2 w-2 shrink-0 rounded-full ${lane.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                            {humanLaneLabel(lane.id, lane.label)}
                          </span>
                        </div>
                        {loading && !lane.ip ? (
                          <span className="u5-skel-line mt-2.5 h-4 w-36" />
                        ) : (
                          <button
                            type="button"
                            onClick={() => copyIP(lane.ip)}
                            className="u5-tactile mt-1.5 inline-flex max-w-full items-center gap-2 text-left u5-mono text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)] hover:text-[var(--u5-blue)]"
                            title={lane.ip ? tr("复制 IP") : undefined}
                          >
                            <span className="truncate">{lane.ip || tr("未获取")}</span>
                            {copiedIp && copiedIp === lane.ip && (
                              <span className="u5-badge bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]">{tr("已复制")}</span>
                            )}
                          </button>
                        )}
                      </div>
                      <PurityRing score={lane.purityScore} grade={lane.grade} />
                    </div>

                    <div className="flex flex-col gap-1.5 text-[length:var(--u5-fs-xs)]">
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[var(--u5-ink-3)]">{tr("网络性质")}</span>
                        <ModernTooltip content={ipTypeExplain(lane.ipType)}>
                          <span className="u5-badge cursor-help bg-[var(--u5-subtle)] text-[var(--u5-ink)]">
                            {lane.ipType || lane.error || "-"}
                          </span>
                        </ModernTooltip>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[var(--u5-ink-3)]">{tr("归属地")}</span>
                        <span className="truncate text-[var(--u5-ink-2)]">
                          {[lane.country, lane.city].filter(Boolean).join(" ") || "-"}
                        </span>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[var(--u5-ink-3)]">{tr("运营商归属")}</span>
                        <ModernTooltip
                          content={
                            lane.asn
                              ? tr("自治系统编号 AS{0}，运营商：{1}。住宅宽带 ASN 相比云主机 ASN 更易通过高敏风控", lane.asn, lane.org || lane.isp || "-")
                              : tr("出口 IP 所属自治系统（ASN）与网络运营商")
                          }
                        >
                          <span className="cursor-help truncate u5-mono text-[var(--u5-ink-2)]">
                            {lane.asn ? `AS${lane.asn} ` : ""}{lane.org || lane.isp || "-"}
                          </span>
                        </ModernTooltip>
                      </div>
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-[var(--u5-ink-3)]">{tr("响应延迟与节点")}</span>
                        <span className="u5-mono text-[var(--u5-ink-2)]">
                          {lane.latencyMs ? `${Math.round(lane.latencyMs)} ms` : "-"}
                          {lane.colo ? ` / ${lane.colo}` : ""}
                        </span>
                      </div>
                    </div>
                  </div>
                ))}
              </div>
            </section>

            {/* Native Claude / AI Trust Scorecard */}
            <ClaudeTrustPanel report={audit?.claudeTrust} loading={loading} />

            {/* Read-only Routing Policy Strip with Copy-for-AI CLI */}
            <InlineProxySwitcher groups={activeProxySummary} onOpenProxy={onOpenProxy} />

            {/* Home Broadband & VPS Ledger */}
            <VpsMaintenanceLedger
              router={router}
              wanOnline={wanOnline}
              routerNodes={routerNodes}
              vpsNodes={vpsNodes}
              activeProxySummary={activeProxySummary}
              onOpenMachines={onOpenMachines}
            />
          </>
        )}

        {section === "split" && (
          <SplitRoutingMatrixPanel targets={audit?.targets ?? []} loading={loading} />
        )}

        {section === "privacy" && (
          <PrivacyLeakLabPanel
            audit={audit}
            dnsLeak={audit?.dnsLeak}
            rtc={rtc}
            onRunWebRTC={() => runWebRTCLeakTest(true)}
          />
        )}

        {section === "ping" && <MultiLanePingPanel />}
      </div>
    </div>
  );
}
