import { tr } from "../../i18n/index.ts";
import { nodeProvider } from "../../engine/siteHints";
import type { LiveFlow, NetworkSnapshot, ProxyGroup, RegionPool } from "../../types/network";
import type { LiveTrafficAnalyticsResponse, TrafficAnalyticsWindow } from "../../engine/liveAdapter";

export type ProxySubTab = "overview" | "policy" | "flows" | "mobile";

export const POLICY_MODE_LABELS: Record<ProxyGroup["mode"], string> = {
  select: tr("手动"),
  fallback: tr("故障转移"),
  "url-test": tr("自动测延迟"),
  "load-balance": tr("负载均衡"),
};

export function isRegionPoolEntry(rp: RegionPool): boolean {
  if (rp.mode !== "select") return true;
  return /Others/i.test(rp.name);
}

export function flowTarget(host: string, port: number) {
  if (!port) return host;
  return (host.includes(":") && !host.startsWith("[") ? `[${host}]` : host) + ":" + port;
}

export function isBareIpAddress(value: string): boolean {
  const s = value.trim();
  if (!s) return false;
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(s)) return true;
  if (/^\[?[0-9a-fA-F:]+(?:%[\w.-]+)?\]?$/.test(s) && s.includes(":")) return true;
  return false;
}

export function formatMiddleEllipsis(text: string, maxLen = 34): string {
  if (text.length <= maxLen) return text;
  // Bracketed IPv6 with optional port: [addr]:port
  const ipv6PortMatch = text.match(/^(\[)([^\]]+)(\](?::\d+)?)$/);
  if (ipv6PortMatch) {
    const [, open, inner, closePort] = ipv6PortMatch;
    if (inner.length > 20) {
      return `${open}${inner.slice(0, 9)}…${inner.slice(-9)}${closePort}`;
    }
    return text;
  }
  // Bare IPv6 address without brackets
  if (text.includes(":") && !text.includes(".") && text.length > 22) {
    return `${text.slice(0, 11)}…${text.slice(-9)}`;
  }
  // Long domain (with optional :port): keep leading prefix + trailing root/port
  const tailLen = Math.min(20, Math.max(12, Math.floor(maxLen * 0.56)));
  const headLen = Math.max(8, maxLen - tailLen - 1);
  return `${text.slice(0, headLen)}…${text.slice(-tailLen)}`;
}

export function resolveFlowClientDisplay(clientName?: string, clientIp?: string): { title: string; subtitle: string } {
  const rawName = (clientName ?? "").trim();
  const rawIp = (clientIp ?? "").trim();
  if (!rawName && !rawIp) {
    return { title: tr("家庭网关"), subtitle: "" };
  }
  if (!rawName || isBareIpAddress(rawName)) {
    const addr = rawIp || rawName;
    return { title: tr("未知设备"), subtitle: addr };
  }
  return {
    title: rawName,
    subtitle: rawIp && rawIp !== rawName ? rawIp : "",
  };
}

export function isDirectTarget(name: string): boolean {
  const s = name.trim();
  return /^DIRECT$/i.test(s) || s === "直连" || s === tr("直连");
}

export function formatPeakMbpsLabel(val: number): string {
  if (!Number.isFinite(val) || val < 0) return "—";
  if (val === 0) return "0 Mbps";
  if (val >= 1000) return `${(val / 1000).toFixed(2)} Gbps`;
  if (val >= 100) return `${val.toFixed(0)} Mbps`;
  if (val >= 1) return `${val.toFixed(1)} Mbps`;
  return `${Math.round(val * 1000)} Kbps`;
}

/**
 * Strip noisy leading emojis (🚀, 🤖, 🎬, 🍎, etc.) from policy group display names
 * while strictly preserving country/region indicator flag emojis (🇺🇸, 🇭🇰, 🇯🇵, ...).
 */
const LEADING_NON_FLAG_EMOJI_RE =
  /^(?:(?![\u{1F1E6}-\u{1F1FF}])(?:[\p{Extended_Pictographic}\p{Emoji_Presentation}\u2600-\u27BF]|\uFE0F|\u200D))+\s*/u;

export function cleanPolicyGroupName(name: string): string {
  const stripped = name.replace(LEADING_NON_FLAG_EMOJI_RE, "").trim();
  return stripped || name;
}

/**
 * Derive HH:MM start clock label for the live rate window (from oldest sample or sampledAt - 40m).
 */
export function formatChartStartClock(samples: Array<{ at: number }>, sampledAt?: number): string {
  const firstAt = samples.length > 0 && Number.isFinite(samples[0].at) && samples[0].at > 0 ? samples[0].at : 0;
  const fallbackBase = sampledAt && Number.isFinite(sampledAt) && sampledAt > 0 ? sampledAt : Date.now();
  const ts = firstAt > 0 ? firstAt : fallbackBase - 40 * 60 * 1000;
  const d = new Date(ts);
  const pad = (n: number) => String(n).padStart(2, "0");
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function windowTotals(data: LiveTrafficAnalyticsResponse | null, win: TrafficAnalyticsWindow) {
  if (!data?.ok || data.window !== win || !data.summary) return null;
  const { proxyUp, proxyDown, directUp, directDown } = data.summary;
  if (![proxyUp, proxyDown, directUp, directDown].every((n) => Number.isFinite(n) && n >= 0)) return null;
  return { proxy: (proxyUp + proxyDown) / 1073741824, direct: (directUp + directDown) / 1073741824 };
}

export function canCloseFlow(f: LiveFlow): boolean {
  return f.controllable !== false && f.source !== "gateway" && !f.id.startsWith("gw:");
}

export function proxyOptionPriority(name: string): number {
  const s = name.toLowerCase();
  if (/自建|self|reality|私有|home-vps/.test(s) || nodeProvider(name)) return 0;
  if (/香港|hong\s*kong|\bhk\b|新加坡|singapore|\bsg\b|日本|japan|tokyo|\bjp\b|台湾|taiwan|\btw\b/.test(s)) return 1;
  if (/自动|auto|select|故障|fallback/.test(s)) return 2;
  if (/^(direct|reject|pass-rule)$/i.test(name.trim())) return 4;
  return 3;
}

export function sortOptionsForGroup(
  options: string[],
  nodeMap: Map<string, NetworkSnapshot["usNodes"][number]>,
): string[] {
  return [...options].sort((a, b) => {
    const pa = proxyOptionPriority(a);
    const pb = proxyOptionPriority(b);
    if (pa !== pb) return pa - pb;
    const da = nodeMap.get(a)?.latencyMs || 99999;
    const db = nodeMap.get(b)?.latencyMs || 99999;
    if (da !== db) return da - db;
    return a.localeCompare(b, "zh-CN");
  });
}

export function computeProtocolBreakdown(flows: LiveFlow[]) {
  let tls = 0;
  let quic = 0;
  let dns = 0;
  let other = 0;
  for (const f of flows) {
    if (f.protocol === "TCP/TLS") tls += 1;
    else if (f.protocol === "QUIC/UDP") quic += 1;
    else if (f.protocol === "DNS/DoH") dns += 1;
    else other += 1;
  }
  if (!flows.length) return [];
  const total = Math.max(1, tls + quic + dns + other);
  const tlsPct = Math.round((tls / total) * 100);
  const quicPct = Math.round((quic / total) * 100);
  const dnsPct = Math.round((dns / total) * 100);
  return [
    { label: "HTTPS / TLS", pct: tlsPct, count: tls, color: "var(--u5-blue)" },
    { label: "QUIC / UDP", pct: quicPct, count: quic, color: "var(--u5-ok)" },
    { label: "DNS / DoH", pct: dnsPct, count: dns, color: "var(--u5-warn)" },
    { label: tr("其他协议"), pct: Math.max(0, 100 - tlsPct - quicPct - dnsPct), count: other, color: "var(--u5-ink-3)" },
  ];
}

export function coreNodesForOverview(nodes: NetworkSnapshot["usNodes"]) {
  return [...nodes]
    .filter((n) => !/^(PASS-RULE|DIRECT|REJECT)$/i.test(n.name.trim()))
    .sort((a, b) => {
      const pa = proxyOptionPriority(a.name);
      const pb = proxyOptionPriority(b.name);
      if (pa !== pb) return pa - pb;
      const aLat = typeof a.latencyMs === "number" && a.latencyMs > 0 ? a.latencyMs : Number.POSITIVE_INFINITY;
      const bLat = typeof b.latencyMs === "number" && b.latencyMs > 0 ? b.latencyMs : Number.POSITIVE_INFINITY;
      return aLat - bLat;
    })
    .slice(0, 6);
}
