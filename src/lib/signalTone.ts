import { tr } from "../i18n/index.ts";
/**
 * Single source of truth for Wi-Fi signal, BLE signal, and proxy latency thresholds.
 * Eliminates cross-page contradictions between Overview, Floorplan, Clients, Radio, and Proxy.
 *
 * Wi-Fi RSSI scale:
 *   >= -55 dBm : 极佳 (excellent, green)
 *   >= -65 dBm : 良好 (good, green)
 *   >= -72 dBm : 偏弱 (fair / weak, amber)
 *   <  -72 dBm : 临界 (poor / critical, red)
 *   "弱信号" threshold = < -65 dBm everywhere.
 *
 * Proxy latency scale (never uses blue, which is reserved for upload/proxy/selection):
 *   < 180 ms   : 良好 (green)
 *   < 300 ms   : 偏高 (amber)
 *   >= 300 ms  : 较慢 (red)
 */

export type SignalTier = "excellent" | "good" | "fair" | "poor" | "unknown";

export const WIFI_EXCELLENT_DBM = -55;
export const WIFI_GOOD_DBM = -65;
export const WIFI_FAIR_DBM = -72;

export function classifyWifiRssi(rssi: number | null | undefined): SignalTier {
  if (typeof rssi !== "number" || !Number.isFinite(rssi) || rssi === 0) return "unknown";
  if (rssi >= WIFI_EXCELLENT_DBM) return "excellent";
  if (rssi >= WIFI_GOOD_DBM) return "good";
  if (rssi >= WIFI_FAIR_DBM) return "fair";
  return "poor";
}

export function isWeakWifiRssi(rssi: number | null | undefined): boolean {
  const tier = classifyWifiRssi(rssi);
  return tier === "fair" || tier === "poor";
}

export function wifiSignalTextClass(rssi: number | null | undefined): string {
  const tier = classifyWifiRssi(rssi);
  if (tier === "excellent" || tier === "good") return "text-[var(--u5-ok)]";
  if (tier === "fair") return "text-[var(--u5-warn)]";
  if (tier === "poor") return "text-[var(--u5-bad)]";
  return "text-[var(--u5-ink-3)]";
}

export function wifiSignalColorVar(rssi: number | null | undefined): string {
  const tier = classifyWifiRssi(rssi);
  if (tier === "excellent" || tier === "good") return "var(--u5-ok)";
  if (tier === "fair") return "var(--u5-warn)";
  if (tier === "poor") return "var(--u5-bad)";
  return "var(--u5-ink-3)";
}

export function wifiSignalLabel(rssi: number | null | undefined): string {
  const tier = classifyWifiRssi(rssi);
  if (tier === "excellent") return tr("极佳");
  if (tier === "good") return tr("良好");
  if (tier === "fair") return tr("偏弱");
  if (tier === "poor") return tr("临界");
  return tr("未知");
}

export function bleSignalTextClass(rssi: number | null | undefined): string {
  if (typeof rssi !== "number" || !Number.isFinite(rssi) || rssi === 0) return "text-[var(--u5-ink-3)]";
  if (rssi >= -65) return "text-[var(--u5-ok)]";
  if (rssi >= -78) return "text-[var(--u5-warn)]";
  return "text-[var(--u5-bad)]";
}

export const LATENCY_GOOD_MS = 180;
export const LATENCY_WARN_MS = 300;

export function latencyTextClass(ms: number | null | undefined): string {
  if (typeof ms !== "number" || !Number.isFinite(ms) || ms <= 0) return "text-[var(--u5-ink-3)]";
  if (ms < LATENCY_GOOD_MS) return "text-[var(--u5-ok)]";
  if (ms < LATENCY_WARN_MS) return "text-[var(--u5-warn)]";
  return "text-[var(--u5-bad)]";
}

export function latencyColorVar(ms: number | null | undefined): string {
  if (typeof ms !== "number" || !Number.isFinite(ms) || ms <= 0) return "var(--u5-ink-3)";
  if (ms < LATENCY_GOOD_MS) return "var(--u5-ok)";
  if (ms < LATENCY_WARN_MS) return "var(--u5-warn)";
  return "var(--u5-bad)";
}
