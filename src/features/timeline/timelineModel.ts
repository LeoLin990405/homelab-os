import type { LiveClientAuditEvent } from "../../engine/liveAdapter";
import type { AuditEvent } from "../../components/tools/toolsApi";

/** One event of /api/v1/timeline. Exactly one of `client` and `audit` is set. */
export interface TimelineEntry {
  id: string;
  ts: number;
  client?: LiveClientAuditEvent;
  audit?: AuditEvent;
}

export interface TimelinePage {
  ok: boolean;
  entries: TimelineEntry[];
  next: number;
  devicesSince?: number;
}

export type TimelineGroup = "presence" | "roam" | "wan" | "autopilot" | "operation" | "system";
export type TimelineTone = "ok" | "blue" | "warn" | "bad" | "off";

/** A line of the stream: one event, or several that tell the same story. */
export interface TimelineRow {
  id: string;
  ts: number;
  /** Oldest event of the row; equals `ts` for a single event. */
  startTs: number;
  kind: "single" | "repeat" | "flap" | "mass";
  group: TimelineGroup;
  tone: TimelineTone;
  /** Newest first. */
  entries: TimelineEntry[];
}

export const DAY_MS = 86_400_000;
export const KEEP_DAYS = 90;
const FLAP_GAP_MS = 30 * 60_000;
const FLAP_MIN = 3;
const MASS_MIN = 5;
const REPEAT_GAP_MS = 10 * 60_000;

export function dayStart(ts: number): number {
  const d = new Date(ts);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
}

/** Midnight `days` calendar days away; a plain ±24 h would slip where clocks change. */
export function shiftDay(start: number, days: number): number {
  const d = new Date(start);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() + days).getTime();
}

export function groupOf(e: TimelineEntry): TimelineGroup {
  if (e.client) return e.client.kind === "online" || e.client.kind === "offline" ? "presence" : "roam";
  switch (e.audit?.category) {
    case "device":
      return "presence";
    case "wan":
      return "wan";
    case "autopilot":
      return "autopilot";
    case "operation":
    case "safeops":
      return "operation";
    default:
      return "system";
  }
}

export function toneOf(e: TimelineEntry): TimelineTone {
  if (e.client) {
    if (e.client.kind === "online") return "ok";
    if (e.client.kind === "offline") return "off";
    return e.client.kind === "roam" ? "blue" : "warn";
  }
  if (e.audit?.level === "critical") return "bad";
  if (e.audit?.level === "warn") return "warn";
  return e.audit?.level === "notice" ? "blue" : "off";
}

const minuteOf = (ts: number) => Math.floor(ts / 60_000);
const isPresence = (e: TimelineEntry) => e.client?.kind === "online" || e.client?.kind === "offline";

function row(kind: TimelineRow["kind"], entries: TimelineEntry[], id = entries[0].id): TimelineRow {
  const newest = entries[0];
  const tone = kind === "flap" ? "warn" : toneOf(newest);
  return { id: `${kind}-${id}`, ts: newest.ts, startTs: entries[entries.length - 1].ts, kind, group: groupOf(newest), tone, entries };
}

/**
 * Turns raw events (newest first) into readable rows: many devices changing in
 * the same minute, one device dropping in and out, and the same audit line
 * repeating each become one row. No event is lost; a row keeps all of its own.
 * Rows never span two days, so each day adds up on its own.
 */
export function foldTimeline(entries: readonly TimelineEntry[]): TimelineRow[] {
  const taken = new Set<TimelineEntry>();
  const rows: TimelineRow[] = [];

  const minutes = new Map<string, TimelineEntry[]>();
  for (const e of entries) {
    if (!isPresence(e)) continue;
    const key = `${minuteOf(e.ts)}-${e.client?.kind}`;
    const list = minutes.get(key);
    if (list) list.push(e);
    else minutes.set(key, [e]);
  }
  for (const [key, list] of minutes) {
    if (new Set(list.map((e) => e.client?.mac)).size < MASS_MIN) continue;
    rows.push(row("mass", list, key));
    for (const e of list) taken.add(e);
  }

  // The oldest event names the run: newer ones may still join it while the page is open.
  const closeRun = (run: TimelineEntry[], kind: "flap" | "repeat", min: number) => {
    if (run.length < min) return;
    rows.push(row(kind, run, run[run.length - 1].id));
    for (const e of run) taken.add(e);
  };
  const runs = new Map<string, TimelineEntry[]>();
  for (const e of entries) {
    if (taken.has(e)) continue;
    const flap = isPresence(e);
    if (!flap && !e.audit) continue;
    const key = flap ? `c-${e.client?.mac}` : `a-${e.audit?.category}-${e.audit?.level}-${e.audit?.summary}`;
    const run = runs.get(key);
    const last = run?.[run.length - 1];
    if (run && last && last.ts - e.ts <= (flap ? FLAP_GAP_MS : REPEAT_GAP_MS) && dayStart(last.ts) === dayStart(e.ts)) {
      run.push(e);
      continue;
    }
    if (run) closeRun(run, flap ? "flap" : "repeat", flap ? FLAP_MIN : 2);
    runs.set(key, [e]);
  }
  for (const [key, run] of runs) closeRun(run, key.startsWith("c-") ? "flap" : "repeat", key.startsWith("c-") ? FLAP_MIN : 2);

  for (const e of entries) if (!taken.has(e)) rows.push(row("single", [e]));
  return rows.sort((a, b) => b.ts - a.ts || (a.id < b.id ? 1 : -1));
}

export interface TimelineDay {
  start: number;
  rows: TimelineRow[];
  /** Events, not rows. */
  count: number;
}

export function groupByDay(rows: readonly TimelineRow[]): TimelineDay[] {
  const days: TimelineDay[] = [];
  for (const r of rows) {
    const start = dayStart(r.ts);
    let day = days[days.length - 1];
    if (day?.start !== start) {
      day = { start, rows: [], count: 0 };
      days.push(day);
    }
    day.rows.push(r);
    day.count += r.entries.length;
  }
  return days;
}

/** Newer pages replace what they cover; everything older stays as it was. */
export function mergeEntries(old: readonly TimelineEntry[], fresh: readonly TimelineEntry[], since: number): TimelineEntry[] {
  return [...fresh, ...old.filter((e) => e.ts < since)];
}
