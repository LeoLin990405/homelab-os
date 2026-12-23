import test from "node:test";
import assert from "node:assert/strict";
import {
  buildCalibratedBandField,
  computeDownlinkOffsetDb,
  roomCouplingFactor,
} from "../src/engine/rfCalibration.ts";

const ROOMS = [
  {
    id: "zone-a",
    poly: [[0, 0], [5000, 0], [5000, 6000], [0, 6000]],
    adjacent: ["zone-b"],
  },
  {
    id: "zone-b",
    poly: [[5000, 0], [10000, 0], [10000, 6000], [5000, 6000]],
    adjacent: ["zone-a", "zone-c"],
  },
  {
    id: "zone-c",
    poly: [[10000, 0], [15000, 0], [15000, 6000], [10000, 6000]],
    adjacent: ["zone-b"],
  },
];

const WALLS = [
  { x1: 5000, y1: 0, x2: 5000, y2: 6000, kind: "load-bearing" },
  { x1: 10000, y1: 0, x2: 10000, y2: 6000, kind: "partition" },
];

const TWO_APS = [
  { id: "ap-main", x: 2000, y: 3000, txBoost: 2 },
  { id: "ap-east", x: 8000, y: 3000, txBoost: 0 },
];

const THREE_APS = [
  { id: "ap-1", x: 2000, y: 3000, txBoost: 2 },
  { id: "ap-2", x: 7500, y: 3000, txBoost: 0 },
  { id: "ap-3", x: 13000, y: 3000, txBoost: 0 },
];

test("downlink offset bounded and reflects AP TxPower", () => {
  assert.equal(computeDownlinkOffsetDb(31, "5g"), 6);
  assert.equal(computeDownlinkOffsetDb(28, "2.4g"), 5);
  assert.equal(computeDownlinkOffsetDb(20, "5g"), 0);
  assert.equal(computeDownlinkOffsetDb(40, "5g"), 6); // invalid >36 falls back to 31 -> 6
});

test("room coupling stays generic with same-room, adjacent, and non-adjacent weights", () => {
  assert.equal(roomCouplingFactor("zone-a", "zone-a", ROOMS), 1.0);
  assert.equal(roomCouplingFactor("zone-a", "zone-b", ROOMS), 0.45);
  assert.equal(roomCouplingFactor("zone-a", "zone-c", ROOMS), 0.15);
  assert.equal(roomCouplingFactor("zone-a", "zone-b"), 0.15);
  assert.equal(roomCouplingFactor("", "zone-a", ROOMS), 0.35);
});

test("primary AP residuals never pollute secondary AP dominant zone", () => {
  const uncal = buildCalibratedBandField("5g", TWO_APS, WALLS, ROOMS, [], 31, "ap-main");
  const eastPrior = uncal.evalPoint(8200, 3000, true);
  assert.equal(eastPrior.bestAp, "ap-east");
  assert.equal(eastPrior.source, "simulated");

  // Inject strong negative residuals for primary AP only
  const surveys = [
    {
      id: "s1", xMm: 2800, yMm: 3000, band: "5g", uplinkNode: "ap-main",
      ifname: "wl0", ssid: "TestNet", rssiDbm: -68, noiseDbm: -96, snrDb: 28,
      txPowerDbm: 31, clientMac: "AA:BB:CC:DD:EE:01", clientName: "Phone",
      samplesJson: "[-68]", apXMm: 2000, apYMm: 3000, stale: false, measuredAt: 1700000000,
    },
    {
      id: "s2", xMm: 3200, yMm: 4200, band: "5g", uplinkNode: "ap-main",
      ifname: "wl0", ssid: "TestNet", rssiDbm: -70, noiseDbm: -96, snrDb: 26,
      txPowerDbm: 31, clientMac: "AA:BB:CC:DD:EE:01", clientName: "Phone",
      samplesJson: "[-70]", apXMm: 2000, apYMm: 3000, stale: false, measuredAt: 1700000010,
    },
  ];
  const cal = buildCalibratedBandField("5g", TWO_APS, WALLS, ROOMS, surveys, 31, "ap-main");
  assert.equal(cal.summary.mode, "calibrated");
  assert.equal(cal.summary.activeCount, 2);
  assert.notEqual(cal.summary.looMaeDb, null);

  // Secondary AP zone must stay byte-for-byte identical to uncalibrated prior
  const eastAfter = cal.evalPoint(8200, 3000, true);
  assert.equal(eastAfter.bestAp, "ap-east");
  assert.equal(eastAfter.source, "simulated");
  assert.equal(eastAfter.rssiDbm, eastPrior.rssiDbm);

  // Primary AP zone must shift significantly downward toward real measured level
  const mainBefore = uncal.evalPoint(2800, 3000, true);
  const mainAfter = cal.evalPoint(2800, 3000, true);
  assert.equal(mainAfter.bestAp, "ap-main");
  assert.equal(mainAfter.source, "calibrated");
  assert.ok(mainAfter.rssiDbm < mainBefore.rssiDbm - 8, `expected primary drop, before=${mainBefore.rssiDbm} after=${mainAfter.rssiDbm}`);

  // 2.4G band must remain strictly isolated as simulated
  const band24 = buildCalibratedBandField("2.4g", TWO_APS, WALLS, ROOMS, surveys, 28, "ap-main");
  assert.equal(band24.summary.mode, "simulated");
  assert.equal(band24.summary.activeCount, 0);
});

test("N-AP (3-AP) support calibrates each AP independently and handles dynamic bounds", () => {
  const bounds = { widthMm: 15000, heightMm: 6000 };
  const uncal = buildCalibratedBandField("5g", THREE_APS, WALLS, ROOMS, [], 31, "ap-1", bounds);

  const z1Prior = uncal.evalPoint(2500, 3000, true);
  const z2Prior = uncal.evalPoint(7800, 3000, true);
  const z3Prior = uncal.evalPoint(13200, 3000, true);
  assert.equal(z1Prior.bestAp, "ap-1");
  assert.equal(z2Prior.bestAp, "ap-2");
  assert.equal(z3Prior.bestAp, "ap-3");

  // Calibrate ap-1 and ap-2 independently, leave ap-3 uncalibrated
  const surveys = [
    {
      id: "a1-1", xMm: 2500, yMm: 3000, band: "5g", uplinkNode: "ap-1",
      ifname: "wl0", ssid: "TestNet", rssiDbm: -66, noiseDbm: -95, snrDb: 29,
      txPowerDbm: 31, clientMac: "AA:BB:CC:DD:EE:01", clientName: "Phone",
      samplesJson: "[-66]", apXMm: 2000, apYMm: 3000, stale: false, measuredAt: 1700000100,
    },
    {
      id: "a2-1", xMm: 7800, yMm: 3000, band: "5g", uplinkNode: "ap-2",
      ifname: "wl0", ssid: "TestNet", rssiDbm: -64, noiseDbm: -95, snrDb: 31,
      txPowerDbm: 31, clientMac: "AA:BB:CC:DD:EE:02", clientName: "Tablet",
      samplesJson: "[-64]", apXMm: 7500, apYMm: 3000, stale: false, measuredAt: 1700000110,
    },
  ];

  const cal = buildCalibratedBandField("5g", THREE_APS, WALLS, ROOMS, surveys, 31, "ap-1", bounds);
  assert.equal(cal.summary.mode, "calibrated");
  assert.equal(cal.summary.activeCount, 2);

  const z1After = cal.evalPoint(2500, 3000, true);
  const z2After = cal.evalPoint(7800, 3000, true);
  const z3After = cal.evalPoint(13200, 3000, true);

  assert.equal(z1After.bestAp, "ap-1");
  assert.equal(z1After.source, "calibrated");
  assert.ok(z1After.rssiDbm < z1Prior.rssiDbm - 6);

  assert.equal(z2After.bestAp, "ap-2");
  assert.equal(z2After.source, "calibrated");
  assert.ok(z2After.rssiDbm < z2Prior.rssiDbm - 6);

  // ap-3 had zero surveys: strictly isolated
  assert.equal(z3After.bestAp, "ap-3");
  assert.equal(z3After.source, "simulated");
  assert.equal(z3After.rssiDbm, z3Prior.rssiDbm);
});

test("0-AP graceful fallback returns empty bestAp and simulated source", () => {
  const empty = buildCalibratedBandField("5g", [], WALLS, ROOMS, [], 31);
  const sample = empty.evalPoint(2500, 3000, true);
  assert.equal(sample.bestAp, "");
  assert.equal(sample.source, "simulated");
  assert.equal(sample.rssiDbm, -95);
});
