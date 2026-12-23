export type Rng = () => number;

interface Tones {
  base: readonly [string, string];
  /** RGB triplets, from the leading hue to the accent. */
  hues: readonly [string, string, string];
}

/** Kept pale: the card is the subject, the backdrop only sets a mood. Each colourway carries its own light and dark version so the card theme always sits on a matching backdrop. */
const COLORWAYS: Record<"light" | "dark", readonly Tones[]> = {
  light: [
    { base: ["#f3f7fd", "#eaf2f8"], hues: ["64, 146, 255", "52, 190, 140", "120, 200, 250"] },
    { base: ["#fcf8f6", "#faf2f1"], hues: ["255, 150, 110", "240, 110, 140", "255, 205, 130"] },
    { base: ["#f2faf8", "#e8f4f6"], hues: ["40, 190, 170", "60, 140, 230", "150, 225, 170"] },
    { base: ["#f6f5fd", "#edf0fb"], hues: ["130, 130, 250", "90, 180, 250", "240, 160, 210"] },
    { base: ["#faf9f5", "#f6f4ee"], hues: ["245, 185, 80", "120, 185, 130", "250, 150, 100"] },
    { base: ["#f4f6fa", "#eaeef4"], hues: ["110, 135, 170", "90, 170, 200", "190, 175, 200"] },
  ],
  dark: [
    { base: ["#0e1522", "#080c14"], hues: ["45, 120, 255", "30, 180, 120", "40, 150, 220"] },
    { base: ["#1e1216", "#110a10"], hues: ["230, 100, 70", "190, 60, 110", "220, 150, 70"] },
    { base: ["#091a1b", "#060e14"], hues: ["20, 170, 150", "40, 110, 210", "90, 190, 120"] },
    { base: ["#131327", "#0a0b17"], hues: ["100, 95, 235", "50, 140, 225", "190, 90, 170"] },
    { base: ["#1b160c", "#0e0d0a"], hues: ["205, 145, 45", "80, 145, 90", "205, 100, 55"] },
    { base: ["#141820", "#0a0c10"], hues: ["95, 120, 160", "60, 135, 165", "135, 120, 150"] },
  ],
};

const between = (rng: Rng, min: number, max: number) => min + rng() * (max - min);

function glow(ctx: CanvasRenderingContext2D, w: number, h: number, rgb: string, x: number, y: number, r: number, alpha: number) {
  const g = ctx.createRadialGradient(x, y, 0, x, y, r);
  // Eased stops: a two-stop radial leaves a visible disc edge.
  for (const [at, k] of [[0, 1], [0.25, 0.64], [0.5, 0.32], [0.75, 0.1], [1, 0]] as const) g.addColorStop(at, `rgba(${rgb}, ${(alpha * k).toFixed(3)})`);
  ctx.fillStyle = g;
  ctx.fillRect(0, 0, w, h);
}

type Layout = (ctx: CanvasRenderingContext2D, w: number, h: number, t: Tones, rng: Rng, k: number) => void;

/** Broad folds crossing the canvas, like lit silk. */
const folds: Layout = (ctx, w, h, t, rng, k) => {
  const rise = between(rng, 0.25, 0.6) * h * (rng() < 0.5 ? -1 : 1);
  const start = between(rng, 0.05, 0.3) * h + Math.max(0, -rise);
  const bend = between(rng, 0.12, 0.26) * h;
  for (let i = 0; i < 4; i++) {
    const y = start + i * h * 0.17;
    ctx.beginPath();
    ctx.moveTo(0, y);
    ctx.bezierCurveTo(w * 0.35, y - bend, w * 0.6, y + rise + bend, w, y + rise);
    ctx.lineTo(w, y + rise + h * 0.3);
    ctx.bezierCurveTo(w * 0.6, y + rise + bend + h * 0.36, w * 0.35, y - bend + h * 0.24, 0, y + h * 0.3);
    ctx.closePath();
    const g = ctx.createLinearGradient(0, y - bend, w * 0.25, y + h * 0.36);
    g.addColorStop(0, `rgba(${t.hues[i % 3]}, ${0.035 * k})`);
    g.addColorStop(1, `rgba(${t.hues[i % 3]}, 0)`);
    ctx.fillStyle = g;
    ctx.fill();
  }
};

/** Large rings opening from one corner. */
const rings: Layout = (ctx, w, h, t, rng, k) => {
  const x = rng() < 0.5 ? between(rng, -0.05, 0.12) * w : between(rng, 0.88, 1.05) * w;
  const y = rng() < 0.5 ? between(rng, -0.05, 0.1) * h : between(rng, 0.9, 1.05) * h;
  const step = between(rng, 0.15, 0.2) * w;
  for (let i = 6; i >= 1; i--) {
    const r = step * i * (1 + i * 0.06);
    const g = ctx.createRadialGradient(x, y, r * 0.55, x, y, r);
    g.addColorStop(0, `rgba(${t.hues[i % 3]}, 0)`);
    g.addColorStop(1, `rgba(${t.hues[i % 3]}, ${0.025 * k})`);
    ctx.fillStyle = g;
    ctx.beginPath();
    ctx.arc(x, y, r, 0, Math.PI * 2);
    ctx.fill();
  }
};

/** Layered ridges rising from the bottom edge. */
const ridges: Layout = (ctx, w, h, t, rng, k) => {
  for (let i = 0; i < 5; i++) {
    const y = h * (0.3 + i * 0.15);
    const a = between(rng, 0.05, 0.12) * h * (rng() < 0.5 ? -1 : 1);
    ctx.beginPath();
    ctx.moveTo(0, y + a);
    ctx.bezierCurveTo(w * between(rng, 0.2, 0.4), y - a * 1.6, w * between(rng, 0.6, 0.8), y + a * 1.6, w, y - a);
    ctx.lineTo(w, h);
    ctx.lineTo(0, h);
    ctx.closePath();
    const g = ctx.createLinearGradient(0, y - Math.abs(a), 0, y + h * 0.42);
    g.addColorStop(0, `rgba(${t.hues[i % 3]}, ${0.035 * k})`);
    g.addColorStop(1, `rgba(${t.hues[i % 3]}, ${0.005 * k})`);
    ctx.fillStyle = g;
    ctx.fill();
  }
};

/** Colour only, no shapes. */
const mist: Layout = (ctx, w, h, t, rng, k) => {
  for (const rgb of t.hues) glow(ctx, w, h, rgb, between(rng, 0, 1) * w, between(rng, 0, 1) * h, between(rng, 0.5, 0.8) * w, 0.045 * k);
};

const LAYOUTS: readonly Layout[] = [mist, folds, rings, ridges];

export const BACKDROP_COUNT = COLORWAYS.light.length * LAYOUTS.length;

/** Picks any backdrop except the previous one, so two exports in a row never look the same. */
export function pickBackdrop(previous: number | null, rng: Rng = Math.random): number {
  if (previous == null) return Math.floor(rng() * BACKDROP_COUNT);
  const next = Math.floor(rng() * (BACKDROP_COUNT - 1));
  return next >= previous ? next + 1 : next;
}

export function drawBackdrop(ctx: CanvasRenderingContext2D, w: number, h: number, theme: "light" | "dark", index: number, rng: Rng = Math.random) {
  const ways = COLORWAYS[theme];
  const tones = ways[index % ways.length];
  const layout = LAYOUTS[Math.floor(index / ways.length) % LAYOUTS.length];
  const k = theme === "dark" ? 0.9 : 1;

  const tilt = between(rng, 0.2, 0.8);
  const base = ctx.createLinearGradient(w * tilt, 0, w * (1 - tilt), h);
  base.addColorStop(0, tones.base[0]);
  base.addColorStop(1, tones.base[1]);
  ctx.fillStyle = base;
  ctx.fillRect(0, 0, w, h);

  // Two opposite corners carry the main hues; which pair is chance.
  const flip = rng() < 0.5;
  const x = (at: number) => (flip ? 1 - at : at) * w;
  glow(ctx, w, h, tones.hues[0], x(between(rng, -0.05, 0.15)), h * between(rng, 0, 0.18), w * between(rng, 0.85, 1.05), 0.11 * k);
  glow(ctx, w, h, tones.hues[1], x(between(rng, 0.85, 1.05)), h * between(rng, 0.82, 1), w * between(rng, 0.8, 1), 0.1 * k);
  layout(ctx, w, h, tones, rng, k);
}
