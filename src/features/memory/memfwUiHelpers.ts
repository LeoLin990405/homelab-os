import { useSyncExternalStore } from "react";
import { tr } from "../../i18n/index.ts";
import type { MemfwLayer } from "./memfwApi";

function subscribeBelowLg(onChange: () => void) {
  if (typeof window === "undefined") return () => {};
  const mq = window.matchMedia("(min-width: 64rem)");
  mq.addEventListener("change", onChange);
  return () => mq.removeEventListener("change", onChange);
}

export function useBelowLg(): boolean {
  return useSyncExternalStore(
    subscribeBelowLg,
    () => (typeof window !== "undefined" ? !window.matchMedia("(min-width: 64rem)").matches : false),
    () => false,
  );
}

export function fmtTime(ms?: number): string {
  if (!ms) return "";
  return new Date(ms).toLocaleDateString([], { month: "2-digit", day: "2-digit" });
}

export function fmtFullDate(ms?: number): string {
  if (!ms) return "";
  const d = new Date(ms);
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
}

export function getLayerTooltip(layer: MemfwLayer): string {
  switch (layer) {
    case "current":
      return tr("当前阶段活跃参考，会随日常对话持续演进");
    case "consolidated":
      return tr("经过验证的稳定长期知识，适合跨会话复用");
    case "anchor":
      return tr("最高优先级核心规则与偏好，每次召回优先加载");
  }
}

export async function runChunkedBatchApply(
  targets: string[],
  applyBatch: (chunk: string[]) => Promise<{
    appliedCount?: number;
    alreadyAppliedCount?: number;
    failed?: Array<{ relativePath: string; error: string }>;
  }>,
  onProgress: (start: number, end: number, total: number) => void,
  chunkSize = 20,
) {
  let appliedTotal = 0;
  let alreadyTotal = 0;
  const failedMsgs: string[] = [];
  for (let i = 0; i < targets.length; i += chunkSize) {
    const chunk = targets.slice(i, i + chunkSize);
    onProgress(i + 1, Math.min(i + chunk.length, targets.length), targets.length);
    const res = await applyBatch(chunk);
    appliedTotal += res.appliedCount ?? 0;
    alreadyTotal += res.alreadyAppliedCount ?? 0;
    for (const f of res.failed ?? []) {
      failedMsgs.push(f.error || f.relativePath);
    }
  }
  return { appliedTotal, alreadyTotal, failedMsgs };
}
