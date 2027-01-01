import { tr } from "../i18n/index.ts";

export interface HumanMemoryTitle {
  displayTitle: string;
  kindLabel?: string;
  raw?: string;
}

export interface CandidateSummaryBullet {
  label: string;
  text: string;
}

export interface CandidateBodySummary {
  bullets: CandidateSummaryBullet[];
  isTechnicalLog: boolean;
}

const SLUG_PREFIX_KINDS: Array<{ prefix: string; label: () => string }> = [
  { prefix: "project_", label: () => tr("项目记录") },
  { prefix: "decision_", label: () => tr("架构决策") },
  { prefix: "feedback_", label: () => tr("协作偏好") },
  { prefix: "reference_", label: () => tr("工具参考") },
  { prefix: "user_", label: () => tr("个人偏好") },
];

const EXACT_TITLE_MAP: Record<string, () => string> = {
  index: () => tr("项目记忆总索引"),
  readme: () => tr("记忆库说明文档"),
};

const PHRASE_REPLACEMENTS: Array<[RegExp, () => string]> = [
  [/\breal[_ -]?home[_ -]?guard\b/gi, () => tr("主目录隔离护栏")],
  [/\bconversation[_ -]?store\b/gi, () => tr("跨端对话库")],
  [/\bnorth[_ -]?star\b/gi, () => tr("核心原则")],
  [/\bagent[_ -]?collaboration\b/gi, () => tr("智能体协作")],
  [/\bmulti[_ -]?agent\b/gi, () => tr("多智能体")],
  [/\bdev[_ -]?hygiene\b/gi, () => tr("开发规范")],
  [/\bpublic[_ -]?history[_ -]?no[_ -]?rewrite\b/gi, () => tr("公共提交历史禁止改写")],
  [/\bmatched[_ -]?benchmark\b/gi, () => tr("对照性能评测")],
  [/\bpost[_ -]?maintenance\b/gi, () => tr("维护后")],
  [/\bmutant[_ -]?gaps?\b/gi, () => tr("变异测试缺口")],
  [/\bgap[_ -]?fix\b/gi, () => tr("缺口修复")],
  [/\bworker[_ -]?startup\b/gi, () => tr("任务进程启动")],
  [/\bworker[_ -]?tmpdir\b/gi, () => tr("任务进程临时目录")],
  [/\btiming[_ -]?gate\b/gi, () => tr("耗时门禁")],
  [/\blatency[_ -]?rebase\b/gi, () => tr("延迟优化与代码变基")],
  [/\bnetcoffee[_ -]?toolkit\b/gi, () => tr("网络出口检测工具")],
  [/\bmem0\b/gi, () => "Mem0"],
  [/\bmemfw\b/gi, () => tr("记忆引擎")],
  [/\bha500\b/gi, () => tr("飞牛 HA500")],
  [/\bgen8\b/gi, () => tr("飞牛 Gen8")],
  [/\bm2\b/gi, () => tr("M2 笔记本")],
  [/\bm4a\b/gi, () => tr("Mac mini M4a")],
  [/\bm5\b/gi, () => tr("主力机 M5")],
  [/\barrays?\b/gi, () => tr("磁盘阵列")],
  [/\bstorage\b/gi, () => tr("存储")],
  [/\bworkpool\b/gi, () => tr("工作池")],
  [/\bgateway\b/gi, () => tr("网关")],
  [/\bmain\b/gi, () => tr("主分支")],
  [/\bevo[_ -]?w1\b/gi, () => tr("演化第一阶段")],
  [/\btmpdir\b/gi, () => tr("临时目录")],
  [/\bworker\b/gi, () => tr("任务进程")],
  [/\bstartup\b/gi, () => tr("启动")],
  [/\bbenchmark\b/gi, () => tr("性能评测")],
  [/\btoolkit\b/gi, () => tr("工具集")],
];

const TAG_MAP: Record<string, () => string> = {
  memfw: () => tr("记忆引擎"),
  real_home_guard: () => tr("主目录护栏"),
  "real-home-guard": () => tr("主目录护栏"),
  change: () => tr("变更记录"),
  "change-event": () => tr("变更记录"),
  "change-record": () => tr("变更记录"),
  "evo-w1": () => tr("演化阶段"),
  evo_w1_gap_fix: () => tr("缺口修复"),
  merge: () => tr("代码合并"),
  "user-preference": () => tr("使用习惯"),
  preference: () => tr("使用习惯"),
  shell: () => tr("命令行"),
  homelab: () => tr("机房运维"),
  storage: () => tr("存储分层"),
  nas: () => tr("飞牛 NAS"),
  "all-flash-nas": () => tr("全闪 NAS"),
  backup: () => tr("冷备归档"),
  qmd: () => tr("知识索引"),
  lancedb: () => tr("全文向量"),
  qdrant: () => tr("记忆向量"),
  sync: () => tr("同步策略"),
  consolidated: () => tr("整合归档"),
  hardware: () => tr("硬件选型"),
  nuc: () => "NUC",
  rk3588: () => "RK3588",
  decision: () => tr("架构决策"),
  project: () => tr("项目记录"),
  feedback: () => tr("协作习惯"),
  reference: () => tr("工具参考"),
  compute: () => tr("算力调度"),
  network: () => tr("网络与出口"),
  ops: () => tr("日常运维"),
};

function hasChinese(text: string): boolean {
  return /[\u4e00-\u9fff]/.test(text);
}

function chineseRatio(text: string): number {
  const clean = text.replace(/\s+/g, "");
  if (!clean) return 0;
  const cjk = clean.match(/[\u4e00-\u9fff]/g)?.length ?? 0;
  return cjk / clean.length;
}

export function humanizeMemoryTag(tag: string): string {
  const clean = tag.trim().replace(/^#/, "");
  const key = clean.toLowerCase();
  if (TAG_MAP[key]) return TAG_MAP[key]();
  return clean;
}

export function humanizeMemoryLayer(layer?: string): string {
  switch ((layer || "").toLowerCase()) {
    case "anchor":
      return tr("核心锚点");
    case "consolidated":
      return tr("已沉淀");
    default:
      return tr("近期活跃");
  }
}

export function humanizeMemoryTier(tier?: string): string {
  switch ((tier || "").toLowerCase()) {
    case "cold":
      return tr("冷存归档");
    case "hot":
      return tr("常驻热存");
    default:
      return "";
  }
}

export function humanizeMemoryPrivacy(privacy?: string): string {
  switch ((privacy || "").toLowerCase()) {
    case "shared":
      return tr("多端共享");
    case "local-private":
      return tr("仅本机私密");
    case "public":
      return tr("公开");
    default:
      return "";
  }
}

export function humanizeSuggestionKind(kind?: string): string {
  switch ((kind || "").toLowerCase()) {
    case "conflicts":
      return tr("可能与旧记忆冲突");
    case "duplicates":
      return tr("疑似重复记录");
    default:
      return tr("相关旧记忆");
  }
}

export function humanizeCandidateCategory(cat: string): string {
  switch (cat) {
    case "remember":
      return tr("待审记忆候选");
    case "nightly":
      return tr("夜间自动整理");
    case "approved":
      return tr("已采纳入库");
    case "rejected":
      return tr("已驳回归档");
    default:
      return cat;
  }
}

export function humanizeMemoryTitle(rawTitle: string): HumanMemoryTitle {
  const trimmed = (rawTitle || "").trim();
  if (!trimmed) return { displayTitle: tr("未命名记忆") };

  const low = trimmed.toLowerCase();
  if (EXACT_TITLE_MAP[low]) {
    return { displayTitle: EXACT_TITLE_MAP[low](), raw: trimmed };
  }

  // Nightly summaries like "Nightly Summary 2026-12-27" or "2026-12-27"
  const nightlyDate = trimmed.match(/(\d{4}-\d{2}-\d{2})/);
  if (nightlyDate && (/nightly/i.test(trimmed) || /^\d{4}-\d{2}-\d{2}/.test(trimmed))) {
    return {
      displayTitle: tr("夜间记忆整理（{0}）", nightlyDate[1]),
      kindLabel: tr("夜间摘要"),
      raw: trimmed,
    };
  }

  let working = trimmed;
  let kindLabel: string | undefined;

  for (const p of SLUG_PREFIX_KINDS) {
    if (working.toLowerCase().startsWith(p.prefix)) {
      kindLabel = p.label();
      working = working.slice(p.prefix.length);
      break;
    }
  }

  // Strip trailing compact date stamps (_20260914 / _202610) and short commit hashes (7e85e71f, 087-d5a)
  let dateTag = "";
  const dateSuffix = working.match(/[_ -](20\d{2})(\d{2})(\d{2})?$/);
  if (dateSuffix) {
    dateTag = dateSuffix[3]
      ? `${dateSuffix[1]}-${dateSuffix[2]}-${dateSuffix[3]}`
      : `${dateSuffix[1]}-${dateSuffix[2]}`;
    working = working.slice(0, working.length - dateSuffix[0].length);
  }
  working = working.replace(/[\s_-]+(?:[0-9a-f]{7,10}|087-d5a)$/i, "").trim();

  // If already rich Chinese prose (e.g. user-authored or Chinese candidate title), keep it crisp
  if (chineseRatio(working) >= 0.35 && !working.includes("_")) {
    const cleaned = working.replace(/\bmemfw\b/gi, tr("记忆引擎")).replace(/\s{2,}/g, " ").trim();
    return {
      displayTitle: dateTag ? `${cleaned} (${dateTag})` : cleaned,
      kindLabel,
      raw: cleaned !== trimmed ? trimmed : undefined,
    };
  }

  // Normalize underscores/hyphens to spaces before word-boundary phrase matching
  let translated = working.replace(/[_]+/g, " ").replace(/\s*-\s*/g, " ");
  for (const [re, repl] of PHRASE_REPLACEMENTS) {
    translated = translated.replace(re, () => repl());
  }
  translated = translated.replace(/\s{2,}/g, " ").trim();

  const finalTitle = dateTag ? `${translated} (${dateTag})` : translated || trimmed;
  return {
    displayTitle: finalTitle,
    kindLabel,
    raw: finalTitle !== trimmed ? trimmed : undefined,
  };
}

export function summarizeCandidateBody(
  body: string,
  opts: { category?: string; signalCount?: number; conflictCount?: number } = {},
): CandidateBodySummary {
  const txt = (body || "").trim();
  const bullets: CandidateSummaryBullet[] = [];

  if (opts.category === "nightly") {
    const n = opts.signalCount ?? 0;
    if (n === 0) {
      bullets.push({
        label: tr("整理结论"),
        text: tr("当晚未识别到需要沉淀的新偏好或关键决策，可直接归档清理。"),
      });
    } else {
      bullets.push({
        label: tr("整理结论"),
        text: tr("当晚共提取出 {0} 条值得关注的记忆线索，请在下方核对具体内容。", n),
      });
    }
    return { bullets, isTechnicalLog: false };
  }

  if (!txt) {
    return { bullets, isTechnicalLog: false };
  }

  const isTechLog =
    chineseRatio(txt) < 0.15 &&
    /\b(owner|branch|commit|pytest|passed|failed|rollback|revert|ruff|status[ =]+completed)\b/i.test(txt);

  if (isTechLog) {
    const ownerM = txt.match(/\bowner[ =]+([A-Za-z0-9_-]+)/i);
    const branchM = txt.match(/\b(?:local\s+)?branch\s+([A-Za-z0-9._/-]+)/i);
    const completed = /\bstatus[ =]+completed\b/i.test(txt);
    const passedMatches = [...txt.matchAll(/(\d+)\s+passed/gi)].map((m) => Number(m[1]));
    const maxPassed = passedMatches.length > 0 ? Math.max(...passedMatches) : 0;
    const hasRisk = /\bRisk\b/i.test(txt);
    const hasRollback = /\bRollback\b|\bgit revert\b/i.test(txt);
    const noPush = /\bNo push\b|\bNo merge\b/i.test(txt);

    bullets.push({
      label: tr("记录性质"),
      text: ownerM
        ? tr("由 {0} 提交的阶段性开发变更记录{1}", ownerM[1], completed ? tr("（任务已完成）") : "")
        : tr("自动沉淀的开发任务变更记录"),
    });
    if (branchM) {
      bullets.push({
        label: tr("涉及分支"),
        text: tr("本地开发分支 {0}{1}", branchM[1], noPush ? tr("（尚未合入或推送远端）") : ""),
      });
    }
    if (maxPassed > 0) {
      bullets.push({
        label: tr("验证情况"),
        text: tr("自动化测试最高通过 {0} 项用例", maxPassed),
      });
    }
    if (hasRisk || hasRollback) {
      bullets.push({
        label: tr("注意事项"),
        text: hasRisk && hasRollback
          ? tr("记录中标注了未覆盖风险，并留有回滚方式")
          : hasRisk
            ? tr("记录中标注了部分环境尚未实测")
            : tr("记录中附带了版本回退方法"),
      });
    }
  } else if (hasChinese(txt)) {
    const firstLine = txt
      .split("\n")
      .map((l) => l.replace(/^#+\s*/, "").replace(/^[-*]\s*/, "").trim())
      .find((l) => l.length >= 6);
    if (firstLine) {
      bullets.push({
        label: tr("核心内容"),
        text: firstLine.length > 110 ? `${firstLine.slice(0, 110)}…` : firstLine,
      });
    }
  }

  if ((opts.conflictCount ?? 0) > 0) {
    bullets.push({
      label: tr("审阅建议"),
      text: tr("检测到 {0} 条可能冲突的旧记忆，建议对照下方关联项后再决定是否采纳入库。", opts.conflictCount!),
    });
  }

  return { bullets, isTechnicalLog: isTechLog };
}
