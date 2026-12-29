import { tr } from "../../i18n/index.ts";
import type { EgressAuditResult } from "../../engine/api/controlPlaneApi";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";

function purityGradeHint(grade?: string, score?: number): string {
  if (!grade) return tr("综合评估当前 AI 出口的住宅属性、ASN 信誉、防泄露与目标站风控表现");
  if (grade === "A") {
    return tr("当前 {0} 分（A 级）：住宅属性与风控信誉优秀，适合 Claude / AI 高敏访问", score ?? 0);
  }
  if (grade === "B") {
    return tr("当前 {0} 分（B 级）：整体可用，偶发地区或机房风控校验，建议保持防泄露开启", score ?? 0);
  }
  if (grade === "C") {
    return tr("当前 {0} 分（C 级）：机房或共享特征较明显，访问 AI 服务易触发验证码或限流", score ?? 0);
  }
  return tr("当前 {0} 分（{1} 级）：风控风险较高，建议切换住宅专线或检查分流规则", score ?? 0, grade);
}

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

  const showSkel = loading && !audit;

  return (
    <section className="u5-kpi-strip">
      {/* 1. Direct Broadband */}
      <div className="u5-kpi-cell">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("家宽直连出口")}</span>
        <div className="flex items-baseline gap-2">
          <ModernTooltip
            content={tr("家宽运营商直连公网线路，用于国内站点直出与全网基础连通基线对比")}
          >
            <span
              className={`cursor-help text-[length:var(--u5-fs-lg)] font-semibold ${
                directLane?.online ?? wanOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"
              }`}
            >
              {directLane?.online ?? wanOnline ? tr("直连畅通") : tr("链路异常")}
            </span>
          </ModernTooltip>
          {directLane?.latencyMs ? (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {Math.round(directLane.latencyMs)}ms
            </span>
          ) : null}
        </div>
        {showSkel ? (
          <span className="u5-skel-line mt-1 w-32" />
        ) : (
          <div className="truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {directLane?.ip
              ? [directLane.ip, directLane.city || directLane.country].filter(Boolean).join(" / ")
              : loading
                ? tr("正在探测公网出口…")
                : tr("等待探测")}
          </div>
        )}
      </div>

      {/* 2. AI Trust Purity */}
      <div className="u5-kpi-cell">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("AI 出口纯净度")}</span>
        <div className="flex items-baseline gap-2">
          {showSkel ? (
            <span className="u5-skel-line my-1.5 h-4 w-20" />
          ) : (
            <ModernTooltip content={purityGradeHint(trust?.grade, trust?.score)}>
              <span className="inline-flex cursor-help items-baseline gap-2">
                <span className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold ${trustTone}`}>
                  {trust ? tr("{0} 分", trust.score) : "—"}
                </span>
                {trust?.grade && (
                  <span className={`u5-badge bg-[var(--u5-subtle)] ${trustTone}`}>
                    {tr("{0} 级", trust.grade)}
                  </span>
                )}
              </span>
            </ModernTooltip>
          )}
        </div>
        {showSkel ? (
          <span className="u5-skel-line mt-1 w-36" />
        ) : (
          <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {trust?.verdict || (loading ? tr("正在评估风控等级…") : tr("尚未完成评分"))}
          </div>
        )}
      </div>

      {/* 3. Global Split Reachability */}
      <div className="u5-kpi-cell">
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
          {showSkel ? (
            <span className="u5-skel-line my-1.5 h-4 w-24" />
          ) : (
            <ModernTooltip
              content={tr("按实际分流策略实测 AI 服务、代码仓库与国内常用站点的 HTTP 可达性")}
            >
              <span className="inline-flex cursor-help items-baseline gap-2">
                <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  {targets.length > 0 ? `${reachableCount}/${targets.length}` : "—"}
                </span>
                <span
                  className={`text-[length:var(--u5-fs-xs)] ${
                    targets.length > 0 && reachableCount === targets.length
                      ? "text-[var(--u5-ok)]"
                      : "text-[var(--u5-ink-3)]"
                  }`}
                >
                  {targets.length > 0 ? tr("站点可达") : tr("待检测")}
                </span>
              </span>
            </ModernTooltip>
          )}
        </div>
        {showSkel ? (
          <span className="u5-skel-line mt-1 w-32" />
        ) : (
          <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {targets.length > 0
              ? reachableCount === targets.length
                ? tr("AI、开发与国内直连全部可达")
                : tr("有 {0} 个站点访问异常", targets.length - reachableCount)
              : tr("点击分流明细查看各站线路")}
          </div>
        )}
      </div>

      {/* 4. Privacy & Leak Guard */}
      <div className="u5-kpi-cell">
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
          {showSkel ? (
            <span className="u5-skel-line my-1.5 h-4 w-20" />
          ) : (
            <ModernTooltip
              content={
                privacyOk
                  ? tr("DNS 解析未发现跨境泄露且网关 STUN/UDP 防护已开启，可防止 WebRTC 暴露真实家宽 IP")
                  : tr("检测到 DNS 解析偏移或 STUN 拦截未确认，建议进入防泄露体检核查出口解析")
              }
            >
              <span
                className={`cursor-help text-[length:var(--u5-fs-lg)] font-semibold ${
                  dnsClean === null
                    ? "text-[var(--u5-ink-2)]"
                    : privacyOk
                      ? "text-[var(--u5-ok)]"
                      : "text-[var(--u5-warn)]"
                }`}
              >
                {dnsClean === null ? "—" : privacyOk ? tr("防护正常") : tr("建议核查")}
              </span>
            </ModernTooltip>
          )}
        </div>
        {showSkel ? (
          <span className="u5-skel-line mt-1 w-36" />
        ) : (
          <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {audit?.dnsLeak?.summary || (stunGuarded ? tr("STUN 拦截已启用") : tr("查看 DNS 与 WebRTC 状态"))}
          </div>
        )}
      </div>
    </section>
  );
}
