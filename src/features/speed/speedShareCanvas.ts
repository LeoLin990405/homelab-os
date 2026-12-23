import { tr } from "../../i18n/index.ts";
import type { CurvePoint } from "./speedCurve";
import { drawBackdrop } from "./speedPosterBackdrop";
import type { ShareCarrierId, SpeedShareMeta } from "./speedShareMeta";

function roundRectPath(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number) {
  const rr = Math.min(r, w / 2, h / 2);
  ctx.beginPath();
  ctx.moveTo(x + rr, y);
  ctx.arcTo(x + w, y, x + w, y + h, rr);
  ctx.arcTo(x + w, y + h, x, y + h, rr);
  ctx.arcTo(x, y + h, x, y, rr);
  ctx.arcTo(x, y, x + w, y, rr);
  ctx.closePath();
}

function truncateText(ctx: CanvasRenderingContext2D, text: string, maxW: number): string {
  if (ctx.measureText(text).width <= maxW) return text;
  let out = text;
  while (out.length > 1 && ctx.measureText(`${out}…`).width > maxW) out = out.slice(0, -1);
  return `${out}…`;
}

function fillCircle(ctx: CanvasRenderingContext2D, x: number, y: number, r: number, color: string) {
  ctx.fillStyle = color;
  ctx.beginPath();
  ctx.arc(x, y, r, 0, Math.PI * 2);
  ctx.fill();
}

function fillRects(ctx: CanvasRenderingContext2D, rects: Array<[string, number, number, number, number]>) {
  for (const [color, x, y, w, h] of rects) {
    ctx.fillStyle = color;
    ctx.fillRect(x, y, w, h);
  }
}

function fillPoly(ctx: CanvasRenderingContext2D, pts: Array<[number, number]>, color: string) {
  ctx.fillStyle = color;
  ctx.beginPath();
  pts.forEach(([x, y], i) => (i === 0 ? ctx.moveTo(x, y) : ctx.lineTo(x, y)));
  ctx.closePath();
  ctx.fill();
}

const CHINA_TELECOM_RIBBON =
  "M90 31C56 40 20 68 20 96C20 120 52 134 98 128C152 121 236 90 236 47C236 25 210 14 172 15C192 24 202 36 196 50C188 70 140 94 96 97C68 99 54 90 56 76C58 61 73 46 92 38L90 31Z";
const CHINA_TELECOM_HOOK =
  "M164 47C158 26 144 16 128 17C108 18 92 42 86 82C80 124 84 174 96 204C106 226 128 232 148 218C164 206 174 182 178 148L158 146C153 172 145 188 135 191C124 194 118 180 116 154C114 125 117 85 124 62C129 45 137 39 144 43C149 46 152 51 155 55L164 47Z";

function drawIspBrandLogo(ctx: CanvasRenderingContext2D, carrierId: ShareCarrierId, cx: number, cy: number, size: number, isDark: boolean) {
  ctx.save();
  if (carrierId === "telecom" && typeof Path2D !== "undefined") {
    ctx.translate(cx - size / 2, cy - size / 2);
    ctx.scale(size / 256, size / 256);
    const g1 = ctx.createLinearGradient(20, 108, 236, 28);
    g1.addColorStop(0, isDark ? "#1a73e8" : "#004CB0");
    g1.addColorStop(0.5, "#0084F4");
    g1.addColorStop(1, "#29B6FF");
    ctx.fillStyle = g1;
    ctx.fill(new Path2D(CHINA_TELECOM_RIBBON));
    const g2 = ctx.createLinearGradient(36, 24, 216, 224);
    g2.addColorStop(0, "#1AA3FF");
    g2.addColorStop(0.55, "#0066D6");
    g2.addColorStop(1, isDark ? "#0b57c4" : "#0047A8");
    ctx.fillStyle = g2;
    ctx.fill(new Path2D(CHINA_TELECOM_HOOK));
  } else if (carrierId === "unicom" && typeof Path2D !== "undefined") {
    ctx.translate(cx - size / 2, cy - size / 2);
    ctx.scale(size / 24, size / 24);
    ctx.strokeStyle = "#E60012";
    ctx.lineWidth = 2;
    ctx.lineJoin = "round";
    ctx.lineCap = "round";
    ctx.stroke(new Path2D("M12 4.5L15.6 8.1L12 11.7L8.4 8.1L12 4.5ZM12 12.3L15.6 15.9L12 19.5L8.4 15.9L12 12.3Z"));
    ctx.stroke(new Path2D("M5.8 12L8.9 8.9M18.2 12L15.1 8.9M5.8 12L8.9 15.1M18.2 12L15.1 15.1"));
  } else if (carrierId === "mobile" && typeof Path2D !== "undefined") {
    ctx.translate(cx - size / 2, cy - size / 2);
    ctx.scale(size / 24, size / 24);
    ctx.lineWidth = 2.4;
    ctx.lineCap = "round";
    ctx.strokeStyle = "#0085D0";
    ctx.stroke(new Path2D("M4.5 11C6.8 7.6 10.4 6.8 13.8 8.9C15.8 10.1 17.6 10.4 19.5 9.1"));
    ctx.strokeStyle = "#8DC63F";
    ctx.stroke(new Path2D("M4.5 14.8C6.9 13.4 9.4 13.6 11.6 15C14.3 16.8 17.3 16.1 19.5 13.2"));
  } else {
    const r = size / 2;
    roundRectPath(ctx, cx - r, cy - r, size, size, 8);
    ctx.fillStyle = isDark ? "rgba(59, 139, 255, 0.16)" : "rgba(0, 111, 255, 0.10)";
    ctx.fill();
    ctx.fillStyle = isDark ? "#60a5fa" : "#006fff";
    ctx.font = '700 11px -apple-system, BlinkMacSystemFont, "SF Pro Text", sans-serif';
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    ctx.fillText("ISP", cx, cy + 0.5);
  }
  ctx.restore();
}

function drawClientDeviceGlyph(ctx: CanvasRenderingContext2D, cx: number, cy: number, isDark: boolean) {
  ctx.save();
  roundRectPath(ctx, cx - 12, cy - 9, 24, 15, 2.2);
  ctx.fillStyle = isDark ? "#333741" : "#1f2937";
  ctx.fill();
  roundRectPath(ctx, cx - 10.2, cy - 7.2, 20.4, 11.4, 1.1);
  ctx.fillStyle = isDark ? "#4a5568" : "#3b82f6";
  ctx.fill();
  roundRectPath(ctx, cx - 15, cy + 6.6, 30, 2.6, 1.3);
  ctx.fillStyle = isDark ? "#6b7280" : "#9ca3af";
  ctx.fill();
  ctx.restore();
}

function drawMicroDotLine(ctx: CanvasRenderingContext2D, x1: number, x2: number, y: number, color: string) {
  const span = x2 - x1;
  if (span < 4) return;
  const step = 4.0;
  const count = Math.max(2, Math.floor(span / step) + 1);
  const startX = x1 + (span - (count - 1) * step) / 2;
  ctx.save();
  for (let i = 0; i < count; i++) fillCircle(ctx, startX + i * step, y, 0.98, color);
  ctx.restore();
}

const H_TRICOLORS: Record<string, [string, string, string]> = {
  DE: ["#161616", "#DD0000", "#FFCE00"],
  NL: ["#AE1C28", "#FFFFFF", "#21468B"],
};

function drawVectorCircleFlag(ctx: CanvasRenderingContext2D, code: string | null, cx: number, cy: number, r: number, isDark: boolean) {
  const x0 = cx - r;
  const y0 = cy - r;
  const d = r * 2;
  const cc = (code || "OTHER").toUpperCase();

  ctx.save();
  ctx.beginPath();
  ctx.arc(cx, cy, r, 0, Math.PI * 2);
  ctx.clip();

  if (cc === "US") {
    const sh = d / 13;
    for (let i = 0; i < 13; i++) fillRects(ctx, [[i % 2 === 0 ? "#C81E32" : "#FFFFFF", x0, y0 + i * sh, d, sh + 0.35]]);
    const cw = d * 0.52;
    const ch = sh * 7;
    fillRects(ctx, [["#1E3A7A", x0, y0, cw, ch]]);
    for (let ry = 0; ry < 4; ry++) {
      for (let rx = 0; rx < 4; rx++) {
        fillCircle(ctx, x0 + 2.7 + rx * ((cw - 4.4) / 3), y0 + 2.3 + ry * ((ch - 4.2) / 3), 0.58, "#FFFFFF");
      }
    }
  } else if (cc === "JP") {
    fillRects(ctx, [["#FFFFFF", x0, y0, d, d]]);
    fillCircle(ctx, cx, cy, r * 0.52, "#BC002D");
  } else if (cc === "HK") {
    fillRects(ctx, [["#DE2910", x0, y0, d, d]]);
    ctx.fillStyle = "#FFFFFF";
    for (let i = 0; i < 5; i++) {
      const a = (i * Math.PI * 2) / 5 - Math.PI / 2;
      ctx.beginPath();
      ctx.ellipse(cx + Math.cos(a) * (r * 0.34), cy + Math.sin(a) * (r * 0.34), r * 0.22, r * 0.12, a, 0, Math.PI * 2);
      ctx.fill();
    }
    fillCircle(ctx, cx, cy, r * 0.1, "#DE2910");
  } else if (cc === "SG") {
    fillRects(ctx, [["#EF3340", x0, y0, d, r], ["#FFFFFF", x0, cy, d, r]]);
    fillCircle(ctx, cx - r * 0.28, cy - r * 0.44, r * 0.28, "#FFFFFF");
    fillCircle(ctx, cx - r * 0.16, cy - r * 0.44, r * 0.23, "#EF3340");
    for (let i = 0; i < 5; i++) {
      const a = (i * Math.PI * 2) / 5 - Math.PI / 2;
      fillCircle(ctx, cx + r * 0.1 + Math.cos(a) * (r * 0.16), cy - r * 0.44 + Math.sin(a) * (r * 0.16), 0.72, "#FFFFFF");
    }
  } else if (cc === "TW") {
    fillRects(ctx, [["#E01B24", x0, y0, d, d], ["#002395", x0, y0, r * 1.1, r * 1.05]]);
    fillCircle(ctx, x0 + r * 0.62, y0 + r * 0.56, r * 0.24, "#FFFFFF");
  } else if (cc === "KR") {
    fillRects(ctx, [["#FFFFFF", x0, y0, d, d]]);
    ctx.fillStyle = "#CD2E3A";
    ctx.beginPath();
    ctx.arc(cx, cy, r * 0.46, Math.PI, 0);
    ctx.fill();
    ctx.fillStyle = "#0047A0";
    ctx.beginPath();
    ctx.arc(cx, cy, r * 0.46, 0, Math.PI);
    ctx.fill();
    fillCircle(ctx, cx - r * 0.23, cy, r * 0.23, "#CD2E3A");
    fillCircle(ctx, cx + r * 0.23, cy, r * 0.23, "#0047A0");
  } else if (cc === "GB") {
    fillRects(ctx, [["#012169", x0, y0, d, d]]);
    for (const [col, lw] of [["#FFFFFF", r * 0.34], ["#C8102E", r * 0.14]] as const) {
      ctx.strokeStyle = col;
      ctx.lineWidth = lw;
      ctx.beginPath();
      ctx.moveTo(x0, y0);
      ctx.lineTo(x0 + d, y0 + d);
      ctx.moveTo(x0 + d, y0);
      ctx.lineTo(x0, y0 + d);
      ctx.stroke();
    }
    fillRects(ctx, [
      ["#FFFFFF", cx - r * 0.26, y0, r * 0.52, d], ["#FFFFFF", x0, cy - r * 0.26, d, r * 0.52],
      ["#C8102E", cx - r * 0.15, y0, r * 0.3, d], ["#C8102E", x0, cy - r * 0.15, d, r * 0.3],
    ]);
  } else if (cc in H_TRICOLORS) {
    const [c0, c1, c2] = H_TRICOLORS[cc];
    fillRects(ctx, [[c0, x0, y0, d, d / 3 + 0.3], [c1, x0, y0 + d / 3, d, d / 3 + 0.3], [c2, x0, y0 + (2 * d) / 3, d, d / 3 + 0.3]]);
  } else if (cc === "FR") {
    fillRects(ctx, [["#002395", x0, y0, d / 3 + 0.3, d], ["#FFFFFF", x0 + d / 3, y0, d / 3 + 0.3, d], ["#ED2939", x0 + (2 * d) / 3, y0, d / 3 + 0.3, d]]);
  } else if (cc === "CA") {
    fillRects(ctx, [["#D80621", x0, y0, d * 0.28, d], ["#D80621", x0 + d * 0.72, y0, d * 0.28, d], ["#FFFFFF", x0 + d * 0.28, y0, d * 0.44, d]]);
    fillPoly(ctx, [[cx, cy - r * 0.42], [cx + r * 0.26, cy + r * 0.12], [cx, cy + r * 0.36], [cx - r * 0.26, cy + r * 0.12]], "#D80621");
  } else if (cc === "AU") {
    fillRects(ctx, [
      ["#00008B", x0, y0, d, d], ["#FFFFFF", x0, y0 + r * 0.42, r, r * 0.22], ["#FFFFFF", x0 + r * 0.42, y0, r * 0.22, r],
      ["#C8102E", x0, y0 + r * 0.47, r, r * 0.12], ["#C8102E", x0 + r * 0.47, y0, r * 0.12, r],
    ]);
    for (const [dx, dy] of [[0.45, -0.35], [0.58, 0.15], [0.22, 0.42], [0.46, 0.48]]) fillCircle(ctx, cx + r * dx, cy + r * dy, 1.1, "#FFFFFF");
  } else if (cc === "PH") {
    fillRects(ctx, [["#0038A8", x0, y0, d, r], ["#CE1126", x0, cy, d, r]]);
    fillPoly(ctx, [[x0, y0], [cx + r * 0.1, cy], [x0, y0 + d]], "#FFFFFF");
    fillCircle(ctx, x0 + r * 0.48, cy, r * 0.22, "#FCD116");
  } else {
    fillRects(ctx, [[isDark ? "#232a36" : "#eef4ff", x0, y0, d, d]]);
    ctx.strokeStyle = isDark ? "#60a5fa" : "#006fff";
    ctx.lineWidth = 1.25;
    ctx.beginPath();
    ctx.arc(cx, cy, r * 0.62, 0, Math.PI * 2);
    ctx.stroke();
    ctx.beginPath();
    ctx.ellipse(cx, cy, r * 0.3, r * 0.62, 0, 0, Math.PI * 2);
    ctx.stroke();
    ctx.beginPath();
    ctx.moveTo(cx - r * 0.62, cy);
    ctx.lineTo(cx + r * 0.62, cy);
    ctx.stroke();
  }
  ctx.restore();

  ctx.save();
  ctx.beginPath();
  ctx.arc(cx, cy, r, 0, Math.PI * 2);
  ctx.strokeStyle = isDark ? "rgba(255, 255, 255, 0.20)" : "rgba(15, 23, 42, 0.13)";
  ctx.lineWidth = 0.85;
  ctx.stroke();
  ctx.restore();
}

function drawN150GatewayGlyph(ctx: CanvasRenderingContext2D, cx: number, cy: number, isDark: boolean, scale = 1) {
  ctx.save();
  ctx.translate(cx, cy);
  ctx.scale(scale, scale);
  const w = 36;
  const topH = 8.5;
  const frontH = 11.5;
  const left = -w / 2;
  const top = -(topH + frontH) / 2;
  const inset = 3.2;

  ctx.shadowColor = isDark ? "rgba(0, 0, 0, 0.55)" : "rgba(15, 23, 42, 0.22)";
  ctx.shadowBlur = 7;
  ctx.shadowOffsetY = 3;
  const lidGrad = ctx.createLinearGradient(left, top, left + w, top + topH);
  lidGrad.addColorStop(0, "#5c6066");
  lidGrad.addColorStop(0.5, "#3a3d42");
  lidGrad.addColorStop(1, "#27292e");
  fillPoly(ctx, [[left + inset, top], [left + w - inset, top], [left + w, top + topH], [left, top + topH]], "#3a3d42");
  ctx.fillStyle = lidGrad;
  ctx.fill();
  ctx.shadowColor = "transparent";

  ctx.strokeStyle = "rgba(255, 255, 255, 0.16)";
  ctx.lineWidth = 0.7;
  ctx.beginPath();
  ctx.ellipse(0, top + topH * 0.52, 7.5, 2.2, 0, 0, Math.PI * 2);
  ctx.stroke();

  roundRectPath(ctx, left, top + topH - 0.5, w, frontH + 0.5, 2.4);
  const faceGrad = ctx.createLinearGradient(left, top + topH, left, top + topH + frontH);
  faceGrad.addColorStop(0, "#2f3136");
  faceGrad.addColorStop(1, "#18191c");
  ctx.fillStyle = faceGrad;
  ctx.fill();
  ctx.strokeStyle = isDark ? "rgba(255, 255, 255, 0.16)" : "rgba(15, 23, 42, 0.22)";
  ctx.lineWidth = 0.8;
  ctx.stroke();

  ctx.strokeStyle = "rgba(255, 255, 255, 0.22)";
  ctx.lineWidth = 0.7;
  ctx.beginPath();
  ctx.moveTo(left + 1, top + topH);
  ctx.lineTo(left + w - 1, top + topH);
  ctx.stroke();

  const portY = top + topH + 3.4;
  for (let i = 0; i < 4; i++) {
    const px = left + 8.5 + i * 6.1;
    fillRects(ctx, [["#111215", px, portY, 4.6, 4.6]]);
    ctx.strokeStyle = "#8a9099";
    ctx.lineWidth = 0.65;
    ctx.strokeRect(px, portY, 4.6, 4.6);
    if (i < 2) fillRects(ctx, [["#22c55e", px + 0.6, portY + 0.6, 1.2, 1.2], ["#f59e0b", px + 2.8, portY + 0.6, 1.2, 1.2]]);
  }

  fillCircle(ctx, left + 4.4, portY + 2.3, 1.5, "#0b0c0e");
  ctx.strokeStyle = "#9ca3af";
  ctx.lineWidth = 0.6;
  ctx.beginPath();
  ctx.arc(left + 4.4, portY + 2.3, 1.5, 0, Math.PI * 2);
  ctx.stroke();
  ctx.restore();
}

/** RJ45 socket: HomeLab itself is always on a cable. */
function drawEthernetGlyph(ctx: CanvasRenderingContext2D, x: number, y: number, size: number, color: string) {
  if (typeof Path2D === "undefined") return;
  ctx.save();
  ctx.translate(x, y - size / 2);
  ctx.scale(size / 24, size / 24);
  ctx.translate(-1, 0);
  ctx.strokeStyle = color;
  ctx.lineWidth = 2.2;
  ctx.lineJoin = "round";
  ctx.lineCap = "round";
  ctx.stroke(new Path2D("M15 20L18 17H20A2 2 0 0 0 22 15V6A2 2 0 0 0 20 4H4A2 2 0 0 0 2 6V15A2 2 0 0 0 4 17H6L9 20ZM6 8V10M10 8V10M14 8V10M18 8V10"));
  ctx.restore();
}

const SANS = '-apple-system, BlinkMacSystemFont, "SF Pro Text", "SF Pro Display", "PingFang SC", "Helvetica Neue", sans-serif';

const PALETTES = {
  light: {
    card: "#ffffff", edge: "rgba(15, 23, 42, 0.06)",
    ink: "#14161a", ink2: "#4e5665", ink3: "#6b7382", up: "#006fff", down: "#16a34a",
    shadowFar: "rgba(24, 52, 98, 0.20)", shadowNear: "rgba(24, 52, 98, 0.10)",
  },
  dark: {
    card: "#1b1c20", edge: "rgba(255, 255, 255, 0.09)",
    ink: "#f2f3f5", ink2: "#989ea8", ink3: "#868c97", up: "#3b8bff", down: "#22c55e",
    shadowFar: "rgba(0, 0, 0, 0.55)", shadowNear: "rgba(0, 0, 0, 0.35)",
  },
} as const;

export type ShareTheme = keyof typeof PALETTES;
type Palette = (typeof PALETTES)[ShareTheme];

const PAD = 24;
const LINE_Y = 146;
const HERO_H = 200;
const TREND_H = 108;
const ROW_H = 36;
const CARD_R = 20;
const POSTER_CARD_W = 420;
const POSTER_MARGIN = 60;
/** 3240 px wide. The tallest card stays under the 16.7 MP canvas limit of iOS Safari. */
const POSTER_SCALE = 6;

const hasTrend = (meta: SpeedShareMeta) => meta.up.curve.length > 1 || meta.down.curve.length > 1;

/** Records without samples keep the trend's space, so every picture has the same height. */
function cardHeight(meta: SpeedShareMeta): number {
  return HERO_H + meta.rows.length * ROW_H + TREND_H;
}

function text(
  ctx: CanvasRenderingContext2D,
  value: string,
  x: number,
  y: number,
  opts: { size: number; weight?: number; color: string; align?: CanvasTextAlign; maxW?: number },
): number {
  ctx.font = `${opts.weight ?? 400} ${opts.size}px ${SANS}`;
  ctx.fillStyle = opts.color;
  ctx.textAlign = opts.align ?? "left";
  ctx.textBaseline = "alphabetic";
  const shown = opts.maxW ? truncateText(ctx, value, opts.maxW) : value;
  ctx.fillText(shown, x, y);
  return ctx.measureText(shown).width;
}

/** Monotone cubic: smooth, passes every point, never overshoots a measured value. */
function traceMonotone(ctx: CanvasRenderingContext2D, pts: Array<[number, number]>) {
  const n = pts.length;
  const slope: number[] = [];
  for (let i = 0; i < n - 1; i++) slope.push((pts[i + 1][1] - pts[i][1]) / (pts[i + 1][0] - pts[i][0]));
  const m = pts.map((_, i) => {
    if (i === 0) return slope[0];
    if (i === n - 1) return slope[n - 2];
    const a = slope[i - 1];
    const b = slope[i];
    return a * b <= 0 ? 0 : (2 * a * b) / (a + b);
  });
  ctx.moveTo(pts[0][0], pts[0][1]);
  for (let i = 0; i < n - 1; i++) {
    const h = (pts[i + 1][0] - pts[i][0]) / 3;
    ctx.bezierCurveTo(pts[i][0] + h, pts[i][1] + m[i] * h, pts[i + 1][0] - h, pts[i + 1][1] - m[i + 1] * h, pts[i + 1][0], pts[i + 1][1]);
  }
}

/**
 * Both directions in one plot that closes the card, aligned with the rows above. Each is scaled to its own range because only the trend matters;
 * the faster one takes the upper lane so the two lines stay readable.
 */
function drawTrend(ctx: CanvasRenderingContext2D, meta: SpeedShareMeta, y: number, w: number, pal: Palette) {
  const h = TREND_H - 36;
  const laneH = h * 0.56;
  const last = (c: CurvePoint[]) => c[c.length - 1]?.v ?? 0;
  const upOnTop = last(meta.up.curve) > last(meta.down.curve);
  const lanes = [
    { curve: meta.up.curve, color: pal.up, top: upOnTop ? y : y + h - laneH },
    { curve: meta.down.curve, color: pal.down, top: upOnTop ? y + h - laneH : y },
  ];
  for (const { curve, color, top } of lanes) {
    if (curve.length < 2) continue;
    const values = curve.map((p) => p.v);
    const min = Math.min(...values);
    const range = Math.max(...values) - min || 1;
    // A nearly constant rate keeps a nearly flat line instead of being stretched into noise.
    const swing = laneH * Math.min(1, 0.35 + range / (min + range));
    const pts = curve.map((p): [number, number] => [PAD + p.t * (w - PAD * 2), top + 2 + (1 - (p.v - min) / range) * (swing - 4)]);
    ctx.save();
    ctx.beginPath();
    traceMonotone(ctx, pts);
    ctx.lineTo(w - PAD, y + h);
    ctx.lineTo(PAD, y + h);
    ctx.closePath();
    const fill = ctx.createLinearGradient(0, top, 0, y + h);
    fill.addColorStop(0, `${color}16`);
    fill.addColorStop(1, `${color}00`);
    ctx.fillStyle = fill;
    ctx.fill();
    ctx.beginPath();
    traceMonotone(ctx, pts);
    ctx.strokeStyle = color;
    ctx.lineWidth = 1.75;
    ctx.lineJoin = "round";
    ctx.lineCap = "round";
    ctx.stroke();
    ctx.restore();
  }
}

/** Upload and download on one line, centred on `x`. */
function drawRatePair(
  ctx: CanvasRenderingContext2D,
  parts: Array<[string, string]>,
  x: number,
  y: number,
  opts: { size: number; weight: number; gap: number; maxW: number },
) {
  const widthAt = (px: number) => {
    ctx.font = `${opts.weight} ${px}px ${SANS}`;
    return parts.reduce((sum, [label]) => sum + ctx.measureText(label).width, 0) + opts.gap * (parts.length - 1);
  };
  let size = opts.size;
  while (size > 11 && widthAt(size) > opts.maxW) size -= 1;
  const total = widthAt(size);
  let cursor = x - total / 2;
  for (const [label, color] of parts) cursor += text(ctx, label, cursor, y, { size, weight: opts.weight, color }) + opts.gap;
}

function drawRoute(ctx: CanvasRenderingContext2D, meta: SpeedShareMeta, w: number, isDark: boolean, pal: Palette) {
  const left = PAD + 16;
  const right = w - PAD - 16;
  if (meta.kind === "lan") drawClientDeviceGlyph(ctx, left + 2, LINE_Y, isDark);
  else drawIspBrandLogo(ctx, meta.carrierId, left, LINE_Y, 26, isDark);

  if (meta.kind === "proxy") {
    drawN150GatewayGlyph(ctx, w / 2, LINE_Y, isDark, 0.9);
    drawVectorCircleFlag(ctx, meta.regionCode, right, LINE_Y, 12, isDark);
    drawMicroDotLine(ctx, left + 20, w / 2 - 23, LINE_Y, pal.up);
    drawMicroDotLine(ctx, w / 2 + 23, right - 19, LINE_Y, pal.up);
    return;
  }
  drawN150GatewayGlyph(ctx, right - 4, LINE_Y, isDark, 1.05);
  drawMicroDotLine(ctx, left + (meta.kind === "lan" ? 24 : 20), right - 29, LINE_Y, pal.up);
}

function drawCardContent(ctx: CanvasRenderingContext2D, meta: SpeedShareMeta, theme: ShareTheme, w: number) {
  const pal = PALETTES[theme];
  drawEthernetGlyph(ctx, PAD, 30.5, 18, pal.down);
  text(ctx, meta.title, PAD + 24, 36, { size: 15, weight: 600, color: pal.ink });
  text(ctx, meta.timestamp, w - PAD, 36, { size: 12, color: pal.ink3, align: "right" });
  text(ctx, meta.routeLine, PAD, 58, { size: 12, color: pal.ink2, maxW: w - PAD * 2 });

  drawRoute(ctx, meta, w, theme === "dark", pal);
  drawRatePair(ctx, [[`↑ ${meta.up.value}`, pal.up], [`↓ ${meta.down.value}`, pal.down]], w / 2, LINE_Y - 38, {
    size: 17, weight: 600, gap: 20, maxW: w - PAD * 2 - 12,
  });
  text(ctx, `${meta.latency}    ${meta.secondary}`, w / 2, LINE_Y + 34, { size: 13, color: pal.ink2, align: "center" });

  if (hasTrend(meta)) drawTrend(ctx, meta, cardHeight(meta) - TREND_H + 14, w, pal);
  else text(ctx, tr("无过程数据"), w / 2, cardHeight(meta) - TREND_H / 2 + 4, { size: 12, color: pal.ink3, align: "center" });
  meta.rows.forEach((row, i) => {
    const y = HERO_H + i * ROW_H + 23;
    const color = row.tone === "down" ? pal.down : row.tone ? pal.up : pal.ink;
    text(ctx, row.label, PAD, y, { size: 14, color: pal.ink3 });
    text(ctx, row.value, w - PAD, y, { size: 14, color, align: "right", maxW: w - PAD * 2 - 90 });
  });
}

/** On-screen card, drawn at the dialog's own width so text keeps its designed size. */
export function drawSpeedDetail(canvas: HTMLCanvasElement, meta: SpeedShareMeta, theme: ShareTheme, width: number, scale: number) {
  const h = cardHeight(meta);
  canvas.width = Math.round(width * scale);
  canvas.height = Math.round(h * scale);
  canvas.style.height = `${h}px`;
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  ctx.scale(scale, scale);
  drawCardContent(ctx, meta, theme, width);
}

/** Exported picture: the same card, rounded and shadowed, over the chosen backdrop. */
export function drawSpeedPoster(canvas: HTMLCanvasElement, meta: SpeedShareMeta, theme: ShareTheme, backdrop: number) {
  const pal = PALETTES[theme];
  const cardH = cardHeight(meta);
  const W = POSTER_CARD_W + POSTER_MARGIN * 2;
  const H = cardH + POSTER_MARGIN * 2;
  canvas.width = W * POSTER_SCALE;
  canvas.height = H * POSTER_SCALE;
  const ctx = canvas.getContext("2d");
  if (!ctx) return;
  ctx.scale(POSTER_SCALE, POSTER_SCALE);

  drawBackdrop(ctx, W, H, theme, backdrop);

  // Canvas shadows ignore the transform, so offsets and blur are given in device pixels.
  for (const [color, blur, dy] of [[pal.shadowFar, 56, 24], [pal.shadowNear, 10, 3]] as const) {
    ctx.save();
    ctx.shadowColor = color;
    ctx.shadowBlur = blur * POSTER_SCALE;
    ctx.shadowOffsetY = dy * POSTER_SCALE;
    ctx.fillStyle = pal.card;
    roundRectPath(ctx, POSTER_MARGIN, POSTER_MARGIN, POSTER_CARD_W, cardH, CARD_R);
    ctx.fill();
    ctx.restore();
  }

  ctx.save();
  roundRectPath(ctx, POSTER_MARGIN, POSTER_MARGIN, POSTER_CARD_W, cardH, CARD_R);
  ctx.clip();
  ctx.translate(POSTER_MARGIN, POSTER_MARGIN);
  drawCardContent(ctx, meta, theme, POSTER_CARD_W);
  ctx.restore();

  roundRectPath(ctx, POSTER_MARGIN + 0.5, POSTER_MARGIN + 0.5, POSTER_CARD_W - 1, cardH - 1, CARD_R - 0.5);
  ctx.strokeStyle = pal.edge;
  ctx.lineWidth = 1;
  ctx.stroke();
}
