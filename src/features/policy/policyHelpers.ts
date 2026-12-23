import { tr } from "../../i18n/index.ts";
import type { NetworkSnapshot } from "../../types/network";
import type { DevicePolicyRecord, ZoneFirewallRule } from "../../engine/policy6Api";
import { newDevicePolicy } from "../../components/v5/DevicePolicyEditor";

export type PolicySubTab = "zones" | "unified" | "device";

export interface PolicyNotice {
  tone: "ok" | "warn" | "err";
  text: string;
}

export interface DeviceEntry {
  client: NetworkSnapshot["clients"][number];
  mac: string;
  configured: boolean;
  policy: DevicePolicyRecord;
}

export const ZONES: Array<{ id: ZoneFirewallRule["srcZone"]; label: string; short: string; zh: string; sub: string }> = [
  { id: "internal", label: tr("Internal 内网"), short: "Internal", zh: tr("内网"), sub: "Mac / iPhone / TV" },
  { id: "iot", label: tr("IoT 物联网"), short: "IoT", zh: "IoT", sub: tr("米家 / 门锁 / 传感") },
  { id: "vpn", label: "VPN Tailscale", short: "VPN", zh: "VPN", sub: "100.64.0.0/10" },
  { id: "external", label: tr("External 外网"), short: "External", zh: tr("外网"), sub: tr("宽带 WAN") },
  { id: "gateway", label: tr("Gateway 主路由"), short: "GW", zh: tr("主路由"), sub: tr("网关本机服务") },
];

export function zoneShortZh(id: ZoneFirewallRule["srcZone"]): string {
  return ZONES.find((z) => z.id === id)?.zh ?? id;
}

export { displayProtoPort, displayZoneRuleName } from "./zoneRuleText";

export function zoneActionLabel(action: ZoneFirewallRule["action"]): string {
  if (action === "block") return tr("拦截");
  if (action === "limit") return tr("端口限制");
  return tr("允许");
}

export function zoneActionBadgeClass(action: ZoneFirewallRule["action"]): string {
  if (action === "block") return "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
  if (action === "limit") return "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]";
  return "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
}

export function zoneStatusBadgeClass(tone: "ok" | "warn" | "muted"): string {
  if (tone === "ok") return "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
  if (tone === "warn") return "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]";
  return "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]";
}

export function zoneStatusTone(rule: ZoneFirewallRule): "ok" | "warn" | "muted" {
  if (!rule.enabled) return rule.kernelEnforced ? "warn" : "muted";
  return rule.kernelEnforced === true ? "ok" : "warn";
}

export function summarizeCell(
  src: ZoneFirewallRule["srcZone"],
  dst: ZoneFirewallRule["dstZone"],
  rules: ZoneFirewallRule[],
): {
  tone: "diag" | "default" | "allow" | "limit" | "warn" | "block";
  title: string;
  sub: string;
  partial?: boolean;
  appliedCount?: number;
  activeCount?: number;
} {
  if (src === dst) return { tone: "diag", title: tr("同域互通"), sub: tr("默认放行") };
  const active = rules.filter((r) => r.srcZone === src && r.dstZone === dst && r.enabled);
  const applied = active.filter((r) => r.kernelEnforced);
  if (active.length && !applied.length) {
    return {
      tone: "warn",
      title: tr("未确认下发"),
      sub: tr("{0} 条已配置", active.length),
      appliedCount: 0,
      activeCount: active.length,
    };
  }
  const sub = tr("{0} / {1} 条已下发", applied.length, active.length);
  const partial = active.length > 0 && applied.length < active.length;
  const hasBlock = applied.some((r) => r.action === "block");
  const hasLimit = applied.some((r) => r.action === "limit");
  if (hasBlock) {
    return {
      tone: "block",
      title: tr("隔离拦截"),
      sub,
      partial,
      appliedCount: applied.length,
      activeCount: active.length,
    };
  }
  if (hasLimit) {
    return {
      tone: partial ? "warn" : "limit",
      title: tr("端口限制"),
      sub,
      partial,
      appliedCount: applied.length,
      activeCount: active.length,
    };
  }
  if (active.length > 0) {
    return {
      tone: partial ? "warn" : "allow",
      title: tr("允许通行"),
      sub,
      partial,
      appliedCount: applied.length,
      activeCount: active.length,
    };
  }
  if (src === "external") return { tone: "block", title: tr("默认拦截"), sub: tr("禁入站") };
  return { tone: "default", title: tr("允许通行"), sub: tr("默认策略") };
}

export function zoneState(rule: ZoneFirewallRule): string {
  if (!rule.enabled) return rule.kernelEnforced ? tr("停用待核实") : tr("已停用");
  return rule.kernelEnforced === true ? tr("已生效") : tr("待核实");
}

export function noticeClass(tone: PolicyNotice["tone"]): string {
  if (tone === "err") return "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
  if (tone === "warn") return "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]";
  return "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
}

export function buildDeviceEntries(
  clients: NetworkSnapshot["clients"],
  devPolicies: DevicePolicyRecord[],
): DeviceEntry[] {
  const byMac = new Map<string, DevicePolicyRecord>();
  for (const p of devPolicies) byMac.set(p.mac.toUpperCase(), p);
  const seen = new Set<string>();
  const items: DeviceEntry[] = clients
    .filter((c) => {
      if (!c.mac || seen.has(c.mac.toUpperCase())) return false;
      seen.add(c.mac.toUpperCase());
      return true;
    })
    .map((c) => {
      const mac = c.mac.toUpperCase();
      const existing = byMac.get(mac);
      return {
        client: c,
        mac,
        configured: Boolean(existing),
        policy: existing ?? newDevicePolicy(c),
      };
    });

  for (const p of devPolicies) {
    const mac = p.mac.toUpperCase();
    if (seen.has(mac)) continue;
    items.push({
      client: {
        id: `offline-${mac}`,
        name: p.name || mac,
        alias: p.name || mac,
        hostname: p.name || mac,
        ip: p.ip || tr("离线"),
        mac,
        vendor: "",
        model: "",
        kind: "generic",
        band: "wired",
        online: false,
        fixedIp: false,
        policy: "rule",
        rxMbps: 0,
        txMbps: 0,
        totalRxGb: 0,
        totalTxGb: 0,
        historyRx: [],
      } as unknown as NetworkSnapshot["clients"][number],
      mac,
      configured: true,
      policy: p,
    });
  }

  const isInfra = (c: NetworkSnapshot["clients"][number]) =>
    /mesh|router|gateway/i.test(`${c.kind} ${c.alias || ""} ${c.name} ${c.model || ""}`);
  items.sort(
    (a, b) =>
      Number(b.configured) - Number(a.configured) ||
      Number(isInfra(a.client)) - Number(isInfra(b.client)) ||
      Number(b.client.online) - Number(a.client.online) ||
      // Live data arrives in a changing order, so equal rows need a fixed one.
      (a.client.alias || a.client.name).localeCompare(b.client.alias || b.client.name, "zh-CN") ||
      a.mac.localeCompare(b.mac),
  );
  return items;
}
