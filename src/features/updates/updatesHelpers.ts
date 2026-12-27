import type { HostUpdateStatus, ManagedJob } from "../../engine/api/controlPlaneApi";

export type UpdateFilterKey = "all" | "upgradable" | "ready" | "needs_sudo" | "protected";

export function isAdvisoryTier(h: Pick<HostUpdateStatus, "riskTier" | "permission">): boolean {
  return (
    h.riskTier === "advisory" ||
    h.riskTier === "advisory_only" ||
    h.permission === "advisory" ||
    h.permission === "advisory_only"
  );
}

export function isReadonlyTier(h: Pick<HostUpdateStatus, "riskTier" | "permission">): boolean {
  return h.riskTier === "readonly" || h.permission === "readonly";
}

export function isProtectedHost(h: Pick<HostUpdateStatus, "riskTier" | "permission">): boolean {
  return h.riskTier === "guarded_confirm" || isAdvisoryTier(h) || isReadonlyTier(h);
}

export function isHostReadyForBatch(h: HostUpdateStatus): boolean {
  return (
    h.online &&
    h.permission === "ready" &&
    h.canUpgrade &&
    h.riskTier === "safe_1click" &&
    h.upgradableCount > 0
  );
}

export function matchesUpdateFilter(
  h: HostUpdateStatus,
  filter: UpdateFilterKey,
  query: string,
): boolean {
  switch (filter) {
    case "upgradable":
      if (h.upgradableCount <= 0) return false;
      break;
    case "ready":
      if (!h.online || h.permission !== "ready" || isAdvisoryTier(h) || isReadonlyTier(h)) return false;
      break;
    case "needs_sudo":
      if (!h.online || h.permission !== "needs_sudo") return false;
      break;
    case "protected":
      if (!isProtectedHost(h)) return false;
      break;
    case "all":
      break;
  }
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return [h.id, h.name, h.group, h.role, h.os, h.manager]
    .filter(Boolean)
    .join(" ")
    .toLowerCase()
    .includes(q);
}

function hostPriority(h: HostUpdateStatus): number {
  if (h.lastUpgradeJob?.status === "running") return 0;
  if (!h.online) return 8;
  if (h.upgradableCount > 0) {
    if (h.permission === "ready" && h.riskTier === "safe_1click") return 1;
    if (h.permission === "ready" && h.riskTier === "guarded_confirm") return 2;
    if (h.permission === "needs_sudo") return 3;
    return 4;
  }
  if (h.permission === "ready" && h.riskTier === "safe_1click") return 5;
  if (h.permission === "needs_sudo" || h.riskTier === "guarded_confirm") return 6;
  return 7;
}

export function sortHostUpdates(hosts: HostUpdateStatus[]): HostUpdateStatus[] {
  return [...hosts].sort((a, b) => {
    const pa = hostPriority(a);
    const pb = hostPriority(b);
    if (pa !== pb) return pa - pb;
    if (b.upgradableCount !== a.upgradableCount) return b.upgradableCount - a.upgradableCount;
    return (a.name || a.id).localeCompare(b.name || b.id);
  });
}

export function countFilterBuckets(hosts: HostUpdateStatus[]): Record<UpdateFilterKey, number> {
  const counts: Record<UpdateFilterKey, number> = {
    all: hosts.length,
    upgradable: 0,
    ready: 0,
    needs_sudo: 0,
    protected: 0,
  };
  for (const h of hosts) {
    if (h.upgradableCount > 0) counts.upgradable += 1;
    if (h.online && h.permission === "ready" && !isAdvisoryTier(h) && !isReadonlyTier(h)) counts.ready += 1;
    if (h.online && h.permission === "needs_sudo") counts.needs_sudo += 1;
    if (isProtectedHost(h)) counts.protected += 1;
  }
  return counts;
}

export function filterUpgradeJobs(jobs: ManagedJob[]): ManagedJob[] {
  return jobs.filter(
    (j) =>
      (j.label ?? "").startsWith("upgrade:") ||
      (j.cmd ?? "").includes("machine.upgrade") ||
      (j.id ?? "").startsWith("upgrade"),
  );
}

export function hasRunningUpgradeJob(jobs: ManagedJob[]): boolean {
  return filterUpgradeJobs(jobs).some((j) => j.status === "running");
}

export function formatManagerLabel(os?: string, manager?: string): string {
  const osRaw = (os ?? "").toLowerCase();
  const osText =
    osRaw === "macos" || osRaw === "darwin"
      ? "macOS"
      : osRaw === "openwrt"
        ? "OpenWrt"
        : osRaw === "windows"
          ? "Windows"
          : osRaw === "linux"
            ? "Linux"
            : osRaw
              ? osRaw.toUpperCase()
              : "";
  const mgrRaw = (manager ?? "").toLowerCase();
  const mgrText = mgrRaw === "homebrew" ? "Homebrew" : mgrRaw === "none" ? "" : mgrRaw;
  if (osText && mgrText) return `${osText} / ${mgrText}`;
  return osText || mgrText || "-";
}

export function formatElapsedMs(ms?: number, startedAt?: number): string {
  const val = typeof ms === "number" && ms > 0 ? ms : startedAt ? Math.max(0, Date.now() - startedAt) : 0;
  if (val < 1000) return `${Math.round(val)}ms`;
  const sec = Math.floor(val / 1000);
  if (sec < 60) return `${(val / 1000).toFixed(1)}s`;
  const min = Math.floor(sec / 60);
  return `${min}m ${sec % 60}s`;
}
