import { tr } from "../../i18n/index.ts";
import {
  ActionEmptyState,
  InstrumentPanel,
  SegmentedCapacityBar,
} from "../../components/v5/UniFiPrimitives";
import type { AIAssetsNodeSnapshot } from "../../engine/api/controlPlaneApi";
import { humanAgo } from "./aiAssetsShared";

export function AIAssetsPluginsTab({
  visibleNodes,
  onScanFleet,
}: {
  visibleNodes: AIAssetsNodeSnapshot[];
  onScanFleet?: () => void;
}) {
  if (visibleNodes.length === 0) {
    return (
      <ActionEmptyState
        title={tr("暂无可见节点")}
        detail={tr("可关闭「仅看在线节点」查看离线缓存，或立即扫描全网节点。")}
        actionLabel={onScanFleet ? tr("扫描全网节点") : undefined}
        onAction={onScanFleet}
      />
    );
  }

  return (
    <section className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      {visibleNodes.map((node) => {
        const totalMcp = node.clients.reduce((sum, c) => sum + (c.exists ? c.mcpCount : 0), 0);
        const enabledMcp = node.clients.reduce((sum, c) => sum + (c.exists ? c.enabledCount : 0), 0);
        const disabledMcp = Math.max(0, totalMcp - enabledMcp);

        return (
          <InstrumentPanel
            key={node.nodeId}
            title={node.hostName}
            subtitle={`${node.nodeId} · ${node.os || "unix"} · ${humanAgo(node.receivedAt || node.collectedAt)}`}
            tone={node.stale ? "offline" : "ok"}
            badge={node.stale ? tr("离线缓存") : tr("实时在线")}
            badgeTone={node.stale ? "default" : "ok"}
          >
            <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {node.homeDir || "~"}
            </div>

            {totalMcp > 0 && (
              <SegmentedCapacityBar
                total={totalMcp}
                unit=""
                heightClass="h-2"
                segments={[
                  { id: "enabled", label: tr("已启用 MCP"), value: enabledMcp, tone: "ok", displayValue: `${enabledMcp}` },
                  { id: "disabled", label: tr("未启用"), value: disabledMcp, tone: "offline", displayValue: `${disabledMcp}` },
                ]}
              />
            )}

            <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
              {node.clients.map((c) => (
                <div
                  key={c.id}
                  className="rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/65 px-2.5 py-2"
                >
                  <div className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink)]">
                    {c.label}
                  </div>
                  <div className="u5-mono mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {c.exists ? tr("{0}/{1} MCP 启用", c.enabledCount, c.mcpCount) : tr("未安装")}
                  </div>
                </div>
              ))}
            </div>

            {node.plugins.length > 0 && (
              <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5">
                <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-2)]">
                  {tr("Antigravity 插件 ({0})", node.plugins.length)}
                </span>
                <div className="flex flex-wrap gap-1.5">
                  {node.plugins.map((pl) => (
                    <span
                      key={pl.name}
                      className="u5-badge u5-mono bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
                    >
                      {pl.name}
                      {pl.skillCount > 0 ? ` · ${pl.skillCount} skills` : ""}
                      {pl.hasMcp ? " · MCP" : ""}
                    </span>
                  ))}
                </div>
              </div>
            )}
          </InstrumentPanel>
        );
      })}
    </section>
  );
}
