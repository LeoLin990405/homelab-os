import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

let helpers;
let vite;

test.before(async () => {
  vite = await createServer({
    configFile: false,
    appType: "custom",
    optimizeDeps: { noDiscovery: true },
    esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  helpers = await vite.ssrLoadModule("/src/features/energy/energyHelpers.ts");
});

test.after(() => vite.close());

test("energy formatters render watts, kWh, and currency cleanly", () => {
  assert.equal(helpers.formatPowerW(666.85), "666.9 W");
  assert.equal(helpers.formatPowerW(4.25), "4.25 W");
  assert.equal(helpers.formatPowerW(undefined), "-");
  assert.equal(helpers.formatKwh(887.04), "887.0 kWh");
  assert.equal(helpers.formatKwh(15.82), "15.82 kWh");
  assert.equal(helpers.formatCurrency(326.49, "¥"), "¥326.49");
});

test("sortPlugsByPower and buildPlugShareSegments rank plugs and compute shares", () => {
  const plugs = [
    { id: "p2", alias: "NAS Rack", state: "ON", powerW: 120, voltageV: 230, currentA: 0.5, energyKwh: 100, todayKwh: 1, estDailyKwh: 2.88, estDailyCost: 1.96, sharePct: 0 },
    { id: "p1", alias: "Main Rack", state: "ON", powerW: 360, voltageV: 230, currentA: 1.5, energyKwh: 400, todayKwh: 3, estDailyKwh: 8.64, estDailyCost: 5.88, sharePct: 75 },
  ];
  const sorted = helpers.sortPlugsByPower(plugs);
  assert.deepEqual(sorted.map((p) => p.id), ["p1", "p2"]);
  const segs = helpers.buildPlugShareSegments(plugs);
  assert.equal(segs[0].id, "p1");
  assert.equal(segs[0].sharePct, 75);
  assert.equal(segs[1].id, "p2");
  assert.equal(segs[1].sharePct, 25);

  const cascaded = [
    { id: "root", alias: "Master", state: "ON", powerW: 260, voltageV: 230, currentA: 1.1, energyKwh: 500, todayKwh: 2, estDailyKwh: 6.24, estDailyCost: 4.24, sharePct: 100 },
    { id: "sub1", alias: "Sub 1", parentId: "root", parentAlias: "Master", excludedFromTotal: true, state: "ON", powerW: 220, voltageV: 230, currentA: 0.9, energyKwh: 400, todayKwh: 1.8, estDailyKwh: 5.28, estDailyCost: 3.59, sharePct: 84.6 },
  ];
  const dedupSegs = helpers.buildPlugShareSegments(cascaded);
  assert.deepEqual(dedupSegs.map((s) => s.id), ["root"]);
  assert.equal(dedupSegs[0].sharePct, 100);
});

test("buildPowerTrendGeometry handles empty, single-point, and multi-point histories", () => {
  const empty = helpers.buildPowerTrendGeometry([]);
  assert.equal(empty.count, 0);
  assert.equal(empty.linePath, "");

  const single = helpers.buildPowerTrendGeometry([{ at: 1798377000000, totalPowerW: 500, totalEnergyKwh: 100 }]);
  assert.equal(single.count, 1);
  assert.match(single.linePath, /^M8,/);
  assert.match(single.areaPath, /Z$/);

  const multi = helpers.buildPowerTrendGeometry([
    { at: 1798377000000, totalPowerW: 400, totalEnergyKwh: 100 },
    { at: 1798380600000, totalPowerW: 600, totalEnergyKwh: 100.5 },
    { at: 1798384200000, totalPowerW: 500, totalEnergyKwh: 101.0 },
  ]);
  assert.equal(multi.count, 3);
  assert.equal(multi.minW, 400);
  assert.equal(multi.maxW, 600);
  assert.equal(multi.avgW, 500);
  assert.equal(multi.latestW, 500);
  assert.match(multi.linePath, /^M.*L.*L/);
});

test("resolveSmartHomePortalTargets matches Zigbee2MQTT, XZG, and Home Assistant apps", () => {
  const apps = [
    { id: "zigbee2mqtt", name: "Zigbee2MQTT", group: "services", icon: "app", online: true, proxyPath: "/p/z2m", directUrl: "http://example.local:8080", recommendedMode: "proxy" },
    { id: "xzg-gw", name: "XZG Zigbee Coordinator", group: "router", icon: "router", online: true, proxyPath: "/p/xzg", directUrl: "http://example.local", recommendedMode: "proxy" },
    { id: "home-assistant", name: "Home Assistant", group: "services", icon: "app", online: true, proxyPath: "/p/ha", directUrl: "http://example.local:8123", recommendedMode: "proxy" },
  ];
  const targets = helpers.resolveSmartHomePortalTargets(apps);
  assert.deepEqual(
    targets.map((t) => [t.key, t.appId]),
    [
      ["z2m", "zigbee2mqtt"],
      ["xzg", "xzg-gw"],
      ["ha", "home-assistant"],
    ],
  );
});
