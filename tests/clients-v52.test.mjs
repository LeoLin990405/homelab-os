import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";
import { deviceControlState, modeLabel, statusChips } from "../src/components/control/controlModel.ts";

let vite;
const idle = { available: true, armed: true, devices: [], newDevices: [], roles: {}, operator: {} };

test.before(async () => {
  vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
});
test.after(() => vite.close());

test("pause and the older LAN-only rule read as one paused state", () => {
  const status = {
    ...idle,
    devices: [
      { mac: "AA:00:00:00:00:01", name: "a", mode: "pause" },
      { mac: "AA:00:00:00:00:02", name: "b", mode: "lan" },
      { mac: "AA:00:00:00:00:03", name: "c", mode: "lan", emergencySec: 600 },
    ],
    newDevices: [{ mac: "AA:00:00:00:00:04", name: "d", randomMac: false }],
  };
  assert.equal(modeLabel("lan"), modeLabel("pause"));
  assert.equal(deviceControlState(status, "aa:00:00:00:00:01"), "paused");
  assert.equal(deviceControlState(status, "AA:00:00:00:00:02"), "paused");
  assert.equal(deviceControlState(status, "AA:00:00:00:00:03"), "lifted");
  assert.equal(deviceControlState(status, "AA:00:00:00:00:04"), "new");
  assert.equal(deviceControlState(status, "AA:00:00:00:00:05"), undefined);
  assert.deepEqual(statusChips(status).map(c => c.text).filter(t => /内网/.test(t)), []);
});

test("bluetooth rows prefer the manual alias, then the registry name with its room once, then the DID", async () => {
  const { bluetoothLabel } = await vite.ssrLoadModule("/src/components/gateway/BluetoothPanel.tsx");
  assert.equal(bluetoothLabel({ did: "blt.3.1", alias: "门口", name: "门窗传感器", room: "玄关" }), "门口");
  assert.equal(bluetoothLabel({ did: "blt.3.1", name: "门窗传感器", room: "玄关" }), "玄关 门窗传感器");
  assert.equal(bluetoothLabel({ did: "blt.3.1", name: "玄关门窗传感器", room: "玄关" }), "玄关门窗传感器");
  assert.equal(bluetoothLabel({ did: "blt.3.1", room: "玄关" }), "blt.3.1");
});
