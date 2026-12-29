import { tr } from "../../i18n/index.ts";
import type { SpokeStorageTier } from "../../types/network";
import { resolveStorageRoleLabel } from "../../semantic/index.ts";
import { ModernTooltip } from "../../components/ui/RadixPrimitives";

function fmtGB(gb?: number): string {
  if (typeof gb !== "number" || gb < 0) return "-";
  return gb >= 1024 ? `${(gb / 1024).toFixed(2)} TB` : `${gb} GB`;
}

function tierBadge(t: SpokeStorageTier): { label: string; cls: string; tip: string } {
  switch (t.state) {
    case "active_intake":
      return {
        label: tr("当前首选落盘"),
        cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]",
        tip: tr("新入库文件优先写入此存储层，直到占用率达到设定水位线"),
      };
    case "accepting":
      return {
        label: tr("待命承接溢出"),
        cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]",
        tip: tr("当更高优先级存储层达到水位线时，自动承接溢出归档文件"),
      };
    case "overflow":
      return {
        label: tr("已达水位 · 溢出"),
        cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]",
        tip: tr("当前已用占比达到或超过水位线（{0}%），新增归档将自动路由至下一级存储", t.waterlinePct),
      };
    case "readonly":
      return {
        label: tr("只读保护"),
        cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]",
        tip: tr("此层级仅用于冷备查阅，禁止自动写入覆盖历史归档"),
      };
    default:
      return {
        label: tr("离线"),
        cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]",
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
    return resolveStorageRoleLabel(raw);
  });
  return desc.join("；");
}

export function StorageTierRegistryPanel({ tiers }: { tiers?: SpokeStorageTier[] }) {
  if (!tiers || tiers.length === 0) return null;

  return (
    <section className="u5-precision-card u5-cq-pane flex flex-col gap-3.5">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-0.5">
          <span className="text-[length:var(--u5-fs-md)] font-semibold tracking-tight text-[var(--u5-ink)]">
            {tr("分级存储与溢出路线")}
          </span>
          <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {tr("按优先级与容量水位自动分流落盘，由 AI 按需调度归档，不做盲目定时同步")}
          </span>
        </div>
        <ModernTooltip content={tr("来源：动态存储注册表（storage-registry.json），统一定义热/温/冷层落盘顺序与溢出阈值")}>
          <span className="u5-badge cursor-help bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
            {tr("已纳管 {0} 级存储", tiers.length)}
          </span>
        </ModernTooltip>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
        {tiers.map((t, idx) => {
          const badge = tierBadge(t);
          const pct = Math.max(0, Math.min(100, t.usedPct ?? 0));
          const waterline = Math.max(0, Math.min(100, t.waterlinePct ?? 85));
          const barColor =
            t.state === "overflow"
              ? "bg-[var(--u5-warn)]"
              : t.state === "readonly" || !t.online
                ? "bg-[var(--u5-offline)]"
                : t.state === "active_intake"
                  ? "bg-[var(--u5-ok)]"
                  : "bg-[var(--u5-blue)]";
          const roleLabels = (t.roles ?? []).map(resolveStorageRoleLabel).join(" · ");
          return (
            <div
              key={t.id}
              className="flex flex-col justify-between gap-2.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 p-3.5 text-[length:var(--u5-fs-xs)]"
            >
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5">
                    <ModernTooltip content={tr("分级优先级第 {0} 顺位：优先于更低顺位层级承接对应角色的数据", idx + 1)}>
                      <span className="u5-badge cursor-help bg-[var(--u5-selected)] text-[var(--u5-blue)]">
                        {tr("第 {0} 级", idx + 1)}
                      </span>
                    </ModernTooltip>
                    <span className="truncate font-semibold text-[var(--u5-ink)]">{t.name || t.id}</span>
                  </div>
                  {roleLabels && (
                    <ModernTooltip content={explainRoles(t.roles)}>
                      <div className="mt-1 cursor-help truncate text-[var(--u5-ink-3)]">{roleLabels}</div>
                    </ModernTooltip>
                  )}
                </div>
                <ModernTooltip content={badge.tip}>
                  <span className={`u5-badge shrink-0 cursor-help whitespace-nowrap ${badge.cls}`}>
                    {badge.label}
                  </span>
                </ModernTooltip>
              </div>

              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between u5-mono text-[var(--u5-ink-2)]">
                  <ModernTooltip
                    content={
                      t.online
                        ? tr("当前已用 {0}%，安全水位线 {1}%；超出水位线后将触发自动下沉溢出", pct, waterline)
                        : tr("节点离线或处于休眠态，暂不采集实时余量")
                    }
                  >
                    <span className="cursor-help">
                      {t.online ? tr("已用 {0}% · 水位线 {1}%", pct, waterline) : tr("暂未在线")}
                    </span>
                  </ModernTooltip>
                  <span>{t.online ? tr("剩余 {0}", fmtGB(t.availGb)) : "—"}</span>
                </div>
                <div className="relative h-1.5 w-full overflow-hidden rounded-full bg-[var(--u5-hairline)]">
                  <div
                    className={`h-full rounded-full transition-[width] duration-300 ease-out ${barColor}`}
                    style={{ width: `${pct}%` }}
                  />
                  {t.online && waterline > 0 && waterline < 100 && (
                    <span
                      aria-hidden="true"
                      className="pointer-events-none absolute top-0 bottom-0 w-[1.5px] bg-[var(--u5-ink-3)]/55"
                      style={{ left: `${waterline}%` }}
                    />
                  )}
                </div>
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}
