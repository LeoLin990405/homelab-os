import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { createElement } from "react";
import { createLiveBaseSnapshot, mergeLiveTelemetry } from "../src/engine/liveAdapter.ts";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import {
  armGuard, commitControl, controlStore, formatRemaining, isRandomMac, prepareControl, sqmBody, statusChips,
} from "../src/components/control/controlModel.ts";

let vite;
const component = name => vite.ssrLoadModule("/src/components/control/" + name + ".tsx");
const render = (type, props) => renderToStaticMarkup(createElement(type, props));
const read = path => readFileSync(new URL("../" + path, import.meta.url), "utf8");
const idle = { available: true, armed: true, devices: [], newDevices: [], roles: {}, operator: { ip: "192.0.2.50", mac: "3A:11:22:33:44:55" } };

test.before(async () => {
  vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    // SSR has no clicks. Start the real strip expanded in the composition test.
    plugins: [{ name: "expanded-strip", enforce: "pre", transform(source, id) {
      if (id.endsWith("/control/ControlStatusBar.tsx?expanded")) {
        return source.replace("[open, setOpen] = useState(false)", "[open, setOpen] = useState(true)");
      }
    } }],
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
});
test.after(() => vite.close());

test("the status strip is absent while nothing is active and names each active state once", async () => {
  const { ControlStatusBar } = await component("ControlStatusBar");
  const store = (await vite.ssrLoadModule("/src/components/control/controlModel.ts")).controlStore;
  assert.deepEqual(statusChips(null), []);
  assert.deepEqual(statusChips(idle), []);
  store.set(null);
  assert.equal(render(ControlStatusBar, {}), "");
  store.set(idle);
  assert.equal(render(ControlStatusBar, {}), "");

  const busy = {
    ...idle,
    devices: [
      { mac: "AA:BB:CC:00:00:01", name: "儿童平板", mode: "pause", remainingSec: 840 },
      { mac: "AA:BB:CC:00:00:03", name: "门口摄像头", mode: "lan" },
      { mac: "AA:BB:CC:00:00:04", name: "访客手机", mode: "lan", emergencySec: 3500 },
      { mac: "AA:BB:CC:00:00:05", name: "旧电视", mode: "guard" },
    ],
    newDevices: [{ mac: "3A:00:00:00:00:09", name: "iPhone", randomMac: true }],
    pending: { name: "sqm", remaining: 24 },
  };
  assert.deepEqual(statusChips(busy).map(c => c.text), [
    "暂停上网 2", "临时放行 1 / 59 分钟", "管理入口受限 1", "待确认 SQM 队列 / 24 秒", "新设备 1",
  ]);
  store.set(busy);
  const bar = render(ControlStatusBar, {});
  assert.match(bar, /<section class="control-bar" aria-label="活跃控制"><button[^>]*aria-expanded="false" aria-controls="control-bar-detail"/);
  assert.equal(bar.match(/class="control-chip"/g).length, 5);
  assert.doesNotMatch(bar, / id="control-bar-detail"|确认恢复|>确认</);
  store.set(null);
});

test("time left, private addresses and SQM input keep missing values apart from zero", () => {
  assert.equal(formatRemaining(undefined), "永久");
  assert.equal(formatRemaining(0), "永久");
  assert.equal(formatRemaining(45), "不足 1 分钟");
  assert.equal(formatRemaining(900), "15 分钟");
  assert.equal(formatRemaining(3599), "1 小时 0 分");
  assert.equal(formatRemaining(7199), "2 小时 0 分");
  assert.equal(formatRemaining(3600), "1 小时 0 分");
  assert.equal(isRandomMac("3A:11:22:33:44:55"), true);
  assert.equal(isRandomMac("00:00:5E:00:53:01"), false);
  assert.equal(isRandomMac("33:33:00:00:00:01"), false);
  assert.deepEqual(sqmBody("upload", "45", "950"), { mode: "upload", upKbps: 45000, downKbps: 0 });
  assert.deepEqual(sqmBody("both", "45", "950"), { mode: "both", upKbps: 45000, downKbps: 950000 });
  assert.deepEqual(sqmBody("off", "", ""), { mode: "off", upKbps: 0, downKbps: 0 });
  assert.equal(sqmBody("upload", "0", "950"), null);
  assert.equal(sqmBody("both", "45", ""), null);
});

test("a restriction is two requests: the gateway issues a ticket, then the same intent spends it", async (t) => {
  const calls = [];
  t.mock.method(globalThis, "fetch", async (path, init) => {
    calls.push([path, JSON.parse(init.body)]);
    return path.endsWith("/prepare") ? Response.json({ ticket: "f".repeat(32), expiresIn: 60 }) : Response.json({ ok: true, status: idle });
  });
  const intent = { action: "pause", mac: "AA:BB:CC:00:00:01", duration: "15m" };
  const ticket = await prepareControl(intent);
  await commitControl(intent, ticket);
  assert.deepEqual(calls, [
    ["/api/v1/control/prepare", intent],
    ["/api/v1/control/device", { ...intent, ticket: "f".repeat(32) }],
  ]);
  t.mock.method(globalThis, "fetch", async () => new Response("确认已失效，请重新操作", { status: 403 }));
  await assert.rejects(commitControl(intent, ticket), /确认已失效/);

  let now = 1000;
  const guard = armGuard(() => now);
  assert.equal(guard.ready(), false);
  guard.arm();
  now += 399;
  assert.equal(guard.ready(), false);
  now += 1;
  assert.equal(guard.ready(), true);
  guard.reset();
  assert.equal(guard.ready(), false);
});

test("control writes stay isolated inside control components and diagnostics stay compact", async () => {
  const { ConnectivityDiagnoser } = await component("ConnectivityDiagnoser");
  const diag = render(ConnectivityDiagnoser, { mac: "AA:BB:CC:00:00:01" });
  assert.match(diag, /aria-label="连不通诊断"><h2>连不通诊断<\/h2>.*aria-label="诊断域名"/s);
  assert.equal(diag.match(/<p/g), null);

  const { SqmControl } = await component("GatewayControls");
  const sqm = render(SqmControl, { enabled: false, downMbps: 950, upMbps: 45 });
  assert.match(sqm, /whitespace-nowrap[^>]*><h3[^>]*>SQM CAKE<\/h3>.*关闭.*仅上行.*双向/s);
  assert.match(sqm, /aria-selected="true"[^>]*><span>关闭/);
  assert.doesNotMatch(sqm, /id="sqm-up"|队列实测/);

  const writes = /api\/v1\/control\/(device|emergency|clear|prepare|upnp\/revoke)|prepareControl|commitControl|releaseDevice/;
  const dir = new URL("../src/components/", import.meta.url);
  for (const file of readdirSync(dir, { recursive: true })) {
    if (!/\.tsx?$/.test(file) || file.startsWith("control")) continue;
    assert.doesNotMatch(readFileSync(new URL(file, dir), "utf8"), writes, file);
  }
  assert.match(read("src/App.tsx"), /(<\/header>|<UniFiShell)[\s\S]*?<ControlStatusBar/);
});

test("new control surfaces follow the 5.0 interface rules", () => {
  const dir = new URL("../src/components/control/", import.meta.url);
  const sources = readdirSync(dir).map(f => [f, readFileSync(new URL(f, dir), "utf8")]);
  sources.push(["control.css", read("src/styles/control.css")]);
  for (const [name, text] of sources) {
    assert.doesNotMatch(text, /\u00b7/, name + " uses a middle dot");
    assert.doesNotMatch(text, /Sparkle|WandSparkles|✨/, name + " uses a star icon");
    assert.doesNotMatch(text, /border-l-|border-left|inset [0-9]+px 0 0 0/, name + " draws a left accent bar");
    assert.doesNotMatch(text, /overflow-x:\s*(auto|scroll)/, name + " adds a horizontal scrollbar");
  }
  const css = read("src/styles/control.css");
  assert.doesNotMatch(css, /\.control-action[^{]*\{[^}]*height:/);
  assert.match(read("src/styles/unifi-v5.css"), /\.u5-btn::after,[\s\S]*?inset: calc\(\(var\(--u5-ctrl-h\) - 44px\) \/ 2\) 0/);
  assert.match(css, /\.control-bar-summary \{[^}]*min-height: 44px/);
  assert.match(read("src/styles/foundation.css"), /@media \(width < 48rem\) \{\s*:is\(input[^{]*\{ font-size: 16px; \}/);
  assert.match(read("src/styles/unifi-v5.css"), /\.u5-input \{[^}]*height: var\(--u5-ctrl-h\)/);
  assert.match(read("src/index.css"), /@import "\.\/styles\/control\.css";/);
  assert.match(read("agent/routes.go"), /controlRoutes\{.*\}\)\.register\(mux\)/);
});

test("status reads share a request, respect visibility and timeout, and cannot overwrite a mutation", async t => {
  const requests = [];
  const timeouts = [];
  t.mock.method(AbortSignal, "timeout", ms => {
    const timer = new AbortController();
    timeouts.push({ timer, ms });
    return timer.signal;
  });
  t.mock.method(globalThis, "fetch", (_, { signal }) => new Promise(resolve => {
    // Deliberately deliver late responses even after cancellation.
    requests.push({ signal, finish: status => resolve(Response.json(status)) });
  }));
  t.after(() => controlStore.set(null));
  const page = new AbortController();
  const poll = controlStore.refresh(page.signal);
  const drawer = controlStore.refresh();
  assert.equal(requests.length, 1);
  assert.equal(timeouts[0].ms, 15_000);
  const updated = { ...idle, armed: false };
  controlStore.set(updated);
  assert.ok(requests[0].signal.aborted);
  requests[0].finish(idle);
  await Promise.all([poll, drawer]);
  assert.equal(controlStore.get(), updated);

  const hidden = controlStore.refresh(page.signal);
  page.abort();
  assert.ok(requests[1].signal.aborted);
  const visible = controlStore.refresh(new AbortController().signal);
  requests[2].finish(idle);
  await visible;
  requests[1].finish(updated);
  await hidden;
  assert.deepEqual(controlStore.get(), idle);

  const slow = controlStore.refresh(new AbortController().signal);
  timeouts[3].timer.abort();
  assert.ok(requests[3].signal.aborted);
  requests[3].finish(updated);
  await slow;
  assert.deepEqual(controlStore.get(), idle);
  const bar = read("src/components/control/ControlStatusBar.tsx");
  assert.match(bar, /pollVisible\(/);
  assert.doesNotMatch(bar, /setInterval/);
});

test("an error with no limited devices still keeps the clear retry in the expanded strip", async () => {
  const { ControlStatusBar } = await vite.ssrLoadModule("/src/components/control/ControlStatusBar.tsx?expanded");
  const store = (await vite.ssrLoadModule("/src/components/control/controlModel.ts")).controlStore;
  store.set({ ...idle, devices: [], error: "内核状态未知，请重试解除" });
  const bar = render(ControlStatusBar, {});
  assert.match(bar, /内核状态未知，请重试解除/);
  assert.match(bar, /解除全部限制/);
  store.set(null);
});

test("expanded status bar routes to device control without offering an inline pause", async t => {
  const store = (await vite.ssrLoadModule("/src/components/control/controlModel.ts")).controlStore;
  const mac = "3A:00:00:00:00:09";
  store.set({ ...idle, newDevices: [{ mac, name: "新手机", randomMac: true }] });
  t.after(() => store.set(null));
  const { ControlStatusBar } = await vite.ssrLoadModule("/src/components/control/ControlStatusBar.tsx?expanded");
  const expanded = render(ControlStatusBar, { onOpenDevice: () => true });
  assert.match(expanded, /新手机.*信任.*高级管控/s);
  assert.doesNotMatch(expanded, /暂停|断开外网|确认操作/);
  assert.doesNotMatch(read("src/components/control/ControlStatusBar.tsx"), /action: "(pause|lan)"|prepareControl|commitControl/);
});

test("SQM waits for detail, round-trips kbit rates and verifies matching CAKE queues", async () => {
  const { SqmControl, sqmRateText, sqmEffective } = await component("GatewayControls");
  const pending = render(SqmControl, { preview: "upload" });
  assert.match(pending, /aria-selected="true"[^>]*><span>仅上行/);
  // Apply appears only after the selection changes.
  assert.doesNotMatch(pending, />应用</);
  assert.doesNotMatch(pending, /950|id="sqm-down"/);
  const saved = sqmBody("upload", sqmRateText(45123), sqmRateText(0));
  assert.deepEqual(saved, { mode: "upload", upKbps: 45123, downKbps: 0 });
  const up = { direction: "up", kind: "cake", bandwidthKbps: 45123 };
  const down = { direction: "down", kind: "cake", bandwidthKbps: 1200123 };
  const state = { ...saved, queues: [up] };
  assert.equal(sqmEffective(state, saved), true);
  assert.equal(sqmEffective({ ...state, queues: [] }, saved), false);
  assert.equal(sqmEffective({ ...state, queues: [up, down] }, saved), false);
  assert.equal(sqmEffective({ ...state, queues: [{ ...up, bandwidthKbps: 45000 }] }, saved), false);
  const both = sqmBody("both", "45.123", "1200.123");
  assert.equal(sqmEffective({ ...both, queues: [up] }, both), false);
  assert.equal(sqmEffective({ ...both, queues: [up, down] }, both), true);
});
