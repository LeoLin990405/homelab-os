import { tr } from "../../i18n/index.ts";
import type { IncidentItem, IncidentSummaryStats } from "../../engine/api/controlPlaneApi";
import { resolveMachineLabel } from "./aiHumanize";

function humanIncidentStatus(status: string): { label: string; cls: string } {
  switch ((status || "").toLowerCase()) {
    case "open":
      return { label: tr("待分诊"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    case "triaging":
      return { label: tr("巡检排查中"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
    case "escalated":
      return { label: tr("已升级至 AI"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
    case "verifying":
      return { label: tr("复核验证中"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
    case "resolved":
      return { label: tr("已验证恢复"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
    case "dismissed":
      return { label: tr("已归档忽略"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
    default:
      return { label: status || tr("未知"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]" };
  }
}

function humanSeverity(sev: string): { label: string; dot: string } {
  switch ((sev || "").toLowerCase()) {
    case "critical":
      return { label: tr("严重"), dot: "bg-[var(--u5-bad)]" };
    case "warn":
      return { label: tr("关注"), dot: "bg-[var(--u5-warn)]" };
    default:
      return { label: tr("提示"), dot: "bg-[var(--u5-blue)]" };
  }
}

function fmtRelativeTime(ts?: number): string {
  if (!ts || ts <= 0) return "—";
  // Backend stores Unix seconds (~1.8e9); tolerate milliseconds (~1.8e12) too.
  const ms = ts < 1e12 ? ts * 1000 : ts;
  const diffSec = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  if (diffSec < 60) return tr("刚刚");
  if (diffSec < 3600) return tr("{0} 分钟前", Math.floor(diffSec / 60));
  if (diffSec < 86400) return tr("{0} 小时前", Math.floor(diffSec / 3600));
  return tr("{0} 天前", Math.floor(diffSec / 86400));
}

function humanizeIncidentText(raw?: string): string {
  const s = (raw || "").replace(/@{4,}/g, "").replace(/\s+/g, " ").trim();
  if (!s) return "—";
  if (/REMOTE HOST IDENTIFICATION HAS CHANGED/i.test(s)) {
    return tr("SSH 主机指纹已变更（节点重装或换卡后需刷新 known_hosts）");
  }
  if (/no online node has tools\s*\[([^\]]+)\]/i.test(s)) {
    const m = s.match(/no online node has tools\s*\[([^\]]+)\]/i);
    return tr("目标节点缺少所需构建工具（{0}），排队等待超时", m?.[1] || "");
  }
  if (/Fault-injection end-to-end verification/i.test(s)) {
    return tr("端到端故障注入演练验证");
  }
  if (/Fault-injection drill complete/i.test(s)) {
    return tr("故障演练已完成，全闪 NAS 实时遥测正常");
  }
  return s.length > 140 ? `${s.slice(0, 140)}…` : s;
}

export function AIIncidentsPanel({
  summary,
  incidents,
  healthScore,
  hostNameMap,
  loading,
}: {
  summary: IncidentSummaryStats | null;
  incidents: IncidentItem[];
  healthScore: number | null;
  hostNameMap: Record<string, string>;
  loading: boolean;
}) {
  const activeCount = summary?.activeTotal ?? 0;
  const recent = incidents.slice(0, 6);

  return (
    <section className="u5-precision-card flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-baseline gap-2.5">
          <h2 className="u5-sec-title">{tr("自动巡检与安全事件总线")}</h2>
          {typeof healthScore === "number" && (
            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("全网健康评分 {0}/100", healthScore)}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2">
          {summary?.stormPaused && (
            <span className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">
              {tr("告警风暴熔断中")}
            </span>
          )}
          <span
            className={`u5-badge ${
              activeCount > 0
                ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
            }`}
          >
            {activeCount > 0
              ? tr("活跃待处理 {0} 项", activeCount)
              : tr("当前零活跃事故")}
          </span>
        </div>
      </div>

      {summary?.stormPaused && summary.stormReason && (
        <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
          {tr("已触发熔断保护，暂停自动认领以防级联变更：{0}", summary.stormReason)}
        </div>
      )}

      {loading && recent.length === 0 ? (
        <div className="flex flex-col gap-2 py-2">
          <span className="u5-skel-line w-48" />
          <span className="u5-skel-line w-72" />
        </div>
      ) : recent.length === 0 ? (
        <div className="flex items-center justify-between rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 px-3.5 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
          <span>{tr("安全基线巡检（4 路由器 + 7 VPS）、弹性 CI 与全网设备监控均无异常记录")}</span>
          <span className="u5-mono text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ok)]">{tr("全部正常")}</span>
        </div>
      ) : (
        <div className="divide-y divide-[var(--u5-hairline)]">
          {recent.map((inc) => {
            const st = humanIncidentStatus(inc.status);
            const sev = humanSeverity(inc.severity);
            const nodeLabel = inc.nodeId ? resolveMachineLabel(inc.nodeId, hostNameMap) : "";
            return (
              <div
                key={inc.id}
                className="flex flex-col gap-1 rounded-[var(--u5-r-xs)] px-1.5 py-2.5 transition-colors duration-150 hover:bg-[var(--u5-hover)]/65 sm:flex-row sm:items-start sm:justify-between sm:gap-4"
              >
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className={`h-2 w-2 shrink-0 rounded-full ${sev.dot}`} />
                    <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                      {inc.title}
                    </span>
                    {nodeLabel && (
                      <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                        {nodeLabel}
                      </span>
                    )}
                    <span className={`u5-badge ${st.cls}`}>{st.label}</span>
                  </div>
                  <div className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                    {humanizeIncidentText(inc.summary || inc.cause)}
                  </div>
                  {inc.verifyNote && (
                    <div className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">
                      {tr("复核结论：{0}", humanizeIncidentText(inc.verifyNote))}
                    </div>
                  )}
                </div>
                <div className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                  {fmtRelativeTime(inc.updatedAt || inc.createdAt)}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
