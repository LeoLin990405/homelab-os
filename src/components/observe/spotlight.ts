// Returns the nodes and edges between one device and the WAN root.
export interface SpotNode { id: string; kind: string; clientId?: string; title?: string }
export interface SpotEdge { id: string; from: string; to: string }
export interface SpotPath { nodes: Set<string>; edges: Set<string>; chain: string[] }

export function spotlightPath(nodes: SpotNode[], edges: SpotEdge[], clientId: string | null | undefined): SpotPath | null {
  if (!clientId) return null;
  const target = nodes.find((n) => n.clientId === clientId);
  const root = nodes.find((n) => n.kind === "isp") ?? nodes.find((n) => n.kind === "gateway");
  if (!target || !root) return null;
  const links = new Map<string, Array<{ to: string; edge: string }>>();
  for (const e of edges) {
    (links.get(e.from) ?? links.set(e.from, []).get(e.from)!).push({ to: e.to, edge: e.id });
    (links.get(e.to) ?? links.set(e.to, []).get(e.to)!).push({ to: e.from, edge: e.id });
  }
  const came = new Map<string, { from: string; edge: string }>();
  const queue = [target.id];
  const seen = new Set(queue);
  while (queue.length) {
    const cur = queue.shift()!;
    if (cur === root.id) break;
    for (const l of links.get(cur) ?? []) {
      if (seen.has(l.to)) continue;
      seen.add(l.to);
      came.set(l.to, { from: cur, edge: l.edge });
      queue.push(l.to);
    }
  }
  if (target.id !== root.id && !came.has(root.id)) return null;
  const path: SpotPath = { nodes: new Set([root.id]), edges: new Set(), chain: [] };
  const byId = new Map(nodes.map((n) => [n.id, n]));
  for (let cur = root.id; ; ) {
    const title = byId.get(cur)?.title;
    if (title) path.chain.push(title);
    const step = came.get(cur);
    if (!step) break;
    path.edges.add(step.edge);
    path.nodes.add(step.from);
    cur = step.from;
  }
  return path;
}
