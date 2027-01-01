import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { shellKey } from "../src/engine/pageUpdate.ts";
import { activateLang, tr } from "../src/i18n/index.ts";
import { EN } from "../src/i18n/en.ts";

const read = (rel) => readFileSync(new URL(`../${rel}`, import.meta.url), "utf8");

function mockShell(title, script = "/assets/index-abc123.js", style = "/assets/index-abc123.css") {
  return {
    querySelector(sel) {
      if (sel.startsWith("script")) return { getAttribute: () => script };
      if (sel.startsWith("link")) return { getAttribute: () => style };
      if (sel === "title") return { textContent: title };
      if (sel === "#root") return {};
      return null;
    },
  };
}

test("HL-17: shellKey recognizes HomeLab Pro HTML shell in addition to HomeLab", () => {
  assert.equal(shellKey(mockShell("HomeLab Pro")), "/assets/index-abc123.js|/assets/index-abc123.css");
  assert.equal(shellKey(mockShell("HomeLab")), "/assets/index-abc123.js|/assets/index-abc123.css");
  assert.equal(shellKey(mockShell("HomeLab · Studio")), "/assets/index-abc123.js|/assets/index-abc123.css");
  assert.equal(shellKey(mockShell("Sign in")), null);
});

test("HL-18/HL-19/HL-24: WorkQueueMonitorPanel uses httpEventSource, stale-request guard, explicit error panel and tr()", () => {
  const src = read("src/features/compute/WorkQueueMonitorPanel.tsx");
  assert.match(src, /httpEventSource(?:<[^>]+>)?\(/, "must connect SSE via httpEventSource");
  assert.doesNotMatch(src, /new EventSource\(/, "must not bypass httpEventSource with raw EventSource");
  assert.match(src, /reqSeqRef\.current/, "must guard against out-of-order lane filter responses");
  assert.match(src, /loadError/, "must surface explicit loadError state instead of spinning forever");
  assert.match(src, /function getLaneMeta\(/, "must resolve lane labels lazily with tr()");
});

test("HL-24: WorkQueue 5-lane labels translate cleanly in EN mode", () => {
  activateLang("en", EN);
  try {
    for (const label of ["L0 实时交互", "L1 在线视频", "L2 检索推理", "L3 编译批处理", "L4 潮汐后台"]) {
      const en = tr(label);
      assert.ok(en && !/[\u4e00-\u9fff]/.test(en), `expected English translation for ${label}, got ${en}`);
    }
  } finally {
    activateLang("zh");
  }
});
