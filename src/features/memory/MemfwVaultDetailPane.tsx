import { tr } from "../../i18n/index.ts";
import { ActionEmptyState, InstrumentSkeleton } from "../../components/v5/UniFiPrimitives";
import {
  MobileDrawerClose,
  MobileDrawerDescription,
  MobileDrawerTitle,
  ModernTooltip,
} from "../../components/ui/RadixPrimitives";
import {
  humanizeMemoryLayer,
  humanizeMemoryPrivacy,
  humanizeMemoryTag,
  humanizeMemoryTier,
  humanizeMemoryTitle,
  summarizeCandidateBody,
} from "../../semantic/index.ts";
import type { MemfwLayer, MemfwMemoryDetail } from "./memfwApi";
import { LAYER_TOOLTIPS } from "./memfwUiHelpers";

export function MemfwVaultDetailPane({
  detail,
  loading,
  busyLayer,
  inDrawer = false,
  onLayerChange,
}: {
  detail: MemfwMemoryDetail | null;
  loading: boolean;
  busyLayer: boolean;
  inDrawer?: boolean;
  onLayerChange: (nextLayer: MemfwLayer) => void;
}) {
  if (loading) {
    return (
      <div className="flex flex-col gap-3">
        {inDrawer && (
          <>
            <MobileDrawerTitle className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">
              {tr("正在读取记忆详情…")}
            </MobileDrawerTitle>
            <MobileDrawerDescription className="sr-only">
              {tr("正在从权威记忆库加载完整正文")}
            </MobileDrawerDescription>
          </>
        )}
        <InstrumentSkeleton lines={5} minHeightClass="min-h-[260px]" />
      </div>
    );
  }
  if (!detail) {
    return (
      <div className="flex h-full min-h-[340px] items-center justify-center">
        <ActionEmptyState
          title={tr("尚未选择记忆条目")}
          detail={tr("在左侧选择一条记忆查看完整正文并管理层级")}
        />
      </div>
    );
  }

  const dTitle = humanizeMemoryTitle(detail.title);
  const dSummary = summarizeCandidateBody(detail.body || "");
  const metaLine = [
    dTitle.kindLabel,
    humanizeMemoryTier(detail.tier),
    humanizeMemoryPrivacy(detail.privacy),
  ].filter(Boolean);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-start justify-between gap-3 border-b border-[var(--u5-hairline)] pb-3.5">
        <div className="min-w-0 flex-1">
          {inDrawer ? (
            <MobileDrawerTitle
              title={dTitle.raw || detail.title}
              className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]"
            >
              {dTitle.displayTitle}
            </MobileDrawerTitle>
          ) : (
            <h2
              title={dTitle.raw || detail.title}
              className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]"
            >
              {dTitle.displayTitle}
            </h2>
          )}
          {inDrawer ? (
            <MobileDrawerDescription className="mt-1 flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {metaLine.length > 0 ? metaLine.join(" · ") : tr("长期记忆")}
            </MobileDrawerDescription>
          ) : (
            metaLine.length > 0 && (
              <div className="mt-1 flex flex-wrap items-center gap-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                <span>{metaLine.join(" · ")}</span>
              </div>
            )
          )}
        </div>

        {inDrawer && (
          <MobileDrawerClose asChild>
            <button
              type="button"
              className="u5-btn u5-btn-secondary h-[28px] shrink-0 px-2.5 text-[length:var(--u5-fs-xs)]"
            >
              {tr("关闭")}
            </button>
          </MobileDrawerClose>
        )}
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] px-3 py-2">
        <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("记忆层级")}</span>
        <div className="flex flex-wrap items-center gap-1.5">
          {(["current", "consolidated", "anchor"] as const).map((lv) => (
            <ModernTooltip key={lv} content={tr(LAYER_TOOLTIPS[lv])} side="top">
              <button
                type="button"
                disabled={busyLayer || detail.layer === lv}
                onClick={() => onLayerChange(lv)}
                className={`u5-tactile rounded-[var(--u5-r-xs)] px-2.5 py-1 text-[length:var(--u5-fs-xs)] font-medium transition-colors ${
                  detail.layer === lv
                    ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]"
                    : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {humanizeMemoryLayer(lv)}
              </button>
            </ModernTooltip>
          ))}
        </div>
      </div>

      {(detail.tags?.length ?? 0) > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {detail.tags!.map((tag) => (
            <span key={tag} title={tag} className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
              {humanizeMemoryTag(tag)}
            </span>
          ))}
        </div>
      )}

      {dSummary.bullets.length > 0 && (
        <div className="flex flex-col gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-canvas)] p-3.5 text-[length:var(--u5-fs-xs)]">
          <span className="font-semibold text-[var(--u5-ink)]">{tr("要点解读")}</span>
          {dSummary.bullets.map((b) => (
            <div key={`${b.label}-${b.text}`} className="flex gap-2 leading-relaxed">
              <span className="shrink-0 text-[var(--u5-ink-3)]">{b.label}：</span>
              <span className="text-[var(--u5-ink-2)]">{b.text}</span>
            </div>
          ))}
        </div>
      )}

      <div className="rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] p-3.5">
        <pre
          className={`${
            inDrawer ? "max-h-[46dvh]" : "max-h-[380px]"
          } u5-mono overflow-auto whitespace-pre-wrap break-words text-[length:var(--u5-fs-xs)] leading-relaxed text-[var(--u5-ink)]`}
        >
          {detail.body || tr("无正文内容")}
        </pre>
      </div>

      <details className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
        <summary className="cursor-pointer hover:text-[var(--u5-ink-2)]">{tr("查看技术编号与原始名称")}</summary>
        <div className="u5-mono mt-1.5 flex flex-col gap-1 break-all">
          <span>{tr("记忆编号：{0}", detail.id)}</span>
          {dTitle.raw && <span>{tr("原始名称：{0}", dTitle.raw)}</span>}
        </div>
      </details>
    </div>
  );
}
