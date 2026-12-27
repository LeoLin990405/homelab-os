import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createServer } from "vite";

let flow;
let stats;
let types;
let vite;
test.before(async () => {
  vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  flow = await vite.ssrLoadModule("/src/features/topology/flowTube.ts");
  types = await vite.ssrLoadModule("/src/features/topology/topologyTypes.ts");
  stats = await vite.ssrLoadModule("/src/features/clients/latencyStats.ts");
});
test.after(() => vite.close());

const read = (p) => readFileSync(new URL(`../${p}`, import.meta.url), "utf8");
const edge = (from, to, x1, y1, x2, y2) => ({ id: `${from}-${to}`, from, to, x1, y1, x2, y2 });

test("topology tubes are evenly sampled and run on behind a device to its fork", () => {
  const [trunk, leaf] = flow.buildTubes([edge("isp", "gw", 0, 0, 100, 0), edge("gw", "tv", 160, 0, 400, 200)], false, 14);
  assert.equal(trunk.path.x.at(-1), 160);
  assert.equal(leaf.path.x.at(-1), 414);
  const gaps = Array.from({ length: leaf.path.count - 1 }, (_, i) =>
    Math.hypot(leaf.path.x[i + 1] - leaf.path.x[i], leaf.path.y[i + 1] - leaf.path.y[i]));
  assert.ok(Math.max(...gaps) - Math.min(...gaps) < 0.2);
});

test("tube width follows the rate, idle links have none, and both directions stay visible", () => {
  assert.equal(flow.tubeWidth(0), 0);
  const widths = [0.001, 0.1, 5, 500].map(flow.tubeWidth);
  assert.deepEqual([...widths].sort((a, b) => a - b), widths);
  assert.ok(widths[3] <= flow.TUBE_MAX_WIDTH);
  assert.equal(flow.uploadShare(1, 0), 0);
  assert.equal(flow.uploadShare(0, 1), 1);
  assert.equal(flow.uploadShare(100, 0.01), 0.15);
});

test("a very large tree keeps the particle count bounded", () => {
  const edges = Array.from({ length: 200 }, (_, i) => edge("gw", `c${i}`, 0, 0, 300, i * 90));
  const total = flow.particleCounts(flow.buildTubes(edges, false)).reduce((a, b) => a + b, 0);
  assert.ok(total <= flow.MAX_PARTICLES);
});

test("latency summary leaves lost packets out of the averages", () => {
  assert.deepEqual(stats.summarizeLatency([1, -1, 3, -1]), { received: 2, lossPct: 50, min: 1, avg: 2, max: 3 });
  assert.deepEqual(stats.summarizeLatency([]), { received: 0, lossPct: 0, min: 0, avg: 0, max: 0 });
});

test("the latency test and the topology controls stay reachable from the interface", () => {
  for (const shell of ["Desktop", "Mobile"]) assert.match(read(`src/features/clients/ClientDetail${shell}Shell.tsx`), /<LatencyTestButton/);
  assert.match(read("src/components/UniFiFlowTopology.tsx"), /<TopologyControls[^>]*onOrientationChange=\{setOrientation\}/);
});

test("wake-on-LAN is offered only for wired devices, once", () => {
  for (const shell of ["Desktop", "Mobile"]) assert.doesNotMatch(read(`src/features/clients/ClientDetail${shell}Shell.tsx`), /唤醒/);
  assert.match(read("src/components/control/DevicePauseControls.tsx"), /\{wired && \([\s\S]*网络唤醒/);
  assert.match(read("src/features/clients/ClientDetailView.tsx"), /wired=\{client\.band === "wired"\}/);
});

test("folded access points survive a reload and bad saved data falls back to the defaults", () => {
  const got = types.restoreCollapsed('{"ap:02:00:00:00:00:01":true,"cat-iot":false,"wired":"no"}');
  assert.equal(got["ap:02:00:00:00:00:01"], true);
  assert.equal(got["cat-iot"], false);
  assert.equal(got.wired, true);
  for (const bad of [null, "null", "{", "3"]) assert.deepEqual(types.restoreCollapsed(bad), types.COLLAPSED_DEFAULT);
});

test("turning the tree fits it whole, even right after a group was opened", () => {
  assert.match(read("src/components/UniFiFlowTopology.tsx"), /userPositioned\.current = false; anchor\.current = null; \}, \[orientation,/);
});

test("resolveMachineGlyph maps known and auto-discovered devices to bespoke hardware glyphs", async () => {
  const { resolveMachineGlyph } = await vite.ssrLoadModule("/src/features/topology/homeFlowBuilder.ts");
  assert.equal(resolveMachineGlyph({ id: "modem-fttr", name: "Huawei FTTR Modem", kind: "modem" }), "fttr-modem");
  assert.equal(resolveMachineGlyph({ id: "ap-ljca503-a", name: "LJCA503 Mesh Node A", kind: "ap" }), "mesh");
  assert.equal(resolveMachineGlyph({ id: "gateway", name: "Primary Router N100", kind: "router" }), "gateway");
  assert.equal(resolveMachineGlyph({ id: "r4s", name: "NanoPi R4S", kind: "router" }), "mini-router");
  assert.equal(resolveMachineGlyph({ id: "r6s", name: "NanoPi R6S", kind: "router" }), "mini-router");
  assert.equal(resolveMachineGlyph({ id: "ap-main", name: "AX6000 AP", kind: "ap" }), "ap");
  assert.equal(resolveMachineGlyph({ id: "nas-1", name: "HA500 NAS", kind: "nas" }), "nas-tower");
  assert.equal(resolveMachineGlyph({ id: "sw-1", name: "Mercury 2.5G Switch", kind: "switch" }), "net-switch");
  assert.equal(resolveMachineGlyph({ id: "mbp-1", name: "Work-MBP", kind: "desktop" }), "macbook");
  assert.equal(resolveMachineGlyph({ id: "r4s-client-192-168-200-242", name: "LeodeMBP-2", kind: "desktop" }), "macbook");
  assert.equal(resolveMachineGlyph({ id: "r6s-client-192-168-102-150", name: "Leo-iPhone", kind: "phone" }), "iphone");
  assert.equal(resolveMachineGlyph({ id: "mac-1", name: "Mac mini", kind: "desktop" }), "mac-mini");
  assert.equal(resolveMachineGlyph({ id: "phone-1", name: "iPhone 16 Pro", kind: "phone" }), "iphone");
  assert.equal(resolveMachineGlyph({ id: "phone-2", name: "Xiaomi 15", kind: "phone" }), "phone-xiaomi");
  assert.equal(resolveMachineGlyph({ id: "srv-1", name: "Ubuntu K3s Node", kind: "server" }), "pc-tower");
});
