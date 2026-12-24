import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { SpokeKnowledgeSnapshot } from "../../types/network";
import { runControlPlaneAction } from "../../engine/api/controlPlaneApi";

function fmtInt(n?: number): string {
  if (typeof n !== "number") return "-";
  return n.toLocaleString("en-US");
}

function fmtSizeMB(mb?: number): string {
  if (typeof mb !== "number" || mb <= 0) return "-";
  return mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${mb.toFixed(1)} MB`;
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
  const qmd = data.qmd;
  const qdrant = data.qdrant;
  const lance = data.lancedb;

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

  return (
    <section className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-0.5">
          <span className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
            {tr("知识库与记忆库数据")}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("仅展示只读数量与运行健康，不传输私密正文")}
          </span>
        </div>
        <button
          type="button"
          disabled={busy}
          onClick={() => void refreshNow()}
          className="u5-tactile u5-badge bg-[var(--u5-subtle)] text-[var(--u5-blue)] hover:bg-[var(--u5-hover)] disabled:opacity-40"
        >
          {busy ? tr("复核中…") : tr("实时复核")}
        </button>
      </div>

      {errMsg && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{errMsg}</div>}

      <div className="grid grid-cols-1 divide-y divide-[var(--u5-hairline)] border-y border-[var(--u5-hairline)] xl:grid-cols-3 xl:divide-x xl:divide-y-0">
        {/* Column 1: memfw Memory Vault */}
        <div className="flex min-w-0 flex-col justify-between gap-3 py-4 xl:py-5 xl:pr-5">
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
              <span className="text-[var(--u5-ink-3)]">{tr("权威索引行")} (HA500)</span>
              <span className="u5-mono text-[var(--u5-ink-2)]">{fmtInt(mem?.authoritativeRows)}</span>
            </div>
          </div>
        </div>

        {/* Column 2: QMD Unified Knowledge Base */}
        <div className="flex min-w-0 flex-col justify-between gap-3 py-4 xl:px-5 xl:py-5">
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
        <div className="flex min-w-0 flex-col justify-between gap-3 py-4 xl:py-5 xl:pl-5">
          <div className="flex items-center justify-between gap-2">
            <span className="truncate text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("向量与检索底座")}
            </span>
            <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">HA500</span>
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
                <span className={`h-2 w-2 shrink-0 rounded-full ${lance?.online ? (lance.sources > 0 ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]") : "bg-[var(--u5-bad)]"}`} />
                <div className="min-w-0">
                  <div className="truncate font-medium text-[var(--u5-ink)]">{tr("LanceDB 索引表")}</div>
                  <div className="truncate u5-mono text-[var(--u5-ink-3)]">
                    {lance?.embedModel || "bge-m3"} · {lance?.ollamaOk ? "Ollama OK" : "Ollama !"}
                  </div>
                </div>
              </div>
              <div className="shrink-0 text-right u5-mono">
                <div className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
                  {lance ? `${lance.sources}/${lance.chunks}/${lance.links}` : "-"}
                </div>
                <div className={`whitespace-nowrap ${lance?.sources === 0 ? "text-[var(--u5-warn)]" : "text-[var(--u5-ink-3)]"}`}>
                  {lance?.sources === 0 ? tr("空表待灌入") : fmtSizeMB(lance?.diskMb)}
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
}
