import { useCallback, useContext, useEffect, useRef, useState } from "react";
import { errorText, getJSON } from "../../components/tools/toolsApi";
import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import { DAY_MS, KEEP_DAYS, dayStart, mergeEntries, shiftDay, type TimelineEntry, type TimelinePage } from "./timelineModel";

const REFRESH_MS = 30_000;
/** Re-read a little of what is already shown: an event is stored moments after it happened. */
const OVERLAP_MS = 120_000;
const MAX_PAGES = 12;

interface Loaded {
  key: string;
  entries: TimelineEntry[];
  /** Everything between these two is loaded. */
  from: number;
  to: number;
  devicesSince: number;
}

async function readRange(since: number, until: number, mac: string, signal: AbortSignal) {
  const out: TimelineEntry[] = [];
  let devicesSince = 0;
  let cursor = until;
  for (let n = 0; ; n++) {
    const q = new URLSearchParams({ since: String(since), until: String(cursor) });
    if (mac) q.set("mac", mac);
    const page = await getJSON<TimelinePage>(`/api/v1/timeline?${q}`, signal);
    out.push(...page.entries);
    devicesSince = Math.max(devicesSince, page.devicesSince ?? 0);
    if (!page.next) return { entries: out, from: since, devicesSince };
    // Report only what was really read, so nothing between is passed off as empty.
    if (n + 1 >= MAX_PAGES) return { entries: out, from: page.next + 1, devicesSince };
    cursor = page.next;
  }
}

/** Events of whole days, newest first, from now back as far as has been asked for. */
export function useTimeline(mac: string) {
  const live = useContext(LiveRefresh);
  const key = mac;
  const [data, setData] = useState<Loaded | null>(null);
  const [error, setError] = useState("");
  const [extending, setExtending] = useState(false);
  const dataRef = useRef<Loaded | null>(null);
  const abortRef = useRef<AbortController | null>(null);

  const put = useCallback((next: Loaded) => {
    dataRef.current = next;
    setData(next);
    setError("");
  }, []);

  const refresh = useCallback(async () => {
    const have = dataRef.current?.key === key ? dataRef.current : null;
    abortRef.current?.abort();
    const ctrl = new AbortController();
    abortRef.current = ctrl;
    const to = Date.now();
    const since = have ? Math.max(have.from, have.to - OVERLAP_MS) : shiftDay(dayStart(to), mac ? -6 : -1);
    try {
      const got = await readRange(since, to, mac, ctrl.signal);
      if (ctrl.signal.aborted) return;
      put({
        key,
        entries: have ? mergeEntries(have.entries, got.entries, since) : got.entries,
        from: have ? have.from : got.from,
        to,
        devicesSince: got.devicesSince || (have?.devicesSince ?? 0),
      });
    } catch (err) {
      if (!ctrl.signal.aborted) setError(errorText(err));
    }
  }, [key, mac, put]);

  useEffect(() => {
    setError("");
    setExtending(false);
    return pollVisible(refresh, () => abortRef.current?.abort(), REFRESH_MS, live);
  }, [refresh, live]);

  const current = data?.key === key ? data : null;
  const oldest = Date.now() - KEEP_DAYS * DAY_MS;

  const extend = useCallback(
    async (days: number) => {
      const have = dataRef.current;
      if (!have || have.key !== key) return;
      const ctrl = new AbortController();
      setExtending(true);
      try {
        const got = await readRange(shiftDay(dayStart(have.from - 1), 1 - days), have.from - 1, mac, ctrl.signal);
        const now = dataRef.current;
        // A refresh may have added newer events meanwhile; another device makes this answer moot.
        if (!now || now.key !== key || now.from !== have.from) return;
        put({
          ...now,
          entries: [...now.entries, ...got.entries],
          from: got.from,
          devicesSince: Math.max(now.devicesSince, got.devicesSince),
        });
      } catch (err) {
        if (dataRef.current?.key === key) setError(errorText(err));
      } finally {
        setExtending(false);
      }
    },
    [key, mac, put],
  );

  return {
    /** The previous selection stays visible until the new one arrives. */
    entries: (current ?? data)?.entries ?? [],
    from: (current ?? data)?.from ?? 0,
    devicesSince: current?.devicesSince ?? 0,
    ready: Boolean(current),
    hasData: Boolean(data),
    canExtend: Boolean(current && current.from > oldest),
    extending,
    error,
    refresh,
    extend,
  };
}
