import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { createLiveBaseSnapshot } from "../src/engine/liveAdapter.ts";

const read = (p) => readFileSync(new URL(p, import.meta.url), "utf8");

test("Phase 2 observability panels show only measured data and stop when unwatched", async (t) => {
  const vite = await createServer({
    configFile: false,
    appType: "custom",
    optimizeDeps: { noDiscovery: true },
    esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  t.after(() => vite.close());
  const load = (p) => vite.ssrLoadModule(p);

  await t.test("health requests reject expired samples", async (t) => {
    const { fetchHealthSeries } = await load("/src/components/observe/api.ts");
    const reply = { ok: true, window: "1h", now: Math.floor(Date.now() / 1000), points: [] };
    const fetch = t.mock.method(globalThis, "fetch", async () => Response.json(reply));
    assert.deepEqual(await fetchHealthSeries("1h"), reply);
    reply.now -= 600;
    assert.equal(await fetchHealthSeries("1h"), null);
    fetch.mock.mockImplementation(async () => new Response(null, { status: 503 }));
    assert.equal(await fetchHealthSeries("1h"), null);
  });

  await t.test("spotlight follows the uplink from a device to the WAN", async () => {
    const { spotlightPath } = await load("/src/components/observe/spotlight.ts");
    const nodes = [
      { id: "isp", kind: "isp", title: "电信" },
      { id: "gateway", kind: "gateway", title: "N150" },
      { id: "ap-living", kind: "ap", title: "客厅 AP" },
      { id: "ssid-a", kind: "ssid", title: "AirForce" },
      { id: "c1", kind: "phone", clientId: "c1", title: "iPhone" },
      { id: "c2", kind: "tv", clientId: "c2", title: "电视" },
    ];
    const edges = [
      { id: "e1", from: "isp", to: "gateway" },
      { id: "e2", from: "gateway", to: "ap-living" },
      { id: "e3", from: "ap-living", to: "ssid-a" },
      { id: "e4", from: "ssid-a", to: "c1" },
      { id: "e5", from: "gateway", to: "c2" },
    ];
    const path = spotlightPath(nodes, edges, "c1");
    assert.deepEqual([...path.edges].sort(), ["e1", "e2", "e3", "e4"]);
    assert.ok(!path.nodes.has("c2"));
    assert.deepEqual(path.chain, ["电信", "N150", "客厅 AP", "AirForce", "iPhone"]);
    assert.equal(spotlightPath(nodes, edges, "gone"), null, "a device outside the view dims nothing");
    assert.equal(spotlightPath(nodes, edges, null), null);
  });

  await t.test("port strip maps downstream devices and tiers load against link speed", async () => {
    const { portLoad } = await load("/src/components/N150ChassisTwin.tsx");
    const port = (over) => ({ id: "ETH1", up: true, linkUp: true, status: "up", speedMbps: 1000, ratesValid: true, rxMbps: 0, txMbps: 0, ...over });
    assert.equal(portLoad(undefined), undefined);
    assert.equal(portLoad(port({ ratesValid: false, rxMbps: 900 })), undefined, "no load tier without a real rate");
    const tiers = [port({}), port({ rxMbps: 20 }), port({ txMbps: 600 }), port({ rxMbps: 900 })].map(portLoad);
    assert.deepEqual(tiers, ["idle", "active", "busy", "hot"]);
  });

  await t.test("DNS stream marks log gaps, never shows latency, and rewrites are read-only unless writable", async () => {
    const { mergeDnsStream, DnsObservePanel, dnsStatItems } = await load("/src/components/observe/DnsObservePanel.tsx");
    const stats = { windowMin: 60, queries: 0, cached: 0, forwarded: 0, local: 0, nxdomain: 0 };
    const log = { bytes: 0, capBytes: 1, truncations: 0, foreignTruncations: 0 };
    const values = (over) => dnsStatItems({ ok: true, seq: 1, events: [], gaps: [], dropped: 0, stats, log: { ...log, ...over } }).map((i) => i.value);
    assert.deepEqual(values({ missing: true }), ["—", "—", "—", "—"], "an unreadable log is not zero queries");
    assert.deepEqual(values({ error: "permission denied" }), ["—", "—", "—", "—"]);
    assert.deepEqual(values({}), ["0", "—", "—", "0"], "a readable log keeps its measured zeros");
    assert.deepEqual(dnsStatItems(null).map((i) => i.value), ["—", "—", "—", "—"]);
    const page = (events, gaps = []) => ({ ok: true, seq: 9, events, gaps, dropped: 0, stats: {}, log: {} });
    const q = (seq, ts) => ({ seq, ts, client: "192.0.2.9", name: `h${seq}.example`, type: "A", result: "cached" });
    let rows = mergeDnsStream([], page([q(1, 1000), q(2, 3000)], [{ at: 2000, reason: "truncated" }]));
    assert.deepEqual(rows.map((r) => r.key), ["q2", "g2000truncated", "q1"]);
    rows = mergeDnsStream(rows, page([q(2, 3000), q(3, 4000)], [{ at: 2000, reason: "truncated" }]));
    assert.deepEqual(rows.map((r) => r.key), ["q3", "q2", "g2000truncated", "q1"], "replayed rows and gaps are not duplicated");
    const many = Array.from({ length: 300 }, (_, i) => q(i + 10, 5000 + i));
    assert.equal(mergeDnsStream(rows, page(many)).length, 200);
    const html = renderToStaticMarkup(createElement(DnsObservePanel, { snap: createLiveBaseSnapshot(), live: false }));
    assert.match(html, /dnsmasq 查询流/);
    const src = read("../src/components/observe/DnsObservePanel.tsx");
    assert.doesNotMatch(src, /latency|延迟|\bms\b/);
  });

  await t.test("DNS late answers replace pending rows and page gaps survive a full burst", async () => {
    const { mergeDnsStream } = await load("/src/components/observe/DnsObservePanel.tsx");
    const q = { id: 1, seq: 1, ts: 10, result: "pending" };
    const pending = mergeDnsStream([], { events: [q], gaps: null });
    const late = mergeDnsStream(pending, { events: [{ ...q, seq: 3, result: "forwarded", answer: "192.0.2.1" }], gaps: [] });
    assert.equal(late.length, 1);
    assert.equal(late[0].key, "q1");
    assert.equal(mergeDnsStream(late, { events: [q], gaps: [] })[0].query.answer, "192.0.2.1");
    const events = Array.from({ length: 200 }, (_, i) => ({ id: i + 2, seq: i + 4, ts: i + 50 }));
    const rows = mergeDnsStream(late, { events, gaps: [{ at: 50, reason: "limit", count: 40 }, { at: 50, reason: "overwritten" }] });
    assert.equal(rows.filter((r) => r.query).length, 200);
    assert.equal(rows.find((r) => r.gap?.reason === "limit").gap.count, 40);
    assert.ok(rows.some((r) => r.gap?.reason === "overwritten"));
  });

  await t.test("deleting the final rewrite still exposes Mihomo drift, SafeOps undo and unknown state", async (t) => {
    const { rewriteSyncState } = await load("/src/components/observe/DnsObservePanel.tsx");
    const { syncDnsRewrites } = await load("/src/components/observe/api.ts");
    const empty = { entries: [], writable: true, mihomoSync: true, mihomoSynced: false };
    assert.deepEqual(rewriteSyncState(empty), { label: "未同步", canSync: true });
    assert.deepEqual(rewriteSyncState({ ...empty, mihomoSynced: true }), { label: "已同步", canSync: false });
    assert.equal(rewriteSyncState({ ...empty, mihomoSync: false }).canSync, false);
    assert.equal(rewriteSyncState({ ...empty, writable: false }).canSync, false);
    for (const state of [{ pending: true }, { mihomoSynced: undefined }]) {
      assert.deepEqual(rewriteSyncState({ ...empty, ...state }), { label: "无法确认", canSync: false });
    }
    const fetch = t.mock.method(globalThis, "fetch", async () => Response.json({ ok: false, rolledBack: true }));
    assert.equal(await syncDnsRewrites(), "同步已撤销");
    const [url, init] = fetch.mock.calls[0].arguments;
    assert.equal(url, "/api/v1/nikki/dns-rewrites");
    assert.equal(init.method, "POST");
    fetch.mock.mockImplementation(async () => Response.json({ ok: true }));
    assert.equal(await syncDnsRewrites(), "");
    fetch.mock.mockImplementation(async () => Response.json({ pending: {} }, { status: 202 }));
    assert.match(await syncDnsRewrites(), /还原/);
  });

  await t.test("observe sources follow the global UI rules", () => {
    const dir = new URL("../src/components/observe/", import.meta.url);
    const sources = readdirSync(dir).map((f) => readFileSync(new URL(f, dir), "utf8")).concat(read("../src/styles/observe.css"));
    for (const s of sources) {
      assert.ok(!s.includes(String.fromCharCode(0xb7)), "no middle dot");
      assert.doesNotMatch(s, /Sparkles?|✨/);
      assert.doesNotMatch(s, /setInterval\(/, "polling goes through useObserved");
    }
    assert.match(read("../src/components/observe/api.ts"), /whileVisible/);
    assert.match(read("../src/styles/observe.css"), /prefers-reduced-motion/);
    assert.doesNotMatch(read("../src/styles/observe.css"), /border-left:\s*[2-9]px/);
  });
});
