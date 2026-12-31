import { tr } from "../../i18n/index.ts";
import type { AIAssetsActionRequest } from "../../engine/api/controlPlaneApi";

export type AssetsTab = "recall" | "mcps" | "skills" | "machines";

export type AssetsActionExecutor = (
  key: string,
  req: AIAssetsActionRequest,
  successLabel: string,
) => Promise<void>;

export const MCP_COMPUTE_LANES: Record<string, { laneId: string; shortLabel: string }> = {
  ocr: { laneId: "ocr_document", shortLabel: "OCR 算力通道" },
  blurt: { laneId: "omni_realtime", shortLabel: "实时语音 / Omni" },
  asr: { laneId: "voice_dictation", shortLabel: "听译语音通道" },
  memfw: { laneId: "embedding", shortLabel: "向量嵌入通道" },
  "homelab-os": { laneId: "decision", shortLabel: "决策调度通道" },
};

export const CLIENT_LABELS: Record<string, string> = {
  "antigravity-config": "Antigravity 全局",
  antigravity: "Antigravity 应用",
  claude: "Claude Code",
  codex: "Codex",
  gemini: "Gemini CLI",
  cursor: "Cursor",
  opencode: "OpenCode",
};

export const SKILL_CLIENT_LIST: ReadonlyArray<{ id: string; label: string }> = [
  { id: "gemini", label: "Antigravity / Gemini" },
  { id: "claude", label: "Claude" },
  { id: "codex", label: "Codex" },
];

export const SYNC_MCP_CLIENT_OPTIONS: ReadonlyArray<string> = [
  "claude",
  "codex",
  "antigravity-config",
  "antigravity",
  "gemini",
  "cursor",
  "opencode",
];

export function humanAgo(tsMs?: number): string {
  if (!tsMs) return "—";
  const sec = Math.max(0, Math.round((Date.now() - tsMs) / 1000));
  if (sec < 60) return tr("{0} 秒前", sec);
  const min = Math.floor(sec / 60);
  if (min < 60) return tr("{0} 分钟前", min);
  return tr("{0} 小时前", Math.floor(min / 60));
}

export function skillStatusBadge(status: string): { label: string; cls: string } {
  switch (status) {
    case "synced":
      return { label: tr("已同步"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
    case "drifted":
      return { label: tr("版本漂移"), cls: "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]" };
    case "missing":
      return { label: tr("未安装"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
    case "extra":
      return { label: tr("仅该机"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
    default:
      return { label: status, cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
  }
}
