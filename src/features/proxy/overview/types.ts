import type { TrafficAnalyticsWindow } from "../../../engine/liveAdapter";

export type AnalyticsWin = Extract<TrafficAnalyticsWindow, "24h" | "7d" | "30d" | "90d">;
export type RankTab = "domains" | "rules" | "proxies" | "clients";

export interface AppCategoryItem {
  id: string;
  label: string;
  gb: number;
}
