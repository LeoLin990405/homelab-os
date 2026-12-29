import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { SpokeKnowledgeSnapshot, SpokeVectorWorkflowStatus } from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";
import { ModernTooltip, notify } from "../../components/ui/RadixPrimitives";

function fmtInt(n?: number): string {
  if (typeof n !== "number") return "-";
  return n.toLocaleString("en-US");
}

function fmtSizeMB(mb?: number): string {
  if (typeof mb !== "number" || mb <= 0) return "-";
  return mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${mb.toFixed(1)} MB`;
}

function fmtShortTime(iso?: string): string {
  if (!iso) return "-";
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso.slice(0, 19);
  return d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
}

function humanHealthWord(raw?: string, fallbackOk?: boolean): string {
  const s = (raw || "").trim().toLowerCase();
  if (!s) return fallbackOk ? tr("正常在线") : tr("离线");
  if (s === "green" || s === "ok" || s === "healthy" || s === "ready" || s === "active") return tr("健康在线");
  if (s === "yellow" || s === "degraded" || s === "warn") return tr("在线（待校验）");
  if (s === "red" || s === "error" || s === "failed" || s === "offline") return tr("异常离线");
  return raw!;
}

function healthTone(raw?: string, fallbackOk?: boolean): { dot: string; text: string } {
  const s = (raw || "").trim().toLowerCase();
  if (s === "red" || s === "error" || s === "failed" || s === "offline" || (!s && !fallbackOk)) {
    return { dot: "bg-[var(--u5-bad)]", text: "text-[var(--u5-bad)]" };
  }
  if (s === "yellow" || s === "degraded" || s === "warn") {
    return { dot: "bg-[var(--u5-warn)]", text: "text-[var(--u5-warn)]" };
  }
  return { dot: "bg-[var(--u5-ok)]", text: "text-[var(--u5-ok)]" };
}

function CoverageRing({ pct }: { pct: number }) {
  const clamped = Math.max(0, Math.min(100, pct));
  const r = 20;
  const circ = 2 * Math.PI * r;
  const dash = (clamped / 100) * circ;
  return (
    <div className="relative flex h-12 w-12 shrink-0 items-center justify-center">
      <svg viewBox="0 0 48 48" className="h-12 w-12 -rotate-90" aria-hidden="true">
        <circle cx="24" cy="24" r={r} fill="none" stroke="var(--u5-hairline)" strokeWidth="3.2" />
        <circle
          cx="24"
          cy="24"
          r={r}
          fill="none"
          stroke={clamped >= 95 ? "var(--u5-ok)" : "var(--u5-warn)"}
          strokeWidth="3.2"
          strokeLinecap="round"
          strokeDasharray={`${dash.toFixed(1)} ${circ.toFixed(1)}`}
        />
      </svg>
      <span className="u5-mono absolute text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
        {Math.round(clamped)}%
      </span>
    </div>
  );
}

function VectorWorkflowStrip({ wf }: { wf: SpokeVectorWorkflowStatus }) {
  const [copiedCli, setCopiedCli] = useState(false);

  const wfStatusTone = wf.running
    ? "bg-[var(--u5-blue)]"
    : wf.status === "failed" || (wf.errors && wf.errors.length > 0)
      ? "bg-[var(--u5-bad)]"
      : wf.ok
        ? "bg-[var(--u5-ok)]"
        : "bg-[var(--u5-warn)]";

  const copyTriggerCmd = () => {
    const cmd = `hl action run knowledge.vector_run '{"pipeline":"lancedb","scope":"all"}'`;
    if (typeof navigator !== "undefined" && navigator.clipboard) {
      navigator.clipboard
        .writeText(cmd)
        .then(() => {
          setCopiedCli(true);
          notify.success(tr("已复制向量化触发指令，可直接粘贴给 AI 执行"));
          window.setTimeout(() => setCopiedCli(false), 1800);
        })
        .catch((err) => {
          console.warn("Failed to copy vector CLI command", err);
          notify.error(tr("复制失败，请检查浏览器剪贴板权限"));
        });
    } else {
      notify.error(tr("当前浏览器环境不支持自动写入剪贴板"));
    }
  };

  return (
    <div className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] pt-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)]">
          <span className={`h-2 w-2 shrink-0 rounded-full ${wfStatusTone}`} />
          <span className="font-semibold text-[var(--u5-ink)]">{tr("自动化向量流水线")}</span>
          <ModernTooltip
            content={
              wf.running
                ? tr("当前正在后台扫描新增或变更文档并生成语义向量切片")
                : tr("后台每 30 分钟增量扫描记忆库与知识库变更，仅对未向量化文档补算")
            }
          >
            <span className="u5-badge cursor-help bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
              {wf.running ? tr("向量化运行中") : wf.status === "ok" ? tr("每 30 分钟自动同步") : humanHealthWord(wf.status, wf.ok)}
            </span>
          </ModernTooltip>
          {wf.embedders && wf.embedders.length > 0 ? (
            wf.embedders.map((emb) => {
              const tone = emb.online
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : emb.role === "burst"
                  ? "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                  : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
              const embTip = emb.online
                ? tr("向量嵌入算力节点在线{0}，负责将文本转为高维语义向量", typeof emb.latencyMs === "number" ? `（探测延迟 ${emb.latencyMs.toFixed(0)} ms）` : "")
                : emb.role === "burst"
                  ? tr("弹性突发嵌入节点当前按需休眠，日常由常驻节点兜底")
                  : tr("嵌入算力节点离线，待恢复后自动补齐未完成向量");
              return (
                <ModernTooltip key={emb.id || emb.label} content={embTip}>
                  <span className={`u5-badge cursor-help ${tone}`}>
                    {emb.label || emb.id}
                    {emb.online && typeof emb.latencyMs === "number"
                      ? ` · ${emb.latencyMs.toFixed(0)}ms`
                      : !emb.online
                        ? ` · ${emb.role === "burst" ? tr("待机") : tr("离线")}`
                        : ""}
                  </span>
                </ModernTooltip>
              );
            })
          ) : wf.embedder ? (
            <ModernTooltip
              content={
                wf.embedder.online
                  ? tr("当前主嵌入引擎在线，负责为知识文档生成向量索引")
                  : tr("主嵌入引擎当前离线，无法生成新向量")
              }
            >
              <span className={`u5-badge cursor-help ${wf.embedder.online ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"}`}>
                {wf.embedder.label || wf.embedder.id}
                {typeof wf.embedder.latencyMs === "number" ? ` · ${wf.embedder.latencyMs.toFixed(0)}ms` : ""}
              </span>
            </ModernTooltip>
          ) : null}
          {wf.finishedAt && (
            <span className="u5-mono text-[var(--u5-ink-3)]">
              {tr("上次完成")} {fmtShortTime(wf.finishedAt)}
              {wf.durationMs ? ` (${(wf.durationMs / 1000).toFixed(1)}s)` : ""}
            </span>
          )}
        </div>

        <button
          type="button"
          onClick={copyTriggerCmd}
          className="u5-tactile text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-blue)] hover:underline"
        >
          {copiedCli ? tr("已复制向量化指令") : tr("复制给 AI 触发向量化")}
        </button>
      </div>

      {wf.sources && wf.sources.length > 0 && (
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          {wf.sources.map((src) => {
            const pct = src.total > 0 ? Math.min(100, Math.round((src.indexed * 100) / src.total)) : 0;
            return (
              <div
                key={src.id}
                className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 px-3 py-2.5 text-[length:var(--u5-fs-xs)]"
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-medium text-[var(--u5-ink)]">
                    {src.domain === "memory" ? tr("记忆库向量化进度") : src.domain === "knowledge" ? tr("知识库向量化进度") : src.id}
                  </span>
                  <span className="u5-mono text-[var(--u5-ink-2)]">
                    {fmtInt(src.indexed)} / {fmtInt(src.total)} ({pct}%)
                  </span>
                </div>
                <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-hairline)]">
                  <div
                    className="h-full rounded-full bg-[var(--u5-blue)] transition-[width] duration-300 ease-out"
                    style={{ width: `${pct}%` }}
                  />
                </div>
                <div className="flex items-center justify-between gap-2 text-[var(--u5-ink-3)]">
                  <span>{tr("待增量处理 {0} 篇", fmtInt(src.pending))}</span>
                  <span>
                    {src.upsertedLastRun
                      ? tr("本轮新增 {0} 篇 / {1} 个切片", fmtInt(src.upsertedLastRun), fmtInt(src.chunksLastRun))
                      : tr("本轮无新增")}
                  </span>
                </div>
              </div>
            );
          })}
        </div>
      )}

      {wf.errors && wf.errors.length > 0 && (
        <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-bad)]/30 bg-[var(--u5-bad-soft)] px-2.5 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
          {wf.errors.join(" | ")}
        </div>
      )}
    </div>
  );
}

export function KnowledgeMemoryPanel({
  initial,
}: {
  initial?: SpokeKnowledgeSnapshot;
}) {
  const [liveOverride, setLiveOverride] = useState<SpokeKnowledgeSnapshot | null>(null);
  const [busy, setBusy] = useState(false);
  const [errMsg, setErrMsg] = useState("");

  const data = liveOverride ?? initial;
  if (!data) return null;

  const mem = data.memfw;
  const memTone = healthTone(mem?.state, mem?.available);
  const qmd = data.qmd;
  const qdrant = data.qdrant;
  const lance = data.lancedb;
  const wf = data.vectorWorkflow;

  const refreshNow = async () => {
    setBusy(true);
    setErrMsg("");
    try {
      const rec = await runControlPlaneAction("knowledge.status", {});
      if (rec.result && typeof rec.result === "object") {
        const next = rec.result as SpokeKnowledgeSnapshot;
        const prevMem = liveOverride?.memfw ?? initial?.memfw;
        if (prevMem && (prevMem.memories ?? 0) > 0 && (!next.memfw || (next.memfw.memories ?? 0) === 0)) {
          next.memfw = {
            ...prevMem,
            authoritativeRows: next.memfw?.authoritativeRows || prevMem.authoritativeRows,
          };
        }
        setLiveOverride(next);
        notify.success(tr("知识库与记忆库状态已刷新"));
      } else {
        notify.success(tr("已完成状态核对"));
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : tr("操作失败");
      setErrMsg(msg);
      notify.error(tr("刷新知识库状态失败：{0}", msg));
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="u5-precision-card u5-cq-pane flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-0.5">
          <span className="text-[length:var(--u5-fs-lg)] font-semibold tracking-tight text-[var(--u5-ink)]">
            {tr("知识库与记忆库看板")}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("仅观测文档规模、向量覆盖率与算力流水线状态，不传输私密正文")}
          </span>
        </div>
        <button
          type="button"
          disabled={busy}
          onClick={() => void refreshNow()}
          className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
        >
          {busy ? tr("刷新中…") : tr("刷新")}
        </button>
      </div>

      {errMsg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{errMsg}</div>}

      <div className="u5-knowledge-grid">
        <div className="u5-knowledge-col flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-2">
              <span className={`h-2 w-2 shrink-0 rounded-full ${memTone.dot}`} />
              <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("AI 长期记忆库")}
              </span>
            </div>
            <span className={`shrink-0 text-[length:var(--u5-fs-xs)] font-medium ${memTone.text}`}>
              {humanHealthWord(mem?.state, mem?.available)}
            </span>
          </div>

          {mem?.error && (
            <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-warn-soft)] px-2.5 py-1.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]">
              {mem.error}
            </div>
          )}

          <div className="flex flex-wrap items-baseline gap-x-6 gap-y-2">
            <div>
              <div className="whitespace-nowrap text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("有效记忆")}</div>
              <div className="u5-mono text-[length:var(--u5-fs-hero)] font-semibold leading-none text-[var(--u5-ink)]">
                {fmtInt(mem?.memories)}
              </div>
            </div>
            <div>
              <div className="whitespace-nowrap text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("待审候选")}</div>
              <div className={`u5-mono text-[length:var(--u5-fs-lg)] font-semibold leading-tight ${(mem?.pendingCandidates ?? 0) > 100 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink)]"}`}>
                {fmtInt(mem?.pendingCandidates)}
              </div>
            </div>
          </div>

          <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5 text-[length:var(--u5-fs-xs)]">
            <div className="flex justify-between gap-2">
              <span className="text-[var(--u5-ink-3)]">{tr("历史会话")}</span>
              <span className="u5-mono text-[var(--u5-ink-2)]">
                {fmtInt(mem?.sessions)} ({fmtSizeMB(mem?.conversationsMb)})
              </span>
            </div>
            <div className="flex justify-between gap-2">
              <span className="text-[var(--u5-ink-3)]">{tr("对话总轮次")}</span>
              <span className="u5-mono text-[var(--u5-ink-2)]">{fmtInt(mem?.turns)}</span>
            </div>
            <div className="flex justify-between gap-2">
              <ModernTooltip content={tr("核心记忆为已审核沉淀的长期记忆文档，变更记录为所有升级、替代与归档的审计流水")}>
                <span className="cursor-help text-[var(--u5-ink-3)]">{tr("核心记忆 / 变更记录")}</span>
              </ModernTooltip>
              <span className="u5-mono text-[var(--u5-ink-2)]">
                {fmtInt(mem?.memoryDocs)} / {fmtInt(mem?.changeEvents)}
              </span>
            </div>
            <div className="flex justify-between gap-2">
              <ModernTooltip content={tr("全闪 NAS 权威关系账本中的记录总数，用于跨设备去重与一致校验")}>
                <span className="cursor-help text-[var(--u5-ink-3)]">{tr("权威索引记录")}</span>
              </ModernTooltip>
              <span className="u5-mono text-[var(--u5-ink-2)]">{fmtInt(mem?.authoritativeRows)}</span>
            </div>
          </div>
        </div>

        <div className="u5-knowledge-col flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-2">
              <span className={`h-2 w-2 shrink-0 rounded-full ${qmd?.available ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
              <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("统一知识文档库")}
              </span>
            </div>
            <span className="shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{qmd?.builtOn || "—"}</span>
          </div>

          <div className="flex items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="whitespace-nowrap text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("活跃文档")}</div>
              <div className="truncate u5-mono text-[length:var(--u5-fs-hero)] font-semibold leading-none text-[var(--u5-ink)]">
                {fmtInt(qmd?.activeDocs)}
              </div>
            </div>
            <ModernTooltip
              content={tr(
                "语义向量覆盖率 {0}%：已有 {1} 篇文档完成嵌入，待补 {2} 篇",
                typeof qmd?.coveragePct === "number" ? qmd.coveragePct.toFixed(1) : "0",
                fmtInt(qmd?.vectorDocs),
                fmtInt(qmd?.missingVectors),
              )}
            >
              <div className="cursor-help">
                <CoverageRing pct={qmd?.coveragePct ?? 0} />
              </div>
            </ModernTooltip>
          </div>

          <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5 text-[length:var(--u5-fs-xs)]">
            <div className="flex justify-between gap-2">
              <span className="text-[var(--u5-ink-3)]">{tr("已向量化 / 待补向量")}</span>
              <span className="u5-mono text-[var(--u5-ink-2)]">
                {fmtInt(qmd?.vectorDocs)} / {fmtInt(qmd?.missingVectors)}
              </span>
            </div>
            <div className="flex justify-between gap-2">
              <span className="text-[var(--u5-ink-3)]">{tr("向量覆盖率")}</span>
              <span className="u5-mono text-[var(--u5-ok)]">
                {typeof qmd?.coveragePct === "number" ? `${qmd.coveragePct.toFixed(1)}%` : "-"}
              </span>
            </div>
            <div className="flex justify-between gap-2">
              <span className="text-[var(--u5-ink-3)]">{tr("索引体积")}</span>
              <span className="u5-mono text-[var(--u5-ink-2)]">{fmtSizeMB(qmd?.indexSizeMb)}</span>
            </div>
            <div className="flex justify-between gap-2">
              <ModernTooltip content={tr("当前对外提供检索服务的不可变索引发布代次（Served Generation）")}>
                <span className="cursor-help text-[var(--u5-ink-3)]">{tr("索引代次")}</span>
              </ModernTooltip>
              <span className="truncate u5-mono text-[var(--u5-ink-2)]">{qmd?.generation || "-"}</span>
            </div>
          </div>
        </div>

        <div className="u5-knowledge-col flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between gap-2">
            <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("向量与检索底座")}
            </span>
            <span className="shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {tr("全闪检索引擎")}
            </span>
          </div>

          <div className="flex flex-1 flex-col justify-center divide-y divide-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            <div className="flex items-center justify-between gap-2 py-3">
              <div className="flex min-w-0 items-center gap-2">
                <span className={`h-2 w-2 shrink-0 rounded-full ${qdrant?.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                <div className="min-w-0">
                  <ModernTooltip content={tr("Qdrant 高速向量数据库，保存长期记忆语义点位（Points），支持毫秒级相似度召回")}>
                    <div className="cursor-help truncate font-medium text-[var(--u5-ink)]">{tr("Qdrant 记忆向量库")}</div>
                  </ModernTooltip>
                  <div className="truncate text-[var(--u5-ink-3)]">{tr("记忆语义召回集合")}</div>
                </div>
              </div>
              <div className="shrink-0 text-right u5-mono">
                <div className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">{fmtInt(qdrant?.points)}</div>
                <div className={qdrant?.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>
                  {humanHealthWord(qdrant?.status, qdrant?.online)}
                </div>
              </div>
            </div>

            <div className="flex items-center justify-between gap-2 py-3">
              <div className="flex min-w-0 items-center gap-2">
                <span className={`h-2 w-2 shrink-0 rounded-full ${lance?.online ? (lance.ollamaOk ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]") : "bg-[var(--u5-bad)]"}`} />
                <div className="min-w-0">
                  <ModernTooltip
                    content={tr(
                      "LanceDB 列式全文向量库，使用 {0} 模型将长文拆分为语义切片（Chunks）进行混合检索",
                      lance?.embedModel || "bge-m3",
                    )}
                  >
                    <div className="cursor-help truncate font-medium text-[var(--u5-ink)]">{tr("LanceDB 全文向量库")}</div>
                  </ModernTooltip>
                  <div className="truncate text-[var(--u5-ink-3)]">
                    {lance?.embedModel || "bge-m3"} · {lance?.ollamaOk ? tr("嵌入算力就绪") : tr("嵌入算力离线")}
                  </div>
                </div>
              </div>
              <div className="shrink-0 text-right u5-mono">
                <div className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                  {lance ? tr("{0} 篇 / {1} 片", fmtInt(lance.sources), fmtInt(lance.chunks)) : "-"}
                </div>
                <div className={`whitespace-nowrap ${lance?.online && lance?.ollamaOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
                  {lance?.sources === 0 ? (lance.ollamaOk ? tr("就绪待灌入") : tr("空表待灌入")) : fmtSizeMB(lance?.diskMb)}
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      {wf && <VectorWorkflowStrip wf={wf} />}
    </section>
  );
}
