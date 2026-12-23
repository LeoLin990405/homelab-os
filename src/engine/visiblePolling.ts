import { createContext } from "react";

export const LiveRefresh = createContext(true);

// Stop the timer and the request together. A page restored from the back/forward
// cache can receive both pageshow and visibilitychange for the same transition.
export function whileVisible(start: (hiddenDurationMs: number) => () => void) {
  let cleanup: (() => void) | undefined;
  let hiddenAt: number | null = null;
  function stop() {
    cleanup?.();
    cleanup = undefined;
    if (hiddenAt === null) hiddenAt = Date.now();
  }
  function sync() {
    if (globalThis.document?.hidden) stop();
    else if (!cleanup) {
      const hiddenMs = hiddenAt !== null ? Math.max(0, Date.now() - hiddenAt) : 0;
      hiddenAt = null;
      cleanup = start(hiddenMs);
    }
  }
  globalThis.document?.addEventListener("visibilitychange", sync);
  globalThis.window?.addEventListener?.("pagehide", stop);
  globalThis.window?.addEventListener?.("pageshow", sync);
  sync();
  return () => {
    globalThis.document?.removeEventListener("visibilitychange", sync);
    globalThis.window?.removeEventListener?.("pagehide", stop);
    globalThis.window?.removeEventListener?.("pageshow", sync);
    stop();
  };
}

export function historyInterval(windowKey: string, usualMs: number) {
  return ["7d", "30d", "90d"].includes(windowKey) ? 60000 : usualMs;
}

// History reads never overlap. Selecting a view while paused still permits
// its initial read and explicit refreshes, but no recurring requests.
export function pollVisible(
  load: (silent: boolean, hiddenDurationMs?: number) => Promise<void>,
  abort: () => void,
  intervalMs: number,
  live: boolean,
) {
  return whileVisible((hiddenDurationMs) => {
    let stopped = false;
    let timer: ReturnType<typeof setTimeout> | number | undefined;
    const host = globalThis.window ?? globalThis;
    async function run(silent: boolean, hiddenMs: number) {
      if (stopped) return;
      try {
        await load(silent, hiddenMs);
      } catch (err) {
        console.warn("[pollVisible]", err);
      } finally {
        if (!stopped && live) timer = host.setTimeout(() => void run(true, 0), intervalMs);
      }
    }
    void run(false, hiddenDurationMs);
    return () => {
      stopped = true;
      if (timer !== undefined) host.clearTimeout(timer as number);
      abort();
    };
  });
}
