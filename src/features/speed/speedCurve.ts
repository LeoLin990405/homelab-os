import type { SpeedSample } from "../../engine/liveAdapter";

export interface CurvePoint {
  t: number;
  v: number;
}

interface Slice {
  ms: number;
  span: number;
  mbps: number;
}

function toSlices(samples?: SpeedSample[]): Slice[] {
  if (!Array.isArray(samples)) return [];
  const out: Slice[] = [];
  let prev = 0;
  for (const s of samples) {
    if (!Number.isFinite(s.ms) || !Number.isFinite(s.mbps) || s.mbps < 0 || s.ms <= prev) continue;
    out.push({ ms: s.ms, span: s.ms - prev, mbps: s.mbps });
    prev = s.ms;
  }
  return out;
}

/**
 * Time-weighted running average of the measured samples, the kind of reading a speed test settles on.
 * WAN samples are already short sliding-window means, so there this is a smoothed trend, not a byte count.
 */
export function runningAverageCurve(samples?: SpeedSample[]): CurvePoint[] {
  const slices = toSlices(samples);
  if (slices.length < 2) return [];
  const start = slices[0].ms;
  const total = slices[slices.length - 1].ms - start;
  let volume = 0;
  return slices.map((s) => {
    volume += s.mbps * s.span;
    return { t: (s.ms - start) / total, v: volume / s.ms };
  });
}

const PEAK_WINDOW_MS = 1000;
const LIVE_WINDOW_MS = 1000;
const TRIM_SHARE = 0.1;

/**
 * Time-weighted average over the latest 1 s of real samples.
 * Before a full second elapses, averages all elapsed slices so the live gauge climbs smoothly
 * without flashing single-slice buffer bursts (e.g. 2.5 Gbps on a 1.16 Gbps line).
 */
export function rollingAverageMbps(samples?: SpeedSample[], windowMs = LIVE_WINDOW_MS): number | null {
  if (!Number.isFinite(windowMs) || windowMs <= 0) return null;
  const slices = toSlices(samples);
  if (slices.length === 0) return null;
  let left = windowMs;
  let covered = 0;
  let volume = 0;
  for (let i = slices.length - 1; i >= 0 && left > 0; i--) {
    const span = Math.min(left, slices[i].span);
    volume += slices[i].mbps * span;
    covered += span;
    left -= span;
  }
  return covered > 0 ? volume / covered : null;
}

/**
 * Best sustained second: level the fastest and slowest 10% of samples to their neighbours in rank,
 * then take the highest 1 s mean on the real timeline. Stalls keep their time, so bursts never join up.
 * Single samples are buffer bursts (a proxy can read 2.5 Gbps on a 1.16 Gbps line), so they are never a peak.
 * Levelled bursts can fall below the measured average; a peak is at least that average.
 */
export function measuredPeak(samples?: SpeedSample[], averageMbps?: number | null): number | null {
  const slices = toSlices(samples);
  if (slices.length < 2) return null;
  const cut = slices.length >= 3 ? Math.ceil(slices.length * TRIM_SHARE) : 0;
  const ranked = slices.map((s) => s.mbps).sort((a, b) => a - b);
  const low = ranked[cut];
  const high = ranked[ranked.length - 1 - cut];

  let best = 0;
  for (let end = 0; end < slices.length; end++) {
    let left = PEAK_WINDOW_MS;
    let volume = 0;
    for (let i = end; i >= 0 && left > 0; i--) {
      const span = Math.min(left, slices[i].span);
      volume += Math.min(high, Math.max(low, slices[i].mbps)) * span;
      left -= span;
    }
    if (left <= 0) best = Math.max(best, volume / PEAK_WINDOW_MS);
  }
  const peak = Math.max(best, Number.isFinite(averageMbps) ? Number(averageMbps) : 0);
  return peak > 0 ? peak : null;
}
