import { useState, type ReactNode } from "react";
import { tr } from "../../i18n/index.ts";
import { ActionEmptyState, InstrumentPanel } from "../../components/v5/UniFiPrimitives";
import type {
  AIAssetsNodeSnapshot,
  AISkillCatalogRow,
} from "../../engine/api/controlPlaneApi";
import {
  SKILL_CLIENT_LIST,
  skillStatusBadge,
  type AssetsActionExecutor,
} from "./aiAssetsShared";

function FragmentRow({ children }: { children: ReactNode }) {
  return <>{children}</>;
}

export function AIAssetsSkillsTab({
  rows,
  visibleNodes,
  baselineId,
  busyKey,
  onExecAction,
  onResetFilters,
}: {
  rows: AISkillCatalogRow[];
  visibleNodes: AIAssetsNodeSnapshot[];
  baselineId: string;
  busyKey: string;
  onExecAction: AssetsActionExecutor;
  onResetFilters?: () => void;
}) {
  const [expandedName, setExpandedName] = useState<string>("");

  return (
    <InstrumentPanel
      title={tr("Skills 全网一致性矩阵")}
      subtitle={tr("对比基准真源指纹，支持单节点推送与客户端软链启停")}
      badge={`${rows.length}`}
      badgeTone="blue"
    >
      {rows.length === 0 ? (
        <ActionEmptyState
          title={tr("当前筛选条件下没有匹配的 Skill")}
          detail={tr("可以清空搜索词或取消「仅看异常/差异」查看全网全部 Skills。")}
          actionLabel={onResetFilters ? tr("重置筛选") : undefined}
          onAction={onResetFilters}
        />
      ) : (
        <div className="overflow-x-auto rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)]">
          <table className="w-full border-collapse text-left">
            <thead>
              <tr className="border-b border-[var(--u5-hairline)] bg-[var(--u5-subtle)] text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                <th className="px-4 py-2.5 font-medium">{tr("Skill 名称与说明")}</th>
                <th className="px-3 py-2.5 font-medium">{tr("M5 基准指纹")}</th>
                {visibleNodes.map((n) => (
                  <th key={n.nodeId} className="u5-mono px-3 py-2.5 font-medium">
                    {n.nodeId.toUpperCase()}
                  </th>
                ))}
                <th className="px-4 py-2.5 text-right font-medium">{tr("操作")}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--u5-hairline)]">
              {rows.map((row) => {
                const isOpen = expandedName === row.name;
                return (
                  <FragmentRow key={row.name}>
                    <tr className="hover:bg-[var(--u5-subtle)]/50">
                      <td className="px-4 py-3">
                        <div className="flex flex-col gap-0.5">
                          <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                            {row.name}
                          </span>
                          {row.description && (
                            <span className="max-w-[360px] truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                              {row.description}
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="px-3 py-3">
                        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                          {row.baselineSha256 ? row.baselineSha256.slice(0, 8) : "—"}
                        </span>
                      </td>
                      {visibleNodes.map((n) => {
                        const st = row.nodes[n.nodeId];
                        const badge = skillStatusBadge(st?.status || "missing");
                        return (
                          <td key={n.nodeId} className="px-3 py-3">
                            <div className="flex flex-col gap-0.5">
                              <span className={`u5-badge w-fit ${badge.cls}`}>{badge.label}</span>
                              {st && st.clients.length > 0 && (
                                <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                                  {st.clients.join("/")}
                                </span>
                              )}
                            </div>
                          </td>
                        );
                      })}
                      <td className="px-4 py-3 text-right">
                        <button
                          type="button"
                          onClick={() => setExpandedName(isOpen ? "" : row.name)}
                          className="u5-btn u5-btn-secondary h-[26px] text-[length:var(--u5-fs-xs)]"
                        >
                          {isOpen ? tr("收起") : tr("同步 / 挂载")}
                        </button>
                      </td>
                    </tr>

                    {isOpen && (
                      <tr className="bg-[var(--u5-subtle)]/70">
                        <td colSpan={visibleNodes.length + 3} className="px-4 py-4">
                          <div className="grid grid-cols-1 gap-3 md:grid-cols-2 lg:grid-cols-3">
                            {visibleNodes.map((n) => {
                              const st = row.nodes[n.nodeId];
                              const canSync =
                                Boolean(row.baselineSha256) &&
                                n.nodeId !== baselineId &&
                                n.os !== "windows";
                              return (
                                <div
                                  key={n.nodeId}
                                  className="flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3"
                                >
                                  <div className="flex items-center justify-between gap-2">
                                    <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                                      {n.hostName}
                                    </span>
                                    {canSync && (
                                      <button
                                        type="button"
                                        disabled={busyKey !== ""}
                                        onClick={() =>
                                          void onExecAction(
                                            `sync_skill:${n.nodeId}:${row.name}`,
                                            {
                                              action: "sync_skill",
                                              targetHost: n.nodeId,
                                              name: row.name,
                                              clients: ["gemini", "claude", "codex"],
                                            },
                                            tr("已从 M5 同步 Skill {0} 到 {1}", row.name, n.hostName),
                                          )
                                        }
                                        className="u5-btn u5-btn-primary h-[24px] px-2.5 text-[length:var(--u5-fs-xs)]"
                                      >
                                        {busyKey === `sync_skill:${n.nodeId}:${row.name}`
                                          ? tr("同步中…")
                                          : tr("从 M5 同步")}
                                      </button>
                                    )}
                                  </div>

                                  <div className="flex flex-wrap gap-1.5">
                                    {SKILL_CLIENT_LIST.map((cl) => {
                                      const active = Boolean(st?.clients.includes(cl.id));
                                      const k = `tsk:${n.nodeId}:${cl.id}:${row.name}`;
                                      const canToggle = Boolean(st?.canonical) && n.os !== "windows";
                                      return (
                                        <button
                                          key={cl.id}
                                          type="button"
                                          disabled={!canToggle || busyKey !== ""}
                                          onClick={() =>
                                            void onExecAction(
                                              k,
                                              {
                                                action: "toggle_skill",
                                                host: n.nodeId,
                                                client: cl.id,
                                                name: row.name,
                                                enabled: !active,
                                              },
                                              tr(
                                                "已在 {0} ({1}) {2} Skill {3}",
                                                n.nodeId,
                                                cl.label,
                                                !active ? tr("挂载") : tr("卸载软链"),
                                                row.name,
                                              ),
                                            )
                                          }
                                          className={`u5-tactile rounded-[var(--u5-r-xs)] border px-2 py-1 text-[length:var(--u5-fs-xs)] ${
                                            active
                                              ? "border-[var(--u5-ok)] bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                                              : "border-[var(--u5-hairline)] bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                                          } ${!canToggle ? "opacity-50" : ""}`}
                                        >
                                          {active ? "✓ " : "+ "}
                                          {cl.label}
                                        </button>
                                      );
                                    })}
                                  </div>
                                </div>
                              );
                            })}
                          </div>
                        </td>
                      </tr>
                    )}
                  </FragmentRow>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </InstrumentPanel>
  );
}
