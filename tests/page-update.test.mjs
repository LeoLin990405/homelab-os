import { readFileSync } from "node:fs";
import test from "node:test";
import assert from "node:assert/strict";
import { setImmediate as tick } from "node:timers/promises";
import { keepPageFor, reloadIfIdle, shellKey, watchPageUpdates } from "../src/engine/pageUpdate.ts";

function shell(js = "/assets/index-old.js", css = "/assets/index-a.css", title = "HomeLab") {
  return { querySelector(selector) {
    if (selector === "title") return { textContent: title };
    if (selector === "#root") return {};
    if (selector.startsWith("script")) return { getAttribute: () => js };
    if (selector.startsWith("link")) return { getAttribute: () => css };
    return this.editing ? {} : null;
  } };
}

const next = shellKey(shell("/assets/index-new.js"));
const previous = shellKey(shell());
function phone(t, read = async () => next) {
  const state = { reloads: 0, checks: 0, matches: false };
  const storage = new Map();
  const win = Object.assign(new EventTarget(), {
    location: { reload() { state.reloads++; } },
    setTimeout, clearTimeout, matchMedia: () => state,
  });
  const doc = Object.assign(new EventTarget(), shell(), { hidden: false });
  const cleanup = [];
  for (const [key, value] of Object.entries({
    document: doc, window: win, navigator: { onLine: true },
    sessionStorage: { getItem: k => storage.get(k), setItem: (k, v) => storage.set(k,v) },
  })) {
    const old = Object.getOwnPropertyDescriptor(globalThis, key);
    Object.defineProperty(globalThis, key, { configurable: true, value });
    cleanup.push(() => old ? Object.defineProperty(globalThis,key,old) : delete globalThis[key]);
  }
  const stop = watchPageUpdates(signal => { state.checks++; return read(signal); });
  t.after(() => { stop(); for (const restore of cleanup) restore(); });
  const visibility = hidden => {
    doc.hidden = hidden;
    doc.dispatchEvent(new Event("visibilitychange"));
  };
  const fire = type => win.dispatchEvent(new Event(type));
  const resume = async () => {
    visibility(true);
    fire("pagehide");
    visibility(false);
    fire("pageshow");
    await tick();
  };
  return { state, doc, resume, visibility, fire, stop };
}

test("only production HomeLab HTML with both hashed entry files identifies a build", () => {
  assert.ok(previous);
  assert.notEqual(next, previous);
  assert.notEqual(shellKey(shell(undefined, "/assets/index-b.css")), previous);
  assert.equal(shellKey(shell("/src/main.tsx")), null);
  assert.equal(shellKey(shell("//other/assets/index-a.js")), null);
  assert.equal(shellKey(shell(undefined, null)), null);
  assert.equal(shellKey(shell(undefined, undefined, "Error")), null);
});

test("one check per phone return, no initial check, duplicate reloads suppressed", async t => {
  const { state, fire, resume, stop } = phone(t);
  fire("pageshow");
  assert.equal(state.checks, 0);
  await resume();
  assert.equal(state.checks, 1);
  assert.equal(state.reloads, 1);
  await resume();
  assert.equal(state.reloads, 1);
  stop();
  await resume();
  assert.equal(state.checks, 2);
});

test("unchanged, malformed and unreachable shells keep the current page", async t => {
  const results = [previous, null, new Error("offline"), next];
  const { state, resume } = phone(t, async () => {
    const result = results.shift();
    if (result instanceof Error) throw result;
    return result;
  });
  for (let i = 0; i < 3; i++) await resume();
  assert.equal(state.reloads, 0);
  await resume();
  assert.equal(state.reloads, 1);
});

test("desktop, offline, editors and overlapping tasks defer until another safe return", async t => {
  const { state, resume, doc } = phone(t);
  state.matches = true;
  await resume();
  state.matches = false;
  navigator.onLine = false;
  await resume();
  navigator.onLine = true;
  doc.editing = true;
  await resume();
  assert.equal(reloadIfIdle(), false);
  doc.editing = false;
  const pending = Promise.withResolvers();
  const work = keepPageFor(pending.promise);
  await assert.rejects(keepPageFor(Promise.reject(new Error("save failed"))));
  await resume();
  assert.equal(reloadIfIdle(), false);
  assert.equal(state.checks, 0);
  pending.resolve();
  await work;
  assert.equal(state.reloads, 0);
  await resume();
  assert.equal(state.reloads, 1);
});

test("a late response cannot interrupt a gesture, new draft, background or later check", async t => {
  const requests = [];
  const { state, resume, doc, fire, visibility } = phone(t, signal => {
    const req = Promise.withResolvers();
    requests.push({ ...req, signal });
    return req.promise;
  });
  await resume();
  fire("pointerdown");
  assert.ok(requests[0].signal.aborted);
  requests[0].resolve(next);
  await tick();
  await resume();
  doc.editing = true;
  requests[1].resolve(next);
  await tick();
  doc.editing = false;
  await resume();
  visibility(true);
  assert.ok(requests[2].signal.aborted);
  visibility(false);
  requests[2].resolve(next);
  await tick();
  assert.equal(state.reloads, 0);
  requests[3].resolve(next);
  await tick();
  assert.equal(state.reloads, 1);
});

test("page transitions also work when only pagehide/pageshow are delivered", async t => {
  const { state, fire } = phone(t);
  fire("pagehide");
  fire("pageshow");
  await tick();
  assert.equal(state.reloads, 1);
});

test("blurred alias and DNS drafts, pending policy confirmations and live jobs hold updates", () => {
  const source = path => readFileSync(new URL("../src/components/" + path + ".tsx", import.meta.url), "utf8");
  assert.match(source("v5/AliasForm"), /useDeferPageUpdate\(true\)/);
  assert.match(source("observe/DnsObservePanel"), /useDeferPageUpdate\(busy .*arming.*draft.domain.*draft.a.*draft.aaaa/);
  assert.match(source("v5/DevicePolicyEditor"), /useDeferPageUpdate\(.*edits.*ticket.*confirmDelete.*busy/);
  assert.match(source("v5/SpeedV5"), /useDeferPageUpdate\(running\)/);
  assert.match(source("DriveFileBrowser"), /keepPageFor\(uploadDriveFiles\(/);
});
