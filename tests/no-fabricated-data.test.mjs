import test from "node:test";
import assert from "node:assert/strict";
import { createLiveBaseSnapshot, mergeLiveTelemetry } from "../src/engine/liveAdapter.ts";
import { formatMbps } from "../src/engine/formatters.ts";
import { fmtBpsRate, fmtBytes, fmtCount, fmtGb, fmtMbps, formatClock } from "../src/lib/format.ts";
import { httpGet, HttpError, subscribeUnauthorized } from "../src/lib/http.ts";

test("missing backhaul and bufferbloat readings stay undefined instead of fabricated defaults", () => {
  const base = createLiveBaseSnapshot();
  assert.equal(base.sqm.bufferbloatGrade, undefined);
  assert.equal(base.freshness, "connecting");
  assert.equal(base.router.cpuLoadPct, undefined);
  assert.equal(base.router.tempC, undefined);
  assert.equal(base.router.powerWatts, undefined);
  assert.equal(base.router.wan1DownMbps, undefined);
  assert.equal(base.router.wan1UpMbps, undefined);
  assert.equal(base.router.memUsedGb, undefined);
  assert.equal(base.router.uptimeSec, undefined);
  assert.equal(base.tailscale.subnet, "");

  const merged = mergeLiveTelemetry(base, {
    timestamp: 1000,
    system: { wanOnline: true },
    ports: [
      { id: "eth0", status: "up-2.5g", speedMbps: 2500, duplex: "Full", rxMbps: 10, txMbps: 2, crcErrors: 0, ratesValid: true },
      { id: "eth1", status: "up-2.5g", speedMbps: 2500, duplex: "Full", rxMbps: 0, txMbps: 0, crcErrors: 0, ratesValid: false },
      { id: "eth2", status: "down", speedMbps: 0, duplex: "--", rxMbps: 0, txMbps: 0, crcErrors: 0, ratesValid: false },
    ],
    clients: [
      { mac: "AA:BB:CC:00:00:01", ip: "192.0.2.10", hostname: "unknown-dev", online: true },
      { mac: "AA:BB:CC:00:00:02", ip: "192.0.2.2", hostname: "BE6500Pro-AP", model: "AP", online: true, band: "wired", uplinkNode: "router" },
    ],
  });

  assert.equal(merged.freshness, "live");
  // Unknown client band, uplink, connection, SSID must NOT be fabricated
  const unknown = merged.clients.find((c) => c.mac === "AA:BB:CC:00:00:01");
  assert.ok(unknown);
  assert.equal(unknown.band, undefined);
  assert.equal(unknown.uplinkNodeId, undefined);
  assert.equal(unknown.connection, undefined);
  assert.equal(unknown.uplinkLabel, undefined);
  assert.equal(unknown.ssid, undefined);

  // Port peer and cableNote must NOT be hardcoded; unmeasured port rates stay undefined
  const eth1 = merged.ports.find((p) => p.id === "ETH1");
  const eth2 = merged.ports.find((p) => p.id === "ETH2");
  assert.equal(eth1?.connectedTo, undefined);
  assert.equal(eth1?.cableNote, undefined);
  assert.equal(eth1?.rxMbps, undefined);
  assert.equal(eth2?.connectedTo, undefined);

  // Missing system metrics stay undefined (never coerced to 0)
  assert.equal(merged.router.cpuLoadPct, undefined);
  assert.equal(merged.router.tempC, undefined);
  assert.equal(merged.router.wan1LatencyMs, undefined);
  assert.equal(merged.sqm.bufferbloatGrade, undefined);
});

test("canonical formatters return em-dash for missing or invalid inputs and support TB", () => {
  for (const bad of [undefined, null, Number.NaN, -1, Number.POSITIVE_INFINITY]) {
    assert.equal(fmtBytes(bad), "—");
    assert.equal(fmtMbps(bad), "—");
    assert.equal(fmtGb(bad), "—");
    assert.equal(fmtCount(bad), "—");
  }
  assert.equal(formatClock(undefined), "—");
  assert.equal(fmtBytes(0), "0 B");
  assert.equal(fmtBytes(1536), "1.5 KB");
  assert.equal(fmtBytes(2 * 1024 ** 4), "2.0 TB");
  assert.equal(fmtGb(2048), "2.00 TB");
});

test("unified http client broadcasts 401 unauthorized globally and surfaces HttpError", async (t) => {
  let unauthorizedCalls = 0;
  const unsub = subscribeUnauthorized(() => {
    unauthorizedCalls += 1;
  });
  t.after(unsub);

  t.mock.method(globalThis, "fetch", async () => new Response(JSON.stringify({ error: "需要重新登录" }), { status: 401 }));
  await assert.rejects(
    httpGet("/api/v1/protected"),
    (err) => err instanceof HttpError && err.status === 401 && err.message === "需要重新登录",
  );
  assert.equal(unauthorizedCalls, 1);
});

test("unmeasured proxy/mihomo/docker/tailscale/history/AP fields stay undefined instead of 0 or hardcoded APs", () => {
  const base = createLiveBaseSnapshot();
  assert.deepEqual(base.apNodes, []);

  // Empty payload MUST NOT fabricate 2 hardcoded AP nodes
  const emptyMerge = mergeLiveTelemetry(base, {
    timestamp: 1000,
    system: { wanOnline: true },
    ports: [],
    clients: [],
    docker: [{ id: "d1", name: "caddy", image: "caddy:2", status: "running" }],
    mihomo: {
      online: true,
      mode: "rule",
      proxies: {
        Proxy: { name: "Proxy", type: "Selector", now: "NodeA", all: ["NodeA"] },
        NodeA: { name: "NodeA", type: "Vless" },
      },
    },
    tailscale: { online: true },
    history: [{ ts: 1000, downMbps: 10, upMbps: 5 }],
  });

  assert.deepEqual(emptyMerge.apNodes, []);
  const nodeA = emptyMerge.usNodes.find((n) => n.name === "NodeA");
  assert.ok(nodeA);
  assert.equal(nodeA.latencyMs, undefined);
  assert.equal(nodeA.lossPct, undefined);
  assert.equal(nodeA.status, "unknown");

  assert.equal(emptyMerge.mihomo.memoryMb, undefined);
  assert.equal(emptyMerge.mihomo.activeConnections, undefined);
  assert.equal(emptyMerge.mihomo.proxyTrafficGb, undefined);
  assert.equal(emptyMerge.mihomo.directTrafficGb, undefined);
  assert.equal(emptyMerge.mihomo.proxyRateMbps, undefined);

  assert.equal(emptyMerge.docker[0].cpuPct, undefined);
  assert.equal(emptyMerge.docker[0].memMb, undefined);

  assert.equal(emptyMerge.tailscale.peersOnline, undefined);
  assert.equal(emptyMerge.tailscale.rxMbps, undefined);

  assert.equal(emptyMerge.throughputHistory[0]?.latencyMs, undefined);

  // Full merge with flows marks flowsFreshness = "live"; compact merge without flows marks flowsFreshness = "stale"
  const fullMerge = mergeLiveTelemetry(emptyMerge, {
    timestamp: 1002,
    system: { wanOnline: true },
    mihomo: {
      online: true,
      flows: [{ id: "f1", sourceIp: "192.0.2.10", dest: "example.com", port: 443, chain: "DIRECT", network: "tcp", rule: "MATCH", downloadMb: 1, uploadMb: 0.5 }],
    },
  });
  assert.equal(fullMerge.flowsFreshness, "live");
  assert.equal(fullMerge.flows.length, 1);

  const compactMerge = mergeLiveTelemetry(fullMerge, {
    timestamp: 1004,
    compact: true,
    system: { wanOnline: true },
    mihomo: { online: true },
  });
  assert.equal(compactMerge.flowsFreshness, "stale");
  assert.equal(compactMerge.flows.length, 1);

  // fmtBpsRate and formatMbps never fabricate "0" or "NaN Mbps"
  assert.equal(fmtBpsRate(undefined), "");
  assert.equal(fmtBpsRate(0), "");
  assert.equal(fmtBpsRate(-5), "");
  assert.equal(fmtBpsRate(undefined, "—"), "—");
  assert.equal(formatMbps(Number.NaN), "—");
});
