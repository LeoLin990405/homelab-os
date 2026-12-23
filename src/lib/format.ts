import { tr } from "../i18n/index.ts";
/**
 * Canonical formatting helpers for HomeLab Console.
 * Unmeasured / missing / non-finite / negative values ALWAYS render as "—", never fabricated "0".
 */

const DASH = "—";

export function isValidNum(v: number | undefined | null): v is number {
  return typeof v === "number" && Number.isFinite(v);
}

/**
 * Formats a byte count into B / KB / MB / GB / TB.
 * Returns "—" for undefined, null, NaN, Infinity, or negative inputs.
 */
export function fmtBytes(bytes: number | undefined | null): string {
  if (!isValidNum(bytes) || bytes < 0) return DASH;
  if (bytes === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let idx = 0;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx += 1;
  }
  if (idx === 0) return `${Math.round(value)} B`;
  if (value >= 100) return `${value.toFixed(0)} ${units[idx]}`;
  return `${value.toFixed(1)} ${units[idx]}`;
}

export function fmtBytesCompact(bytes: number | undefined | null): string {
  if (!isValidNum(bytes) || bytes < 0) return DASH;
  if (bytes === 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let idx = 0;
  while (value >= 1024 && idx < units.length - 1) {
    value /= 1024;
    idx += 1;
  }
  if (idx === 0) return `${Math.round(value)} B`;
  return `${value >= 100 ? value.toFixed(0) : value.toFixed(1)} ${units[idx]}`;
}

export function fmtDiskRate(mbs: number | undefined | null): string {
  if (!isValidNum(mbs) || mbs < 0) return DASH;
  return `${fmtBytes(mbs * 1024 * 1024)}/s`;
}

export function fmtMbps(v: number | undefined | null): string {
  if (!isValidNum(v) || v < 0) return DASH;
  if (v === 0) return "0 Kbps";
  if (v >= 1000) return `${(v / 1000).toFixed(2)} Gbps`;
  if (v >= 100) return `${v.toFixed(0)} Mbps`;
  if (v >= 10) return `${v.toFixed(1)} Mbps`;
  if (v >= 1) return `${v.toFixed(2)} Mbps`;
  const kbps = v * 1000;
  if (kbps >= 10) return `${kbps.toFixed(0)} Kbps`;
  return `${kbps.toFixed(1)} Kbps`;
}

export function fmtCompactRate(v: number | undefined | null): string {
  if (!isValidNum(v) || v < 0) return DASH;
  if (v === 0) return "0";
  if (v >= 1000) return `${(v / 1000).toFixed(1)}G`;
  if (v >= 100) return `${v.toFixed(0)}M`;
  if (v >= 1) return `${v.toFixed(1)}M`;
  const kbps = v * 1000;
  return kbps >= 1 ? `${kbps.toFixed(0)}K` : "<1K";
}

export function fmtBpsRate(
  bytesPerSec: number | undefined | null,
  fallback = ""
): string {
  if (!isValidNum(bytesPerSec) || bytesPerSec <= 0) return fallback;
  const bps = bytesPerSec * 8;
  if (bps >= 1e9) return `${(bps / 1e9).toFixed(2)}G`;
  if (bps >= 1e8) return `${Math.round(bps / 1e6)}M`;
  if (bps >= 1e6) return `${(bps / 1e6).toFixed(1)}M`;
  if (bps >= 1e3) return `${Math.round(bps / 1e3)}K`;
  return `${Math.round(bps)}b`;
}

export function fmtGb(v: number | undefined | null): string {
  if (!isValidNum(v) || v < 0) return DASH;
  if (v >= 1024) return `${(v / 1024).toFixed(2)} TB`;
  if (v >= 100) return `${v.toFixed(0)} GB`;
  if (v >= 1) return `${v.toFixed(1)} GB`;
  if (v > 0) return `${(v * 1024).toFixed(0)} MB`;
  return "0 B";
}

export function fmtCount(n: number | undefined | null): string {
  if (!isValidNum(n) || n < 0) return DASH;
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(1)}M`;
  if (n >= 1000) return `${(n / 1000).toFixed(1)}K`;
  return String(Math.round(n));
}

export function formatClock(tsMs: number | undefined | null): string {
  if (!isValidNum(tsMs) || tsMs <= 0) return DASH;
  const d = new Date(tsMs);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function fmtTime(ms: number | undefined | null, withDate = true): string {
  if (!isValidNum(ms) || ms <= 0) return DASH;
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, "0");
  const clock = `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
  return withDate ? `${p(d.getMonth() + 1)}-${p(d.getDate())} ${clock}` : clock;
}

export function fmtUptimeZh(sec: number | undefined | null): string {
  if (!isValidNum(sec) || sec <= 0) return DASH;
  const days = Math.floor(sec / 86400);
  const hours = Math.floor((sec % 86400) / 3600);
  const mins = Math.floor((sec % 3600) / 60);
  if (days > 0) return tr("{0}天 {1}小时", days, hours);
  if (hours > 0) return tr("{0}小时 {1}分", hours, mins);
  return tr("{0}分钟", Math.max(1, mins));
}
