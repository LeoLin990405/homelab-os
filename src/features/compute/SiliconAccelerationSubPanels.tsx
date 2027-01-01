import {
  IconChevronDown,
  IconChevronRight,
  IconCircleCheck,
  IconCpu,
  IconShieldCheck,
  IconTriangleAlert,
} from "../../components/v5/KubaiIcons";
import { tr } from "../../i18n/index.ts";
import type { SiliconStatusResponse } from "../../engine/api/controlPlaneApi";

export function FeatureChip({ label, active }: { label: string; active?: boolean }) {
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

export function CpuMicroTierStrip({
  flashRerank,
  nucMicro,
}: {
  flashRerank: SiliconStatusResponse["flashCpuRerank"];
  nucMicro: SiliconStatusResponse["nucboxCpuMicro"];
}) {
  if (!flashRerank && !nucMicro) return null;
  return (
    <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
      <div className="flex flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("Flash 同机 CPU 精排 + 内存语义缓存 (:18120)")}
          </span>
          <span
            className={`u5-mono text-[11px] font-medium ${flashRerank?.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}
          >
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
            ? tr(
                "精排 {0} 次（最近 {1}ms）· 内存缓存 {2}/{3} 条（命中率 {4}%）",
                flashRerank.health.rerankCalls ?? 0,
                flashRerank.health.lastRerankMs ?? 0,
                flashRerank.health.cache.entries,
                flashRerank.health.cache.maxEntries,
                Math.round((flashRerank.health.cache.hitRate ?? 0) * 100),
              )
            : tr("贴近 Qdrant / LanceDB 同机精排，零跨网搬运与零 NVMe 写磨损")}
        </div>
      </div>

      <div className="flex flex-col gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3">
        <div className="flex items-center justify-between gap-2">
          <span className="text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
            {tr("NucBox 24×7 CPU 微模型 + RapidOCR (:18125)")}
          </span>
          <span
            className={`u5-mono text-[11px] font-medium ${nucMicro?.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-ink-3)]"}`}
          >
            {nucMicro?.online ? tr("在线 {0}ms", nucMicro.latencyMs ?? 0) : tr("离线")}
          </span>
        </div>
        <div className="flex flex-wrap gap-1.5">
          <FeatureChip label={nucMicro?.health?.defaultModel ?? "qwen2.5:0.5b"} active={Boolean(nucMicro?.health?.llmOnline)} />
          <FeatureChip label="RapidOCR ONNX CPU" active={Boolean(nucMicro?.online)} />
          <FeatureChip label={tr("0% 占 M5/M4a 显存")} active={Boolean(nucMicro?.online)} />
        </div>
        <div className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
          {nucMicro?.health?.stats
            ? tr(
                "微推理 {0} 次（{1} tok/s）· CPU OCR {2} 次（最近 {3}ms）",
                nucMicro.health.stats.llm_calls ?? 0,
                nucMicro.health.stats.last_llm_tps ?? 0,
                nucMicro.health.stats.ocr_calls ?? 0,
                nucMicro.health.stats.last_ocr_ms ?? 0,
              )
            : tr("Intel N100 13G 空闲内存承接日志分类、摘要与轻量印刷 OCR")}
        </div>
      </div>
    </div>
  );
}

export function FleetTuningMatrixCard({
  fleetTune,
  open,
  onToggle,
}: {
  fleetTune: SiliconStatusResponse["fleetTune"];
  open: boolean;
  onToggle: () => void;
}) {
  if (!fleetTune?.available || !fleetTune.nodes || fleetTune.nodes.length === 0) return null;
  return (
    <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3.5 py-2.5">
      <button
        type="button"
        onClick={onToggle}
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
        {open ? (
          <IconChevronDown size={14} className="text-[var(--u5-ink-3)]" />
        ) : (
          <IconChevronRight size={14} className="text-[var(--u5-ink-3)]" />
        )}
      </button>

      {open && (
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
              <div className="u5-mono truncate text-[11px] text-[var(--u5-ink-3)]">
                {n.online
                  ? `swap=${n.swappiness} · wb=${n.dirtyWritebackCs}cs${n.laptopMode && n.laptopMode > 0 ? ` · lap=${n.laptopMode}` : ""}${n.batteryThreshold ? ` · bat=${n.batteryThreshold}%` : ""}${n.rmemMax && n.rmemMax >= 8388608 ? ` · rmem=${Math.round(n.rmemMax / 1048576)}M` : ""}`
                  : tr("节点未在线")}
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export function VerificationLedgerCard({
  vf,
  open,
  onToggle,
}: {
  vf: SiliconStatusResponse["verification"];
  open: boolean;
  onToggle: () => void;
}) {
  if (!vf?.available) return null;
  return (
    <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3.5 py-2.5">
      <button
        type="button"
        onClick={onToggle}
        className="flex w-full flex-wrap items-center justify-between gap-2 text-left"
      >
        <div className="flex items-center gap-2">
          {vf.verdict === "PASS" ? (
            <IconShieldCheck size={15} className="text-[var(--u5-ok)]" />
          ) : (
            <IconTriangleAlert size={15} className="text-[var(--u5-warn)]" />
          )}
          <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
            {tr("形式化验证证明账本（Waves 1–18）")}
          </span>
          <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
            {tr("Z3 ×{0} · TLA+ TLC ×{1} · Quint ×{2} · Hypothesis 活码模糊", vf.z3Checks ?? 0, vf.tlcChecks ?? 0, vf.quintChecks ?? 0)}
          </span>
        </div>
        <div className="flex items-center gap-2">
          <span className="u5-mono text-[11px] text-[var(--u5-ink-3)]">
            {vf.totalMs ? `${(vf.totalMs / 1000).toFixed(1)}s` : ""}
          </span>
          {open ? (
            <IconChevronDown size={14} className="text-[var(--u5-ink-3)]" />
          ) : (
            <IconChevronRight size={14} className="text-[var(--u5-ink-3)]" />
          )}
        </div>
      </button>

      {open && vf.results && vf.results.length > 0 && (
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
  );
}
