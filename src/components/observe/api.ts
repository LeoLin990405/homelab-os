import { tr } from "../../i18n/index.ts";
import { useEffect, useRef, useState, type RefObject } from "react";
import { networkChange } from "../../engine/networkChange";
import { whileVisible } from "../../engine/visiblePolling";
import { expectObject, httpGet, httpPost, HttpError } from "../../lib/http";
import { withConfirm } from "../../lib/confirm";
import { fmtBytes } from "../../lib/format";

export type HealthWindow = "1h" | "1d" | "1w" | "1m";
export const HEALTH_WINDOWS: ReadonlyArray<{ value: HealthWindow; label: string; span: string }> = [
  { value: "1h", label: "1H", span: "1h" },
  { value: "1d", label: "1D", span: "24h" },
  { value: "1w", label: "1W", span: "7d" },
  { value: "1m", label: "1M", span: "30d" },
];

// A missing field means "not recorded". It is never a zero.
export interface HealthPoint {
  ts: number;
  down?: number;
  up?: number;
  proxy?: number;
  newConns?: number;
  kernel?: number;
  kernelMax?: number;
  mihomo?: number;
  mihomoMax?: number;
  probes?: number;
  probesOk?: number;
  latencyMs?: number;
  latencyMax?: number;
  snr5?: number;
  snr24?: number;
  clients5?: number;
  clients24?: number;
  weak?: number;
}
export interface HealthSeries { ok: boolean; window: HealthWindow; stepSec: number; now: number; points: HealthPoint[] }

export interface PingTarget { id: string; label: string; host: string; latencyMs?: number; lost?: boolean; at?: number }
export interface ObserveOverview {
  ok: boolean;
  pings: PingTarget[];
  pingIntervalSec: number;
  month?: { since: number; missingHours?: number; complete: boolean; down: number; up: number; proxy: number };
  wifi?: Array<{ band: string; channel: number; widthMhz: number }>;
  // Supplied by the device-control module. Absent rows are not rendered.
  cake?: { mode?: "off" | "upload" | "both"; upKbps?: number; label?: string };
  controls?: { active?: number; label?: string };
}

export interface DnsQueryRow {
  id: number;
  seq: number;
  ts: number;
  client: string;
  mac?: string;
  name: string;
  type: string;
  result: "pending" | "cached" | "forwarded" | "local" | "nxdomain" | "nodata";
  answer?: string;
  upstream?: string;
  egress?: string;
  rule?: string;
  isProxy?: boolean;
}
export interface DnsLogGap { at: number; since?: number; count?: number; reason: "truncated" | "replaced" | "rewritten" | "missing" | "limit" | "overwritten" }
export interface DnsQueryPage {
  ok: boolean;
  seq: number;
  events: DnsQueryRow[];
  dropped: number;
  gaps: DnsLogGap[];
  stats: { windowMin: number; queries: number; cached: number; forwarded: number; local: number; nxdomain: number };
  log: { bytes: number; capBytes: number; truncations: number; foreignTruncations: number; lastForeignAt?: number; missing?: boolean; error?: string };
}

export interface DnsRewrite { domain: string; a?: string; aaaa?: string; updatedAt?: number }
export interface DnsRewriteView {
  ok: boolean;
  entries: DnsRewrite[];
  writable: boolean;
  max: number;
  protected: string[];
  aaaaFiltered?: boolean;
  pending?: boolean;
  mihomoSync: boolean;
  mihomoSynced?: boolean;
}

export interface TopologyEvent {
  ts: number;
  time: string;
  mac: string;
  ip?: string;
  name: string;
  kind: "online" | "offline" | "roam" | "ip_change";
  detail: string;
  uplink?: string;
  ssid?: string;
  band?: string;
}

function isAbort(err: unknown): boolean {
  return (err instanceof DOMException || err instanceof Error) && err.name === "AbortError";
}

async function getJSON<T extends object>(url: string, signal?: AbortSignal): Promise<T | null> {
  try {
    const body = await httpGet<T & { ok?: boolean }>(url, {
      cache: "no-store",
      signal,
      parse: (raw) => expectObject(raw, tr("观测接口响应")) as unknown as T & { ok?: boolean },
    });
    return body.ok === false ? null : body;
  } catch (err) {
    if (!isAbort(err)) console.warn(`[observe/api] ${url}`, err);
    return null;
  }
}

export async function fetchHealthSeries(window: HealthWindow, signal?: AbortSignal) {
  const series = await getJSON<HealthSeries>("/api/v1/observe/health?window=" + window, signal);
  // Allow the server cache interval and one slow archive read.
  const ttl = window === "1h" ? 20 : window === "1d" ? 60 : 300;
  if (
    !series ||
    !Array.isArray(series.points) ||
    series.window !== window ||
    !Number.isFinite(series.now) ||
    Math.abs(Date.now() / 1000 - series.now) > ttl + 30
  ) {
    return null;
  }
  return series;
}
export async function fetchObserveOverview(signal?: AbortSignal): Promise<ObserveOverview | null> {
  const data = await getJSON<ObserveOverview>("/api/v1/observe/overview", signal);
  return data && Array.isArray(data.pings) ? data : null;
}
export async function fetchDnsQueries(after: number, signal?: AbortSignal): Promise<DnsQueryPage | null> {
  const data = await getJSON<DnsQueryPage>("/api/v1/observe/dns/queries?after=" + after, signal);
  return data && Array.isArray(data.events) ? data : null;
}
export async function fetchDnsRewrites(signal?: AbortSignal): Promise<DnsRewriteView | null> {
  const data = await getJSON<DnsRewriteView>("/api/v1/system/dns-rewrites", signal);
  return data && Array.isArray(data.entries) ? data : null;
}
export async function fetchTopologyEvents(
  hours: number,
  signal?: AbortSignal,
): Promise<{ ok: boolean; hours: number; events: TopologyEvent[]; truncated: boolean } | null> {
  const data = await getJSON<{ ok: boolean; hours: number; events: TopologyEvent[]; truncated: boolean }>(
    "/api/v1/observe/topology/events?hours=" + hours,
    signal,
  );
  return data && Array.isArray(data.events) ? data : null;
}

export async function changeDnsRewrite(action: "set" | "delete", entry: DnsRewrite): Promise<{ view?: DnsRewriteView; error?: string }> {
  try {
    const domain = entry.domain.trim().toLowerCase().replace(/\.$/, "");
    const view = await withConfirm("dns.rewrite", `${action}:${domain}`, (token) =>
      httpPost<DnsRewriteView>(
        "/api/v1/system/dns-rewrites",
        { action, ...entry },
        {
          confirmToken: token,
          timeoutMs: 20_000,
          parse: (raw) => expectObject(raw, tr("DNS 改写响应")) as unknown as DnsRewriteView,
        }
      )
    );
    return { view };
  } catch (err) {
    if (!isAbort(err)) console.warn("[changeDnsRewrite]", err);
    if (err instanceof HttpError) return { error: err.message || tr("保存失败") };
    return { error: tr("网关未响应") };
  }
}

// SafeOps returns a successful HTTP response for an explicit undo as well.
// The caller refreshes the persisted configuration after every outcome.
export async function syncDnsRewrites(): Promise<string> {
  try {
    const res = await networkChange("/api/v1/nikki/dns-rewrites", {
      method: "POST", headers: { "Content-Type": "application/json" }, body: "{}",
    });
    if (!res.ok) return (await res.text()).trim() || tr("同步失败");
    const result = expectObject(await res.json(), tr("同步 DNS 改写响应"));
    if (result.rolledBack === true) return tr("同步已撤销");
    return result.ok === true ? "" : tr("无法确认同步结果");
  } catch (err) {
    if (!isAbort(err)) console.warn("[syncDnsRewrites]", err);
    return err instanceof Error && /还原|revert/i.test(err.message) ? err.message : tr("无法确认同步结果");
  }
}

// Poll only while the tab is in the foreground and the element is on screen.
// `intervalMs` of 0 loads once per activation.
export function useObserved<T>(
  load: (signal: AbortSignal) => Promise<T | null>,
  intervalMs: number,
  enabled: boolean,
  key = "",
): { data: T | null; ref: RefObject<HTMLDivElement | null>; loaded: boolean } {
  const ref = useRef<HTMLDivElement | null>(null);
  const [state, setState] = useState<{ key: string; data: T | null; loaded: boolean }>({ key, data: null, loaded: false });
  const loader = useRef(load);
  loader.current = load;
  useEffect(() => {
    if (!enabled) return;
    let onScreen = typeof IntersectionObserver === "undefined";
    let stopPolling: (() => void) | undefined;
    const start = () => {
      stopPolling ??= whileVisible(() => {
        const ctl = new AbortController();
        // A previous activation may be arbitrarily old after suspension.
        setState({ key, data: null, loaded: false });
        let timer: number | undefined;
        const run = async () => {
          const data = await loader.current(AbortSignal.any([ctl.signal, AbortSignal.timeout(30_000)]));
          if (ctl.signal.aborted) return;
          setState({ key, data, loaded: true });
          if (intervalMs > 0) timer = window.setTimeout(run, intervalMs);
        };
        void run();
        return () => {
          ctl.abort();
          if (timer !== undefined) window.clearTimeout(timer);
        };
      });
    };
    const stop = () => {
      stopPolling?.();
      stopPolling = undefined;
    };
    let io: IntersectionObserver | undefined;
    if (onScreen || !ref.current) start();
    else {
      io = new IntersectionObserver(([entry]) => {
        onScreen = entry.isIntersecting;
        if (onScreen) start();
        else stop();
      });
      io.observe(ref.current);
    }
    return () => {
      io?.disconnect();
      stop();
    };
  }, [enabled, intervalMs, key]);
  return { data: enabled && state.key === key ? state.data : null, ref, loaded: enabled && state.key === key && state.loaded };
}

export { fmtBytes };

export function bucketLabel(ts: number, stepSec: number): string {
  const d = new Date(ts * 1000);
  const two = (n: number) => String(n).padStart(2, "0");
  const fmt = new Intl.DateTimeFormat("zh-CN", { timeZone: "Asia/Shanghai", month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false })
    .formatToParts(d).reduce<Record<string, string>>((acc, p) => ((acc[p.type] = p.value), acc), {});
  if (stepSec >= 86400) return `${fmt.month}/${fmt.day}`;
  if (stepSec > 3600) return tr("{0}/{1} {2}时", fmt.month, fmt.day, two(Number(fmt.hour) % 24));
  return `${two(Number(fmt.hour) % 24)}:${fmt.minute}`;
}
