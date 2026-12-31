import { tr } from "../i18n/index.ts";
import type { SemanticTerm } from "./network.ts";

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

const SERVICE_GLOSSARY: Record<string, () => string> = {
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
  python: () => tr("Python 计算进程"),
  python3: () => tr("Python 计算进程"),
  pytest: () => tr("Python 自动测试"),
  uv: () => tr("Python 环境工具"),
  rustc: () => tr("Rust 编译器"),
  cargo: () => tr("Rust 构建工具"),
  go: () => tr("Go 编译器"),
  node: () => tr("Node.js 运行时"),
  vite: () => tr("前端构建工具"),
  tsc: () => tr("TypeScript 编译"),
  ffmpeg: () => tr("音视频转码任务"),
  claude: () => tr("AI 编程代理"),
  codex: () => tr("AI 编程代理"),
  gcc: () => tr("C/C++ 编译器"),
  "g++": () => tr("C/C++ 编译器"),
  clang: () => tr("C/C++ 编译器"),
  cmake: () => tr("项目构建工具"),
  make: () => tr("项目构建工具"),
  llama: () => tr("本地模型推理"),
  "llama-server": () => tr("llama.cpp 模型推理"),
  "llama-omni-server": () => tr("MiniCPM-o 多模态模型"),
  "omlx-server": () => tr("oMLX 本地模型服务"),
  mlx: () => tr("Apple 芯片模型推理"),
  windowserver: () => tr("macOS 窗口合成器"),
  mds_stores: () => tr("Spotlight 索引服务"),
  mds: () => tr("Spotlight 索引服务"),
  language_server: () => tr("AI 语言分析引擎"),
  codexbar: () => tr("CodexBar 额度监控"),
  opencode: () => tr("OpenCode 编程代理"),
  antigravity: () => tr("Antigravity 工作台"),
  "com.apple.virtualization.virtualmachine": () => tr("OrbStack / 虚拟化容器"),
};

export function resolveServiceOrProcess(raw: string, cmd?: string): SemanticTerm {
  const trimmed = (raw || "").trim();
  const cmdLow = (cmd || "").trim().toLowerCase();
  const base = trimmed.toLowerCase().replace(/\.service$/i, "").replace(/\.exe$/i, "");

  // Command-line aware identification for Python/runtime wrappers & AI services
  if (cmdLow) {
    if (cmdLow.includes("omlx-server") || cmdLow.includes("omlx")) {
      return { label: tr("oMLX 本地模型服务"), technical: "omlx-server" };
    }
    if (cmdLow.includes("llama-omni-server") || cmdLow.includes("minicpm-o")) {
      return { label: tr("MiniCPM-o 多模态模型"), technical: "llama-omni-server" };
    }
    if (cmdLow.includes("llama-server")) {
      return { label: tr("llama.cpp 模型推理"), technical: "llama-server" };
    }
    if (cmdLow.includes("blurt") && cmdLow.includes("transcribe.py")) {
      return { label: tr("Blurt 语音听写"), technical: "transcribe.py" };
    }
    if (cmdLow.includes("blurt") && cmdLow.includes("polish.py")) {
      return { label: tr("Blurt 文本润色"), technical: "polish.py" };
    }
    if (cmdLow.includes("memfw")) {
      return { label: tr("memfw 长期记忆服务"), technical: "memfw" };
    }
    if (cmdLow.includes("ocr") && (cmdLow.includes("mcp") || cmdLow.includes("paddle") || cmdLow.includes("glm"))) {
      return { label: tr("OCR 文档识别服务"), technical: "ocr-mcp" };
    }
    if (cmdLow.includes("com.apple.virtualization.virtualmachine")) {
      return { label: tr("OrbStack / 虚拟化容器"), technical: "VirtualMachine" };
    }
  }

  if (SERVICE_GLOSSARY[base]) {
    const tech = base === "com.apple.virtualization.virtualmachine" ? "VirtualMachine" : trimmed;
    return { label: SERVICE_GLOSSARY[base](), technical: tech };
  }
  if (base.includes("omlx")) return { label: tr("oMLX 本地模型服务"), technical: trimmed };
  if (base.includes("llama-omni")) return { label: tr("MiniCPM-o 多模态模型"), technical: trimmed };
  if (base.includes("virtualization") || base.includes("virtua")) {
    return { label: tr("OrbStack / 虚拟化容器"), technical: "VirtualMachine" };
  }
  if (base.includes("antigravity help")) return { label: tr("Antigravity 渲染进程"), technical: "Helper" };
  if (base.includes("claude helper")) return { label: tr("Claude 渲染进程"), technical: "Helper" };
  if (base.includes("google chrome helper")) return { label: tr("Chrome 标签页进程"), technical: "Helper" };
  if (base.includes("language_server")) return { label: tr("AI 语言分析引擎"), technical: trimmed };
  if (base.includes("crossdesk")) return { label: tr("CrossDesk 远程桌面"), technical: trimmed };
  if (base.includes("tailscale")) return { label: tr("异地组网服务"), technical: trimmed };
  if (base.includes("lancedb")) return { label: tr("LanceDB 检索服务"), technical: trimmed };
  if (base.includes("qdrant")) return { label: tr("Qdrant 向量数据库"), technical: trimmed };
  if (base.includes("ollama")) return { label: tr("本地大模型引擎"), technical: trimmed };
  if (base.includes("ego")) return { label: tr("Ego-lite 浏览器分身"), technical: trimmed };
  if (/^python3?(\.\d+)*$/.test(base)) return { label: tr("Python 计算进程"), technical: trimmed };
  if (base.startsWith("go1.")) return { label: tr("Go 编译器"), technical: trimmed };
  return { label: trimmed };
}

export function resolveMountLabel(mount: string): string {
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
    if ((m.mount === "/tmp" || fsLow === "tmpfs") && m.usedPct < 25) {
      continue;
    }
    const sizeKey = `${m.totalGb.toFixed(1)}:${m.usedGb.toFixed(1)}`;
    if ((m.mount === "/" || m.mount === "/overlay") && seenSizeKey.has(sizeKey)) {
      continue;
    }
    if (m.mount === "/" || m.mount === "/overlay") {
      seenSizeKey.add(sizeKey);
    }
    out.push({
      mount: m.mount,
      label: m.mount === "/overlay" && !out.some((x) => x.mount === "/") ? tr("系统主盘") : resolveMountLabel(m.mount),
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

export function resolvePortPurpose(port: number, process?: string): string {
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
  if (process) return resolveServiceOrProcess(process).label;
  return tr("系统服务端口");
}

export function resolveThermalDriver(driver?: string): string {
  const d = (driver || "").trim().toLowerCase();
  if (!d) return "";
  if (d === "macos-smc") return tr("苹果本机温控");
  if (d === "macos-smc-ssh") return tr("苹果远程温控");
  if (d === "linux-sysfs" || d === "linux-sysfs-ssh") return tr("Linux 硬件传感");
  if (d === "router-sysfs" || d === "router-sysfs-ssh") return tr("路由器温度传感");
  if (d.startsWith("windows")) return tr("Windows 硬件传感");
  if (d.includes("ipmi") || d.includes("ilo")) return tr("服务器带外传感");
  return driver!.trim();
}

export function resolveThermalPolicy(policy?: string): string {
  const p = (policy || "").trim().toLowerCase();
  if (!p) return "";
  if (p === "server_balanced" || p === "balanced") return tr("均衡散热策略");
  if (p === "quiet" || p === "silent") return tr("静音温控策略");
  if (p === "performance" || p === "full" || p === "turbo") return tr("强冷散热策略");
  if (p === "low_power" || p === "sleep" || p === "eco") return tr("节能温控策略");
  return policy!.trim();
}

export function resolveThermalGuardStatus(opts: {
  hardGuard?: string;
  isHot?: boolean;
  isStandby?: boolean;
  hasReading?: boolean;
}): { label: string; toneCls: string } {
  if (opts.isStandby && !opts.hasReading) {
    return { label: tr("按需休眠"), toneCls: "text-[var(--u5-ink-3)]" };
  }
  if (!opts.hasReading) {
    return { label: tr("暂未采集"), toneCls: "text-[var(--u5-ink-3)]" };
  }
  const g = (opts.hardGuard || "").trim().toLowerCase();
  if (g && g !== "clear" && g !== "ok" && g !== "normal") {
    return { label: tr("过热保护"), toneCls: "text-[var(--u5-bad)]" };
  }
  if (opts.isHot) {
    return { label: tr("温度偏高"), toneCls: "text-[var(--u5-warn)]" };
  }
  return { label: tr("正常"), toneCls: "text-[var(--u5-ok)]" };
}

export function resolveOpsDetailText(detail?: string): string {
  const raw = (detail || "").trim();
  if (!raw) return "";
  const low = raw.toLowerCase();
  if (raw.includes("DUP!")) return tr("检测到重复远程桌面实例");
  if (low.includes("timeout") || low.includes("unreachable") || low.includes("refused")) {
    return tr("主机当前不可达或连接超时");
  }
  if (low.includes("locked")) return tr("桌面处于锁屏状态");
  if (low.includes("standby") || low.includes("sleep")) return tr("设备处于休眠节能状态");

  // Parse structured tri-layer probe summaries like:
  // "local · UP (52888=OPEN) · RUN/CLI"
  // "OK (219ms) · UP (bin=2,xvfb=1) · N/A (Linux)"
  // "OK (249ms, load=0.79) · N/A (SSH-only) · N/A (SSH-only)"
  if (raw.includes("·")) {
    const parts: string[] = [];
    const msMatch = raw.match(/(\d+)\s*ms/i);
    if (low.startsWith("local")) {
      parts.push(tr("本机直连"));
    } else if (msMatch) {
      parts.push(tr("响应 {0} 毫秒", msMatch[1]));
    }
    if (low.includes("ssh-only")) {
      parts.push(tr("纯命令行路由模式"));
    } else if (low.includes("xvfb")) {
      parts.push(tr("虚拟桌面服务就绪"));
    } else if (low.includes("52888=open")) {
      parts.push(tr("桌面端口开放"));
    }
    if (low.includes("run/cli")) {
      parts.push(tr("浏览器运行中"));
    } else if (low.includes("idle/cli")) {
      parts.push(tr("浏览器待命"));
    }
    if (parts.length > 0) return parts.join(" · ");
  }
  return raw;
}

export function resolveStorageRoleLabel(role: string): string {
  const r = (role || "").trim().toLowerCase();
  if (r === "hot") return tr("热数据");
  if (r === "ai-retrieval") return tr("AI 向量检索");
  if (r === "memfw") return tr("长期记忆库");
  if (r === "qmd") return tr("统一知识库");
  if (r === "hot-file") return tr("高频归档");
  if (r === "bulk-file") return tr("大文件仓");
  if (r === "cold-file") return tr("冷备归档");
  if (r === "readonly") return tr("只读归档");
  if (r === "vector") return tr("向量检索");
  if (r === "rag") return tr("知识检索");
  if (r === "memory") return tr("记忆存储");
  if (r === "warm") return tr("温数据");
  if (r === "archive") return tr("归档备份");
  if (r === "cold") return tr("冷备归档");
  if (r === "pdf-archive") return tr("PDF 原件仓");
  if (r === "cold-pdf") return tr("PDF 冷备溢出");
  if (r === "notes" || r === "obsidian") return tr("Markdown 笔记");
  if (r === "warm-file") return tr("温归档");
  if (r === "scratch" || r === "temp" || r === "disposable") return tr("临时暂存");
  if (r === "arm-test") return tr("ARM 飞牛测试");
  if (r === "entry-storage") return tr("入门存储");
  if (r === "local") return tr("本机工作区");
  if (r === "media") return tr("影音媒体");
  return role;
}

export type DiskPurposeKey = "ai-flash" | "nas-archive" | "workstation" | "compute" | "gateway";

export function resolveDiskPurpose(opts: {
  hostId: string;
  group?: string;
  tags?: string[];
  isGateway?: boolean;
}): { key: DiskPurposeKey; label: string } {
  if (opts.isGateway) return { key: "gateway", label: tr("主路由与网关") };
  const id = (opts.hostId || "").toLowerCase();
  const grp = (opts.group || "").toLowerCase();
  const tags = (opts.tags ?? []).map((t) => t.toLowerCase());
  if (id === "flash" || tags.includes("all-flash")) {
    return { key: "ai-flash", label: tr("全闪与 AI 检索") };
  }
  if (tags.includes("nas") || grp.includes("nas") || id === "ha500" || id === "gen8" || id === "q2c") {
    return { key: "nas-archive", label: tr("NAS 温冷存储") };
  }
  if (tags.includes("k3s") || grp.includes("k3s") || id.startsWith("leo-")) {
    return { key: "compute", label: tr("计算集群节点") };
  }
  if (tags.includes("router") || grp.includes("路由")) {
    return { key: "gateway", label: tr("主路由与网关") };
  }
  return { key: "workstation", label: tr("桌面与工作站") };
}

export function resolveDiskHealthLabel(health?: string, sleeping?: boolean): { label: string; toneCls: string } {
  const h = (health || "").trim().toUpperCase();
  if (h === "PASSED" || h === "OK" || h === "HEALTHY") {
    return { label: tr("健康"), toneCls: "text-[var(--u5-ok)]" };
  }
  if (h === "FAILED" || h === "BAD" || h === "WARN" || h === "WARNING") {
    return { label: tr("健康告警"), toneCls: "text-[var(--u5-bad)]" };
  }
  if (sleeping) {
    return { label: tr("休眠免检"), toneCls: "text-[var(--u5-ink-3)]" };
  }
  return { label: tr("未读取"), toneCls: "text-[var(--u5-ink-3)]" };
}

export function formatPowerOnHours(hours?: number): string {
  if (typeof hours !== "number" || hours <= 0) return "";
  if (hours < 48) return tr("通电 {0} 小时", Math.round(hours));
  const days = Math.round(hours / 24);
  if (days < 365) return tr("通电 {0} 天", days);
  const years = (days / 365).toFixed(1);
  return tr("通电 {0} 年", years);
}
