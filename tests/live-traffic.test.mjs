import test from "node:test";
import assert from "node:assert/strict";
import { createServer } from "vite";

test("long history uses completion-based scheduling and aborts on hide", async (t) => {
  const vite = await createServer({
    configFile: false, appType: "custom", optimizeDeps: { noDiscovery: true }, esbuild: { jsx: "automatic" },
    server: { middlewareMode: true, watch: null, hmr: false, ws: false },
  });
  t.after(() => vite.close());
  const { historyInterval, pollVisible } = await vite.ssrLoadModule("/src/engine/visiblePolling.ts");
  for (const key of ["7d", "30d", "90d"]) assert.equal(historyInterval(key, 6000), 60000);
  assert.equal(historyInterval("24h", 6000), 6000);
  const doc = Object.assign(new EventTarget(), { hidden: false });
  globalThis.document = doc;
  const timers = new Set();
  globalThis.window = { setTimeout(fn) { timers.add(fn); return fn; }, clearTimeout(fn) { timers.delete(fn); } };
  t.after(() => { delete globalThis.document; delete globalThis.window; });
  let finish;
  let aborted = 0;
  const stop = pollVisible(() => new Promise((resolve) => { finish = resolve; }), () => aborted++, 60000, true);
  assert.equal(timers.size, 0);
  doc.hidden = true;
  doc.dispatchEvent(new Event("visibilitychange"));
  finish();
  await new Promise((resolve) => setImmediate(resolve));
  assert.deepEqual([timers.size, aborted], [0, 1]);
  doc.hidden = false;
  doc.dispatchEvent(new Event("visibilitychange"));
  finish();
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(timers.size, 1);
  stop();
  assert.deepEqual([timers.size, aborted], [0, 2]);
});
