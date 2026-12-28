import assert from "node:assert/strict";
import test from "node:test";
import {
  humanizeCandidateCategory,
  humanizeMemoryLayer,
  humanizeMemoryPrivacy,
  humanizeMemoryTag,
  humanizeMemoryTier,
  humanizeMemoryTitle,
  humanizeSuggestionKind,
  summarizeCandidateBody,
} from "../src/semantic/memory.ts";

test("humanizeMemoryTitle translates machine slugs into plain Chinese while preserving Chinese titles", () => {
  const s1 = humanizeMemoryTitle("project_memfw_m2_conversation_store");
  assert.equal(s1.kindLabel, "项目记录");
  assert.ok(s1.displayTitle.includes("记忆引擎") && s1.displayTitle.includes("跨端对话库"), s1.displayTitle);

  const s2 = humanizeMemoryTitle("decision_north_star_agent_collaboration");
  assert.equal(s2.kindLabel, "架构决策");
  assert.ok(s2.displayTitle.includes("核心原则") && s2.displayTitle.includes("智能体协作"), s2.displayTitle);

  const s3 = humanizeMemoryTitle("project_ha500_post_maintenance_arrays_20260914");
  assert.ok(s3.displayTitle.includes("飞牛 HA500") && s3.displayTitle.includes("2026-09-14"), s3.displayTitle);

  const cn = humanizeMemoryTitle("给用户提供 bash 命令时拆分成独立小命令");
  assert.equal(cn.displayTitle, "给用户提供 bash 命令时拆分成独立小命令");

  const idx = humanizeMemoryTitle("INDEX");
  assert.equal(idx.displayTitle, "项目记忆总索引");

  const nightly = humanizeMemoryTitle("Nightly Summary 2026-12-27");
  assert.equal(nightly.displayTitle, "夜间记忆整理（2026-12-27）");
});

test("memory tags, layers, privacy, tiers, categories and suggestions translate cleanly", () => {
  assert.equal(humanizeMemoryTag("user-preference"), "使用习惯");
  assert.equal(humanizeMemoryTag("change-event"), "变更记录");
  assert.equal(humanizeMemoryTag("memfw"), "记忆引擎");
  assert.equal(humanizeMemoryLayer("anchor"), "核心锚点");
  assert.equal(humanizeMemoryTier("hot"), "常驻热存");
  assert.equal(humanizeMemoryPrivacy("shared"), "多端共享");
  assert.equal(humanizeMemoryPrivacy("local-private"), "仅本机私密");
  assert.equal(humanizeSuggestionKind("conflicts"), "可能与旧记忆冲突");
  assert.equal(humanizeCandidateCategory("remember"), "待审记忆候选");
});

test("summarizeCandidateBody extracts plain-Chinese bullets from English Codex change logs and nightly digests", () => {
  const log =
    "2026-12-25T05:00:15Z owner Codex status completed local branch evo/p4-guard-p1-1 tests/test_guard.py. Final guard 90 passed, 504 passed. Risk real daemon unverified. Rollback git revert 7e85e71f. No push or merge.";
  const sum = summarizeCandidateBody(log, { category: "remember", conflictCount: 5 });
  assert.equal(sum.isTechnicalLog, true);
  assert.ok(sum.bullets.some((b) => b.text.includes("Codex") && b.text.includes("已完成")));
  assert.ok(sum.bullets.some((b) => b.text.includes("504")));
  assert.ok(sum.bullets.some((b) => b.text.includes("5 条可能冲突")));

  const emptyNightly = summarizeCandidateBody("# Nightly\n## signals (0)", { category: "nightly", signalCount: 0 });
  assert.ok(emptyNightly.bullets[0].text.includes("可直接归档清理"));
});
