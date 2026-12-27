import type { FleetNode, SpokeNASSnapshot } from "../../types/network";

const SUB_SERVICE_TAGS = new Set(["service", "ilo", "monitor", "lancedb"]);

export function isPhysicalNasNode(n: FleetNode): boolean {
  if (!n || !n.id) return false;
  if (n.host && n.host.includes(":")) return false;
  const tags = (n.tags ?? []).map((t) => t.toLowerCase().trim());
  if (tags.some((t) => SUB_SERVICE_TAGS.has(t))) return false;
  if (n.id.toLowerCase().endsWith("-ilo")) return false;
  return tags.includes("nas");
}

export function mergeNasNodes(
  spokeNas?: SpokeNASSnapshot[],
  fleetNodes?: FleetNode[],
): SpokeNASSnapshot[] {
  const out: SpokeNASSnapshot[] = [];
  const seen = new Set<string>();
  const fleetById = new Map<string, FleetNode>();
  for (const fn of fleetNodes ?? []) {
    fleetById.set(fn.id.toLowerCase(), fn);
  }

  for (const s of spokeNas ?? []) {
    const key = s.profile.toLowerCase();
    if (!key || seen.has(key)) continue;
    seen.add(key);
    const fn = fleetById.get(key);
    out.push({
      ...s,
      name: fn?.name || s.name || s.profile.toUpperCase(),
      online: s.online || Boolean(fn?.online),
      load1: s.load1 ?? fn?.load1,
      tempC: s.tempC ?? fn?.tempC,
      memUsedGb: s.memUsedGb ?? fn?.memUsedGb,
      memTotalGb: s.memTotalGb ?? fn?.memTotalGb,
    });
  }

  for (const fn of fleetNodes ?? []) {
    if (!isPhysicalNasNode(fn)) continue;
    const key = fn.id.toLowerCase();
    if (seen.has(key)) continue;
    seen.add(key);
    out.push({
      profile: fn.id,
      name: fn.name,
      kind: "ssh",
      online: fn.online,
      load1: fn.load1,
      tempC: fn.tempC,
      memUsedGb: fn.memUsedGb,
      memTotalGb: fn.memTotalGb,
      dockerAvailable: false,
      arrays: (fn.volumes ?? []).map((v) => ({
        name: v.mount,
        mountpoint: v.mount,
        usedGb: v.usedGb,
        totalGb: v.totalGb,
        usedPct: v.usedPct,
      })),
    });
  }

  return out;
}
