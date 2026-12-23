import { leafOf } from "./proxy.ts";
import { HOUR, T0, noise, rnd, round, seedOf, stamp } from "./util.ts";

interface Run { id: string; type: string; timestamp: string; tsMs: number; downMbps: number; upMbps: number | null; [key: string]: unknown }
const SERVER = "Springfield / Example Fiber";
const ramp = (top: number, count: number, seed: number): Array<{ ms: number; mbps: number }> =>
  Array.from({ length: count }, (_, k) => ({ ms: 200 * (k + 1), mbps: round(top * (1 - Math.exp(-(k + 1) / 5)) * (0.94 + 0.1 * rnd(seed, k))) }));

let nextId = 0;
const run = (type: string, ts: number, down: number, up: number, latencyMs: number, jitterMs: number, target: string, extra: Record<string, unknown> = {}): Run => ({
  id: `sp${nextId++}`, type, timestamp: stamp(ts), tsMs: ts, downMbps: round(down), upMbps: round(up), latencyMs, jitterMs, target, device: "HomeLab Demo",
  downBytes: Math.round(down * 1e6), upBytes: Math.round(up * 1e6), downSamples: ramp(down, 40, nextId), upSamples: ramp(up, 40, nextId + 99), ...extra,
});
let runs: Run[] = Array.from({ length: 14 }, (_, i) => run("wan", T0 - (i + 0.4) * 5.3 * HOUR, 905 + 40 * rnd(500, i), 88 + 5 * rnd(501, i), round(4 + rnd(502, i)), 0.3, SERVER, { source: "speedtest-go" }));

export const speedRuns = (): Record<string, unknown> => ({ ok: true, items: runs });
export const lastSpeedRun = (): Record<string, unknown> => {
  const r = runs.find((x) => x.type === "wan");
  return r ? { hasResult: true, downMbps: r.downMbps, upMbps: r.upMbps, latencyMs: r.latencyMs, jitterMs: r.jitterMs, server: SERVER, isp: "Example Fiber", timestamp: r.timestamp } : { hasResult: false };
};
export function addSpeedRun(item: Record<string, unknown>): Record<string, unknown> {
  runs = [{ ...item, id: `sp${nextId++}`, timestamp: stamp(Date.now()), tsMs: Date.now() } as Run, ...runs];
  return speedRuns();
}
export function clearSpeedRuns(q: URLSearchParams): Record<string, unknown> {
  runs = q.get("id") ? runs.filter((r) => r.id !== q.get("id")) : [];
  return speedRuns();
}

/** Plays a speed test the way the gateway streams one. Returns a function that stops it. */
export function playSpeedTest(url: URL, send: (frame: Record<string, unknown>) => void): () => void {
  const node = url.pathname.includes("proxy-speedtest") ? (url.searchParams.get("node") ?? "") : "";
  const leaf = node ? leafOf(node) : "", seed = seedOf(node + Date.now()), r = (i: number): number => rnd(seed, i);
  const down = node ? 240 + 380 * r(1) : 905 + 40 * r(1), up = node ? 42 + 40 * r(2) : 88 + 5 * r(2), latency = round(node ? 38 + 120 * r(3) : 4 + r(3)), jitter = round(node ? 1 + 3 * r(4) : 0.3);
  const DOWN_MS = 6000, UP_MS = 4000, START = 900;
  const timers: number[] = [];
  const at = (ms: number, f: () => void): void => { timers.push(window.setTimeout(f, ms)); };
  for (let i = 0; i < 4; i++) at(150 + i * 160, () => send({ phase: "ping", ms: round(latency * (0.95 + 0.1 * r(10 + i))), ...(node ? { resolvedNode: leaf } : {}) }));
  if (node) at(START - 60, () => send({ phase: "ping_done", latencyMs: latency, resolvedNode: leaf }));
  const curve = (phase: string, top: number, total: number, from: number, s: number): void => {
    for (let ms = 100; ms <= total; ms += 100) at(from + ms, () => send({ phase, ms, mbps: round(top * (1 - Math.exp((-ms / total) * 5.2)) * (0.955 + 0.075 * noise(seed ^ s, ms / 300))) }));
  };
  curve("down", down, DOWN_MS, START, 1);
  curve("up", up, UP_MS, START + DOWN_MS + 200, 2);
  at(START + DOWN_MS + UP_MS + 500, () => {
    runs = [run(node ? "proxy" : "wan", Date.now(), down, up, latency, jitter, node || SERVER, { source: node ? "cloudflare" : "speedtest-go" }), ...runs];
    send({ phase: "done", resolvedNode: leaf || undefined, throughputOk: true, routed: true, result: { downMbps: round(down), upMbps: round(up), latencyMs: latency, jitterMs: jitter, server: node ? undefined : SERVER } });
  });
  return () => timers.forEach(clearTimeout);
}
