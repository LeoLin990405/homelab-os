import { tr } from "../../i18n/index.ts";
import type { LiveSpeedHistoryItem, SpeedSample } from "../../engine/liveAdapter";
import { nodeProvider } from "../../engine/siteHints";
import { fmtBytes, fmtMbps, isValidNum } from "../../lib/format";
import { measuredPeak, runningAverageCurve, type CurvePoint } from "./speedCurve";

export interface ShareRow {
  label: string;
  value: string;
  tone?: "up" | "down" | "link";
}

export interface ShareDirection {
  value: string;
  curve: CurvePoint[];
}

export type ShareCarrierId = "telecom" | "unicom" | "mobile" | "other";

export interface SpeedShareMeta {
  kind: "wan" | "lan" | "proxy";
  carrierId: ShareCarrierId;
  providerName: string | null;
  regionCode: string | null;
  title: string;
  routeLine: string;
  timestamp: string;
  up: ShareDirection;
  down: ShareDirection;
  latency: string;
  secondary: string;
  /** The same six rows for every kind of test, so all pictures share one height. */
  rows: ShareRow[];
}

function detectCarrierId(raw?: string | null): ShareCarrierId {
  const s = raw ?? "";
  if (/china\s*telecom|chinanet|中国电信|电信/i.test(s)) return "telecom";
  if (/china\s*unicom|中国联通|联通/i.test(s)) return "unicom";
  if (/china\s*mobile|中国移动|移动/i.test(s)) return "mobile";
  return "other";
}

function detectVpsProviderName(text: string): string | null {
  const configured = nodeProvider(text);
  if (configured) return configured;
  if (/\bdmit\b/i.test(text)) return "DMIT";
  if (/\bhetzner\b/i.test(text)) return "Hetzner";
  if (/\bvultr\b/i.test(text)) return "Vultr";
  if (/\bbandwagon\b|\bbwh\b|瓦工|搬瓦工/i.test(text)) return "BandwagonHost";
  if (/\boracle\b|\boci\b|甲骨文/i.test(text)) return "Oracle Cloud";
  if (/\baws\b|lightsail|amazon/i.test(text)) return "AWS";
  if (/\bgcp\b|google\s*cloud/i.test(text)) return "Google Cloud";
  if (/digitalocean|\bdo\b/i.test(text)) return "DigitalOcean";
  return null;
}

function cleanMiddleDots(s: string): string {
  return s.replace(/\s*\u00b7\s*/g, " / ").trim();
}

function localizeIspName(raw?: string | null): string {
  const s = cleanMiddleDots(raw ?? "");
  if (!s) return tr("家庭宽带");
  if (/china\s*telecom|chinanet/i.test(s)) return tr("中国电信");
  if (/china\s*unicom/i.test(s)) return tr("中国联通");
  if (/china\s*mobile/i.test(s)) return tr("中国移动");
  return s;
}

const CITY_CN_MAP: Record<string, string> = {
  shanghai: tr("上海"),
  beijing: tr("北京"),
  hangzhou: tr("杭州"),
  guangzhou: tr("广州"),
  shenzhen: tr("深圳"),
  nanjing: tr("南京"),
  suzhou: tr("苏州"),
  kunshan: tr("昆山"),
  chengdu: tr("成都"),
  wuhan: tr("武汉"),
  ningbo: tr("宁波"),
  hongkong: tr("香港"),
  "hong kong": tr("香港"),
  singapore: tr("新加坡"),
  tokyo: tr("东京"),
  osaka: tr("大阪"),
  "los angeles": tr("洛杉矶"),
  "san jose": tr("圣何塞"),
  seattle: tr("西雅图"),
};

function localizeCity(city: string): string {
  return CITY_CN_MAP[city.trim().toLowerCase()] ?? city.trim();
}

function localizeWanTarget(rawTarget: string): string {
  const cleaned = cleanMiddleDots(rawTarget);
  if (!cleaned || cleaned === "-") return tr("自动优选");
  const parts = cleaned.split(/\s*\/\s*/).filter(Boolean);
  if (parts.length >= 2) {
    const cityCn = localizeCity(parts[0]);
    const ispPart = parts.slice(1).join(" / ");
    if (/china\s*telecom/i.test(ispPart)) return tr("{0}电信", cityCn);
    if (/china\s*unicom/i.test(ispPart)) return tr("{0}联通", cityCn);
    if (/china\s*mobile/i.test(ispPart)) return tr("{0}移动", cityCn);
    if (/duke\s*kunshan/i.test(ispPart)) return tr("{0}杜克大学", cityCn);
    return `${cityCn} ${ispPart}`;
  }
  return cleaned;
}

const PROXY_REGIONS: Array<{ re: RegExp; name: string; code: string }> = [
  { re: /🇺🇸|\bUS\d*\b|美国|美西|美东|洛杉矶|圣何塞|西雅图/i, name: tr("美国"), code: "US" },
  { re: /🇭🇰|\bHK\d*\b|香港/i, name: tr("香港"), code: "HK" },
  { re: /🇯🇵|\bJP\d*\b|日本|东京|大阪/i, name: tr("日本"), code: "JP" },
  { re: /🇸🇬|\bSG\d*\b|新加坡|狮城/i, name: tr("新加坡"), code: "SG" },
  { re: /🇹🇼|\bTW\d*\b|台湾|台北/i, name: tr("台湾"), code: "TW" },
  { re: /🇵🇭|\bPH\d*\b|菲律宾/i, name: tr("菲律宾"), code: "PH" },
  { re: /🇰🇷|\bKR\d*\b|韩国|首尔/i, name: tr("韩国"), code: "KR" },
  { re: /🇬🇧|\b(UK|GB)\d*\b|英国|伦敦/i, name: tr("英国"), code: "GB" },
  { re: /🇩🇪|\bDE\d*\b|德国|法兰克福/i, name: tr("德国"), code: "DE" },
  { re: /🇫🇷|\bFR\d*\b|法国|巴黎/i, name: tr("法国"), code: "FR" },
  { re: /🇳🇱|\bNL\d*\b|荷兰|阿姆斯特丹/i, name: tr("荷兰"), code: "NL" },
  { re: /🇨🇦|\bCA\d*\b|加拿大/i, name: tr("加拿大"), code: "CA" },
  { re: /🇦🇺|\bAU\d*\b|澳大利亚|澳洲|悉尼/i, name: tr("澳大利亚"), code: "AU" },
];

function extractProxyRegion(text: string): { name: string; code: string } {
  const hit = PROXY_REGIONS.find((r) => r.re.test(text));
  return hit ? { name: hit.name, code: hit.code } : { name: tr("代理节点"), code: "OTHER" };
}

function formatEngine(source?: string): string {
  const s = (source ?? "").toLowerCase();
  if (s.includes("cloudflare")) return "Cloudflare";
  if (s.includes("vultr")) return "Vultr";
  if (s.includes("speedtest")) return "Speedtest";
  if (s.includes("lan")) return tr("LAN 直连");
  return s ? cleanMiddleDots(source!) : "HomeLab";
}

function direction(mbps: number | null | undefined, samples?: SpeedSample[]): ShareDirection {
  return {
    value: isValidNum(mbps) && mbps >= 0 ? `${mbps.toFixed(1)} Mbps` : "—",
    curve: runningAverageCurve(samples),
  };
}

function measuredRows(item: LiveSpeedHistoryItem): ShareRow[] {
  const up = measuredPeak(item.upSamples, item.upMbps);
  const down = measuredPeak(item.downSamples, item.downMbps);
  const used = (item.upBytes ?? 0) + (item.downBytes ?? 0);
  return [
    { label: tr("上传峰值"), value: up != null ? fmtMbps(up) : "—", tone: "up" },
    { label: tr("下载峰值"), value: down != null ? fmtMbps(down) : "—", tone: "down" },
    { label: tr("消耗流量"), value: used > 0 ? fmtBytes(used) : "—" },
  ];
}

export function buildSpeedShareMeta(
  item: LiveSpeedHistoryItem,
  ctx?: { ispName?: string | null; has25g?: boolean },
): SpeedShareMeta {
  const ispCn = localizeIspName(ctx?.ispName);
  // The proxy runner stores 0 when jitter was not measured.
  const hasJitter = isValidNum(item.jitterMs) && (item.type === "proxy" ? item.jitterMs > 0 : item.jitterMs >= 0);
  const base = {
    carrierId: detectCarrierId(ctx?.ispName || item.target),
    providerName: null,
    regionCode: null,
    title: "HomeLab",
    timestamp: (item.timestamp || "").replace(/:\d{2}$/, ""),
    up: direction(item.upMbps, item.upSamples),
    down: direction(item.downMbps, item.downSamples),
    latency:
      isValidNum(item.latencyMs) && item.latencyMs > 0
        ? tr("延迟 {0} ms", item.latencyMs.toFixed(item.latencyMs >= 100 ? 0 : 1))
        : tr("延迟 —"),
    secondary: hasJitter ? tr("抖动 {0} ms", item.jitterMs.toFixed(1)) : tr("抖动 —"),
  };

  if (item.type === "proxy") {
    const target = cleanMiddleDots(item.target || "");
    const region = extractProxyRegion(target);
    const providerName = detectVpsProviderName(target);
    return {
      ...base,
      kind: "proxy",
      providerName,
      regionCode: region.code,
      routeLine: `${ispCn} → HomeLab → ${region.name}`,
      rows: [
        { label: tr("测速模式"), value: tr("代理测速") },
        ...measuredRows(item),
        { label: tr("出口地区"), value: providerName ? `${region.name} (${providerName})` : region.name },
        { label: tr("测速节点"), value: formatEngine(item.source), tone: "link" },
      ],
    };
  }

  if (item.type === "lan") {
    const device = item.device && !/n150|主路由/i.test(item.device) ? cleanMiddleDots(item.device) : tr("局域网终端");
    return {
      ...base,
      kind: "lan",
      routeLine: `${device} → HomeLab`,
      rows: [
        { label: tr("测速模式"), value: tr("内网测速") },
        ...measuredRows(item),
        { label: tr("链路规格"), value: ctx?.has25g == null ? "—" : ctx.has25g ? "2.5 GbE" : "1 GbE" },
        { label: tr("测试终端"), value: device, tone: "link" },
      ],
    };
  }

  return {
    ...base,
    kind: "wan",
    routeLine: `${ispCn} → HomeLab`,
    rows: [
      { label: tr("测速模式"), value: tr("外网测速") },
      ...measuredRows(item),
      { label: tr("运营商"), value: ispCn },
      { label: tr("测速节点"), value: localizeWanTarget(item.target || ""), tone: "link" },
    ],
  };
}
