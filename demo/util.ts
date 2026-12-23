import { readLangPreference, resolveLang } from "../src/i18n/index.ts";

/** Everything the demo shows is made up from this moment on. Reloading starts over. */
export const T0 = Date.now();
export const HOUR = 3600e3;
export const DAY = 24 * HOUR;

// Same choice as bootLang(), but available before the dictionary is loaded.
export const isEn =
  resolveLang(readLangPreference(), navigator.languages ?? [navigator.language]) === "en";
export const t = (zh: string, en: string): string => (isEn ? en : zh);

function mix(h: number): number {
  h ^= h >>> 16;
  h = Math.imul(h, 2246822507);
  h ^= h >>> 13;
  h = Math.imul(h, 3266489909);
  return (h ^ (h >>> 16)) >>> 0;
}

export function seedOf(text: string): number {
  let h = 2166136261;
  for (let i = 0; i < text.length; i++) h = Math.imul(h ^ text.charCodeAt(i), 16777619);
  return h >>> 0;
}

/** Repeatable random number in [0, 1). */
export const rnd = (seed: number, i = 0): number => mix(seed ^ Math.imul(i + 1, 0x9e3779b1)) / 4294967296;
export const hash = (text: string): number => rnd(seedOf(text));

/** Smooth random curve in [0, 1). */
export function noise(seed: number, x: number): number {
  const i = Math.floor(x);
  const f = x - i;
  const u = f * f * (3 - 2 * f);
  return rnd(seed, i) * (1 - u) + rnd(seed, i + 1) * u;
}

export const round = (v: number, digits = 1): number => +v.toFixed(digits);
export const sec = (ms: number): number => Math.floor(ms / 1000);

const pad = (n: number): string => String(n).padStart(2, "0");
export const clock = (ms: number): string => {
  const d = new Date(ms);
  return `${pad(d.getHours())}:${pad(d.getMinutes())}`;
};
export const dateOf = (ms: number): string => {
  const d = new Date(ms);
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
};
export const stamp = (ms: number): string => `${dateOf(ms)} ${clock(ms)}:${pad(new Date(ms).getSeconds())}`;

/** How busy the home is at this time of day, 0.2 at night to about 1 in the evening. */
export function busy(ms: number): number {
  const d = new Date(ms);
  const h = d.getHours() + d.getMinutes() / 60;
  return 0.18 + 0.82 * Math.exp(-((h - 21) ** 2) / 18) + 0.38 * Math.exp(-((h - 12) ** 2) / 10);
}

export const wait = (ms: number): Promise<void> => new Promise((resolve) => setTimeout(resolve, ms));
