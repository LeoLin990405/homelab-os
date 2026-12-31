import { tr } from "../../i18n/index.ts";
import type { EgressAuditResult } from "../../engine/api/controlPlaneApi";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import {
  InstrumentSkeleton,
  KpiMetricTile,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";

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

  const directOnline = directLane?.online ?? wanOnline;
  const trustTone: TelemetryTone =
    !trust
      ? "default"
      : trust.score >= 84
        ? "ok"
        : trust.score >= 70
          ? "blue"
          : trust.score >= 50
            ? "warn"
            : "bad";

  const targetLatencies = targets
    .map((t) => t.latencyMs)
    .filter((ms): ms is number => typeof ms === "number" && Number.isFinite(ms) && ms > 0);
  const splitTone: TelemetryTone =
    targets.length === 0 ? "default" : reachableCount === targets.length ? "ok" : "warn";
  const privacyTone: TelemetryTone =
    dnsClean === null ? "default" : privacyOk ? "ok" : "warn";

  const showSkel = loading && !audit;

  if (showSkel) {
    return (
      <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label={tr("出口状态总览")}>
        {[0, 1, 2, 3].map((i) => (
          <InstrumentSkeleton key={i} lines={2} minHeightClass="min-h-[84px]" />
        ))}
      </section>
    );
  }

  return (
    <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label={tr("出口状态总览")}>
      <ModernTooltip content={tr("家宽运营商直连公网线路，用于国内站点直出与全网基础连通基线对比")}>
        <div className="cursor-help">
          <KpiMetricTile
            label={tr("家宽直连出口")}
            value={directOnline ? tr("直连畅通") : tr("链路异常")}
            unit={directLane?.latencyMs ? `${Math.round(directLane.latencyMs)}ms` : undefined}
            tone={directOnline ? "ok" : "bad"}
            detail={
              directLane?.ip
                ? [directLane.ip, directLane.city || directLane.country].filter(Boolean).join(" / ")
                : loading
                  ? tr("正在探测公网出口…")
                  : tr("等待探测")
            }
          />
        </div>
      </ModernTooltip>

      <ModernTooltip content={purityGradeHint(trust?.grade, trust?.score)}>
        <div className="cursor-help">
          <KpiMetricTile
            label={tr("AI 出口纯净度")}
            value={trust ? trust.score : "—"}
            unit={trust?.grade ? tr("分 · {0} 级", trust.grade) : trust ? tr("分") : undefined}
            tone={trustTone}
            detail={trust?.verdict || (loading ? tr("正在评估风控等级…") : tr("尚未完成评分"))}
          />
        </div>
      </ModernTooltip>

      <ModernTooltip content={tr("按实际分流策略实测 AI 服务、代码仓库与国内常用站点的 HTTP 可达性")}>
        <div className="cursor-help">
          <KpiMetricTile
            label={tr("全球分流连通")}
            value={targets.length > 0 ? `${reachableCount}/${targets.length}` : "—"}
            unit={targets.length > 0 ? tr("站点可达") : tr("待检测")}
            tone={splitTone}
            sparkline={targetLatencies.length >= 2 ? targetLatencies : undefined}
            detail={
              <span className="flex items-center justify-between gap-2">
                <span className="truncate">
                  {targets.length > 0
                    ? reachableCount === targets.length
                      ? tr("AI、开发与国内直连全部可达")
                      : tr("有 {0} 个站点访问异常", targets.length - reachableCount)
                    : tr("点击分流明细查看各站线路")}
                </span>
                <button
                  type="button"
                  onClick={() => onSelectSection("split")}
                  className="u5-tactile shrink-0 font-sans text-[var(--u5-blue)] hover:underline"
                >
                  {tr("分流明细")}
                </button>
              </span>
            }
          />
        </div>
      </ModernTooltip>

      <ModernTooltip
        content={
          privacyOk
            ? tr("DNS 解析未发现跨境泄露且网关 STUN/UDP 防护已开启，可防止 WebRTC 暴露真实家宽 IP")
            : tr("检测到 DNS 解析偏移或 STUN 拦截未确认，建议进入防泄露体检核查出口解析")
        }
      >
        <div className="cursor-help">
          <KpiMetricTile
            label={tr("隐私防泄露")}
            value={dnsClean === null ? "—" : privacyOk ? tr("防护正常") : tr("建议核查")}
            tone={privacyTone}
            detail={
              <span className="flex items-center justify-between gap-2">
                <span className="truncate">
                  {audit?.dnsLeak?.summary || (stunGuarded ? tr("STUN 拦截已启用") : tr("查看 DNS 与 WebRTC 状态"))}
                </span>
                <button
                  type="button"
                  onClick={() => onSelectSection("privacy")}
                  className="u5-tactile shrink-0 font-sans text-[var(--u5-blue)] hover:underline"
                >
                  {tr("防泄露体检")}
                </button>
              </span>
            }
          />
        </div>
      </ModernTooltip>
    </section>
  );
}
