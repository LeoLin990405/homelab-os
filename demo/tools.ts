import { devices } from "./home.ts";
import { DAY, HOUR, T0, busy, dateOf, noise, rnd, round, sec, seedOf, stamp, t } from "./util.ts";
import { containers } from "./telemetry.ts";

// Read-only panels: storage, containers, snapshots, firewall, DNS.

export const zones = {
  iotCount: devices.filter((d) => d.band === "iot").length,
  rules: ([["iot", "internal", "允许已建立连接回包", "Allow replies", "allow", "ALL"], ["iot", "internal", "拦截 IoT 主动访问内网", "Block IoT to LAN", "block", "TCP SYN"], ["iot", "vpn", "禁止 IoT 访问 VPN 子网", "Block IoT to VPN", "block", "ALL"], ["iot", "external", "IoT 外网仅走 443 / 8883", "IoT internet on 443 / 8883 only", "limit", "TCP 443 / 8883"], ["iot", "gateway", "禁止 IoT 访问管理端口", "Block IoT to admin ports", "limit", "TCP 22 / 80 / 443"], ["vpn", "internal", "允许 VPN 回家访问内网", "Allow VPN to LAN", "allow", "ALL"], ["external", "gateway", "拦截公网入站", "Block inbound from the internet", "block", "ALL INBOUND"]] as const)
    .map(([srcZone, dstZone, zh, en, action, protoPort], i) => ({ id: `z${i}`, srcZone, dstZone, name: t(zh, en), action, protoPort, enabled: true, builtin: true, kernelEnforced: true, hits: Math.round(9000 * rnd(300, i)) })),
};

const forwards = [[t("远程照片", "Photos"), "tcp", "2283", "10.0.0.12"], [t("家庭影音", "Media"), "tcp", "8096", "10.0.0.12"], ["PlayStation 5", "udp", "9308", "10.0.0.26"]] as const;
export const portForwards = {
  rules: forwards.map(([name, proto, port, destIp], i) => ({ id: `pf${i}`, name, enabled: true, proto, src: "wan", srcDport: port, dest: "lan", destIp, destPort: port, reflection: true, managed: true })),
};
export const exposure = {
  sources: { static: true, upnp: true, kernel: true },
  entries: forwards.map(([name, proto, port, target], i) => ({ kind: "dnat", source: i === 2 ? "upnp" : "static", consistency: "match", protocol: proto, externalPort: port, target, internalPort: port, family: "ipv4", name })),
};
export const upnp = { enabled: true, leases: [{ proto: "UDP", extPort: 9308, intAddr: "10.0.0.26", intPort: 9308, expires: 0, desc: "PSN", name: "PlayStation 5" }] };
export const dnsRewrites = {
  ok: true, writable: true, max: 64, protected: [], aaaaFiltered: false, pending: false, mihomoSync: true, mihomoSynced: true,
  entries: [["photos", 12], ["media", 12], ["ha", 1], ["files", 1]].map(([name, i]) => ({ domain: `${name}.home.example`, a: `10.0.0.${i}` })),
};
export const caddyRoutes = {
  routes: [["photos", 2283], ["media", 8096], ["ha", 8123], ["files", 5244], ["status", 3001]].map(([name, port]) => ({ hosts: [`${name}.home.example`], kind: "proxy", upstreams: [`127.0.0.1:${port}`] })),
};
export const sqm = {
  mode: "both", iface: "pppoe-wan", downKbps: 950000, upKbps: 95000,
  queues: ([["up", 95000, 3.9e11], ["down", 950000, 2.41e12]] as const).map(([direction, bandwidthKbps, sentBytes]) => ({ dev: direction === "up" ? "pppoe-wan" : "ifb4pppoe-wan", direction, kind: "cake", bandwidthKbps, sentBytes, packets: Math.round(sentBytes / 1100), drops: Math.round(sentBytes / 4e8), overlimits: Math.round(sentBytes / 6e6), ecnMarks: 1240, backlogBytes: 0, backlogPkts: 0 })),
};
export const dhcpLedger = (): Record<string, unknown> => ({
  sources: { config: true, interfaces: true, leases: true, neighbors: true }, pools: [{ interface: "lan", start: "10.0.0.100", end: "10.0.0.249", lease: "12h" }],
  entries: devices.map((d) => ({ ip: d.ip, mac: d.mac, name: d.name, kind: d.fixed ? "static" : "dynamic", expires: d.fixed ? 0 : sec(T0) + 6 * 3600, lastSeen: sec(Date.now()) })),
});
export const wanEvents = (): Record<string, unknown> => ({
  since: sec(T0) - 86400, until: sec(Date.now()), assignmentsKnown: true,
  events: [{ kind: "failure", source: "probe", start: sec(T0 - 7.4 * HOUR) - 240, end: sec(T0 - 7.4 * HOUR), endState: "recovered" }],
});
export const crontab = {
  jobs: ([["0 3 * * *", "/opt/backup/photos.sh", "每天备份照片", "Back up photos"], ["0 4 * * 0", "/opt/backup/config.sh", "每周备份网关配置", "Weekly config backup"], ["30 6 * * *", "/opt/rules/update.sh", "更新规则集", "Update rule sets"]] as const)
    .map(([schedule, command, zh, en], i) => ({ id: `c${i}`, lineNo: i + 1, schedule, command, comment: t(zh, en), enabled: true, system: false })),
};
export const bluetooth = (): Record<string, unknown> => ({
  available: true, readAt: new Date().toISOString(), gateways: [{ name: t("客厅中枢网关", "Living Room Hub"), model: "demo.gateway", did: "1", firmware: "4.0" }],
  devices: ([["书房温湿度计", "Study Thermometer", "ble", -58], ["卫生间温湿度计", "Bathroom Thermometer", "ble", -71], ["大门门锁", "Front Door Lock", "ble", -64], ["走道灯", "Corridor Light", "mesh", -55]] as const)
    .map(([zh, en, type, rssi], i) => ({ did: `b${i}`, name: t(zh, en), model: "demo.sensor", type, gateway: "1", mac: `02:4C:AB:00:01:0${i}`, rssi: Math.round(rssi - 2 + 4 * noise(330 + i, Date.now() / 9000)), lastSeen: new Date(Date.now() - 20e3).toISOString(), ...(type === "mesh" ? { hops: 1 } : {}) })),
});
export const notify = {
  enabled: true, events: { wan: true, address: false, device: true, temperature: true, rollback: true, collection: false },
  webhookConfigured: true, telegramConfigured: false, configUnavailable: false, dropped: 0, last: { at: new Date(T0 - 7.4 * HOUR).toISOString(), event: "wan", channels: { webhook: "ok" } },
};

const seqAt = (now: number): number => Math.floor((now - T0) / 260) + 60;
export function dnsQueries(q: URLSearchParams): Record<string, unknown> {
  const names: ReadonlyArray<readonly [string, string, string?]> = [["photos.home.example", "local", "10.0.0.12"], ["www.bilibili.com", "cached"], ["gateway.icloud.com", "forwarded"], ["github.com", "cached"], ["media.home.example", "local", "10.0.0.12"], ["music.163.com", "forwarded"], ["www.wikipedia.org", "forwarded"], ["swcdn.apple.com", "cached"], ["open.spotify.com", "cached"], ["ha.home.example", "local", "10.0.0.1"]];
  const seq = seqAt(Date.now()), after = Number(q.get("after")) || 0, from = devices.filter((d) => d.down > 5);
  return {
    ok: true, seq, dropped: 0, gaps: [],
    events: Array.from({ length: Math.max(0, Math.min(40, seq - after)) }, (_, k) => {
      const i = seq - k, n = names[Math.floor(rnd(310, i) * names.length)];
      return { id: i, seq: i, ts: T0 + (i - 60) * 260, client: from[Math.floor(rnd(311, i) * from.length)].ip, name: n[0], type: rnd(312, i) > 0.75 ? "HTTPS" : "A", result: n[1], answer: n[2] ?? "" };
    }),
    stats: { windowMin: 60, queries: 8412 + seq, cached: 5640 + Math.round(seq * 0.67), forwarded: 2310 + Math.round(seq * 0.27), local: 420, nxdomain: 42 },
    log: { bytes: 1e6, capBytes: 8e6, truncations: 0, foreignTruncations: 0 },
  };
}

export function radioHistory(clients: { n5: number; n24: number }): Array<Record<string, unknown>> {
  return Array.from({ length: 288 }, (_, i) => {
    const ts = Math.floor(Date.now() / 300e3) * 300 - (287 - i) * 300, k = ts / 300, d = new Date(ts * 1000);
    return {
      ts, label: `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`, noise5g: -96, noise24g: -92, coChan5g: 0, coChan24g: Math.round(1 + 2 * rnd(320, k)), neighbors5g: 0, neighbors24g: 0,
      clients5g: clients.n5 - Math.round(3 * noise(321, k / 20)), clients24g: clients.n24 - Math.round(2 * noise(322, k / 20)), avgSnr5g: Math.round(42 + 5 * noise(323, k / 9)), avgSnr24g: Math.round(33 + 4 * noise(324, k / 9)), weakClients: 0,
    };
  });
}

export const pings = (): Array<Record<string, unknown>> =>
  ([["cn", "主测速节点", "203.0.113.1", 4.2], ["apple", "Apple", "www.apple.com", 8.4], ["cloudflare", "Cloudflare", "1.1.1.1", 41], ["google", "Google", "8.8.8.8", 38], ["github", "GitHub", "github.com", 62]] as const)
    .map(([id, label, host, ms]) => ({ id, label, host, latencyMs: round(ms * (0.95 + 0.1 * noise(seedOf(id), Date.now() / 4000))), at: sec(Date.now()) }));

// ---- containers ----

export function containerHistory(name: string | null): Record<string, unknown> {
  const c = containers.find((x) => x.name === name) ?? containers[0], s = seedOf(c.name), last = Math.floor(Date.now() / 300e3) * 300e3;
  return {
    bucketSec: 300,
    points: Array.from({ length: 288 }, (_, i) => {
      const at = last - (287 - i) * 300e3, k = at / 300e3, d = busy(at) * (0.45 + 0.9 * rnd(s, k)), job = rnd(s ^ 1, Math.floor(at / HOUR)) > 0.8 ? 1 : 0;
      return { t: at, cpu: round(c.cpu * (0.35 + d * 0.9 + job * 3.4 * rnd(s ^ 2, k))), mem: Math.round(c.mem * (0.86 + 0.1 * noise(s ^ 3, k / 22) + 0.06 * job)), rx: Math.round((d * 2.2 + job * 5) * 1e6), tx: Math.round((d * 5.4 + job * 9) * 1e6) };
    }),
  };
}
export function containerInfo(id: string | null): Record<string, unknown> {
  const c = containers.find((x) => x.id === id) ?? containers[0];
  return { name: c.name, protection: c.name === "home-assistant" ? "guarded" : "", restartPolicy: "unless-stopped", restartCount: 0, startedAt: new Date(c.since).toISOString(), health: "healthy", privileged: false, envKeys: ["TZ", "PUID", "PGID"] };
}
export function logLine(name: string, i: number, at: number): string {
  const texts = name.startsWith("immich")
    ? ["Thumbnail generated IMG_%n.HEIC %dms", "Smart search indexed IMG_%n.HEIC %dms", "Face detection finished IMG_%n.HEIC %dms", "Metadata extracted IMG_%n.HEIC %dms"]
    : ["GET /health 200 %dms", "GET /api/status 200 %dms", "Scheduled task finished in %dms", "Cache refreshed, %n entries"];
  const s = seedOf(name);
  return `${stamp(at)} INFO ${texts[Math.floor(rnd(s, i) * texts.length)].replace("%n", String(4200 + i)).replace("%d", String(Math.round(18 + 160 * rnd(s ^ 1, i))))}`;
}

// ---- storage ----

export const fileRoots = {
  ok: true,
  roots: [
    { id: "nvme", label: t("NVMe 应用盘", "NVMe apps"), subtitle: "", mountPoint: "/mnt/nvme", filesystem: "ext4", exists: true, readOnly: false, totalGb: 931.5, usedGb: 318.4, freeGb: 613.1 },
    { id: "sata", label: t("数据盘", "Data disk"), subtitle: "", mountPoint: "/mnt/sata", filesystem: "ext4", exists: true, readOnly: false, totalGb: 3725, usedGb: 2316, freeGb: 1409 },
  ],
};
type Node = [name: string, size?: number];
const PHOTOS = t("照片", "Photos"), MEDIA = t("影音", "Media"), BACKUP = t("备份", "Backups"), DOCS = t("文档", "Documents"), SUMMER = t("2026 夏 海边", "2026 Summer Beach");
const folders: Record<string, Node[]> = {
  "sata:/": [[PHOTOS], [MEDIA], [BACKUP], [DOCS], ["Time Machine"], [t("家庭录像 2026.mkv", "Family video 2026.mkv"), 2.4e9], [t("装修图纸.dwg", "Renovation plan.dwg"), 1.8e7]],
  [`sata:/${PHOTOS}`]: [[SUMMER], ...Array.from({ length: 14 }, (_, i): Node => [`IMG_${4412 + i}.HEIC`, 2.4e6 + 3e6 * rnd(340, i)])],
  [`sata:/${PHOTOS}/${SUMMER}`]: Array.from({ length: 22 }, (_, i): Node => [`IMG_${3120 + i}.HEIC`, 2.4e6 + 3e6 * rnd(341, i)]),
  [`sata:/${MEDIA}`]: [[t("电影", "Movies")], [t("剧集", "Series")], [t("音乐", "Music")]],
  [`sata:/${BACKUP}`]: [0, 1, 2, 3].map((i): Node => [`gateway-${dateOf(T0 - i * 7 * DAY)}.tar.gz`, 4.2e7 + 1e6 * i]),
  [`sata:/${DOCS}`]: [[t("保修卡.docx", "Warranty.docx"), 2.1e5], [t("家庭预算.xlsx", "Budget.xlsx"), 8.4e4]],
  "nvme:/": [["apps"], ["docker"], ["swapfile", 2.1e9]],
  "nvme:/apps": containers.map((c): Node => [c.name]),
};
export function fileList(q: URLSearchParams): Record<string, unknown> {
  const root = q.get("root") === "nvme" ? "nvme" : "sata", path = (q.get("path") || "/").replace(/(.)\/$/, "$1"), info = fileRoots.roots.find((r) => r.id === root)!;
  const list = folders[`${root}:${path}`] ?? [];
  return {
    ok: true, root, rootLabel: info.label, mountPoint: info.mountPoint, path, readOnly: false, totalCount: list.length, hiddenCount: 0,
    entries: list.map(([name, size], i) => {
      const at = T0 - (i + 1) * 1.7 * DAY;
      return { name, path: `${path === "/" ? "" : path}/${name}`, isDir: size === undefined, size: Math.round(size ?? 0), modTime: stamp(at), modUnix: sec(at), ext: size === undefined ? "" : (name.split(".").pop() ?? ""), previewable: "" };
    }),
  };
}
export function usage(root: unknown, path: unknown): Record<string, unknown> {
  const sata = root !== "nvme", at = String(path || "/"), total = sata ? 2.316e9 : 3.184e8;
  const list = folders[`${sata ? "sata" : "nvme"}:${at}`] ?? [];
  // Files have their own size, folders share the rest.
  const size = at === "/" ? total : total * 0.3, files = list.reduce((a, n) => a + (n[1] ?? 0) / 1024, 0);
  const weights = list.map((n, i) => (n[1] === undefined ? (0.5 + rnd(350, i)) / (i + 1) : 0)), sum = weights.reduce((a, b) => a + b, 0);
  return { root: sata ? "sata" : "nvme", path: at, totalKb: Math.round(sum ? size : files), scannedAt: Date.now() - 2 * HOUR, tookMs: 4200, entries: list.map(([name, bytes], i) => ({ name, kb: Math.round(bytes === undefined ? ((size - files) * weights[i]) / sum : bytes / 1024), dir: bytes === undefined })) };
}
export const smart = (disk: string | null): Record<string, unknown> => ({
  disk, state: "active", readAt: Date.now() - 600e3,
  attrs: disk === "sata" || disk === "sda"
    ? [{ id: 5, name: "Reallocated_Sector_Ct", value: "100", worst: "100", thresh: "010", raw: "0" }, { id: 9, name: "Power_On_Hours", value: "098", worst: "098", thresh: "000", raw: "8421" }, { id: 194, name: "Temperature_Celsius", value: "064", worst: "051", thresh: "000", raw: "36" }]
    : [{ name: "Critical Warning", raw: "0x00" }, { name: "Percentage Used", raw: "2%" }, { name: "Power On Hours", raw: "8421" }, { name: "Media and Data Integrity Errors", raw: "0" }, { name: "Temperature", raw: "41 Celsius" }],
});
export const wakes = { state: "active", sampledAt: T0, lastIoAt: T0, stat: { readIos: 182340, writeIos: 94211 }, events: [3, 11, 27].map((h, i) => ({ ts: T0 - h * HOUR, reads: 120 + 40 * i, writes: 14, readKb: 8200, writeKb: 340, holders: [["smbd"], ["jellyfin"], ["immich-server"]][i] })) };
export const hdIdle = { available: true, enabled: true, disk: "sda", idleMinutes: 15, running: true };
export const sambaShares = { shares: [{ id: "s0", name: PHOTOS, path: `/mnt/sata/${PHOTOS}`, users: "family", readOnly: false, guestOk: false, browseable: true }, { id: "s1", name: MEDIA, path: `/mnt/sata/${MEDIA}`, users: "", readOnly: true, guestOk: true, browseable: true }] };
export const sambaSessions = { sessions: [{ ip: "10.0.0.10", name: devices[2].name, conns: 2, inBytes: 4.1e9, outBytes: 1.9e10 }, { ip: "10.0.0.11", name: "Apple TV 4K", conns: 1, inBytes: 2.2e7, outBytes: 3.4e10 }] };

const resources = [{ id: "network", label: "网络接口", restore: true }, { id: "firewall", label: "防火墙", restore: true }, { id: "dhcp", label: "DHCP 与本地 DNS", restore: true }, { id: "sqm", label: "SQM 队列", restore: true }];
export function snapshots(q: URLSearchParams): Record<string, unknown> {
  if (q.get("id")) return { id: q.get("id"), resource: q.get("resource"), restore: true, same: false, lines: [{ op: "@", text: "config queue 'wan'" }, { op: " ", text: "\toption interface 'pppoe-wan'" }, { op: "-", text: "\toption download '900000'" }, { op: "+", text: "\toption download '950000'" }, { op: " ", text: "\toption upload '95000'" }] };
  return { resources, snapshots: [0, 1, 2, 3, 4].map((i) => ({ id: `snap${i}`, ts: T0 - (i + 0.4) * DAY, files: resources.map((r) => ({ id: r.id, bytes: 1800 + 90 * i, hash: rnd(360, i).toString(16).slice(2, 10) })) })) };
}

export function radar(window: string | null): Record<string, unknown> {
  const domains = ([["ads.tracker.example", 412], ["telemetry.vendor.example", 288], ["metrics.app.example", 164], ["pixel.shop.example", 73]] as const).map(([domain, hits]) => ({ domain, rule: "RuleSet (reject)", egress: "REJECT", hits, bytes: 0, isProxy: false }));
  return {
    ok: true, window, generatedAt: Date.now(), alertCount: 1, blockedHits: domains.reduce((a, d) => a + d.hits, 0), blockedUnique: domains.length, rawIpCount: 1, identifiedIpCount: 1, unidentifiedIpCount: 0, vendorScanning: false, lastVendorScan: T0,
    alerts: [{ id: "al0", severity: "medium", kind: "upload", title: t("上传量高于平时", "More upload than usual"), detail: t("过去一小时上传 3.2 GB，约为平时的 4 倍", "3.2 GB uploaded in the last hour, about 4 times the usual"), clientIp: "10.0.0.12", clientMac: devices[4].mac, clientName: devices[4].name, metric: "3.2 GB", ratio: 4.1 }],
    blockedDomains: domains,
    directPublicIps: [{ ip: "198.51.100.40", vendor: "Example CDN", identified: true, proto: "UDP", egress: "DIRECT", isProxy: false, down: 4.1e8, up: 2e7, total: 4.3e8, conns: 12, country: "CN" }],
  };
}
