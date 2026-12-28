import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";
import { KnowledgeMemoryPanel } from "../nas/KnowledgeMemoryPanel";
import {
  fetchMemfwOverview,
  runMemfwDream,
  type MemfwOverviewData,
} from "./memfwApi";
import { MemfwCandidatesTab } from "./MemfwCandidatesTab";
import { MemfwVaultTab } from "./MemfwVaultTab";

export type MemorySubTab = "candidates" | "vault" | "pipeline";

const selectSpokeKnowledge = (s: TelemetryState) => s.snap.spoke?.knowledge;

export function MemfwWorkspaceView({
  tab = "candidates",
  onTabChange,
}: {
  tab?: string;
  onTabChange?: (next: MemorySubTab) => void;
}) {
  const activeTab: MemorySubTab =
    tab === "vault" || tab === "pipeline" ? tab : "candidates";
  const knowledge = useTelemetrySlice(selectSpokeKnowledge);
  const [overview, setOverview] = useState<MemfwOverviewData | null>(null);
  const [opState, setOpState] = useState({ loading: true, busy: "", err: "", notice: "" });

  const loadOverview = useCallback(() => {
    setOpState((s) => ({ ...s, loading: true, err: "" }));
    fetchMemfwOverview()
      .then((res) => setOverview(res))
      .catch((e) => setOpState((s) => ({ ...s, err: e instanceof Error ? e.message : tr("读取 memfw 状态失败") })))
      .finally(() => setOpState((s) => ({ ...s, loading: false })));
  }, []);

  useEffect(() => {
    loadOverview();
  }, [loadOverview]);

  const handleDream = async (mode: "dream" | "expire") => {
    setOpState((s) => ({ ...s, busy: mode, err: "", notice: "" }));
    try {
      await runMemfwDream(mode);
      setOpState((s) => ({
        ...s,
        busy: "",
        notice: mode === "dream" ? tr("离线记忆整理已完成，新候选已进入待审队列") : tr("已标记超过 30 天未审阅的过期候选"),
      }));
      loadOverview();
    } catch (e) {
      setOpState((s) => ({ ...s, busy: "", err: e instanceof Error ? e.message : tr("操作失败") }));
    }
  };

  const handleVectorRun = async () => {
    setOpState((s) => ({ ...s, busy: "vector", err: "", notice: "" }));
    try {
      await runControlPlaneAction("knowledge.vector_run", { pipeline: "lancedb", scope: "all" });
      setOpState((s) => ({ ...s, busy: "", notice: tr("已触发全闪 NAS 增量向量化同步") }));
    } catch (e) {
      setOpState((s) => ({ ...s, busy: "", err: e instanceof Error ? e.message : tr("触发向量化失败") }));
    }
  };

  const initialLoading = !overview && opState.loading;
  const cand = overview?.candidates ?? { remember: 0, nightly: 0, approved: 0, rejected: 0 };
  const memCount =
    overview?.status?.memories ||
    overview?.stats?.memory_count ||
    overview?.stats?.memories ||
    knowledge?.memfw?.memories ||
    0;
  const sessions = overview?.status?.sessions ?? knowledge?.memfw?.sessions ?? 0;
  const turns = overview?.status?.turns ?? knowledge?.memfw?.turns ?? 0;
  const mergedKnowledge = knowledge
    ? {
        ...knowledge,
        memfw:
          overview?.status && (overview.status.memories ?? 0) > 0
            ? {
                ...(knowledge.memfw ?? { available: true, memories: 0, pendingCandidates: 0, conflictsOpen: 0 }),
                ...overview.status,
                memories: overview.status.memories ?? knowledge.memfw?.memories ?? 0,
                pendingCandidates: overview.candidates?.remember ?? overview.status.pendingCandidates ?? 0,
                conflictsOpen: overview.status.conflictsOpen ?? knowledge.memfw?.conflictsOpen ?? 0,
                authoritativeRows: knowledge.memfw?.authoritativeRows,
              }
            : knowledge.memfw,
      }
    : undefined;

  return (
    <div className="u5-pane-scroll flex-1">
      <div className="u5-studio-page">
        <header className="flex flex-wrap items-end justify-between gap-4">
          <div className="flex flex-col gap-1">
            <h1 className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
              {tr("长期记忆与候选审阅")}
            </h1>
            <p className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
              {tr("集中管理 AI 长期记忆库，由你直接审阅候选记忆去留，并按需触发离线整理与索引同步")}
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              disabled={opState.busy !== ""}
              onClick={() => void handleDream("dream")}
              className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {opState.busy === "dream" ? tr("整理中…") : tr("运行离线整理")}
            </button>
            <button
              type="button"
              disabled={opState.busy !== ""}
              onClick={() => void handleVectorRun()}
              className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {opState.busy === "vector" ? tr("同步中…") : tr("同步向量索引")}
            </button>
            <button
              type="button"
              disabled={opState.loading}
              onClick={loadOverview}
              className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {opState.loading ? tr("刷新中…") : tr("刷新")}
            </button>
          </div>
        </header>

        <section className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] sm:grid-cols-2 sm:divide-y-0 lg:grid-cols-4 lg:divide-x">
          <div className="flex flex-col gap-1 py-3.5 lg:pr-5">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("待人工审阅候选")}</span>
            <div className="flex items-baseline gap-2">
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {initialLoading ? "—" : cand.remember}
              </span>
              <span className={`text-[length:var(--u5-fs-xs)] ${initialLoading ? "text-[var(--u5-ink-3)]" : cand.remember > 0 ? "text-[var(--u5-blue)]" : "text-[var(--u5-ok)]"}`}>
                {initialLoading ? tr("读取中…") : cand.remember > 0 ? tr("条记忆候选待决定") : tr("已清空")}
              </span>
            </div>
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {initialLoading ? tr("正在统计夜间摘要…") : tr("另有 {0} 份夜间整理摘要", cand.nightly)}
            </div>
          </div>

          <div className="flex flex-col gap-1 py-3.5 lg:px-5">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("权威记忆总量")}</span>
            <div className="flex items-baseline gap-2">
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {initialLoading && memCount === 0 ? "—" : memCount.toLocaleString("en-US")}
              </span>
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">{tr("条已确认记忆")}</span>
            </div>
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {initialLoading ? tr("正在统计历史审阅…") : tr("历史已采纳 {0} · 已驳回 {1}", cand.approved, cand.rejected)}
            </div>
          </div>

          <div className="flex flex-col gap-1 py-3.5 lg:px-5">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("跨端会话记忆")}</span>
            <div className="flex items-baseline gap-2">
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {initialLoading && sessions === 0 ? "—" : sessions.toLocaleString("en-US")}
              </span>
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{tr("段会话")}</span>
            </div>
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {initialLoading && turns === 0 ? tr("正在统计对话轮次…") : tr("累计 {0} 轮脱敏对话", turns.toLocaleString("en-US"))}
            </div>
          </div>

          <div className="flex flex-col gap-1 py-3.5 lg:pl-5">
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全闪检索服务")}</span>
            <div className="flex items-baseline gap-2">
              <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                {knowledge?.lancedb?.online ? tr("在线") : tr("待检")}
              </span>
              <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                {knowledge?.lancedb?.chunks ? tr("已索引 {0} 段", knowledge.lancedb.chunks.toLocaleString("en-US")) : ""}
              </span>
            </div>
            <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("记忆语义索引 {0} 条", (knowledge?.qdrant?.points ?? 0).toLocaleString("en-US"))}
            </div>
          </div>
        </section>

        {opState.err && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
            {opState.err}
          </div>
        )}
        {opState.notice && (
          <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-ok-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">
            {opState.notice}
          </div>
        )}

        <div className="flex flex-wrap items-center gap-2 border-b border-[var(--u5-hairline)] pb-2 md:hidden">
          {(
            [
              { id: "candidates", label: tr("候选审阅") },
              { id: "vault", label: tr("权威记忆库") },
              { id: "pipeline", label: tr("知识与向量流水线") },
            ] as const
          ).map((t) => (
            <button
              key={t.id}
              type="button"
              onClick={() => onTabChange?.(t.id)}
              className={`u5-tactile rounded-[var(--u5-r-xs)] px-3 py-1.5 text-[length:var(--u5-fs-xs)] font-medium ${
                activeTab === t.id
                  ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                  : "text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>

        {activeTab === "candidates" && <MemfwCandidatesTab onMutated={loadOverview} />}
        {activeTab === "vault" && <MemfwVaultTab onMutated={loadOverview} />}
        {activeTab === "pipeline" && (
          <div className="flex flex-col gap-4">
            <KnowledgeMemoryPanel initial={mergedKnowledge} />
            <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--u5-hairline)] pt-4 text-[length:var(--u5-fs-xs)]">
              <span className="text-[var(--u5-ink-3)]">
                {tr("过期候选维护：仅标记超过 30 天的未审阅候选，绝不删除任何原始文件")}
              </span>
              <button
                type="button"
                disabled={opState.busy !== ""}
                onClick={() => void handleDream("expire")}
                className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
              >
                {opState.busy === "expire" ? tr("执行中…") : tr("标记 30 天过期候选")}
              </button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
