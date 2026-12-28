import { tr } from "../../i18n/index.ts";
import type { EgressAuditResult } from "../../engine/api/controlPlaneApi";

export function EgressOverviewStrip({
  audit,
  wanOnline,
  loading,
  onSelectSection,
}: {
  audit: EgressAuditResult | null;
  wanOnline: boolean;
  loading: boolean;
  onSelectSection: (section: "overview" | "split" | "privacy" | "ping") => void;
}) {
  const directLane = audit?.lanes?.find((l) => l.id === "direct");
  const trust = audit?.claudeTrust;
  const targets = audit?.targets ?? [];
  const reachableCount = targets.filter((t) => t.reachable).length;
  const dnsClean = audit?.dnsLeak ? !audit.dnsLeak.leaking : null;
  const stunGuarded = audit?.guardrails?.stunReject;
  const privacyOk = dnsClean === true && stunGuarded !== false;

  const trustTone =
    !trust
      ? "text-[var(--u5-ink-3)]"
      : trust.score >= 84
        ? "text-[var(--u5-ok)]"
        : trust.score >= 70
          ? "text-[var(--u5-blue)]"
          : trust.score >= 50
            ? "text-[var(--u5-warn)]"
            : "text-[var(--u5-bad)]";

  return (
    <section className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] sm:grid-cols-2 sm:divide-y-0 lg:grid-cols-4 lg:divide-x">
      {/* 1. Direct Broadband */}
      <div className="flex flex-col gap-1 py-3.5 lg:pr-5">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("家宽直连出口")}</span>
        <div className="flex items-baseline gap-2">
          <span className={`text-[length:var(--u5-fs-lg)] font-semibold ${directLane?.online ?? wanOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
            {directLane?.online ?? wanOnline ? tr("直连畅通") : tr("链路异常")}
          </span>
          {directLane?.latencyMs ? (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {Math.round(directLane.latencyMs)}ms
            </span>
          ) : null}
        </div>
        <div className="truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {directLane?.ip
            ? [directLane.ip, directLane.city || directLane.country].filter(Boolean).join(" / ")
            : loading
              ? tr("正在探测公网出口…")
              : tr("等待探测")}
        </div>
      </div>

      {/* 2. AI Trust Purity */}
      <div className="flex flex-col gap-1 py-3.5 lg:px-5">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("AI 出口纯净度")}</span>
        <div className="flex items-baseline gap-2">
          <span className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${trustTone}`}>
            {trust ? tr("{0} 分", trust.score) : "—"}
          </span>
          {trust?.grade && (
            <span className={`text-[length:var(--u5-fs-xs)] font-medium ${trustTone}`}>
              {tr("{0} 级", trust.grade)}
            </span>
          )}
        </div>
        <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {trust?.verdict || (loading ? tr("正在评估风控等级…") : tr("尚未完成评分"))}
        </div>
      </div>

      {/* 3. Global Split Reachability */}
      <div className="flex flex-col gap-1 py-3.5 lg:px-5">
        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span>{tr("全球分流连通")}</span>
          <button
            type="button"
            onClick={() => onSelectSection("split")}
            className="u5-tactile text-[var(--u5-blue)] hover:underline"
          >
            {tr("分流明细")}
          </button>
        </div>
        <div className="flex items-baseline gap-2">
          <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
            {targets.length > 0 ? `${reachableCount}/${targets.length}` : "—"}
          </span>
          <span className={`text-[length:var(--u5-fs-xs)] ${targets.length > 0 && reachableCount === targets.length ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
            {targets.length > 0 ? tr("站点可达") : tr("待检测")}
          </span>
        </div>
        <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {targets.length > 0
            ? reachableCount === targets.length
              ? tr("AI、开发与国内直连全部可达")
              : tr("有 {0} 个站点访问异常", targets.length - reachableCount)
            : tr("点击分流明细查看各站线路")}
        </div>
      </div>

      {/* 4. Privacy & Leak Guard */}
      <div className="flex flex-col gap-1 py-3.5 lg:pl-5">
        <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span>{tr("隐私防泄露")}</span>
          <button
            type="button"
            onClick={() => onSelectSection("privacy")}
            className="u5-tactile text-[var(--u5-blue)] hover:underline"
          >
            {tr("防泄露体检")}
          </button>
        </div>
        <div className="flex items-baseline gap-2">
          <span className={`text-[length:var(--u5-fs-lg)] font-semibold ${dnsClean === null ? "text-[var(--u5-ink-2)]" : privacyOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
            {dnsClean === null ? "—" : privacyOk ? tr("防护正常") : tr("建议核查")}
          </span>
        </div>
        <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {audit?.dnsLeak?.summary || (stunGuarded ? tr("STUN 拦截已启用") : tr("查看 DNS 与 WebRTC 状态"))}
        </div>
      </div>
    </section>
  );
}
