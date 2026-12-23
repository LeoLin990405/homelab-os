import { devices, online, setMode, state } from "./home.ts";
import { T0, clock, dateOf, hash, rnd, round, seedOf, t } from "./util.ts";

const PLACES = {
  hk: ["🇭🇰", t("香港", "Hong Kong"), 38, ["01", "02", "03", "04"].map((n) => t("香港 ", "Hong Kong ") + n)],
  jp: ["🇯🇵", t("日本", "Japan"), 56, [t("东京 01", "Tokyo 01"), t("东京 02", "Tokyo 02"), t("大阪 01", "Osaka 01")]],
  sg: ["🇸🇬", t("新加坡", "Singapore"), 64, ["01", "02", "03"].map((n) => t("新加坡 ", "Singapore ") + n)],
  us: ["🇺🇸", t("美国", "United States"), 142, [t("圣何塞 01", "San Jose 01"), t("洛杉矶 01", "Los Angeles 01"), t("西雅图 01", "Seattle 01"), t("纽约 01", "New York 01")]],
  de: ["🇩🇪", t("德国", "Germany"), 188, [t("法兰克福 01", "Frankfurt 01"), t("法兰克福 02", "Frankfurt 02")]],
} as const;
type Place = keyof typeof PLACES;
const region = (p: Place): string => `${PLACES[p][0]} ${PLACES[p][1]}`;
const nodes = (p: Place): string[] => PLACES[p][3].map((n) => `${PLACES[p][0]} ${n}`);

const DEFAULT = t("🚀 默认出口", "🚀 Default");
const VIDEO = t("🎬 视频", "🎬 Video");
const DEV = t("💻 开发", "💻 Dev");
const GAMES = t("🎮 游戏", "🎮 Games");
const REST = t("🎯 漏网之鱼", "🎯 Others");
const GOOGLE = "🔍 Google", APPLE = "🍎 Apple", MICROSOFT = "🪟 Microsoft";
export const LANES = { DEFAULT, VIDEO, DEV };
export const regionName = region;

export interface Proxy {
  name: string; type: string; alive: boolean; hidden: boolean; udp: boolean;
  history: Array<{ time: string; delay: number }>; all?: string[]; now?: string; testUrl?: string;
}
export const proxies: Record<string, Proxy> = {};
const add = (name: string, type: string, o: Partial<Proxy> = {}): void => {
  proxies[name] = { name, type, alive: true, hidden: false, udp: true, history: [], ...o };
};
const baseDelay: Record<string, number> = {};

add("DIRECT", "Direct");
add("REJECT", "Reject");
const groups: Array<[string, string[], string]> = [
  [DEFAULT, [region("jp"), region("hk"), region("sg"), region("us"), region("de"), "DIRECT"], region("jp")],
  [VIDEO, [region("sg"), region("hk"), region("jp"), region("us")], region("sg")],
  [DEV, [region("us"), region("jp"), DEFAULT], region("us")],
  [GAMES, [region("jp"), region("hk"), "DIRECT"], region("jp")],
  [APPLE, ["DIRECT", DEFAULT], "DIRECT"],
  [MICROSOFT, ["DIRECT", region("hk")], "DIRECT"],
  [GOOGLE, [region("hk"), region("jp"), region("us")], region("hk")],
  [REST, [DEFAULT, "DIRECT"], DEFAULT],
];
for (const [name, all, now] of groups) add(name, "Selector", { all, now });
for (const p of Object.keys(PLACES) as Place[]) {
  const all = nodes(p);
  for (const name of all) {
    baseDelay[name] = Math.round(PLACES[p][2] * (1 + 0.45 * hash(name)));
    add(name, "Vless", { history: [{ time: new Date(T0 - 240e3).toISOString(), delay: baseDelay[name] }] });
  }
  add(region(p), "URLTest", { all, now: all[0], testUrl: "https://example.com/generate_204" });
}
add("GLOBAL", "Selector", { all: ["DIRECT", "REJECT", ...groups.map((g) => g[0]), ...(Object.keys(PLACES) as Place[]).map(region)], now: DEFAULT });

export function leafOf(name: string): string {
  let at = name;
  for (let i = 0; i < 6 && proxies[at]?.now; i++) at = proxies[at].now!;
  return at;
}
export function chainOf(name: string): string {
  const path = [name];
  for (let at = name; proxies[at]?.now && path.length < 6; at = proxies[at].now!) path.push(proxies[at].now!);
  return path.join(" → ");
}
export function select(group: unknown, name: unknown): boolean {
  const g = proxies[String(group)];
  if (!g?.all?.includes(String(name))) return false;
  g.now = String(name);
  return true;
}
export function measure(group?: unknown): void {
  const picked = group ? new Set<string>() : null;
  const collect = (name: string): void => {
    if (!picked || picked.has(name)) return;
    picked.add(name);
    proxies[name]?.all?.forEach(collect);
  };
  if (group) collect(String(group));
  for (const [name, base] of Object.entries(baseDelay)) {
    if (picked && !picked.has(name)) continue;
    const history = proxies[name].history;
    history.push({ time: new Date().toISOString(), delay: Math.round(base * (0.9 + 0.25 * Math.random())) });
    if (history.length > 10) history.shift();
  }
  // A URL test group settles on its quickest member.
  for (const p of Object.values(proxies)) {
    if (p.type !== "URLTest" || !p.all || (picked && !picked.has(p.name))) continue;
    const last = (n: string): number => proxies[n].history.at(-1)?.delay ?? 9999;
    p.now = p.all.reduce((a, b) => (last(b) < last(a) ? b : a));
  }
}
export { setMode };

// domain, group, country, rule set
export const DOMAINS: ReadonlyArray<readonly [string, string, string, string]> = [
  ["github.com", DEV, "US", "dev"], ["objects.githubusercontent.com", DEV, "US", "dev"],
  ["www.youtube.com", VIDEO, "SG", "streaming"], ["rr3.googlevideo.com", VIDEO, "SG", "streaming"],
  ["api.nintendo.com", GAMES, "JP", "gaming"], ["registry.npmjs.org", DEV, "US", "dev"],
  ["gateway.icloud.com", APPLE, "CN", "apple"], ["swcdn.apple.com", APPLE, "CN", "apple"],
  ["www.bilibili.com", "DIRECT", "CN", "cn"], ["upos-sz.bilivideo.com", "DIRECT", "CN", "cn"],
  ["music.163.com", "DIRECT", "CN", "cn"], ["fonts.gstatic.com", GOOGLE, "HK", "google"],
  ["www.wikipedia.org", DEFAULT, "NL", "proxy"], ["hub.docker.com", DEV, "US", "dev"],
  ["store.steampowered.com", GAMES, "JP", "gaming"], ["open.spotify.com", VIDEO, "SE", "streaming"],
  ["www.figma.com", DEV, "US", "dev"], ["cdn.jsdelivr.net", DEFAULT, "HK", "proxy"],
];
export function egressOf(group: string): string {
  if (state.mode === "direct") return "DIRECT";
  return leafOf(state.mode === "global" ? "GLOBAL" : group);
}

const closed = new Set<string>();
const busyDevices = devices.filter((d) => d.down >= 5);
/** Connections come and go. Each slot opens a new one when the last has run its course. */
export function flows(ts: number): Array<Record<string, unknown>> {
  const out: Array<Record<string, unknown>> = [];
  for (let slot = 0; slot < 48; slot++) {
    const seed = seedOf("flow" + slot);
    const life = (25 + 260 * rnd(seed, 1)) * 1000;
    const offset = rnd(seed, 2) * life;
    const turn = Math.floor((ts - T0 + offset) / life);
    const began = T0 - offset + turn * life;
    const id = `flow-${slot}-${turn}`;
    const from = busyDevices[Math.floor(rnd(seed, 100 + turn) * busyDevices.length)];
    if (closed.has(id) || !online(from, ts) || state.paused.has(from.mac)) continue;
    const [host, group, , ruleSet] = DOMAINS[Math.floor(rnd(seed, 900 + turn) * DOMAINS.length)];
    const egress = egressOf(group);
    const age = (ts - began) / 1000;
    out.push({
      source: "mihomo", controllable: true, id, time: `${dateOf(began).slice(5).replace("-", "/")} ${clock(began)}`,
      sourceIp: from.ip, host, port: 443, network: slot % 4 === 1 ? "UDP" : "TCP",
      rule: ruleSet === "cn" ? "GeoIP" : "RuleSet", rulePayload: ruleSet, egress, isProxy: egress !== "DIRECT",
      downloadMb: round(age * (0.02 + 1.4 * rnd(seed, 500 + turn) ** 3), 2), uploadMb: round(age * (0.004 + 0.05 * rnd(seed, 700 + turn)), 2),
    });
  }
  return out;
}
export function closeFlows(id?: unknown): void {
  if (id) closed.add(String(id));
  else for (const f of flows(Date.now())) closed.add(String(f.id));
}
