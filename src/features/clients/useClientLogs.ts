import { tr } from "../../i18n/index.ts";
import { useContext, useEffect, useMemo, useRef, useState } from "react";
import type {
  LiveClientAuditEvent,
  LiveClientAuditResponse,
  LiveClientTimelineSlot,
} from "../../engine/liveAdapter";
import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import { fetchDnsQueries, type DnsQueryRow } from "../../components/observe/api";

export type AuditWindow = "1h" | "6h" | "24h" | "7d" | "30d" | "90d";

export const TIMELINE_WINDOWS: AuditWindow[] = ["1h", "6h", "24h", "7d", "30d", "90d"];
export const EVENT_WINDOWS: AuditWindow[] = ["24h", "7d", "30d", "90d"];

export interface AggDomainRow {
  host: string;
  downBytes: number;
  upBytes: number;
  totalBytes: number;
  conns: number;
  egress: string;
  isProxy: boolean;
  lastSeenLabel: string;
}

export interface TimelineSummary {
  down: number;
  up: number;
  proxyPct: number;
  domainCount: number;
}

export { fmtBytes, fmtBytesCompact } from "../../lib/format";

export function matchesClientAuditIdentity(
  res: LiveClientAuditResponse | null,
  wantMac: string,
  wantIp: string,
): boolean {
  if (!res?.ok) return false;
  const expectedMac = typeof wantMac === "string" ? wantMac.trim().toLowerCase() : "";
  const expectedIp = typeof wantIp === "string" ? wantIp.trim() : "";
  const rawMac: unknown = res.mac;
  const rawIp: unknown = res.ip;
  if (rawMac !== undefined && rawMac !== null && typeof rawMac !== "string") return false;
  if (rawIp !== undefined && rawIp !== null && typeof rawIp !== "string") return false;
  const respMac = typeof rawMac === "string" ? rawMac.trim().toLowerCase() : "";
  const respIp = typeof rawIp === "string" ? rawIp.trim() : "";

  if (expectedMac) {
    if (respMac) return respMac === expectedMac;
    return Boolean(expectedIp && respIp && respIp === expectedIp);
  }
  if (expectedIp) {
    return Boolean(respIp && respIp === expectedIp);
  }
  return true;
}

export function fmtUnixTime(sec?: number): string {
  if (!sec || !Number.isFinite(sec)) return "-";
  const d = new Date(sec * 1000);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${d.getMonth() + 1}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function fmtDnsTime(tsMsOrSec: number): string {
  if (!tsMsOrSec || !Number.isFinite(tsMsOrSec)) return "-";
  const ms = tsMsOrSec > 1e12 ? tsMsOrSec : tsMsOrSec * 1000;
  const d = new Date(ms);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
}

export function eventDay(ev: LiveClientAuditEvent): string {
  return ev.time?.slice(0, 10) || new Date(ev.ts * 1000).toLocaleDateString("zh-CN");
}

export function dnsResultMeta(result: DnsQueryRow["result"]): { label: string; cls: string } {
  switch (result) {
    case "cached":
      return { label: tr("缓存"), cls: "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]" };
    case "forwarded":
      return { label: tr("转发"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
    case "local":
      return { label: tr("本地"), cls: "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]" };
    case "nxdomain":
      return { label: tr("无记录"), cls: "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]" };
    case "nodata":
      return { label: tr("空应答"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
    default:
      return { label: tr("解析中"), cls: "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]" };
  }
}

export function aggregateClientDomains(timelineSlots: LiveClientTimelineSlot[]): AggDomainRow[] {
  const byHost = new Map<string, AggDomainRow>();
  for (const slot of timelineSlots) {
    for (const dom of slot.domains ?? []) {
      const key = dom.h.toLowerCase();
      const cur = byHost.get(key);
      const addDown = dom.d || 0;
      const addUp = dom.u || 0;
      if (!cur) {
        byHost.set(key, {
          host: dom.h,
          downBytes: addDown,
          upBytes: addUp,
          totalBytes: addDown + addUp,
          conns: dom.c || 0,
          egress: dom.e || "",
          isProxy: Boolean(dom.p),
          lastSeenLabel: slot.label,
        });
      } else {
        cur.downBytes += addDown;
        cur.upBytes += addUp;
        cur.totalBytes += addDown + addUp;
        cur.conns += dom.c || 0;
        if (!cur.egress && dom.e) cur.egress = dom.e;
        if (dom.p) cur.isProxy = true;
      }
    }
  }
  return Array.from(byHost.values()).sort((a, b) => b.totalBytes - a.totalBytes || b.conns - a.conns);
}

export function summarizeTimelineSlots(
  timelineSlots: LiveClientTimelineSlot[],
  domainCount: number,
): TimelineSummary {
  let down = 0;
  let up = 0;
  let proxy = 0;
  for (const s of timelineSlots) {
    down += s.downBytes || 0;
    up += s.upBytes || 0;
    proxy += s.proxyBytes || 0;
  }
  const total = down + up;
  return {
    down,
    up,
    proxyPct: total > 0 ? Math.round((proxy / total) * 100) : 0,
    domainCount,
  };
}

export function useClientDnsStream(active: boolean, clientIp: string, clientMac: string) {
  const liveRefresh = useContext(LiveRefresh);
  const [dnsRows, setDnsRows] = useState<DnsQueryRow[]>([]);
  const [dnsPaused, setDnsPaused] = useState(false);
  const [dnsFilter, setDnsFilter] = useState("");
  const [dnsReady, setDnsReady] = useState(false);
  const dnsCursorRef = useRef(0);
  const abortRef = useRef<AbortController | null>(null);

  useEffect(() => {
    setDnsRows([]);
    setDnsReady(false);
    setDnsPaused(false);
    setDnsFilter("");
    dnsCursorRef.current = 0;
  }, [clientMac, clientIp]);

  useEffect(() => {
    if (!active || dnsPaused) return;
    const targetIp = clientIp.trim();
    const targetMac = clientMac.trim().toUpperCase();

    const poll = async () => {
      abortRef.current?.abort();
      const ctrl = new AbortController();
      abortRef.current = ctrl;
      const page = await fetchDnsQueries(dnsCursorRef.current, ctrl.signal);
      if (ctrl.signal.aborted || !page) return;
      dnsCursorRef.current = page.seq;
      setDnsReady(true);
      if (page.events && page.events.length > 0) {
        const matched = page.events.filter((ev) => {
          if (targetIp && ev.client === targetIp) return true;
          if (targetMac && ev.mac && ev.mac.toUpperCase() === targetMac) return true;
          return false;
        });
        if (matched.length > 0) {
          setDnsRows((prev) => {
            const seen = new Set(prev.map((r) => r.seq));
            const next = [...matched.filter((m) => !seen.has(m.seq)).reverse(), ...prev];
            return next.slice(0, 300);
          });
        }
      }
    };

    return pollVisible(poll, () => abortRef.current?.abort(), 2000, liveRefresh);
  }, [active, dnsPaused, clientIp, clientMac, liveRefresh]);

  const filteredDnsRows = useMemo(() => {
    const q = dnsFilter.trim().toLowerCase();
    if (!q) return dnsRows;
    return dnsRows.filter(
      (r) =>
        r.name.toLowerCase().includes(q) ||
        (r.answer || "").toLowerCase().includes(q) ||
        (r.egress || "").toLowerCase().includes(q),
    );
  }, [dnsRows, dnsFilter]);

  return {
    dnsRows,
    filteredDnsRows,
    dnsPaused,
    setDnsPaused,
    dnsFilter,
    setDnsFilter,
    dnsReady,
    clearDnsRows: () => setDnsRows([]),
  };
}
