import type {
  DesktopHostItem,
  PortalAppItem,
  TerminalHostItem,
} from "../../engine/api/controlPlaneApi";

export type PortalEntryKind = "web" | "gui" | "ssh";
export type PortalKindFilter = "all" | PortalEntryKind;

export interface PortalEntryAction {
  tabId: string;
  kind: PortalEntryKind;
  label: string;
  badge: "WEB" | "GUI" | "SSH";
  targetId: string;
}

export interface PortalMachineItem {
  key: string;
  name: string;
  groupKey: string;
  role?: string;
  os?: string;
  online: boolean;
  powerMode?: string;
  entries: PortalEntryAction[];
}

export interface PortalFunctionGroup {
  groupKey: string;
  machines: PortalMachineItem[];
}

const GROUP_ORDER: string[] = [
  "路由与网络",
  "NAS 与存储",
  "桌面与分身",
  "K3s 集群",
  "智能家居与能耗",
  "云端 VPS",
  "系统服务",
  "其他系统",
];

export function normalizePortalGroup(raw?: string): string {
  const s = (raw ?? "").trim();
  const low = s.toLowerCase();
  if (!s || low === "other" || low === "其他" || low === "其他主机") return "其他系统";
  if (low === "router" || low === "network" || s === "路由与网络") return "路由与网络";
  if (low === "iot" || s === "智能家居与能耗") return "智能家居与能耗";
  if (low === "services" || low === "service" || s === "系统服务") return "系统服务";
  return s;
}

function groupRank(groupKey: string): number {
  const idx = GROUP_ORDER.indexOf(groupKey);
  return idx >= 0 ? idx : GROUP_ORDER.length + 1;
}

function resolveWebEntryLabel(app: PortalAppItem, machineName: string, totalWebOnMachine: number): string {
  if (app.id === "gateway-luci") return "LuCI 控制台";
  const appName = (app.name || app.id).trim();
  if (totalWebOnMachine === 1) {
    const aLow = appName.toLowerCase();
    const mLow = machineName.trim().toLowerCase();
    if (aLow === mLow || aLow.startsWith(mLow) || mLow.startsWith(aLow)) {
      return "Web 控制台";
    }
    if (app.hostId && (app.icon === "nas" || app.icon === "router")) {
      return "Web 控制台";
    }
  }
  return appName;
}

export function buildUnifiedPortalGroups(params: {
  apps: PortalAppItem[];
  termHosts: TerminalHostItem[];
  desktopHosts: DesktopHostItem[];
  search?: string;
  kindFilter?: PortalKindFilter;
}): PortalFunctionGroup[] {
  const { apps, termHosts, desktopHosts, search = "", kindFilter = "all" } = params;
  const ql = search.trim().toLowerCase();

  type Acc = {
    key: string;
    name: string;
    groupKey: string;
    role?: string;
    os?: string;
    online: boolean;
    powerMode?: string;
    apps: PortalAppItem[];
    term?: TerminalHostItem;
    desktop?: DesktopHostItem;
  };

  const byKey = new Map<string, Acc>();
  const ensure = (key: string, init: Partial<Acc>): Acc => {
    const existing = byKey.get(key);
    if (existing) {
      if (!existing.name && init.name) existing.name = init.name;
      if (existing.groupKey === "其他系统" && init.groupKey && init.groupKey !== "其他系统") {
        existing.groupKey = init.groupKey;
      }
      if (!existing.role && init.role) existing.role = init.role;
      if (!existing.os && init.os) existing.os = init.os;
      if (!existing.powerMode && init.powerMode) existing.powerMode = init.powerMode;
      if (init.online) existing.online = true;
      return existing;
    }
    const created: Acc = {
      key,
      name: init.name || key,
      groupKey: init.groupKey || "其他系统",
      role: init.role,
      os: init.os,
      online: Boolean(init.online),
      powerMode: init.powerMode,
      apps: [],
    };
    byKey.set(key, created);
    return created;
  };

  // 1. Seed from terminal hosts (authoritative machine names & functional groups)
  for (const h of termHosts) {
    const key = h.id.trim().toLowerCase();
    if (!key) continue;
    const acc = ensure(key, {
      name: h.name || h.id,
      groupKey: normalizePortalGroup(h.group),
      role: h.role,
      os: h.os,
      online: h.online,
      powerMode: h.powerMode,
    });
    acc.term = h;
    if (h.hasDesktop && !acc.desktop) {
      acc.desktop = {
        id: h.id,
        name: h.name,
        role: h.role,
        group: h.group,
        os: h.os,
        powerMode: h.powerMode,
        online: h.online,
        crossdeskId: h.crossdeskId,
      };
    }
  }

  // 2. Merge desktop hosts (adds CrossDesk GUI capability & live status)
  for (const d of desktopHosts) {
    const key = d.id.trim().toLowerCase();
    if (!key) continue;
    const acc = ensure(key, {
      name: d.name || d.id,
      groupKey: normalizePortalGroup(d.group),
      role: d.role,
      os: d.os,
      online: d.online,
      powerMode: d.powerMode,
    });
    acc.desktop = d;
    if (d.online) acc.online = true;
    if (!acc.powerMode && d.powerMode) acc.powerMode = d.powerMode;
  }

  // 3. Merge web portal apps onto matching machine (by hostId or exact id) or standalone item
  for (const app of apps) {
    const hostKey = (app.hostId || "").trim().toLowerCase();
    const idKey = app.id.trim().toLowerCase();
    let targetKey = idKey;
    if (hostKey && byKey.has(hostKey)) {
      targetKey = hostKey;
    } else if (byKey.has(idKey)) {
      targetKey = idKey;
    } else if (app.id === "gateway-luci") {
      const localGw = termHosts.find((h) => h.isLocalGateway);
      if (localGw) targetKey = localGw.id.trim().toLowerCase();
    } else if (hostKey) {
      targetKey = hostKey;
    }

    const acc = ensure(targetKey, {
      name: app.name || app.id,
      groupKey: normalizePortalGroup(app.group),
      role: app.role,
      online: app.online,
      powerMode: app.powerMode,
    });
    if (!acc.apps.some((a) => a.id === app.id)) {
      acc.apps.push(app);
    }
    if (app.online) acc.online = true;
  }

  // 4. Materialize entries (WEB -> GUI -> SSH stacked vertically per machine) & apply search/filter
  const grouped = new Map<string, PortalMachineItem[]>();
  for (const acc of byKey.values()) {
    const entries: PortalEntryAction[] = [];

    for (const app of acc.apps) {
      entries.push({
        tabId: app.id,
        kind: "web",
        label: resolveWebEntryLabel(app, acc.name, acc.apps.length),
        badge: "WEB",
        targetId: app.id,
      });
    }

    if (acc.desktop) {
      entries.push({
        tabId: `desktop:${acc.desktop.id}`,
        kind: "gui",
        label: acc.desktop.crossdeskId ? "CrossDesk 桌面" : "远程桌面",
        badge: "GUI",
        targetId: acc.desktop.id,
      });
    }

    if (acc.term) {
      entries.push({
        tabId: `term:${acc.term.id}`,
        kind: "ssh",
        label: "免密终端",
        badge: "SSH",
        targetId: acc.term.id,
      });
    }

    const filteredEntries =
      kindFilter === "all" ? entries : entries.filter((e) => e.kind === kindFilter);
    if (filteredEntries.length === 0) continue;

    if (ql) {
      const hay = [
        acc.name,
        acc.key,
        acc.groupKey,
        acc.role || "",
        acc.os || "",
        ...filteredEntries.map((e) => `${e.label} ${e.badge} ${e.targetId}`),
      ]
        .join(" ")
        .toLowerCase();
      if (!hay.includes(ql)) continue;
    }

    const list = grouped.get(acc.groupKey) ?? [];
    list.push({
      key: acc.key,
      name: acc.name,
      groupKey: acc.groupKey,
      role: acc.role,
      os: acc.os,
      online: acc.online,
      powerMode: acc.powerMode,
      entries: filteredEntries,
    });
    grouped.set(acc.groupKey, list);
  }

  return Array.from(grouped.entries())
    .sort(([a], [b]) => {
      const ra = groupRank(a);
      const rb = groupRank(b);
      if (ra !== rb) return ra - rb;
      return a.localeCompare(b);
    })
    .map(([groupKey, machines]) => ({
      groupKey,
      machines,
    }));
}
