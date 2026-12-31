import { useCallback, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  recallAIAssets,
  type AIAssetsNodeSnapshot,
  type AIAssetsRecallHit,
  type AIAssetsRecallResponse,
} from "../../engine/api/controlPlaneApi";

const PRESET_PROMPTS: ReadonlyArray<string> = [
  "帮我把重型编译和测试分流到全网空闲机，避免 M5 过热",
  "解析一份扫描版 PDF 文档并转成 Markdown 文字",
  "帮我打开登录态网页抓取数据并填写表单",
  "排查 OpenWrt 路由断流、代理分流和无线信道",
  "找回上次跨对话讨论的架构决定和记忆",
  "逆向分析一个 macOS 二进制程序并对比实现",
];

function scoreTone(score: number): string {
  if (score >= 70) return "bg-[var(--u5-ok)]";
  if (score >= 45) return "bg-[var(--u5-blue)]";
  return "bg-[var(--u5-ink-3)]";
}

function RecallHitCard({ hit }: { hit: AIAssetsRecallHit }) {
  const isSkill = hit.kind === "skill";
  return (
    <div className="flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="u5-mono inline-flex h-5 w-6 items-center justify-center rounded bg-[var(--u5-subtle)] text-[11px] font-semibold text-[var(--u5-ink-2)]">
            #{hit.rank}
          </span>
          <span
            className={`u5-badge ${
              isSkill
                ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
            }`}
          >
            {isSkill ? "SKILL" : "MCP"}
          </span>
          <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {hit.name}
          </span>
          {!hit.healthy && (
            <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
              {tr("无在线健康实例")}
            </span>
          )}
          {hit.descriptionQuality === "missing" && (
            <span className="u5-badge bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]">
              {tr("缺少描述")}
            </span>
          )}
        </div>

        <div className="u5-mono flex items-center gap-2 text-[11px]">
          <span className="text-[var(--u5-ink-3)]">
            {tr("推荐节点")} <strong className="text-[var(--u5-ink)]">{hit.recommendedNode.toUpperCase()}</strong>
          </span>
          <span className="font-semibold text-[var(--u5-ink)]">{hit.score.toFixed(1)}%</span>
        </div>
      </div>

      {/* Score progress bar + 3-stage explainable breakdown */}
      <div className="flex flex-col gap-1.5">
        <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-subtle)]">
          <div
            className={`h-full rounded-full transition-all ${scoreTone(hit.score)}`}
            style={{ width: `${Math.max(4, Math.min(100, hit.score))}%` }}
          />
        </div>
        <div className="u5-mono flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-[var(--u5-ink-3)]">
          <span>
            {tr("bge-m3 语义")} <strong className="text-[var(--u5-ink-2)]">{hit.semanticScore.toFixed(1)}</strong>
          </span>
          <span>
            {tr("词法/同义词")} <strong className="text-[var(--u5-ink-2)]">{hit.lexicalScore.toFixed(1)}</strong>
          </span>
          <span>
            {tr("运维重排")}{" "}
            <strong
              className={
                hit.rerankDelta >= 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"
              }
            >
              {hit.rerankDelta >= 0 ? `+${hit.rerankDelta.toFixed(1)}` : hit.rerankDelta.toFixed(1)}
            </strong>
          </span>
          {hit.clients.length > 0 && (
            <span>
              {tr("已挂载")}: {hit.clients.join(" / ")}
            </span>
          )}
          {hit.availableNodes.length > 0 && (
            <span>
              {tr("在线节点")}: {hit.availableNodes.map((n) => n.toUpperCase()).join(" · ")}
            </span>
          )}
        </div>
      </div>

      <p className="text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink-2)]">
        {hit.description || tr("该资产暂无描述文本，建议在 SKILL.md frontmatter 补充触发场景以提升语义召回率。")}
      </p>

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--u5-hairline)] pt-2 text-[11px]">
        <span className="text-[var(--u5-ink-3)]">{hit.reason}</span>
        {hit.matchedTerms.length > 0 && (
          <div className="flex flex-wrap items-center gap-1">
            {hit.matchedTerms.slice(0, 6).map((term) => (
              <span
                key={term}
                className="u5-mono rounded bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[10px] text-[var(--u5-ink-2)]"
              >
                {term}
              </span>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}

export function AIAssetsRecallPanel({ nodes }: { nodes: AIAssetsNodeSnapshot[] }) {
  const [prompt, setPrompt] = useState(PRESET_PROMPTS[0]);
  const [kind, setKind] = useState<"all" | "skill" | "mcp">("all");
  const [nodeId, setNodeId] = useState<string>("");
  const [topK, setTopK] = useState<number>(6);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<AIAssetsRecallResponse | null>(null);

  const runRecall = useCallback(
    async (overridePrompt?: string, reindex = false) => {
      const q = (overridePrompt ?? prompt).trim();
      if (!q) return;
      setBusy(true);
      setError("");
      try {
        const res = await recallAIAssets({
          query: q,
          kind,
          nodeId: nodeId || undefined,
          topK,
          reindex,
        });
        setResult(res);
      } catch (e) {
        setError(e instanceof Error ? e.message : tr("语义召回执行失败"));
      } finally {
        setBusy(false);
      }
    },
    [kind, nodeId, prompt, topK],
  );

  return (
    <div className="flex flex-col gap-3.5">
      {/* Query Bar + Options */}
      <div className="flex flex-col gap-3 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
              {tr("Skill Hub + MCP Hub 语义召回与重排测试台")}
            </h3>
            <p className="text-[11px] text-[var(--u5-ink-3)]">
              {tr("基于 M4a bge-m3 稠密语义向量 + 中英文 BM25 同义词 + 节点健康度重排；Agent 可直接调 MCP 工具 homelab_ai_assets_recall 按需召回")}
            </p>
          </div>
          <button
            type="button"
            disabled={busy || !prompt.trim()}
            onClick={() => void runRecall(undefined, true)}
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[11px]"
          >
            {busy ? tr("索引中…") : tr("重建 bge-m3 向量索引")}
          </button>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <input
            type="text"
            value={prompt}
            onChange={(e) => setPrompt(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter") void runRecall();
            }}
            placeholder={tr("输入自然语言任务提示词，查看召回排序结果…")}
            className="u5-input h-[34px] min-w-[260px] flex-1 text-[length:var(--u5-fs-xs)]"
          />
          <select
            value={kind}
            onChange={(e) => setKind(e.target.value as "all" | "skill" | "mcp")}
            className="u5-input h-[34px] text-[length:var(--u5-fs-xs)]"
          >
            <option value="all">{tr("全部 (Skills + MCP)")}</option>
            <option value="skill">{tr("仅 Skills")}</option>
            <option value="mcp">{tr("仅 MCP")}</option>
          </select>
          <select
            value={nodeId}
            onChange={(e) => setNodeId(e.target.value)}
            className="u5-input h-[34px] text-[length:var(--u5-fs-xs)]"
          >
            <option value="">{tr("全网优先 (M5 基准)")}</option>
            {nodes.map((n) => (
              <option key={n.nodeId} value={n.nodeId}>
                {n.nodeId.toUpperCase()} · {n.hostName}
              </option>
            ))}
          </select>
          <select
            value={topK}
            onChange={(e) => setTopK(Number(e.target.value))}
            className="u5-input h-[34px] text-[length:var(--u5-fs-xs)]"
          >
            <option value={5}>Top 5</option>
            <option value={6}>Top 6</option>
            <option value={10}>Top 10</option>
            <option value={15}>Top 15</option>
          </select>
          <button
            type="button"
            disabled={busy || !prompt.trim()}
            onClick={() => void runRecall()}
            className="u5-btn u5-btn-primary h-[34px] px-4 text-[length:var(--u5-fs-xs)]"
          >
            {busy ? tr("召回排序中…") : tr("语义召回")}
          </button>
        </div>

        {/* Example prompt chips */}
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("示例提示词：")}</span>
          {PRESET_PROMPTS.map((sample) => (
            <button
              key={sample}
              type="button"
              onClick={() => {
                setPrompt(sample);
                void runRecall(sample, false);
              }}
              className="rounded-full border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/70 px-2.5 py-0.5 text-[11px] text-[var(--u5-ink-2)] transition-colors hover:border-[var(--u5-blue)]/50 hover:text-[var(--u5-ink)]"
            >
              {sample}
            </button>
          ))}
        </div>
      </div>

      {error && (
        <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
          {error}
        </div>
      )}

      {/* Diagnostics Strip + Ranked Hits */}
      {result && (
        <>
          <div className="u5-mono flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/50 px-3 py-2 text-[11px]">
            <div className="flex flex-wrap items-center gap-2">
              <span
                className={`u5-badge ${
                  result.mode === "hybrid_bge_m3"
                    ? "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                    : "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                }`}
              >
                {result.mode === "hybrid_bge_m3"
                  ? `${result.embedEndpoint || "bge-m3"} 混合语义 + 重排`
                  : tr("词法 BM25 降级模式")}
              </span>
              <span className="text-[var(--u5-ink-2)]">
                {tr("候选库")} {result.totalDocs} · {tr("已向量化")} {result.indexedVectors} · {result.latencyMs}ms
              </span>
            </div>
            {(result.weakDescSkills?.length ?? 0) > 0 && (
              <span className="text-[var(--u5-warn)]">
                {tr("缺描述待补全")}: {result.weakDescSkills!.join(", ")}
              </span>
            )}
          </div>

          <div className="flex flex-col gap-2.5">
            {result.hits.map((hit) => (
              <RecallHitCard key={`${hit.kind}:${hit.name}`} hit={hit} />
            ))}
            {result.hits.length === 0 && (
              <div className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] p-6 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {tr("未命中匹配资产，请尝试更换提示词或切换范围。")}
              </div>
            )}
          </div>
        </>
      )}
    </div>
  );
}
