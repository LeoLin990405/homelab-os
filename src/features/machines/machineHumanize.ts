import { tr } from "../../i18n/index.ts";

const NOISE_PROCESSES = new Set([
  "sh",
  "ash",
  "bash",
  "zsh",
  "dash",
  "head",
  "tail",
  "sort",
  "awk",
  "gawk",
  "sed",
  "grep",
  "egrep",
  "ps",
  "top",
  "cut",
  "tr",
  "cat",
  "wc",
  "xargs",
  "sleep",
  "busybox",
  "uniq",
]);

export function isNoiseProcess(name: string): boolean {
  const clean = (name || "").trim().toLowerCase().replace(/^.*\//, "");
  return !clean || NOISE_PROCESSES.has(clean);
}

const SERVICE_NAME_ZH: Record<string, () => string> = {
  dropbear: () => tr("SSH 远程登录"),
  sshd: () => tr("SSH 远程登录"),
  ssh: () => tr("SSH 远程登录"),
  dnsmasq: () => tr("DNS 与局域网分址"),
  "sing-box": () => tr("智能分流引擎"),
  mihomo: () => tr("智能分流引擎"),
  clash: () => tr("智能分流引擎"),
  tailscale: () => tr("异地组网服务"),
  tailscaled: () => tr("异地组网服务"),
  firewall: () => tr("系统防火墙"),
  network: () => tr("网络接口管理"),
  uhttpd: () => tr("网页管理后台"),
  nginx: () => tr("网页反向代理"),
  caddy: () => tr("网页反向代理"),
  odhcpd: () => tr("IPv6 地址分配"),
  odhcp6c: () => tr("IPv6 宽带拨号"),
  udhcpc: () => tr("宽带自动取址"),
  cron: () => tr("定时计划任务"),
  crond: () => tr("定时计划任务"),
  sysntpd: () => tr("系统时钟同步"),
  ntpd: () => tr("系统时钟同步"),
  chronyd: () => tr("系统时钟同步"),
  miniupnpd: () => tr("UPnP 自动映射"),
  dockerd: () => tr("Docker 容器引擎"),
  containerd: () => tr("容器运行时"),
  ollama: () => tr("本地大模型引擎"),
  node_exporter: () => tr("硬件监控采集"),
  "homelab-agent": () => tr("Homelab 中枢服务"),
  "homelab-spoke": () => tr("Homelab 执行通道"),
  smbd: () => tr("局域网文件共享"),
  samba4: () => tr("局域网文件共享"),
  postgresql: () => tr("数据库服务"),
  postgres: () => tr("数据库服务"),
  k3s: () => tr("K3s 集群主控"),
  "k3s-agent": () => tr("K3s 集群节点"),
  haproxy: () => tr("流量转发代理"),
  socat: () => tr("端口转发工具"),
  quickstart: () => tr("系统引导向导"),
  adb: () => tr("安卓调试服务"),
  mosquitto: () => tr("物联网消息代理"),
  zigbee2mqtt: () => tr("Zigbee 智能家居网桥"),
  qdrant: () => tr("Qdrant 向量数据库"),
  lancedb: () => tr("LanceDB 检索服务"),
  crossdesk: () => tr("CrossDesk 远程桌面"),
  "ego-lite": () => tr("Ego-lite 浏览器分身"),
};

export function humanizeServiceOrProcess(raw: string): { label: string; technical?: string } {
  const trimmed = (raw || "").trim();
  const base = trimmed.toLowerCase().replace(/\.service$/i, "").replace(/\.exe$/i, "");
  if (SERVICE_NAME_ZH[base]) {
    return { label: SERVICE_NAME_ZH[base](), technical: trimmed };
  }
  if (base.includes("crossdesk")) return { label: tr("CrossDesk 远程桌面"), technical: trimmed };
  if (base.includes("tailscale")) return { label: tr("异地组网服务"), technical: trimmed };
  if (base.includes("lancedb")) return { label: tr("LanceDB 检索服务"), technical: trimmed };
  if (base.includes("qdrant")) return { label: tr("Qdrant 向量数据库"), technical: trimmed };
  if (base.includes("ollama")) return { label: tr("本地大模型引擎"), technical: trimmed };
  if (base.includes("ego")) return { label: tr("Ego-lite 浏览器分身"), technical: trimmed };
  return { label: trimmed };
}

export function isNoiseRouterIface(name?: string, ip?: string): boolean {
  const n = (name || "").trim().toLowerCase();
  const addr = (ip || "").trim();
  if (n === "lo" || addr.startsWith("127.0.0.1")) return true;
  if (n.startsWith("veth") || n.startsWith("br-") && n !== "br-lan") return true;
  return false;
}

export function humanizeRouterIface(name?: string): { label: string; technical?: string } {
  const raw = (name || "").trim();
  const low = raw.toLowerCase();
  if (low === "eth0" || low === "wan") return { label: tr("上级宽带口 (WAN)"), technical: raw };
  if (low === "br-lan" || low === "lan") return { label: tr("局域网桥接 (LAN)"), technical: raw };
  if (low === "singtun0" || low === "tun0" || low === "utun0") return { label: tr("智能分流虚拟口"), technical: raw };
  if (low === "tailscale0") return { label: tr("异地组网隧道"), technical: raw };
  if (low.startsWith("wlan") || low.includes("-ap")) return { label: tr("无线射频口"), technical: raw };
  if (low.startsWith("eth")) return { label: tr("有线网口 ({0})", raw), technical: raw };
  return { label: raw || "-" };
}

export function humanizeMountLabel(mount: string): string {
  const m = (mount || "").trim();
  if (m === "/") return tr("系统主盘");
  if (m === "/overlay") return tr("系统扩展存储");
  if (m === "/tmp") return tr("内存临时区");
  if (m === "/boot" || m === "/boot/efi") return tr("系统引导区");
  if (m === "/vol1") return tr("存储池主卷 (/vol1)");
  if (m === "/vol2") return tr("存储池副卷 (/vol2)");
  if (m === "/srv/matrix-3t") return tr("机械归档盘 (/srv/matrix-3t)");
  if (m.startsWith("/Volumes/")) return tr("外接卷 {0}", m.slice(9));
  return m;
}

export interface HumanMountRow {
  mount: string;
  label: string;
  usedGb: number;
  totalGb: number;
  usedPct: number;
}

export function dedupeHumanMounts(
  mounts: Array<{ mount: string; fs?: string; usedGb: number; totalGb: number; usedPct: number }>,
): HumanMountRow[] {
  const out: HumanMountRow[] = [];
  const seenSizeKey = new Set<string>();
  for (const m of mounts) {
    const fsLow = (m.fs || "").toLowerCase();
    // Skip tiny/ephemeral tmpfs RAM disks unless heavily filled (>25%)
    if ((m.mount === "/tmp" || fsLow === "tmpfs") && m.usedPct < 25) {
      continue;
    }
    // OpenWrt reports both `/` (overlayfs:/overlay) and `/overlay` (/dev/mmcblk*) with identical capacity; keep once as 系统主盘
    const sizeKey = `${m.totalGb.toFixed(1)}:${m.usedGb.toFixed(1)}`;
    if ((m.mount === "/" || m.mount === "/overlay") && seenSizeKey.has(sizeKey)) {
      continue;
    }
    if (m.mount === "/" || m.mount === "/overlay") {
      seenSizeKey.add(sizeKey);
    }
    out.push({
      mount: m.mount,
      label: m.mount === "/overlay" && !out.some((x) => x.mount === "/") ? tr("系统主盘") : humanizeMountLabel(m.mount),
      usedGb: m.usedGb,
      totalGb: m.totalGb,
      usedPct: m.usedPct,
    });
  }
  return out;
}

export function isNoiseCacheItem(c: { target: string; label?: string; sizeMb: number; note?: string }): boolean {
  const hay = `${c.target} ${c.label || ""} ${c.note || ""}`.toLowerCase();
  if (hay.includes("ramfs") || hay.includes("ephemeral") || hay.includes("read-only inventory")) {
    return true;
  }
  return c.sizeMb < 5;
}

export function humanizePortPurpose(port: number, process?: string): string {
  const byPort: Record<number, () => string> = {
    22: () => tr("SSH 远程登录"),
    53: () => tr("DNS 域名解析"),
    80: () => tr("网页管理后台 (HTTP)"),
    443: () => tr("网页管理后台 (HTTPS)"),
    445: () => tr("局域网文件共享 (SMB)"),
    2080: () => tr("智能分流入口"),
    3038: () => tr("系统引导服务"),
    4180: () => tr("Homelab 中枢接口"),
    5666: () => tr("飞牛 NAS 控制台"),
    5667: () => tr("飞牛 NAS 加密后台"),
    6333: () => tr("Qdrant 向量库"),
    7890: () => tr("代理转发入口"),
    7899: () => tr("AI 住宅专线入口"),
    8443: () => tr("Homelab 加密控制台"),
    8765: () => tr("LanceDB 检索接口"),
    9090: () => tr("分流核心控制口"),
    9100: () => tr("硬件监控指标"),
    11434: () => tr("Ollama 模型接口"),
    52888: () => tr("CrossDesk 远程桌面"),
  };
  if (byPort[port]) return byPort[port]();
  if (process) return humanizeServiceOrProcess(process).label;
  return tr("系统服务端口");
}
