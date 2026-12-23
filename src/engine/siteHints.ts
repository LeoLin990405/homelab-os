import { groupKey } from "./groupKey.ts";

/** Display preferences of this deployment, sent by the agent from site.json. */
export interface ProxyView {
  expandedGroups?: string[];
  hiddenGroups?: string[];
  nodeProviders?: Record<string, string>;
}

let expanded = new Set<string>();
let hidden = new Set<string>();
let providers: Array<{ word: RegExp; name: string }> = [];
let applied = "";

const names = (value: unknown) =>
  new Set(Array.isArray(value) ? value.filter((v): v is string => typeof v === "string").map(groupKey) : []);

export function setProxyView(view: ProxyView | null | undefined) {
  const next = JSON.stringify(view ?? {});
  if (next === applied) return;
  applied = next;
  expanded = names(view?.expandedGroups);
  hidden = names(view?.hiddenGroups);
  providers = Object.entries(view?.nodeProviders ?? {})
    .filter(([word, name]) => word.trim() && typeof name === "string" && name.trim())
    .map(([word, name]) => ({
      word: new RegExp(`(^|[^\\p{L}\\p{N}])${word.trim().replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}(?![\\p{L}\\p{N}])`, "iu"),
      name: name.trim(),
    }));
}

export const isExpandedGroup = (name: string) => expanded.has(groupKey(name));
export const isHiddenGroup = (name: string) => hidden.has(groupKey(name));
export const nodeProvider = (text: string) => providers.find((p) => p.word.test(text))?.name ?? null;
