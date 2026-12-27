import { useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchEgressPing,
  type ClaudeTrustReport,
  type DNSLeakReport,
  type EgressAuditResult,
  type EgressPingResult,
  type EgressTargetResult,
} from "../../engine/api/controlPlaneApi";

export interface WebRTCProbeState {
  running: boolean;
  done: boolean;
  publicIps: string[];
  localIps: string[];
  error?: string;
}

function trustStroke(score: number): string {
  if (score >= 84) return "var(--u5-ok)";
  if (score >= 70) return "var(--u5-blue)";
  if (score >= 50) return "var(--u5-warn)";
  return "var(--u5-bad)";
}

function trustTone(score: number): string {
  if (score >= 84) return "text-[var(--u5-ok)]";
  if (score >= 70) return "text-[var(--u5-blue)]";
  if (score >= 50) return "text-[var(--u5-warn)]";
  return "text-[var(--u5-bad)]";
}

function laneLabel(lane: string): string {
  if (lane === "residential") return tr("住宅专线");
  if (lane === "direct") return tr("家宽直连");
  return tr("VPS 代理");
}

export function ClaudeTrustPanel({ report, loading }: { report?: ClaudeTrustReport; loading: boolean }) {
  const score = report?.score ?? 0;
  const r = 30;
  const circ = 2 * Math.PI * r;
  const dash = (Math.max(0, Math.min(100, score)) / 100) * circ;

  return (
    <section className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-5">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-[var(--u5-hairline)] pb-4">
        <div className="flex items-center gap-4">
          <div className="relative flex h-[72px] w-[72px] shrink-0 items-center justify-center">
            <svg viewBox="0 0 72 72" className="h-[72px] w-[72px] -rotate-90" aria-hidden="true">
              <circle cx="36" cy="36" r={r} fill="none" stroke="var(--u5-hairline)" strokeWidth="4.5" />
              <circle
                cx="36"
                cy="36"
                r={r}
                fill="none"
                stroke={report ? trustStroke(score) : "var(--u5-hairline)"}
                strokeWidth="4.5"
                strokeLinecap="round"
                strokeDasharray={`${dash.toFixed(1)} ${circ.toFixed(1)}`}
              />
            </svg>
            <div className="absolute flex flex-col items-center leading-none">
              <span className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${report ? trustTone(score) : "text-[var(--u5-ink-3)]"}`}>
                {report ? score : "-"}
              </span>
              <span className="mt-0.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{report?.grade || "-"}</span>
            </div>
          </div>
          <div className="flex flex-col gap-1">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("AI 出口纯净度与 Claude 信任评分")}
              </h2>
              {report?.exitIp && (
                <span className="u5-badge u5-mono bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                  {report.exitIp}
                </span>
              )}
            </div>
            <p className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              {report?.verdict || (loading ? tr("正在评估 AI 出口纯净度与风控风险…") : tr("点击重新全项探测生成评分"))}
            </p>
          </div>
        </div>
      </div>

      {report && report.factors.length > 0 && (
        <div className="mt-3 grid grid-cols-1 gap-x-6 divide-y divide-[var(--u5-hairline)] md:grid-cols-2 md:divide-y-0">
          {report.factors.map((f) => {
            const dot =
              f.status === "pass"
                ? "bg-[var(--u5-ok)]"
                : f.status === "warn"
                  ? "bg-[var(--u5-warn)]"
                  : "bg-[var(--u5-bad)]";
            const tone =
              f.status === "pass"
                ? "text-[var(--u5-ok)]"
                : f.status === "warn"
                  ? "text-[var(--u5-warn)]"
                  : "text-[var(--u5-bad)]";
            return (
              <div key={f.id} className="flex items-start justify-between gap-3 border-b border-[var(--u5-hairline)] py-2.5 text-[length:var(--u5-fs-xs)]">
                <div className="flex min-w-0 items-start gap-2">
                  <span className={`mt-1.5 h-2 w-2 shrink-0 rounded-full ${dot}`} />
                  <div className="min-w-0">
                    <div className="font-medium text-[var(--u5-ink)]">{f.label}</div>
                    <div className="mt-0.5 text-[var(--u5-ink-3)]">{f.detail}</div>
                  </div>
                </div>
                <span className={`u5-mono shrink-0 whitespace-nowrap font-medium ${tone}`}>
                  {f.delta === 0 ? tr("满分") : `${f.delta}`}
                </span>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}

const TARGET_CATS = [
  { id: "all", label: tr("全部站点") },
  { id: "ai", label: tr("AI 服务") },
  { id: "dev", label: tr("开发与云") },
  { id: "media", label: tr("流媒体与社交") },
  { id: "cn", label: tr("国内家宽直连") },
] as const;

export function SplitRoutingMatrixPanel({ targets, loading }: { targets: EgressTargetResult[]; loading: boolean }) {
  const [cat, setCat] = useState<string>("all");
  const [q, setQ] = useState("");

  const filtered = useMemo(() => {
    const ql = q.trim().toLowerCase();
    return targets.filter((t) => {
      if (cat !== "all" && (t.category || "ai") !== cat) return false;
      if (!ql) return true;
      return (
        t.name.toLowerCase().includes(ql) ||
        t.url.toLowerCase().includes(ql) ||
        (t.exitHint || "").toLowerCase().includes(ql)
      );
    });
  }, [targets, cat, q]);

  const reachableCount = filtered.filter((t) => t.reachable).length;
  const maxLatency = Math.max(400, ...filtered.map((t) => t.latencyMs ?? 0));

  return (
    <section className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-1.5">
          {TARGET_CATS.map((c) => {
            const on = cat === c.id;
            return (
              <button
                key={c.id}
                type="button"
                onClick={() => setCat(c.id)}
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                  on
                    ? "bg-[var(--u5-blue)] text-white"
                    : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {c.label}
              </button>
            );
          })}
        </div>
        <div className="flex items-center gap-3">
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("可达")} {reachableCount}/{filtered.length}
          </span>
          <input
            type="search"
            value={q}
            onChange={(e) => setQ(e.target.value)}
            placeholder={tr("筛选站点或边缘节点…")}
            className="h-[30px] w-[180px] rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
          />
        </div>
      </div>

      <div className="divide-y divide-[var(--u5-hairline)] rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-4">
        {filtered.map((t) => {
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
              key={`${t.category || ""}:${t.name}`}
              title={isCfChallenge ? tr("裸 HTTP 探针触发 Cloudflare 浏览器 JS 质询，非 IP 封禁；请结合 API 端点验证真实连通性") : t.url}
              className="grid grid-cols-12 items-center gap-2 py-2.5 text-[length:var(--u5-fs-xs)]"
            >
              <div className="col-span-6 flex min-w-0 items-center gap-2 sm:col-span-5">
                <span className={`h-2 w-2 shrink-0 rounded-full ${dotTone}`} />
                <span className="truncate font-medium text-[var(--u5-ink)]">{t.name}</span>
                <span className="shrink-0 rounded-[4px] bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[var(--u5-ink-3)]">
                  {laneLabel(t.lane)}
                </span>
                {t.exitHint && (
                  <span className="hidden shrink-0 rounded-[4px] bg-[var(--u5-subtle)] px-1.5 py-0.5 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] md:inline">
                    {t.exitHint}
                  </span>
                )}
              </div>
              <div className="col-span-3 hidden sm:block">
                <div className="u5-meter-track">
                  <div className={`u5-meter-fill ${barTone}`} style={{ transform: `scaleX(${barPct / 100})` }} />
                </div>
              </div>
              <div className="col-span-6 flex items-center justify-end gap-3 u5-mono sm:col-span-4">
                <span className={`whitespace-nowrap ${statusTone}`}>{statusLabel}</span>
                <span className="w-[54px] shrink-0 whitespace-nowrap text-right text-[var(--u5-ink-2)]">
                  {t.latencyMs ? `${Math.round(t.latencyMs)} ms` : "-"}
                </span>
              </div>
            </div>
          );
        })}
        {filtered.length === 0 && (
          <div className="py-8 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {loading ? tr("正在并发探测 28 个全球分流站点…") : tr("没有匹配的分流目标")}
          </div>
        )}
      </div>
    </section>
  );
}

export function PrivacyLeakLabPanel({
  audit,
  dnsLeak,
  rtc,
  onRunWebRTC,
}: {
  audit: EgressAuditResult | null;
  dnsLeak?: DNSLeakReport;
  rtc: WebRTCProbeState;
  onRunWebRTC: () => void;
}) {
  return (
    <section className="grid grid-cols-1 gap-6 lg:grid-cols-2">
      {/* Left: Browser WebRTC ICE Leak Detector */}
      <div className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-5">
        <div className="flex items-center justify-between gap-3">
          <div>
            <h3 className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("WebRTC 真实 IP 防泄露检测")}
            </h3>
            <p className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("在当前浏览器原生发起 ICE/STUN 探测，验证网关是否成功拦住真实公网 IP")}
            </p>
          </div>
          <button
            type="button"
            disabled={rtc.running}
            onClick={onRunWebRTC}
            className="u5-btn u5-btn-primary h-[30px] shrink-0 text-[length:var(--u5-fs-xs)]"
          >
            {rtc.running ? tr("检测中…") : tr("重新检测")}
          </button>
        </div>

        <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-3.5 text-[length:var(--u5-fs-xs)]">
          {!rtc.done ? (
            <span className="text-[var(--u5-ink-3)]">{rtc.running ? tr("正在采集浏览器 ICE 候选地址…") : tr("点击右上角立即发起本地自查")}</span>
          ) : rtc.error ? (
            <span className="text-[var(--u5-warn)]">{rtc.error}</span>
          ) : rtc.publicIps.length === 0 ? (
            <div className="flex flex-col gap-1">
              <span className="font-semibold text-[var(--u5-ok)]">{tr("未检测到公网 IP 泄露（STUN 护栏工作正常）")}</span>
              {rtc.localIps.length > 0 && (
                <span className="u5-mono text-[var(--u5-ink-3)]">
                  {tr("仅可见局域网候选：")} {rtc.localIps.join(", ")}
                </span>
              )}
            </div>
          ) : (
            <div className="flex flex-col gap-1">
              <span className="font-semibold text-[var(--u5-bad)]">
                {tr("检测到公网候选 IP")} {rtc.publicIps.join(", ")}
              </span>
              <span className="text-[var(--u5-ink-3)]">{tr("建议检查网关 sing-box STUN Reject 与浏览器 WebRTC 策略")}</span>
            </div>
          )}
        </div>

        <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
          {[
            { label: tr("STUN / WebRTC 拦截"), ok: audit?.guardrails.stunReject },
            { label: tr("住宅专线端口 :7899"), ok: audit?.guardrails.resiProxyListening },
            { label: tr("双路由热备互检"), ok: audit?.guardrails.peerWatchActive },
            { label: tr("每周自动网络审计"), ok: audit?.guardrails.weeklyAuditActive },
          ].map((item) => (
            <div key={item.label} className="flex items-center justify-between py-2.5">
              <span className="text-[var(--u5-ink)]">{item.label}</span>
              <span className={`u5-mono font-medium ${!audit ? "text-[var(--u5-ink-3)]" : item.ok ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                {!audit ? tr("检测中…") : item.ok ? tr("生效") : tr("未启用")}
              </span>
            </div>
          ))}
        </div>
      </div>

      {/* Right: Native DNS Leak & Resolver Consistency Audit */}
      <div className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-5">
        <div className="flex items-center justify-between gap-2">
          <div>
            <h3 className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("DNS 解析分流与出口一致性审计")}
            </h3>
            <p className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("核对网关解析器链路、家宽归属国与海外代理落地隔离状态")}
            </p>
          </div>
          {dnsLeak && (
            <span
              className={`u5-badge shrink-0 ${
                dnsLeak.leaking
                  ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                  : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
              }`}
            >
              {dnsLeak.leaking ? tr("存在泄露风险") : tr("隔离正常")}
            </span>
          )}
        </div>

        <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-3.5 text-[length:var(--u5-fs-xs)]">
          <div className="font-medium text-[var(--u5-ink)]">{dnsLeak?.summary || tr("等待出口探测结果…")}</div>
          {dnsLeak && (
            <div className="mt-1.5 flex flex-wrap gap-3 u5-mono text-[var(--u5-ink-2)]">
              <span>{tr("家宽归属")}: {dnsLeak.directCountry || "-"}</span>
              <span>{tr("代理落地")}: {dnsLeak.proxyCountry || "-"}</span>
            </div>
          )}
        </div>

        <div className="divide-y divide-[var(--u5-hairline)] border-t border-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
          {(dnsLeak?.resolvers ?? []).map((r, idx) => (
            <div key={`${r.address}-${idx}`} className="flex items-center justify-between gap-3 py-2.5">
              <div className="min-w-0">
                <div className="truncate font-medium text-[var(--u5-ink)]">{r.name}</div>
                <div className="truncate text-[var(--u5-ink-3)]">{r.detail || r.scope}</div>
              </div>
              <span className="u5-mono shrink-0 text-[var(--u5-ink-2)]">{r.address}</span>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}

const PING_PRESETS = [
  "claude.ai",
  "api.anthropic.com",
  "chatgpt.com",
  "github.com",
  "huggingface.co",
  "www.youtube.com",
];

export function MultiLanePingPanel() {
  const [target, setTarget] = useState("claude.ai");
  const [running, setRunning] = useState(false);
  const [result, setResult] = useState<EgressPingResult | null>(null);
  const [err, setErr] = useState("");

  const runPing = async (hostOverride?: string) => {
    const host = (hostOverride ?? target).trim();
    if (!host) return;
    setTarget(host);
    setRunning(true);
    setErr("");
    try {
      const res = await fetchEgressPing(host);
      setResult(res);
    } catch (e) {
      setErr(e instanceof Error ? e.message : tr("探测失败"));
    } finally {
      setRunning(false);
    }
  };

  return (
    <section className="flex flex-col gap-4 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-5">
      <div className="flex flex-col gap-1">
        <h3 className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
          {tr("三路出口实时延迟对比（原生 Ping / HTTP TTFB）")}
        </h3>
        <p className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("输入任意公网域名，从网关同时通过家宽直连、VPS 代理与 AI 住宅专线发起真实连通测速")}
        </p>
      </div>

      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          void runPing();
        }}
      >
        <input
          type="text"
          value={target}
          onChange={(e) => setTarget(e.target.value)}
          placeholder={tr("输入域名，例如 claude.ai 或 github.com")}
          className="h-[34px] min-w-[240px] flex-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)] outline-none focus:border-[var(--u5-blue)]"
        />
        <button
          type="submit"
          disabled={running}
          className="u5-btn u5-btn-primary h-[34px] min-w-[100px] text-[length:var(--u5-fs-xs)]"
        >
          {running ? tr("测速中…") : tr("三路实测")}
        </button>
      </form>

      <div className="flex flex-wrap items-center gap-1.5">
        {PING_PRESETS.map((preset) => (
          <button
            key={preset}
            type="button"
            disabled={running}
            onClick={() => void runPing(preset)}
            className="u5-tactile rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2.5 py-1 u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] hover:text-[var(--u5-blue)]"
          >
            {preset}
          </button>
        ))}
      </div>

      {err && (
        <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
          {err}
        </div>
      )}

      {result && (
        <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
          {result.lanes.map((lane) => (
            <div key={lane.id} className="flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] p-3.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">{lane.label}</span>
                <span
                  className={`u5-badge u5-mono ${
                    lane.reachable
                      ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                      : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                  }`}
                >
                  {lane.httpStatus ? `HTTP ${lane.httpStatus}` : tr("不可达")}
                </span>
              </div>
              <div className="flex items-baseline gap-2">
                <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  {lane.httpMs ? `${Math.round(lane.httpMs)}` : "-"}
                </span>
                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">ms (HTTP TTFB)</span>
              </div>
              <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {lane.tcpMs
                  ? `TCP: ${Math.round(lane.tcpMs)} ms`
                  : lane.error
                    ? lane.error
                    : tr("经代理隧道建立连接")}
              </div>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
