export {
  spotlightPath,
  type SpotEdge,
  type SpotNode,
  type SpotPath,
} from "../../components/observe/spotlight";

export function pinchScale(startZoom: number, startDistance: number, distance: number) {
  if (startDistance < 1 || !Number.isFinite(distance)) return startZoom;
  return Math.min(2.5, Math.max(Math.min(startZoom, 0.24), (startZoom * distance) / startDistance));
}

export function isCanvasPinch(canvas: Element, touches: TouchList) {
  return touches.length === 2 && Array.from(touches).every((touch) => canvas.contains(touch.target as Node));
}

export function pinchPair(touches: TouchList) {
  const [a, b] = [touches[0], touches[1]];
  return {
    x: (a.clientX + b.clientX) / 2,
    y: (a.clientY + b.clientY) / 2,
    distance: Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY),
  };
}

export function cubicBezierWithNormal(
  t: number,
  x0: number,
  y0: number,
  cx1: number,
  cy1: number,
  cx2: number,
  cy2: number,
  x3: number,
  y3: number,
): [number, number, number, number] {
  const u = 1 - t;
  const tt = t * t;
  const uu = u * u;
  const uuu = uu * u;
  const ttt = tt * t;
  const x = uuu * x0 + 3 * uu * t * cx1 + 3 * u * tt * cx2 + ttt * x3;
  const y = uuu * y0 + 3 * uu * t * cy1 + 3 * u * tt * cy2 + ttt * y3;
  const dx = 3 * uu * (cx1 - x0) + 6 * u * t * (cx2 - cx1) + 3 * tt * (x3 - cx2);
  const dy = 3 * uu * (cy1 - y0) + 6 * u * t * (cy2 - cy1) + 3 * tt * (y3 - cy2);
  const len = Math.hypot(dx, dy) || 1;
  return [x, y, -dy / len, dx / len];
}

export function bindTouchAndSafariPinch(
  el: HTMLElement,
  getStageRect: () => DOMRect | undefined,
  getZoom: () => number,
  applyZoom: (next: number, focus: { u: number; v: number; x: number; y: number }) => void,
) {
  let start: { zoom: number; distance: number; u: number; v: number } | null = null;
  type SafariGestureEvent = Event & { scale?: number; clientX?: number; clientY?: number };
  let gestureStart: { zoom: number; u: number; v: number; x: number; y: number } | null = null;
  const prevent = (e: Event) => {
    if (e.cancelable) e.preventDefault();
  };
  const begin = (e: TouchEvent) => {
    start = null;
    if (!isCanvasPinch(el, e.touches)) return;
    prevent(e);
    const rect = getStageRect();
    if (!rect) return;
    const { x, y, distance } = pinchPair(e.touches);
    const z = getZoom();
    start = { zoom: z, distance, u: (x - rect.left) / z, v: (y - rect.top) / z };
  };
  const move = (e: TouchEvent) => {
    if (!start || e.touches.length !== 2) return;
    prevent(e);
    const { x, y, distance } = pinchPair(e.touches);
    applyZoom(pinchScale(start.zoom, start.distance, distance), { u: start.u, v: start.v, x, y });
  };
  const end = () => {
    start = null;
  };
  const onGestureStart = (event: Event) => {
    prevent(event);
    if (start) return;
    const g = event as SafariGestureEvent;
    const rect = getStageRect();
    if (!rect) return;
    const vp = el.getBoundingClientRect();
    const x = typeof g.clientX === "number" && g.clientX > 0 ? g.clientX : vp.left + vp.width / 2;
    const y = typeof g.clientY === "number" && g.clientY > 0 ? g.clientY : vp.top + vp.height / 2;
    const z = getZoom();
    gestureStart = { zoom: z, u: (x - rect.left) / z, v: (y - rect.top) / z, x, y };
  };
  const onGestureChange = (event: Event) => {
    prevent(event);
    if (start || !gestureStart) return;
    const g = event as SafariGestureEvent;
    const scale = typeof g.scale === "number" && Number.isFinite(g.scale) ? g.scale : 1;
    applyZoom(Math.min(2.5, Math.max(0.24, +(gestureStart.zoom * scale).toFixed(3))), {
      u: gestureStart.u,
      v: gestureStart.v,
      x: gestureStart.x,
      y: gestureStart.y,
    });
  };
  const onGestureEnd = () => {
    gestureStart = null;
  };

  el.addEventListener("touchstart", begin, { passive: false });
  el.addEventListener("touchmove", move, { passive: false });
  el.addEventListener("touchend", end);
  el.addEventListener("touchcancel", end);
  el.addEventListener("gesturestart", onGestureStart, { passive: false });
  el.addEventListener("gesturechange", onGestureChange, { passive: false });
  el.addEventListener("gestureend", onGestureEnd);
  return () => {
    el.removeEventListener("touchstart", begin);
    el.removeEventListener("touchmove", move);
    el.removeEventListener("touchend", end);
    el.removeEventListener("touchcancel", end);
    el.removeEventListener("gesturestart", onGestureStart);
    el.removeEventListener("gesturechange", onGestureChange);
    el.removeEventListener("gestureend", onGestureEnd);
  };
}
