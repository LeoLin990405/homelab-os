import { tr } from "../../i18n/index.ts";
import type { ClientDevice, NetworkSnapshot } from "../../types/network";
import type { HomeTopoNode } from "../../engine/api/controlPlaneApi";
import { phoneTree } from "../../components/observe/topologyLayout";
import { measuredRates, type TopoEdge, type TopoNode } from "./topologyTypes";

export type HomeZoneScope = "all" | "upstairs" | "downstairs" | "fttr" | "vps";

export interface BuildHomeFlowInput {
  homeTree: HomeTopoNode;
  snap: NetworkSnapshot;
  zoneScope: HomeZoneScope;
  bandFilter: "all" | "wired" | "5g" | "2.4g" | "iot";
  query: string;
  showOnline: boolean;
  showOffline: boolean;
  onlyActiveRate: boolean;
  collapsed: Record<string, boolean>;
  narrow: boolean;
  orientation: "horizontal" | "vertical";
}

interface FlowNodeSpec {
  id: string;
  title: string;
  subtitle?: string;
  telemetryText?: string;
  badge?: string;
  badgeColor?: string;
  badgeIcon?: TopoNode["badgeIcon"];
  kind: TopoNode["kind"];
  carrierId?: string;
  rxMbps?: number;
  txMbps?: number;
  online: boolean;
  clientId?: string;
  machineId?: string;
  collapsibleKey?: string;
  collapsedCount?: number;
  isCollapsed?: boolean;
  isWirelessMesh?: boolean;
  children: FlowNodeSpec[];
}

function isPrimaryGatewayNode(n: HomeTopoNode, gatewayIp?: string): boolean {
  if (n.id === "gateway") return true;
  if (gatewayIp && n.host && n.host === gatewayIp) return true;
  return false;
}

function mapHomeKindToGlyph(n: HomeTopoNode, gatewayIp?: string): TopoNode["kind"] {
  if (n.kind === "internet") return "isp";
  if (isPrimaryGatewayNode(n, gatewayIp)) return "gateway";
  if (n.kind === "modem" || n.kind === "router") return "router-ap";
  if (n.kind === "ap") return "ap";
  if (n.kind === "switch") return "ethernet-adapter";
  if (n.kind === "nas") return "drive";
  if (n.kind === "vps") return "proxy-node";
  if (n.kind === "server") return "pc-tower";
  if (n.kind === "group") return "ssid";
  const low = `${n.name} ${n.id} ${n.role || ""}`.toLowerCase();
  if (n.kind === "phone") return low.includes("iphone") ? "iphone" : "phone";
  if (n.kind === "desktop") {
    if (low.includes("macbook") || low.includes("mbp")) return "macbook";
    if (low.includes("mac")) return "mac-mini";
    return "laptop";
  }
  return "laptop";
}

function buildTelemetryText(n: HomeTopoNode): string | undefined {
  const parts: string[] = [];
  if (typeof n.latencyMs === "number" && n.online) parts.push(`${Math.round(n.latencyMs)}ms`);
  if (typeof n.tempC === "number" && n.tempC > 0) parts.push(`${Math.round(n.tempC)}°C`);
  const nics = n.interfaceCount ?? n.interfaces?.length ?? 0;
  if (nics >= 2) parts.push(tr("{0} 网口", nics));
  if (parts.length === 0 && n.host) parts.push(n.host);
  return parts.length > 0 ? parts.slice(0, 2).join(" · ") : undefined;
}

function matchesSearch(n: HomeTopoNode, q: string): boolean {
  if (!q) return true;
  const hay = `${n.name} ${n.id} ${n.role || ""} ${n.host || ""} ${n.group || ""} ${n.kind}`.toLowerCase();
  if (hay.includes(q)) return true;
  return (n.children ?? []).some((c) => matchesSearch(c, q));
}

function clientMatchesBand(c: ClientDevice | undefined, bandFilter: BuildHomeFlowInput["bandFilter"]): boolean {
  if (bandFilter === "all") return true;
  return c?.band === bandFilter;
}

function buildClientLookup(clients: ClientDevice[]) {
  const byIp = new Map<string, ClientDevice>();
  const byName = new Map<string, ClientDevice>();
  for (const c of clients) {
    if (c.ip) byIp.set(c.ip, c);
    if (c.name) byName.set(c.name.toLowerCase(), c);
    if (c.alias) byName.set(c.alias.toLowerCase(), c);
    if (c.hostname) byName.set(c.hostname.toLowerCase(), c);
  }
  return (n: HomeTopoNode): ClientDevice | undefined => {
    if (n.host && byIp.has(n.host)) return byIp.get(n.host);
    if (n.interfaces) {
      for (const iface of n.interfaces) {
        if (iface.ip && byIp.has(iface.ip)) return byIp.get(iface.ip);
      }
    }
    return byName.get(n.name.toLowerCase()) ?? byName.get(n.id.toLowerCase());
  };
}

function pruneTreeByZone(root: HomeTopoNode, zoneScope: HomeZoneScope, gatewayIp?: string): HomeTopoNode {
  if (zoneScope === "all") return root;
  const filterChildren = (n: HomeTopoNode): HomeTopoNode => {
    const raw = n.children ?? [];
    if (n.kind === "modem" || n.kind === "internet") {
      const kept: HomeTopoNode[] = [];
      for (const c of raw) {
        if (c.kind === "modem") {
          kept.push(filterChildren(c));
          continue;
        }
        const isGw = isPrimaryGatewayNode(c, gatewayIp);
        const isSecRouter = c.kind === "router" && !isGw;
        if (zoneScope === "fttr") {
          if (c.kind === "ap" || (!isGw && !isSecRouter)) kept.push(c);
        } else if (zoneScope === "upstairs") {
          if (isGw) kept.push(c);
        } else if (zoneScope === "downstairs") {
          if (isSecRouter) kept.push(c);
        } else if (zoneScope === "vps") {
          if (isGw) {
            kept.push({
              ...c,
              children: (c.children ?? []).filter((gc) => gc.id === "group-cloud-egress" || gc.kind === "vps"),
            });
          }
        }
      }
      return { ...n, children: kept };
    }
    return n;
  };
  return filterChildren(root);
}

function buildFlowSpec(
  node: HomeTopoNode,
  input: BuildHomeFlowInput,
  findClient: (n: HomeTopoNode) => ClientDevice | undefined,
  depth: number,
  q: string,
  forceExpand: boolean,
): FlowNodeSpec | null {
  const { snap, collapsed, showOnline, showOffline, onlyActiveRate, bandFilter, zoneScope } = input;
  const gwIp = snap.router.gatewayIp;
  const isGw = isPrimaryGatewayNode(node, gwIp);
  const isSecRouter = node.kind === "router" && !isGw;
  const isStructural = node.kind === "internet" || node.kind === "modem" || node.kind === "router" || isGw || node.kind === "group";

  if (q && !isStructural && !matchesSearch(node, q)) return null;

  const matchedClient = findClient(node);
  const hasChildren = (node.children?.length ?? 0) > 0;

  if (!isStructural && !hasChildren) {
    if (node.online ? !showOnline : !showOffline) return null;
    if (onlyActiveRate) {
      const rateSum = (matchedClient?.rxMbps ?? 0) + (matchedClient?.txMbps ?? 0);
      if (rateSum < 0.02) return null;
    }
    if (bandFilter !== "all" && !clientMatchesBand(matchedClient, bandFilter)) return null;
  }

  // Determine collapse key & default state:
  // - Wired backbone, VPS egress, and primary-gateway APs default collapsed (+)
  // - Secondary routers (e.g. R4S downstairs) default EXPANDED so downstairs is immediately visible!
  let collapsibleKey: string | undefined;
  let defaultCollapsed = false;
  if (node.id === "group-wired-backbone") {
    collapsibleKey = "home:wired";
    defaultCollapsed = bandFilter !== "wired";
  } else if (node.id === "group-cloud-egress") {
    collapsibleKey = "home:vps";
    defaultCollapsed = zoneScope !== "vps";
  } else if (node.kind === "ap" && hasChildren && depth >= 3) {
    collapsibleKey = `home:ap:${node.id}`;
    defaultCollapsed = bandFilter === "all";
  } else if (isSecRouter && hasChildren) {
    collapsibleKey = `home:router:${node.id}`;
    defaultCollapsed = false;
  }

  const allChildSpecs: FlowNodeSpec[] = [];
  for (const child of node.children ?? []) {
    const built = buildFlowSpec(child, input, findClient, depth + 1, q, forceExpand);
    if (built) allChildSpecs.push(built);
  }

  if (node.kind === "group" && allChildSpecs.length === 0) return null;

  const isCollapsed =
    collapsibleKey && !forceExpand
      ? (collapsibleKey in collapsed ? collapsed[collapsibleKey] : defaultCollapsed)
      : false;
  const visibleChildren = isCollapsed ? [] : allChildSpecs;

  // Aggregate live throughput rates
  let rxMbps = matchedClient?.rxMbps;
  let txMbps = matchedClient?.txMbps;
  if (node.kind === "internet" || node.kind === "modem" || isGw) {
    rxMbps = snap.router.wan1DownMbps;
    txMbps = snap.router.wan1UpMbps;
  } else if (rxMbps == null && txMbps == null && allChildSpecs.length > 0) {
    const agg = measuredRates(allChildSpecs);
    rxMbps = agg.rxMbps;
    txMbps = agg.txMbps;
  }

  const glyphKind = mapHomeKindToGlyph(node, gwIp);
  let title = node.name;
  let badge: string | undefined;
  let badgeColor: string | undefined;
  let badgeIcon: TopoNode["badgeIcon"];

  if (node.id === "internet") {
    title = "Internet (WAN)";
  } else if (node.id === "group-wired-backbone") {
    title = tr("有线直连 (ETH)");
    badge = tr("有线直连 (ETH)");
    badgeColor = "var(--u5-blue)";
    badgeIcon = "wired";
  } else if (node.id === "group-cloud-egress") {
    title = tr("云端出口 VPS");
    badge = tr("云端出口 VPS");
    badgeColor = "var(--u5-ok)";
    badgeIcon = "wifi";
  } else if (node.kind === "group") {
    badge = node.name;
    badgeColor = "var(--u5-blue)";
    badgeIcon = "wifi";
  }

  const subtitle =
    node.kind === "modem" && node.host
      ? node.host
      : node.kind === "ap" && node.host
        ? node.host
        : node.kind === "router" && !isGw && node.host
          ? node.host
          : undefined;

  return {
    id: node.id === "internet" ? "isp" : node.id,
    title,
    subtitle,
    telemetryText: rxMbps == null && txMbps == null ? buildTelemetryText(node) : undefined,
    badge,
    badgeColor,
    badgeIcon,
    kind: glyphKind,
    carrierId: node.kind === "internet" ? snap.router.ispCarrierId : undefined,
    rxMbps,
    txMbps,
    online: node.online,
    clientId: matchedClient?.id,
    machineId: node.machineId,
    collapsibleKey: allChildSpecs.length > 0 ? collapsibleKey : undefined,
    collapsedCount: allChildSpecs.length > 0 ? allChildSpecs.length : undefined,
    isCollapsed: allChildSpecs.length > 0 && collapsibleKey ? isCollapsed : undefined,
    children: visibleChildren,
  };
}

function layoutTreeRecursive(
  spec: FlowNodeSpec,
  depth: number,
  cursorRef: { pos: number },
  isVertical: boolean,
  pitch: number,
  branchGap: number,
  depths: number[],
  outNodes: TopoNode[],
  outEdges: TopoEdge[],
): { node: TopoNode; spread: number } {
  const depthCoord = depths[Math.min(depth, depths.length - 1)] + Math.max(0, depth - (depths.length - 1)) * (isVertical ? 155 : 220);

  let spread: number;
  const placedChildren: TopoNode[] = [];

  if (spec.children.length === 0) {
    spread = cursorRef.pos;
    cursorRef.pos += pitch;
  } else {
    const childSpreads: number[] = [];
    spec.children.forEach((child, idx) => {
      if (idx > 0 && (child.children.length > 0 || spec.children[idx - 1].children.length > 0)) {
        cursorRef.pos += branchGap;
      }
      const res = layoutTreeRecursive(child, depth + 1, cursorRef, isVertical, pitch, branchGap, depths, outNodes, outEdges);
      placedChildren.push(res.node);
      childSpreads.push(res.spread);
    });
    spread = (Math.min(...childSpreads) + Math.max(...childSpreads)) / 2;
  }

  const x = isVertical ? spread : depthCoord;
  const y = isVertical ? depthCoord : spread;

  const topoNode: TopoNode = {
    id: spec.id,
    x,
    y,
    title: spec.title,
    subtitle: spec.subtitle,
    telemetryText: spec.telemetryText,
    badge: spec.badge,
    badgeColor: spec.badgeColor,
    badgeIcon: spec.badgeIcon,
    kind: spec.kind,
    carrierId: spec.carrierId,
    rxMbps: spec.rxMbps,
    txMbps: spec.txMbps,
    online: spec.online,
    clientId: spec.clientId,
    machineId: spec.machineId,
    collapsibleKey: spec.collapsibleKey,
    collapsedCount: spec.collapsedCount,
    isCollapsed: spec.isCollapsed,
  };
  outNodes.push(topoNode);

  const outOffset = (n: TopoNode) => {
    if (n.kind === "ssid") return isVertical ? 38 : 84;
    if (n.kind === "gateway") return isVertical ? 52 : 56;
    return isVertical ? 44 : 36;
  };
  const inOffset = (n: TopoNode) => {
    if (n.kind === "ssid") return isVertical ? 26 : 84;
    if (n.kind === "gateway") return isVertical ? 34 : 46;
    return isVertical ? 34 : 34;
  };

  for (const childNode of placedChildren) {
    outEdges.push({
      id: `e-${topoNode.id}-${childNode.id}`,
      from: topoNode.id,
      to: childNode.id,
      x1: isVertical ? topoNode.x : topoNode.x + outOffset(topoNode),
      y1: isVertical ? topoNode.y + outOffset(topoNode) : topoNode.y - 14,
      x2: isVertical ? childNode.x : childNode.x - inOffset(childNode),
      y2: isVertical ? childNode.y - inOffset(childNode) : childNode.y - 14,
      rxMbps: childNode.rxMbps,
      txMbps: childNode.txMbps,
    });
  }

  return { node: topoNode, spread };
}

export function buildHomeFlowGraph(input: BuildHomeFlowInput) {
  const isVertical = input.orientation === "vertical";
  const q = input.query.trim().toLowerCase();
  const forceExpand = Boolean(q) || input.bandFilter !== "all" || input.onlyActiveRate || (input.showOffline && !input.showOnline);
  const findClient = buildClientLookup(input.snap.clients);
  const pruned = pruneTreeByZone(input.homeTree, input.zoneScope, input.snap.router.gatewayIp);
  const rootSpec = buildFlowSpec(pruned, input, findClient, 0, q, forceExpand);

  const outNodes: TopoNode[] = [];
  const outEdges: TopoEdge[] = [];

  if (rootSpec) {
    const cursorRef = { pos: isVertical ? 96 : 68 };
    const pitch = isVertical ? 148 : 94;
    const branchGap = isVertical ? 32 : 24;
    const depths = isVertical ? [58, 200, 355, 515, 675, 830] : [92, 290, 505, 735, 965, 1185];
    layoutTreeRecursive(rootSpec, 0, cursorRef, isVertical, pitch, branchGap, depths, outNodes, outEdges);
  }

  const right = outNodes.reduce((m, n) => Math.max(m, n.x), 310);
  const bottom = outNodes.reduce((m, n) => Math.max(m, n.y), 360);
  const sized = input.narrow
    ? phoneTree(outNodes, outEdges, isVertical)
    : isVertical
      ? { canvasW: Math.max(820, Math.round(right + 120)), canvasH: Math.max(460, Math.round(bottom + 110)) }
      : { canvasW: Math.max(920, Math.round(right + 140)), canvasH: Math.max(460, Math.round(bottom + 84)) };

  return { nodes: outNodes, edges: outEdges, right, ...sized };
}
