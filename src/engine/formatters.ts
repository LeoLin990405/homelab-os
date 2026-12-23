import { tr } from "../i18n/index.ts";
import { fmtGb, fmtMbps, fmtUptimeZh, isValidNum } from "../lib/format.ts";

export interface DnsQueryResult {
  domain: string;
  type: "A" | "AAAA";
  action: string;
  answer: string;
  upstream?: string;
  latencyMs: number | null;
  matchedRule: string;
  failed?: boolean;
}

export function formatUptime(sec: number | undefined | null): string {
  if (!isValidNum(sec)) return "—";
  if (sec <= 0) return tr("离线待机");
  return fmtUptimeZh(sec);
}

export function formatMbps(mbps: number | undefined | null): string {
  return fmtMbps(mbps);
}

export function formatClientRate(mbps?: number): string {
  return fmtMbps(mbps);
}

export function formatClientGB(gb?: number): string {
  return fmtGb(gb);
}
