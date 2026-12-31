import { useSyncExternalStore } from "react";

export type BrandEmblemId = "core" | "rack" | "monogram";
export type WorkspaceDensity = "standard" | "compact";

export interface BrandProfile {
  name: string;
  edition: string;
  tagline: string;
  emblem: BrandEmblemId;
  density: WorkspaceDensity;
}

const STORAGE_KEY = "homelab-pro-brand-profile-v1";

export const DEFAULT_BRAND_PROFILE: BrandProfile = {
  name: "HomeLab",
  edition: "Pro",
  tagline: "Leo · 超级中台",
  emblem: "core",
  density: "standard",
};

const listeners = new Set<() => void>();

function readStored(): BrandProfile {
  if (typeof window === "undefined") return DEFAULT_BRAND_PROFILE;
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (!raw) return DEFAULT_BRAND_PROFILE;
    const parsed = JSON.parse(raw) as Partial<BrandProfile>;
    return {
      name: typeof parsed.name === "string" && parsed.name.trim() ? parsed.name.trim().slice(0, 24) : DEFAULT_BRAND_PROFILE.name,
      edition: typeof parsed.edition === "string" ? parsed.edition.trim().slice(0, 12) : DEFAULT_BRAND_PROFILE.edition,
      tagline: typeof parsed.tagline === "string" ? parsed.tagline.trim().slice(0, 48) : DEFAULT_BRAND_PROFILE.tagline,
      emblem: parsed.emblem === "rack" || parsed.emblem === "monogram" ? parsed.emblem : "core",
      density: parsed.density === "compact" ? "compact" : "standard",
    };
  } catch (err) {
    console.warn("[brandProfile] read failed:", err);
    return DEFAULT_BRAND_PROFILE;
  }
}

let cachedProfile: BrandProfile = readStored();

function applySideEffects(profile: BrandProfile) {
  if (typeof document === "undefined") return;
  const title = [profile.name, profile.edition].filter(Boolean).join(" ");
  if (title) document.title = title;
  document.documentElement.dataset.density = profile.density;
}

applySideEffects(cachedProfile);

export function getBrandProfile(): BrandProfile {
  return cachedProfile;
}

export function updateBrandProfile(patch: Partial<BrandProfile>): BrandProfile {
  const next: BrandProfile = {
    ...cachedProfile,
    ...patch,
    name: (patch.name ?? cachedProfile.name).trim().slice(0, 24) || DEFAULT_BRAND_PROFILE.name,
    edition: (patch.edition ?? cachedProfile.edition).trim().slice(0, 12),
    tagline: (patch.tagline ?? cachedProfile.tagline).trim().slice(0, 48),
  };
  cachedProfile = next;
  try {
    window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
  } catch (err) {
    console.warn("[brandProfile] persist failed:", err);
  }
  applySideEffects(next);
  listeners.forEach((fn) => fn());
  return next;
}

export function resetBrandProfile(): BrandProfile {
  cachedProfile = DEFAULT_BRAND_PROFILE;
  try {
    window.localStorage.removeItem(STORAGE_KEY);
  } catch (err) {
    console.warn("[brandProfile] reset failed:", err);
  }
  applySideEffects(cachedProfile);
  listeners.forEach((fn) => fn());
  return cachedProfile;
}

function subscribe(cb: () => void): () => void {
  listeners.add(cb);
  return () => listeners.delete(cb);
}

export function useBrandProfile(): BrandProfile {
  return useSyncExternalStore(subscribe, getBrandProfile, () => DEFAULT_BRAND_PROFILE);
}
