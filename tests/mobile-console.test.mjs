import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { createLiveBaseSnapshot } from "../src/engine/liveAdapter.ts";

let vite;
const component = name => vite.ssrLoadModule("/src/components/" + name + ".tsx");
const render = (type, props) => renderToStaticMarkup(createElement(type, props));
const read = path => readFileSync(new URL("../" + path, import.meta.url), "utf8");

test.before(async () => {
  vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
});
test.after(() => vite.close());

test("topology groups and access points aggregate each direction without inventing zero traffic", async () => {
  const { measuredRates } = await component("UniFiFlowTopology");
  const one = measuredRates([{ txMbps: 0 }, { rxMbps: undefined, txMbps: 3 }]);
  const two = measuredRates([{ txMbps: 0 }]);
  assert.deepEqual(two, { rxMbps: undefined, txMbps: 0 });
  assert.deepEqual(measuredRates([one, two]), { rxMbps: undefined, txMbps: 3 });
  assert.deepEqual(measuredRates([one, { rxMbps: 0 }]), { rxMbps: 0, txMbps: 3 });
});

test("canvas owns pinch zoom and leaves system zoom enabled elsewhere", async () => {
  const { isCanvasPinch, pinchScale, UniFiFlowTopology } = await component("UniFiFlowTopology");
  const canvas = { contains: target => target === "node" || target === "diagram" };
  const touches = (...targets) => targets.map(target => ({ target }));
  assert.equal(isCanvasPinch(canvas, touches("node", "diagram")), true);
  assert.equal(isCanvasPinch(canvas, touches("diagram", "header")), false);
  assert.equal(isCanvasPinch(canvas, touches("header", "node")), false);
  assert.equal(isCanvasPinch(canvas, touches("diagram")), false);
  assert.equal(pinchScale(0.4, 50, 125), 1);
  assert.equal(pinchScale(1, 60, 1), 0.24);
  assert.equal(pinchScale(1, 60, 1000), 2.5);
  assert.equal(pinchScale(1, 0, 55), 1);
  const view = render(UniFiFlowTopology, { snap: createLiveBaseSnapshot(), bandFilter: "all", query: "" });
  assert.match(view, /aria-label="网络拓扑画布" style="touch-action:pan-x pan-y/);
  assert.doesNotMatch(read("index.html"), /user-scalable=no|maximum-scale=1[^\d]/);
  assert.doesNotMatch(read("index.html"), /fonts\.google/);
});

test("every destination on the Pacific-centered map has a visible endpoint", async () => {
  const { world } = await vite.ssrLoadModule("/src/data/trafficMap.ts");
  for (const [code, [x, y]] of Object.entries(world)) {
    assert.ok(x >= 0 && x < 1000 && y >= 0 && y <= 402, code);
  }
  for (const code of ["GF", "GP", "MQ"]) assert.ok(world[code][0] > 900, code);
});

test("regional overview uses the home origin, fine lines per direction and actual destinations only", async () => {
  const { TrafficRegions } = await component("TrafficRegions");
  const { routeCount, trafficByRegion, fmtBpsRate, fmtCount } = await vite.ssrLoadModule("/src/engine/regionTraffic.ts");
  assert.deepEqual([0, 1, 16, 36, 64, 100, 1000].map(v => routeCount(v, 100)), [0, 1, 2, 3, 4, 5, 5]);
  const data = {
    window: "1h",
    summary: { totalDown: 130, totalUp: 30 },
    countries: {
      CN: { direct: 100, proxy: 4, conns: 1 },
      JP: { direct: 0, proxy: 16, conns: 200 },
      GOOGLE: { direct: 30, proxy: 0, conns: 1 },
      ZZ: { direct: 10, proxy: 0, conns: 1 },
    },
  };
  const { rows, unknown } = trafficByRegion(data);
  assert.equal(unknown, 40);
  assert.deepEqual(rows.map(x => x.code), ["CN", "JP"]);
  const overview = render(TrafficRegions, { data });
  assert.equal(overview.match(/data-route="direct"/g)?.length, 5);
  assert.equal(overview.match(/data-route="proxy"/g)?.length, 3);
  assert.match(overview, /家庭网关/);
  assert.match(overview, /🇨🇳.*中国.*🇯🇵.*日本/s);
  assert.equal(overview.match(/<th scope="row" class="[^"]*\bfont-normal\b[^"]*"/g)?.length, rows.length);
  assert.equal(overview.match(/\p{Regional_Indicator}{2}/gu)?.length, 2);
  assert.match(overview, /未识别 40 B/);
  assert.doesNotMatch(overview, /GOOGLE|NaN|Infinity/);
  const empty = render(TrafficRegions, { data: { ...data, countries: null } });
  assert.doesNotMatch(empty, /data-route=/);
  assert.match(empty, /暂无可定位流量.*未识别 160 B/s);
  const many = { ...data, countries: Object.fromEntries(["CN", "US", "JP", "HK", "DE", "FR"].map(k => [k, { direct: 10, proxy: 10, conns: 4 }])) };
  const page = render(TrafficRegions, { data: many });
  assert.equal(page.match(/data-route=/g)?.length, 60);
  assert.match(page, /下一页地区/);

  const rich = trafficByRegion({
    summary: { totalDown: 1200, totalUp: 300 },
    countries: {
      US: { direct: 100, proxy: 700, down: 650, up: 150, conns: 1720 },
      JP: { direct: 100, proxy: 400, down: 120, up: 30, conns: 80 },
      SG: { direct: 0, proxy: 200, conns: 45 },
    },
    countryRates: {
      US: { downBps: 250000, upBps: 50000, activeConns: 12 },
    },
    countryRatesAt: Date.now(),
  });
  assert.equal(rich.rows[0].code, "US");
  assert.equal(rich.rows[0].hasDirSplit, true);
  assert.equal(rich.rows[0].activeConns, 12);
  assert.equal(fmtBpsRate(rich.rows[0].liveDownBps), "2.0M");
  assert.equal(fmtCount(rich.rows[0].conns), "1.7K");
  assert.equal(rich.rows[1].hasDirSplit, false);
  assert.equal(rich.rows[2].hasDirSplit, false);
  const stale = trafficByRegion({
    summary: { totalDown: 800, totalUp: 0 },
    countries: { US: { direct: 0, proxy: 800, down: 800, up: 0, conns: 10 } },
    countryRates: { US: { downBps: 250000, upBps: 0, activeConns: 3 } },
    countryRatesAt: Date.now() - 30_000,
  });
  assert.equal(stale.rows[0].liveTotalBps, 0);
  assert.equal(stale.rows[0].activeConns, 0);
});
