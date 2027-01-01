import { useCallback, useState } from "react";
import { tr } from "../../i18n/index.ts";
import {
  ActionEmptyState,
  InstrumentPanel,
  InstrumentSkeleton,
  KpiMetricTile,
  type TelemetryTone,
} from "../../components/v5/UniFiPrimitives";
import {
  recallAIAssets,
  type AIAssetsNodeSnapshot,
  type AIAssetsRecallHit,
  type AIAssetsRecallResponse,
} from "../../engine/api/controlPlaneApi";

function getPresetPrompts(): ReadonlyArray<string> {
  return [
    tr("帮我把重型编译和测试分流到全网空闲机，避免 M5 过热"),
    tr("解析一份扫描版 PDF 文档并转成 Markdown 文字"),
    tr("帮我打开登录态网页抓取数据并填写表单"),
    tr("排查 OpenWrt 路由断流、代理分流和无线信道"),
    tr("找回上次跨对话讨论的架构决定和记忆"),
    tr("逆向分析一个 macOS 二进制程序并对比实现"),
  ];
}

function scoreVisuals(score: number): { bar: string; text: string; tone: TelemetryTone } {
  if (score >= 70) return { bar: "bg-[var(--u5-ok)]", text: "text-[var(--u5-ok)]", tone: "ok" };
  if (score >= 45) return { bar: "bg-[var(--u5-blue)]", text: "text-[var(--u5-blue)]", tone: "blue" };
  return { bar: "bg-[var(--u5-ink-3)]", text: "text-[var(--u5-ink-2)]", tone: "offline" };
}

function MeterBar({
  label,
  value,
  display,
  fillCls,
  textCls = "text-[var(--u5-ink-2)]",
}: {
  label: string;
  value: number;
  display: string;
  fillCls: string;
  textCls?: string;
}) {
  const pct = Math.max(0, Math.min(100, value));
  return (
    <div className="flex flex-col gap-1">
      <div className="u5-mono flex items-center justify-between gap-2 text-[length:var(--u5-fs-xs)]">
        <span className="text-[var(--u5-ink-3)]">{label}</span>
        <span className={`font-medium ${textCls}`}>{display}</span>
      </div>
      <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-pill-track)]">
        <div
          className={`h-full rounded-full ${fillCls}`}
          style={{
            width: `${pct > 0 ? Math.max(4, pct) : 0}%`,
            transition: "width 240ms var(--u5-ease-out)",
          }}
        />
      </div>
    </div>
  );
}

function RecallHitCard({ hit }: { hit: AIAssetsRecallHit }) {
  const isSkill = hit.kind === "skill";
  const visual = scoreVisuals(hit.score);
  const rerankPct = Math.min(100, Math.abs(hit.rerankDelta) * 5);
  return (
    <div className="flex flex-col gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3.5">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="u5-mono inline-flex h-5 w-7 items-center justify-center rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink-2)]">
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

        <div className="u5-mono flex items-center gap-2.5 text-[length:var(--u5-fs-xs)]">
          <span className="rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2 py-0.5 text-[var(--u5-ink-3)]">
            {tr("推荐节点")} <strong className="text-[var(--u5-ink)]">{hit.recommendedNode.toUpperCase()}</strong>
          </span>
          <span className={`text-[length:var(--u5-fs-md)] font-semibold ${visual.text}`}>
            {hit.score.toFixed(1)}%
          </span>
        </div>
      </div>

      {/* Composite Relevance Score Meter + 3-Channel Signal Breakdown */}
      <div className="flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 p-2.5">
        <div className="flex items-center gap-2">
          <div className="h-2 flex-1 overflow-hidden rounded-full bg-[var(--u5-pill-track)]">
            <div
              className={`h-full rounded-full ${visual.bar}`}
              style={{
                width: `${Math.max(4, Math.min(100, hit.score))}%`,
                transition: "width 240ms var(--u5-ease-out)",
              }}
            />
          </div>
          <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("综合相关度")}
          </span>
        </div>

        <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
          <MeterBar
            label={tr("bge-m3 语义")}
            value={hit.semanticScore}
            display={hit.semanticScore.toFixed(1)}
            fillCls="bg-[var(--u5-blue)]"
          />
          <MeterBar
            label={tr("词法/同义词")}
            value={hit.lexicalScore}
            display={hit.lexicalScore.toFixed(1)}
            fillCls="bg-[var(--u5-ok)]"
          />
          <MeterBar
            label={tr("运维重排")}
            value={rerankPct}
            display={hit.rerankDelta >= 0 ? `+${hit.rerankDelta.toFixed(1)}` : hit.rerankDelta.toFixed(1)}
            fillCls={hit.rerankDelta >= 0 ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-warn)]"}
            textCls={hit.rerankDelta >= 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}
          />
        </div>

        {(hit.clients.length > 0 || hit.availableNodes.length > 0) && (
          <div className="u5-mono flex flex-wrap items-center gap-x-3 gap-y-1 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {hit.clients.length > 0 && <span>{tr("已挂载")}: {hit.clients.join(" / ")}</span>}
            {hit.availableNodes.length > 0 && (
              <span>{tr("在线节点")}: {hit.availableNodes.map((n) => n.toUpperCase()).join(" · ")}</span>
            )}
          </div>
        )}
      </div>

      <p className="text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink-2)]">
        {hit.description || tr("该资产暂无描述文本，建议在 SKILL.md frontmatter 补充触发场景以提升语义召回率。")}
      </p>

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-[var(--u5-hairline)] pt-2 text-[length:var(--u5-fs-xs)]">
        <span className="text-[var(--u5-ink-3)]">{hit.reason}</span>
        {hit.matchedTerms.length > 0 && (
          <div className="flex flex-wrap items-center gap-1">
            {hit.matchedTerms.slice(0, 6).map((term) => (
              <span
                key={term}
                className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]"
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
  const presetPrompts = getPresetPrompts();
  const [prompt, setPrompt] = useState(() => getPresetPrompts()[0]);
  const [opts, setOpts] = useState<{ kind: "all" | "skill" | "mcp"; nodeId: string; topK: number }>({
    kind: "all",
    nodeId: "",
    topK: 6,
  });
  const [reqState, setReqState] = useState<{
    busy: boolean;
    error: string;
    result: AIAssetsRecallResponse | null;
  }>({ busy: false, error: "", result: null });

  const runRecall = useCallback(
    async (overridePrompt?: string, reindex = false) => {
      const q = (overridePrompt ?? prompt).trim();
      if (!q) return;
      setReqState((prev) => ({ ...prev, busy: true, error: "" }));
      try {
        const res = await recallAIAssets({
          query: q,
          kind: opts.kind,
          nodeId: opts.nodeId || undefined,
          topK: opts.topK,
          reindex,
        });
        setReqState({ busy: false, error: "", result: res });
      } catch (e) {
        setReqState((prev) => ({
          ...prev,
          busy: false,
          error: e instanceof Error ? e.message : tr("语义召回执行失败"),
        }));
      }
    },
    [opts.kind, opts.nodeId, opts.topK, prompt],
  );

  const { busy, error, result } = reqState;

  return (
    <div className="flex flex-col gap-3.5">
      <InstrumentPanel
        title={tr("Skill Hub + MCP Hub 语义召回与重排测试台")}
        subtitle={tr("M4a bge-m3 稠密向量 + BM25 同义词 + 节点健康度重排")}
        tone="blue"
        actions={
          <button
            type="button"
            disabled={busy || !prompt.trim()}
            onClick={() => void runRecall(undefined, true)}
            className="u5-btn u5-btn-secondary h-[28px] px-2.5 text-[length:var(--u5-fs-xs)]"
          >
            {busy ? tr("索引中…") : tr("重建 bge-m3 向量索引")}
          </button>
        }
      >
        <p className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("基于 M4a bge-m3 稠密语义向量 + 中英文 BM25 同义词 + 节点健康度重排；Agent 可直接调 MCP 工具 homelab_ai_assets_recall 按需召回")}
        </p>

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
            value={opts.kind}
            onChange={(e) => setOpts((o) => ({ ...o, kind: e.target.value as "all" | "skill" | "mcp" }))}
            className="u5-input h-[34px] text-[length:var(--u5-fs-xs)]"
          >
            <option value="all">{tr("全部 (Skills + MCP)")}</option>
            <option value="skill">{tr("仅 Skills")}</option>
            <option value="mcp">{tr("仅 MCP")}</option>
          </select>
          <select
            value={opts.nodeId}
            onChange={(e) => setOpts((o) => ({ ...o, nodeId: e.target.value }))}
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
            value={opts.topK}
            onChange={(e) => setOpts((o) => ({ ...o, topK: Number(e.target.value) }))}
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

        <div className="flex flex-wrap items-center gap-1.5">
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("示例提示词：")}</span>
          {presetPrompts.map((sample) => (
            <button
              key={sample}
              type="button"
              onClick={() => {
                setPrompt(sample);
                void runRecall(sample, false);
              }}
              className="rounded-full border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/70 px-2.5 py-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)] transition-colors hover:border-[var(--u5-blue)]/50 hover:text-[var(--u5-ink)]"
            >
              {sample}
            </button>
          ))}
        </div>
      </InstrumentPanel>

      {error && (
        <div className="rounded-[var(--u5-r-xs)] bg-[var(--u5-bad-soft)] px-3.5 py-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">
          {error}
        </div>
      )}

      {busy && !result && <InstrumentSkeleton lines={4} minHeightClass="min-h-[160px]" />}

      {result && (
        <InstrumentPanel
          title={tr("召回排序与信号拆解")}
          tone={result.mode === "hybrid_bge_m3" ? "ok" : "warn"}
          badge={
            result.mode === "hybrid_bge_m3"
              ? tr("{0} 混合语义 + 重排", result.embedEndpoint || "bge-m3")
              : tr("词法 BM25 降级模式")
          }
          badgeTone={result.mode === "hybrid_bge_m3" ? "ok" : "warn"}
        >
          <div className="grid grid-cols-2 gap-2.5 sm:grid-cols-4">
            <KpiMetricTile
              label={tr("命中条目")}
              value={result.hits.length}
              unit={`Top ${opts.topK}`}
              tone={result.hits.length > 0 ? "blue" : "offline"}
            />
            <KpiMetricTile label={tr("候选库")} value={result.totalDocs} unit={tr("项资产")} />
            <KpiMetricTile
              label={tr("已向量化")}
              value={result.indexedVectors}
              tone={result.indexedVectors > 0 ? "ok" : "warn"}
            />
            <KpiMetricTile label={tr("召回延迟")} value={result.latencyMs} unit="ms" />
          </div>

          {(result.weakDescSkills?.length ?? 0) > 0 && (
            <div className="u5-mono rounded-[var(--u5-r-xs)] bg-[var(--u5-warn-soft)] px-3 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]">
              {tr("缺描述待补全")}: {result.weakDescSkills!.join(", ")}
            </div>
          )}

          {result.hits.length === 0 ? (
            <ActionEmptyState
              title={tr("未命中匹配资产")}
              detail={tr("请尝试更换提示词或切换范围。")}
              actionLabel={opts.kind !== "all" || opts.nodeId ? tr("恢复全网范围") : undefined}
              onAction={
                opts.kind !== "all" || opts.nodeId
                  ? () => setOpts({ kind: "all", nodeId: "", topK: opts.topK })
                  : undefined
              }
            />
          ) : (
            <div className="flex flex-col gap-2.5">
              {result.hits.map((hit) => (
                <RecallHitCard key={`${hit.kind}:${hit.name}`} hit={hit} />
              ))}
            </div>
          )}
        </InstrumentPanel>
      )}
    </div>
  );
}
