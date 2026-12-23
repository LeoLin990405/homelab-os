// A made-up home. Names, addresses and traffic belong to nobody: MAC addresses are
// locally administered, addresses come from private and documentation ranges.
import { T0, noise, rnd, seedOf, t } from "./util.ts";

export type Band = "wired" | "5g" | "2.4g" | "iot";

export interface Device {
  mac: string;
  ip: string;
  name: string;
  host: string;
  model: string;
  band: Band;
  up: number;
  down: number;
  port?: number;
  speed?: number;
  ap: 0 | 1 | 2;
  dbm?: number;
  link?: number;
  fixed: boolean;
  /** Minutes between chances to come or go. Without it the device never leaves. */
  leaves?: number;
  roams?: boolean;
  seed: number;
}

interface Spec {
  port?: number; speed?: number; ap?: 1 | 2; dbm?: number; link?: number;
  fixed?: boolean; host?: string; leaves?: number; roams?: boolean;
}

const device = (i: number, name: string, model: string, band: Band, up: number, down: number, o: Spec): Device => ({
  mac: `02:4C:AB:00:00:${i.toString(16).padStart(2, "0").toUpperCase()}`,
  ip: `10.0.0.${i}`,
  name, model, band, up, down,
  host: o.host ?? model.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, ""),
  port: o.port, speed: o.speed, ap: o.ap ?? 0, dbm: o.dbm, link: o.link,
  fixed: !!o.fixed, leaves: o.leaves, roams: o.roams, seed: seedOf("device" + i),
});

export const APS = [
  { id: "ap-living", name: t("客厅 AP", "Living Room AP"), location: t("客厅", "Living room"), ip: "10.0.0.2", port: 1, ch5: 149, ch24: 6 },
  { id: "ap-bedroom", name: t("卧室 AP", "Bedroom AP"), location: t("主卧", "Bedroom"), ip: "10.0.0.3", port: 2, ch5: 44, ch24: 11 },
] as const;

// Rates are averages in Mbps.
export const devices: Device[] = [
  device(2, APS[0].name, t("Wi-Fi 7 无线 AP", "Wi-Fi 7 AP"), "wired", 0, 0, { host: "ap-living", port: 1, speed: 2500, fixed: true }),
  device(3, APS[1].name, t("Wi-Fi 7 无线 AP", "Wi-Fi 7 AP"), "wired", 0, 0, { host: "ap-bedroom", port: 2, speed: 2500, fixed: true }),
  device(10, t("工作室 Mac Studio", "Studio Mac"), "Mac Studio", "wired", 9, 118, { host: "mac-studio", port: 3, speed: 2500, fixed: true }),
  device(11, "Apple TV 4K", "Apple TV 4K", "wired", 0.4, 34, { host: "apple-tv", port: 4, speed: 1000 }),
  device(12, t("NAS 备份机", "Backup NAS"), t("pc-tower 主机", "pc-tower"), "wired", 11, 7, { host: "nas-backup", port: 5, speed: 2500, fixed: true }),
  device(20, "MacBook Pro 14", "MacBook Pro", "5g", 4.2, 56, { host: "macbook-pro", ap: 1, dbm: -44, link: 2882 }),
  device(21, "iPhone 17 Pro", "iPhone 17 Pro", "5g", 1.8, 22, { ap: 1, dbm: -51, link: 2402, leaves: 95, roams: true }),
  device(22, "Pixel 11", "Google Pixel", "5g", 1.1, 12, { ap: 2, dbm: -48, link: 2402, leaves: 110, roams: true }),
  device(23, "iPad Pro 11", "iPad Pro", "5g", 0.9, 18, { host: "ipad-pro", ap: 2, dbm: -53, link: 2402, roams: true }),
  device(24, t("孩子的 iPad", "Kids iPad"), "iPad", "5g", 0.5, 15, { host: "ipad-kids", ap: 2, dbm: -61, link: 1201 }),
  device(25, t("客房 Windows 笔记本", "Guest Windows Laptop"), t("Lenovo 联想笔记本", "Lenovo laptop"), "5g", 1.4, 8, { host: "thinkbook", ap: 1, dbm: -59, link: 1201, leaves: 130 }),
  device(26, "PlayStation 5", "PlayStation 5", "5g", 1.4, 31, { host: "ps5", ap: 1, dbm: -47, link: 1201 }),
  device(27, "Apple Watch", "Apple Watch", "2.4g", 0.02, 0.1, { ap: 1, dbm: -58, link: 72, leaves: 95 }),
  device(28, "HomePod mini", "HomePod", "5g", 0.1, 0.8, { ap: 1, dbm: -50, link: 286 }),
  device(29, t("客厅投影仪", "Living Room Projector"), t("投影仪", "xgimi projector"), "5g", 0.3, 14, { host: "projector", ap: 1, dbm: -52, link: 866 }),
  device(30, t("访客手机", "Visitor Phone"), t("Android 手机", "Android phone"), "5g", 0.4, 5, { host: "android-phone", ap: 1, dbm: -62, link: 866, leaves: 4 }),
  device(40, t("玄关摄像头", "Hallway Camera"), t("智能摄像头 camera", "camera"), "iot", 2.1, 0.1, { host: "cam-hallway", ap: 1, dbm: -57, link: 144 }),
  device(41, t("阳台摄像头", "Balcony Camera"), t("智能摄像头 camera", "camera"), "iot", 1.8, 0.1, { host: "cam-balcony", ap: 2, dbm: -63, link: 144 }),
  device(42, t("扫地机器人", "Robot Vacuum"), t("扫地机器人", "robot vacuum"), "iot", 0.02, 0.01, { host: "robot-vacuum", ap: 1, dbm: -60, link: 72, leaves: 150 }),
  device(43, t("客厅空调", "Living Room AC"), t("空调", "air-conditioner"), "iot", 0.01, 0.01, { host: "ac-living", ap: 1, dbm: -55, link: 72 }),
  device(44, t("主卧空调", "Bedroom AC"), t("空调", "air-conditioner"), "iot", 0.01, 0.01, { host: "ac-bedroom", ap: 2, dbm: -49, link: 72 }),
  device(45, t("冰箱", "Fridge"), t("冰箱", "fridge"), "iot", 0.01, 0.01, { host: "fridge", ap: 1, dbm: -64, link: 72 }),
  device(46, t("洗衣机", "Washer"), t("洗衣机", "washer"), "iot", 0.01, 0.01, { host: "washer", ap: 2, dbm: -66, link: 72 }),
  device(47, t("书房空气净化器", "Study Air Purifier"), t("空气净化器", "air purifier"), "iot", 0.01, 0.01, { host: "air-purifier", ap: 1, dbm: -62, link: 72 }),
  device(48, t("餐厅吸顶灯", "Dining Room Ceiling Light"), t("吸顶灯", "ceiling light"), "2.4g", 0.01, 0.01, { host: "light-dining", ap: 1, dbm: -54, link: 72 }),
  device(49, t("书房窗帘", "Study Curtain"), t("智能窗帘 curtain", "curtain"), "2.4g", 0.01, 0.01, { host: "curtain-study", ap: 2, dbm: -56, link: 72 }),
];

export const OPERATOR = devices.find((d) => d.ip === "10.0.0.20")!;
export const byMac = (mac: unknown): Device | undefined =>
  devices.find((d) => d.mac === String(mac ?? "").toUpperCase());

export interface Policy {
  policyVersion: number; mac: string; name: string; ip: string; downMbps: number; upMbps: number;
  scheduleEnabled: boolean; weekdayStart: string; weekdayEnd: string; weekendStart: string; weekendEnd: string;
  dailyQuotaGb: number; quotaAction: string; enabled: boolean; updatedAt: number;
}
const policy = (ip: string, downMbps: number, upMbps: number, o: Partial<Policy> = {}): Policy => {
  const d = devices.find((x) => x.ip === ip)!;
  return {
    policyVersion: 1, mac: d.mac, name: d.name, ip, downMbps, upMbps,
    scheduleEnabled: false, weekdayStart: "22:00", weekdayEnd: "07:00", weekendStart: "23:00", weekendEnd: "08:00",
    dailyQuotaGb: 0, quotaAction: "throttle_1m", enabled: true, updatedAt: 1, ...o,
  };
};

/** What the visitor changed. It lives in this tab only. */
export const state = {
  /** MAC to the moment the pause began, and when it ends by itself. */
  paused: new Map<string, { since: number; until: number }>(),
  lifted: new Map<string, number>(),
  policies: [
    policy("10.0.0.24", 50, 20, { dailyQuotaGb: 8 }),
    policy("10.0.0.26", 200, 50),
    policy("10.0.0.25", 100, 30),
  ],
  policySince: new Map<string, number>(),
  roles: {} as Record<string, string>,
  trusted: false,
  mode: "rule",
};

export function pausedAt(mac: string, ts: number): boolean {
  const p = state.paused.get(mac);
  if (!p || ts < p.since || ts >= p.until) return false;
  return !(ts < (state.lifted.get(mac) ?? 0));
}

const stay = (d: Device, slot: number): boolean => rnd(d.seed ^ 0x51, slot) > (d.ip === "10.0.0.30" ? 0.45 : 0.24);
const slotOf = (ms: number, minutes: number): number => Math.floor((ms - T0) / (minutes * 60e3));

/** The visitor phone comes and goes while you watch. Earlier it was not in the house. */
export function online(d: Device, ts: number): boolean {
  if (!d.leaves) return true;
  if (d.leaves < 10 && ts < T0 - 40 * 60e3) return false;
  return stay(d, slotOf(ts, d.leaves));
}

const ROAM_MIN = 70;
export function apOf(d: Device, ts: number): 0 | 1 | 2 {
  if (!d.roams) return d.ap;
  return rnd(d.seed ^ 0x77, slotOf(ts, ROAM_MIN)) > 0.5 ? 1 : 2;
}
export const uplinkOf = (d: Device, ts: number): string => (d.port ? "router" : APS[apOf(d, ts) - 1].id);
export const ssidOf = (d: Device): string =>
  d.port ? "有线直连 (ETH)" : d.band === "iot" ? "HomeLab-IoT" : d.band === "5g" ? "HomeLab (5G)" : "HomeLab (2.4G)";

export interface Move { ts: number; device: Device; kind: "online" | "offline" | "roam"; from: 0 | 1 | 2; to: 0 | 1 | 2; awaySec: number }

/** Every arrival, departure and roam between two moments, from the same schedule the live view uses. */
export function moves(from: number, to: number): Move[] {
  const out: Move[] = [];
  for (const d of devices) {
    if (d.leaves) {
      const step = d.leaves * 60e3;
      for (let s = slotOf(from, d.leaves); s <= slotOf(to, d.leaves); s++) {
        const ts = T0 + s * step;
        if (ts < from || ts > to || online(d, ts) === online(d, ts - 1)) continue;
        const back = online(d, ts);
        let awaySec = 0;
        if (!back) {
          let k = 1;
          while (k < 6 && online(d, ts - k * step - 1)) k++;
          awaySec = Math.round((k * step) / 1000);
        }
        out.push({ ts, device: d, kind: back ? "online" : "offline", from: apOf(d, ts - 1), to: apOf(d, ts), awaySec });
      }
    }
    if (d.roams) {
      const step = ROAM_MIN * 60e3;
      for (let s = slotOf(from, ROAM_MIN); s <= slotOf(to, ROAM_MIN); s++) {
        const ts = T0 + s * step;
        const a = apOf(d, ts - 1), b = apOf(d, ts);
        if (ts < from || ts > to || a === b || !online(d, ts) || !online(d, ts - 1)) continue;
        out.push({ ts, device: d, kind: "roam", from: a, to: b, awaySec: 0 });
      }
    }
  }
  return out.sort((a, b) => b.ts - a.ts);
}

/** Mbps of one device in one direction. Pauses and limits only count from when they were set. */
export function rate(d: Device, dir: "up" | "down", ts: number): number {
  const mean = d[dir];
  if (!mean || !online(d, ts) || pausedAt(d.mac, ts)) return 0;
  const s = d.seed ^ (dir === "up" ? 0x1111 : 0x2222);
  const fine = noise(s, ts / 2600), slow = noise(s ^ 0x33, ts / 17000);
  // Cameras and the like send a steady stream. Everything else is quiet with bursts,
  // and the whole home has lively and calm moments, so the line never looks even.
  const steady = d.band === "iot" || mean < 1;
  const home = 0.12 + 1.5 * noise(71, ts / 9000) ** 2 * (0.35 + noise(72, ts / 46000));
  const burst = slow > 0.66 ? (slow - 0.66) * 9 : 0;
  let v = steady ? mean * (0.7 + 0.6 * fine) : mean * (0.08 + 0.9 * fine * slow + burst * (0.6 + 0.6 * fine)) * (0.3 + home);
  const p = state.policies.find((x) => x.mac === d.mac && x.enabled);
  const cap = p && ts >= (state.policySince.get(d.mac) ?? 0) ? p[dir === "up" ? "upMbps" : "downMbps"] : 0;
  if (cap > 0) v = Math.min(v, cap * (0.93 + 0.06 * noise(s ^ 0x44, ts / 900)));
  return v;
}

const wanCache = new Map<number, { up: number; down: number }>();
/** The WAN is the sum of what the devices do, in bytes per second. */
export function wan(ts: number): { up: number; down: number } {
  const past = ts < Date.now() - 5000;
  const hit = past ? wanCache.get(ts) : undefined;
  if (hit) return hit;
  let up = 0, down = 0;
  for (const d of devices) {
    up += rate(d, "up", ts);
    down += rate(d, "down", ts);
  }
  const v = { up: Math.round((up / 8) * 1e6), down: Math.round((down / 8) * 1e6) };
  if (past) {
    if (wanCache.size > 6000) wanCache.clear();
    wanCache.set(ts, v);
  }
  return v;
}

const modeLog: Array<{ at: number; mode: string }> = [{ at: 0, mode: "rule" }];
export function setMode(mode: string): void {
  state.mode = mode;
  modeLog.push({ at: Date.now(), mode });
}
export function proxyShare(ts: number): number {
  let mode = "rule";
  for (const m of modeLog) if (m.at <= ts) mode = m.mode;
  return mode === "direct" ? 0 : mode === "global" ? 0.97 : 0.32 + 0.28 * noise(77, ts / 15000);
}

/** Bytes the whole home moves in 24 hours. */
export const DAY_BYTES = 412e9;
