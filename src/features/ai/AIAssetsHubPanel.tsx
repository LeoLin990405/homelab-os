import { useCallback, useEffect, useMemo, useState } from "react";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import {
  ActionEmptyState,
  InstrumentSkeleton,
} from "../../components/v5/UniFiPrimitives";
import {
  fetchAIAssets,
  fetchManagedModels,
  runAIAssetsAction,
  type AIAssetsActionRequest,
  type AIAssetsFleetResponse,
  type AIAssetsNodeSnapshot,
  type AIMCPCatalogRow,
  type AISkillCatalogRow,
  type ModelFleetResponse,
  type ModelLaneLiveStatus,
} from "../../engine/api/controlPlaneApi";
import { AIAssetsMcpTab } from "./AIAssetsMcpTab";
import { AIAssetsPluginsTab } from "./AIAssetsPluginsTab";
import { AIAssetsRecallPanel } from "./AIAssetsRecallPanel";
import { AIAssetsSkillsTab } from "./AIAssetsSkillsTab";
import { AIAssetsSummaryStrip } from "./AIAssetsSummaryStrip";
import type { AssetsActionExecutor, AssetsTab } from "./aiAssetsShared";

function AssetsToolbar({
  tab,
  summary,
  nodesCount,
  onlineNodeCount,
  filters,
  nonBaselineNodes,
  busyKey,
  onTabChange,
  onFiltersChange,
  onExecAction,
}: {
  tab: AssetsTab;
  summary?: AIAssetsFleetResponse["summary"];
  nodesCount: number;
  onlineNodeCount: number;
  filters: { query: string; onlyDrift: boolean; onlyOnline: boolean };
  nonBaselineNodes: AIAssetsNodeSnapshot[];
  busyKey: string;
  onTabChange: (t: AssetsTab) => void;
  onFiltersChange: (updater: (f: { query: string; onlyDrift: boolean; onlyOnline: boolean }) => { query: string; onlyDrift: boolean; onlyOnline: boolean }) => void;
  onExecAction: AssetsActionExecutor;
}) {
  return (
    <section className="flex flex-wrap items-center justify-between gap-3">
      <div className="flex items-center gap-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-1">
        {(
          [
            ["recall", tr("语义召回与排序")],
            ["mcps", tr("MCP 矩阵 ({0})", summary?.uniqueMcps ?? 0)],
            ["skills", tr("Skills 矩阵 ({0})", summary?.uniqueSkills ?? 0)],
            ["machines", tr("按机器与插件 ({0})", nodesCount)],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            onClick={() => onTabChange(id)}
            className={`u5-tactile rounded-[var(--u5-r-xs)] px-3 py-1.5 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
              tab === id
                ? "bg-[var(--u5-surface)] text-[var(--u5-ink)] shadow-xs"
                : "text-[var(--u5-ink-3)] hover:text-[var(--u5-ink)]"
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <label className="flex cursor-pointer items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
          <input
            type="checkbox"
            checked={filters.onlyOnline}
            onChange={(e) => onFiltersChange((f) => ({ ...f, onlyOnline: e.target.checked }))}
          />
          <span className="u5-mono">{tr("仅看在线节点 ({0}/{1})", onlineNodeCount, nodesCount)}</span>
        </label>
        {tab !== "machines" && tab !== "recall" && (
          <>
            <input
              type="search"
              value={filters.query}
              onChange={(e) => onFiltersChange((f) => ({ ...f, query: e.target.value }))}
              placeholder={tab === "mcps" ? tr("筛选 MCP 名称、命令或环境变量…") : tr("筛选 Skill 名称或描述…")}
              className="u5-input h-[30px] w-56 text-[length:var(--u5-fs-xs)]"
            />
            <label className="flex cursor-pointer items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
              <input
                type="checkbox"
                checked={filters.onlyDrift}
                onChange={(e) => onFiltersChange((f) => ({ ...f, onlyDrift: e.target.checked }))}
              />
              <span>{tr("仅看异常/差异")}</span>
            </label>
          </>
        )}
        {tab === "skills" && nonBaselineNodes.length > 0 && (
          <div className="flex flex-wrap items-center gap-1.5">
            {nonBaselineNodes.map((n) => (
              <button
                key={n.nodeId}
                type="button"
                disabled={busyKey !== ""}
                onClick={() =>
                  void onExecAction(
                    `sync_all_${n.nodeId}`,
                    {
                      action: "sync_skill",
                      targetHost: n.nodeId,
                      name: "ALL_DRIFTED",
                      clients: ["gemini", "claude", "codex"],
                    },
                    tr("已将 M5 全部差异 Skills 同步到 {0}", n.hostName),
                  )
                }
                className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
              >
                {busyKey === `sync_all_${n.nodeId}`
                  ? tr("同步中…")
                  : tr("一键对齐 {0}", n.nodeId.toUpperCase())}
              </button>
            ))}
          </div>
        )}
      </div>
    </section>
  );
}

export function AIAssetsHubPanel({ onOpenModels }: { onOpenModels?: () => void }) {
  const [fleetState, setFleetState] = useState<{
    data: AIAssetsFleetResponse | null;
    modelsData: ModelFleetResponse | null;
    loading: boolean;
    error: string;
  }>({ data: null, modelsData: null, loading: true, error: "" });
  const [tab, setTab] = useState<AssetsTab>("mcps");
  const [filters, setFilters] = useState({ query: "", onlyDrift: false, onlyOnline: true });
  const [busyKey, setBusyKey] = useState<string>("");
  const [notice, setNotice] = useState<{ kind: "ok" | "warn" | "err"; text: string } | null>(null);

  const load = useCallback(async () => {
    const [assetsRes, modelsRes] = await Promise.allSettled([
      fetchAIAssets(),
      fetchManagedModels(),
    ]);
    if (assetsRes.status === "fulfilled") {
      setFleetState((prev) => ({
        data: assetsRes.value,
        modelsData: modelsRes.status === "fulfilled" ? modelsRes.value : prev.modelsData,
        loading: false,
        error: "",
      }));
    } else {
      const msg =
        assetsRes.reason instanceof Error
          ? assetsRes.reason.message
          : tr("读取全网 MCP 与 Skills 状态失败");
      setFleetState((prev) => ({ ...prev, loading: false, error: msg }));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const execAction = async (key: string, req: AIAssetsActionRequest, successLabel: string) => {
    setBusyKey(key);
    setNotice(null);
    try {
      const res = await runAIAssetsAction(req);
      if (res.snapshot) {
        setFleetState((prev) => ({ ...prev, data: res.snapshot ?? prev.data }));
      } else {
        await load();
      }
      const missingEnv = Array.isArray(res.result?.missingEnvKeys)
        ? (res.result?.missingEnvKeys as string[])
        : [];
      const missingHdr = Array.isArray(res.result?.missingHeaderKeys)
        ? (res.result?.missingHeaderKeys as string[])
        : [];
      if (missingEnv.length > 0 || missingHdr.length > 0) {
        const keys = [...missingEnv, ...missingHdr].join(", ");
        setNotice({
          kind: "warn",
          text: tr("{0}（已自动脱敏，请在目标机本地补填密钥：{1}）", successLabel, keys),
        });
      } else {
        setNotice({ kind: "ok", text: successLabel });
      }
    } catch (e) {
      setNotice({
        kind: "err",
        text: e instanceof Error ? e.message : tr("操作执行失败"),
      });
    } finally {
      setBusyKey("");
    }
  };

  const { data, modelsData, loading, error } = fleetState;
  const nodes = useMemo(() => data?.nodes ?? [], [data]);
  const onlineNodeCount = useMemo(() => nodes.filter((n) => !n.stale).length, [nodes]);
  const visibleNodes = useMemo(() => {
    if (!filters.onlyOnline) return nodes;
    const live = nodes.filter((n) => !n.stale);
    return live.length > 0 ? live : nodes;
  }, [nodes, filters.onlyOnline]);

  const laneMap = useMemo(() => {
    const m: Record<string, ModelLaneLiveStatus> = {};
    for (const lane of modelsData?.routing ?? []) {
      m[lane.laneId] = lane;
    }
    return m;
  }, [modelsData]);

  const baselineId = data?.summary?.baselineNodeId || "m5";
  const nonBaselineNodes = useMemo(
    () => visibleNodes.filter((n) => n.nodeId !== baselineId && n.os !== "windows"),
    [visibleNodes, baselineId],
  );
  const qLower = filters.query.trim().toLowerCase();

  const filteredMcps = useMemo<AIMCPCatalogRow[]>(() => {
    const list = data?.mcpCatalog ?? [];
    return list.filter((row) => {
      if (filters.onlyDrift) {
        const hasIssue = visibleNodes.some((n) => {
          const st = row.nodes[n.nodeId];
          return !st || !st.installed || !st.binaryOk;
        });
        if (!hasIssue) return false;
      }
      if (!qLower) return true;
      return (
        row.name.toLowerCase().includes(qLower) ||
        (row.sampleCommand || "").toLowerCase().includes(qLower) ||
        (row.envKeys || []).some((k) => k.toLowerCase().includes(qLower))
      );
    });
  }, [data, filters.onlyDrift, visibleNodes, qLower]);

  const filteredSkills = useMemo<AISkillCatalogRow[]>(() => {
    const list = data?.skillCatalog ?? [];
    return list.filter((row) => {
      if (filters.onlyDrift && row.driftedNodes === 0 && row.missingNodes === 0) return false;
      if (!qLower) return true;
      return (
        row.name.toLowerCase().includes(qLower) ||
        (row.description || "").toLowerCase().includes(qLower)
      );
    });
  }, [data, filters.onlyDrift, qLower]);

  const summary = data?.summary;
  const runScanFleet = () =>
    void execAction(
      "scan_fleet",
      { action: "scan_fleet" },
      tr("已完成全网在线节点 MCP 与 Skills 扫描"),
    );

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--u5-hairline)] pb-5">
          <div className="flex flex-col gap-1">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
                {tr("全网 MCP 与 Skills 统一中心")}
              </h1>
              <span className="u5-badge u5-mono bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
                {tr("基准真源：{0}", baselineId.toUpperCase())}
              </span>
            </div>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("统一盘点全网各机 AI 客户端的 MCP、Skills 与插件，支持脱敏模板分发、软链挂载与漂移一键对齐")}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {onOpenModels && (
              <button
                type="button"
                onClick={onOpenModels}
                className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
              >
                {modelsData?.summary
                  ? tr("模型与算力 ({0}/{1} 引擎)", modelsData.summary.onlineEngines, modelsData.summary.totalEngines)
                  : tr("模型与算力")}
              </button>
            )}
            <button
              type="button"
              disabled={busyKey !== ""}
              onClick={runScanFleet}
              className="u5-btn u5-btn-primary h-[30px] gap-1.5 text-[length:var(--u5-fs-xs)]"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${busyKey === "scan_fleet" ? "animate-spin" : ""}`} />
              {busyKey === "scan_fleet" ? tr("扫描全网中…") : tr("扫描全网节点")}
            </button>
            <button
              type="button"
              disabled={busyKey !== ""}
              onClick={() => void load()}
              className="u5-btn u5-btn-secondary h-[30px] text-[length:var(--u5-fs-xs)]"
            >
              {tr("刷新")}
            </button>
          </div>
        </header>

        <AIAssetsSummaryStrip summary={summary} nodes={nodes} />

        {error && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {error}
          </div>
        )}
        {notice && (
          <div
            className={`flex items-center justify-between gap-3 rounded-[var(--u5-r-xs)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] ${
              notice.kind === "err"
                ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                : notice.kind === "warn"
                  ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                  : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
            }`}
          >
            <span>{notice.text}</span>
            <button type="button" onClick={() => setNotice(null)} className="u5-tactile shrink-0 underline">
              {tr("关闭")}
            </button>
          </div>
        )}

        <AssetsToolbar
          tab={tab}
          summary={summary}
          nodesCount={nodes.length}
          onlineNodeCount={onlineNodeCount}
          filters={filters}
          nonBaselineNodes={nonBaselineNodes}
          busyKey={busyKey}
          onTabChange={setTab}
          onFiltersChange={setFilters}
          onExecAction={execAction}
        />

        {loading && !data ? (
          <InstrumentSkeleton lines={5} minHeightClass="min-h-[220px]" />
        ) : nodes.length === 0 ? (
          <ActionEmptyState
            title={tr("尚无节点上报 MCP 与 Skills 清单")}
            detail={tr("点击「扫描全网节点」立即采集各机 AI 客户端的 MCP、Skills 与插件状态。")}
            actionLabel={tr("扫描全网节点")}
            onAction={runScanFleet}
          />
        ) : tab === "mcps" ? (
          <AIAssetsMcpTab
            rows={filteredMcps}
            visibleNodes={visibleNodes}
            laneMap={laneMap}
            busyKey={busyKey}
            onExecAction={execAction}
            onOpenModels={onOpenModels}
            onResetFilters={() => setFilters((f) => ({ ...f, query: "", onlyDrift: false }))}
          />
        ) : tab === "skills" ? (
          <AIAssetsSkillsTab
            rows={filteredSkills}
            visibleNodes={visibleNodes}
            baselineId={baselineId}
            busyKey={busyKey}
            onExecAction={execAction}
            onResetFilters={() => setFilters((f) => ({ ...f, query: "", onlyDrift: false }))}
          />
        ) : tab === "machines" ? (
          <AIAssetsPluginsTab visibleNodes={visibleNodes} onScanFleet={runScanFleet} />
        ) : null}

        {tab === "recall" && <AIAssetsRecallPanel nodes={visibleNodes} />}
      </div>
    </div>
  );
}
