import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";
import {
  IconChevronDown,
  IconChevronRight,
  IconCpu,
  IconFilm,
  IconRefresh,
  IconSearch,
} from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import {
  fetchSiliconStatus,
  searchMultimodalMedia,
  type MultimodalMediaHit,
  type SiliconStatusResponse,
} from "../../engine/api/controlPlaneApi";
import {
  CpuMicroTierStrip,
  FeatureChip,
  FleetTuningMatrixCard,
  VerificationLedgerCard,
} from "./SiliconAccelerationSubPanels";

function fmtSec(sec: number): string {
  const s = Math.max(0, Math.floor(sec));
  const m = Math.floor(s / 60);
  const rem = s % 60;
  return `${String(m).padStart(2, "0")}:${String(rem).padStart(2, "0")}`;
}

export function SiliconAccelerationPanel() {
  const [data, setData] = useState<SiliconStatusResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [verifying, setVerifying] = useState(false);
  const [query, setQuery] = useState("");
  const [searching, setSearching] = useState(false);
  const [hits, setHits] = useState<MultimodalMediaHit[] | null>(null);
  const [sections, setSections] = useState({ panel: true, fleet: true, vf: false });
  const hasDataRef = useRef(false);

  const load = useCallback(async (verify: boolean) => {
    if (verify) setVerifying(true);
    else if (!hasDataRef.current) setLoading(true);
    try {
      const res = await fetchSiliconStatus(verify);
      hasDataRef.current = true;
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
  }, []);

  useEffect(() => {
    void load(false);
  }, [load]);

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
  const tidal = data?.tidal;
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
    <section className="rounded-[var(--u5-r-md)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <button
          type="button"
          onClick={() => setSections((s) => ({ ...s, panel: !s.panel }))}
          className="flex items-center gap-2 text-left"
        >
          {sections.panel ? (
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

      {sections.panel && (
        <div className="mt-3.5 flex flex-col gap-3.5">
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            <div className="flex flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
              <div className="flex items-center justify-between gap-2">
                <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                  {tr("M5 Max · 40C Metal 4 + ANE + 双媒体引擎")}
                </span>
                <span
                  className={`u5-mono text-[11px] font-medium ${m5?.splashOnline || m5?.omlxOnline ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}
                >
                  {m5?.splashOnline && m5?.omlxOnline
                    ? tr("Splash + oMLX 在线")
                    : m5?.splashOnline
                      ? tr("Splash 在线")
                      : m5?.omlxOnline
                        ? tr("oMLX 在线")
                        : tr("离线")}
                </span>
              </div>
              <div className="flex flex-wrap gap-1.5">
                <FeatureChip label="Splash DFlash2 :11455" active={Boolean(m5?.splashOnline)} />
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

            <div className="flex flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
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
                <FeatureChip label={tr("/v1/align 时间轴")} active={Boolean(pool?.workers?.audio_aligner)} />
                <FeatureChip label={tr("OCR 0.8B 懒加载")} active={Boolean(pool?.workers?.ocr_decision)} />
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

            <div className="flex flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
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

            <div className="flex flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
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

          <CpuMicroTierStrip flashRerank={data?.flashCpuRerank} nucMicro={data?.nucboxCpuMicro} />
          <FleetTuningMatrixCard
            fleetTune={data?.fleetTune}
            open={sections.fleet}
            onToggle={() => setSections((s) => ({ ...s, fleet: !s.fleet }))}
          />
          <VerificationLedgerCard
            vf={vf}
            open={sections.vf}
            onToggle={() => setSections((s) => ({ ...s, vf: !s.vf }))}
          />
        </div>
      )}
    </section>
  );
}
