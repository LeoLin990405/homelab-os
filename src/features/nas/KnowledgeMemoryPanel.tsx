import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { SpokeKnowledgeSnapshot, SpokeVectorWorkflowStatus } from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";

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

function VectorWorkflowStrip({
  wf,
  actionBusy,
  onTrigger,
}: {
  wf: SpokeVectorWorkflowStatus;
  actionBusy: string;
  onTrigger: (pipeline: "lancedb" | "memfw" | "tunnel_reconnect", scope?: "all" | "memory" | "knowledge", label?: string) => void;
}) {
  const wfStatusTone = wf.running
    ? "bg-[var(--u5-blue)]"
    : wf.status === "failed" || (wf.errors && wf.errors.length > 0)
      ? "bg-[var(--u5-bad)]"
      : wf.ok
        ? "bg-[var(--u5-ok)]"
        : "bg-[var(--u5-warn)]";

  return (
    <div className="flex flex-col gap-3 border-t border-[var(--u5-hairline)] pt-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)]">
          <span className={`h-2 w-2 shrink-0 rounded-full ${wfStatusTone}`} />
          <span className="font-semibold text-[var(--u5-ink)]">{tr("自动化向量流水线")}</span>
          <span className="u5-mono rounded bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[var(--u5-ink-2)]">
            {wf.running ? tr("向量化运行中") : wf.status === "ok" ? tr("定时就绪 (30m)") : wf.status || "idle"}
          </span>
          {wf.embedders && wf.embedders.length > 0 ? (
            wf.embedders.map((emb) => {
              const tone = emb.online
                ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                : emb.role === "burst"
                  ? "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                  : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
              return (
                <span key={emb.id || emb.label} className={`u5-mono rounded px-1.5 py-0.5 ${tone}`}>
                  {emb.label || emb.id}
                  {emb.online && typeof emb.latencyMs === "number"
                    ? ` · ${emb.latencyMs.toFixed(0)}ms`
                    : !emb.online
                      ? ` · ${emb.role === "burst" ? tr("待机") : tr("离线")}`
                      : ""}
                  {emb.chunksLastRun ? ` (${fmtInt(emb.chunksLastRun)})` : ""}
                </span>
              );
            })
          ) : wf.embedder ? (
            <span className={`u5-mono rounded px-1.5 py-0.5 ${wf.embedder.online ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" : "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"}`}>
              {wf.embedder.label || wf.embedder.id}
              {typeof wf.embedder.latencyMs === "number" ? ` · ${wf.embedder.latencyMs.toFixed(0)}ms` : ""}
            </span>
          ) : null}
          {wf.finishedAt && (
            <span className="u5-mono text-[var(--u5-ink-3)]">
              {tr("上次完成")} {fmtShortTime(wf.finishedAt)}
              {wf.durationMs ? ` (${(wf.durationMs / 1000).toFixed(1)}s)` : ""}
            </span>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            disabled={!!actionBusy || wf.running}
            onClick={() => onTrigger("lancedb", "all", tr("LanceDB 增量向量化"))}
            className="u5-btn u5-btn-primary h-[26px] px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            {actionBusy === "lancedb:all" ? tr("触发中…") : tr("增量向量化")}
          </button>
          <button
            type="button"
            disabled={!!actionBusy || wf.running}
            onClick={() => onTrigger("lancedb", "memory", tr("仅向量化记忆"))}
            className="u5-btn u5-btn-secondary h-[26px] px-2 text-[length:var(--u5-fs-xs)]"
          >
            {actionBusy === "lancedb:memory" ? tr("触发中…") : tr("仅记忆")}
          </button>
          <button
            type="button"
            disabled={!!actionBusy}
            onClick={() => onTrigger("memfw", undefined, tr("刷新 Qdrant 记忆视图"))}
            className="u5-btn u5-btn-secondary h-[26px] px-2 text-[length:var(--u5-fs-xs)]"
          >
            {actionBusy === "memfw:" ? tr("触发中…") : tr("刷新 Qdrant")}
          </button>
          <button
            type="button"
            disabled={!!actionBusy}
            onClick={() => onTrigger("tunnel_reconnect", undefined, tr("重连算力隧道"))}
            className="u5-btn u5-btn-secondary h-[26px] px-2 text-[length:var(--u5-fs-xs)]"
          >
            {actionBusy === "tunnel_reconnect:" ? tr("重连中…") : tr("重连隧道")}
          </button>
        </div>
      </div>

      {wf.sources && wf.sources.length > 0 && (
        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
          {wf.sources.map((src) => {
            const pct = src.total > 0 ? Math.min(100, Math.round((src.indexed * 100) / src.total)) : 0;
            return (
              <div
                key={src.id}
                className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/60 px-3 py-2 text-[length:var(--u5-fs-xs)]"
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-medium text-[var(--u5-ink)]">
                    {src.domain === "memory" ? tr("记忆库 → LanceDB") : src.domain === "knowledge" ? tr("知识库 → LanceDB") : src.id}
                  </span>
                  <span className="u5-mono text-[var(--u5-ink-2)]">
                    {fmtInt(src.indexed)} / {fmtInt(src.total)} ({pct}%)
                  </span>
                </div>
                <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-hairline)]">
                  <div
                    className="h-full rounded-full bg-[var(--u5-blue)] transition-all"
                    style={{ width: `${pct}%` }}
                  />
                </div>
                <div className="flex items-center justify-between gap-2 text-[var(--u5-ink-3)] u5-mono">
                  <span>{tr("待增量")} {fmtInt(src.pending)}</span>
                  <span>
                    {src.upsertedLastRun
                      ? `+${fmtInt(src.upsertedLastRun)} docs / ${fmtInt(src.chunksLastRun)} chunks`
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
  const [actionBusy, setActionBusy] = useState<string>("");
  const [errMsg, setErrMsg] = useState("");
  const [noticeMsg, setNoticeMsg] = useState("");

  const data = liveOverride ?? initial;
  if (!data) return null;

  const mem = data.memfw;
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
        setLiveOverride(rec.result as SpokeKnowledgeSnapshot);
      }
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : tr("操作失败"));
    } finally {
      setBusy(false);
    }
  };

  const triggerVectorRun = async (
    pipeline: "lancedb" | "memfw" | "tunnel_reconnect",
    scope?: "all" | "memory" | "knowledge",
    label?: string,
  ) => {
    const key = `${pipeline}:${scope || ""}`;
    setActionBusy(key);
    setErrMsg("");
    setNoticeMsg("");
    try {
      const args: Record<string, unknown> = { pipeline };
      if (scope) args.scope = scope;
      const rec = await runControlPlaneAction("knowledge.vector_run", args);
      const res = rec.result as { knowledge?: SpokeKnowledgeSnapshot; output?: string } | undefined;
      if (res?.knowledge && typeof res.knowledge === "object") {
        setLiveOverride(res.knowledge);
      }
      setNoticeMsg(`${label || pipeline}: ${res?.output || tr("已触发")}`);
    } catch (err) {
      setErrMsg(err instanceof Error ? err.message : tr("触发失败"));
    } finally {
      setActionBusy("");
    }
  };

  return (
    <section className="u5-cq-pane flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-0.5">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("知识库与记忆库 · 向量化工作流")}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("仅展示只读数量、算力隧道健康与自动化进度，不传输私密正文")}
          </span>
        </div>
        <button
          type="button"
          disabled={busy || !!actionBusy}
          onClick={() => void refreshNow()}
          className="u5-btn u5-btn-secondary h-[28px] min-w-[74px] px-2.5 text-[length:var(--u5-fs-xs)]"
        >
          {busy ? tr("复核中…") : tr("实时复核")}
        </button>
      </div>

      {errMsg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{errMsg}</div>}
      {noticeMsg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ok)]">{noticeMsg}</div>}

      <div className="u5-knowledge-grid">
        {/* Column 1: memfw Memory Vault */}
        <div className="u5-knowledge-col flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-2">
              <span className={`h-2 w-2 shrink-0 rounded-full ${mem?.available ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]"}`} />
              <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("memfw 记忆库")}
              </span>
            </div>
            <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{mem?.state || "-"}</span>
          </div>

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
              <span className="text-[var(--u5-ink-3)]">{tr("24h 摘要")} / {tr("待提取 Episode")}</span>
              <span className="u5-mono text-[var(--u5-ink-2)]">
                {fmtInt(mem?.summaries24h)} / {fmtInt(mem?.episodesPending)}
              </span>
            </div>
            <div className="flex justify-between gap-2">
              <span className="text-[var(--u5-ink-3)]">{tr("权威索引行")}</span>
              <span className="u5-mono text-[var(--u5-ink-2)]">{fmtInt(mem?.authoritativeRows)}</span>
            </div>
          </div>
        </div>

        {/* Column 2: QMD Unified Knowledge Base */}
        <div className="u5-knowledge-col flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between gap-2">
            <div className="flex min-w-0 items-center gap-2">
              <span className={`h-2 w-2 shrink-0 rounded-full ${qmd?.available ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
              <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                {tr("QMD 统一知识库")}
              </span>
            </div>
            <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{qmd?.builtOn || "-"}</span>
          </div>

          <div className="flex items-center justify-between gap-3">
            <div className="min-w-0">
              <div className="whitespace-nowrap text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("活跃文档")}</div>
              <div className="truncate u5-mono text-[length:var(--u5-fs-hero)] font-semibold leading-none text-[var(--u5-ink)]">
                {fmtInt(qmd?.activeDocs)}
              </div>
            </div>
            <CoverageRing pct={qmd?.coveragePct ?? 0} />
          </div>

          <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5 text-[length:var(--u5-fs-xs)]">
            <div className="flex justify-between gap-2">
              <span className="text-[var(--u5-ink-3)]">{tr("已向量化")} / {tr("待补向量")}</span>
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
              <span className="text-[var(--u5-ink-3)]">Generation</span>
              <span className="truncate u5-mono text-[var(--u5-ink-2)]">{qmd?.generation || "-"}</span>
            </div>
          </div>
        </div>

        {/* Column 3: Vector & Retrieval Engines */}
        <div className="u5-knowledge-col flex flex-col justify-between gap-3">
          <div className="flex items-center justify-between gap-2">
            <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("向量与检索底座")}
            </span>
            <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {wf?.nodeId ? wf.nodeId.toUpperCase() : "NAS"}
            </span>
          </div>

          <div className="flex flex-1 flex-col justify-center divide-y divide-[var(--u5-hairline)] text-[length:var(--u5-fs-xs)]">
            <div className="flex items-center justify-between gap-2 py-3">
              <div className="flex min-w-0 items-center gap-2">
                <span className={`h-2 w-2 shrink-0 rounded-full ${qdrant?.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"}`} />
                <div className="min-w-0">
                  <div className="truncate font-medium text-[var(--u5-ink)]">{tr("Qdrant 向量点")}</div>
                  <div className="truncate u5-mono text-[var(--u5-ink-3)]">{qdrant?.collection || "fleet-memfw-view"}</div>
                </div>
              </div>
              <div className="shrink-0 text-right u5-mono">
                <div className="text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">{fmtInt(qdrant?.points)}</div>
                <div className={qdrant?.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}>
                  {qdrant?.status || (qdrant?.online ? tr("在线") : tr("离线"))}
                </div>
              </div>
            </div>

            <div className="flex items-center justify-between gap-2 py-3">
              <div className="flex min-w-0 items-center gap-2">
                <span className={`h-2 w-2 shrink-0 rounded-full ${lance?.online ? (lance.ollamaOk ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]") : "bg-[var(--u5-bad)]"}`} />
                <div className="min-w-0">
                  <div className="truncate font-medium text-[var(--u5-ink)]">{tr("LanceDB 索引表")}</div>
                  <div className="truncate u5-mono text-[var(--u5-ink-3)]">
                    {lance?.embedModel || "bge-m3"} · {lance?.ollamaOk ? tr("算力就绪") : tr("算力离线")}
                  </div>
                </div>
              </div>
              <div className="shrink-0 text-right u5-mono">
                <div className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                  {lance ? `${fmtInt(lance.sources)} / ${fmtInt(lance.chunks)}` : "-"}
                </div>
                <div className={`whitespace-nowrap ${lance?.online && lance?.ollamaOk ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
                  {lance?.sources === 0 ? (lance.ollamaOk ? tr("就绪待灌入") : tr("空表待灌入")) : fmtSizeMB(lance?.diskMb)}
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      {wf && (
        <VectorWorkflowStrip
          wf={wf}
          actionBusy={actionBusy}
          onTrigger={(p, s, l) => void triggerVectorRun(p, s, l)}
        />
      )}
    </section>
  );
}
