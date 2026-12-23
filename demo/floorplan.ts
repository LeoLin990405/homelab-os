import { APS, OPERATOR } from "./home.ts";
import { T0, sec, t } from "./util.ts";

type Kind = "exterior" | "glass" | "partition" | "load-bearing";
const room = (id: string, zh: string, en: string, area: number, x0: number, y0: number, x1: number, y1: number, tint: string, adjacent: string[], excluded = false): Record<string, unknown> => ({
  id, name: t(zh, en), area: `${area}m²`, poly: [[x0, y0], [x1, y0], [x1, y1], [x0, y1]], labelPos: [(x0 + x1) / 2, (y0 + y1) / 2],
  probePos: [(x0 + x1) / 2, (y0 + y1) / 2 + 200], tint, adjacent, ...(excluded ? { excludeFromCoverage: true } : {}),
});
const wall = (x1: number, y1: number, x2: number, y2: number, kind: Kind): Record<string, unknown> => ({ x1, y1, x2, y2, kind });

/** An invented three bedroom flat, in millimetres. */
export const layout = {
  version: 1, widthMm: 13600, heightMm: 9600,
  outline: [[0, 0], [13600, 0], [13600, 8200], [8800, 8200], [8800, 9600], [3400, 9600], [3400, 8200], [0, 8200]],
  rooms: [
    room("study", "书房", "Study", 11.2, 0, 0, 3400, 3300, "bedroom", ["living", "kitchen"]),
    room("kitchen", "厨房", "Kitchen", 8.6, 3400, 0, 6000, 3300, "wet", ["living", "study"]),
    room("bath", "客卫", "Bathroom", 5.6, 6000, 0, 7700, 3300, "wet", ["corridor"]),
    room("kids", "儿童房", "Kids room", 11.6, 7700, 0, 11200, 3300, "bedroom", ["corridor"]),
    room("bath-m", "主卫", "En suite", 7.9, 11200, 0, 13600, 3300, "wet", ["master"]),
    room("entry", "玄关", "Hallway", 6.6, 0, 3300, 2000, 6600, "hall", ["living"], true),
    room("living", "客餐厅", "Living room", 34, 2000, 3300, 8800, 8200, "living", ["study", "kitchen", "corridor", "balcony", "entry"]),
    room("corridor", "走道", "Corridor", 6.2, 8800, 3300, 13600, 4600, "hall", ["living", "kids", "master", "bath"], true),
    room("master", "主卧", "Bedroom", 17.3, 8800, 4600, 13600, 8200, "bedroom", ["corridor", "bath-m"]),
    room("store", "储物间", "Storage", 3.2, 0, 6600, 2000, 8200, "hall", ["entry"], true),
    room("balcony", "阳台", "Balcony", 7.6, 3400, 8200, 8800, 9600, "balcony", ["living"]),
  ],
  walls: [
    wall(0, 0, 13600, 0, "exterior"), wall(13600, 0, 13600, 8200, "exterior"), wall(13600, 8200, 8800, 8200, "exterior"), wall(8800, 8200, 8800, 9600, "exterior"),
    wall(8800, 9600, 3400, 9600, "glass"), wall(3400, 9600, 3400, 8200, "exterior"), wall(3400, 8200, 0, 8200, "exterior"), wall(0, 8200, 0, 0, "exterior"),
    wall(3400, 0, 3400, 3300, "partition"), wall(6000, 0, 6000, 3300, "load-bearing"), wall(7700, 0, 7700, 3300, "partition"), wall(11200, 0, 11200, 3300, "load-bearing"),
    wall(0, 3300, 1200, 3300, "partition"), wall(2100, 3300, 3800, 3300, "partition"), wall(5200, 3300, 6400, 3300, "partition"), wall(7300, 3300, 9600, 3300, "partition"),
    wall(10500, 3300, 13600, 3300, "partition"), wall(2000, 3300, 2000, 4000, "partition"), wall(2000, 5200, 2000, 8200, "partition"), wall(0, 6600, 900, 6600, "partition"),
    wall(1700, 6600, 2000, 6600, "partition"), wall(8800, 4600, 9400, 4600, "load-bearing"), wall(10300, 4600, 13600, 4600, "load-bearing"), wall(8800, 4600, 8800, 8200, "load-bearing"),
    wall(4200, 8200, 8000, 8200, "glass"),
  ],
  defaultApPins: { [APS[0].id]: { x: 5200, y: 5600 }, [APS[1].id]: { x: 11300, y: 5700 } },
  gatewayPin: { x: 1000, y: 7300 },
};

let pins: Record<string, { x: number; y: number }> = { ...layout.defaultApPins };
let moved = false;
export function savePins(next: unknown): void {
  if (!next || typeof next !== "object") return;
  pins = { ...pins, ...(next as typeof pins) };
  moved = true;
}
export const pinState = (): Record<string, unknown> => ({ ok: true, pins, isDefault: !moved });

const surveys = ([[2600, 1700, -55, 0], [4700, 1700, -52, 0], [6850, 1700, -63, 0], [9400, 1700, -58, 1], [12400, 1700, -56, 1], [3000, 6700, -46, 0], [7600, 4400, -47, 0], [7800, 7300, -50, 0], [9800, 7300, -44, 1], [12800, 5200, -45, 1], [6100, 8900, -57, 0], [1000, 4900, -58, 0]] as const).map(([xMm, yMm, rssiDbm, ap], i) => {
  const at = layout.defaultApPins[APS[ap].id];
  return {
    id: `sv${i}`, xMm, yMm, band: "5g", uplinkNode: APS[ap].id, ifname: "wl0", ssid: "HomeLab (5G)", rssiDbm, noiseDbm: -96, snrDb: rssiDbm + 96, txPowerDbm: 30,
    clientMac: OPERATOR.mac, clientName: OPERATOR.name, samplesJson: "[]", apXMm: at.x, apYMm: at.y, stale: false, measuredAt: sec(T0) - 86400,
  };
});
export const config = (): Record<string, unknown> => ({ ...pinState(), surveys, txPower24gDbm: 27, txPower5gDbm: 30 });

export const presence = (): Record<string, unknown> => ({
  ok: true, source: "Home Assistant", updatedAt: sec(Date.now()),
  sensors: ([["living", "客餐厅", "Living room", 4, 320], ["kitchen", "厨房", "Kitchen", 7, 210], ["master", "主卧", "Bedroom", 11, 4], ["study", "书房", "Study", 5, 180]] as const).map(([roomId, zh, en, period, lux], i) => {
    // Somebody walks from room to room every few minutes.
    const slot = Math.floor((Date.now() - T0) / (period * 60e3)), occupied = (slot + i) % 3 !== 2;
    return { id: `p${i}`, entityId: `binary_sensor.presence_${roomId}`, name: t(`${zh}人在传感器`, `${en} presence`), roomId, roomLabel: t(zh, en), occupied, state: occupied ? "on" : "off", changedAt: sec(T0 + slot * period * 60e3), lux, batteryPct: 90 - i * 3 };
  }),
});
