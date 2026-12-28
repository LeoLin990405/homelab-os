import assert from "node:assert/strict";
import test from "node:test";
import {
  AI_ACTION_META,
  compileAuditRecord,
  formatHumanDuration,
  formatRelativeTime,
  getActionCategory,
  getActionHumanTitle,
  resolveHumanTarget,
  translateActor,
  translateCapability,
  translateTier,
} from "../src/features/ai/aiHumanize.ts";

test("all 51 default ActionBus actions have plain-Chinese human titles and CLI examples", () => {
  const keys = Object.keys(AI_ACTION_META);
  assert.equal(keys.length, 51);
  for (const name of keys) {
    const meta = AI_ACTION_META[name];
    const title = meta.title();
    const summary = meta.summary();
    assert.ok(title.length >= 4 && !title.includes("."), `expected plain-language title for ${name}, got: ${title}`);
    assert.ok(summary.length >= 6, `expected summary for ${name}`);
    assert.ok(meta.cliExample && meta.cliExample.startsWith("hl action run "), `expected CLI example for ${name}`);
  }
});

test("compileAuditRecord resolves dynamic machine names and plain Chinese fields", () => {
  const hostMap = {
    "vps-kimi": "VPS Kimi HK",
    m4a: "Mac mini M4a",
    m5: "主力机 M5",
  };
  const now = 1_760_000_000_000;
  const res = compileAuditRecord(
    {
      id: "act_1",
      action: "machine.os_inspect",
      target: "vps-kimi/updates",
      tier: "L0",
      actor: "hub-updates",
      spokeId: "m4a",
      status: "ok",
      durationMs: 5807,
      createdAt: now - 125_000,
      finishedAt: now - 120_000,
    },
    hostMap,
    now,
  );
  assert.equal(res.headline, "巡检主机系统与可更新包");
  assert.equal(res.targetLabel, "VPS Kimi HK（可更新包）");
  assert.equal(res.actorLabel, "系统更新巡检");
  assert.equal(res.executorLabel, "Mac mini M4a");
  assert.equal(res.isManualOrAi, false);
  assert.equal(res.statusInfo.label, "成功");
  assert.equal(res.durationLabel, "5.8 秒");
  assert.equal(res.timeLabel, "2 分钟前");
  assert.equal(res.tierInfo.label, "安全查看");
});

test("resolveHumanTarget handles pid targets and unknown fallback hosts cleanly", () => {
  const map = { ha500: "飞牛 NAS HA500" };
  assert.equal(resolveHumanTarget("ha500/pid:4210", map), "飞牛 NAS HA500（进程 4210）");
  assert.equal(resolveHumanTarget("custom-node/nginx", map), "custom-node（nginx）");
  assert.equal(resolveHumanTarget("", map), "");
});

test("capabilities, actors, tiers, durations and relative time translate cleanly", () => {
  assert.equal(translateCapability("fanctl"), "风扇控制");
  assert.equal(translateCapability("knowledge"), "知识与向量库");
  assert.equal(translateCapability("memfw"), "记忆工作台");
  assert.equal(translateTier("L2").label, "高危确认");
  assert.equal(translateActor("console").isManualOrAi, true);
  assert.equal(translateActor("mcp-claude").label, "AI 代理（mcp-claude）");
  assert.equal(formatHumanDuration(152), "152 毫秒");
  assert.equal(formatHumanDuration(6575), "6.6 秒");
  assert.equal(formatRelativeTime(1_000_000, 1_010_000), "刚刚");
  assert.equal(getActionCategory({ name: "nas.status", tier: "L0", scope: "read", capability: "fnos", description: "", timeoutSec: 20 }), "nas");
  assert.equal(getActionCategory({ name: "memfw.overview", tier: "L0", scope: "read", capability: "memfw", description: "", timeoutSec: 20 }), "knowledge");
  assert.equal(getActionHumanTitle("unknown.custom_op"), "unknown.custom_op");
});
