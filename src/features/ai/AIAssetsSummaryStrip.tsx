import { tr } from "../../i18n/index.ts";
import {
  InstrumentPanel,
  KpiMetricTile,
  SegmentedCapacityBar,
  type CapacitySegment,
} from "../../components/v5/UniFiPrimitives";
import type {
  AIAssetsFleetResponse,
  AIAssetsNodeSnapshot,
} from "../../engine/api/controlPlaneApi";

export function AIAssetsSummaryStrip({
  summary,
  nodes,
}: {
  summary?: AIAssetsFleetResponse["summary"];
  nodes: AIAssetsNodeSnapshot[];
}) {
  const uniqueSkills = summary?.uniqueSkills ?? 0;
  const driftedSkills = summary?.driftedSkills ?? 0;
  const missingSkills = summary?.missingSkills ?? 0;
  const syncedSkills = Math.max(0, uniqueSkills - driftedSkills - missingSkills);
  const brokenMcps = summary?.brokenMcps ?? 0;

  const skillSegments: CapacitySegment[] =
    uniqueSkills > 0
      ? [
          { id: "synced", label: tr("一致已同步"), value: syncedSkills, tone: "ok", displayValue: `${syncedSkills}` },
          { id: "drifted", label: tr("版本漂移"), value: driftedSkills, tone: "warn", displayValue: `${driftedSkills}` },
          { id: "missing", label: tr("节点缺失"), value: missingSkills, tone: "offline", displayValue: `${missingSkills}` },
        ]
      : [];

  return (
    <div className="flex flex-col gap-3">
      <section className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4" aria-label={tr("全网 AI 资产概览")}>
        <KpiMetricTile
          label={tr("已纳管节点")}
          value={summary ? `${summary.onlineNodes}/${summary.totalNodes}` : "—"}
          unit={tr("在线新鲜")}
          tone={(summary?.onlineNodes ?? 0) > 0 ? "ok" : "default"}
          detail={nodes.length > 0 ? nodes.map((n) => n.nodeId.toUpperCase()).join(" · ") : tr("等待首次扫描上报")}
        />
        <KpiMetricTile
          label={tr("全网 MCP 服务")}
          value={summary?.uniqueMcps ?? 0}
          unit={brokenMcps > 0 ? tr("{0} 项命令异常", brokenMcps) : tr("命令全部就绪")}
          tone={brokenMcps > 0 ? "warn" : "ok"}
          detail={tr("共 {0} 个客户端绑定实例", summary?.totalMcpBindings ?? 0)}
        />
        <KpiMetricTile
          label={tr("全网 Skills 技能")}
          value={uniqueSkills}
          unit={tr("漂移 {0} / 缺失 {1}", driftedSkills, missingSkills)}
          tone={driftedSkills > 0 ? "warn" : "blue"}
          detail={tr("按 SKILL.md SHA-256 校验一致性")}
        />
        <KpiMetricTile
          label={tr("插件与密钥保护")}
          value={summary?.uniquePlugins ?? 0}
          unit={tr("脱敏模式")}
          tone="ok"
          detail={tr("仅同步键名与模板，绝不落盘明文密钥")}
        />
      </section>

      {skillSegments.length > 0 && (
        <InstrumentPanel
          title={tr("全网 Skills 一致性分布")}
          subtitle={tr("基准 SHA-256 校验")}
          badge={`${syncedSkills}/${uniqueSkills}`}
          badgeTone={driftedSkills > 0 || missingSkills > 0 ? "warn" : "ok"}
        >
          <SegmentedCapacityBar total={uniqueSkills} segments={skillSegments} unit="" />
        </InstrumentPanel>
      )}
    </div>
  );
}
