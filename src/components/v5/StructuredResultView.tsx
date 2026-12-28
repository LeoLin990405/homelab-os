import { useState } from "react";
import { tr } from "../../i18n/index.ts";

function isRecord(v: unknown): v is Record<string, unknown> {
  return Boolean(v) && typeof v === "object" && !Array.isArray(v);
}

function fmtScalar(v: unknown): string {
  if (v === null || v === undefined) return "-";
  if (typeof v === "boolean") return v ? "OK" : "NO";
  if (typeof v === "number") return Number.isInteger(v) ? String(v) : v.toFixed(1);
  if (typeof v === "string") return v;
  if (Array.isArray(v)) return v.length === 0 ? "[]" : v.slice(0, 6).map(fmtScalar).join(", ");
  return JSON.stringify(v);
}

const RESULT_KEY_LABELS: Record<string, () => string> = {
  online: () => tr("在线状态"),
  status: () => tr("状态"),
  host: () => tr("目标主机"),
  node: () => tr("节点"),
  source: () => tr("来源"),
  spokeId: () => tr("执行通道"),
  durationMs: () => tr("耗时(毫秒)"),
  updatedAt: () => tr("更新时间"),
  total: () => tr("总数"),
  count: () => tr("数量"),
  warnings: () => tr("告警数"),
  errors: () => tr("异常数"),
  healthy: () => tr("健康状态"),
  memPct: () => tr("内存占用"),
  cpuPct: () => tr("CPU 占用"),
  tempC: () => tr("温度"),
  memory: () => tr("记忆库"),
  knowledge: () => tr("知识库"),
  vector: () => tr("向量流水线"),
  docs: () => tr("文档数"),
  memories: () => tr("有效记忆"),
  candidates: () => tr("待审候选"),
  conversations: () => tr("会话数"),
};

function labelResultKey(k: string): string {
  return RESULT_KEY_LABELS[k] ? RESULT_KEY_LABELS[k]() : k;
}

function summarizeRecordRows(obj: Record<string, unknown>): Array<{ key: string; label: string; value: string; tone?: string }> {
  const rows: Array<{ key: string; label: string; value: string; tone?: string }> = [];
  for (const [k, v] of Object.entries(obj)) {
    if (v === null || v === undefined || v === "") continue;
    if (Array.isArray(v) || isRecord(v)) continue;
    const text = fmtScalar(v);
    let tone: string | undefined;
    if (v === true || /^(ok|passed|available|healthy|running|clear|green)$/i.test(text)) tone = "text-[var(--u5-ok)]";
    else if (v === false || /^(error|failed|degraded|triggered|offline)$/i.test(text)) tone = "text-[var(--u5-bad)]";
    rows.push({ key: k, label: labelResultKey(k), value: text, tone });
    if (rows.length >= 12) break;
  }
  return rows;
}

function extractPrimaryList(data: unknown): Array<Record<string, unknown>> | null {
  if (Array.isArray(data) && data.length > 0 && isRecord(data[0])) {
    return data as Array<Record<string, unknown>>;
  }
  if (!isRecord(data)) return null;
  for (const k of ["items", "hosts", "entries", "files", "events", "bsls", "backups", "routes", "disks", "findings"]) {
    const arr = data[k];
    if (Array.isArray(arr) && arr.length > 0) {
      if (isRecord(arr[0])) return arr as Array<Record<string, unknown>>;
      return arr.slice(0, 20).map((v, i) => ({ "#": i + 1, value: fmtScalar(v) }));
    }
  }
  return null;
}

export function StructuredResultView({
  title,
  data,
  onClose,
}: {
  title?: string;
  data: unknown;
  onClose?: () => void;
}) {
  const [showRaw, setShowRaw] = useState(false);
  if (data === null || data === undefined) return null;

  const list = extractPrimaryList(data);
  const topScalars = isRecord(data) ? summarizeRecordRows(data) : [];
  const nestedCards = isRecord(data)
    ? Object.entries(data)
        .filter(([, v]) => isRecord(v))
        .slice(0, 4)
        .map(([k, v]) => ({ key: k, rows: summarizeRecordRows(v as Record<string, unknown>) }))
        .filter((c) => c.rows.length > 0)
    : [];

  const hasStructured = topScalars.length > 0 || nestedCards.length > 0 || (list && list.length > 0);

  return (
    <div className="flex flex-col gap-2.5 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-3 text-[length:var(--u5-fs-xs)]">
      <div className="flex items-center justify-between gap-2 border-b border-[var(--u5-hairline)] pb-2">
        <span className="truncate u5-mono font-semibold text-[var(--u5-ink)]">
          {title || tr("执行结果")}
        </span>
        <div className="flex shrink-0 items-center gap-2">
          {hasStructured && (
            <button
              type="button"
              onClick={() => setShowRaw((v) => !v)}
              className="u5-tactile u5-mono text-[var(--u5-ink-3)] hover:text-[var(--u5-blue)]"
            >
              {showRaw ? tr("结构化视图") : "JSON"}
            </button>
          )}
          {onClose && (
            <button type="button" onClick={onClose} className="u5-tactile text-[var(--u5-blue)] hover:underline">
              {tr("关闭")}
            </button>
          )}
        </div>
      </div>

      {showRaw || !hasStructured ? (
        <pre className="max-h-[220px] overflow-auto rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-2.5 u5-mono text-[var(--u5-ink)]">
          {typeof data === "string" ? data : JSON.stringify(data, null, 2)}
        </pre>
      ) : (
        <div className="flex flex-col gap-3">
          {topScalars.length > 0 && (
            <div className="grid grid-cols-2 gap-x-6 gap-y-1.5 sm:grid-cols-3">
              {topScalars.map((r) => (
                <div key={r.key} className="flex items-baseline justify-between gap-2 border-b border-[var(--u5-hairline)] py-1">
                  <span className="truncate text-[var(--u5-ink-3)]">{r.label}</span>
                  <span className={`truncate u5-mono font-medium ${r.tone || "text-[var(--u5-ink)]"}`}>{r.value}</span>
                </div>
              ))}
            </div>
          )}

          {nestedCards.length > 0 && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              {nestedCards.map((c) => (
                <div key={c.key} className="flex flex-col gap-1 rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] p-2.5">
                  <span className="font-semibold text-[var(--u5-ink)]">{labelResultKey(c.key)}</span>
                  {c.rows.slice(0, 6).map((r) => (
                    <div key={r.key} className="flex items-baseline justify-between gap-2">
                      <span className="truncate text-[var(--u5-ink-3)]">{r.label}</span>
                      <span className={`truncate u5-mono ${r.tone || "text-[var(--u5-ink-2)]"}`}>{r.value}</span>
                    </div>
                  ))}
                </div>
              ))}
            </div>
          )}

          {list && list.length > 0 && (
            <div className="max-h-[220px] divide-y divide-[var(--u5-hairline)] overflow-y-auto border-t border-[var(--u5-hairline)]">
              {list.slice(0, 20).map((row, idx) => {
                const cols = Object.entries(row)
                  .filter(([, v]) => v !== null && v !== undefined && v !== "" && !isRecord(v) && !Array.isArray(v))
                  .slice(0, 5);
                return (
                  <div key={idx} className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1 py-1.5 u5-mono">
                    {cols.map(([k, v], ci) => (
                      <span
                        key={k}
                        className={ci === 0 ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-2)]"}
                      >
                        {ci > 0 ? `${k}: ` : ""}
                        {fmtScalar(v)}
                      </span>
                    ))}
                  </div>
                );
              })}
            </div>
          )}
        </div>
      )}
    </div>
  );
}
