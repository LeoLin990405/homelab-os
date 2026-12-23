import { tr } from "../i18n/index.ts";
import { FanRotor } from "./FanRotor";
import { fmtBytes, fmtCompactRate, fmtGb, isValidNum } from "../lib/format";
import type { EthernetPort, FanTelemetry, HardwareIOTelemetry, NetworkSnapshot, StorageDrive } from "../types/network";

export type ExplodedLayer = "cooling" | "board" | "storage" | "chassis";

interface Props {
  router: NetworkSnapshot["router"];
  storage: StorageDrive[];
  ports: EthernetPort[];
  fan?: FanTelemetry;
  io?: HardwareIOTelemetry;
  online: boolean;
  exploded: boolean;
  selected: ExplodedLayer;
  onSelect: (layer: ExplodedLayer) => void;
}

// Isometric basis vectors: centered at x=380 in viewBox 0 0 760 468
const OX = 356;
const UX = 196;
const UY = 66;
const VX = -148;
const VY = 56;

function pt(u: number, v: number, y0: number): [number, number] {
  return [OX + u * UX + v * VX, y0 + u * UY + v * VY];
}

function poly(pts: Array<[number, number]>): string {
  return pts.map(([x, y]) => `${x.toFixed(1)},${y.toFixed(1)}`).join(" ");
}

function isoRect(u1: number, v1: number, u2: number, v2: number, y0: number): string {
  return poly([pt(u1, v1, y0), pt(u2, v1, y0), pt(u2, v2, y0), pt(u1, v2, y0)]);
}

function IsoSlab({
  u1,
  v1,
  u2,
  v2,
  y0,
  h,
  topFill,
  leftFill,
  rightFill,
  stroke = "#2b323d",
  strokeWidth = 0.8,
}: {
  u1: number;
  v1: number;
  u2: number;
  v2: number;
  y0: number;
  h: number;
  topFill: string;
  leftFill: string;
  rightFill: string;
  stroke?: string;
  strokeWidth?: number;
}) {
  const fl1 = pt(u1, v2, y0);
  const fl2 = pt(u2, v2, y0);
  const fr2 = pt(u2, v1, y0);
  return (
    <>
      {/* Front-left visible face (v = v2, along width u) */}
      <polygon
        points={poly([fl1, fl2, [fl2[0], fl2[1] + h], [fl1[0], fl1[1] + h]])}
        fill={leftFill}
        stroke={stroke}
        strokeWidth={strokeWidth}
        strokeLinejoin="round"
      />
      {/* Front-right visible face (u = u2, along depth v) */}
      <polygon
        points={poly([fl2, fr2, [fr2[0], fr2[1] + h], [fl2[0], fl2[1] + h]])}
        fill={rightFill}
        stroke={stroke}
        strokeWidth={strokeWidth}
        strokeLinejoin="round"
      />
      {/* Top face */}
      <polygon
        points={isoRect(u1, v1, u2, v2, y0)}
        fill={topFill}
        stroke={stroke}
        strokeWidth={strokeWidth}
        strokeLinejoin="round"
      />
    </>
  );
}

function thermalTone(c?: number): string {
  if (c == null || c <= 0) return "var(--u5-ink-3)";
  if (c < 45) return "var(--u5-ok)";
  if (c < 58) return "var(--u5-blue)";
  if (c < 70) return "var(--u5-warn)";
  return "var(--u5-bad)";
}

function fmtTemp(c?: number, standby?: boolean): string {
  if (standby) return tr("休眠");
  if (c == null || c <= 0) return "—";
  return `${Math.round(c)}°C`;
}

export function findPrimaryDrives(storage: StorageDrive[]): { nvme?: StorageDrive; sata?: StorageDrive } {
  const nvme =
    storage.find((d) => d.id === "nvme-docker") ??
    storage.find((d) => d.interface === "M.2 NVMe" || d.id.includes("nvme"));
  const sata =
    storage.find((d) => d.id === "sata-data") ??
    storage.find((d) => d.interface.includes("SATA") || d.id.includes("sata"));
  return { nvme, sata };
}

export function N150ExplodedView({
  router,
  storage,
  ports,
  fan,
  io,
  online,
  exploded,
  selected,
  onSelect,
}: Props) {
  const { nvme, sata } = findPrimaryDrives(storage);
  const upPorts = online ? ports.filter((p) => p.status.startsWith("up")) : [];
  const usb2Count = io ? io.usb2Slots.filter((s) => s.state === "connected").length : 0;
  const usb3Count = io ? io.usb3Slots.filter((s) => s.state === "connected").length : 0;
  const usbUsed = usb2Count + usb3Count;

  const cpuTemp = online ? (fan?.cpuPeciC ?? router.tempC) : undefined;
  const boardTemp = online ? fan?.boardTempC : undefined;
  const vrmTemp = online ? fan?.vrmTempC : undefined;
  const nvmeTemp = online && nvme && typeof nvme.tempC === "number" && nvme.tempC > 0 ? nvme.tempC : undefined;
  const sataStandby = online && sata?.state === "standby";
  const sataTemp = online && sata && !sataStandby && typeof sata.tempC === "number" && sata.tempC > 0 ? sata.tempC : undefined;

  const rpm = online ? fan?.rpm : undefined;

  // Base stacked Y origins (collapsed tight fit); CSS translateY expands cleanly
  const Y_TOP = 180;
  const Y_BOARD = 192;
  const Y_STORAGE = 198;
  const Y_CHASSIS = 204;

  const fanCenter = pt(0.5, 0.5, Y_TOP - 1);
  const guideCorners: Array<[number, number]> = [
    [0, 0],
    [1, 0],
    [1, 1],
    [0, 1],
  ];

  const layerInteract = (id: ExplodedLayer, label: string) => ({
    role: "button" as const,
    tabIndex: 0,
    "aria-label": label,
    "aria-pressed": selected === id,
    onClick: () => onSelect(id),
    onKeyDown: (e: React.KeyboardEvent) => {
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        onSelect(id);
      }
    },
  });

  const coolingSummary = !online
    ? "—"
    : !fan
      ? tr("暂无转速")
      : fan.rpm > 0
        ? `${fan.rpm} RPM / ${fan.mode === "auto" ? tr("智能温控") : `PWM ${fan.dutyPct}%`}`
        : fan.mode === "auto"
          ? tr("0 RPM / 智能停转")
          : tr("0 RPM / 停转");

  const boardSummary = !online
    ? "—"
    : `CPU ${fmtTemp(cpuTemp)} / ${fmtGb(router.memUsedGb).replace(/ GB$/, "")}/${fmtGb(router.memTotalGb)}`;
  const boardSub = !online
    ? tr("等待遥测")
    : tr("负载 {0} / RAPL {1}", typeof router.cpuLoadPct === "number" ? `${router.cpuLoadPct.toFixed(1)}%` : "—", router.cpuPowerW != null ? `${router.cpuPowerW.toFixed(1)} W` : "—");

  const storageSummary = !online
    ? "—"
    : `NVMe ${fmtTemp(nvmeTemp)} / SATA ${fmtTemp(sataTemp, sataStandby)}`;
  const storageSub = !online
    ? tr("等待遥测")
    : `${nvme ? `${fmtGb(nvme.usedGb).replace(/ GB$/, "")}/${fmtGb(nvme.totalGb).replace(/ GB$/, "G")}` : "—"} | ${sata ? `${fmtGb(sata.usedGb).replace(/ GB$/, "")}/${fmtGb(sata.totalGb).replace(/ GB$/, "G")}` : "—"}`;

  const chassisSummary = !online ? "—" : tr("2.5G {0}/6 在线 / USB {1}/4", upPorts.length, usbUsed);
  const chassisSub = !online
    ? tr("等待遥测")
    : `HDMI ${io?.hdmi === "connected" ? tr("已连") : tr("空闲")} / DP ${io?.dp === "connected" ? tr("已连") : tr("空闲")}`;

  return (
    <svg
      className={`bk-drawing bk-exploded-svg ${exploded ? "is-exploded" : "is-collapsed"}`}
      viewBox="0 0 760 468"
      role="img"
      aria-label={tr("BKHD H31XF-N150 内部硬件爆炸透视图")}
    >
      <defs>
        <linearGradient id="ex-alu-top" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#313844" />
          <stop offset="50%" stopColor="#1d222b" />
          <stop offset="100%" stopColor="#12161d" />
        </linearGradient>
        <linearGradient id="ex-alu-left" x1="0" y1="0" x2="1" y2="0">
          <stop offset="0%" stopColor="#191e26" />
          <stop offset="55%" stopColor="#11151b" />
          <stop offset="100%" stopColor="#0a0d12" />
        </linearGradient>
        <linearGradient id="ex-alu-right" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#10141a" />
          <stop offset="100%" stopColor="#080a0e" />
        </linearGradient>
        <linearGradient id="ex-pcb-top" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#192534" />
          <stop offset="55%" stopColor="#121b27" />
          <stop offset="100%" stopColor="#0d141d" />
        </linearGradient>
        <linearGradient id="ex-nvme-top" x1="0" y1="0" x2="1" y2="0">
          <stop offset="0%" stopColor="#172230" />
          <stop offset="100%" stopColor="#0f1722" />
        </linearGradient>
        <linearGradient id="ex-sata-top" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#2c333f" />
          <stop offset="100%" stopColor="#1a2029" />
        </linearGradient>
        <linearGradient id="ex-ihs" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#8fa0b5" />
          <stop offset="50%" stopColor="#5d6b7d" />
          <stop offset="100%" stopColor="#394352" />
        </linearGradient>
        <linearGradient id="ex-blade" x1="0" y1="0" x2="1" y2="1">
          <stop offset="0%" stopColor="#465061" />
          <stop offset="100%" stopColor="#191e26" />
        </linearGradient>
        <radialGradient id="ex-shadow" cx="50%" cy="50%" r="50%">
          <stop offset="0%" stopColor="#05080f" stopOpacity="0.34" />
          <stop offset="100%" stopColor="#05080f" stopOpacity="0" />
        </radialGradient>
      </defs>

      {/* Soft floor ambient shadow */}
      <ellipse cx="380" cy={exploded ? 436 : 356} rx="215" ry="26" fill="url(#ex-shadow)" className="ex-shadow" />

      {/* Vertical assembly alignment guide lines when exploded */}
      <g className="ex-guides" aria-hidden="true">
        {guideCorners.map(([u, v], idx) => {
          const [xTop, yTop] = pt(u, v, Y_TOP - 142);
          const [xBot, yBot] = pt(u, v, Y_CHASSIS + 106);
          return (
            <line
              key={idx}
              x1={xTop}
              y1={yTop}
              x2={xBot}
              y2={yBot}
              stroke="var(--u5-hairline)"
              strokeWidth="1"
              strokeDasharray="3 4"
            />
          );
        })}
      </g>

      {/* ==================== LAYER 4: BOTTOM CHASSIS & I/O ==================== */}
      <g
        className={`ex-layer ex-layer-chassis ${selected === "chassis" ? "is-selected" : ""}`}
        {...layerInteract("chassis", tr("铝合金底壳与物理 I/O 层"))}
      >
        <IsoSlab
          u1={0}
          v1={0}
          u2={1}
          v2={1}
          y0={Y_CHASSIS}
          h={22}
          topFill="url(#ex-alu-top)"
          leftFill="url(#ex-alu-left)"
          rightFill="url(#ex-alu-right)"
          stroke={selected === "chassis" ? "#6ecbff" : "#2e3643"}
          strokeWidth={selected === "chassis" ? 1.6 : 0.9}
        />
        {/* Inner machined cavity recess */}
        <polygon
          points={isoRect(0.05, 0.06, 0.95, 0.94, Y_CHASSIS)}
          fill="#0d1117"
          stroke="#232a35"
          strokeWidth="0.7"
        />
        {/* Mounting standoffs */}
        {[
          [0.08, 0.09],
          [0.92, 0.09],
          [0.92, 0.91],
          [0.08, 0.91],
        ].map(([u, v], idx) => {
          const [cx, cy] = pt(u, v, Y_CHASSIS);
          return <circle key={idx} cx={cx} cy={cy} r="2.6" fill="#a88446" stroke="#3b2f18" strokeWidth="0.6" />;
        })}

        {/* Rear faceplate along front-left edge (v = 1): DC-12V + 6x 2.5G RJ45 */}
        {(() => {
          const [dcX, dcY] = pt(0.09, 1, Y_CHASSIS + 11);
          return (
            <g>
              <circle cx={dcX} cy={dcY} r="4.2" fill="#090c10" stroke="#707d91" strokeWidth="0.9" />
              <circle cx={dcX} cy={dcY} r="1.4" fill="#d8b56b" />
            </g>
          );
        })()}
        {[0, 1, 2, 3, 4, 5].map((i) => {
          const uA = 0.17 + i * 0.132;
          const uB = uA + 0.106;
          const p1 = pt(uA, 1, Y_CHASSIS + 5);
          const p2 = pt(uB, 1, Y_CHASSIS + 5);
          const port = online ? ports.find((p) => p.id === `ETH${i}`) : undefined;
          const up = Boolean(port?.status.startsWith("up"));
          const is25g = port?.speedMbps && port.speedMbps >= 2500;
          const ledPos = pt(uA + 0.025, 1, Y_CHASSIS + 17);
          return (
            <g key={i}>
              <polygon
                points={poly([p1, p2, [p2[0], p2[1] + 13], [p1[0], p1[1] + 13]])}
                fill="#070a0f"
                stroke={up ? (is25g ? "var(--u5-blue)" : "var(--u5-ok)") : "#404958"}
                strokeWidth={up ? "1.1" : "0.7"}
              />
              <circle cx={ledPos[0]} cy={ledPos[1]} r="1.8" fill={up ? (is25g ? "var(--u5-blue)" : "var(--u5-ok)") : "#28303d"} />
            </g>
          );
        })}

        {/* Side vent slots on front-right edge (u = 1) */}
        {[0.18, 0.34, 0.5, 0.66, 0.82].map((v, idx) => {
          const a = pt(1, v, Y_CHASSIS + 7);
          const b = pt(1, v + 0.09, Y_CHASSIS + 7);
          return (
            <polygon
              key={idx}
              points={poly([a, b, [b[0], b[1] + 8], [a[0], a[1] + 8]])}
              fill="#06080c"
              stroke="#242b36"
              strokeWidth="0.5"
            />
          );
        })}

        {/* Layer 4 Callout (Left) */}
        <g className="ex-callout">
          {(() => {
            const anchor = pt(0, 0.84, Y_CHASSIS + 8);
            const yTag = Y_CHASSIS + 66;
            return (
              <>
                <polyline
                  points={`${anchor[0].toFixed(1)},${anchor[1].toFixed(1)} 192,${yTag} 174,${yTag}`}
                  fill="none"
                  stroke={selected === "chassis" ? "var(--u5-blue)" : "var(--u5-hairline)"}
                  strokeWidth={selected === "chassis" ? "1.4" : "1"}
                />
                <circle
                  cx={anchor[0]}
                  cy={anchor[1]}
                  r="2.8"
                  fill={selected === "chassis" ? "var(--u5-blue)" : "var(--u5-ink-3)"}
                />
                <rect
                  x="10"
                  y={yTag - 25}
                  width="164"
                  height="50"
                  rx="8"
                  className={`ex-tag-bg ${selected === "chassis" ? "is-selected" : ""}`}
                />
                <text x="20" y={yTag - 9} className="ex-tag-title">
                  {tr("底壳与 I/O 骨架")}
                </text>
                <text x="20" y={yTag + 6} className="ex-tag-val">
                  {chassisSummary}
                </text>
                <text x="20" y={yTag + 19} className="ex-tag-sub">
                  {chassisSub}
                </text>
              </>
            );
          })()}
        </g>
      </g>

      {/* ==================== LAYER 3: STORAGE (NVMe + 2.5" SATA) ==================== */}
      <g
        className={`ex-layer ex-layer-storage ${selected === "storage" ? "is-selected" : ""}`}
        {...layerInteract("storage", tr("双盘存储层 NVMe 与 SATA"))}
      >
        {/* Lightweight aluminum drive bracket tray */}
        <polygon
          points={isoRect(0.05, 0.06, 0.95, 0.94, Y_STORAGE)}
          fill="rgba(22, 28, 38, 0.62)"
          stroke={selected === "storage" ? "#6ecbff" : "#303948"}
          strokeWidth={selected === "storage" ? 1.5 : 0.8}
          strokeDasharray={selected === "storage" ? undefined : "4 3"}
        />

        {/* 2.5" SATA HDD / SSD Bay (left-back side) */}
        <IsoSlab
          u1={0.09}
          v1={0.12}
          u2={0.54}
          v2={0.86}
          y0={Y_STORAGE - 4}
          h={9}
          topFill="url(#ex-sata-top)"
          leftFill="#191e27"
          rightFill="#12161d"
          stroke={sataStandby ? "var(--u5-ink-3)" : thermalTone(sataTemp)}
          strokeWidth={0.9}
        />
        {/* SATA metallic top label + status LED */}
        <polygon
          points={isoRect(0.15, 0.22, 0.48, 0.74, Y_STORAGE - 4)}
          fill="#222a35"
          stroke="#394456"
          strokeWidth="0.6"
        />
        {(() => {
          const [cx, cy] = pt(0.31, 0.48, Y_STORAGE - 4);
          return (
            <g>
              <circle cx={cx - 18} cy={cy - 4} r="3" fill={sataStandby ? "var(--u5-ink-3)" : thermalTone(sataTemp)} />
              <text x={cx - 10} y={cy} className="ex-chip-label">
                2.5\" SATA
              </text>
              <text x={cx - 10} y={cy + 12} className="ex-chip-sub">
                {online ? fmtTemp(sataTemp, sataStandby) : "—"}
              </text>
            </g>
          );
        })()}

        {/* M.2 2280 NVMe SSD Stick (right side) */}
        <IsoSlab
          u1={0.62}
          v1={0.14}
          u2={0.88}
          v2={0.86}
          y0={Y_STORAGE - 2}
          h={4.5}
          topFill="url(#ex-nvme-top)"
          leftFill="#0d1520"
          rightFill="#091018"
          stroke={thermalTone(nvmeTemp)}
          strokeWidth={1}
        />
        {/* Gold M.2 connector fingers */}
        <polygon points={isoRect(0.63, 0.14, 0.87, 0.19, Y_STORAGE - 2)} fill="#c69c4b" />
        {/* NVMe controller & NAND packages */}
        <polygon points={isoRect(0.66, 0.26, 0.84, 0.42, Y_STORAGE - 2)} fill="#253041" stroke="#475569" strokeWidth="0.5" />
        <polygon points={isoRect(0.66, 0.48, 0.84, 0.64, Y_STORAGE - 2)} fill="#1d2635" stroke="#3b4759" strokeWidth="0.5" />
        <polygon points={isoRect(0.66, 0.69, 0.84, 0.81, Y_STORAGE - 2)} fill="#1d2635" stroke="#3b4759" strokeWidth="0.5" />
        {(() => {
          const [cx, cy] = pt(0.75, 0.54, Y_STORAGE - 2);
          return (
            <g>
              <circle cx={cx - 12} cy={cy - 12} r="3" fill={thermalTone(nvmeTemp)} />
              <text x={cx - 4} y={cy - 8} className="ex-chip-label">
                M.2 NVMe
              </text>
              <text x={cx - 4} y={cy + 4} className="ex-chip-sub">
                {online ? fmtTemp(nvmeTemp) : "—"}
              </text>
            </g>
          );
        })()}

        {/* Layer 3 Callout (Right) */}
        <g className="ex-callout">
          {(() => {
            const anchor = pt(0.95, 0.42, Y_STORAGE);
            const yTag = Y_STORAGE + 38;
            return (
              <>
                <polyline
                  points={`${anchor[0].toFixed(1)},${anchor[1].toFixed(1)} 568,${yTag} 586,${yTag}`}
                  fill="none"
                  stroke={selected === "storage" ? "var(--u5-blue)" : "var(--u5-hairline)"}
                  strokeWidth={selected === "storage" ? "1.4" : "1"}
                />
                <circle
                  cx={anchor[0]}
                  cy={anchor[1]}
                  r="2.8"
                  fill={selected === "storage" ? "var(--u5-blue)" : thermalTone(nvmeTemp)}
                />
                <rect
                  x="586"
                  y={yTag - 25}
                  width="164"
                  height="50"
                  rx="8"
                  className={`ex-tag-bg ${selected === "storage" ? "is-selected" : ""}`}
                />
                <text x="596" y={yTag - 9} className="ex-tag-title">
                  {tr("双盘存储层")}
                </text>
                <text x="596" y={yTag + 6} className="ex-tag-val">
                  {storageSummary}
                </text>
                <text x="596" y={yTag + 19} className="ex-tag-sub">
                  {storageSub}
                </text>
              </>
            );
          })()}
        </g>
      </g>

      {/* ==================== LAYER 2: MAINBOARD (N150 + DDR4 + VRM + 6x i226-V) ==================== */}
      <g
        className={`ex-layer ex-layer-board ${selected === "board" ? "is-selected" : ""}`}
        {...layerInteract("board", tr("核心主板与芯片层"))}
      >
        <IsoSlab
          u1={0.03}
          v1={0.04}
          u2={0.97}
          v2={0.96}
          y0={Y_BOARD}
          h={6}
          topFill="url(#ex-pcb-top)"
          leftFill="#0e1621"
          rightFill="#0a1018"
          stroke={selected === "board" ? "#6ecbff" : "#2d3c52"}
          strokeWidth={selected === "board" ? 1.6 : 0.9}
        />

        {/* Subtle PCB copper traces */}
        {[0.28, 0.42, 0.56, 0.7].map((u, idx) => {
          const a = pt(u, 0.54, Y_BOARD);
          const b = pt(u, 0.84, Y_BOARD);
          return <line key={idx} x1={a[0]} y1={a[1]} x2={b[0]} y2={b[1]} stroke="#273a54" strokeWidth="0.7" />;
        })}

        {/* Intel N150 SoC Package + Metallic IHS */}
        <IsoSlab
          u1={0.34}
          v1={0.28}
          u2={0.62}
          v2={0.62}
          y0={Y_BOARD - 5}
          h={5}
          topFill="url(#ex-ihs)"
          leftFill="#475569"
          rightFill="#334155"
          stroke={thermalTone(cpuTemp)}
          strokeWidth={1.2}
        />
        {(() => {
          const [cx, cy] = pt(0.48, 0.45, Y_BOARD - 5);
          return (
            <g>
              <circle cx={cx - 18} cy={cy - 4} r="3.2" fill={thermalTone(cpuTemp)} />
              <text x={cx - 10} y={cy} className="ex-chip-label ex-chip-dark">
                Intel N150
              </text>
              <text x={cx - 10} y={cy + 12} className="ex-chip-sub ex-chip-dark">
                {online ? fmtTemp(cpuTemp) : "—"}
              </text>
            </g>
          );
        })()}

        {/* DDR4 SO-DIMM Slot (top-left of PCB) */}
        <IsoSlab
          u1={0.08}
          v1={0.12}
          u2={0.28}
          v2={0.72}
          y0={Y_BOARD - 4}
          h={4}
          topFill="#182b24"
          leftFill="#10201a"
          rightFill="#0b1713"
          stroke="#2dd4bf"
          strokeWidth={0.8}
        />
        {/* 4 DRAM ICs on SO-DIMM */}
        {[0.18, 0.31, 0.44, 0.57].map((v, idx) => (
          <polygon key={idx} points={isoRect(0.11, v, 0.25, v + 0.09, Y_BOARD - 4)} fill="#11161f" stroke="#2d3b4d" strokeWidth="0.4" />
        ))}
        {(() => {
          const [cx, cy] = pt(0.18, 0.42, Y_BOARD - 4);
          return (
            <text x={cx - 14} y={cy + 2} className="ex-chip-micro">
              DDR4
            </text>
          );
        })()}

        {/* VRM Inductors + ITE IT8784E Super I/O (top-right of PCB) */}
        <IsoSlab
          u1={0.7}
          v1={0.14}
          u2={0.9}
          v2={0.44}
          y0={Y_BOARD - 4}
          h={4}
          topFill="#242936"
          leftFill="#181c26"
          rightFill="#12151d"
          stroke={thermalTone(vrmTemp)}
          strokeWidth={0.9}
        />
        {(() => {
          const [cx, cy] = pt(0.8, 0.29, Y_BOARD - 4);
          return (
            <g>
              <text x={cx - 12} y={cy - 1} className="ex-chip-micro">
                VRM
              </text>
              <text x={cx - 12} y={cy + 9} className="ex-chip-micro">
                {online ? fmtTemp(vrmTemp) : "—"}
              </text>
            </g>
          );
        })()}

        {/* ITE IT8784E Super I/O chip */}
        <polygon
          points={isoRect(0.72, 0.5, 0.88, 0.66, Y_BOARD)}
          fill="#1f2733"
          stroke={thermalTone(boardTemp)}
          strokeWidth="0.8"
        />
        {(() => {
          const [cx, cy] = pt(0.8, 0.58, Y_BOARD);
          return (
            <text x={cx - 14} y={cy + 3} className="ex-chip-micro">
              IT8784E
            </text>
          );
        })()}

        {/* 6x Intel i226-V 2.5GbE Controller Array along front-left edge */}
        {[0, 1, 2, 3, 4, 5].map((i) => {
          const uA = 0.14 + i * 0.132;
          const port = online ? ports.find((p) => p.id === `ETH${i}`) : undefined;
          const up = Boolean(port?.status.startsWith("up"));
          return (
            <polygon
              key={i}
              points={isoRect(uA, 0.78, uA + 0.088, 0.89, Y_BOARD)}
              fill="#151c28"
              stroke={up ? "var(--u5-blue)" : "#3a4659"}
              strokeWidth={up ? "0.95" : "0.6"}
            />
          );
        })}

        {/* Layer 2 Callout (Left) */}
        <g className="ex-callout">
          {(() => {
            const anchor = pt(0.03, 0.45, Y_BOARD);
            const yTag = Y_BOARD + 24;
            return (
              <>
                <polyline
                  points={`${anchor[0].toFixed(1)},${anchor[1].toFixed(1)} 192,${yTag} 174,${yTag}`}
                  fill="none"
                  stroke={selected === "board" ? "var(--u5-blue)" : "var(--u5-hairline)"}
                  strokeWidth={selected === "board" ? "1.4" : "1"}
                />
                <circle
                  cx={anchor[0]}
                  cy={anchor[1]}
                  r="2.8"
                  fill={selected === "board" ? "var(--u5-blue)" : thermalTone(cpuTemp)}
                />
                <rect
                  x="10"
                  y={yTag - 25}
                  width="164"
                  height="50"
                  rx="8"
                  className={`ex-tag-bg ${selected === "board" ? "is-selected" : ""}`}
                />
                <text x="20" y={yTag - 9} className="ex-tag-title">
                  {tr("N150 主板与内存")}
                </text>
                <text x="20" y={yTag + 6} className="ex-tag-val">
                  {boardSummary}
                </text>
                <text x="20" y={yTag + 19} className="ex-tag-sub">
                  {boardSub}
                </text>
              </>
            );
          })()}
        </g>
      </g>

      {/* ==================== LAYER 1: TOP CNC HEATSINK & FAN ==================== */}
      <g
        className={`ex-layer ex-layer-cooling ${selected === "cooling" ? "is-selected" : ""}`}
        {...layerInteract("cooling", tr("顶盖 CNC 散热鳍片与主动风扇层"))}
      >
        <IsoSlab
          u1={0}
          v1={0}
          u2={1}
          v2={1}
          y0={Y_TOP}
          h={15}
          topFill="url(#ex-alu-top)"
          leftFill="url(#ex-alu-left)"
          rightFill="url(#ex-alu-right)"
          stroke={selected === "cooling" ? "#6ecbff" : "#343d4c"}
          strokeWidth={selected === "cooling" ? 1.6 : 0.9}
        />

        {/* CNC extruded aluminum cooling fins running front-to-back along v */}
        {Array.from({ length: 13 }, (_, idx) => {
          const uA = 0.04 + idx * 0.072;
          const uB = uA + 0.036;
          return (
            <polygon
              key={idx}
              points={isoRect(uA, 0.03, uB, 0.97, Y_TOP)}
              fill="#28303d"
              stroke="#12161d"
              strokeWidth="0.5"
              opacity="0.88"
            />
          );
        })}

        {/* Recessed circular fan bay + true-isometric 7-blade impeller */}
        <g transform={`translate(${fanCenter[0].toFixed(1)}, ${fanCenter[1].toFixed(1)}) matrix(0.62, 0.21, -0.60, 0.23, 0, 0)`}>
          <circle r="76" fill="#0d1118" stroke="#3c4657" strokeWidth="3.5" />
          <circle r="66" fill="#080b10" stroke="#222a36" strokeWidth="1.5" />
          {/* 7-blade impeller driven by real RPM */}
          <FanRotor rpm={rpm} radius={64}>
            {[0, 1, 2, 3, 4, 5, 6].map((i) => (
              <path
                key={i}
                transform={`rotate(${i * (360 / 7)})`}
                d="M 4 -12 C 26 -16 48 -38 56 -52 C 62 -40 50 -10 18 -3 Z"
                fill="url(#ex-blade)"
                stroke="#4d5a6f"
                strokeWidth="1"
              />
            ))}
          </FanRotor>
          {/* Center fan hub */}
          <circle r="18" fill="#1b212b" stroke="#536075" strokeWidth="1.8" />
          <circle r="6" fill={rpm && rpm > 0 ? "var(--u5-blue)" : "var(--u5-ink-3)"} />
        </g>

        {/* Layer 1 Callout (Right) */}
        <g className="ex-callout">
          {(() => {
            const anchor = pt(0.98, 0.24, Y_TOP + 4);
            const yTag = Y_TOP + 34;
            return (
              <>
                <polyline
                  points={`${anchor[0].toFixed(1)},${anchor[1].toFixed(1)} 568,${yTag} 586,${yTag}`}
                  fill="none"
                  stroke={selected === "cooling" ? "var(--u5-blue)" : "var(--u5-hairline)"}
                  strokeWidth={selected === "cooling" ? "1.4" : "1"}
                />
                <circle
                  cx={anchor[0]}
                  cy={anchor[1]}
                  r="2.8"
                  fill={selected === "cooling" ? "var(--u5-blue)" : rpm && rpm > 0 ? "var(--u5-ok)" : "var(--u5-ink-3)"}
                />
                <rect
                  x="586"
                  y={yTag - 25}
                  width="164"
                  height="50"
                  rx="8"
                  className={`ex-tag-bg ${selected === "cooling" ? "is-selected" : ""}`}
                />
                <text x="596" y={yTag - 9} className="ex-tag-title">
                  {tr("顶盖散热与风扇")}
                </text>
                <text x="596" y={yTag + 6} className="ex-tag-val">
                  {coolingSummary}
                </text>
                <text x="596" y={yTag + 19} className="ex-tag-sub">
                  {online && fan ? tr("PECI {0}°C / 启转 {1}°C", fan.cpuPeciC, fan.autoStartC) : tr("等待遥测")}
                </text>
              </>
            );
          })()}
        </g>
      </g>
    </svg>
  );
}

export function ExplodedInspector({
  layer,
  router,
  storage,
  ports,
  fan,
  io,
  online,
  status,
}: {
  layer: ExplodedLayer;
  router: NetworkSnapshot["router"];
  storage: StorageDrive[];
  ports: EthernetPort[];
  fan?: FanTelemetry;
  io?: HardwareIOTelemetry;
  online: boolean;
  status: string;
}) {
  if (!online) {
    return <div className="bk-inspector">{status || tr("等待遥测数据")}</div>;
  }

  if (layer === "cooling") {
    const modeLabel = !fan
      ? tr("暂无传感器")
      : fan.mode === "auto"
        ? tr("BIOS 智能温控")
        : fan.mode === "full"
          ? tr("全速散热")
          : tr("手动 PWM {0}%", fan.dutyPct);
    return (
      <div className="bk-inspector">
        <div className="bk-line">
          <strong>{tr("顶盖 CNC 散热与主动风扇")}</strong>
          <span>{fan ? `${fan.rpm} RPM / ${modeLabel}` : "—"}</span>
        </div>
        {fan && (
          <div className="bk-detail">
            <span>{tr("芯片 {0}", fan.chip)}</span>
            <span>CPU PECI {fan.cpuPeciC}°C</span>
            <span>
              {tr("温控曲线 停转 {0}°C / 启转 {1}°C / 满速 {2}°C", fan.autoStopC, fan.autoStartC, fan.autoFullC)}
            </span>
          </div>
        )}
      </div>
    );
  }

  if (layer === "board") {
    const memPct =
      typeof router.memTotalGb === "number" && router.memTotalGb > 0 && typeof router.memUsedGb === "number"
        ? Math.round((router.memUsedGb / router.memTotalGb) * 100)
        : undefined;
    const cores = router.cpuCores ? router.cpuCores.map((c, idx) => `C${idx} ${c.toFixed(0)}%`).join(" / ") : "—";
    return (
      <div className="bk-inspector">
        <div className="bk-line">
          <strong>{tr("核心主板 (Intel N150 + DDR4 + 6× i226-V)")}</strong>
          <span>
            CPU {fmtTemp(fan?.cpuPeciC ?? router.tempC)} / RAPL{" "}
            {router.cpuPowerW != null ? `${router.cpuPowerW.toFixed(1)} W` : "—"}
          </span>
        </div>
        <div className="bk-detail">
          <span>
            {tr("CPU 负载 {0} ({1})", typeof router.cpuLoadPct === "number" ? `${router.cpuLoadPct.toFixed(1)}%` : "—", cores)}
          </span>
          <span>
            {tr("内存 {0} / {1}{2}", fmtGb(router.memUsedGb), fmtGb(router.memTotalGb), memPct != null ? ` (${memPct}%)` : "")}
          </span>
          {fan && (
            <>
              <span>{tr("主板 {0}°C", fan.boardTempC)}</span>
              <span>VRM {fan.vrmTempC}°C</span>
            </>
          )}
        </div>
      </div>
    );
  }

  if (layer === "storage") {
    const { nvme, sata } = findPrimaryDrives(storage);
    const drives = [nvme, sata].filter((d): d is StorageDrive => Boolean(d));
    return (
      <div className="bk-inspector">
        <div className="bk-line">
          <strong>{tr("内置双盘存储 (M.2 NVMe + 2.5\" SATA)")}</strong>
          <span>
            NVMe {fmtTemp(nvme?.tempC)} / SATA {fmtTemp(sata?.tempC, sata?.state === "standby")}
          </span>
        </div>
        {drives.length === 0 ? (
          <div>{tr("暂无磁盘遥测")}</div>
        ) : (
          <div className="bk-exploded-drives">
            {drives.map((d) => {
              const pct = d.totalGb > 0 ? Math.round((d.usedGb / d.totalGb) * 100) : 0;
              const isStandby = d.state === "standby";
              return (
                <div className="bk-device" key={d.id}>
                  <div className="bk-line">
                    <strong>{d.name}</strong>
                    <span>
                      {isStandby ? tr("休眠中") : fmtTemp(d.tempC)} / {fmtGb(d.usedGb)} / {fmtGb(d.totalGb)} ({pct}%)
                    </span>
                  </div>
                  <div className="bk-detail">
                    <span>{d.model}</span>
                    <span>{d.mountPoint}</span>
                    <span>{d.filesystem}</span>
                    <span>
                      {tr("读 {0} / 写 {1}", isValidNum(d.readMBs) && d.readMBs >= 0 ? `${fmtBytes(d.readMBs * 1024 * 1024)}/s` : "—", isValidNum(d.writeMBs) && d.writeMBs >= 0 ? `${fmtBytes(d.writeMBs * 1024 * 1024)}/s` : "—")}
                    </span>
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </div>
    );
  }

  const upPorts = ports.filter((p) => p.status.startsWith("up"));
  const usbConnected = io ? [...io.usb2Slots, ...io.usb3Slots].filter((s) => s.state === "connected").length : 0;
  return (
    <div className="bk-inspector">
      <div className="bk-line">
        <strong>{tr("铝合金底壳与物理 I/O 骨架")}</strong>
        <span>
          {tr("2.5G 网口 {0}/6 在线 / USB {1}/4 已插", upPorts.length, usbConnected)}
        </span>
      </div>
      <div className="bk-detail">
        <span>
          {tr("在线网口 {0}", upPorts.length > 0
            ? upPorts.map((p) => `${p.id} (${fmtCompactRate(p.speedMbps)})`).join(" / ")
            : tr("无"))}
        </span>
        <span>HDMI {io?.hdmi === "connected" ? tr("已连接") : tr("未连接")}</span>
        <span>DP {io?.dp === "connected" ? tr("已连接") : tr("未连接")}</span>
      </div>
    </div>
  );
}
