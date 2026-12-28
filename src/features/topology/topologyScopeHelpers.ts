import type { HomeTopoNode } from "../../engine/api/controlPlaneApi";

export interface TopologyZoneItem {
  id: "zone:all" | "zone:upstairs" | "zone:fttr" | "zone:vps" | `zone:router:${string}`;
  label: string;
  count: number;
}

export function countTreeLeaves(node: HomeTopoNode | null): number {
  if (!node) return 0;
  let total = node.kind === "group" || node.kind === "internet" ? 0 : 1;
  for (const c of node.children ?? []) total += countTreeLeaves(c);
  return total;
}

function isGatewayNode(n: HomeTopoNode, gatewayIp?: string): boolean {
  if (n.id === "gateway") return true;
  if (gatewayIp && n.host && n.host === gatewayIp) return true;
  return false;
}

function findModemOrRootContainer(root: HomeTopoNode | null): HomeTopoNode | null {
  if (!root) return null;
  if (root.kind === "modem") return root;
  for (const c of root.children ?? []) {
    if (c.kind === "modem") return c;
  }
  return root;
}

export function extractTopologyZones(
  root: HomeTopoNode | null,
  gatewayIp: string | undefined,
  labels: {
    allLabel: string;
    primaryFallback: string;
    modemFallback: string;
    vpsLabel: string;
  },
): TopologyZoneItem[] {
  if (!root) {
    return [{ id: "zone:all", label: labels.allLabel, count: 0 }];
  }

  const totalCount = countTreeLeaves(root);
  const container = findModemOrRootContainer(root);
  const items: TopologyZoneItem[] = [{ id: "zone:all", label: labels.allLabel, count: totalCount }];
  if (!container) return items;

  let gwNode: HomeTopoNode | null = null;
  let vpsCount = 0;
  let fttrDirectCount = container.kind === "modem" ? 1 : 0;
  const secondaryRouters: Array<{ id: string; label: string; count: number }> = [];
  const seenRouters = new Set<string>();

  for (const child of container.children ?? []) {
    if (isGatewayNode(child, gatewayIp)) {
      gwNode = child;
      continue;
    }
    if (child.kind === "router") {
      // Only treat real downstream routing branches (not leaf mesh APs mislabeled as router) as zones
      if (!seenRouters.has(child.id)) {
        seenRouters.add(child.id);
        secondaryRouters.push({
          id: child.id,
          label: child.name || child.id,
          count: countTreeLeaves(child),
        });
      }
      continue;
    }
    if (container.kind === "modem") {
      fttrDirectCount += countTreeLeaves(child);
    }
  }

  if (gwNode) {
    let gwLocalCount = 1; // gateway itself
    for (const gc of gwNode.children ?? []) {
      if (gc.id === "group-cloud-egress" || gc.kind === "vps") {
        vpsCount += countTreeLeaves(gc);
      } else {
        gwLocalCount += countTreeLeaves(gc);
      }
    }
    items.push({
      id: "zone:upstairs",
      label: gwNode.name || labels.primaryFallback,
      count: gwLocalCount,
    });
  }

  for (const r of secondaryRouters) {
    items.push({
      id: `zone:router:${r.id}`,
      label: r.label,
      count: r.count,
    });
  }

  if (container.kind === "modem") {
    items.push({
      id: "zone:fttr",
      label: container.name || labels.modemFallback,
      count: fttrDirectCount,
    });
  }

  if (vpsCount > 0) {
    items.push({
      id: "zone:vps",
      label: labels.vpsLabel,
      count: vpsCount,
    });
  }

  return items;
}
