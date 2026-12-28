import { tr } from "../i18n/index.ts";

export interface SemanticTerm {
  label: string;
  technical?: string;
}

export function wanDisplayLabel(): string {
  return tr("宽带外网");
}

export function isNoiseRouterIface(name?: string, ip?: string): boolean {
  const n = (name || "").trim().toLowerCase();
  const addr = (ip || "").trim();
  if (n === "lo" || addr.startsWith("127.0.0.1")) return true;
  if (n.startsWith("veth") || (n.startsWith("br-") && n !== "br-lan")) return true;
  return false;
}

export function resolveRouterIface(name?: string): SemanticTerm {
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

export function resolveProxyMode(mode: string | undefined, online = true): string {
  if (!online) return tr("引擎离线");
  const m = (mode || "").trim().toLowerCase();
  if (m === "rule") return tr("智能分流");
  if (m === "global") return tr("全局代理");
  if (m === "direct") return tr("全量直连");
  return mode || tr("运行中");
}

export function resolveProxyGroup(name: string): string {
  const low = (name || "").trim().toLowerCase();
  if (low === "auto") return tr("常规自动");
  if (low === "ai") return tr("AI 专线");
  if (low === "ai-us") return tr("美国 AI");
  if (low === "bulk") return tr("大流量下载");
  if (low === "resi-relay") return tr("住宅中继");
  if (low === "global") return tr("全局默认");
  return name;
}

export function resolveEgressLane(id: string, fallback?: string): string {
  const low = (id || "").trim().toLowerCase();
  if (low === "direct") return tr("家宽直连");
  if (low === "proxy") return tr("常规代理出口");
  if (low === "residential") return tr("AI 住宅专线");
  return fallback || id;
}
