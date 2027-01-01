import { Fragment, useMemo, useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { SpokeStorageTier } from "../../types/network";
import { resolveStorageRoleLabel } from "../../semantic/index.ts";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";
import { InstrumentPanel } from "../../components/v5/UniFiPrimitives";

function fmtGB(gb?: number): string {
  if (typeof gb !== "number" || gb < 0) return "—";
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${Math.round(gb)} GB`;
}

function tierStatusMeta(t: SpokeStorageTier): { label: string; dotCls: string; textCls: string; tip: string } {
  switch (t.state) {
    case "active_intake":
      return {
        label: tr("首选落盘"),
        dotCls: "bg-[var(--u5-ok)]",
        textCls: "text-[var(--u5-ink)] font-medium",
        tip: tr("新入库文件优先写入此存储层，直到占用率达到设定水位线"),
      };
    case "accepting":
      return {
        label: tr("承接溢出"),
        dotCls: "bg-[var(--u5-ink-3)]",
        textCls: "text-[var(--u5-ink-2)]",
        tip: tr("当更高优先级存储层达到水位线时，自动承接溢出归档文件"),
      };
    case "overflow":
      return {
        label: tr("已达水位"),
        dotCls: "bg-[var(--u5-warn)]",
        textCls: "text-[var(--u5-warn)] font-medium",
        tip: tr("当前已用占比达到或超过水位线（{0}%），新增归档将自动路由至下一级存储", t.waterlinePct),
      };
    case "readonly":
      return {
        label: tr("只读保护"),
        dotCls: "border border-[var(--u5-border-strong)] bg-transparent",
        textCls: "text-[var(--u5-ink-3)]",
        tip: tr("此层级仅用于冷备查阅，禁止自动写入覆盖历史归档"),
      };
    default:
      return {
        label: tr("休眠离线"),
        dotCls: "bg-[var(--u5-offline)]",
        textCls: "text-[var(--u5-ink-3)]",
        tip: tr("该存储节点当前未在线或处于按需休眠，无法接收写入"),
      };
  }
}

function explainRoles(roles?: string[]): string {
  if (!roles || roles.length === 0) return tr("未声明专用角色，按默认分级顺序承接归档");
  const desc = roles.map((raw) => {
    const r = raw.trim().toLowerCase();
    if (r === "hot" || r === "hot-file") return tr("热文件：高频读写 Markdown 笔记与活跃工作区");
    if (r === "ai-retrieval" || r === "vector" || r === "rag") return tr("AI 向量检索：存放 LanceDB / Qdrant 语义索引");
    if (r === "memfw" || r === "memory") return tr("长期记忆库：存放 memfw 权威记忆与关系账本");
    if (r === "qmd") return tr("统一知识库：存放全量 Obsidian 知识文档索引");
    if (r === "bulk-file") return tr("大文件仓：承接 PDF 原件、课程视频与安装包（不进全闪）");
    if (r === "cold-file" || r === "cold" || r === "archive") return tr("冷备归档：长期沉淀与大容量备份");
    if (r === "readonly") return tr("只读归档：仅允许读取查阅，防止误写");
    if (r === "scratch" || r === "temp" || r === "disposable") return tr("临时暂存：可随时重建的非核心数据与 ARM 测试区");
    return resolveStorageRoleLabel(raw);
  });
  return Array.from(new Set(desc)).join("; ");
}

type TierBandFilter = "all" | "hot" | "warm" | "cold";

function tierMatchesBand(tierNum: number, band: TierBandFilter): boolean {
  if (band === "all") return true;
  if (band === "hot") return tierNum <= 15;
  if (band === "warm") return tierNum > 15 && tierNum < 30;
  return tierNum >= 30;
}

export function StorageTierRegistryPanel({
  tiers,
  selectedNasProfile,
  selectedNasName,
  tierBandOverride,
  onClearLinkFilter,
  onSelectNasProfile,
  resolveTierHostProfile,
}: {
  tiers?: SpokeStorageTier[];
  selectedNasProfile?: string | null;
  selectedNasName?: string;
  tierBandOverride?: TierBandFilter | null;
  onClearLinkFilter?: () => void;
  onSelectNasProfile?: (profile: string) => void;
  resolveTierHostProfile?: (tier: SpokeStorageTier) => string | null;
}) {
  const [bandFilter, setBandFilter] = useState<TierBandFilter>("all");
  const [expandedTierId, setExpandedTierId] = useState<string | null>(null);

  const effectiveBand = tierBandOverride ?? bandFilter;

  const visibleTiers = useMemo(() => {
    if (!tiers) return [];
    return tiers.filter((t, idx) => {
      const tierNum = t.tier ?? (idx + 1) * 10;
      if (selectedNasProfile && resolveTierHostProfile) {
        const host = resolveTierHostProfile(t);
        if (host?.toLowerCase() !== selectedNasProfile.toLowerCase()) return false;
      }
      return tierMatchesBand(tierNum, effectiveBand);
    });
  }, [tiers, selectedNasProfile, resolveTierHostProfile, effectiveBand]);

  if (!tiers || tiers.length === 0) return null;

  const hasActiveLink = Boolean(selectedNasProfile || tierBandOverride);

  return (
    <InstrumentPanel
      title={tr("分级存储与溢出路线")}
      tone={tiers.some((t) => t.state === "overflow") ? "warn" : undefined}
      badge={
        hasActiveLink
          ? tr("已联动 {0}/{1} 级", visibleTiers.length, tiers.length)
          : tr("{0} 级注册", tiers.length)
      }
      actions={
        <div className="flex flex-wrap items-center gap-1 text-[length:var(--u5-fs-xs)]">
          {hasActiveLink && onClearLinkFilter && (
            <button
              type="button"
              onClick={() => {
                setBandFilter("all");
                onClearLinkFilter();
              }}
              className="mr-1 rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] px-2 py-0.5 text-[var(--u5-ink)] transition-colors hover:bg-[var(--u5-hover)]"
            >
              {selectedNasName ? tr("联动：{0} ×", selectedNasName) : tr("清除联动 ×")}
            </button>
          )}
          {(
            [
              ["all", tr("全部")],
              ["hot", tr("热层 T10")],
              ["warm", tr("温层 T20")],
              ["cold", tr("冷备/临时")],
            ] as const
          ).map(([id, label]) => {
            const active = effectiveBand === id;
            return (
              <button
                key={id}
                type="button"
                onClick={() => {
                  if (tierBandOverride && onClearLinkFilter) onClearLinkFilter();
                  setBandFilter(id);
                }}
                className={`rounded-[var(--u5-r-xs)] px-2 py-0.5 font-medium transition-colors ${
                  active
                    ? "bg-[var(--u5-selected)] text-[var(--u5-ink)]"
                    : "text-[var(--u5-ink-3)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                }`}
              >
                {label}
              </button>
            );
          })}
        </div>
      }
    >
      {visibleTiers.length === 0 ? (
        <div className="flex items-center justify-between gap-3 py-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          <span>{tr("当前联动筛选的节点暂未注册对应存储分级。")}</span>
          {onClearLinkFilter && (
            <button
              type="button"
              onClick={() => {
                setBandFilter("all");
                onClearLinkFilter();
              }}
              className="font-medium text-[var(--u5-ink)] hover:underline"
            >
              {tr("显示全部 {0} 级", tiers.length)}
            </button>
          )}
        </div>
      ) : (
        <div className="-mx-1 overflow-x-auto px-1">
          <table className="w-full border-collapse text-left text-[length:var(--u5-fs-xs)]">
            <thead>
              <tr className="border-b border-[var(--u5-hairline)] text-[var(--u5-ink-3)]">
                <th className="w-[62px] py-2 pr-3 font-medium">{tr("层级")}</th>
                <th className="py-2 pr-4 font-medium">{tr("存储卷与用途")}</th>
                <th className="hidden py-2 pr-4 font-medium lg:table-cell">{tr("挂载路径")}</th>
                <th className="w-[180px] py-2 pr-4 font-medium">{tr("容量占用")}</th>
                <th className="w-[92px] py-2 text-right font-medium">{tr("状态")}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--u5-hairline)]">
              {visibleTiers.map((t, idx) => {
                const st = tierStatusMeta(t);
                const pct = Math.max(0, Math.min(100, t.usedPct ?? 0));
                const waterline = Math.max(0, Math.min(100, t.waterlinePct ?? 85));
                const fillCls =
                  t.state === "overflow"
                    ? "bg-[var(--u5-warn)]"
                    : !t.online || t.state === "readonly"
                      ? "bg-[var(--u5-bar-3)]"
                      : "bg-[var(--u5-bar-1)]";
                const roleLabels = Array.from(new Set((t.roles ?? []).map(resolveStorageRoleLabel))).join(" / ");
                const isExpanded = expandedTierId === t.id;
                const hostProfile = resolveTierHostProfile ? resolveTierHostProfile(t) : null;
                const nextTier = tiers.find((cand) => (cand.tier ?? 999) > (t.tier ?? 0) && cand.writable);

                return (
                  <Fragment key={t.id}>
                    <tr
                      onClick={() => setExpandedTierId(isExpanded ? null : t.id)}
                      className={`cursor-pointer transition-colors duration-100 hover:bg-[var(--u5-hover)]/65 ${
                        isExpanded ? "bg-[var(--u5-subtle)]" : ""
                      }`}
                    >
                      <td className="u5-mono py-2.5 pr-3 align-middle font-medium text-[var(--u5-ink-2)]">
                        <span className="inline-flex items-center gap-1.5">
                          <span className="w-2.5 text-[11px] text-[var(--u5-ink-3)]" aria-hidden="true">
                            {isExpanded ? "▾" : "▸"}
                          </span>
                          <span>T{t.tier ?? (idx + 1) * 10}</span>
                        </span>
                      </td>

                      <td className="max-w-[320px] py-2.5 pr-4 align-middle">
                        <div className="truncate font-medium text-[var(--u5-ink)]" title={t.name || t.id}>
                          {t.name || t.id}
                        </div>
                        {roleLabels && (
                          <div className="mt-0.5 truncate text-[11px] text-[var(--u5-ink-3)]">{roleLabels}</div>
                        )}
                      </td>

                      <td className="u5-mono hidden max-w-[220px] truncate py-2.5 pr-4 align-middle text-[var(--u5-ink-3)] lg:table-cell">
                        {t.basePath || "—"}
                      </td>

                      <td className="py-2.5 pr-4 align-middle">
                        <div className="flex flex-col gap-1">
                          <div className="u5-mono flex items-baseline justify-between gap-2 text-[11px]">
                            <span
                              className={`font-medium ${
                                !t.online
                                  ? "text-[var(--u5-ink-3)]"
                                  : pct >= waterline
                                    ? "text-[var(--u5-warn)]"
                                    : "text-[var(--u5-ink)]"
                              }`}
                            >
                              {t.online ? `${Math.round(pct)}%` : "—"}
                            </span>
                            <span className="text-[var(--u5-ink-3)]">
                              {t.online ? tr("余 {0}", fmtGB(t.availGb)) : tr("休眠")}
                            </span>
                          </div>
                          <div
                            className="relative h-1 w-full overflow-hidden rounded-[2px] bg-[var(--u5-bar-track)]"
                            title={t.online ? tr("水位线 {0}%", waterline) : tr("暂未在线")}
                          >
                            <div
                              className={`h-full transition-[width] duration-300 ease-out ${fillCls}`}
                              style={{ width: `${t.online ? Math.max(pct, 1) : 0}%` }}
                            />
                            {t.online && waterline > 0 && waterline < 100 && (
                              <span
                                aria-hidden="true"
                                className="pointer-events-none absolute top-0 bottom-0 w-[1px] bg-[var(--u5-ink-3)]/65"
                                style={{ left: `${waterline}%` }}
                              />
                            )}
                          </div>
                        </div>
                      </td>

                      <td className="py-2.5 text-right align-middle whitespace-nowrap">
                        <ModernTooltip content={st.tip}>
                          <span className={`inline-flex cursor-help items-center justify-end gap-1.5 ${st.textCls}`}>
                            <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${st.dotCls}`} />
                            <span>{st.label}</span>
                          </span>
                        </ModernTooltip>
                      </td>
                    </tr>

                    {isExpanded && (
                      <tr className="bg-[var(--u5-subtle)]">
                        <td colSpan={5} className="px-4 py-3">
                          <div className="flex flex-wrap items-start justify-between gap-4 text-[length:var(--u5-fs-xs)]">
                            <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                              <div className="text-[var(--u5-ink-2)]">{explainRoles(t.roles)}</div>
                              <div className="u5-mono flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-[var(--u5-ink-3)]">
                                <span>{tr("路径")}: {t.basePath || "—"}</span>
                                <span>
                                  {tr("容量")}: {t.online ? `${fmtGB(t.usedGb)} / ${fmtGB(t.totalGb)}` : tr("离线")}
                                </span>
                                <span>{tr("水位线")}: {waterline}%</span>
                                <span>{t.writable ? tr("可读写") : tr("只读保护")}</span>
                                {nextTier && (
                                  <span>
                                    {tr("溢出流向")} → T{nextTier.tier} {nextTier.name || nextTier.id}
                                  </span>
                                )}
                              </div>
                            </div>
                            {hostProfile && onSelectNasProfile && (
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  onSelectNasProfile(hostProfile);
                                }}
                                className="u5-btn u5-btn-secondary h-[26px] shrink-0 px-2.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]"
                              >
                                {tr("联动定位宿主节点")} ↗
                              </button>
                            )}
                          </div>
                        </td>
                      </tr>
                    )}
                  </Fragment>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </InstrumentPanel>
  );
}
