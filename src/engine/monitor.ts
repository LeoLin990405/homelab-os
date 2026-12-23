import { tr } from "../i18n/index.ts";
import { fmtBytes, isValidNum } from "../lib/format.ts";
import { groupKey } from "./groupKey.ts";
import { isExpandedGroup, isHiddenGroup } from "./siteHints.ts";
import type { NetworkSnapshot, ProxyGroup, RateSample } from "../types/network.ts";

export function subscriptionOrder(proxies: Record<string, { all?: string[] }>) {
  if (!proxies || typeof proxies !== "object") return [];
  const keys = Object.keys(proxies);
  const globalAll = Array.isArray(proxies.GLOBAL?.all)
    ? proxies.GLOBAL.all.filter((name): name is string => typeof name === "string")
    : [];
  // GLOBAL contains individual servers too. The group parser filters them
  // later. Append unlisted entries once for custom GLOBAL configurations.
  return [...new Set([...globalAll, ...keys])].filter(
    name => name !== "GLOBAL" && Object.hasOwn(proxies, name)
  );
}

export function selectionPath(start: string, selections: Map<string, string>) {
  const chain: string[] = [];
  let current = start;
  while (current) {
    if (chain.includes(current)) return [...chain, tr("循环引用")];
    chain.push(current);
    current = selections.get(current) ?? "";
  }
  return chain;
}

export function mainPath(mode: string, selections: Map<string, string>) {
  if (mode === "direct") return ["DIRECT"];
  const root = mode === "global" ? "GLOBAL" : [...selections.keys()].find(k => groupKey(k) === "proxy");
  return root && selections.has(root) ? selectionPath(root, selections) : [];
}

export function defaultExpanded(group: ProxyGroup) {
  return groupKey(group.name) === "proxy" || isExpandedGroup(group.name);
}

export function isInternalOrAutoGroup(group: ProxyGroup): boolean {
  if (group.mode !== "select") return true;
  if (group.options.length <= 1) return true;
  const clean = group.name.trim();
  if (/Speedtest/i.test(clean)) return true;
  return isHiddenGroup(clean);
}

export type DelayResult = "done" | "failed" | "partial";
export type DelayTest = { group?: string; status: "running" | Exclude<DelayResult, "done"> } | null;

export function delayButton(test: DelayTest, group?: string) {
  const running = test?.status === "running";
  return {
    testing: running && test.group === group,
    disabled: running && test.group !== group,
    failureLabel: test && test.group === group && !running
      ? test.status === "partial" ? tr("部分失败") : tr("测速失败") : undefined,
  };
}

export { fmtBytes as fmtTrafficBytes } from "../lib/format.ts";

export function liveTotals24h(snap: NetworkSnapshot) {
  const counts = snap.traffic24h;
  return counts ? { total: fmtBytes(counts.total), proxy: fmtBytes(counts.proxy) } : undefined;
}

export function rateLabel(bytes: number) {
  if (!isValidNum(bytes) || bytes < 0) return "—";
  if (bytes < 1024) return Math.round(bytes) + " B/s";
  const unit = bytes < 1024 ** 2 ? 1 : bytes < 1024 ** 3 ? 2 : 3;
  const value = bytes / 1024 ** unit;
  return value.toFixed(value >= 100 ? 0 : value >= 10 ? 1 : 2) + ["", " KB/s", " MB/s", " GB/s"][unit];
}

const rateCapacity = 1200;
const sampleMs = 2000;
export const rateStroke = 2;
const pitch = rateStroke + 1;

function sameRatePoint(a: RateSample, b: RateSample): boolean {
  return Object.is(a.at, b.at) && Object.is(a.up, b.up) && Object.is(a.down, b.down);
}

function isValidRatePoint(p: unknown): p is RateSample {
  if (!p || typeof p !== "object") return false;
  const r = p as Partial<RateSample>;
  return Number.isFinite(r.at) && Number.isFinite(r.up) && Number.isFinite(r.down);
}

// The frequent response contains only a tail. A reset or a non-overlapping
// tail starts a new series, so a counter reset never joins unrelated runs.
export function mergeRates(previous: RateSample[], incoming: RateSample[] = []) {
  if (!Array.isArray(incoming) || incoming.length === 0) {
    return previous.length === 0 ? previous : [];
  }
  const incomingList: unknown[] = incoming;
  const valid: RateSample[] = incomingList.every(isValidRatePoint)
    ? incoming
    : incomingList.filter(isValidRatePoint);
  if (valid.length === 0) return previous.length === 0 ? previous : [];

  const overlap = previous.findIndex((p) => p.at === valid[0].at);
  if (overlap <= 0) {
    const next = valid.slice(-rateCapacity);
    if (
      overlap === 0 &&
      previous.length === next.length &&
      previous.every((p, i) => sameRatePoint(p, next[i]))
    ) {
      return previous;
    }
    return next;
  }
  const start = Math.max(0, overlap + valid.length - rateCapacity);
  if (
    start === 0 &&
    overlap + valid.length === previous.length &&
    valid.every((p, i) => sameRatePoint(previous[overlap + i], p))
  ) {
    return previous;
  }
  return previous.slice(start, overlap).concat(valid);
}

export function rateWindow(samples: RateSample[], at: number, width: number) {
  const points: (RateSample & { x: number })[] = [];
  // Work backwards from the right edge in whole CSS pixels. Missing ticks
  // leave empty slots instead of stretching adjacent columns or inventing data.
  let x = Math.floor(width) - rateStroke / 2;
  let newer: RateSample | undefined;
  for (let i = samples.length - 1; i >= 0; i--) {
    const p = samples[i];
    if (!Number.isFinite(p.at) || p.at > at + 500 || at - p.at >= rateCapacity * sampleMs ||
      !Number.isFinite(p.up) || !Number.isFinite(p.down) || p.up < 0 || p.down < 0) continue;
    if (newer) {
      if (p.at >= newer.at) continue;
      x -= pitch * Math.max(1, Math.round((newer.at - p.at) / sampleMs));
    }
    if (x < rateStroke / 2) break;
    points.push({...p, x});
    newer = p;
  }
  points.reverse();
  const last = points.at(-1);
  const up = Math.max(0, ...points.map(p => p.up));
  const down = Math.max(0, ...points.map(p => p.down));
  return {
    points, width,
    latest: last && at - last.at <= 6000 ? last : undefined,
    up, down,
    upAt: points.find(p => p.up === up)?.at,
    downAt: points.find(p => p.down === down)?.at,
  };
}

const HOUR_LABEL_FMT = new Intl.DateTimeFormat("zh-CN", {
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});
const hourLabelCache = new Map<number, string>();

function formatHourBucketLabel(hourBucket: number): string {
  const cached = hourLabelCache.get(hourBucket);
  if (cached !== undefined) return cached;
  const label = HOUR_LABEL_FMT.format(hourBucket * 3600000);
  if (hourLabelCache.size >= 128) hourLabelCache.clear();
  hourLabelCache.set(hourBucket, label);
  return label;
}

export function observedHours(at: number, hours: {hour: number; samples: number; online: number; maxLatency: number}[]): NetworkSnapshot["ispTimeline"] {
  const hourMap = hours.length > 0 ? new Map(hours.map((item) => [item.hour, item])) : undefined;
  const baseHour = Math.floor(at / 3600000) - 23;
  return Array.from({length: 24}, (_, idx) => {
    const hour = baseHour + idx;
    const h = hourMap?.get(hour);
    const samples = h && h.samples > 0 ? h.samples : 0;
    const online = h ? Math.max(0, Math.min(samples, h.online)) : 0;
    const offlineSamples = Math.max(0, samples - online);
    let status: NetworkSnapshot["ispTimeline"][number]["status"];
    if (!h || samples <= 0) {
      status = "unknown";
    } else if (offlineSamples > 0) {
      // WAN probes run every 15s (240/hr). Grade by offline sample count so
      // partial hours (e.g. right after top-of-hour) never misclassify 1 redial
      // as a full outage, while real multi-minute drops (>=6 samples / ~90s)
      // always surface as outage.
      if (online === 0 || offlineSamples >= 6) {
        status = "outage";
      } else if (offlineSamples <= 2 && h.maxLatency <= 60) {
        status = "minor";
      } else {
        status = "degraded";
      }
    } else if (h.maxLatency <= 0) {
      status = "unknown";
    } else if (h.maxLatency > 60) {
      status = "degraded";
    } else {
      status = "healthy";
    }
    const latencyMs = h && isValidNum(h.maxLatency) && h.maxLatency > 0 ? h.maxLatency : undefined;
    return {
      hourLabel: formatHourBucketLabel(hour),
      status,
      ...(latencyMs !== undefined ? { latencyMs } : {}),
      wanUsed: "WAN1",
      ...(samples > 0 ? { samples } : {}),
      ...(offlineSamples > 0 ? { offlineSamples } : {}),
    };
  });
}
