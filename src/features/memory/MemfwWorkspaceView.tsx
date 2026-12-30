import { useCallback, useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { telemetryStore, useTelemetrySlice, type TelemetryState } from "../../store/telemetryStore";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";
import { ModernTooltip, notify } from "../../components/ui/RadixPrimitives";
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
  const [opState, setOpState] = useState({ loading: true, busy: "", err: "" });

  const loadOverview = useCallback((showToast = false) => {
    setOpState((s) => ({ ...s, loading: true, err: "" }));
    fetchMemfwOverview()
      .then((res) => {
        setOverview(res);
        const nextPending = res.candidates?.remember ?? res.status?.pendingCandidates ?? 0;
        telemetryStore.setMemfwPendingCandidates(nextPending);
        if (showToast) notify.success(tr("记忆库状态已刷新"));
      })
      .catch((e) => {
        const msg = e instanceof Error ? e.message : tr("读取记忆库状态失败");
        setOpState((s) => ({ ...s, err: msg }));
        if (showToast) notify.error(msg);
      })
      .finally(() => setOpState((s) => ({ ...s, loading: false })));
  }, []);

  useEffect(() => {
    loadOverview(false);
  }, [loadOverview]);

  const handleDream = async (mode: "dream" | "expire") => {
    setOpState((s) => ({ ...s, busy: mode, err: "" }));
    try {
      await runMemfwDream(mode);
      const msg =
        mode === "dream"
          ? tr("离线记忆整理已完成，新候选已进入待审队列")
          : tr("已标记超过 30 天未审阅的过期候选");
      setOpState((s) => ({ ...s, busy: "" }));
      notify.success(msg);
      loadOverview(false);
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("执行记忆整理失败");
      setOpState((s) => ({ ...s, busy: "", err: msg }));
      notify.error(msg);
    }
  };

  const handleVectorRun = async () => {
    setOpState((s) => ({ ...s, busy: "vector", err: "" }));
    try {
      await runControlPlaneAction("knowledge.vector_run", { pipeline: "lancedb", scope: "all" });
      setOpState((s) => ({ ...s, busy: "" }));
      notify.success(tr("已触发全闪 NAS 增量向量化同步"));
    } catch (e) {
      const msg = e instanceof Error ? e.message : tr("触发向量同步失败");
      setOpState((s) => ({ ...s, busy: "", err: msg }));
      notify.error(msg);
    }
  };

  const handleSilentRefresh = useCallback(() => {
    loadOverview(false);
  }, [loadOverview]);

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
            <ModernTooltip content={tr("扫描近期跨端会话，提炼新的待审记忆候选")} side="bottom">
              <button
                type="button"
                disabled={opState.busy !== ""}
                onClick={() => void handleDream("dream")}
                className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]"
              >
                {opState.busy === "dream" ? tr("整理中…") : tr("运行离线整理")}
              </button>
            </ModernTooltip>
            <ModernTooltip content={tr("触发全闪 NAS 增量向量化，让最新记忆立即支持语义检索")} side="bottom">
              <button
                type="button"
                disabled={opState.busy !== ""}
                onClick={() => void handleVectorRun()}
                className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]"
              >
                {opState.busy === "vector" ? tr("同步中…") : tr("同步向量索引")}
              </button>
            </ModernTooltip>
            <ModernTooltip content={tr("重新拉取记忆库统计与候选队列数量")} side="bottom">
              <button
                type="button"
                disabled={opState.loading}
                onClick={() => loadOverview(true)}
                className="u5-btn u5-btn-secondary h-[30px] px-2.5 text-[length:var(--u5-fs-xs)]"
              >
                {opState.loading ? tr("刷新中…") : tr("刷新")}
              </button>
            </ModernTooltip>
          </div>
        </header>

        <section className="u5-kpi-strip" aria-label={tr("记忆库概览指标")}>
          <button
            type="button"
            onClick={() => onTabChange?.("candidates")}
            className="u5-kpi-cell u5-tactile text-left hover:bg-[var(--u5-hover)]"
          >
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("待人工审阅候选")}</span>
            <div className="flex items-baseline gap-2">
              {initialLoading ? (
                <span className="u5-skel-line my-1.5 w-14" aria-hidden="true" />
              ) : (
                <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  {cand.remember}
                </span>
              )}
              <span
                className={`truncate text-[length:var(--u5-fs-xs)] ${
                  initialLoading
                    ? "text-[var(--u5-ink-3)]"
                    : cand.remember > 0
                      ? "text-[var(--u5-blue)]"
                      : "text-[var(--u5-ok)]"
                }`}
              >
                {initialLoading ? tr("读取中…") : cand.remember > 0 ? tr("条待决定") : tr("已清空")}
              </span>
            </div>
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {initialLoading ? tr("正在统计夜间摘要…") : tr("另有 {0} 份夜间整理摘要", cand.nightly)}
            </span>
          </button>

          <button
            type="button"
            onClick={() => onTabChange?.("vault")}
            className="u5-kpi-cell u5-tactile text-left hover:bg-[var(--u5-hover)]"
          >
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("权威记忆总量")}</span>
            <div className="flex items-baseline gap-2">
              {initialLoading && memCount === 0 ? (
                <span className="u5-skel-line my-1.5 w-16" aria-hidden="true" />
              ) : (
                <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  {memCount.toLocaleString("en-US")}
                </span>
              )}
              <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">{tr("条已确认记忆")}</span>
            </div>
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {initialLoading ? tr("正在统计历史审阅…") : tr("历史已采纳 {0} · 已驳回 {1}", cand.approved, cand.rejected)}
            </span>
          </button>

          <button
            type="button"
            onClick={() => onTabChange?.("vault")}
            className="u5-kpi-cell u5-tactile text-left hover:bg-[var(--u5-hover)]"
          >
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("跨端会话记忆")}</span>
            <div className="flex items-baseline gap-2">
              {initialLoading && sessions === 0 ? (
                <span className="u5-skel-line my-1.5 w-16" aria-hidden="true" />
              ) : (
                <span className="u5-mono text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
                  {sessions.toLocaleString("en-US")}
                </span>
              )}
              <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">{tr("段会话")}</span>
            </div>
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {initialLoading && turns === 0
                ? tr("正在统计对话轮次…")
                : tr("累计 {0} 轮脱敏对话", turns.toLocaleString("en-US"))}
            </span>
          </button>

          <button
            type="button"
            onClick={() => onTabChange?.("pipeline")}
            className="u5-kpi-cell u5-tactile text-left hover:bg-[var(--u5-hover)]"
          >
            <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("全闪检索服务")}</span>
            <div className="flex items-baseline gap-2">
              <span
                className={`text-[length:var(--u5-fs-lg)] font-semibold ${
                  knowledge?.lancedb?.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink)]"
                }`}
              >
                {knowledge?.lancedb?.online ? tr("在线") : tr("待检")}
              </span>
              <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                {knowledge?.lancedb?.chunks
                  ? tr("已索引 {0} 段", knowledge.lancedb.chunks.toLocaleString("en-US"))
                  : ""}
              </span>
            </div>
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("记忆语义索引 {0} 条", (knowledge?.qdrant?.points ?? 0).toLocaleString("en-US"))}
            </span>
          </button>
        </section>

        {opState.err && (
          <div
            role="alert"
            className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-bad-soft)] bg-[var(--u5-bad-soft)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]"
          >
            <span>{opState.err}</span>
            <button
              type="button"
              onClick={() => loadOverview(true)}
              className="u5-btn u5-btn-secondary h-[24px] px-2 text-[length:var(--u5-fs-xs)]"
            >
              {tr("重试")}
            </button>
          </div>
        )}

        <div className="u5-precision-card !p-1.5 flex items-center gap-1 md:hidden" role="tablist" aria-label={tr("记忆工作台分区")}>
          {(
            [
              { id: "candidates", label: tr("候选审阅") },
              { id: "vault", label: tr("权威记忆库") },
              { id: "pipeline", label: tr("知识与向量") },
            ] as const
          ).map((t) => (
            <button
              key={t.id}
              type="button"
              role="tab"
              aria-selected={activeTab === t.id}
              onClick={() => onTabChange?.(t.id)}
              className={`u5-tactile flex-1 rounded-[var(--u5-r-xs)] px-2.5 py-1.5 text-center text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                activeTab === t.id
                  ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                  : "text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
              }`}
            >
              {t.label}
            </button>
          ))}
        </div>

        {activeTab === "candidates" && <MemfwCandidatesTab onMutated={handleSilentRefresh} />}
        {activeTab === "vault" && <MemfwVaultTab onMutated={handleSilentRefresh} />}
        {activeTab === "pipeline" && (
          <div className="flex flex-col gap-4">
            <KnowledgeMemoryPanel initial={mergedKnowledge} />
            <section className="u5-precision-card flex flex-wrap items-center justify-between gap-3 text-[length:var(--u5-fs-xs)]">
              <div className="flex flex-col gap-0.5">
                <span className="font-medium text-[var(--u5-ink)]">{tr("过期候选维护")}</span>
                <span className="text-[var(--u5-ink-3)]">
                  {tr("仅标记超过 30 天的未审阅候选，绝不删除任何原始文件")}
                </span>
              </div>
              <button
                type="button"
                disabled={opState.busy !== ""}
                onClick={() => void handleDream("expire")}
                className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
              >
                {opState.busy === "expire" ? tr("执行中…") : tr("标记 30 天过期候选")}
              </button>
            </section>
          </div>
        )}
      </div>
    </div>
  );
}
