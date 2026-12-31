import { useCallback, useEffect, useMemo, useState } from "react";
import { IconRefresh as RefreshCw } from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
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
import { AIAssetsRecallPanel } from "./AIAssetsRecallPanel";

const MCP_COMPUTE_LANES: Record<string, { laneId: string; shortLabel: string }> = {
  ocr: { laneId: "ocr_document", shortLabel: "OCR 算力通道" },
  blurt: { laneId: "omni_realtime", shortLabel: "实时语音 / Omni" },
  asr: { laneId: "voice_dictation", shortLabel: "听译语音通道" },
  memfw: { laneId: "embedding", shortLabel: "向量嵌入通道" },
  "homelab-os": { laneId: "decision", shortLabel: "决策调度通道" },
};

type AssetsTab = "recall" | "mcps" | "skills" | "machines";

const CLIENT_LABELS: Record<string, string> = {
  "antigravity-config": "Antigravity 全局",
  antigravity: "Antigravity 应用",
  claude: "Claude Code",
  codex: "Codex",
  gemini: "Gemini CLI",
  cursor: "Cursor",
  opencode: "OpenCode",
};

const SKILL_CLIENT_LIST: ReadonlyArray<{ id: string; label: string }> = [
  { id: "gemini", label: "Antigravity / Gemini" },
  { id: "claude", label: "Claude" },
  { id: "codex", label: "Codex" },
];

const SYNC_MCP_CLIENT_OPTIONS: ReadonlyArray<string> = [
  "claude",
  "codex",
  "antigravity-config",
  "antigravity",
  "gemini",
  "cursor",
  "opencode",
];

function humanAgo(tsMs?: number): string {
  if (!tsMs) return "—";
  const sec = Math.max(0, Math.round((Date.now() - tsMs) / 1000));
  if (sec < 60) return tr("{0} 秒前", sec);
  const min = Math.floor(sec / 60);
  if (min < 60) return tr("{0} 分钟前", min);
  return tr("{0} 小时前", Math.floor(min / 60));
}

function skillStatusBadge(status: string): { label: string; cls: string } {
  switch (status) {
    case "synced":
      return { label: tr("已同步"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
    case "drifted":
      return { label: tr("版本漂移"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    case "missing":
      return { label: tr("未安装"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
    case "extra":
      return { label: tr("仅该机"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
    default:
      return { label: status, cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
  }
}

export function AIAssetsHubPanel({ onOpenModels }: { onOpenModels?: () => void }) {
  const [data, setData] = useState<AIAssetsFleetResponse | null>(null);
  const [modelsData, setModelsData] = useState<ModelFleetResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [tab, setTab] = useState<AssetsTab>("mcps");
  const [query, setQuery] = useState("");
  const [onlyDrift, setOnlyDrift] = useState(false);
  const [onlyOnline, setOnlyOnline] = useState(true);
  const [expandedKey, setExpandedKey] = useState<string>("");
  const [busyKey, setBusyKey] = useState<string>("");
  const [syncTargetClient, setSyncTargetClient] = useState<string>("claude");
  const [notice, setNotice] = useState<{ kind: "ok" | "warn" | "err"; text: string } | null>(null);

  const load = useCallback(async () => {
    try {
      const [snap, modelsSnap] = await Promise.all([
        fetchAIAssets(),
        fetchManagedModels().catch(() => null),
      ]);
      setData(snap);
      if (modelsSnap) {
        setModelsData(modelsSnap);
      }
      setError("");
    } catch (e) {
      setError(e instanceof Error ? e.message : tr("读取全网 MCP 与 Skills 状态失败"));
    } finally {
      setLoading(false);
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
        setData(res.snapshot);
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

  const nodes = useMemo(() => data?.nodes ?? [], [data]);
  const onlineNodeCount = useMemo(() => nodes.filter((n) => !n.stale).length, [nodes]);
  const visibleNodes = useMemo(() => {
    if (!onlyOnline) return nodes;
    const live = nodes.filter((n) => !n.stale);
    return live.length > 0 ? live : nodes;
  }, [nodes, onlyOnline]);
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

  const qLower = query.trim().toLowerCase();

  const filteredMcps = useMemo<AIMCPCatalogRow[]>(() => {
    const list = data?.mcpCatalog ?? [];
    return list.filter((row) => {
      if (onlyDrift) {
        const hasVisibleIssue = visibleNodes.some((n) => {
          const st = row.nodes[n.nodeId];
          return !st || !st.installed || !st.binaryOk;
        });
        if (!hasVisibleIssue) return false;
      }
      if (!qLower) return true;
      return (
        row.name.toLowerCase().includes(qLower) ||
        (row.sampleCommand || "").toLowerCase().includes(qLower) ||
        (row.envKeys || []).some((k) => k.toLowerCase().includes(qLower))
      );
    });
  }, [data, onlyDrift, visibleNodes, qLower]);

  const filteredSkills = useMemo<AISkillCatalogRow[]>(() => {
    const list = data?.skillCatalog ?? [];
    return list.filter((row) => {
      if (onlyDrift && row.driftedNodes === 0 && row.missingNodes === 0) return false;
      if (!qLower) return true;
      return (
        row.name.toLowerCase().includes(qLower) ||
        (row.description || "").toLowerCase().includes(qLower)
      );
    });
  }, [data, onlyDrift, qLower]);

  const summary = data?.summary;

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        {/* Header */}
        <header className="flex flex-wrap items-end justify-between gap-4 border-b border-[var(--u5-hairline)] pb-5">
          <div className="flex flex-col gap-1">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
                {tr("全网 MCP 与 Skills 统一中心")}
              </h1>
              <span className="u5-badge bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]">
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
              onClick={() =>
                void execAction(
                  "scan_fleet",
                  { action: "scan_fleet" },
                  tr("已完成全网在线节点 MCP 与 Skills 扫描"),
                )
              }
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

        {/* KPI Strip */}
        <section className="u5-kpi-strip">
          <div className="u5-kpi-cell">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("已纳管节点")}</span>
            <div className="flex items-baseline gap-2">
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {summary ? `${summary.onlineNodes}/${summary.totalNodes}` : "—"}
              </span>
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">{tr("在线新鲜")}</span>
            </div>
            <div className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {nodes.length > 0 ? nodes.map((n) => n.nodeId.toUpperCase()).join(" · ") : tr("等待首次扫描上报")}
            </div>
          </div>

          <div className="u5-kpi-cell">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全网 MCP 服务")}</span>
            <div className="flex items-baseline gap-2">
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {summary?.uniqueMcps ?? 0}
              </span>
              <span
                className={`text-[length:var(--u5-fs-xs)] ${
                  (summary?.brokenMcps ?? 0) > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ok)]"
                }`}
              >
                {(summary?.brokenMcps ?? 0) > 0
                  ? tr("{0} 项命令异常", summary?.brokenMcps)
                  : tr("命令全部就绪")}
              </span>
            </div>
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("共 {0} 个客户端绑定实例", summary?.totalMcpBindings ?? 0)}
            </div>
          </div>

          <div className="u5-kpi-cell">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全网 Skills 技能")}</span>
            <div className="flex items-baseline gap-2">
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {summary?.uniqueSkills ?? 0}
              </span>
              <span
                className={`text-[length:var(--u5-fs-xs)] ${
                  (summary?.driftedSkills ?? 0) > 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-3)]"
                }`}
              >
                {tr("漂移 {0} / 缺失 {1}", summary?.driftedSkills ?? 0, summary?.missingSkills ?? 0)}
              </span>
            </div>
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("按 SKILL.md SHA-256 校验一致性")}
            </div>
          </div>

          <div className="u5-kpi-cell">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("插件与密钥保护")}</span>
            <div className="flex items-baseline gap-2">
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {summary?.uniquePlugins ?? 0}
              </span>
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">{tr("脱敏模式")}</span>
            </div>
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("仅同步键名与模板，绝不落盘明文密钥")}
            </div>
          </div>
        </section>

        {/* Status / Error Banner */}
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
            <button
              type="button"
              onClick={() => setNotice(null)}
              className="u5-tactile shrink-0 underline"
            >
              {tr("关闭")}
            </button>
          </div>
        )}

        {/* Toolbar */}
        <section className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex items-center gap-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-1">
            {(
              [
                ["recall", tr("语义召回与排序")],
                ["mcps", tr("MCP 矩阵 ({0})", summary?.uniqueMcps ?? 0)],
                ["skills", tr("Skills 矩阵 ({0})", summary?.uniqueSkills ?? 0)],
                ["machines", tr("按机器与插件 ({0})", nodes.length)],
              ] as const
            ).map(([id, label]) => (
              <button
                key={id}
                type="button"
                onClick={() => {
                  setTab(id);
                  setExpandedKey("");
                }}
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
                checked={onlyOnline}
                onChange={(e) => setOnlyOnline(e.target.checked)}
              />
              <span>{tr("仅看在线节点 ({0}/{1})", onlineNodeCount, nodes.length)}</span>
            </label>
            {tab !== "machines" && tab !== "recall" && (
              <>
                <input
                  type="search"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder={tab === "mcps" ? tr("筛选 MCP 名称、命令或环境变量…") : tr("筛选 Skill 名称或描述…")}
                  className="u5-input h-[30px] w-56 text-[length:var(--u5-fs-xs)]"
                />
                <label className="flex cursor-pointer items-center gap-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                  <input
                    type="checkbox"
                    checked={onlyDrift}
                    onChange={(e) => setOnlyDrift(e.target.checked)}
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
                      void execAction(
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

        {loading && !data ? (
          <div className="u5-precision-card p-6 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {tr("正在加载全网 AI 资产清单…")}
          </div>
        ) : nodes.length === 0 ? (
          <div className="u5-precision-card flex flex-col items-center gap-3 p-8 text-center">
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
              {tr("尚无节点上报 MCP 与 Skills 清单，点击右上角「扫描全网节点」立即采集。")}
            </p>
          </div>
        ) : tab === "mcps" ? (
          /* ── MCP Matrix Tab ─────────────────────────────────────────── */
          <section className="u5-precision-card overflow-hidden p-0">
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left">
                <thead>
                  <tr className="border-b border-[var(--u5-hairline)] bg-[var(--u5-subtle)] text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    <th className="px-4 py-2.5 font-medium">{tr("MCP 服务")}</th>
                    <th className="px-3 py-2.5 font-medium">{tr("传输 / 密钥键")}</th>
                    {visibleNodes.map((n) => (
                      <th key={n.nodeId} className="px-3 py-2.5 font-medium">
                        <div className="flex items-center gap-1.5">
                          <span
                            className={`h-1.5 w-1.5 rounded-full ${
                              n.stale ? "bg-[var(--u5-ink-3)]" : "bg-[var(--u5-ok)]"
                            }`}
                          />
                          <span>{n.nodeId.toUpperCase()}</span>
                        </div>
                      </th>
                    ))}
                    <th className="px-4 py-2.5 text-right font-medium">{tr("管理")}</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--u5-hairline)]">
                  {filteredMcps.map((row) => {
                    const isOpen = expandedKey === `mcp:${row.name}`;
                    const srcClient = row.baselineClients[0] || "";
                    const laneLink = MCP_COMPUTE_LANES[row.name.toLowerCase()];
                    const liveLane = laneLink ? laneMap[laneLink.laneId] : undefined;
                    return (
                      <FragmentRow key={row.name}>
                        <tr className="hover:bg-[var(--u5-subtle)]/50">
                          <td className="px-4 py-3">
                            <div className="flex flex-col gap-1">
                              <div className="flex flex-wrap items-center gap-1.5">
                                <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                                  {row.name}
                                </span>
                                {laneLink && (
                                  <button
                                    type="button"
                                    onClick={() => onOpenModels?.()}
                                    title={liveLane?.reason || tr("查看该 MCP 绑定的实时模型与算力通道")}
                                    className={`u5-badge u5-tactile cursor-pointer ${
                                      liveLane?.decision === "local_direct"
                                        ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                                        : liveLane?.decision === "local_queued"
                                          ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                                          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
                                    }`}
                                  >
                                    {liveLane?.activeTarget
                                      ? tr(
                                          "算力: {0} · {1}",
                                          liveLane.activeTarget.nodeId.toUpperCase(),
                                          liveLane.activeTarget.model,
                                        )
                                      : tr("算力: {0}", laneLink.shortLabel)}
                                  </button>
                                )}
                              </div>
                              {(row.sampleCommand || row.sampleUrl) && (
                                <span className="u5-mono max-w-[260px] truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                                  {row.sampleUrl || row.sampleCommand}
                                </span>
                              )}
                            </div>
                          </td>
                          <td className="px-3 py-3">
                            <div className="flex flex-wrap items-center gap-1">
                              <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                                {row.transport}
                              </span>
                              {(row.envKeys ?? []).map((ek) => (
                                <span
                                  key={ek}
                                  className="u5-badge u5-mono bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                                >
                                  {ek}
                                </span>
                              ))}
                            </div>
                          </td>
                          {visibleNodes.map((n) => {
                            const st = row.nodes[n.nodeId];
                            if (!st || !st.installed) {
                              return (
                                <td key={n.nodeId} className="px-3 py-3">
                                  <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                                    {tr("未配置")}
                                  </span>
                                </td>
                              );
                            }
                            return (
                              <td key={n.nodeId} className="px-3 py-3">
                                <span
                                  className={`u5-badge ${
                                    !st.binaryOk
                                      ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                                      : st.enabledCount === 0
                                        ? "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                                        : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                                  }`}
                                >
                                  {!st.binaryOk
                                    ? tr("命令缺失")
                                    : tr("{0}/{1} 启用", st.enabledCount, st.totalCount)}
                                </span>
                              </td>
                            );
                          })}
                          <td className="px-4 py-3 text-right">
                            <button
                              type="button"
                              onClick={() => setExpandedKey(isOpen ? "" : `mcp:${row.name}`)}
                              className="u5-btn u5-btn-secondary h-[26px] text-[length:var(--u5-fs-xs)]"
                            >
                              {isOpen ? tr("收起") : tr("启停 / 分发")}
                            </button>
                          </td>
                        </tr>

                        {isOpen && (
                          <tr className="bg-[var(--u5-subtle)]/70">
                            <td colSpan={visibleNodes.length + 3} className="px-4 py-4">
                              <div className="flex flex-col gap-3">
                                {/* Per-machine bindings */}
                                <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                                  {visibleNodes.map((n) => {
                                    const st = row.nodes[n.nodeId];
                                    const bindings = st?.bindings ?? [];
                                    return (
                                      <div
                                        key={n.nodeId}
                                        className="flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3"
                                      >
                                        <div className="flex items-center justify-between gap-2">
                                          <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                                            {n.hostName} ({n.nodeId})
                                          </span>
                                          {srcClient && n.os !== "windows" && (
                                            <div className="flex items-center gap-1.5">
                                              <select
                                                value={syncTargetClient}
                                                onChange={(e) => setSyncTargetClient(e.target.value)}
                                                className="u5-input h-[24px] py-0 text-[length:var(--u5-fs-xs)]"
                                              >
                                                {SYNC_MCP_CLIENT_OPTIONS.map((cl) => (
                                                  <option key={cl} value={cl}>
                                                    {CLIENT_LABELS[cl] || cl}
                                                  </option>
                                                ))}
                                              </select>
                                              <button
                                                type="button"
                                                disabled={busyKey !== ""}
                                                onClick={() =>
                                                  void execAction(
                                                    `sync_mcp:${n.nodeId}:${row.name}`,
                                                    {
                                                      action: "sync_mcp",
                                                      targetHost: n.nodeId,
                                                      sourceClient: srcClient,
                                                      targetClient: syncTargetClient,
                                                      name: row.name,
                                                    },
                                                    tr(
                                                      "已从 M5 ({0}) 同步脱敏模板 {1} 到 {2} ({3})",
                                                      srcClient,
                                                      row.name,
                                                      n.nodeId,
                                                      syncTargetClient,
                                                    ),
                                                  )
                                                }
                                                className="u5-btn u5-btn-secondary h-[24px] px-2 text-[length:var(--u5-fs-xs)]"
                                              >
                                                {busyKey === `sync_mcp:${n.nodeId}:${row.name}`
                                                  ? tr("同步中…")
                                                  : tr("从 M5 推送")}
                                              </button>
                                            </div>
                                          )}
                                        </div>

                                        {bindings.length === 0 ? (
                                          <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                                            {tr("该机暂未配置此 MCP")}
                                          </div>
                                        ) : (
                                          <div className="flex flex-col gap-1.5">
                                            {bindings.map((b) => {
                                              const bKey = `tmcp:${n.nodeId}:${b.client}:${b.name}`;
                                              return (
                                                <div
                                                  key={`${b.client}:${b.name}`}
                                                  className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2.5 py-1.5"
                                                >
                                                  <div className="flex min-w-0 flex-col">
                                                    <div className="flex items-center gap-1.5 text-[length:var(--u5-fs-xs)]">
                                                      <span className="font-medium text-[var(--u5-ink)]">
                                                        {b.clientLabel || CLIENT_LABELS[b.client] || b.client}
                                                      </span>
                                                      {!b.binaryOk && (
                                                        <span className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">
                                                          {tr("二进制缺失")}
                                                        </span>
                                                      )}
                                                    </div>
                                                    <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                                                      {b.configPath}
                                                    </span>
                                                  </div>
                                                  {n.os !== "windows" && (
                                                    <button
                                                      type="button"
                                                      disabled={busyKey !== ""}
                                                      onClick={() =>
                                                        void execAction(
                                                          bKey,
                                                          {
                                                            action: "toggle_mcp",
                                                            host: n.nodeId,
                                                            client: b.client,
                                                            name: b.name,
                                                            enabled: !b.enabled,
                                                          },
                                                          tr(
                                                            "已在 {0} ({1}) {2} MCP {3}",
                                                            n.nodeId,
                                                            b.client,
                                                            !b.enabled ? tr("启用") : tr("停用"),
                                                            b.name,
                                                          ),
                                                        )
                                                      }
                                                      className={`u5-btn h-[24px] px-2.5 text-[length:var(--u5-fs-xs)] ${
                                                        b.enabled ? "u5-btn-secondary" : "u5-btn-primary"
                                                      }`}
                                                    >
                                                      {busyKey === bKey
                                                        ? tr("处理中…")
                                                        : b.enabled
                                                          ? tr("停用")
                                                          : tr("启用")}
                                                    </button>
                                                  )}
                                                </div>
                                              );
                                            })}
                                          </div>
                                        )}
                                      </div>
                                    );
                                  })}
                                </div>
                              </div>
                            </td>
                          </tr>
                        )}
                      </FragmentRow>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </section>
        ) : tab === "skills" ? (
          /* ── Skills Matrix Tab ──────────────────────────────────────── */
          <section className="u5-precision-card overflow-hidden p-0">
            <div className="overflow-x-auto">
              <table className="w-full border-collapse text-left">
                <thead>
                  <tr className="border-b border-[var(--u5-hairline)] bg-[var(--u5-subtle)] text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    <th className="px-4 py-2.5 font-medium">{tr("Skill 名称与说明")}</th>
                    <th className="px-3 py-2.5 font-medium">{tr("M5 基准指纹")}</th>
                    {visibleNodes.map((n) => (
                      <th key={n.nodeId} className="px-3 py-2.5 font-medium">
                        {n.nodeId.toUpperCase()}
                      </th>
                    ))}
                    <th className="px-4 py-2.5 text-right font-medium">{tr("操作")}</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-[var(--u5-hairline)]">
                  {filteredSkills.map((row) => {
                    const isOpen = expandedKey === `skill:${row.name}`;
                    return (
                      <FragmentRow key={row.name}>
                        <tr className="hover:bg-[var(--u5-subtle)]/50">
                          <td className="px-4 py-3">
                            <div className="flex flex-col gap-0.5">
                              <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                                {row.name}
                              </span>
                              {row.description && (
                                <span className="max-w-[360px] truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                                  {row.description}
                                </span>
                              )}
                            </div>
                          </td>
                          <td className="px-3 py-3">
                            <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                              {row.baselineSha256 ? row.baselineSha256.slice(0, 8) : "—"}
                            </span>
                          </td>
                          {visibleNodes.map((n) => {
                            const st = row.nodes[n.nodeId];
                            const badge = skillStatusBadge(st?.status || "missing");
                            return (
                              <td key={n.nodeId} className="px-3 py-3">
                                <div className="flex flex-col gap-0.5">
                                  <span className={`u5-badge w-fit ${badge.cls}`}>{badge.label}</span>
                                  {st && st.clients.length > 0 && (
                                    <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                                      {st.clients.join("/")}
                                    </span>
                                  )}
                                </div>
                              </td>
                            );
                          })}
                          <td className="px-4 py-3 text-right">
                            <button
                              type="button"
                              onClick={() => setExpandedKey(isOpen ? "" : `skill:${row.name}`)}
                              className="u5-btn u5-btn-secondary h-[26px] text-[length:var(--u5-fs-xs)]"
                            >
                              {isOpen ? tr("收起") : tr("同步 / 挂载")}
                            </button>
                          </td>
                        </tr>

                        {isOpen && (
                          <tr className="bg-[var(--u5-subtle)]/70">
                            <td colSpan={visibleNodes.length + 3} className="px-4 py-4">
                              <div className="grid grid-cols-1 gap-3 md:grid-cols-2 lg:grid-cols-3">
                                {visibleNodes.map((n) => {
                                  const st = row.nodes[n.nodeId];
                                  const canSync =
                                    Boolean(row.baselineSha256) &&
                                    n.nodeId !== baselineId &&
                                    n.os !== "windows";
                                  return (
                                    <div
                                      key={n.nodeId}
                                      className="flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3"
                                    >
                                      <div className="flex items-center justify-between gap-2">
                                        <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                                          {n.hostName}
                                        </span>
                                        {canSync && (
                                          <button
                                            type="button"
                                            disabled={busyKey !== ""}
                                            onClick={() =>
                                              void execAction(
                                                `sync_skill:${n.nodeId}:${row.name}`,
                                                {
                                                  action: "sync_skill",
                                                  targetHost: n.nodeId,
                                                  name: row.name,
                                                  clients: ["gemini", "claude", "codex"],
                                                },
                                                tr("已从 M5 同步 Skill {0} 到 {1}", row.name, n.hostName),
                                              )
                                            }
                                            className="u5-btn u5-btn-primary h-[24px] px-2.5 text-[length:var(--u5-fs-xs)]"
                                          >
                                            {busyKey === `sync_skill:${n.nodeId}:${row.name}`
                                              ? tr("同步中…")
                                              : tr("从 M5 同步")}
                                          </button>
                                        )}
                                      </div>

                                      <div className="flex flex-wrap gap-1.5">
                                        {SKILL_CLIENT_LIST.map((cl) => {
                                          const active = Boolean(st?.clients.includes(cl.id));
                                          const k = `tsk:${n.nodeId}:${cl.id}:${row.name}`;
                                          const canToggle = Boolean(st?.canonical) && n.os !== "windows";
                                          return (
                                            <button
                                              key={cl.id}
                                              type="button"
                                              disabled={!canToggle || busyKey !== ""}
                                              onClick={() =>
                                                void execAction(
                                                  k,
                                                  {
                                                    action: "toggle_skill",
                                                    host: n.nodeId,
                                                    client: cl.id,
                                                    name: row.name,
                                                    enabled: !active,
                                                  },
                                                  tr(
                                                    "已在 {0} ({1}) {2} Skill {3}",
                                                    n.nodeId,
                                                    cl.label,
                                                    !active ? tr("挂载") : tr("卸载软链"),
                                                    row.name,
                                                  ),
                                                )
                                              }
                                              className={`u5-tactile rounded-[var(--u5-r-xs)] border px-2 py-1 text-[length:var(--u5-fs-xs)] ${
                                                active
                                                  ? "border-[var(--u5-ok)] bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                                                  : "border-[var(--u5-hairline)] bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                                              } ${!canToggle ? "opacity-50" : ""}`}
                                            >
                                              {active ? "✓ " : "+ "}
                                              {cl.label}
                                            </button>
                                          );
                                        })}
                                      </div>
                                    </div>
                                  );
                                })}
                              </div>
                            </td>
                          </tr>
                        )}
                      </FragmentRow>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </section>
        ) : (
          /* ── Machines & Plugins Tab ─────────────────────────────────── */
          <section className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            {visibleNodes.map((node: AIAssetsNodeSnapshot) => (
              <div
                key={node.nodeId}
                className="u5-precision-card flex flex-col gap-3"
              >
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div>
                    <div className="flex items-center gap-2">
                      <span
                        className={`h-2 w-2 rounded-full ${
                          node.stale ? "bg-[var(--u5-ink-3)]" : "bg-[var(--u5-ok)]"
                        }`}
                      />
                      <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
                        {node.hostName}
                      </span>
                      <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {node.nodeId}
                      </span>
                    </div>
                    <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                      {node.os || "unix"} · {node.homeDir || "~"} · {humanAgo(node.receivedAt || node.collectedAt)}
                    </div>
                  </div>
                  <span
                    className={`u5-badge ${
                      node.stale
                        ? "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                        : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                    }`}
                  >
                    {node.stale ? tr("离线缓存") : tr("实时在线")}
                  </span>
                </div>

                {/* Clients Grid */}
                <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
                  {node.clients.map((c) => (
                    <div
                      key={c.id}
                      className="rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2.5 py-2"
                    >
                      <div className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">
                        {c.label}
                      </div>
                      <div className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                        {c.exists ? tr("{0}/{1} MCP 启用", c.enabledCount, c.mcpCount) : tr("未安装")}
                      </div>
                    </div>
                  ))}
                </div>

                {/* Plugins */}
                {node.plugins.length > 0 && (
                  <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5">
                    <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">
                      {tr("Antigravity 插件 ({0})", node.plugins.length)}
                    </span>
                    <div className="flex flex-wrap gap-1.5">
                      {node.plugins.map((pl) => (
                        <span
                          key={pl.name}
                          className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
                        >
                          {pl.name}
                          {pl.skillCount > 0 ? ` · ${pl.skillCount} skills` : ""}
                          {pl.hasMcp ? " · MCP" : ""}
                        </span>
                      ))}
                    </div>
                  </div>
                )}
              </div>
            ))}
          </section>
        )}
        {tab === "recall" && <AIAssetsRecallPanel nodes={visibleNodes} />}
      </div>
    </div>
  );
}

function FragmentRow({ children }: { children: React.ReactNode }) {
  return <>{children}</>;
}
