import { tr } from "../../i18n/index.ts";
import type { FleetNode } from "../../types/network";

function safeWebUrl(raw?: string): string | undefined {
  if (!raw) return undefined;
  return /^https?:\/\//i.test(raw) ? raw : undefined;
}

function formatNodeMetrics(node: FleetNode): string {
  const parts: string[] = [];
  if (typeof node.load1 === "number") {
    parts.push(`${tr("负载")} ${node.load1.toFixed(2)}`);
  }
  if (typeof node.memUsedGb === "number" && typeof node.memTotalGb === "number" && node.memTotalGb > 0) {
    parts.push(`${tr("内存")} ${node.memUsedGb.toFixed(1)}/${node.memTotalGb.toFixed(1)}G`);
  }
  if (typeof node.tempC === "number" && node.tempC > 0) {
    parts.push(`${Math.round(node.tempC)}°C`);
  }
  if (typeof node.diskUsedGb === "number" && typeof node.diskTotalGb === "number" && node.diskTotalGb > 0) {
    parts.push(`${tr("存储")} ${Math.round(node.diskUsedGb)}/${Math.round(node.diskTotalGb)}G`);
  }
  return parts.join(" / ");
}

export function FleetNodesCard({
  nodes,
  compact = false,
}: {
  nodes?: FleetNode[];
  compact?: boolean;
}) {
  if (!nodes || nodes.length === 0) return null;
  const onlineCount = nodes.filter((n) => n.online).length;

  const groups: Array<{ label: string; items: FleetNode[] }> = [];
  const byGroup = new Map<string, FleetNode[]>();
  for (const node of nodes) {
    const g = node.group || tr("其他节点");
    let bucket = byGroup.get(g);
    if (!bucket) {
      bucket = [];
      byGroup.set(g, bucket);
      groups.push({ label: g, items: bucket });
    }
    bucket.push(node);
  }
  const showGroupHeadings = groups.length > 1;

  return (
    <section
      className={
        compact
          ? "u5-m-card flex flex-col gap-3.5 p-4"
          : "u5-m-card flex flex-col gap-4 p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none"
      }
    >
      <div className="flex items-center justify-between gap-2">
        <span className="u5-sec-title">{tr("全网 Homelab 节点")}</span>
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("{0}/{1} 在线", onlineCount, nodes.length)}
        </span>
      </div>

      <div className="flex flex-col gap-3.5">
        {groups.map((grp) => (
          <div key={grp.label} className="flex flex-col gap-2">
            {showGroupHeadings && (
              <div className="flex items-center justify-between text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                <span className="font-medium">{grp.label}</span>
                <span className="u5-mono">
                  {grp.items.filter((i) => i.online).length}/{grp.items.length}
                </span>
              </div>
            )}
            <div className={compact ? "grid grid-cols-1 gap-2" : "grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-3"}>
              {grp.items.map((node) => {
                const href = safeWebUrl(node.webUrl);
                const metricsLine = node.online ? formatNodeMetrics(node) : "";
                const latencyText = node.online
                  ? typeof node.latencyMs === "number"
                    ? `${node.latencyMs.toFixed(node.latencyMs < 10 ? 1 : 0)} ms`
                    : tr("在线")
                  : tr("离线");
                const body = (
                  <div className="flex flex-col gap-1 rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)] px-3 py-2 transition hover:bg-[var(--u5-hover)]">
                    <div className="flex items-center justify-between gap-2.5">
                      <div className="flex min-w-0 items-center gap-2.5">
                        <span
                          className={`h-2 w-2 shrink-0 rounded-full ${
                            node.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-bad)]"
                          }`}
                        />
                        <div className="min-w-0">
                          <div className="truncate text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">
                            {node.name}
                          </div>
                          <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                            {[node.role, node.host].filter(Boolean).join(" / ")}
                          </div>
                        </div>
                      </div>
                      <span
                        className={`u5-mono shrink-0 text-[length:var(--u5-fs-xs)] font-medium ${
                          node.online ? "text-[var(--u5-ok)]" : "text-[var(--u5-bad)]"
                        }`}
                      >
                        {latencyText}
                      </span>
                    </div>
                    {metricsLine && (
                      <div className="u5-mono truncate pl-4 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-2)]">
                        {metricsLine}
                      </div>
                    )}
                  </div>
                );

                if (href) {
                  return (
                    <a
                      key={node.id}
                      href={href}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="block no-underline"
                    >
                      {body}
                    </a>
                  );
                }
                return <div key={node.id}>{body}</div>;
              })}
            </div>
          </div>
        ))}
      </div>
    </section>
  );
}
