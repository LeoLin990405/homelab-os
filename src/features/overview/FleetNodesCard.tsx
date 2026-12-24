import { tr } from "../../i18n/index.ts";
import type { FleetNode } from "../../types/network";

function safeWebUrl(raw?: string): string | undefined {
  if (!raw) return undefined;
  return /^https?:\/\//i.test(raw) ? raw : undefined;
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

  return (
    <section
      className={
        compact
          ? "u5-m-card flex flex-col gap-3 p-4"
          : "u5-m-card flex flex-col gap-3 p-4 lg:!rounded-none lg:!border-0 lg:!border-t lg:!border-[var(--u5-hairline)] lg:!bg-transparent lg:px-0 lg:pb-0 lg:pt-5 lg:!shadow-none"
      }
    >
      <div className="flex items-center justify-between gap-2">
        <span className="u5-sec-title">{tr("全网 Homelab 节点")}</span>
        <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
          {tr("{0}/{1} 在线", onlineCount, nodes.length)}
        </span>
      </div>

      <div className={compact ? "grid grid-cols-1 gap-2" : "grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-3"}>
        {nodes.map((node) => {
          const href = safeWebUrl(node.webUrl);
          const latencyText = node.online
            ? typeof node.latencyMs === "number"
              ? `${node.latencyMs.toFixed(node.latencyMs < 10 ? 1 : 0)} ms`
              : tr("在线")
            : tr("离线");
          const body = (
            <div className="flex items-center justify-between gap-2.5 rounded-[var(--u5-r-ctrl)] bg-[var(--u5-subtle)] px-3 py-2 transition hover:bg-[var(--u5-hover)]">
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
    </section>
  );
}
