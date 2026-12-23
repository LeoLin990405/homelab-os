export type WallKind = "load-bearing" | "exterior" | "partition" | "glass";

export interface WallSeg {
  x1: number;
  y1: number;
  x2: number;
  y2: number;
  kind: WallKind;
}

export interface RoomPolyDef {
  id: string;
  poly: Array<[number, number]>;
  adjacent?: string[];
}

export interface ApPinCoord {
  x: number;
  y: number;
}

export type ApCoordsMap = Record<string, ApPinCoord>;

export interface ApNodePin {
  id: string;
  x: number;
  y: number;
  txBoost?: number;
  calibrated?: boolean;
}

export interface FloorplanBoundsMm {
  widthMm: number;
  heightMm: number;
}

export interface FloorplanSurvey {
  id: string;
  xMm: number;
  yMm: number;
  band: "5g" | "2.4g" | string;
  uplinkNode: string;
  ifname: string;
  ssid: string;
  rssiDbm: number;
  noiseDbm: number;
  snrDb: number;
  txPowerDbm: number;
  clientMac: string;
  clientName: string;
  samplesJson: string;
  apXMm: number;
  apYMm: number;
  stale: boolean;
  measuredAt: number;
}

export interface CalibratedSignalSample {
  rssiDbm: number;
  bestAp: string;
  loadWalls: number;
  partWalls: number;
  extWalls: number;
  glassWalls: number;
  source: "calibrated" | "simulated";
}

export interface CalibrationSummary {
  band: "5g" | "2.4g";
  activeCount: number;
  staleCount: number;
  dRefPrimary: number;
  dlOffsetDb: number;
  looMaeDb: number | null;
  mode: "calibrated" | "simulated";
}

export interface CalibratedBandField {
  band: "5g" | "2.4g";
  summary: CalibrationSummary;
  evalPoint: (px: number, py: number, meshEnabled?: boolean) => CalibratedSignalSample;
  roomSurveyCount: Record<string, number>;
  roomSurveyAvgDbm: Record<string, number>;
}

const DEFAULT_GRID_STEP_MM = 200;
const MAX_GRID_CELLS_PER_AXIS = 120;
const SIGMA_MM = 1600;
const CUTOFF_MM = 4800; // 3 * sigma
const PRIOR_W = 0.25;
const RESIDUAL_MIN_DB = -12;
const RESIDUAL_MAX_DB = 22;

export function roomCouplingFactor(roomA: string, roomB: string, rooms?: RoomPolyDef[]): number {
  if (!roomA || !roomB) return 0.35;
  if (roomA === roomB) return 1.0;
  if (rooms && rooms.length > 0) {
    const a = rooms.find((r) => r.id === roomA);
    const b = rooms.find((r) => r.id === roomB);
    if (a?.adjacent?.includes(roomB) || b?.adjacent?.includes(roomA)) {
      return 0.45;
    }
  }
  return 0.15;
}

export function pointInPolygon(px: number, py: number, poly: Array<[number, number]>): boolean {
  let inside = false;
  for (let i = 0, j = poly.length - 1; i < poly.length; j = i++) {
    const [xi, yi] = poly[i];
    const [xj, yj] = poly[j];
    const intersect = yi > py !== yj > py && px < ((xj - xi) * (py - yi)) / (yj - yi + 1e-9) + xi;
    if (intersect) inside = !inside;
  }
  return inside;
}

export function findRoomIdAt(px: number, py: number, rooms: RoomPolyDef[]): string {
  for (let i = 0; i < rooms.length; i++) {
    if (pointInPolygon(px, py, rooms[i].poly)) return rooms[i].id;
  }
  return "";
}

function segmentsIntersect(
  ax: number,
  ay: number,
  bx: number,
  by: number,
  cx: number,
  cy: number,
  dx: number,
  dy: number,
): boolean {
  const ccw = (p1x: number, p1y: number, p2x: number, p2y: number, p3x: number, p3y: number) =>
    (p3y - p1y) * (p2x - p1x) > (p2y - p1y) * (p3x - p1x);
  return (
    ccw(ax, ay, cx, cy, dx, dy) !== ccw(bx, by, cx, cy, dx, dy) &&
    ccw(ax, ay, bx, by, cx, cy) !== ccw(ax, ay, bx, by, dx, dy)
  );
}

/**
 * Estimates downlink (phone RX) offset from AP-measured uplink RSSI (AP RX).
 * AP radios report EIRP TxPower (~31 dBm 5G / ~28 dBm 2.4G); smartphones transmit ~20 dBm
 * with partial AP LNA asymmetry, yielding a bounded +0..+8 dB conversion (typically +6 dB on 5G).
 */
export function computeDownlinkOffsetDb(apTxPowerDbm: number | undefined, band: "5g" | "2.4g"): number {
  const fallbackTx = band === "5g" ? 31 : 28;
  const tx = typeof apTxPowerDbm === "number" && apTxPowerDbm > 10 && apTxPowerDbm <= 36 ? apTxPowerDbm : fallbackTx;
  const baseline = band === "5g" ? 25 : 23;
  return Math.max(0, Math.min(8, Math.round(tx - baseline)));
}

function evalPriorSingleAp(
  px: number,
  py: number,
  apX: number,
  apY: number,
  txBoost: number,
  band: "5g" | "2.4g",
  walls: WallSeg[],
) {
  const distM = Math.max(0.45, Math.hypot(px - apX, py - apY) / 1000);
  const ref = (band === "5g" ? -35 : -30) + txBoost;
  const exp = band === "5g" ? 2.35 : 2.05;
  let loss = 10 * exp * Math.log10(distM);
  let loadWalls = 0;
  let partWalls = 0;
  let extWalls = 0;
  let glassWalls = 0;

  for (let i = 0; i < walls.length; i++) {
    const w = walls[i];
    if (segmentsIntersect(apX, apY, px, py, w.x1, w.y1, w.x2, w.y2)) {
      if (w.kind === "load-bearing") {
        loss += band === "5g" ? 14 : 6.0;
        loadWalls++;
      } else if (w.kind === "exterior") {
        loss += band === "5g" ? 10 : 4.5;
        extWalls++;
      } else if (w.kind === "partition") {
        loss += band === "5g" ? 6.0 : 2.5;
        partWalls++;
      } else {
        loss += band === "5g" ? 2.5 : 1.0;
        glassWalls++;
      }
    }
  }
  return { rawRssi: ref - loss, loadWalls, partWalls, extWalls, glassWalls };
}

interface PreparedPoint {
  x: number;
  y: number;
  roomId: string;
  baseWeight: number;
  actualDlDbm: number;
  priorRssi: number;
}

function fitDRef(points: PreparedPoint[]): number {
  if (points.length === 0) return 0;
  let num = 0;
  let den = 0.5; // L2 shrinkage prior toward 0 dB
  for (const p of points) {
    num += p.baseWeight * (p.actualDlDbm - p.priorRssi);
    den += p.baseWeight;
  }
  return Math.max(-8, Math.min(8, num / den));
}

function evalResidualAt(
  px: number,
  py: number,
  roomId: string,
  points: PreparedPoint[],
  residuals: number[],
  rooms: RoomPolyDef[],
): { delta: number; support: number } {
  if (points.length === 0) return { delta: 0, support: 0 };
  const inv2Sigma2 = 1 / (2 * SIGMA_MM * SIGMA_MM);
  let wSum = 0;
  let vSum = 0;
  for (let i = 0; i < points.length; i++) {
    const p = points[i];
    const dx = px - p.x;
    const dy = py - p.y;
    const dist = Math.hypot(dx, dy);
    if (dist > CUTOFF_MM) continue;
    const coupling = roomCouplingFactor(roomId, p.roomId, rooms);
    const w = p.baseWeight * coupling * Math.exp(-(dx * dx + dy * dy) * inv2Sigma2);
    if (w < 1e-4) continue;
    wSum += w;
    vSum += w * residuals[i];
  }
  if (wSum <= 0) return { delta: 0, support: 0 };
  return { delta: vSum / (PRIOR_W + wSum), support: wSum };
}

function computeLooErrorSum(points: PreparedPoint[], rooms: RoomPolyDef[]): { errSum: number; count: number } {
  if (points.length < 2) return { errSum: 0, count: 0 };
  let errSum = 0;
  for (let i = 0; i < points.length; i++) {
    const train = points.filter((_, idx) => idx !== i);
    const dRef = fitDRef(train);
    const res = train.map((p) =>
      Math.max(RESIDUAL_MIN_DB, Math.min(RESIDUAL_MAX_DB, p.actualDlDbm - (p.priorRssi + dRef))),
    );
    const target = points[i];
    const { delta } = evalResidualAt(target.x, target.y, target.roomId, train, res, rooms);
    const pred = Math.max(-95, Math.min(-28, target.priorRssi + dRef + delta));
    errSum += Math.abs(pred - target.actualDlDbm);
  }
  return { errSum, count: points.length };
}

function normalizeApPins(apPins: ApNodePin[] | ApCoordsMap, primaryApId?: string): ApNodePin[] {
  const rawList: ApNodePin[] = Array.isArray(apPins)
    ? apPins
    : Object.entries(apPins).map(([id, coord]) => ({ id, x: coord.x, y: coord.y }));
  const valid = rawList.filter((p) => p.id && Number.isFinite(p.x) && Number.isFinite(p.y));
  const resolvedPrimary = primaryApId && valid.some((p) => p.id === primaryApId) ? primaryApId : valid[0]?.id;
  return valid.map((p) => ({
    id: p.id,
    x: p.x,
    y: p.y,
    txBoost: typeof p.txBoost === "number" ? p.txBoost : p.id === resolvedPrimary ? 2 : 0,
    calibrated: p.calibrated,
  }));
}

function resolveFieldGrid(
  pins: ApNodePin[],
  walls: WallSeg[],
  rooms: RoomPolyDef[],
  surveys: FloorplanSurvey[],
  boundsMm?: FloorplanBoundsMm,
): { stepMm: number; gridW: number; gridH: number } {
  let maxX = boundsMm && boundsMm.widthMm > 0 ? boundsMm.widthMm : 1000;
  let maxY = boundsMm && boundsMm.heightMm > 0 ? boundsMm.heightMm : 1000;

  if (!boundsMm) {
    for (const r of rooms) {
      for (const [x, y] of r.poly) {
        if (x > maxX) maxX = x;
        if (y > maxY) maxY = y;
      }
    }
    for (const w of walls) {
      if (w.x1 > maxX) maxX = w.x1;
      if (w.x2 > maxX) maxX = w.x2;
      if (w.y1 > maxY) maxY = w.y1;
      if (w.y2 > maxY) maxY = w.y2;
    }
    for (const p of pins) {
      if (p.x > maxX) maxX = p.x;
      if (p.y > maxY) maxY = p.y;
    }
    for (const s of surveys) {
      if (s.xMm > maxX) maxX = s.xMm;
      if (s.yMm > maxY) maxY = s.yMm;
    }
  }

  const longest = Math.max(maxX, maxY, 1000);
  const stepMm = Math.max(DEFAULT_GRID_STEP_MM, Math.ceil(longest / MAX_GRID_CELLS_PER_AXIS));
  const gridW = Math.max(2, Math.ceil(maxX / stepMm) + 1);
  const gridH = Math.max(2, Math.ceil(maxY / stepMm) + 1);
  return { stepMm, gridW, gridH };
}

interface ApCalibrationModel {
  pin: ApNodePin;
  txBoost: number;
  prepared: PreparedPoint[];
  dRef: number;
  deltaGrid: Float32Array | null;
  supportGrid: Float32Array | null;
}

export function buildCalibratedBandField(
  band: "5g" | "2.4g",
  apPins: ApNodePin[] | ApCoordsMap,
  walls: WallSeg[],
  rooms: RoomPolyDef[],
  surveys: FloorplanSurvey[],
  liveTxPowerDbm?: number,
  primaryApId?: string,
  boundsMm?: FloorplanBoundsMm,
): CalibratedBandField {
  const pins = normalizeApPins(apPins, primaryApId);
  const resolvedPrimaryId =
    primaryApId && pins.some((p) => p.id === primaryApId) ? primaryApId : pins[0]?.id || "";
  const dlOffsetDb = computeDownlinkOffsetDb(liveTxPowerDbm, band);
  const pinIds = new Set(pins.map((p) => p.id));
  const { stepMm, gridW, gridH } = resolveFieldGrid(pins, walls, rooms, surveys, boundsMm);

  let staleCount = 0;
  let activeCount = 0;
  const pointsByAp = new Map<string, PreparedPoint[]>();
  for (const p of pins) pointsByAp.set(p.id, []);

  const roomSurveyCount: Record<string, number> = {};
  const roomSurveySum: Record<string, number> = {};

  for (const s of surveys) {
    if (s.band !== band) continue;
    if (s.rssiDbm > -15 || s.rssiDbm < -98) continue;

    // Resolve which AP owns this survey; strictly isolate APs without matching surveys
    let targetApId = "";
    if (s.uplinkNode && pinIds.has(s.uplinkNode)) {
      targetApId = s.uplinkNode;
    } else if (!primaryApId && resolvedPrimaryId) {
      if (!s.uplinkNode || !/mesh|secondary/i.test(s.uplinkNode)) {
        targetApId = resolvedPrimaryId;
      }
    } else if (primaryApId && s.uplinkNode === primaryApId && pinIds.has(primaryApId)) {
      targetApId = primaryApId;
    }

    if (!targetApId) continue;

    if (s.stale) {
      staleCount++;
      continue;
    }

    const ap = pins.find((p) => p.id === targetApId);
    if (!ap) continue;

    const pointDlOffset = computeDownlinkOffsetDb(s.txPowerDbm || liveTxPowerDbm, band);
    const actualDlDbm = Math.max(-95, Math.min(-28, s.rssiDbm + pointDlOffset));
    const driftMm = s.apXMm > 0 && s.apYMm > 0 ? Math.hypot(s.apXMm - ap.x, s.apYMm - ap.y) : 0;
    const baseWeight = driftMm > 1000 ? 0.35 : 1.0;
    const roomId = findRoomIdAt(s.xMm, s.yMm, rooms);
    const txBoost = typeof ap.txBoost === "number" ? ap.txBoost : 0;
    const prior = evalPriorSingleAp(s.xMm, s.yMm, ap.x, ap.y, txBoost, band, walls);

    pointsByAp.get(targetApId)?.push({
      x: s.xMm,
      y: s.yMm,
      roomId,
      baseWeight,
      actualDlDbm,
      priorRssi: prior.rawRssi,
    });
    activeCount++;

    if (roomId) {
      roomSurveyCount[roomId] = (roomSurveyCount[roomId] || 0) + 1;
      roomSurveySum[roomId] = (roomSurveySum[roomId] || 0) + actualDlDbm;
    }
  }

  const roomSurveyAvgDbm: Record<string, number> = {};
  for (const [rid, cnt] of Object.entries(roomSurveyCount)) {
    roomSurveyAvgDbm[rid] = Math.round(roomSurveySum[rid] / cnt);
  }

  let totalLooErr = 0;
  let totalLooCount = 0;

  const models: ApCalibrationModel[] = pins.map((pin) => {
    const prepared = pointsByAp.get(pin.id) || [];
    const txBoost = typeof pin.txBoost === "number" ? pin.txBoost : 0;
    const dRef = fitDRef(prepared);
    const residuals = prepared.map((p) =>
      Math.max(RESIDUAL_MIN_DB, Math.min(RESIDUAL_MAX_DB, p.actualDlDbm - (p.priorRssi + dRef))),
    );
    const loo = computeLooErrorSum(prepared, rooms);
    totalLooErr += loo.errSum;
    totalLooCount += loo.count;

    let deltaGrid: Float32Array | null = null;
    let supportGrid: Float32Array | null = null;

    if (prepared.length > 0) {
      deltaGrid = new Float32Array(gridW * gridH);
      supportGrid = new Float32Array(gridW * gridH);
      for (let gy = 0; gy < gridH; gy++) {
        const yMm = gy * stepMm;
        for (let gx = 0; gx < gridW; gx++) {
          const xMm = gx * stepMm;
          const rid = findRoomIdAt(xMm, yMm, rooms);
          const { delta, support } = evalResidualAt(xMm, yMm, rid, prepared, residuals, rooms);
          const idx = gy * gridW + gx;
          deltaGrid[idx] = delta;
          supportGrid[idx] = support;
        }
      }
    }

    return { pin, txBoost, prepared, dRef, deltaGrid, supportGrid };
  });

  const primaryModel = models.find((m) => m.pin.id === resolvedPrimaryId) || models[0];
  const dRefPrimary = primaryModel ? Math.round(primaryModel.dRef * 10) / 10 : 0;
  const looMaeDb = totalLooCount >= 2 ? Math.round((totalLooErr / totalLooCount) * 10) / 10 : null;

  const sampleGrid = (grid: Float32Array, px: number, py: number): number => {
    const fx = Math.max(0, Math.min(gridW - 1.0001, px / stepMm));
    const fy = Math.max(0, Math.min(gridH - 1.0001, py / stepMm));
    const x0 = Math.floor(fx);
    const y0 = Math.floor(fy);
    const tx = fx - x0;
    const ty = fy - y0;
    const i00 = y0 * gridW + x0;
    const i10 = i00 + 1;
    const i01 = i00 + gridW;
    const i11 = i01 + 1;
    const top = grid[i00] * (1 - tx) + grid[i10] * tx;
    const bot = grid[i01] * (1 - tx) + grid[i11] * tx;
    return top * (1 - ty) + bot * ty;
  };

  const evalSingleModel = (model: ApCalibrationModel, px: number, py: number) => {
    const prior = evalPriorSingleAp(px, py, model.pin.x, model.pin.y, model.txBoost, band, walls);
    let rssi = prior.rawRssi;
    let support = 0;
    if (model.prepared.length > 0 && model.deltaGrid && model.supportGrid) {
      rssi += model.dRef + sampleGrid(model.deltaGrid, px, py);
      support = sampleGrid(model.supportGrid, px, py);
    }
    const clamped = Math.max(-95, Math.min(-28, rssi));
    const isCalibrated = model.prepared.length > 0 && (support >= 0.08 || model.prepared.length >= 3);
    return { clamped, prior, isCalibrated, id: model.pin.id };
  };

  const evalPoint = (px: number, py: number, meshEnabled = true): CalibratedSignalSample => {
    if (models.length === 0) {
      return {
        rssiDbm: -95,
        bestAp: "",
        loadWalls: 0,
        partWalls: 0,
        extWalls: 0,
        glassWalls: 0,
        source: "simulated",
      };
    }

    if (!meshEnabled && primaryModel) {
      const res = evalSingleModel(primaryModel, px, py);
      return {
        rssiDbm: Math.round(res.clamped),
        bestAp: res.id,
        loadWalls: res.prior.loadWalls,
        partWalls: res.prior.partWalls,
        extWalls: res.prior.extWalls,
        glassWalls: res.prior.glassWalls,
        source: res.isCalibrated ? "calibrated" : "simulated",
      };
    }

    let best = evalSingleModel(models[0], px, py);
    for (let i = 1; i < models.length; i++) {
      const cand = evalSingleModel(models[i], px, py);
      if (cand.clamped > best.clamped) {
        best = cand;
      }
    }

    return {
      rssiDbm: Math.round(best.clamped),
      bestAp: best.id,
      loadWalls: best.prior.loadWalls,
      partWalls: best.prior.partWalls,
      extWalls: best.prior.extWalls,
      glassWalls: best.prior.glassWalls,
      source: best.isCalibrated ? "calibrated" : "simulated",
    };
  };

  return {
    band,
    summary: {
      band,
      activeCount,
      staleCount,
      dRefPrimary,
      dlOffsetDb,
      looMaeDb,
      mode: activeCount > 0 ? "calibrated" : "simulated",
    },
    evalPoint,
    roomSurveyCount,
    roomSurveyAvgDbm,
  };
}
