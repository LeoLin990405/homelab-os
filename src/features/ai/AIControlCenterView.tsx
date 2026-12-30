import { useCallback, useEffect, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  fetchIncidents,
  fetchV2Actions,
  runControlPlaneAction,
  type ActionAuditRecord,
  type ActionSpecItem,
  type IncidentItem,
  type IncidentSummaryStats,
  type SpokePresence,
} from "../../engine/api/controlPlaneApi";
import { fetchTokensStatus, type TokensStatusResponse } from "../../engine/servicesApi";
import { shallowEqual, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { StructuredResultView } from "../../components/v5/StructuredResultView";
import { AiAccessPanel } from "../../components/settings/AiAccessPanel";
import { LocalModelsMonitorPanel } from "../compute/LocalModelsMonitorPanel";
import { AIAuditFeedPanel } from "./AIAuditFeedPanel";
import { AIAssetsHubPanel } from "./AIAssetsHubPanel";
import { AICapabilityMapPanel } from "./AICapabilityMapPanel";
import { AIIncidentsPanel } from "./AIIncidentsPanel";
import {
  formatHumanDuration,
  formatSpokeRole,
  resolveMachineLabel,
  translateCapability,
} from "./aiHumanize";

let cachedAIState: {
  spokes: SpokePresence[];
  catalog: ActionSpecItem[];
  recent: ActionAuditRecord[];
  tokensStatus: TokensStatusResponse | null;
  incidentSummary: IncidentSummaryStats | null;
  incidents: IncidentItem[];
  healthScore: number | null;
} | null = null;

function selectAiTelemetry(state: TelemetryState) {
  return {
    fleetNodes: state.snap.fleetNodes ?? [],
    clients: state.snap.clients ?? [],
  };
}

function AIOverviewStrip({
  spokes,
  catalog,
  recent,
  tokensStatus,
  hostNameMap,
  onOpenAccessTab,
}: {
  spokes: SpokePresence[];
  catalog: ActionSpecItem[];
  recent: ActionAuditRecord[];
  tokensStatus: TokensStatusResponse | null;
  hostNameMap: Record<string, string>;
  onOpenAccessTab?: () => void;
}) {
  const [showChannels, setShowChannels] = useState(false);

  const onlineSpokes = spokes.filter((s) => s.online);
  const tierCounts = useMemo(() => {
    let l0 = 0;
    let l1 = 0;
    let l2 = 0;
    for (const c of catalog) {
      if (c.tier === "L2") l2 += 1;
      else if (c.tier === "L1") l1 += 1;
      else l0 += 1;
    }
    return { l0, l1, l2 };
  }, [catalog]);

  const auditStats = useMemo(() => {
    if (recent.length === 0) return { okRate: 100, failed: 0, avgMs: 0 };
    let ok = 0;
    let sumMs = 0;
    for (const r of recent) {
      if (r.status === "ok") ok += 1;
      sumMs += r.durationMs || 0;
    }
    return {
      okRate: Math.round((ok / recent.length) * 100),
      failed: recent.length - ok,
      avgMs: Math.round(sumMs / recent.length),
    };
  }, [recent]);

  const tokenCount = tokensStatus?.tokens?.length ?? 0;
  const mcpEnabled = Boolean(tokensStatus?.mcpEnabled);

  return (
    <section className="flex flex-col gap-3">
      <div className="u5-kpi-strip">
        {/* Channel Status */}
        <div className="u5-kpi-cell">
          <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>{tr("AI 执行通道")}</span>
            {spokes.length > 0 && (
              <button
                type="button"
                onClick={() => setShowChannels((v) => !v)}
                className="u5-tactile text-[var(--u5-blue)] hover:underline"
              >
                {showChannels ? tr("收起详情") : tr("节点详情")}
              </button>
            )}
          </div>
          <div className="flex items-baseline gap-2">
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {onlineSpokes.length}/{spokes.length}
            </span>
            <span className={`text-[length:var(--u5-fs-xs)] ${onlineSpokes.length > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
              {onlineSpokes.length > 0 ? tr("通道在线") : tr("无在线节点")}
            </span>
          </div>
          <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {spokes.length > 0
              ? spokes.map((sp) => resolveMachineLabel(sp.id, hostNameMap)).join(" / ")
              : tr("等待执行节点接入")}
          </div>
        </div>

        {/* Capability Boundaries */}
        <div className="u5-kpi-cell">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("白名单能力边界")}</span>
          <div className="flex items-baseline gap-2">
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {catalog.length}
            </span>
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("项受控能力")}</span>
          </div>
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("只读 {0} / 运维 {1} / 高危 {2}", tierCounts.l0, tierCounts.l1, tierCounts.l2)}
          </div>
        </div>

        {/* Recent Audit Health */}
        <div className="u5-kpi-cell">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("近期执行表现")}</span>
          <div className="flex items-baseline gap-2">
            <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              {auditStats.okRate}%
            </span>
            <span className={`text-[length:var(--u5-fs-xs)] ${auditStats.failed > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"}`}>
              {auditStats.failed > 0 ? tr("{0} 次异常", auditStats.failed) : tr("全部正常")}
            </span>
          </div>
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {recent.length > 0
              ? tr("共 {0} 次记录，平均耗时 {1}", recent.length, formatHumanDuration(auditStats.avgMs))
              : tr("暂无执行记录")}
          </div>
        </div>

        {/* MCP & Token Governance */}
        <div className="u5-kpi-cell">
          <div className="flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span>{tr("MCP 外部接入")}</span>
            {onOpenAccessTab && (
              <button
                type="button"
                onClick={onOpenAccessTab}
                className="u5-tactile text-[var(--u5-blue)] hover:underline"
              >
                {tr("管理密钥")}
              </button>
            )}
          </div>
          <div className="flex items-baseline gap-2">
            <span className={`text-[length:var(--u5-fs-lg)] font-semibold ${mcpEnabled ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-2)]"}`}>
              {tokensStatus ? (mcpEnabled ? tr("已开启") : tr("未开启")) : "—"}
            </span>
          </div>
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tokensStatus ? tr("已签发 {0} 个受限授权令牌", tokenCount) : tr("点击管理 MCP 与接口令牌")}
          </div>
        </div>
      </div>

      {showChannels && spokes.length > 0 && (
        <div className="grid grid-cols-1 gap-4 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-3.5 sm:grid-cols-2">
          {spokes.map((sp, idx) => (
            <div key={sp.id} className="flex flex-col gap-2">
              <div className="flex items-center justify-between gap-2">
                <div className="flex items-center gap-2">
                  <span className={`h-2 w-2 rounded-full ${sp.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                  <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                    {resolveMachineLabel(sp.id, hostNameMap)}
                  </span>
                  <span className="u5-badge bg-[var(--u5-surface)] text-[var(--u5-ink-2)]">
                    {formatSpokeRole(sp, idx)}
                  </span>
                </div>
                <span className={`text-[length:var(--u5-fs-xs)] ${sp.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
                  {sp.online ? tr("在线") : tr("离线")}
                </span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                {(sp.capabilities ?? []).map((c) => (
                  <span key={c} className="u5-badge bg-[var(--u5-surface)] text-[var(--u5-ink-2)]">
                    {translateCapability(c)}
                  </span>
                ))}
              </div>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

export function AIControlCenterView({
  subTab = "main",
  onSubTabChange,
}: {
  subTab?: string;
  onSubTabChange?: (tab: string) => void;
}) {
  const { fleetNodes, clients } = useTelemetrySlice(selectAiTelemetry, shallowEqual);
  const [spokes, setSpokes] = useState<SpokePresence[]>(() => cachedAIState?.spokes ?? []);
  const [catalog, setCatalog] = useState<ActionSpecItem[]>(() => cachedAIState?.catalog ?? []);
  const [recent, setRecent] = useState<ActionAuditRecord[]>(() => cachedAIState?.recent ?? []);
  const [tokensStatus, setTokensStatus] = useState<TokensStatusResponse | null>(() => cachedAIState?.tokensStatus ?? null);
  const [incidentState, setIncidentState] = useState<{
    summary: IncidentSummaryStats | null;
    incidents: IncidentItem[];
    healthScore: number | null;
  }>(() => ({
    summary: cachedAIState?.incidentSummary ?? null,
    incidents: cachedAIState?.incidents ?? [],
    healthScore: cachedAIState?.healthScore ?? null,
  }));
  const [loading, setLoading] = useState(() => !cachedAIState);
  const [verifyState, setVerifyState] = useState<{
    busy: string | null;
    err: string;
    result: { title: string; data: unknown } | null;
  }>({ busy: null, err: "", result: null });

  const hostNameMap = useMemo(() => {
    const map: Record<string, string> = {};
    for (const node of fleetNodes) {
      if (node.id && node.name) {
        map[node.id.toLowerCase()] = node.name;
      }
    }
    return map;
  }, [fleetNodes]);

  const reload = useCallback(() => {
    Promise.allSettled([fetchV2Actions(), fetchTokensStatus(), fetchIncidents()])
      .then(([actRes, tokRes, incRes]) => {
        const act = actRes.status === "fulfilled" ? actRes.value : null;
        const tok = tokRes.status === "fulfilled" ? tokRes.value : cachedAIState?.tokensStatus ?? null;
        const inc = incRes.status === "fulfilled" && incRes.value?.ok ? incRes.value : null;
        const next = {
          spokes: act?.spokes ?? cachedAIState?.spokes ?? [],
          catalog: act?.catalog ?? cachedAIState?.catalog ?? [],
          recent: act?.recent ?? cachedAIState?.recent ?? [],
          tokensStatus: tok,
          incidentSummary: inc?.snapshot?.summary ?? cachedAIState?.incidentSummary ?? null,
          incidents: inc?.snapshot?.incidents ?? cachedAIState?.incidents ?? [],
          healthScore: typeof inc?.healthScore === "number" ? inc.healthScore : cachedAIState?.healthScore ?? null,
        };
        cachedAIState = next;
        setSpokes(next.spokes);
        setCatalog(next.catalog);
        setRecent(next.recent);
        setTokensStatus(next.tokensStatus);
        setIncidentState({
          summary: next.incidentSummary,
          incidents: next.incidents,
          healthScore: next.healthScore,
        });
      })
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    reload();
  }, [reload]);

  const runVerify = async (action: string, humanTitle: string) => {
    setVerifyState({ busy: action, err: "", result: null });
    try {
      const rec = await runControlPlaneAction(action, {});
      setVerifyState({
        busy: null,
        err: "",
        result: {
          title: tr("{0}（{1}）", humanTitle, formatHumanDuration(rec.durationMs)),
          data: rec.result ?? rec,
        },
      });
      reload();
    } catch (err) {
      setVerifyState({
        busy: null,
        err: err instanceof Error ? err.message : tr("通道验证失败"),
        result: null,
      });
    }
  };

  if (subTab === "models") {
    return (
      <div className="u5-pane-scroll flex-1">
        <div className="u5-studio-page">
          <LocalModelsMonitorPanel />
        </div>
      </div>
    );
  }

  if (subTab === "assets") {
    return <AIAssetsHubPanel onOpenModels={onSubTabChange ? () => onSubTabChange("models") : undefined} />;
  }

  if (subTab === "access") {
    return (
      <div className="u5-pane-scroll flex-1">
        <div className="u5-studio-page">
          <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--u5-hairline)] pb-5">
            <div className="flex flex-col gap-1">
              <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
                {tr("MCP 接口与 AI 授权密钥")}
              </h1>
              <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                {tr("管理外部 AI 客户端与 CLI 工具的接口开关、权限范围与受限令牌")}
              </p>
            </div>
          </header>
          <AiAccessPanel clients={clients} compact={false} />
        </div>
      </div>
    );
  }

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-4">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("AI 指令与审计看板")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("集中观测 AI 代理、CLI 工具与系统后台执行的全部动作，查阅白名单能力边界")}
            </p>
          </div>
          <div className="flex items-center gap-2">
            {onSubTabChange && (
              <>
                <button
                  type="button"
                  onClick={() => onSubTabChange("models")}
                  className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
                >
                  {tr("模型与算力")}
                </button>
                <button
                  type="button"
                  onClick={() => onSubTabChange("assets")}
                  className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
                >
                  {tr("MCP 与 Skills 中心")}
                </button>
              </>
            )}
            <button
              type="button"
              disabled={verifyState.busy !== null}
              onClick={() => void runVerify("knowledge.status", tr("检查知识库与向量状态"))}
              className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
            >
              {verifyState.busy === "knowledge.status" ? tr("验证中…") : tr("验证通道")}
            </button>
            <button
              type="button"
              onClick={reload}
              className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
            >
              {tr("刷新")}
            </button>
          </div>
        </header>

        <AIOverviewStrip
          spokes={spokes}
          catalog={catalog}
          recent={recent}
          tokensStatus={tokensStatus}
          hostNameMap={hostNameMap}
          onOpenAccessTab={onSubTabChange ? () => onSubTabChange("access") : undefined}
        />

        {verifyState.err && (
          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{verifyState.err}</div>
        )}
        {verifyState.result && (
          <StructuredResultView
            title={verifyState.result.title}
            data={verifyState.result.data}
            onClose={() => setVerifyState((s) => ({ ...s, result: null }))}
          />
        )}

        <AIIncidentsPanel
          summary={incidentState.summary}
          incidents={incidentState.incidents}
          healthScore={incidentState.healthScore}
          hostNameMap={hostNameMap}
          loading={loading}
        />

        <section className="grid grid-cols-1 gap-6 lg:grid-cols-12">
          <div className="u5-precision-card lg:col-span-7">
            <AIAuditFeedPanel records={recent} hostNameMap={hostNameMap} loading={loading} />
          </div>
          <div className="u5-precision-card lg:col-span-5">
            <AICapabilityMapPanel
              catalog={catalog}
              busyAction={verifyState.busy}
              onVerifyAction={(name, title) => void runVerify(name, title)}
            />
          </div>
        </section>
      </div>
    </div>
  );
}
