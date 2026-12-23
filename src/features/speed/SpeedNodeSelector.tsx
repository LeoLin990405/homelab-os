import { tr } from "../../i18n/index.ts";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import {
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconChevronsUpDown as ChevronsUpDown,
  IconSearch as Search,
} from "../../components/v5/KubaiIcons";
import { isExpandedGroup, isHiddenGroup } from "../../engine/siteHints";
import type { ProxyGroup } from "../../types/network";

export interface ProxyNodeTreeLeaf {
  value: string;
  label: string;
  isCurrent?: boolean;
}

export interface ProxyNodeTreeGroup {
  id: string;
  label: string;
  value: string | null;
  children: ProxyNodeTreeLeaf[];
}

const REGION_GROUP_DEFS: Array<{
  match: RegExp;
  label: string;
  stripPrefix?: RegExp;
  selectable: boolean;
}> = [
  { match: /\bUS-(?:Pblc|Public)\b/i, label: tr("🇺🇸 美国 (公共)"), stripPrefix: /^🇺🇸\s*/, selectable: true },
  { match: /\bHK\b|香港/i, label: tr("🇭🇰 香港"), stripPrefix: /^🇭🇰\s*/, selectable: true },
  { match: /\bJP\b|日本/i, label: tr("🇯🇵 日本"), stripPrefix: /^🇯🇵\s*/, selectable: true },
  { match: /\bSG\b|狮城|新加坡/i, label: tr("🇸🇬 新加坡"), stripPrefix: /^🇸🇬\s*/, selectable: true },
  { match: /\bTW\b|台湾/i, label: tr("🇨🇳 台湾"), stripPrefix: /^(?:🇹🇼|🇨🇳)\s*/, selectable: true },
  { match: /\bPH\b|菲律宾/i, label: tr("🇵🇭 菲律宾"), stripPrefix: /^🇵🇭\s*/, selectable: true },
  { match: /\bKR\b|韩国/i, label: tr("🇰🇷 韩国"), stripPrefix: /^🇰🇷\s*/, selectable: true },
  { match: /\b(UK|GB)\b|英国/i, label: tr("🇬🇧 英国"), stripPrefix: /^🇬🇧\s*/, selectable: true },
  { match: /\bDE\b|德国/i, label: tr("🇩🇪 德国"), stripPrefix: /^🇩🇪\s*/, selectable: true },
  { match: /\bOthers\b|其他/i, label: tr("🌐 其他地区"), selectable: false },
];

const SKIP_POLICY_GROUP =
  /^(GLOBAL|DIRECT|REJECT)$|Proxy|ChatGPT|Claude|Speedtest|Apple|Download|Microsoft|Google|\bDev\b|Crypto|Payment|Video|Final/i;

export function buildProxyNodeTree(proxyGroups: ProxyGroup[]): ProxyNodeTreeGroup[] {
  if (!proxyGroups || proxyGroups.length === 0) return [];

  const groupNameSet = new Set(proxyGroups.map((g) => g.name));
  const speedtestGroup = proxyGroups.find((g) => /Speedtest/i.test(g.name));

  const knownLeaves: string[] = [];
  const pushLeaf = (name: string) => {
    if (!name || name === "DIRECT" || name === "REJECT" || groupNameSet.has(name)) return;
    if (!knownLeaves.includes(name)) knownLeaves.push(name);
  };
  for (const opt of speedtestGroup?.options ?? []) pushLeaf(opt);
  for (const group of proxyGroups.filter((g) => isExpandedGroup(g.name))) group.options.forEach(pushLeaf);

  const tree: ProxyNodeTreeGroup[] = [];
  const usedGroups = new Set<string>();
  const claimedRegionLeaves = new Set<string>();

  const dedicatedUsGroups = proxyGroups
    .map((g) => {
      const m = g.name.match(/\bUS(\d+)\b/i);
      return m ? { group: g, num: Number(m[1]) } : null;
    })
    .filter((x): x is { group: ProxyGroup; num: number } => x !== null)
    .sort((a, b) => a.num - b.num);

  for (const { group, num } of dedicatedUsGroups) {
    usedGroups.add(group.name);
    const reNode = new RegExp(`\\bUS${num}\\b`, "i");
    const rawChildren: string[] = [];
    for (const opt of group.options) {
      if (opt !== "DIRECT" && opt !== "REJECT" && !groupNameSet.has(opt) && !rawChildren.includes(opt)) {
        rawChildren.push(opt);
      }
    }
    for (const leaf of knownLeaves) {
      if (reNode.test(leaf) && !rawChildren.includes(leaf)) rawChildren.push(leaf);
    }
    for (const c of rawChildren) claimedRegionLeaves.add(c);
    tree.push({
      id: `grp-${group.name}`,
      label: group.name,
      value: group.name,
      children: rawChildren.map((c) => ({
        value: c,
        label: c.replace(/^🇺🇸\s*/, ""),
        isCurrent: group.selected === c,
      })),
    });
  }

  for (const def of REGION_GROUP_DEFS) {
    const group = proxyGroups.find((g) => !usedGroups.has(g.name) && def.match.test(g.name));
    if (!group) continue;
    usedGroups.add(group.name);

    const rawChildren = group.options.filter((opt) => {
      if (opt === "DIRECT" || opt === "REJECT" || groupNameSet.has(opt)) return false;
      if (!def.selectable && claimedRegionLeaves.has(opt)) return false;
      return true;
    });
    if (rawChildren.length === 0) continue;
    if (def.selectable) {
      for (const c of rawChildren) claimedRegionLeaves.add(c);
    }

    tree.push({
      id: `grp-${group.name}`,
      label: def.label,
      value: def.selectable ? group.name : null,
      children: rawChildren.map((c) => ({
        value: c,
        label: def.stripPrefix ? c.replace(def.stripPrefix, "") : c,
        isCurrent: group.selected === c,
      })),
    });
  }

  for (const g of proxyGroups) {
    if (usedGroups.has(g.name) || SKIP_POLICY_GROUP.test(g.name) || isHiddenGroup(g.name)) continue;
    const rawChildren = g.options.filter(
      (opt) => opt !== "DIRECT" && opt !== "REJECT" && !groupNameSet.has(opt),
    );
    if (rawChildren.length === 0) continue;
    usedGroups.add(g.name);
    tree.push({
      id: `grp-${g.name}`,
      label: g.name,
      value: g.name,
      children: rawChildren.map((c) => ({ value: c, label: c, isCurrent: g.selected === c })),
    });
  }

  if (tree.length === 0) {
    for (const g of proxyGroups) {
      const opts = g.options.filter((opt) => opt !== "DIRECT" && opt !== "REJECT");
      if (opts.length === 0) continue;
      tree.push({
        id: `grp-${g.name}`,
        label: g.name,
        value: g.name,
        children: opts.map((c) => ({ value: c, label: c, isCurrent: g.selected === c })),
      });
    }
  }

  return tree;
}

const FLAG = /^(\p{Regional_Indicator}{2}(?=\s*\S)|\p{Extended_Pictographic}\uFE0F?(?=\s))\s*(.+)$/u;

/** Flags sit in their own column, so names line up whatever the emoji width. */
function splitFlag(label: string): { flag: string; name: string } {
  const m = label.match(FLAG);
  return m ? { flag: m[1], name: m[2] } : { flag: "", name: label };
}

const REGION_ALIASES: Record<string, string[]> = {
  新加坡: [tr("狮城")],
};

/** Inside "美国" the node "美国 E0" reads as "E0"; the group already says the rest. */
export function shortNodeLabel(groupLabel: string, nodeLabel: string): string {
  const region = splitFlag(groupLabel).name.replace(/\s*\(.*\)$/, "");
  const node = splitFlag(nodeLabel).name;
  if (!region) return nodeLabel;
  const prefixes = [region, ...(REGION_ALIASES[region] ?? [])];
  for (const prefix of prefixes) {
    if (!node.startsWith(prefix)) continue;
    const rest = node.slice(prefix.length);
    // "US1" must not cut "US10".
    if (/[a-z0-9]$/i.test(prefix) && /^[a-z0-9]/i.test(rest)) continue;
    const trimmed = rest.replace(/^[\s\-_|]+/, "");
    if (trimmed) return trimmed;
  }
  return nodeLabel;
}

/** Short names for one group; a name that would clash keeps its full form. */
export function shortNodeLabels(groupLabel: string, nodeLabels: string[]): string[] {
  const short = nodeLabels.map((label) => shortNodeLabel(groupLabel, label));
  return short.map((label, i) => (short.indexOf(label) === short.lastIndexOf(label) ? label : nodeLabels[i]));
}

/** Text width in half-width characters: Chinese and flags count double. */
const textUnits = (label: string) => [...label].reduce((sum, ch) => sum + (ch.charCodeAt(0) > 0xff ? 2 : 1), 0);

/** Eleven rows and the padding: the usual region list shows whole. */
const LIST_MAX = 408;
const LIST_MIN = 180;
const LIST_USABLE = 76;
const SEARCH_H = 44;
const PANEL_GAP = 10;
const PANEL_BORDER = 2;
const PANEL_MAX = SEARCH_H + LIST_MAX + PANEL_BORDER;
const PANEL_MIN = SEARCH_H + LIST_MIN + PANEL_BORDER;
const PANEL_USABLE = SEARCH_H + LIST_USABLE + PANEL_BORDER;
/** Floating tab bar with its margin and the home indicator. */
const PHONE_DOCK_H = 116;
const PHONE_HEADER_H = 64;

export function ProxyNodeTreeSelect({
  tree,
  value,
  onChange,
  disabled,
  compact,
  icon,
  centeredPopover,
  popoverAnchorRef,
}: {
  tree: ProxyNodeTreeGroup[];
  value: string;
  onChange: (next: string) => void;
  disabled?: boolean;
  compact?: boolean;
  icon?: React.ReactNode;
  centeredPopover?: boolean;
  popoverAnchorRef?: React.RefObject<HTMLElement | null>;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState("");
  const [place, setPlace] = useState({
    fixed: false,
    top: 0,
    panelMax: PANEL_MAX,
    listMax: LIST_MAX,
    up: false,
    showSearch: true,
  });
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const rootRef = useRef<HTMLDivElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const listRef = useRef<HTMLDivElement>(null);

  const selected = useMemo(() => {
    for (const g of tree) {
      if (g.value === value) {
        const current = g.children.find((c) => c.isCurrent);
        return { title: g.label, detail: current && g.children.length > 1 ? shortNodeLabel(g.label, current.label) : tr("{0} 个节点", g.children.length) };
      }
      const leaf = g.children.find((c) => c.value === value);
      if (leaf) return { title: leaf.value, detail: tr("指定节点") };
    }
    return { title: value || tr("选择节点"), detail: tr("目标节点") };
  }, [tree, value]);

  const title = splitFlag(selected.title);

  const close = () => {
    setOpen(false);
    setQuery("");
  };

  const computePlacement = useCallback(() => {
    // Measure total popover space against its actual CSS containing block (the 2-row target bar in Hero mode).
    const positionedParent = centeredPopover
      ? (popoverAnchorRef?.current ??
        (rootRef.current?.offsetParent instanceof HTMLElement ? rootRef.current.offsetParent : null))
      : null;
    const anchorEl = positionedParent ?? rootRef.current ?? triggerRef.current;
    const box = anchorEl?.getBoundingClientRect();
    const topReserve = compact ? PHONE_HEADER_H : 16;
    const bottomReserve = compact ? PHONE_DOCK_H : 16;
    const safeTop = topReserve;
    const safeBottom = window.innerHeight - bottomReserve;
    const belowStart = (box?.bottom ?? 0) + PANEL_GAP;
    const aboveEnd = (box?.top ?? 0) - PANEL_GAP;
    const panelBelow = belowStart >= safeTop ? Math.max(0, Math.floor(safeBottom - belowStart)) : 0;
    const panelAbove = aboveEnd <= safeBottom ? Math.max(0, Math.floor(aboveEnd - safeTop)) : 0;
    if (Math.max(panelBelow, panelAbove) < PANEL_USABLE) {
      // Neither side fits search + two rows: fall back to a viewport-bounded fixed sheet so nodes stay clickable.
      let sheetTop = topReserve;
      let sheetAvail = Math.max(0, Math.floor(window.innerHeight - topReserve - bottomReserve));
      if (sheetAvail < PANEL_USABLE && window.innerHeight >= 96) {
        sheetTop = 8;
        sheetAvail = Math.max(0, Math.floor(window.innerHeight - 16));
      }
      const panelMax = Math.min(PANEL_MAX, sheetAvail);
      const showSearch = panelMax >= SEARCH_H + PANEL_BORDER + 40;
      const listMax = Math.max(0, panelMax - (showSearch ? SEARCH_H : 0) - PANEL_BORDER);
      return { fixed: true, top: sheetTop, up: false, panelMax, listMax, showSearch };
    }
    const up = panelBelow < PANEL_MIN && panelAbove > panelBelow;
    const panelMax = Math.min(PANEL_MAX, up ? panelAbove : panelBelow);
    const listMax = Math.max(0, panelMax - SEARCH_H - PANEL_BORDER);
    return { fixed: false, top: 0, up, panelMax, listMax, showSearch: true };
  }, [centeredPopover, compact, popoverAnchorRef]);

  const toggleOpen = () => {
    if (open) {
      close();
      return;
    }
    // A single node was picked: show it. A whole group was picked: the list stays short.
    setExpandedId(tree.find((g) => g.value !== value && g.children.some((c) => c.value === value))?.id ?? null);
    setPlace(computePlacement());
    setOpen(true);
  };

  useLayoutEffect(() => {
    if (!open) return;
    const list = listRef.current;
    const row = list?.querySelector<HTMLElement>("[data-selected]");
    if (!list || !row) return;
    const from = row.getBoundingClientRect();
    const box = list.getBoundingClientRect();
    if (from.bottom > box.bottom) list.scrollTop = from.top - box.top - (list.clientHeight - from.height) / 2;
  }, [open]);

  useEffect(() => {
    if (!open) return;
    const dismiss = () => {
      setOpen(false);
      setQuery("");
    };
    const updatePlacement = () => setPlace(computePlacement());
    const onScroll = (e: Event) => {
      if (e.target instanceof Node && rootRef.current?.contains(e.target)) return;
      updatePlacement();
    };
    const onDown = (e: MouseEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) dismiss();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      dismiss();
      triggerRef.current?.focus();
    };
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    window.addEventListener("resize", updatePlacement);
    window.addEventListener("scroll", onScroll, true);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
      window.removeEventListener("resize", updatePlacement);
      window.removeEventListener("scroll", onScroll, true);
    };
  }, [open, computePlacement]);

  const trimmedQuery = query.trim().toLowerCase();
  const filteredTree = useMemo(() => {
    if (!trimmedQuery) return tree;
    const out: ProxyNodeTreeGroup[] = [];
    for (const g of tree) {
      const groupHit =
        g.label.toLowerCase().includes(trimmedQuery) ||
        (g.value ? g.value.toLowerCase().includes(trimmedQuery) : false);
      const matchedChildren = g.children.filter(
        (c) => c.label.toLowerCase().includes(trimmedQuery) || c.value.toLowerCase().includes(trimmedQuery),
      );
      if (groupHit || matchedChildren.length > 0) {
        out.push({
          ...g,
          children: groupHit && matchedChildren.length === 0 ? g.children : matchedChildren,
        });
      }
    }
    return out;
  }, [tree, trimmedQuery]);

  const toggleGroup = (id: string) => setExpandedId((prev) => (prev === id ? null : id));
  const selectValue = (next: string) => {
    onChange(next);
    close();
    triggerRef.current?.focus();
  };

  const popoverPosition = centeredPopover
    ? "inset-x-0 sm:left-1/2 sm:right-auto sm:w-[356px] sm:-translate-x-1/2"
    : "inset-x-0 min-w-[min(300px,calc(100vw-32px))] max-w-[calc(100vw-32px)]";

  return (
    <div ref={rootRef} className={centeredPopover ? "w-full" : "relative w-full"}>
      <button
        ref={triggerRef}
        type="button"
        disabled={disabled}
        aria-label={tr("选择测速代理节点，当前 {0}，{1}", title.name, selected.detail)}
        aria-expanded={open}
        onClick={toggleOpen}
        className="group flex min-h-12 w-full min-w-0 items-center gap-3 rounded-[var(--u5-r-ctrl)] text-left transition focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[var(--u5-blue)]/40 disabled:opacity-50 sm:w-fit sm:max-w-full"
      >
        {icon && (
          <span
            className={`flex h-10 w-10 shrink-0 items-center justify-center rounded-full border bg-[var(--u5-surface)] text-[var(--u5-ink-2)] transition ${
              open
                ? "border-[var(--u5-blue)] shadow-[0_0_0_3px_var(--u5-blue-soft)]"
                : "border-[var(--u5-border)] group-hover:border-[var(--u5-blue)]/55"
            }`}
          >
            {title.flag ? (
              <span aria-hidden="true" className="text-[length:var(--u5-fs-lg)] leading-none">
                {title.flag}
              </span>
            ) : (
              icon
            )}
          </span>
        )}
        <span className="min-w-0 flex-1">
          <span className="flex min-w-0 items-center gap-1 text-[length:var(--u5-fs-md)] font-medium">
            {!icon && title.flag && (
              <span aria-hidden="true" className="shrink-0">
                {title.flag}
              </span>
            )}
            <span
              className={`truncate transition-colors ${
                open ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)] group-hover:text-[var(--u5-blue)]"
              }`}
            >
              {title.name}
            </span>
            <ChevronsUpDown
              size={13}
              className={`shrink-0 transition-colors ${
                open ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink-3)] group-hover:text-[var(--u5-blue)]"
              }`}
            />
          </span>
          <span className="u5-mono mt-0.5 block truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
            {selected.detail}
          </span>
        </span>
      </button>

      {open && (
        <div
          role="group"
          aria-label={tr("代理节点")}
          style={place.fixed ? { top: place.top, maxHeight: place.panelMax } : { maxHeight: place.panelMax }}
          className={`${
            place.fixed
              ? "fixed inset-x-4 z-50 sm:left-1/2 sm:right-auto sm:w-[356px] sm:-translate-x-1/2"
              : `absolute ${popoverPosition} z-50 ${place.up ? "bottom-full mb-2.5" : "top-full mt-2.5"}`
          } flex flex-col overflow-hidden rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] shadow-[var(--u5-shadow-modal)]`}
        >
          {place.showSearch && (
            <label className="flex h-11 shrink-0 items-center gap-2 border-b border-[var(--u5-hairline)] px-4">
              <Search size={14} className="shrink-0 text-[var(--u5-ink-3)]" />
              <input
                type="text"
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={tr("搜索地区或节点")}
                aria-label={tr("搜索地区或节点")}
                className={`h-full w-full min-w-0 bg-transparent text-[var(--u5-ink)] outline-none placeholder:text-[var(--u5-ink-3)] ${
                  compact ? "text-[length:var(--u5-fs-lg)]" : "text-[length:var(--u5-fs-base)]"
                }`}
              />
            </label>
          )}

          <div ref={listRef} style={{ maxHeight: place.listMax }} className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-1.5">
            {filteredTree.length === 0 ? (
              <div className="py-6 text-center text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("无匹配节点")}</div>
            ) : (
              filteredTree.map((group) => {
                const isExpanded = Boolean(trimmedQuery) || expandedId === group.id;
                const groupSelected = group.value !== null && group.value === value;
                const holdsSelection = groupSelected || group.children.some((c) => c.value === value);
                const { flag, name } = splitFlag(group.label);
                // A search narrows the grid, not what the region reports about itself.
                const all = tree.find((g) => g.id === group.id)?.children ?? group.children;
                const names = shortNodeLabels(group.label, all.map((leaf) => leaf.label));
                const nodes = all.map((leaf, i) => ({ ...leaf, short: names[i] }));
                const current = nodes.find((leaf) => leaf.isCurrent);
                const shown = new Set(group.children.map((leaf) => leaf.value));
                const leaves = nodes.filter((leaf) => shown.has(leaf.value));
                const wide = leaves.some((leaf) => textUnits(leaf.short) > 9);

                return (
                  <div key={group.id}>
                    <div
                      data-selected={groupSelected || (holdsSelection && !isExpanded) || undefined}
                      className={`flex h-9 items-center rounded-[var(--u5-r-sm)] transition ${
                        groupSelected ? "bg-[var(--u5-blue-soft)]" : "hover:bg-[var(--u5-hover)]"
                      }`}
                    >
                      <button
                        type="button"
                        aria-pressed={group.value ? groupSelected : undefined}
                        onClick={() => (group.value ? selectValue(group.value) : toggleGroup(group.id))}
                        className="flex h-full min-w-0 flex-1 items-center gap-2 pl-2.5 text-left text-[length:var(--u5-fs-base)]"
                      >
                        <span aria-hidden="true" className="w-5 shrink-0 text-center">{flag}</span>
                        <span className={`min-w-0 flex-1 truncate font-medium ${holdsSelection ? "text-[var(--u5-blue)]" : "text-[var(--u5-ink)]"}`}>
                          {name}
                        </span>
                        {groupSelected && <Check size={14} className="shrink-0 text-[var(--u5-blue)]" />}
                        <span className="u5-mono max-w-[96px] shrink-0 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                          {current && nodes.length > 1 ? current.short : tr("{0} 个", nodes.length)}
                        </span>
                      </button>
                      {trimmedQuery ? (
                        <span className="w-3 shrink-0" />
                      ) : (
                        <button
                          type="button"
                          aria-label={isExpanded ? tr("收起 {0}", name) : tr("展开 {0}", name)}
                          aria-expanded={isExpanded}
                          onClick={() => toggleGroup(group.id)}
                          className="mr-1 inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--u5-r-xs)] text-[var(--u5-ink-3)] transition hover:bg-[var(--u5-subtle)] hover:text-[var(--u5-ink)]"
                        >
                          <ChevronDown size={12} className={`transition-transform ${isExpanded ? "rotate-180" : ""}`} />
                        </button>
                      )}
                    </div>

                    {isExpanded && leaves.length > 0 && (
                      <div className={`grid gap-1.5 pb-2.5 pl-[38px] pr-2.5 pt-1.5 ${wide ? "grid-cols-2" : "grid-cols-3"}`}>
                        {leaves.map((leaf) => {
                          const isLeafSelected = leaf.value === value;
                          return (
                            <button
                              key={leaf.value}
                              type="button"
                              data-selected={isLeafSelected || undefined}
                              aria-pressed={isLeafSelected}
                              aria-label={leaf.value}
                              title={leaf.isCurrent ? tr("{0}，策略当前使用", leaf.value) : leaf.value}
                              onClick={() => selectValue(leaf.value)}
                              className={`h-8 min-w-0 truncate rounded-[var(--u5-r-sm)] px-1.5 text-center text-[length:var(--u5-fs-sm)] transition ${
                                isLeafSelected
                                  ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
                                  : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                              }`}
                            >
                              {leaf.short}
                            </button>
                          );
                        })}
                      </div>
                    )}
                  </div>
                );
              })
            )}
          </div>
        </div>
      )}
    </div>
  );
}
