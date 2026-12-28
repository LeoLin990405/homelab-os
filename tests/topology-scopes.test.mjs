import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

let scopeHelpers;
let flowHelpers;
let vite;

test.before(async () => {
  vite = await createServer({
    configFile: false,
    appType: "custom",
    optimizeDeps: { noDiscovery: true },
    esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  scopeHelpers = await vite.ssrLoadModule("/src/features/topology/topologyScopeHelpers.ts");
  flowHelpers = await vite.ssrLoadModule("/src/features/topology/homeFlowBuilder.ts");
});

test.after(() => vite.close());

test("extractTopologyZones counts every top-level zone cleanly and excludes leaf switches/side-routers", () => {
  const tree = {
    id: "internet",
    name: "Internet WAN",
    kind: "internet",
    online: true,
    children: [
      {
        id: "modem-fttr",
        name: "FTTR Modem",
        kind: "modem",
        host: "192.168.100.1",
        online: true,
        children: [
          { id: "ap-mesh-a", name: "Mesh A", kind: "ap", online: true },
          { id: "ap-mesh-b", name: "Mesh B", kind: "ap", online: true },
          {
            id: "gateway",
            name: "Main Router N100",
            kind: "router",
            host: "192.168.101.1",
            online: true,
            children: [
              { id: "ap-main", name: "Main AP", kind: "ap", online: true },
              {
                id: "group-wired-backbone",
                name: "Wired",
                kind: "group",
                online: true,
                children: [
                  { id: "datang", name: "Side Router", kind: "router", online: true },
                  { id: "sw-a", name: "Switch A", kind: "switch", online: true },
                  { id: "ha500", name: "HA500", kind: "nas", online: true },
                ],
              },
              {
                id: "group-cloud-egress",
                name: "VPS",
                kind: "group",
                online: true,
                children: [
                  { id: "vps-1", name: "VPS 1", kind: "vps", online: true },
                  { id: "vps-2", name: "VPS 2", kind: "vps", online: true },
                ],
              },
            ],
          },
          {
            id: "r4s",
            name: "Downstairs R4S",
            kind: "router",
            online: true,
            children: [{ id: "ap-down", name: "Down AP", kind: "ap", online: true }],
          },
        ],
      },
    ],
  };

  const zones = scopeHelpers.extractTopologyZones(tree, "192.168.101.1", {
    allLabel: "全屋全景",
    primaryFallback: "主路由",
    modemFallback: "FTTR",
    vpsLabel: "云端出口 VPS",
  });

  // Total leaves = modem(1) + 2 mesh APs + gateway(1) + ap-main(1) + 3 wired + 2 vps + r4s(1) + ap-down(1) = 12
  // Partition: upstairs(5) + r4s(2) + fttr(3) + vps(2) = 12!
  // Leaf Side Router & Switch A must NEVER appear as top-level zones.
  assert.deepEqual(
    zones.map((z) => [z.id, z.count]),
    [
      ["zone:all", 12],
      ["zone:upstairs", 5],
      ["zone:router:r4s", 2],
      ["zone:fttr", 3],
      ["zone:vps", 2],
    ],
  );

  // pruneTreeByZone("upstairs") excludes VPS group while keeping gateway + wired backbone
  const prunedUpstairs = flowHelpers.pruneTreeByZone(tree, "upstairs", "192.168.101.1");
  assert.equal(scopeHelpers.countTreeLeaves(prunedUpstairs), 6); // modem(1) + gateway(5)

  // pruneTreeByZone("vps") keeps only VPS group under gateway
  const prunedVps = flowHelpers.pruneTreeByZone(tree, "vps", "192.168.101.1");
  assert.equal(scopeHelpers.countTreeLeaves(prunedVps), 4); // modem(1) + gateway(1) + 2 vps
});
