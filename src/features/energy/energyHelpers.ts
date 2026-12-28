import type { EnergyHistoryPoint, EnergyPlugItem, PortalAppItem } from "../../engine/api/controlPlaneApi";

const SHARE_COLOR_VARS = [
  "var(--u5-blue)",
  "var(--u5-ok)",
  "var(--u5-warn)",
  "var(--u5-ink-2)",
  "var(--u5-offline)",
];

export function formatPowerW(watts?: number): string {
  if (typeof watts !== "number" || !Number.isFinite(watts) || watts < 0) return "-";
  if (watts >= 100) return `${watts.toFixed(1)} W`;
  if (watts >= 10) return `${watts.toFixed(1)} W`;
  return `${watts.toFixed(2)} W`;
}

export function formatKwh(kwh?: number): string {
  if (typeof kwh !== "number" || !Number.isFinite(kwh) || kwh < 0) return "-";
  return kwh >= 100 ? `${kwh.toFixed(1)} kWh` : `${kwh.toFixed(2)} kWh`;
}

export function formatCurrency(amount?: number, currency = "¥"): string {
  if (typeof amount !== "number" || !Number.isFinite(amount) || amount < 0) return "-";
  const sym = currency || "¥";
  return `${sym}${amount.toFixed(2)}`;
}

export function sortPlugsByPower(plugs: EnergyPlugItem[]): EnergyPlugItem[] {
  return [...plugs].sort((a, b) => {
    const diffW = (b.powerW ?? 0) - (a.powerW ?? 0);
    if (Math.abs(diffW) > 0.001) return diffW;
    const diffKwh = (b.energyKwh ?? 0) - (a.energyKwh ?? 0);
    if (Math.abs(diffKwh) > 0.001) return diffKwh;
    return (a.alias || a.id).localeCompare(b.alias || b.id);
  });
}

export interface PlugShareSegment {
  id: string;
  label: string;
  powerW: number;
  sharePct: number;
  colorVar: string;
}

export function buildPlugShareSegments(plugs: EnergyPlugItem[]): PlugShareSegment[] {
  const sorted = sortPlugsByPower(plugs);
  const roots = sorted.filter((p) => !p.excludedFromTotal);
  const active = roots.length > 0 ? roots : sorted;
  const sumW = active.reduce((acc, p) => acc + Math.max(0, p.powerW || 0), 0);
  return active.map((p, idx) => {
    const powerW = Math.max(0, p.powerW || 0);
    const computedPct = sumW > 0 ? (powerW / sumW) * 100 : 0;
    const sharePct =
      typeof p.sharePct === "number" && Number.isFinite(p.sharePct) && p.sharePct > 0
        ? p.sharePct
        : Math.round(computedPct * 10) / 10;
    return {
      id: p.id,
      label: p.alias || p.id,
      powerW,
      sharePct,
      colorVar: SHARE_COLOR_VARS[idx % SHARE_COLOR_VARS.length],
    };
  });
}

export interface PowerTrendGeometry {
  linePath: string;
  areaPath: string;
  minW: number;
  maxW: number;
  avgW: number;
  latestW: number;
  startLabel: string;
  endLabel: string;
  count: number;
}

const TIME_FMT = new Intl.DateTimeFormat("zh-CN", {
  hour: "2-digit",
  minute: "2-digit",
  hour12: false,
});

function formatShortTime(ts?: number): string {
  if (typeof ts !== "number" || !Number.isFinite(ts) || ts <= 0) return "";
  return TIME_FMT.format(ts);
}

export function buildPowerTrendGeometry(
  history: EnergyHistoryPoint[],
  width = 600,
  height = 140,
  padX = 8,
  padY = 12,
): PowerTrendGeometry {
  const valid = (history ?? [])
    .filter((pt) => typeof pt.at === "number" && typeof pt.totalPowerW === "number" && Number.isFinite(pt.totalPowerW))
    .sort((a, b) => a.at - b.at);

  if (valid.length === 0) {
    return {
      linePath: "",
      areaPath: "",
      minW: 0,
      maxW: 0,
      avgW: 0,
      latestW: 0,
      startLabel: "",
      endLabel: "",
      count: 0,
    };
  }

  let minW = valid[0].totalPowerW;
  let maxW = valid[0].totalPowerW;
  let sumW = 0;
  for (const pt of valid) {
    if (pt.totalPowerW < minW) minW = pt.totalPowerW;
    if (pt.totalPowerW > maxW) maxW = pt.totalPowerW;
    sumW += pt.totalPowerW;
  }
  const avgW = sumW / valid.length;
  const latestW = valid[valid.length - 1].totalPowerW;

  const spanW = Math.max(10, maxW - minW);
  const lowBound = Math.max(0, minW - spanW * 0.15);
  const highBound = maxW + spanW * 0.15;
  const denom = Math.max(1, highBound - lowBound);
  const plotW = Math.max(1, width - padX * 2);
  const plotH = Math.max(1, height - padY * 2);
  const baseY = height - padY;

  const coords: Array<[number, number]> =
    valid.length === 1
      ? [
          [padX, padY + plotH * 0.5],
          [width - padX, padY + plotH * 0.5],
        ]
      : valid.map((pt, i) => {
          const x = padX + (i / (valid.length - 1)) * plotW;
          const norm = (pt.totalPowerW - lowBound) / denom;
          const y = baseY - Math.max(0, Math.min(1, norm)) * plotH;
          return [Math.round(x * 10) / 10, Math.round(y * 10) / 10];
        });

  const linePath = coords.map(([x, y], i) => `${i === 0 ? "M" : "L"}${x},${y}`).join(" ");
  const firstX = coords[0][0];
  const lastX = coords[coords.length - 1][0];
  const areaPath = `${linePath} L${lastX},${baseY} L${firstX},${baseY} Z`;

  return {
    linePath,
    areaPath,
    minW,
    maxW,
    avgW,
    latestW,
    startLabel: formatShortTime(valid[0].at),
    endLabel: formatShortTime(valid[valid.length - 1].at),
    count: valid.length,
  };
}

export interface SmartHomePortalTarget {
  key: "z2m" | "xzg" | "ha";
  label: string;
  appId: string | null;
}

export function resolveSmartHomePortalTargets(apps: PortalAppItem[]): SmartHomePortalTarget[] {
  const hay = (a: PortalAppItem) => [a.id, a.name, ...(a.tags ?? [])].join(" ").toLowerCase();
  const findId = (re: RegExp): string | null => {
    const hit = apps.find((a) => re.test(hay(a)));
    return hit ? hit.id : null;
  };
  return [
    { key: "z2m", label: "Zigbee2MQTT", appId: findId(/zigbee2mqtt|\bz2m\b/) },
    { key: "xzg", label: "XZG", appId: findId(/\bxzg\b|zigbee.*gw|coordinator/) },
    { key: "ha", label: "Home Assistant", appId: findId(/home[\s-]*assistant|\bhass\b|\bha-/) },
  ];
}
