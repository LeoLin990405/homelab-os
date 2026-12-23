import { cubicBezierWithNormal } from "./topologyInteraction";
import type { TopoEdge } from "./topologyTypes";

/** Evenly spaced points along a link, so particles keep one speed and one density all the way. */
export interface TubePath {
  length: number;
  count: number;
  x: Float32Array;
  y: Float32Array;
  nx: Float32Array;
  ny: Float32Array;
}

export interface TubeEdge {
  edge: TopoEdge;
  path: TubePath;
}

/** Total rate (Mbps) below which a link counts as idle. */
export const ACTIVE_RATE_EPS = 0.00008;
export const TUBE_MAX_WIDTH = 22;
const TUBE_MIN_WIDTH = 6;
const STEP = 3;
const BEND = 0.56;
const PARTICLES_PER_PX2 = 0.105;
export const MAX_PARTICLES = 9000;

function samplePath(points: Array<[number, number]>): TubePath {
  const dist = [0];
  for (let i = 1; i < points.length; i++) {
    dist.push(dist[i - 1] + Math.hypot(points[i][0] - points[i - 1][0], points[i][1] - points[i - 1][1]));
  }
  const length = dist[dist.length - 1];
  const count = Math.max(2, Math.ceil(length / STEP) + 1);
  const x = new Float32Array(count);
  const y = new Float32Array(count);
  const nx = new Float32Array(count);
  const ny = new Float32Array(count);
  let seg = 1;
  for (let i = 0; i < count; i++) {
    const d = (i / (count - 1)) * length;
    while (seg < points.length - 1 && dist[seg] < d) seg++;
    const [ax, ay] = points[seg - 1];
    const [bx, by] = points[seg];
    const span = dist[seg] - dist[seg - 1] || 1;
    const k = Math.min(1, Math.max(0, (d - dist[seg - 1]) / span));
    x[i] = ax + (bx - ax) * k;
    y[i] = ay + (by - ay) * k;
    nx[i] = -(by - ay) / span;
    ny[i] = (bx - ax) / span;
  }
  return { length, count, x, y, nx, ny };
}

/**
 * One tube per link. A link that feeds others runs on behind its device to the
 * point where they fork, so the flow never breaks at a device. A last link runs
 * `reach` further, up to the device itself.
 */
export function buildTubes(edges: TopoEdge[], isVertical: boolean, reach = 0): TubeEdge[] {
  const fork = new Map<string, TopoEdge>();
  for (const e of edges) if (!fork.has(e.from)) fork.set(e.from, e);
  return edges.map((edge) => {
    const { x1, y1, x2, y2 } = edge;
    const dx = (x2 - x1) * BEND;
    const dy = (y2 - y1) * BEND;
    const points: Array<[number, number]> = [];
    const steps = Math.max(12, Math.ceil(Math.hypot(x2 - x1, y2 - y1) / 5));
    for (let i = 0; i <= steps; i++) {
      const [px, py] = isVertical
        ? cubicBezierWithNormal(i / steps, x1, y1, x1, y1 + dy, x2, y2 - dy, x2, y2)
        : cubicBezierWithNormal(i / steps, x1, y1, x1 + dx, y1, x2 - dx, y2, x2, y2);
      points.push([px, py]);
    }
    const next = fork.get(edge.to);
    if (next) points.push([next.x1, next.y1]);
    else if (reach > 0) points.push(isVertical ? [x2, y2 + reach] : [x2 + reach, y2]);
    return { edge, path: samplePath(points) };
  });
}

/** 0 at a trickle, 1 near 30 Mbps and above: rates span six orders of magnitude, so the scale is logarithmic. */
export function flowIntensity(rateMbps: number): number {
  if (rateMbps <= ACTIVE_RATE_EPS) return 0;
  return Math.min(1, Math.max(0, Math.log10(rateMbps * 10000 + 1)) / 5.5);
}

export function tubeWidth(rateMbps: number): number {
  return rateMbps <= ACTIVE_RATE_EPS ? 0 : TUBE_MIN_WIDTH + (TUBE_MAX_WIDTH - TUBE_MIN_WIDTH) * flowIntensity(rateMbps);
}

/** Particles that fill each tube at its widest, scaled down together when the tree is very large. */
export function particleCounts(tubes: TubeEdge[]): number[] {
  const want = tubes.map(({ path }) => path.length * TUBE_MAX_WIDTH * PARTICLES_PER_PX2);
  const total = want.reduce((a, b) => a + b, 0);
  const scale = total > MAX_PARTICLES ? MAX_PARTICLES / total : 1;
  return want.map((n) => Math.floor(n * scale));
}

/** Share of particles moving up: follows the real split, but a direction with traffic always stays visible. */
export function uploadShare(rxMbps = 0, txMbps = 0): number {
  const total = rxMbps + txMbps;
  if (total <= 0) return 0;
  if (rxMbps <= 0) return 1;
  if (txMbps <= 0) return 0;
  return Math.min(0.85, Math.max(0.15, txMbps / total));
}
