import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";

let vite;
const tool = name => vite.ssrLoadModule("/src/components/tools/" + name);
const render = (type, props) => renderToStaticMarkup(createElement(type, props));
const read = path => readFileSync(new URL("../" + path, import.meta.url), "utf8");
const toolFiles = readdirSync(new URL("../src/components/tools/", import.meta.url)).map(f => "src/components/tools/" + f);

test.before(async () => {
  Object.defineProperty(globalThis, "localStorage", { configurable: true, value: { getItem: () => null } });
  vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
});
test.after(() => { delete globalThis.localStorage; return vite.close(); });

test("tools follow the console's interface rules", () => {
  for (const path of [...toolFiles, "src/styles/tools.css"]) {
    const src = read(path);
    assert.doesNotMatch(src, /·/, path + " uses the middle dot");
    assert.doesNotMatch(src, /Sparkles?|\bStars?\b|WandSparkles|✨/, path + " uses a star icon");
    assert.doesNotMatch(src, /border-l-|border-left|border-inline-start|inset\s+\d+px\s+0\s+0/, path + " draws a strip on the left edge");
  }
});

test("streams and jobs end when their panel goes away", async () => {
  const { openStream } = await tool("toolsApi.ts");
  const made = [];
  globalThis.EventSource = class { constructor(url) { this.url = url; this.closed = 0; made.push(this); } close() { this.closed++; } };
  try {
    const seen = [], ends = [];
    const close = openStream("/x/stream", m => seen.push(m), r => ends.push(r));
    made[0].onmessage({ data: '{"line":"a"}' });
    made[0].onmessage({ data: "not json" });
    close(); close();
    assert.deepEqual(seen, [{ line: "a" }]);
    assert.deepEqual(ends, ["closed"]);
    assert.equal(made[0].closed, 1);
    openStream("/y/stream", () => {}, r => ends.push(r));
    made[1].onerror();
    assert.equal(made[1].closed, 1);
    assert.deepEqual(ends, ["closed", "error"]);
  } finally { delete globalThis.EventSource; }
});

test("audit rows show four levels, categories and details without inventing counts", async () => {
  const { AuditRow } = await tool("AuditLogPanel.tsx");
  const { auditQueryURL, AUDIT_LEVELS, AUDIT_CATEGORIES } = await tool("toolsApi.ts");
  assert.deepEqual(AUDIT_LEVELS.map(l => l.id), ["critical", "warn", "notice", "info"]);
  assert.deepEqual(AUDIT_CATEGORIES.map(c => c.id), ["", "operation", "safeops", "device", "disk", "container", "autopilot"]);
  const event = { id: "1", ts: Date.UTC(2026, 11, 15, 4, 5, 6), category: "disk", level: "warn", summary: "机械盘被唤醒", fields: { holders: "smbd", reads: "12" } };
  const closed = render(AuditRow, { event, open: false, onToggle() {} });
  assert.match(closed, /data-level="warn"[^>]*aria-label="警告"/);
  assert.match(closed, /机械盘被唤醒/);
  assert.match(closed, /硬盘唤醒/);
  assert.doesNotMatch(closed, /smbd/);
  const open = render(AuditRow, { event, open: true, onToggle() {} });
  assert.match(open, /占用进程<\/dt><dd[^>]*>smbd/);
  const url = new URL(auditQueryURL({ hours: 24, category: "disk", levels: ["warn", "critical"], before: "abc", now: 1_000_000_000_000 }), "http://x");
  assert.equal(url.pathname, "/api/v1/audit");
  assert.equal(url.searchParams.get("since"), String(1_000_000_000_000 - 86_400_000));
  assert.equal(url.searchParams.get("level"), "warn,critical");
  assert.equal(url.searchParams.get("category"), "disk");
  assert.equal(url.searchParams.get("before"), "abc");
  assert.equal(new URL(auditQueryURL({ hours: 1, category: "", levels: [] }), "http://x").searchParams.has("level"), false);
});

test("storage detail keeps gaps empty and guards the data disk", async () => {
  const { usageTiles, dockerProtection, fmtBytes, endpoint } = await tool("toolsApi.ts");
  const { UsageMap, WakeList } = await tool("StorageDeepPanel.tsx");
  const result = { root: "sata", path: "/", totalKb: 1000, otherKb: 100, scannedAt: 1, tookMs: 5,
    entries: [{ name: "影音", kb: 600, dir: true }, { name: "a.iso", kb: 300, dir: false }, { name: "empty", kb: 0, dir: true }] };
  const tiles = usageTiles(result);
  assert.deepEqual(tiles.map(t => [t.name, t.share]), [["影音", .6], ["a.iso", .3], ["其他", .1]]);
  const map = render(UsageMap, { result, onOpen() {} });
  assert.match(map, /<button[^>]*title="影音"/);
  assert.match(map, /<div[^>]*title="a\.iso"/);
  assert.match(map, /60%/);
  assert.equal(fmtBytes(undefined), "—");
  assert.equal(fmtBytes(0), "0 B");
  assert.equal(fmtBytes(1536), "1.5 KB");
  assert.equal(endpoint("fe80::1", 445), "[fe80::1]:445");
  assert.equal(endpoint("192.0.2.2"), "192.0.2.2");
  const wake = render(WakeList, { report: { state: "standby", events: [
    { ts: 1, reads: 3, writes: 0, readKb: 12, writeKb: 0, holders: ["smbd"] },
    { ts: 2, reads: 1, writes: 1, readKb: 4, writeKb: 4, holders: [], internal: "目录空间扫描" },
    { ts: 3, reads: 1, writes: 0, readKb: 4, writeKb: 0, holders: [] },
  ] } });
  assert.match(wake, /占用进程 smbd/);
  assert.match(wake, /HomeLab 目录空间扫描/);
  assert.match(wake, /未发现占用进程/);
  assert.match(render(WakeList, { report: { state: "active", events: [] } }), /没有唤醒记录/);
  assert.equal(dockerProtection("caddy-tls"), "locked");
  assert.equal(dockerProtection("home-assistant"), "guarded");
  assert.equal(dockerProtection("go2rtc"), "guarded");
  assert.equal(dockerProtection("openlist"), "");
});

test("docker trend and snapshot diff render measured values only", async () => {
  const { trendGrid, TrendBars } = await tool("DockerDeep.tsx");
  const { DiffView } = await tool("SnapshotPanel.tsx");
  const now = 1_800_000_000_000, step = 300_000, last = Math.floor(now / step) * step;
  const grid = trendGrid([{ t: last, cpu: 5, mem: 10 }, { t: last - 3 * step, cpu: 1, mem: 2, rx: 0, tx: 9 }, { t: last - 400 * step, cpu: 9, mem: 9 }], 300, now);
  assert.equal(grid.length, 288);
  assert.equal(grid[287].cpu, 5);
  assert.equal(grid[284].tx, 9);
  assert.equal(grid[286], undefined);
  assert.equal(grid.filter(Boolean).length, 2);
  const bars = render(TrendBars, { values: [undefined, 0, 4, undefined] });
  assert.equal((bars.match(/<rect/g) ?? []).length, 2, "a missing bucket is not drawn as zero");
  const diff = render(DiffView, { diff: { same: false, lines: [{ op: "@", text: "第 3 行" }, { op: "-", text: "a" }, { op: "+", text: "b" }] } });
  assert.match(diff, /data-op="-">- a</);
  assert.match(diff, /data-op="\+">\+ b</);
  assert.match(render(DiffView, { diff: { same: true, lines: [] } }), /与当前配置一致/);
});

test("a late confirmation cannot start a scan or capture after cancellation or a target change", async (t) => {
  const { requestConfirm, runGuarded } = await tool("toolsApi.ts");
  const calls = [];
  for (const op of ["storage.scan", "capture.start"]) {
    const ctrl = new AbortController();
    const response = Promise.withResolvers();
    const target = op === "storage.scan" ? "sata:/media" : "wan";
    const mock = t.mock.method(globalThis, "fetch", (url, options) => {
      assert.equal(url, "/api/v1/tools/confirm");
      assert.equal(options.signal, ctrl.signal);
      return response.promise;
    });
    const token = requestConfirm(op, target, ctrl.signal);
    const ticket = { seq: 1, target, token, ctrl };
    const started = runGuarded(ticket, () => true, () => calls.push(op));
    ctrl.abort();
    response.resolve(Response.json({ token: "late", notBeforeMs: 0 }));
    await assert.rejects(started, { name: "AbortError" });
    mock.mock.restore();

    const next = Promise.withResolvers();
    let active = target;
    const pending = runGuarded({ ...ticket, token: next.promise, ctrl: new AbortController() },
      () => active === target, () => calls.push(op));
    active = "another";
    next.resolve("late");
    assert.equal(await pending, false);
  }
  assert.deepEqual(calls, []);
  const ctrl = new AbortController();
  assert.equal(await runGuarded({ seq: 2, target: "sata:/", token: Promise.resolve("ok"), ctrl },
    () => true, (token, signal) => { assert.equal(signal, ctrl.signal); calls.push(token); }), true);
  assert.deepEqual(calls, ["ok"]);
});

test("Docker logs close on hide, ignore late frames and publish the last batch before stopping", async () => {
  const { followDockerLogs } = await tool("DockerDeep.tsx");
  const made = [], ended = [];
  let lines = [];
  globalThis.document = Object.assign(new EventTarget(), { hidden: false });
  globalThis.window = Object.assign(new EventTarget(), { setInterval, clearInterval });
  globalThis.EventSource = class {
    constructor() { made.push(this); }
    send(msg) { this.onmessage({ data: JSON.stringify(msg) }); }
    close() { this.closed = true; }
  };
  let stop;
  try {
    stop = followDockerLogs("abc", update => { lines = typeof update === "function" ? update(lines) : update; },
      note => ended.push([note, ...lines]));
    made[0].send({ line: "first" });
    document.hidden = true;
    document.dispatchEvent(new Event("visibilitychange"));
    assert.equal(made[0].closed, true);
    assert.deepEqual(lines, ["first"]);
    document.hidden = false;
    document.dispatchEvent(new Event("visibilitychange"));
    assert.equal(made.length, 2);
    made[1].send({ start: "abc" });
    made[0].send({ line: "old" });
    made[1].send({ line: "last" });
    made[1].send({ end: "closed" });
    made[1].onerror();
    assert.deepEqual(ended, [["容器已结束输出", "last"]]);
  } finally {
    stop?.();
    delete globalThis.EventSource;
    delete globalThis.window;
    delete globalThis.document;
  }
});
