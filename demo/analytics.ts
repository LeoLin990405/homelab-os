import { DAY_BYTES, byMac, devices, online, proxyShare, wan, type Device } from "./home.ts";
import { DOMAINS, LANES, chainOf, egressOf, leafOf, regionName } from "./proxy.ts";
import { CATEGORIES } from "./telemetry.ts";
import { DAY, HOUR, busy, clock, noise, rnd, round, sec, seedOf } from "./util.ts";

const WINDOWS: Record<string, [step: number, count: number]> = {
  "15m": [60e3, 15], "1h": [150e3, 24], "6h": [900e3, 24], "24h": [HOUR, 24], "7d": [6 * HOUR, 28], "30d": [DAY, 30], "90d": [3 * DAY, 30],
};
// Average of busy() over a day, so that 24 hours add up to DAY_BYTES.
const MEAN = Array.from({ length: 24 }, (_, h) => busy(new Date(2026, 0, 1, h, 30).getTime())).reduce((a, b) => a + b, 0) / 24;
/** Bytes the home moved in one slot. */
const volume = (ts: number, step: number): number => {
  const level = step >= DAY ? MEAN : busy(ts + step / 2);
  return ((DAY_BYTES * step) / DAY) * (level / MEAN) * (0.8 + 0.4 * rnd(41, Math.floor(ts / step)));
};
const label = (ts: number, step: number): string => (step >= DAY ? `${new Date(ts).getMonth() + 1}/${new Date(ts).getDate()}` : clock(ts));

const COUNTRIES: Record<string, [direct: number, proxy: number, conns: number]> = {
  CN: [56, 0, 148], US: [0.3, 15.2, 92], JP: [0.1, 7.4, 41], SG: [0, 6.8, 36], HK: [0.1, 5.4, 33], DE: [0, 2.1, 12], GB: [0, 1.3, 9], NL: [0, 1.2, 7],
  FR: [0, 0.9, 5], KR: [0.1, 0.8, 8], AU: [0, 0.5, 4], CA: [0, 0.6, 5], SE: [0, 0.6, 4], BR: [0, 0.2, 2], IN: [0, 0.2, 3], IE: [0, 0.4, 3],
};

const RULES = [...new Map(DOMAINS.filter((d) => d[3] !== "cn").map(([, group, , set]) => [set, group]))].map(([set, group], i) => [set, group, 0.16 / (1 + i * 0.6)] as const);

export function traffic(q: URLSearchParams): Record<string, unknown> {
  const ts = Date.now();
  const win = WINDOWS[q.get("window") ?? ""] ? q.get("window")! : "1h";
  const [step, n] = WINDOWS[win];
  const last = Math.floor(ts / step) * step;
  const slots = Array.from({ length: n }, (_, i) => last - (n - 1 - i) * step);
  const timeline = slots.map((at) => {
    const v = volume(at, step), p = 0.38 + 0.12 * rnd(42, Math.floor(at / step));
    return {
      label: label(at, step), ts: sec(at), proxyDown: Math.round(v * p * 0.9), proxyUp: Math.round(v * p * 0.1),
      directDown: Math.round(v * (1 - p) * 0.87), directUp: Math.round(v * (1 - p) * 0.13), conns: Math.round((1800 + 3000 * busy(at)) * Math.min(4, step / HOUR)),
    };
  });
  const sum = (k: "proxyDown" | "proxyUp" | "directDown" | "directUp" | "conns"): number => timeline.reduce((a, r) => a + r[k], 0);
  const down = sum("proxyDown") + sum("directDown"), up = sum("proxyUp") + sum("directUp"), total = down + up;
  const rank = (key: string, share: number, upShare: number, o: Record<string, unknown> = {}): Record<string, unknown> => ({
    key, down: Math.round(total * share * (1 - upShare)), up: Math.round(total * share * upShare), total: Math.round(total * share), conns: Math.max(1, Math.round(sum("conns") * share)), ...o,
  });

  const weight = (d: Device): number => (d.down + d.up) * (0.8 + 0.4 * rnd(d.seed, n));
  const all = devices.reduce((a, d) => a + weight(d), 0);
  const topClients = devices.filter((d) => weight(d) > 0.02).sort((a, b) => weight(b) - weight(a)).slice(0, 25).map((d) => {
    const share = weight(d) / all;
    return rank(d.ip, share, d.up / (d.up + d.down), { label: d.name, mac: d.mac, isProxy: false, proxyBytes: Math.round(total * share * 0.44) });
  });
  const topDomains = DOMAINS.map(([domain, group, country, set], i) => {
    const egress = egressOf(group);
    return rank(domain, (0.085 * (1 - i / 22)) * (0.6 + 0.4 * rnd(43, i)), 0.05, { egress, rule: set === "cn" ? "GeoIP" : "RuleSet", country, isProxy: egress !== "DIRECT" });
  }).sort((a, b) => Number(b.total) - Number(a.total));
  const nodes = [[LANES.DEV, 0.15], [LANES.VIDEO, 0.13], [LANES.DEFAULT, 0.09]] as const;
  const seen = new Set<string>();
  const topProxies = nodes.flatMap(([group, share]) => {
    const leaf = leafOf(group);
    if (leaf === "DIRECT" || seen.has(leaf)) return [];
    seen.add(leaf);
    return [rank(leaf, share, 0.07, { isProxy: true, extra: chainOf(group) })];
  });
  for (const [place, share] of [["hk", 0.05], ["de", 0.02]] as const) {
    const leaf = leafOf(regionName(place));
    if (!seen.has(leaf)) topProxies.push(rank(leaf, share, 0.07, { isProxy: true, extra: chainOf(regionName(place)) }));
  }

  const now = wan(ts), ps = proxyShare(ts);
  const liveStep = Math.floor(ts / 2000) * 2000;
  const cat = CATEGORIES.reduce((a, c) => a + c[3], 0);
  return {
    ok: true, window: win, clientFilter: "", macFilter: "", matchedIps: [], proxyFilter: "", dataSince: "", dataUntil: "", bucketCount: n,
    countries: Object.fromEntries(Object.entries(COUNTRIES).map(([k, [d, p, c]]) => [k, { direct: (total * d) / 100, proxy: (total * p) / 100, down: (total * (d + p) * 0.9) / 100, up: (total * (d + p) * 0.1) / 100, conns: c }])),
    countryRates: Object.fromEntries(Object.entries(COUNTRIES).map(([k, [d, p]]) => [k, { downBps: ((now.down * (d + p)) / 100) * (0.7 + 0.6 * noise(seedOf(k), ts / 3000)), upBps: (now.up * (d + p)) / 100, activeConns: Math.round(1 + (d + p) * 1.6) }])),
    countryRatesAt: ts,
    summary: {
      totalDown: down, totalUp: up, proxyDown: sum("proxyDown"), proxyUp: sum("proxyUp"), directDown: sum("directDown"), directUp: sum("directUp"),
      totalConns: sum("conns"), tcpConns: Math.round(sum("conns") * 0.73), udpConns: Math.round(sum("conns") * 0.27), activeConns: 236,
      uniqueDomains: 1842, uniqueClients: devices.filter((d) => online(d, ts)).length, uniqueProxies: topProxies.length, uniqueRules: 42,
      proxyDownBps: now.down * ps, proxyUpBps: now.up * ps, directDownBps: now.down * (1 - ps), directUpBps: now.up * (1 - ps),
    },
    timeline,
    liveRates: Array.from({ length: 90 }, (_, i) => {
      const at = liveStep - (89 - i) * 2000, v = wan(at), s = proxyShare(at);
      return { ts: at, time: "", proxyDownBps: v.down * s, proxyUpBps: v.up * s, directDownBps: v.down * (1 - s), directUpBps: v.up * (1 - s), activeConns: 236 };
    }),
    topDomains, topClients, topProxies,
    topRules: [
      rank("GeoIP (cn)", 0.54, 0.08, { isProxy: false, egress: "DIRECT" }),
      ...RULES.map(([set, group, share]) => rank(`RuleSet (${set})`, share, 0.06, { isProxy: egressOf(group) !== "DIRECT", egress: egressOf(group) })),
    ],
    topDstIps: [], topDomainsLimit: 50, topDomainsTruncated: false,
    appInsights: {
      categories: CATEGORIES.map(([id, name, color, w], i) => ({ ...rank("", w / cat, 0.07), id, label: name, color, proxyBytes: (total * w * 0.44) / cat, directBytes: (total * w * 0.56) / cat, topDomains: topDomains.slice(i, i + 6), topClients: topClients.slice(0, 4) })),
      timeline: slots.map((at, i) => {
        const v = timeline[i].proxyDown + timeline[i].proxyUp + timeline[i].directDown + timeline[i].directUp;
        const parts = CATEGORIES.map(([id, , , w]) => [id, w * (0.7 + 0.6 * rnd(seedOf(id), Math.floor(at / step)))] as const);
        const all = parts.reduce((a, p) => a + p[1], 0);
        return { label: label(at, step), ts: sec(at), total: v, byCategory: Object.fromEntries(parts.map(([id, w]) => [id, Math.round((v * w) / all)])) };
      }),
    },
  };
}

export function throughput(q: URLSearchParams): Record<string, unknown> {
  const d = byMac(q.get("mac")) ?? devices.find((x) => x.ip === q.get("ip")) ?? devices[5];
  const step = { "1h": 60, "6h": 300, "24h": 900, "7d": 7200, "30d": 21600, "90d": 86400 }[q.get("window") ?? ""] ?? 900;
  const span = { "1h": 3600, "6h": 21600, "24h": 86400, "7d": 604800, "30d": 2592000, "90d": 7776000 }[q.get("window") ?? ""] ?? 86400;
  const n = Math.ceil(span / step), now = Math.floor(Date.now() / 1000 / step) * step;
  const share = (d.down + d.up) / devices.reduce((a, x) => a + x.down + x.up, 0);
  const points = Array.from({ length: n }, (_, i) => {
    const at = now - (n - 1 - i) * step;
    const there = online(d, at * 1000 + 1) ? 1 : 0;
    const bytes = volume(at * 1000, step * 1000) * share * there * (0.5 + rnd(d.seed ^ 3, Math.floor(at / step)));
    const downBytes = Math.round((bytes * d.down) / (d.down + d.up || 1)), upBytes = Math.round((bytes * d.up) / (d.down + d.up || 1));
    const m = (b: number): number => round((b * 8) / step / 1e6, 3);
    return { ts: at, label: label(at * 1000, step * 1000), downBytes, upBytes, downMbps: m(downBytes), upMbps: m(upBytes), peakDownMbps: m(downBytes * 3.2), peakUpMbps: m(upBytes * 2.8), proxyBytes: Math.round(bytes * 0.44), directBytes: Math.round(bytes * 0.56), conns: Math.round(24 * share * there * busy(at * 1000) * 10) };
  });
  const max = (k: "peakDownMbps" | "peakUpMbps"): number => points.reduce((a, p) => Math.max(a, p[k]), 0);
  return {
    ok: true, window: q.get("window"), stepSec: step, retentionDays: 90, mac: d.mac, ip: d.ip, points,
    totalDownBytes: points.reduce((a, p) => a + p.downBytes, 0), totalUpBytes: points.reduce((a, p) => a + p.upBytes, 0), peakDownMbps: max("peakDownMbps"), peakUpMbps: max("peakUpMbps"),
  };
}

export function portsHistory(): Record<string, unknown> {
  const now = Math.floor(Date.now() / 300e3) * 300;
  const shares = [1, 0.42, 0.14, 0.34, 0.09, 0.05];
  return {
    ok: true, stepSec: 300, updatedAt: now,
    ports: shares.map((share, i) => {
      const points = Array.from({ length: 288 }, (_, j) => {
        const ts = now - (287 - j) * 300, v = volume(ts * 1000, 300e3) * share * (0.7 + 0.6 * rnd(60 + i, ts / 300));
        // The gateway receives on the WAN port what it sends out on the others.
        const big = Math.round(v * 0.88), small = Math.round(v * 0.12), rxBytes = i ? small : big, txBytes = i ? big : small;
        return { ts, label: clock(ts * 1000), rxBytes, txBytes, peakRxMbps: round((rxBytes * 8 * 3) / 300 / 1e6), peakTxMbps: round((txBytes * 8 * 3) / 300 / 1e6), crcErrors: 0, crcDelta: 0 };
      });
      return {
        id: `eth${i}`, totalRxBytes: points.reduce((a, p) => a + p.rxBytes, 0), totalTxBytes: points.reduce((a, p) => a + p.txBytes, 0),
        peakRxMbps: Math.max(...points.map((p) => p.peakRxMbps)), peakTxMbps: Math.max(...points.map((p) => p.peakTxMbps)), latestCrc: 0, crcDelta24h: 0, points,
      };
    }),
  };
}

export function health(window: string | null): Record<string, unknown> {
  const [step, n] = ({ "1h": [60, 60], "1d": [900, 96], "1w": [7200, 84], "1m": [21600, 120] } as Record<string, [number, number]>)[window ?? ""] ?? [900, 96];
  const now = sec(Date.now()), last = Math.floor(now / step) * step;
  return {
    ok: true, window, stepSec: step, now,
    points: Array.from({ length: n }, (_, i) => {
      const ts = last - (n - 1 - i) * step, r = (k: number): number => rnd(80 + k, ts / step);
      const v = volume(ts * 1000, step * 1000), d = busy(ts * 1000);
      return {
        ts, down: Math.round(v * 0.88), up: Math.round(v * 0.12), proxy: Math.round(v * 0.44), newConns: Math.round(d * 420 * (0.7 + 0.6 * r(1))),
        kernel: Math.round(1200 + d * 900), kernelMax: Math.round(1500 + d * 1100), mihomo: Math.round(140 + d * 120), mihomoMax: Math.round(180 + d * 150),
        probes: 30, probesOk: 30, latencyMs: round(4 + 1.5 * r(2)), latencyMax: round(7 + 5 * r(3)), snr5: 45, snr24: 35, clients5: 10, clients24: 11, weak: 0,
      };
    }),
  };
}
