import test from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import { api, routes } from "../demo/api.ts";
import { devices, rate, state, wan } from "../demo/home.ts";
import { proxies } from "../demo/proxy.ts";

const get = async (path, init) => {
  const res = await api(new URL(path, "http://demo/api/v1/"), init);
  return { status: res.status, body: await res.json() };
};
const post = (path, body) => get(path, { method: "POST", body: JSON.stringify(body) });

// The demo runs without a toast area here.
globalThis.window ??= globalThis;
const element = () => ({ setAttribute() {}, toggleAttribute() {}, append() {} });
globalThis.document ??= { querySelector: () => null, createElement: element, body: element() };

test("every request the page can make is answered or refused on purpose", () => {
  const files = readdirSync("src", { recursive: true }).map(String).filter((f) => /\.tsx?$/.test(f) && !f.startsWith("i18n"));
  const used = new Set(files.flatMap((f) => [...readFileSync(`src/${f}`, "utf8").matchAll(/["`]\/api\/v1\/([a-z0-9/_-]*[a-z0-9])/g)].map((m) => m[1])));
  const refused = new Set([
    "auth/login", "bluetooth/alias", "control/upnp/revoke", "control/wol", "dhcp/static", "files/batch-rename", "files/delete", "files/mkdir", "files/move",
    "files/raw", "files/upload", "floorplan/surveys", "floorplan/surveys/capture", "floorplan/surveys/mark-moved", "nikki/action", "nikki/dns-rewrites",
    "notify/test", "service", "system/backup", "system/config-restore", "system/reboot", "system/sqm", "system/wan-reconnect", "tokens/revoke",
  ]);
  const streams = ["speedtest/stream", "proxy-speedtest/stream", "tools/docker/logs/stream"];
  const known = new Set([...Object.keys(routes.GET), ...Object.keys(routes.POST), ...refused, ...streams, "docker"]);
  assert.ok(used.size > 80);
  assert.deepEqual([...used].filter((path) => !known.has(path)).sort(), []);
});

test("every read works without an error", async () => {
  for (const path of Object.keys(routes.GET)) if (path !== "lan-speed/down") assert.equal((await get(path)).status, 200, path);
});

test("the device rates add up to the internet line", () => {
  const ts = Date.now();
  const sum = devices.reduce((a, d) => a + rate(d, "down", ts), 0);
  assert.ok(Math.abs((sum / 8) * 1e6 - wan(ts).down) < 2);
});

test("pausing a device stops it from now on and leaves its past alone", async () => {
  const d = devices.find((x) => x.name === "MacBook Pro 14"), before = Date.now() - 60e3, past = rate(d, "down", before);
  await post("control/device", { action: "pause", mac: d.mac, duration: "1h" });
  assert.equal(rate(d, "down", Date.now()), 0);
  assert.equal(rate(d, "down", before), past);
  assert.equal((await get("control/status")).body.devices[0].mac, d.mac);
  await post("control/device", { action: "release", mac: d.mac });
  assert.ok(rate(d, "down", Date.now()) > 0);
  assert.equal(state.paused.size, 0);
});

test("choosing another node changes the group and its connections", async () => {
  const group = Object.values(proxies).find((p) => p.type === "Selector" && p.all.length > 3 && p.name !== "GLOBAL");
  const next = group.all.find((n) => n !== group.now);
  assert.equal((await post("mihomo/select", { group: group.name, name: next })).body.ok, true);
  assert.equal((await get("telemetry")).body.mihomo.selections[group.name], next);
});

test("changes to a router are refused, not faked", async () => {
  for (const path of ["system/reboot", "files/delete", "system/port-forwards", "system/crontab", "nikki/action", "tokens", "tokens/revoke", "mcp/config", "something/new"]) {
    const { status, body } = await post(path, {});
    assert.equal(status, 403, path);
    assert.equal(body.ok, false, path);
  }
  const mcpRes = await api(new URL("/mcp", "http://demo"), { method: "POST", body: "{}" });
  assert.equal(mcpRes.status, 403);
});

test("demo host services simulate pagination, outcomes, and revision conflicts", async () => {
  const all = await get("services");
  assert.equal(all.status, 200);
  assert.ok(all.body.total >= 2);
  const page = await get("services?limit=1&offset=1");
  assert.equal(page.status, 200);
  assert.equal(page.body.total, all.body.total);
  assert.equal(page.body.count, 1);
  assert.equal(page.body.services.length, 1);
  assert.equal(page.body.hasMore, all.body.total > 2);

  const created = await post("services", { hostKind: "gateway", ip: "10.0.0.1", port: 9100, proto: "http", name: "Demo Metrics" });
  assert.equal(created.status, 200);
  assert.equal(created.body.outcome, "created");
  const svc = created.body.service;

  // Duplicate ID-less upsert matches natural key and returns unchanged with the exact same ID.
  const dup = await post("services", { hostKind: "gateway", ip: "10.0.0.1", port: 9100, proto: "http", name: "Demo Metrics" });
  assert.equal(dup.status, 200);
  assert.equal(dup.body.outcome, "unchanged");
  assert.equal(dup.body.service.id, svc.id);

  const same = await post("services", { id: svc.id, expectedRevision: svc.revision, hostKind: "gateway", ip: "10.0.0.1", port: 9100, proto: "http", name: "Demo Metrics" });
  assert.equal(same.status, 200);
  assert.equal(same.body.outcome, "unchanged");
  assert.equal(same.body.unchanged, true);

  // Updating IP alone bumps revision and returns outcome=updated.
  const ipChanged = await post("services", { id: svc.id, expectedRevision: svc.revision, hostKind: "gateway", ip: "10.0.0.2", port: 9100, proto: "http", name: "Demo Metrics" });
  assert.equal(ipChanged.status, 200);
  assert.equal(ipChanged.body.outcome, "updated");
  assert.equal(ipChanged.body.service.ip, "10.0.0.2");
  assert.equal(ipChanged.body.service.revision, svc.revision + 1);

  const stale = await post("services", { id: svc.id, expectedRevision: svc.revision, hostKind: "gateway", ip: "10.0.0.2", port: 9100, proto: "http", name: "Stale" });
  assert.equal(stale.status, 409);

  // Admin natural-key upsert with a different name on the same endpoint creates a duplicateCandidate entry (matching Go store.go).
  const otherName = await post("services", { hostKind: "gateway", ip: "10.0.0.2", port: 9100, proto: "http", name: "Different Name" });
  assert.equal(otherName.status, 200);
  assert.equal(otherName.body.outcome, "created");
  assert.equal(otherName.body.service.duplicateCandidate, true);

  // Unassigned hosts are distinguished by IP for both port/path natural keys and externalKey.
  const u1 = await post("services", { ip: "10.0.0.181", port: 9341, proto: "http", name: "Edge App" });
  const u2 = await post("services", { ip: "10.0.0.182", port: 9341, proto: "http", name: "Edge App" });
  assert.equal(u1.status, 200);
  assert.equal(u2.status, 200);
  assert.equal(u1.body.outcome, "created");
  assert.equal(u2.body.outcome, "created");
  assert.notEqual(u1.body.service.id, u2.body.service.id);

  const ek1 = await post("services", { externalKey: "docker:web", ip: "10.0.0.183", port: 8081, proto: "http", name: "Web A" });
  const ek2 = await post("services", { externalKey: "docker:web", ip: "10.0.0.184", port: 8082, proto: "http", name: "Web B" });
  assert.equal(ek1.status, 200);
  assert.equal(ek2.status, 200);
  assert.equal(ek1.body.outcome, "created");
  assert.equal(ek2.body.outcome, "created");
  assert.notEqual(ek1.body.service.id, ek2.body.service.id);

  // Empty externalKey on update preserves the original externalKey (matching Go store.go).
  const ekUpd = await post("services", { id: ek1.body.service.id, externalKey: "", ip: "10.0.0.183", port: 8081, proto: "http", name: "Web A", note: "Updated" });
  assert.equal(ekUpd.status, 200);
  assert.equal(ekUpd.body.outcome, "updated");
  assert.equal(ekUpd.body.service.externalKey, "docker:web");
  const ekAgain = await post("services", { externalKey: "docker:web", ip: "10.0.0.183", port: 8081, proto: "http", name: "Web A", note: "Updated" });
  assert.equal(ekAgain.status, 200);
  assert.equal(ekAgain.body.outcome, "unchanged");
  assert.equal(ekAgain.body.service.id, ek1.body.service.id);

  // Same host/proto/port with distinct paths (/a vs /b) still marks duplicateCandidate (matching resolve.go:340).
  const pathA = await post("services", { hostKind: "gateway", ip: "10.0.0.1", port: 9444, proto: "http", path: "/a", name: "App A" });
  const pathB = await post("services", { hostKind: "gateway", ip: "10.0.0.1", port: 9444, proto: "http", path: "/b", name: "App B" });
  assert.equal(pathA.status, 200);
  assert.equal(pathB.status, 200);
  assert.equal(pathB.body.service.duplicateCandidate, true);

  await post("services/delete", { id: svc.id });
  await post("services/delete", { id: otherName.body.service.id });
  await post("services/delete", { id: u1.body.service.id });
  await post("services/delete", { id: u2.body.service.id });
  await post("services/delete", { id: ek1.body.service.id });
  await post("services/delete", { id: ek2.body.service.id });
  await post("services/delete", { id: pathA.body.service.id });
  await post("services/delete", { id: pathB.body.service.id });
});

test("the console itself does not contain the demo", () => {
  for (const f of readdirSync("src", { recursive: true }).map(String).filter((x) => /\.tsx?$/.test(x))) assert.doesNotMatch(readFileSync(`src/${f}`, "utf8"), /from "[./]*\/demo\//, f);
  assert.doesNotMatch(readFileSync("index.html", "utf8"), /demo/);
});
