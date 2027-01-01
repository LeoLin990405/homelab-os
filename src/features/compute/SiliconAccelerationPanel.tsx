import { useCallback, useEffect, useState } from "react";
import { toast } from "sonner";
import {
  IconChevronDown,
  IconChevronRight,
  IconCircleCheck,
  IconCpu,
  IconFilm,
  IconRefresh,
  IconSearch,
  IconShieldCheck,
  IconTriangleAlert,
} from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import {
  fetchSiliconStatus,
  searchMultimodalMedia,
  type MultimodalMediaHit,
  type SiliconStatusResponse,
} from "../../engine/api/controlPlaneApi";

function fmtSec(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  const m = Math.floor(s / 60);
  const rem = s % 60;
  return `${String(m).padStart(2, "0")}:${String(rem).padStart(2, "0")}`;
}

function FeatureChip({ label, active }: { label: string; active?: boolean }) {
  return (
    <span
      className={`u5-mono rounded border px-1.5 py-0.5 text-[11px] ${
        active
          ? "border-[color-mix(in_srgb,var(--u5-ok)_35%,transparent)] bg-[color-mix(in_srgb,var(--u5-ok)_10%,transparent)] text-[var(--u5-ok)]"
          : "border-[var(--u5-hairline)] bg-[var(--u5-canvas)] text-[var(--u5-ink-3)]"
      }`}
    >
      {label}
    </span>
  );
}

export function SiliconAccelerationPanel() {
  const [data, setData] = useState<SiliconStatusResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [verifying, setVerifying] = useState(false);
  const [query, setQuery] = useState("");
  const [searching, setSearching] = useState(false);
  const [hits, setHits] = useState<MultimodalMediaHit[] | null>(null);
  const [vfOpen, setVfOpen] = useState(false);
  const [fleetOpen, setFleetOpen] = useState(true);
  const [panelOpen, setPanelOpen] = useState(true);

  const load = useCallback(async (verify: boolean) => {
    if (verify) setVerifying(true);
    else setLoading((p) => (data ? p : true));
    try {
      const res = await fetchSiliconStatus(verify);
      setData(res);
      if (verify) {
        const fps = res.nucbox?.health?.stats?.last_selftest?.bestFps1080p;
        toast.success(
          fps
            ? tr("全网硅片实测完成 · NucBox QSV/VAAPI {0} fps (1080p)", fps)
            : tr("全网硅片状态实测已更新"),
        );
      }
    } catch (err) {
      if (verify) toast.error(err instanceof Error ? err.message : tr("硅片实测失败"));
    } finally {
      setLoading(false);
      setVerifying(false);
    }
  }, [data]);

  useEffect(() => {
    void load(false);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const handleSearch = async (e: React.FormEvent) => {
    e.preventDefault();
    const q = query.trim();
    if (!q) return;
    setSearching(true);
    try {
      const res = await searchMultimodalMedia(q, 10);
      setHits(res.hits ?? []);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : tr("多模态检索失败"));
    } finally {
      setSearching(false);
    }
  };

  const m5 = data?.m5;
  const m4a = data?.m4a;
  const nuc = data?.nucbox;
  const flashQsv = data?.flashQsv;
  const ha500Qsv = data?.ha500Qsv;
  const a1706Qsv = data?.a1706Qsv;
  const flashRerank = data?.flashCpuRerank;
  const nucMicro = data?.nucboxCpuMicro;
  const tidal = data?.tidal;
  const fleetTune = data?.fleetTune;
  const mediaIdx = data?.mediaIndex?.index;
  const vf = data?.verification;
  const pool = m4a?.health?.silicon_pool;
  const poolPct = pool && pool.hardCeilingMb > 0 ? Math.min(100, Math.round((pool.totalCommittedMb / pool.hardCeilingMb) * 100)) : 0;
  const nucBest = nuc?.health?.stats?.last_selftest;
  const flashBest = flashQsv?.health?.stats?.last_selftest;
  const ha500Best = ha500Qsv?.health?.stats?.last_selftest;
  const a1706Best = a1706Qsv?.health?.stats?.last_selftest;
  const totalQsvFps = Math.round(
    (flashBest?.bestFps1080p ?? 0) +
      (a1706Best?.bestFps1080p ?? 0) +
      (ha500Best?.bestFps1080p ?? 0) +
      (nucBest?.bestFps1080p ?? 0),
  );
  const onlineQsvCount = [flashQsv, a1706Qsv, ha500Qsv, nuc].filter((x) => x?.online).length;

  return (
    <section className="rounded-xl border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setPanelOpen((v) => !v)}
          className="flex items-center gap-2 text-left"
        >
          {panelOpen ? (
            <IconChevronDown size={15} className="text-[var(--u5-ink-3)]" />
          ) : (
            <IconChevronRight size={15} className="text-[var(--u5-ink-3)]" />
          )}
          <IconCpu size={15} className="text-[var(--u5-ink-2)]" />
          <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">
            {tr("全网硅片加速与多模态媒体管线")}
          </span>
          {vf?.available && (
            <span
              className={`u5-mono rounded-full px-2 py-0.5 text-[11px] font-medium ${
                vf.verdict === "PASS"
                  ? "bg-[color-mix(in_srgb,var(--u5-ok)_12%,transparent)] text-[var(--u5-ok)]"
                  : "bg-[color-mix(in_srgb,var(--u5-warn)_14%,transparent)] text-[var(--u5-warn)]"
              }`}
            >
              {vf.verdict === "PASS"
                ? tr("形式化验证 PASS · {0} 证 / {1} 见证", vf.passed ?? 0, vf.witnesses ?? 0)
                : tr("形式化验证 {0}", vf.verdict ?? "—")}
            </span>
          )}
        </button>

        <div className="flex items-center gap-2">
          <button
            type="button"
            disabled={verifying || loading}
            onClick={() => void load(true)}
            className="u5-btn u5-btn-secondary"
          >
            <IconRefresh size={13} className={verifying ? "animate-spin" : ""} />
            <span>{verifying ? tr("硬件实测中…") : tr("实测全网硅片")}</span>
          </button>
        </div>
      </div>

      {panelOpen && (
        <div className="mt-3.5 flex flex-col gap-3.5">
          {/* 4-Node Silicon Grid */}
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            {/* 1. M5 Max */}
            <div className="flex flex-col gap-2 rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {tr("M5 Max · 40C Metal 4 + ANE + 双媒体引擎")}
                </span>
                <span className={`u5-mono text-[11px] font-medium ${m5?.omlxOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
                  {m5?.omlxOnline ? tr("oMLX 在线") : tr("离线")}
                </span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                <FeatureChip label={`Hot RAM Cache ${m5?.hotCacheMax ?? "0"}`} active={Boolean(m5?.hotCacheMax && m5.hotCacheMax !== "0")} />
                <FeatureChip label="TurboQuant KV" active={m5?.turboquant} />
                <FeatureChip label="ANE Compile" active={m5?.aneCompile} />
                <FeatureChip label="Chunked Prefill" active={m5?.chunkedPrefill} />
                <FeatureChip label="MTP / DFlash2" active={Boolean(m5?.mtpEnabled || m5?.dflashEnabled)} />
                <FeatureChip label="VideoToolbox HW" active={m5?.videoToolbox} />
              </div>
              <div className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
                {tr("并发槽位 {0} · 模型 {1} 个 · KV {2}", m5?.maxConcurrent ?? 1, m5?.models?.length ?? 0, m5?.kvFormat ?? "int8")}
              </div>
            </div>

            {/* 2. M4a Small-Model Hub */}
            <div className="flex flex-col gap-2 rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {tr("M4a · 24×7 轻量感知与内存门控池")}
                </span>
                <span className={`u5-mono text-[11px] font-medium ${m4a?.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
                  {m4a?.online ? tr("在线 {0}ms", m4a.latencyMs ?? 0) : tr("离线")}
                </span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                <FeatureChip label="Qwen3-ASR 1.7B" active={m4a?.online} />
                <FeatureChip label="Fun-ASR-Nano-2512" active={m4a?.online} />
                <FeatureChip label="Apple ANE Vision" active={m4a?.online} />
                <FeatureChip label="/v1/align 时间轴" active={Boolean(pool?.workers?.audio_aligner)} />
                <FeatureChip label="OCR 0.8B 懒加载" active={Boolean(pool?.workers?.ocr_decision)} />
              </div>
              {pool && (
                <div className="flex flex-col gap-1">
                  <div className="u5-mono flex items-center justify-between text-[11px] text-[var(--u5-ink-3)]">
                    <span>{tr("预算承诺 {0} / {1} GB（冷池余量 {2} GB）", (pool.totalCommittedMb / 1024).toFixed(1), (pool.hardCeilingMb / 1024).toFixed(1), ((pool.coldBudgetMb - pool.coldUsedMb) / 1024).toFixed(1))}</span>
                    <span>{poolPct}%</span>
                  </div>
                  <div className="h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-hairline)]">
                    <div className="h-full rounded-full bg-[var(--u5-blue)] transition-all" style={{ width: `${poolPct}%` }} />
                  </div>
                </div>
              )}
            </div>

            {/* 3. 4-Node Intel QSV / VAAPI Hardware Media Cluster */}
            <div className="flex flex-col gap-2 rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {tr("四节点 Intel QSV / VAAPI 硬件集群 ({0}/4)", onlineQsvCount)}
                </span>
                <span className={`u5-mono text-[11px] font-medium ${onlineQsvCount > 0 ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"}`}>
                  {totalQsvFps > 0 ? tr("常驻 {0} fps · 弹性峰值 ~1,697 fps", totalQsvFps) : tr("离线")}
                </span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                <FeatureChip label={`Flash UHD630${flashBest?.bestFps1080p ? ` ${flashBest.bestFps1080p}fps` : ""}`} active={Boolean(flashQsv?.online)} />
                <FeatureChip label={`A1706 Iris650${a1706Best?.bestFps1080p ? ` ${a1706Best.bestFps1080p}fps` : ""}`} active={Boolean(a1706Qsv?.online)} />
                <FeatureChip label={`HA500 N5105${ha500Best?.bestFps1080p ? ` ${ha500Best.bestFps1080p}fps` : ""}`} active={Boolean(ha500Qsv?.online)} />
                <FeatureChip label={`NucBox N100${nucBest?.bestFps1080p ? ` ${nucBest.bestFps1080p}fps` : ""}`} active={Boolean(nuc?.online)} />
              </div>
              <div className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
                {tidal?.available && tidal.decision
                  ? tr("潮汐夜间调度：{0}（{1} · 温度 {2}°C）", tidal.decision.action, tidal.decision.reason, tidal.vitals?.temp_c ?? "—")
                  : tr("Flash /vol1 零拷贝 + HA500 内存盘护盘 + A1706 静音单槽 + NucBox AV1/HEVC")}
              </div>
            </div>

            {/* 4. Cross-Node Multimodal Media Search */}
            <div className="flex flex-col gap-2 rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="inline-flex items-center gap-1.5 text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  <IconFilm size={14} className="text-[var(--u5-ink-2)]" />
                  <span>{tr("跨机多模态素材检索（Flash NVMe 镜像）")}</span>
                </span>
                <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
                  {tr("{0} 素材 · {1} 片段", mediaIdx?.assetCount ?? 0, mediaIdx?.segmentCount ?? 0)}
                </span>
              </div>
              <form onSubmit={(e) => void handleSearch(e)} className="flex items-center gap-2">
                <div className="u5-search u5-search-raised min-w-0 flex-1">
                  <IconSearch size={13} className="shrink-0 text-[var(--u5-ink-3)]" />
                  <input
                    value={query}
                    onChange={(e) => setQuery(e.target.value)}
                    placeholder={tr("一句话搜本地音视频，如“英特尔核显”")}
                    aria-label={tr("检索本地多模态素材")}
                  />
                </div>
                <button type="submit" disabled={searching || !query.trim()} className="u5-btn u5-btn-primary shrink-0">
                  {searching ? tr("检索中…") : tr("搜素材")}
                </button>
              </form>
              {hits !== null && (
                <div className="flex max-h-36 flex-col gap-1 overflow-y-auto pt-1">
                  {hits.length === 0 ? (
                    <span className="text-[11px] text-[var(--u5-ink-3)]">{tr("未命中已索引片段")}</span>
                  ) : (
                    hits.map((h, i) => (
                      <div key={`${h.path}:${h.startSec}:${i}`} className="rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-1.5 text-[11px]">
                        <div className="u5-mono flex items-center justify-between gap-2 text-[var(--u5-ink-2)]">
                          <span className="truncate font-medium text-[var(--u5-ink)]">{h.path.split("/").pop()}</span>
                          <span className="shrink-0 text-[var(--u5-blue)]">
                            {fmtSec(h.startSec)} – {fmtSec(h.endSec)}
                          </span>
                        </div>
                        <div className="mt-0.5 line-clamp-2 text-[var(--u5-ink-2)]">{h.text}</div>
                      </div>
                    ))
                  )}
                </div>
              )}
            </div>
          </div>

          {/* CPU Micro-Model & Distributed Memory Tier Strip */}
          {(flashRerank || nucMicro) && (
            <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
              <div className="flex flex-col gap-2 rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                    {tr("Flash 同机 CPU 精排 + 内存语义缓存 (:18120)")}
                  </span>
                  <span className={`u5-mono text-[11px] font-medium ${flashRerank?.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
                    {flashRerank?.online ? tr("在线 {0}ms", flashRerank.latencyMs ?? 0) : tr("离线")}
                  </span>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  <FeatureChip label="bge-reranker-v2-m3 Q8" active={Boolean(flashRerank?.health?.backendOnline)} />
                  <FeatureChip label="llama.cpp AVX2 4t" active={Boolean(flashRerank?.health?.backendOnline)} />
                  <FeatureChip label="512MB RAM LRU Cache" active={Boolean(flashRerank?.online)} />
                </div>
                <div className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
                  {flashRerank?.health?.cache
                    ? tr("精排 {0} 次（最近 {1}ms）· 内存缓存 {2}/{3} 条（命中率 {4}%）", flashRerank.health.rerankCalls ?? 0, flashRerank.health.lastRerankMs ?? 0, flashRerank.health.cache.entries, flashRerank.health.cache.maxEntries, Math.round((flashRerank.health.cache.hitRate ?? 0) * 100))
                    : tr("贴近 Qdrant / LanceDB 同机精排，零跨网搬运与零 NVMe 写磨损")}
                </div>
              </div>

              <div className="flex flex-col gap-2 rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                    {tr("NucBox 24×7 CPU 微模型 + RapidOCR (:18125)")}
                  </span>
                  <span className={`u5-mono text-[11px] font-medium ${nucMicro?.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}>
                    {nucMicro?.online ? tr("在线 {0}ms", nucMicro.latencyMs ?? 0) : tr("离线")}
                  </span>
                </div>
                <div className="flex flex-wrap gap-1.5">
                  <FeatureChip label={nucMicro?.health?.defaultModel ?? "qwen2.5:0.5b"} active={Boolean(nucMicro?.health?.llmOnline)} />
                  <FeatureChip label="RapidOCR ONNX CPU" active={Boolean(nucMicro?.online)} />
                  <FeatureChip label="0% 占 M5/M4a 显存" active={Boolean(nucMicro?.online)} />
                </div>
                <div className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
                  {nucMicro?.health?.stats
                    ? tr("微推理 {0} 次（{1} tok/s）· CPU OCR {2} 次（最近 {3}ms）", nucMicro.health.stats.llm_calls ?? 0, nucMicro.health.stats.last_llm_tps ?? 0, nucMicro.health.stats.ocr_calls ?? 0, nucMicro.health.stats.last_ocr_ms ?? 0)
                    : tr("Intel N100 13G 空闲内存承接日志分类、摘要与轻量印刷 OCR")}
                </div>
              </div>
            </div>
          )}

          {/* Fleet Hardware & NAS Storage Tuning Compliance Matrix */}
          {fleetTune?.available && fleetTune.nodes && fleetTune.nodes.length > 0 && (
            <div className="rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3.5 py-2.5">
              <button
                type="button"
                onClick={() => setFleetOpen((v) => !v)}
                className="flex w-full flex-wrap items-center justify-between gap-2 text-left"
              >
                <div className="flex items-center gap-2">
                  <IconCpu size={14} className="text-[var(--u5-ink-2)]" />
                  <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                    {tr("全网 NAS / 边缘 / 软路由 / AP 硬件调优合规矩阵")}
                  </span>
                  <span className="u5-mono rounded-full bg-[color-mix(in_srgb,var(--u5-ok)_12%,transparent)] px-2 py-0.5 text-[11px] font-medium text-[var(--u5-ok)]">
                    {tr("{0}/{1} 合规在线", fleetTune.compliantCount ?? 0, fleetTune.totalCount ?? 0)}
                  </span>
                </div>
                {fleetOpen ? (
                  <IconChevronDown size={14} className="text-[var(--u5-ink-3)]" />
                ) : (
                  <IconChevronRight size={14} className="text-[var(--u5-ink-3)]" />
                )}
              </button>

              {fleetOpen && (
                <div className="mt-2.5 grid grid-cols-1 gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5 sm:grid-cols-2 lg:grid-cols-3">
                  {fleetTune.nodes.map((n) => (
                    <div
                      key={n.nodeId}
                      className="flex flex-col gap-0.5 rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-1.5 text-[11px]"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span className="u5-mono font-semibold text-[var(--u5-ink)]">
                          {n.nodeId}
                          <span className="ml-1.5 font-normal text-[var(--u5-ink-3)]">{n.role}</span>
                        </span>
                        <span className={`u5-mono font-medium ${n.online && n.compliant ? "text-[var(--u5-ok)]" : "text-[var(--u5-warn)]"}`}>
                          {!n.online ? tr("离线") : n.compliant ? tr("合规") : tr("待优化")}
                        </span>
                      </div>
                      <div className="u5-mono truncate text-[10px] text-[var(--u5-ink-3)]">
                        {n.online
                          ? `swap=${n.swappiness} · wb=${n.dirtyWritebackCs}cs${n.laptopMode && n.laptopMode > 0 ? ` · lap=${n.laptopMode}` : ""}${n.batteryThreshold ? ` · bat=${n.batteryThreshold}%` : ""}${n.rmemMax && n.rmemMax >= 8388608 ? ` · rmem=${Math.round(n.rmemMax / 1048576)}M` : ""}`
                          : tr("节点未在线")}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}

          {/* Formal Verification Wave 1-12 Collapsible Strip */}
          {vf?.available && (
            <div className="rounded-lg border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3.5 py-2.5">
              <button
                type="button"
                onClick={() => setVfOpen((v) => !v)}
                className="flex w-full flex-wrap items-center justify-between gap-2 text-left"
              >
                <div className="flex items-center gap-2">
                  {vf.verdict === "PASS" ? (
                    <IconShieldCheck size={15} className="text-[var(--u5-ok)]" />
                  ) : (
                    <IconTriangleAlert size={15} className="text-[var(--u5-warn)]" />
                  )}
                  <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                    {tr("形式化验证证明账本（Waves 1–12）")}
                  </span>
                  <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
                    {tr("Z3 ×{0} · TLA+ TLC ×{1} · Quint ×{2} · Hypothesis 活码模糊", vf.z3Checks ?? 0, vf.tlcChecks ?? 0, vf.quintChecks ?? 0)}
                  </span>
                </div>
                <div className="flex items-center gap-2">
                  <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
                    {vf.totalMs ? `${(vf.totalMs / 1000).toFixed(1)}s` : ""}
                  </span>
                  {vfOpen ? (
                    <IconChevronDown size={14} className="text-[var(--u5-ink-3)]" />
                  ) : (
                    <IconChevronRight size={14} className="text-[var(--u5-ink-3)]" />
                  )}
                </div>
              </button>

              {vfOpen && vf.results && vf.results.length > 0 && (
                <div className="mt-2.5 grid grid-cols-1 gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5 sm:grid-cols-2 lg:grid-cols-3">
                  {vf.results.map((r, idx) => (
                    <div
                      key={`${r.kind}:${r.target}:${idx}`}
                      className="flex items-center justify-between gap-2 rounded border border-[var(--u5-hairline)] bg-[var(--u5-surface)] px-2.5 py-1 text-[11px]"
                    >
                      <span className="u5-mono truncate text-[var(--u5-ink-2)]" title={`${r.kind} ${r.target}`}>
                        {r.target}
                      </span>
                      <span
                        className={`u5-mono inline-flex shrink-0 items-center gap-1 font-medium ${
                          r.status === "PASS"
                            ? "text-[var(--u5-ok)]"
                            : r.status === "WITN"
                              ? "text-[var(--u5-blue)]"
                              : "text-[var(--u5-bad)]"
                        }`}
                      >
                        {r.status === "PASS" && <IconCircleCheck size={11} />}
                        {r.status}
                      </span>
                    </div>
                  ))}
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </section>
  );
}
