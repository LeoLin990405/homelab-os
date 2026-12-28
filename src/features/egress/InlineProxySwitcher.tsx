import { useState } from "react";
import { tr } from "../../i18n/index.ts";
import type { ProxyGroup } from "../../types/network";

function humanGroupLabel(name: string): string {
  const low = name.toLowerCase();
  if (low === "auto") return tr("常规自动");
  if (low === "ai") return tr("AI 专线");
  if (low === "ai-us") return tr("美国 AI");
  if (low === "bulk") return tr("大流量下载");
  return name;
}

export function InlineProxySwitcher({
  groups,
  onOpenProxy,
}: {
  groups: ProxyGroup[];
  onSwitched?: () => void;
  onOpenProxy?: () => void;
}) {
  const [expandedGroup, setExpandedGroup] = useState<string | null>(null);
  const [copiedGroup, setCopiedGroup] = useState<string | null>(null);

  if (groups.length === 0) return null;

  const activeGroup = groups.find((g) => g.name === expandedGroup) ?? null;
  const cliExample = activeGroup
    ? `hl action run network.proxy_select '{"group":"${activeGroup.name}","node":"<节点名>"}'`
    : "";

  const copyCli = async (groupName: string, cmd: string) => {
    try {
      await navigator.clipboard.writeText(cmd);
      setCopiedGroup(groupName);
      window.setTimeout(() => setCopiedGroup((cur) => (cur === groupName ? null : cur)), 1800);
    } catch (err) {
      console.warn("Failed to copy proxy CLI command", err);
    }
  };

  return (
    <section className="flex flex-col gap-2.5 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] px-4 py-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[length:var(--u5-fs-xs)] font-semibold text-[var(--u5-ink-2)]">
            {tr("当前分流策略出口")}
          </span>
          {groups.map((g) => {
            const isOpen = expandedGroup === g.name;
            return (
              <button
                key={g.id}
                type="button"
                aria-expanded={isOpen}
                onClick={() => setExpandedGroup(isOpen ? null : g.name)}
                className={`u5-tactile flex items-center gap-1.5 rounded-[var(--u5-r-xs)] border px-2.5 py-1 text-[length:var(--u5-fs-xs)] ${
                  isOpen
                    ? "border-[var(--u5-blue)] bg-[var(--u5-surface)] text-[var(--u5-blue)]"
                    : "border-[var(--u5-hairline)] bg-[var(--u5-surface)] text-[var(--u5-ink)] hover:border-[var(--u5-border-strong)]"
                }`}
              >
                <span className="text-[var(--u5-ink-3)]">{humanGroupLabel(g.name)}</span>
                <span className="font-semibold">{g.selected}</span>
              </button>
            );
          })}
        </div>
        {onOpenProxy && (
          <button
            type="button"
            onClick={onOpenProxy}
            className="u5-tactile text-[length:var(--u5-fs-xs)] text-[var(--u5-blue)] hover:underline"
          >
            {tr("查看全部分流")}
          </button>
        )}
      </div>

      {activeGroup && (
        <div className="flex flex-col gap-1.5 border-t border-[var(--u5-hairline)] pt-2.5 text-[length:var(--u5-fs-xs)]">
          <div className="flex flex-wrap items-center justify-between gap-2 text-[var(--u5-ink-3)]">
            <span>{tr("可选节点（共 {0} 个）：{1}", activeGroup.options.length, activeGroup.options.slice(0, 6).join(" / "))}</span>
            <button
              type="button"
              onClick={() => void copyCli(activeGroup.name, cliExample)}
              className="u5-tactile text-[var(--u5-blue)] hover:underline"
            >
              {copiedGroup === activeGroup.name ? tr("已复制命令") : tr("复制给 AI 切换")}
            </button>
          </div>
          <div className="overflow-x-auto rounded-[var(--u5-r-xs)] bg-[var(--u5-surface)] px-2.5 py-1.5 u5-mono text-[var(--u5-ink-2)]">
            {cliExample}
          </div>
        </div>
      )}
    </section>
  );
}
