import test from "node:test";
import assert from "node:assert/strict";
import { createElement } from "react";
import { renderToStaticMarkup } from "react-dom/server";
import { createServer } from "vite";
import { readFileSync } from "node:fs";
import { prepareDevicePolicy, saveDeviceControlPolicy, deleteDeviceControlPolicy } from "../src/engine/policy6Api.ts";

let vite, editor, schedule;
const client = { name: "Tablet", mac: "02:00:00:00:00:12", ip: "192.0.2.12", alias: "" };
const render = (source) => renderToStaticMarkup(createElement(editor.DevicePolicyEditor, { client, source }));
test.before(async () => {
  vite = await createServer({
    configFile: false,
    appType: "custom",
    optimizeDeps: { noDiscovery: true },
    esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  editor = await vite.ssrLoadModule("/src/components/v5/DevicePolicyEditor.tsx");
  schedule = await vite.ssrLoadModule("/src/components/v5/WeeklySchedule.tsx");
});
test.after(() => vite.close());
test("device detail and policy tab share the same real editor and refuse an older service", () => {
  const source = { data: { armed: true, policyVersion: 1, devices: [] } };
  const html = render(source);
  for (const text of ["下载限速", "上传限速", "定时断网", "每日流量配额", "超额断外网", "超额降至 1 Mbps"])
    assert.ok(html.includes(text));
  assert.equal((html.match(/role="slider"/g) || []).length, 3);
  assert.match(html, /<button[^>]*disabled[^>]*>超额断外网/);
  assert.equal((html.match(/class="dp-hour"/g) || []).length, 24);
  assert.equal((html.match(/data-blocked=/g) || []).length, 168);
  assert.doesNotMatch(render({ data: { devices: [] } }), /role="slider"/);
  assert.match(render({ data: { ...source.data, operatorMac: client.mac } }), /<fieldset disabled/);
  for (const [path, tag] of [
    ["components/v5/ClientsV5.tsx", "DetailPolicy"],
    ["features/policy/DevicePolicyTab.tsx", "DevicePolicyEditor"],
  ]) {
    const src = readFileSync(new URL("../src/" + path, import.meta.url), "utf8");
    assert.ok(src.includes("<" + tag), `${path} should render <${tag}`);
    assert.doesNotMatch(src, /SafeOps 实时生效/);
  }
});
test("separate applied, legacy, stale, override and unverified quota states", () => {
  const d = {
    ...editor.newDevicePolicy(client),
    scheduleEnabled: true,
    weeklyMask: [1, 2, 4, 8, 16, 32, 64],
    downMbps: 5,
    upMbps: 2,
    dailyQuotaGb: 1,
  };
  const runtime = { state: "ready", downMbps: 5, upMbps: 2 };
  const data = {
    armed: true,
    policyVersion: 1,
    checkedAt: Date.now() / 1000,
    devices: [d],
    runtime: { [d.mac]: runtime },
  };
  assert.match(render({ data }), /限速中/);
  assert.match(editor.policySummary(d), /2 Mbps.*5 Mbps.*7 小时.*1 GB/);
  assert.equal(schedule.countBlockedHours(schedule.getEffectiveWeeklyMask({ ...d, scheduleEnabled: false })), 0);
  assert.equal(editor.policyState({ ...data, checkedAt: 1 }, d), "未确认");
  assert.equal(editor.policyState({ ...data, error: "error" }, d), "未确认");
  runtime.legacy = true;
  assert.match(render({ data }), /旧设置待确认.*保存策略/);
  runtime.legacy = false;
  runtime.quotaUnknown = true;
  assert.equal(editor.policyState(data, d), "配额数据缺失");
  runtime.state = "override";
  assert.equal(editor.policyState(data, d), "临时放行");
});
test("an edit requires separate preview, confirmation and revision-aware removal", async (t) => {
  const requests = [];
  t.mock.method(globalThis, "fetch", async (url, opts) => {
    requests.push({ url, method: opts.method, body: opts.body && JSON.parse(opts.body) });
    return Response.json({ ok: true, ticket: "confirmation" });
  });
  const d = editor.newDevicePolicy(client);
  const { ticket } = await prepareDevicePolicy(d);
  assert.equal(requests[0].body.action, "prepare");
  assert.ok(!requests[0].body.device);
  await saveDeviceControlPolicy(d, ticket);
  assert.deepEqual(requests[1].body.device, requests[0].body.preview);
  assert.equal(requests[1].body.ticket, "confirmation");
  await deleteDeviceControlPolicy(d.mac, 42);
  assert.match(requests[2].url, /revision=42/);
});
test("device detail opens the full editor for the same MAC, never a replacement", () => {
  const source = { data: { armed: true, policyVersion: 1, devices: [] } };
  assert.match(
    renderToStaticMarkup(createElement(editor.DevicePolicyEditor, { client, source, onOpenPolicy: () => {} })),
    /完整管控/,
  );
  assert.doesNotMatch(render(source), /完整管控/);
  const read = (path) => readFileSync(new URL("../src/" + path, import.meta.url), "utf8");
  assert.match(read("App.tsx"), /onOpenPolicy=\{onOpenDevicePolicy\}|onOpenDevicePolicy=\{openDevicePolicy\}/);
  assert.match(read("App.tsx"), /initialMac=\{route\.policyMac\}/);
  assert.match(read("hooks/useRouter.ts"), /policyMac:\s*mac\.toUpperCase\(\)/);
  assert.match(read("components/v5/PolicyV5.tsx"), /if \(!selectedMac\) setSelectedMac\(deviceEntries\[0\]\.mac\)/);
  assert.match(read("features/policy/DevicePolicyTab.tsx"), /不在列表|已离线或未在列表|未找到该设备/);
});
test("managed filter counts active device policies and zone summaries use confirmed rules", async () => {
  const d = { ...editor.newDevicePolicy(client), policyVersion: 1 };
  for (const patch of [{ upMbps: 3 }, { downMbps: 1 }, { scheduleEnabled: true }, { dailyQuotaGb: 3 }]) {
    assert.equal(editor.managedDevices([{ ...d, ...patch }]).size, 1);
    assert.equal(editor.managedDevices([{ ...d, ...patch, enabled: false }]).size, 0);
  }
  assert.equal(editor.managedDevices([d, { ...d, policyVersion: 0, upMbps: 5 }]).size, 0);
  const { summarizeCell } = await vite.ssrLoadModule("/src/components/v5/PolicyV5.tsx");
  const rule = { srcZone: "iot", dstZone: "external", action: "block", enabled: true };
  assert.equal(summarizeCell("iot", "external", [rule]).title, "未确认下发");
  const mixed = summarizeCell("iot", "external", [rule, { ...rule, action: "allow", kernelEnforced: true }]);
  assert.equal(mixed.title, "允许通行");
  assert.equal(mixed.sub, "1 / 2 条已下发");
});
test("the device list keeps its order when live data arrives in another order", async () => {
  const { buildDeviceEntries } = await vite.ssrLoadModule("/src/features/policy/policyHelpers.ts");
  const make = (name, n, online = true) => ({ name, alias: "", mac: `02:00:00:00:00:0${n}`, ip: `192.0.2.${n}`, kind: "phone", online });
  const list = [make("Lamp", 1), make("Camera", 2), make("Lamp", 3), make("Tablet", 4, false), make("Phone", 5)];
  const order = (l) => buildDeviceEntries(l, []).map((e) => e.mac.slice(-1)).join("");
  assert.equal(order(list), "21354");
  assert.equal(order([...list].reverse()), order(list));
});
