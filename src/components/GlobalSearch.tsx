import { tr } from "../i18n/index.ts";
import { CloseButton } from "./ui/Primitives";
import { notify } from "./ui/RadixPrimitives";
import React, {
  useCallback,
  useDeferredValue,
  useEffect,
  useMemo,
  useState,
} from "react";
import { Dialog as RadixDialog } from "radix-ui";
import { Command } from "cmdk";
import {
  IconArrowUpRight,
  IconClock,
  IconContainer,
  IconCpu,
  IconHome,
  IconSpeed,
  IconGlobe,
  IconHardDrive,
  IconLaptop,
  IconLayers,
  IconNetwork,
  IconRadio,
  IconSearch,
  IconSettings,
  IconShieldCheck,
  IconSliders,
  IconTimeMachine,
  IconTopology,
  IconTrash,
  IconX,
  type UIIconProps,
} from "./v5/KubaiIcons";
import { DeviceIcon } from "./DeviceIcon";
import { StructuredResultView } from "./v5/StructuredResultView";
import { runControlPlaneAction } from "../engine/api/controlPlaneApi";
import { safeLocalGet, safeLocalRemove, safeLocalSet } from "../lib/storage";
import { telemetryStore } from "../store/telemetryStore";
import type { ClientDevice, DeviceKind, NetworkSnapshot } from "../types/network";
import type { V5Module } from "./v5/UniFiShell";

/** Where a result leads. App owns navigation; search only names the place. */
export type SearchTarget =
  | { kind: "page"; module: V5Module; tab?: string }
  | { kind: "device"; clientId: string }
  | { kind: "machine"; machineId: string };

export interface SearchItem {
  id: string;
  label: string;
  sub?: string;
  group: string;
  text: string;
  target: SearchTarget;
  online?: boolean;
  kind?: DeviceKind;
}

export interface SearchHistoryEntry {
  id: string;
  label: string;
  group: string;
  target: SearchTarget;
}

const SEARCH_HISTORY_KEY = "hl-search-history-v1";
const MAX_HISTORY_ITEMS = 8;

const page = (
  id: string,
  label: string,
  target: Omit<Extract<SearchTarget, { kind: "page" }>, "kind">,
  extra = "",
): SearchItem => ({
  id: "page:" + id,
  label,
  group: tr("页面"),
  text: (label + " " + extra).toLowerCase(),
  target: { kind: "page", ...target },
});

// Pages and settings, named as they appear in the navigation.
const PAGES: SearchItem[] = [
  page("dashboard", tr("网络概览"), { module: "overview" }, tr("network dashboard 概览 首页")),
  page("local", tr("本机状态"), { module: "local" }, tr("local m5 macbook 本机 进程 端口 服务 电池 温控")),
  page("portal", tr("系统工作台"), { module: "portal" }, tr("portal web 网页 飞牛 fnos luci gatus 工作台 内嵌 切换")),
  page("egress", tr("出口与 VPS"), { module: "egress" }, tr("egress coffee ip webrtc dns ping claude vps 住宅 专线 分流 纯净度")),
  page("machines", tr("机器矩阵"), { module: "machines" }, tr("machines fleet 节点 机队 mac linux nas vps wol 唤醒")),
  page("memory", tr("记忆工作台"), { module: "memory", tab: "candidates" }, tr("memfw memory 记忆 候选 审阅 采纳 知识 向量 dream")),
  page("ai", tr("AI 控制面"), { module: "ai" }, tr("ai mcp spoke actionbus 审计 白名单")),
  page("topology", tr("拓扑与户型"), { module: "topology", tab: "flow" }, tr("topology 拓扑 户型图 热力图")),
  page("clients", tr("在线终端"), { module: "clients", tab: "list" }, tr("clients 设备 终端")),
  page("hardware", tr("端口与硬件"), { module: "hardware", tab: "ports" }, tr("hardware 网口 机箱 风扇 wan 事件 重拨")),
  page("radio", tr("射频遥测"), { module: "hardware", tab: "radio" }, tr("wi-fi wifi 信道 蓝牙 中枢 bluetooth")),
  page("timeline", tr("时光机"), { module: "timeline" }, tr("timeline 时间机器 时间线 连接日志 上线 离线 漫游 事件 审计")),
  page("dhcp", tr("DHCP 地址池"), { module: "settings", tab: "lan" }, tr("dhcp 固定 ip 台账 租约")),
  page("proxy", tr("代理分流"), { module: "proxy", tab: "overview" }, tr("proxy 代理总览 流量分析 区域")),
  page("proxies", tr("策略与节点"), { module: "proxy", tab: "policy" }, tr("proxies 节点 策略组 延迟 us-core")),
  page("domains", tr("域名排行"), { module: "proxy", tab: "policy" }, tr("domains 域名 asn")),
  page("rules", tr("分流规则"), { module: "proxy", tab: "policy" }, tr("rules 规则 rule provider")),
  page("flows", tr("实时连接"), { module: "proxy", tab: "flows" }, tr("flows 流表 连接 dns")),
  page("policy", tr("安全与策略"), { module: "policy", tab: "zones" }, tr("policy 防火墙 限速 排期 管控")),
  page("speed", tr("网络测速"), { module: "speed" }, tr("speed 测速 内网 外网 代理")),
  page("docker", tr("容器服务"), { module: "docker" }, tr("docker 容器")),
  page("disks", tr("磁盘与存储"), { module: "drive", tab: "usage" }, tr("drive 硬盘 磁盘 存储")),
  page("files", tr("文件浏览"), { module: "drive", tab: "files" }, tr("drive files 文件 共享")),
  page("mounts", tr("挂载状态"), { module: "drive", tab: "usage" }, tr("drive mount 挂载")),
  page("settings-plugins", tr("系统设置与服务"), { module: "settings" }, tr("settings 设置 服务 重启 通知 webhook telegram 暴露 端口转发 upnp sqm")),
  page("settings-remote", tr("远程与 HTTPS"), { module: "settings", tab: "vpn" }, tr("settings 设置 远程 https tailscale")),
  page("settings-console", tr("外观与关于"), { module: "settings", tab: "system" }, tr("settings 设置 主题 外观 版本")),
];

interface QuickModule {
  id: string;
  label: string;
  icon: React.ComponentType<UIIconProps>;
  target: SearchTarget;
}

const QUICK_MODULES: QuickModule[] = [
  { id: "page:dashboard", label: tr("网络概览"), icon: IconHome, target: { kind: "page", module: "overview" } },
  { id: "page:egress", label: tr("出口与 VPS"), icon: IconGlobe, target: { kind: "page", module: "egress" } },
  { id: "page:machines", label: tr("机器矩阵"), icon: IconCpu, target: { kind: "page", module: "machines" } },
  { id: "page:memory", label: tr("记忆工作台"), icon: IconLayers, target: { kind: "page", module: "memory", tab: "candidates" } },
  { id: "page:ai", label: tr("AI 控制面"), icon: IconShieldCheck, target: { kind: "page", module: "ai" } },
  { id: "page:topology", label: tr("拓扑与户型"), icon: IconTopology, target: { kind: "page", module: "topology", tab: "flow" } },
  { id: "page:clients", label: tr("在线终端"), icon: IconLaptop, target: { kind: "page", module: "clients", tab: "list" } },
  { id: "page:hardware", label: tr("端口与硬件"), icon: IconCpu, target: { kind: "page", module: "hardware", tab: "ports" } },
  { id: "page:radio", label: tr("射频遥测"), icon: IconRadio, target: { kind: "page", module: "hardware", tab: "radio" } },
  { id: "page:timeline", label: tr("时光机"), icon: IconTimeMachine, target: { kind: "page", module: "timeline" } },
  { id: "page:proxy", label: tr("代理分流"), icon: IconGlobe, target: { kind: "page", module: "proxy", tab: "overview" } },
  { id: "page:proxies", label: tr("策略与节点"), icon: IconSliders, target: { kind: "page", module: "proxy", tab: "policy" } },
  { id: "page:policy", label: tr("安全与策略"), icon: IconShieldCheck, target: { kind: "page", module: "policy", tab: "zones" } },
  { id: "page:speed", label: tr("网络测速"), icon: IconSpeed, target: { kind: "page", module: "speed" } },
  { id: "page:docker", label: tr("容器服务"), icon: IconContainer, target: { kind: "page", module: "docker" } },
  { id: "page:files", label: tr("共享存储"), icon: IconHardDrive, target: { kind: "page", module: "drive" } },
  { id: "page:settings-plugins", label: tr("系统设置"), icon: IconSettings, target: { kind: "page", module: "settings" } },
];

// Entries saved before settings and storage sections had their own address.
function upgradeHistoryEntry(entry: SearchHistoryEntry): SearchHistoryEntry {
  if (!("store" in entry.target) && entry.id !== "page:dhcp") return entry;
  const current = PAGES.find((p) => p.id === entry.id);
  return current ? { ...entry, target: current.target } : entry;
}

export function readSearchHistory(): SearchHistoryEntry[] {
  const raw = safeLocalGet(SEARCH_HISTORY_KEY);
  if (!raw) return [];
  try {
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed
      .filter(
        (x): x is SearchHistoryEntry =>
          x &&
          typeof x === "object" &&
          typeof x.id === "string" &&
          typeof x.label === "string" &&
          typeof x.group === "string" &&
          x.target &&
          typeof x.target === "object",
      )
      .map(upgradeHistoryEntry)
      .slice(0, MAX_HISTORY_ITEMS);
  } catch (err) {
    console.warn("[search] invalid history JSON:", err);
    return [];
  }
}

export function pushSearchHistory(entry: SearchHistoryEntry): SearchHistoryEntry[] {
  const prev = readSearchHistory().filter((x) => x.id !== entry.id);
  const next = [entry, ...prev].slice(0, MAX_HISTORY_ITEMS);
  safeLocalSet(SEARCH_HISTORY_KEY, JSON.stringify(next));
  return next;
}

export function clearSearchHistory(): void {
  safeLocalRemove(SEARCH_HISTORY_KEY);
}

function buildSearchIndex(
  clients: NetworkSnapshot["clients"],
  ports: NetworkSnapshot["ports"],
  proxyGroups: NetworkSnapshot["proxyGroups"],
  docker: NetworkSnapshot["docker"],
  storage: NetworkSnapshot["storage"],
  fleetNodes?: NetworkSnapshot["fleetNodes"],
  spoke?: NetworkSnapshot["spoke"],
): SearchItem[] {
  const items: SearchItem[] = [...PAGES];
  const toHardware: SearchTarget = { kind: "page", module: "hardware", tab: "ports" };
  for (const c of clients) {
    const name = c.alias || c.name;
    items.push({
      id: "device:" + c.id,
      label: name,
      sub: [c.model && c.model !== name ? c.model : "", c.ip].filter(Boolean).join(" "),
      group: tr("设备"),
      online: c.online,
      kind: c.kind,
      text: [c.alias, c.name, c.hostname, c.model, c.ip, c.mac].filter(Boolean).join(" ").toLowerCase(),
      target: { kind: "device", clientId: c.id },
    });
  }
  for (const p of ports) {
    items.push({
      id: "port:" + p.id,
      label: p.id.toUpperCase(),
      sub: [p.role, p.connectedTo].filter(Boolean).join(" "),
      group: tr("网口"),
      text: [p.id, p.label, p.role, p.connectedTo].join(" ").toLowerCase(),
      target: toHardware,
    });
  }
  const toProxies: SearchTarget = { kind: "page", module: "proxy", tab: "policy" };
  const nodes = new Set<string>();
  for (const g of proxyGroups) {
    items.push({ id: "group:" + g.id, label: g.name, sub: g.selected, group: tr("策略组"), text: g.name.toLowerCase(), target: toProxies });
    for (const option of g.options) nodes.add(option);
  }
  for (const node of nodes) {
    if (proxyGroups.some((g) => g.name === node)) continue;
    items.push({ id: "node:" + node, label: node, group: tr("节点"), text: node.toLowerCase(), target: toProxies });
  }
  for (const d of docker) {
    items.push({
      id: "docker:" + d.id,
      label: d.name,
      sub: d.image,
      group: tr("容器"),
      text: [d.name, d.image, d.stack].join(" ").toLowerCase(),
      target: { kind: "page", module: "docker" },
    });
  }
  for (const d of storage) {
    items.push({
      id: "disk:" + d.id,
      label: d.name,
      sub: d.mountPoint,
      group: tr("磁盘"),
      text: [d.name, d.model, d.mountPoint].join(" ").toLowerCase(),
      target: { kind: "page", module: "drive", tab: "usage" },
    });
  }
  for (const n of fleetNodes ?? []) {
    items.push({
      id: "fleet:" + n.id,
      label: n.name,
      sub: [n.group, n.host].filter(Boolean).join(" "),
      group: tr("机队节点"),
      online: n.online,
      text: [n.id, n.name, n.role, n.group, n.host, ...(n.tags ?? [])].filter(Boolean).join(" ").toLowerCase(),
      target: { kind: "machine", machineId: n.id },
    });
  }
  for (const svc of spoke?.k3s?.devUrls ?? []) {
    items.push({
      id: "k3s-url:" + svc.name,
      label: svc.name,
      sub: svc.url,
      group: tr("云栈服务"),
      text: [svc.name, svc.url].join(" ").toLowerCase(),
      target: { kind: "page", module: "docker" },
    });
  }
  return items;
}

/** Everything searchable, built only from data already in memory. */
export function searchIndex(snap: NetworkSnapshot): SearchItem[] {
  return buildSearchIndex(snap.clients, snap.ports, snap.proxyGroups, snap.docker, snap.storage, snap.fleetNodes, snap.spoke);
}

export function searchItems(items: SearchItem[], query: string, limit = 40): SearchItem[] {
  const q = query.trim().toLowerCase();
  if (!q) return items.filter((item) => item.group === tr("页面")).slice(0, limit);
  const terms = q.split(/\s+/);
  const scored: Array<{ item: SearchItem; score: number }> = [];
  for (const item of items) {
    if (!terms.every((term) => item.text.includes(term) || item.label.toLowerCase().includes(term))) continue;
    const label = item.label.toLowerCase();
    scored.push({ item, score: label === q ? 0 : label.startsWith(q) ? 1 : label.includes(q) ? 2 : 3 });
  }
  return scored
    .sort((a, b) => a.score - b.score)
    .slice(0, limit)
    .map((s) => s.item);
}

function groupIcon(group: string): React.ComponentType<UIIconProps> {
  switch (group) {
    case tr("设备"):
      return IconLaptop;
    case tr("网口"):
      return IconNetwork;
    case tr("策略组"):
      return IconSliders;
    case tr("节点"):
      return IconGlobe;
    case tr("容器"):
      return IconContainer;
    case tr("磁盘"):
      return IconHardDrive;
    case tr("机队节点"):
      return IconCpu;
    case tr("云栈服务"):
      return IconGlobe;
    default:
      return IconHome;
  }
}

const isTyping = (el: EventTarget | null) =>
  el instanceof HTMLElement && (el.isContentEditable || /^(INPUT|TEXTAREA|SELECT)$/.test(el.tagName));

export function GlobalSearch({
  snap,
  onGo,
  headless = false,
}: {
  snap?: NetworkSnapshot;
  onGo: (target: SearchTarget) => void;
  headless?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const close = useCallback(() => setOpen(false), []);
  useEffect(() => {
    const onKey = (e: globalThis.KeyboardEvent) => {
      if (e.isComposing) return;
      if (e.metaKey !== e.ctrlKey && !e.shiftKey && !e.altKey && e.key.toLowerCase() === "k" && (!isTyping(e.target) || (e.target as HTMLElement).closest(".global-search"))) {
        e.preventDefault();
        setOpen((v) => !v);
      } else if (e.key === "/" && !e.metaKey && !e.ctrlKey && !e.altKey && !isTyping(e.target) && !document.querySelector("dialog[open]")) {
        e.preventDefault();
        setOpen(true);
      }
    };
    const onOpenEvent = () => setOpen(true);
    window.addEventListener("keydown", onKey);
    window.addEventListener("homelab:open-search", onOpenEvent);
    return () => {
      window.removeEventListener("keydown", onKey);
      window.removeEventListener("homelab:open-search", onOpenEvent);
    };
  }, []);
  return (
    <>
      {!headless && (
        <button
          type="button"
          onClick={() => setOpen(true)}
          aria-label={tr("搜索")}
          title={tr("搜索 (⌘K / /)")}
          aria-haspopup="dialog"
          className="flex h-11 w-9 items-center justify-center rounded-full text-[var(--u5-ink-2)] transition-colors hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)] md:size-8"
        >
          <IconSearch size={15} />
        </button>
      )}
      {open && (
        <SearchLayer
          open={open}
          snap={snap}
          onClose={close}
          onGo={(target) => {
            close();
            onGo(target);
          }}
        />
      )}
    </>
  );
}

/** A device looked up before keeps its own picture in the history. */
function historyDevice(entry: SearchHistoryEntry) {
  if (entry.target.kind !== "device") return null;
  const { clientId } = entry.target;
  const kind = telemetryStore.getSnapshot().clients.find((c) => c.id === clientId)?.kind;
  return <DeviceIcon kind={kind} name={entry.label} size={20} />;
}

const QUICK_COMMANDS: Array<{ id: string; label: string; action: string; args?: Record<string, unknown> }> = [
  { id: "cmd:tri", label: tr("全网三层体检"), action: "ops.tri_layer_status" },
  { id: "cmd:know", label: tr("复核知识库与记忆"), action: "knowledge.status" },
  { id: "cmd:k3s", label: tr("K3s 告警事件"), action: "compute.k3s_events", args: { warningsOnly: true } },
  { id: "cmd:velero", label: tr("复核 Velero 备份"), action: "compute.velero_status" },
  { id: "cmd:ego", label: tr("跨机浏览器路由"), action: "ops.ego_route" },
];

function SearchEmptyPanel({
  recentItems,
  activeDevices,
  busyCmd,
  cmdResult,
  onRunCommand,
  onClearCmdResult,
  onClearHistory,
  onSelect,
}: {
  recentItems: SearchHistoryEntry[];
  activeDevices: ClientDevice[];
  busyCmd: string | null;
  cmdResult: { title: string; data: unknown } | null;
  onRunCommand: (cmd: (typeof QUICK_COMMANDS)[number]) => void;
  onClearCmdResult: () => void;
  onClearHistory: () => void;
  onSelect: (entry: SearchHistoryEntry) => void;
}) {
  return (
    <div className="flex flex-col gap-5">
      <div>
        <div className="mb-2.5 text-[length:var(--u5-fs-sm)] font-semibold tracking-wide text-[var(--u5-ink-3)]">
          {tr("一键智能运维指令")}
        </div>
        <div className="flex flex-wrap gap-2">
          {QUICK_COMMANDS.map((cmd) => (
            <button
              key={cmd.id}
              type="button"
              disabled={busyCmd !== null}
              onClick={() => onRunCommand(cmd)}
              className="u5-btn u5-btn-secondary disabled:opacity-50"
            >
              <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--u5-blue)]" />
              <span>{busyCmd === cmd.id ? tr("执行中…") : cmd.label}</span>
            </button>
          ))}
        </div>
        {cmdResult && (
          <div className="mt-3">
            <StructuredResultView title={cmdResult.title} data={cmdResult.data} onClose={onClearCmdResult} />
          </div>
        )}
      </div>
      {recentItems.length > 0 && (
        <div>
          <div className="mb-2.5 flex items-center justify-between">
            <span className="text-[length:var(--u5-fs-sm)] font-semibold tracking-wide text-[var(--u5-ink-3)]">{tr("最近搜索")}</span>
            <button
              type="button"
              onClick={onClearHistory}
              className="u5-btn u5-btn-ghost"
            >
              <IconTrash size={11} />
              <span>{tr("清空")}</span>
            </button>
          </div>
          <div className="flex flex-wrap gap-2">
            {recentItems.map((entry) => (
              <button
                key={entry.id}
                type="button"
                onClick={() => onSelect(entry)}
                className="u5-btn u5-btn-secondary max-w-full"
              >
                {historyDevice(entry) ?? <IconClock size={12} className="shrink-0 text-[var(--u5-ink-3)]" />}
                <span className="truncate">{entry.label}</span>
              </button>
            ))}
          </div>
        </div>
      )}

      <div>
        <div className="mb-2.5 text-[length:var(--u5-fs-sm)] font-semibold tracking-wide text-[var(--u5-ink-3)]">{tr("常用模块")}</div>
        <div className="flex flex-wrap gap-2">
          {QUICK_MODULES.map((mod) => {
            const Icon = mod.icon;
            return (
              <button
                key={mod.id}
                type="button"
                onClick={() =>
                  onSelect({
                    id: mod.id,
                    label: mod.label,
                    group: tr("页面"),
                    target: mod.target,
                  })
                }
                className="u5-btn u5-btn-secondary"
              >
                <Icon size={13.5} className="shrink-0 opacity-75" />
                <span>{mod.label}</span>
              </button>
            );
          })}
        </div>
      </div>

      {activeDevices.length > 0 && (
        <div>
          <div className="mb-2.5 text-[length:var(--u5-fs-sm)] font-semibold tracking-wide text-[var(--u5-ink-3)]">{tr("活跃终端")}</div>
          <div className="flex flex-wrap gap-2">
            {activeDevices.map((c) => {
              const label = c.alias || c.name;
              return (
                <button
                  key={c.id}
                  type="button"
                  onClick={() =>
                    onSelect({
                      id: "device:" + c.id,
                      label,
                      group: tr("设备"),
                      target: { kind: "device", clientId: c.id },
                    })
                  }
                  className="u5-btn u5-btn-secondary max-w-[200px]"
                >
                  <DeviceIcon kind={c.kind} size={20} />
                  <span className="truncate font-medium">{label}</span>
                </button>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}

function SearchLayer({
  open,
  snap,
  onClose,
  onGo,
}: {
  open: boolean;
  snap?: NetworkSnapshot;
  onClose: () => void;
  onGo: (target: SearchTarget) => void;
}) {
  const [query, setQuery] = useState("");
  const [recentItems, setRecentItems] = useState<SearchHistoryEntry[]>(() => readSearchHistory());
  const [initialSnap] = useState<NetworkSnapshot>(() => telemetryStore.getSnapshot());
  const [busyCmd, setBusyCmd] = useState<string | null>(null);
  const [cmdResult, setCmdResult] = useState<{ title: string; data: unknown } | null>(null);
  const activeSnap = snap ?? initialSnap;

  const handleRunQuickCmd = useCallback(async (cmd: (typeof QUICK_COMMANDS)[number]) => {
    setBusyCmd(cmd.id);
    setCmdResult(null);
    try {
      const rec = await runControlPlaneAction(cmd.action, cmd.args ?? {});
      setCmdResult({ title: `${cmd.label} (${rec.durationMs}ms)`, data: rec.result ?? rec });
      notify.success(tr("{0}完成（{1}ms）", cmd.label, rec.durationMs));
    } catch (err) {
      const msg = err instanceof Error ? err.message : tr("操作失败");
      setCmdResult({ title: cmd.label, data: { error: msg } });
      notify.error(`${cmd.label}: ${msg}`);
    } finally {
      setBusyCmd(null);
    }
  }, []);

  const deferred = useDeferredValue(query);
  const hasQuery = deferred.trim().length > 0;

  const { clients, ports, proxyGroups, docker, storage, fleetNodes, spoke } = activeSnap;
  const index = useMemo(
    () => buildSearchIndex(clients, ports, proxyGroups, docker, storage, fleetNodes, spoke),
    [clients, ports, proxyGroups, docker, storage, fleetNodes, spoke],
  );
  const results = useMemo(() => (hasQuery ? searchItems(index, deferred, 32) : []), [index, deferred, hasQuery]);

  const groupedResults = useMemo(() => {
    const groups: Array<{ group: string; entries: SearchItem[] }> = [];
    const byName = new Map<string, { group: string; entries: SearchItem[] }>();
    for (const item of results) {
      let bucket = byName.get(item.group);
      if (!bucket) {
        bucket = { group: item.group, entries: [] };
        byName.set(item.group, bucket);
        groups.push(bucket);
      }
      bucket.entries.push(item);
    }
    return groups;
  }, [results]);

  const activeDevices = useMemo(() => {
    return clients
      .filter((c) => c.online)
      .slice()
      .sort(
        (a, b) =>
          (b.totalRxGb ?? 0) + (b.totalTxGb ?? 0) - ((a.totalRxGb ?? 0) + (a.totalTxGb ?? 0)) ||
          (b.rxMbps ?? 0) + (b.txMbps ?? 0) - ((a.rxMbps ?? 0) + (a.txMbps ?? 0)),
      )
      .slice(0, 6);
  }, [clients]);

  const commitNavigate = useCallback(
    (entry: SearchHistoryEntry) => {
      setRecentItems(pushSearchHistory(entry));
      onGo(entry.target);
    },
    [onGo],
  );

  return (
    <RadixDialog.Root open={open} onOpenChange={(next) => { if (!next) onClose(); }}>
      <RadixDialog.Portal>
        <RadixDialog.Overlay className="u5-modal-backdrop fixed inset-0 z-[var(--u5-z-modal)]" />
        <RadixDialog.Content
          aria-describedby={undefined}
          className="global-search u5-cmdk-dialog fixed top-[calc(14px+env(safe-area-inset-top))] left-1/2 z-[calc(var(--u5-z-modal)+1)] flex max-h-[min(78dvh,560px)] w-[min(580px,calc(100vw-24px))] -translate-x-1/2 flex-col overflow-hidden rounded-[var(--u5-r-modal)] border border-[var(--u5-border)] bg-[var(--u5-surface)] shadow-[var(--u5-shadow-modal)] outline-none sm:top-[min(10vh,80px)] sm:max-h-[min(64dvh,540px)]"
        >
          <RadixDialog.Title className="sr-only">{tr("全局搜索与指令面板")}</RadixDialog.Title>
          <Command shouldFilter={false} loop className="flex min-h-0 flex-1 flex-col">
            <div className="flex h-13 shrink-0 items-center gap-3 border-b border-[var(--u5-hairline)] px-4 sm:px-5">
              <IconSearch size={16} aria-hidden="true" className="shrink-0 text-[var(--u5-ink-3)]" />
              <Command.Input
                autoFocus
                value={query}
                onValueChange={setQuery}
                placeholder={tr("搜索设备、IP、节点、网口或模块…")}
                className="min-w-0 flex-1 border-0 bg-transparent text-[length:var(--u5-fs-md)] text-[var(--u5-ink)] !outline-none focus:!outline-none focus-visible:!outline-none !ring-0 placeholder:text-[var(--u5-ink-3)]"
              />
              {query && (
                <button
                  type="button"
                  onClick={() => setQuery("")}
                  aria-label={tr("清除输入")}
                  className="inline-flex h-6 w-6 shrink-0 items-center justify-center rounded-[var(--u5-r-seg-thumb)] bg-[var(--u5-subtle)] text-[var(--u5-ink-3)] transition-colors hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
                >
                  <IconX size={12} />
                </button>
              )}
              <kbd className="hidden shrink-0 items-center rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-subtle)] px-1.5 py-0.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)] sm:inline-flex">
                ESC
              </kbd>
              <CloseButton onClick={onClose} className="sm:hidden" />
            </div>

            <Command.List className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-3.5 py-3.5 sm:px-4">
              {!hasQuery ? (
                <SearchEmptyPanel
                  recentItems={recentItems}
                  activeDevices={activeDevices}
                  busyCmd={busyCmd}
                  cmdResult={cmdResult}
                  onRunCommand={(cmd) => void handleRunQuickCmd(cmd)}
                  onClearCmdResult={() => setCmdResult(null)}
                  onClearHistory={() => {
                    clearSearchHistory();
                    setRecentItems([]);
                  }}
                  onSelect={commitNavigate}
                />
              ) : results.length > 0 ? (
                <div className="flex flex-col gap-3">
                  {groupedResults.map((grp) => {
                    const Icon = groupIcon(grp.group);
                    return (
                      <Command.Group
                        key={grp.group}
                        heading={grp.group}
                        className="[&_[cmdk-group-heading]]:mb-1 [&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:text-[length:var(--u5-fs-xs)] [&_[cmdk-group-heading]]:font-semibold [&_[cmdk-group-heading]]:tracking-wide [&_[cmdk-group-heading]]:text-[var(--u5-ink-3)]"
                      >
                        {grp.entries.map((item) => (
                          <Command.Item
                            key={item.id}
                            value={item.id}
                            onSelect={() =>
                              commitNavigate({
                                id: item.id,
                                label: item.label,
                                group: item.group,
                                target: item.target,
                              })
                            }
                            className="group flex cursor-pointer items-center gap-3 rounded-[var(--u5-r-sm)] px-2.5 py-2 text-[var(--u5-ink)] outline-none transition-colors data-[selected=true]:bg-[var(--u5-selected)]"
                          >
                            <span className="relative flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)] text-[var(--u5-ink-2)] group-data-[selected=true]:bg-[var(--u5-blue)]/14 group-data-[selected=true]:text-[var(--u5-blue)]">
                              {item.kind ? <DeviceIcon kind={item.kind} size={24} dim={!item.online} /> : <Icon size={14} />}
                              {item.group === tr("设备") && (
                                <span
                                  className={`absolute -right-0.5 -bottom-0.5 h-2 w-2 rounded-full ring-2 ring-[var(--u5-surface)] ${
                                    item.online ? "bg-[var(--u5-ok)]" : "bg-[var(--u5-offline)]"
                                  }`}
                                />
                              )}
                            </span>
                            <div className="min-w-0 flex-1">
                              <div className="truncate text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">{item.label}</div>
                              {item.sub && (
                                <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{item.sub}</div>
                              )}
                            </div>
                            <IconArrowUpRight
                              size={14}
                              className="shrink-0 text-[var(--u5-blue)] opacity-0 transition-opacity group-data-[selected=true]:opacity-100"
                            />
                          </Command.Item>
                        ))}
                      </Command.Group>
                    );
                  })}
                </div>
              ) : (
                <div className="flex flex-col items-center justify-center gap-1.5 py-10 text-center">
                  <IconSearch size={20} className="text-[var(--u5-ink-3)]/60" />
                  <div className="text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink-2)]">
                    {tr("未找到与「{0}」匹配的项目", deferred.trim())}
                  </div>
                  <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                    {tr("可尝试搜索设备名、IP、MAC、代理节点或模块名称")}
                  </div>
                </div>
              )}
            </Command.List>

            <div className="hidden items-center justify-between border-t border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/45 px-4 py-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)] sm:flex">
              <div className="flex items-center gap-3">
                <span>↑↓ {tr("选择")}</span>
                <span>↵ {tr("打开")}</span>
                <span>ESC {tr("关闭")}</span>
              </div>
              <span className="u5-mono">{tr("共索引 {0} 项", index.length)}</span>
            </div>
          </Command>
        </RadixDialog.Content>
      </RadixDialog.Portal>
    </RadixDialog.Root>
  );
}
