import { useState, type ReactNode } from "react";
import { tr } from "../../i18n/index.ts";
import { ActionEmptyState, InstrumentPanel } from "../../components/v5/UniFiPrimitives";
import type {
  AIAssetsNodeSnapshot,
  AIMCPCatalogRow,
  ModelLaneLiveStatus,
} from "../../engine/api/controlPlaneApi";
import {
  CLIENT_LABELS,
  MCP_COMPUTE_LANES,
  SYNC_MCP_CLIENT_OPTIONS,
  type AssetsActionExecutor,
} from "./aiAssetsShared";

function FragmentRow({ children }: { children: ReactNode }) {
  return <>{children}</>;
}

export function AIAssetsMcpTab({
  rows,
  visibleNodes,
  laneMap,
  busyKey,
  onExecAction,
  onOpenModels,
  onResetFilters,
}: {
  rows: AIMCPCatalogRow[];
  visibleNodes: AIAssetsNodeSnapshot[];
  laneMap: Record<string, ModelLaneLiveStatus>;
  busyKey: string;
  onExecAction: AssetsActionExecutor;
  onOpenModels?: () => void;
  onResetFilters?: () => void;
}) {
  const [expandedName, setExpandedName] = useState<string>("");
  const [syncTargetClient, setSyncTargetClient] = useState<string>("claude");

  return (
    <InstrumentPanel
      title={tr("MCP 服务全网矩阵")}
      subtitle={tr("按节点核对二进制状态、传输模式与脱敏密钥键")}
      badge={`${rows.length}`}
      badgeTone="blue"
    >
      {rows.length === 0 ? (
        <ActionEmptyState
          title={tr("当前筛选条件下没有匹配的 MCP 服务")}
          detail={tr("可以清空关键字或取消「仅看异常/差异」查看全部 MCP 绑定。")}
          actionLabel={onResetFilters ? tr("重置筛选") : undefined}
          onAction={onResetFilters}
        />
      ) : (
        <div className="overflow-x-auto rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)]">
          <table className="w-full border-collapse text-left">
            <thead>
              <tr className="border-b border-[var(--u5-hairline)] bg-[var(--u5-subtle)] text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                <th className="px-4 py-2.5 font-medium">{tr("MCP 服务")}</th>
                <th className="px-3 py-2.5 font-medium">{tr("传输 / 密钥键")}</th>
                {visibleNodes.map((n) => (
                  <th key={n.nodeId} className="u5-mono px-3 py-2.5 font-medium">
                    <div className="flex items-center gap-1.5">
                      <span
                        className={`h-1.5 w-1.5 rounded-full ${
                          n.stale ? "bg-[var(--u5-ink-3)]" : "bg-[var(--u5-ok)]"
                        }`}
                      />
                      <span>{n.nodeId.toUpperCase()}</span>
                    </div>
                  </th>
                ))}
                <th className="px-4 py-2.5 text-right font-medium">{tr("管理")}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--u5-hairline)]">
              {rows.map((row) => {
                const isOpen = expandedName === row.name;
                const srcClient = row.baselineClients[0] || "";
                const laneLink = MCP_COMPUTE_LANES[row.name.toLowerCase()];
                const liveLane = laneLink ? laneMap[laneLink.laneId] : undefined;
                return (
                  <FragmentRow key={row.name}>
                    <tr className="hover:bg-[var(--u5-subtle)]/50">
                      <td className="px-4 py-3">
                        <div className="flex flex-col gap-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="u5-mono text-[length:var(--u5-fs-sm)] font-semibold text-[var(--u5-ink)]">
                              {row.name}
                            </span>
                            {laneLink && (
                              <button
                                type="button"
                                onClick={() => onOpenModels?.()}
                                title={liveLane?.reason || tr("查看该 MCP 绑定的实时模型与算力通道")}
                                className={`u5-badge u5-tactile cursor-pointer ${
                                  liveLane?.decision === "local_direct"
                                    ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                                    : liveLane?.decision === "local_queued"
                                      ? "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                                      : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
                                }`}
                              >
                                {liveLane?.activeTarget
                                  ? tr(
                                      "算力: {0} · {1}",
                                      liveLane.activeTarget.nodeId.toUpperCase(),
                                      liveLane.activeTarget.model,
                                    )
                                  : tr("算力: {0}", laneLink.shortLabel)}
                              </button>
                            )}
                          </div>
                          {(row.sampleCommand || row.sampleUrl) && (
                            <span className="u5-mono max-w-[260px] truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                              {row.sampleUrl || row.sampleCommand}
                            </span>
                          )}
                        </div>
                      </td>
                      <td className="px-3 py-3">
                        <div className="flex flex-wrap items-center gap-1">
                          <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]">
                            {row.transport}
                          </span>
                          {(row.envKeys ?? []).map((ek) => (
                            <span
                              key={ek}
                              className="u5-badge u5-mono bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"
                            >
                              {ek}
                            </span>
                          ))}
                        </div>
                      </td>
                      {visibleNodes.map((n) => {
                        const st = row.nodes[n.nodeId];
                        if (!st || !st.installed) {
                          return (
                            <td key={n.nodeId} className="px-3 py-3">
                              <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                                {tr("未配置")}
                              </span>
                            </td>
                          );
                        }
                        return (
                          <td key={n.nodeId} className="px-3 py-3">
                            <span
                              className={`u5-badge u5-mono ${
                                !st.binaryOk
                                  ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]"
                                  : st.enabledCount === 0
                                    ? "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                                    : "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]"
                              }`}
                            >
                              {!st.binaryOk
                                ? tr("命令缺失")
                                : tr("{0}/{1} 启用", st.enabledCount, st.totalCount)}
                            </span>
                          </td>
                        );
                      })}
                      <td className="px-4 py-3 text-right">
                        <button
                          type="button"
                          onClick={() => setExpandedName(isOpen ? "" : row.name)}
                          className="u5-btn u5-btn-secondary h-[26px] text-[length:var(--u5-fs-xs)]"
                        >
                          {isOpen ? tr("收起") : tr("启停 / 分发")}
                        </button>
                      </td>
                    </tr>

                    {isOpen && (
                      <tr className="bg-[var(--u5-subtle)]/70">
                        <td colSpan={visibleNodes.length + 3} className="px-4 py-4">
                          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                            {visibleNodes.map((n) => {
                              const bindings = row.nodes[n.nodeId]?.bindings ?? [];
                              return (
                                <div
                                  key={n.nodeId}
                                  className="flex flex-col gap-2 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3"
                                >
                                  <div className="flex items-center justify-between gap-2">
                                    <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink)]">
                                      {n.hostName} ({n.nodeId})
                                    </span>
                                    {srcClient && n.os !== "windows" && (
                                      <div className="flex items-center gap-1.5">
                                        <select
                                          value={syncTargetClient}
                                          onChange={(e) => setSyncTargetClient(e.target.value)}
                                          className="u5-input h-[24px] py-0 text-[length:var(--u5-fs-xs)]"
                                        >
                                          {SYNC_MCP_CLIENT_OPTIONS.map((cl) => (
                                            <option key={cl} value={cl}>
                                              {CLIENT_LABELS[cl] || cl}
                                            </option>
                                          ))}
                                        </select>
                                        <button
                                          type="button"
                                          disabled={busyKey !== ""}
                                          onClick={() =>
                                            void onExecAction(
                                              `sync_mcp:${n.nodeId}:${row.name}`,
                                              {
                                                action: "sync_mcp",
                                                targetHost: n.nodeId,
                                                sourceClient: srcClient,
                                                targetClient: syncTargetClient,
                                                name: row.name,
                                              },
                                              tr(
                                                "已从 M5 ({0}) 同步脱敏模板 {1} 到 {2} ({3})",
                                                srcClient,
                                                row.name,
                                                n.nodeId,
                                                syncTargetClient,
                                              ),
                                            )
                                          }
                                          className="u5-btn u5-btn-secondary h-[24px] px-2 text-[length:var(--u5-fs-xs)]"
                                        >
                                          {busyKey === `sync_mcp:${n.nodeId}:${row.name}`
                                            ? tr("同步中…")
                                            : tr("从 M5 推送")}
                                        </button>
                                      </div>
                                    )}
                                  </div>

                                  {bindings.length === 0 ? (
                                    <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                                      {tr("该机暂未配置此 MCP")}
                                    </div>
                                  ) : (
                                    <div className="flex flex-col gap-1.5">
                                      {bindings.map((b) => {
                                        const bKey = `tmcp:${n.nodeId}:${b.client}:${b.name}`;
                                        return (
                                          <div
                                            key={`${b.client}:${b.name}`}
                                            className="flex flex-wrap items-center justify-between gap-2 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-2.5 py-1.5"
                                          >
                                            <div className="flex min-w-0 flex-col">
                                              <div className="flex items-center gap-1.5 text-[length:var(--u5-fs-xs)]">
                                                <span className="font-medium text-[var(--u5-ink)]">
                                                  {b.clientLabel || CLIENT_LABELS[b.client] || b.client}
                                                </span>
                                                {!b.binaryOk && (
                                                  <span className="u5-badge bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]">
                                                    {tr("二进制缺失")}
                                                  </span>
                                                )}
                                              </div>
                                              <span className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                                                {b.configPath}
                                              </span>
                                            </div>
                                            {n.os !== "windows" && (
                                              <button
                                                type="button"
                                                disabled={busyKey !== ""}
                                                onClick={() =>
                                                  void onExecAction(
                                                    bKey,
                                                    {
                                                      action: "toggle_mcp",
                                                      host: n.nodeId,
                                                      client: b.client,
                                                      name: b.name,
                                                      enabled: !b.enabled,
                                                    },
                                                    tr(
                                                      "已在 {0} ({1}) {2} MCP {3}",
                                                      n.nodeId,
                                                      b.client,
                                                      !b.enabled ? tr("启用") : tr("停用"),
                                                      b.name,
                                                    ),
                                                  )
                                                }
                                                className={`u5-btn h-[24px] px-2.5 text-[length:var(--u5-fs-xs)] ${
                                                  b.enabled ? "u5-btn-secondary" : "u5-btn-primary"
                                                }`}
                                              >
                                                {busyKey === bKey
                                                  ? tr("处理中…")
                                                  : b.enabled
                                                    ? tr("停用")
                                                    : tr("启用")}
                                              </button>
                                            )}
                                          </div>
                                        );
                                      })}
                                    </div>
                                  )}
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
