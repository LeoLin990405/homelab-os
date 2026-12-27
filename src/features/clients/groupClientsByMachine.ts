import type { ClientDevice } from "../../types/network";

export interface MachineClientGroup {
  key: string;
  machineId?: string;
  displayName: string;
  primary: ClientDevice;
  nics: ClientDevice[];
  online: boolean;
  rxMbps: number;
  txMbps: number;
  totalRxGb: number;
  totalTxGb: number;
  hasTraffic24h: boolean;
}

function isIPLike(v: string): boolean {
  return /^\d{1,3}(\.\d{1,3}){3}$/.test(v) || v.includes(":");
}

function machineKeyForClient(c: ClientDevice): string {
  if (c.machineId) return `m:${c.machineId.toLowerCase()}`;
  const raw = (c.alias || c.hostname || "").trim().toLowerCase().replace(/\.(lan|local)$/i, "");
  if (raw && raw !== "*" && raw.length >= 3 && !isIPLike(raw)) {
    return `h:${raw}`;
  }
  return `nic:${c.id}`;
}

export function groupClientsByMachine(clients: ClientDevice[]): MachineClientGroup[] {
  const buckets = new Map<string, ClientDevice[]>();
  const order: string[] = [];

  for (const c of clients) {
    const key = machineKeyForClient(c);
    let list = buckets.get(key);
    if (!list) {
      list = [];
      buckets.set(key, list);
      order.push(key);
    }
    list.push(c);
  }

  return order.map((key) => {
    const nics = [...(buckets.get(key) ?? [])].sort((a, b) => {
      if (a.online !== b.online) return a.online ? -1 : 1;
      if ((a.band === "wired") !== (b.band === "wired")) return a.band === "wired" ? -1 : 1;
      if (a.fixedIp !== b.fixedIp) return a.fixedIp ? -1 : 1;
      return a.ip.localeCompare(b.ip);
    });
    const primary = nics[0];
    const machineId = nics.find((n) => n.machineId)?.machineId;
    const machineName = nics.find((n) => n.machineName)?.machineName;
    const displayName = machineName || primary.alias || primary.name;
    let rxMbps = 0;
    let txMbps = 0;
    let totalRxGb = 0;
    let totalTxGb = 0;
    let hasTraffic24h = false;
    for (const n of nics) {
      if (typeof n.rxMbps === "number" && Number.isFinite(n.rxMbps)) rxMbps += n.rxMbps;
      if (typeof n.txMbps === "number" && Number.isFinite(n.txMbps)) txMbps += n.txMbps;
      if (typeof n.totalRxGb === "number" && Number.isFinite(n.totalRxGb)) {
        totalRxGb += n.totalRxGb;
        if (n.totalRxGb > 0.0005) hasTraffic24h = true;
      }
      if (typeof n.totalTxGb === "number" && Number.isFinite(n.totalTxGb)) {
        totalTxGb += n.totalTxGb;
        if (n.totalTxGb > 0.0005) hasTraffic24h = true;
      }
    }
    return {
      key,
      machineId,
      displayName,
      primary,
      nics,
      online: nics.some((n) => n.online),
      rxMbps,
      txMbps,
      totalRxGb,
      totalTxGb,
      hasTraffic24h,
    };
  });
}
