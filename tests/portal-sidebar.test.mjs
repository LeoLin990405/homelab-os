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
  helpers = await vite.ssrLoadModule("/src/features/portal/portalSidebarHelpers.ts");
});

test.after(() => vite.close());

test("buildUnifiedPortalGroups merges WEB, GUI, and SSH under one machine per functional group", () => {
  const apps = [
    { id: "gateway-luci", hostId: "n100", name: "Main Router LuCI", group: "router", icon: "router", online: true, proxyPath: "/embed/gateway-luci/", directUrl: "http://192.0.2.1/", recommendedMode: "proxy" },
    { id: "n100-adguard", hostId: "n100", name: "AdGuardHome DNS", group: "路由与网络", icon: "router", online: true, proxyPath: "/embed/n100-adguard/", directUrl: "http://192.0.2.1:3003/", recommendedMode: "proxy" },
    { id: "ha500", hostId: "ha500", name: "飞牛 NAS HA500", group: "NAS 与存储", icon: "nas", online: true, proxyPath: "/embed/ha500/", directUrl: "https://ha500.ts.net/", recommendedMode: "direct" },
    { id: "z2m", name: "Zigbee2MQTT", group: "iot", icon: "app", online: true, proxyPath: "/embed/z2m/", directUrl: "http://192.0.2.10:8082/", recommendedMode: "proxy" },
  ];
  const termHosts = [
    { id: "n100", name: "楼上主路由 N100", group: "Router", os: "openwrt", online: true, isLocalGateway: true },
    { id: "ha500", name: "飞牛 NAS HA500", group: "NAS 与存储", os: "linux", online: true, hasDesktop: true, crossdeskId: "168048299" },
    { id: "m4a", name: "Mac mini M4a", group: "桌面与分身", os: "macos", online: true, hasDesktop: true, crossdeskId: "369868521" },
    { id: "vps-1", name: "VPS Node", group: "云端 VPS", os: "linux", online: true },
  ];
  const desktopHosts = [
    { id: "ha500", name: "飞牛 NAS HA500", group: "NAS 与存储", os: "linux", online: true, crossdeskId: "168048299" },
    { id: "m4a", name: "Mac mini M4a", group: "桌面与分身", os: "macos", online: true, crossdeskId: "369868521" },
  ];

  const groups = helpers.buildUnifiedPortalGroups({ apps, termHosts, desktopHosts });
  assert.deepEqual(
    groups.map((g) => g.groupKey),
    ["路由与网络", "NAS 与存储", "桌面与分身", "智能家居与能耗", "云端 VPS"],
  );

  // N100 stacks LuCI WEB + AdGuard WEB + SSH vertically under one machine
  const n100 = groups[0].machines.find((m) => m.key === "n100");
  assert.ok(n100);
  assert.deepEqual(
    n100.entries.map((e) => [e.badge, e.label]),
    [
      ["WEB", "LuCI 控制台"],
      ["WEB", "AdGuardHome DNS"],
      ["SSH", "免密终端"],
    ],
  );

  // HA500 stacks WEB + CrossDesk GUI + SSH vertically under one machine
  const ha500 = groups[1].machines.find((m) => m.key === "ha500");
  assert.ok(ha500);
  assert.deepEqual(
    ha500.entries.map((e) => [e.badge, e.tabId]),
    [
      ["WEB", "ha500"],
      ["GUI", "desktop:ha500"],
      ["SSH", "term:ha500"],
    ],
  );

  // M4a stacks GUI + SSH vertically
  const m4a = groups[2].machines.find((m) => m.key === "m4a");
  assert.ok(m4a);
  assert.deepEqual(
    m4a.entries.map((e) => e.badge),
    ["GUI", "SSH"],
  );

  // Kind filter isolates only GUI entries
  const guiOnly = helpers.buildUnifiedPortalGroups({ apps, termHosts, desktopHosts, kindFilter: "gui" });
  assert.deepEqual(
    guiOnly.flatMap((g) => g.machines.map((m) => m.key)),
    ["ha500", "m4a"],
  );
});
