import { tr } from "../i18n/index.ts";
import { useEffect, useId, useState } from "react";
import {
  IconFan as Fan,
  IconShieldCheck as ShieldCheck,
} from "./v5/KubaiIcons";
import { controlFan } from "../engine/liveAdapter";
import type { FanCommand, FanTelemetry } from "../types/network";

const modes = { auto: tr("自动启停"), manual: tr("手动控速"), full: tr("满速散热") } as const;
const badges = { auto: tr("BIOS 自动启停"), manual: tr("手动控速"), full: tr("满速强冷") };
const presets = [
  { name: tr("原厂静音"), autoStartC: 40, autoRampC: 45, autoFullC: 75, autoStartPct: 47 },
  { name: tr("日常均衡"), autoStartC: 36, autoRampC: 42, autoFullC: 70, autoStartPct: 48 },
  { name: tr("积极散热"), autoStartC: 32, autoRampC: 38, autoFullC: 65, autoStartPct: 52 },
];
const duties = [45, 50, 55, 60, 65, 70, 75, 80, 85, 90, 95, 100];

function FanCurve({ fan: f }: { fan: FanTelemetry }) {
  const chartGradId = useId().replace(/:/g, "") + "-bk-chart";
  const [probe, setProbe] = useState<number>();
  const { autoStopC: stop, autoStartC: start, autoRampC: ramp, autoFullC: full, autoStartPct: pct, cpuPeciC: cpu } = f;
  const low = Math.min(20, stop - 4, Math.floor(cpu) - 2),
    high = Math.max(85, full + 4, Math.ceil(cpu) + 2);
  const left = 40,
    right = 428,
    plotW = right - left,
    bottom = 96,
    top = 24,
    plotH = bottom - top;
  const x = (t: number) => left + ((t - low) / (high - low)) * plotW;
  const y = (p: number) => bottom - (p / 100) * plotH;
  const duty = (t: number) =>
    t < start ? 0 : t <= ramp ? pct : t >= full ? 100 : pct + ((100 - pct) * (t - ramp)) / (full - ramp);
  const path = `M${left} ${bottom}H${x(start)}V${y(pct)}H${x(ramp)}L${x(full)} ${top}H${right}`;
  const currentY = cpu >= stop && cpu < start && f.rpm > 0 ? y(pct) : y(duty(cpu));
  const points = [
    [tr("停转"), stop, 0],
    [tr("启转"), start, pct],
    [tr("爬升"), ramp, pct],
    [tr("满速"), full, 100],
  ] as const;
  return (
    <div className="bk-curve">
      <div className="bk-line bk-curve-head">
        <strong>{tr("温控曲线")}</strong>
        <span>{probe == null ? tr("起步 PWM {0}%", pct) : tr("{0}°C / 目标 {1}%", probe, Math.round(duty(probe)))}</span>
      </div>
      <svg
        viewBox="0 0 440 118"
        role="img"
        aria-label={tr("CPU PECI {0}°C，起步 PWM {1}%", cpu, pct)}
        tabIndex={0}
        onPointerMove={(e) => {
          const matrix = e.currentTarget.getScreenCTM();
          if (!matrix) return;
          const cursor = new DOMPoint(e.clientX, e.clientY).matrixTransform(matrix.inverse());
          setProbe(Math.round(Math.max(low, Math.min(high, low + ((cursor.x - left) * (high - low)) / plotW))));
        }}
        onPointerLeave={() => setProbe(undefined)}
        onBlur={() => setProbe(undefined)}
        onKeyDown={(e) => {
          if (e.key === "Escape") setProbe(undefined);
          if (e.key === "ArrowRight" || e.key === "ArrowLeft") {
            e.preventDefault();
            setProbe(Math.max(low, Math.min(high, Math.round(probe ?? cpu) + (e.key === "ArrowRight" ? 1 : -1))));
          }
        }}
      >
        <defs>
          <linearGradient id={chartGradId} x2="0" y2="1">
            <stop stopColor="var(--u5-blue)" stopOpacity=".20" />
            <stop offset="1" stopColor="var(--u5-blue)" stopOpacity=".02" />
          </linearGradient>
        </defs>
        {[0, 50, 100].map((p) => (
          <g key={p}>
            <text x="35" y={y(p) + 4} textAnchor="end">
              {p}%
            </text>
            <path d={`M${left} ${y(p)}H${right}`} stroke="var(--u5-border-strong)" strokeDasharray="3 4" />
          </g>
        ))}
        {[20, 35, 50, 65, 80].map((t) => (
          <text x={x(t)} y="113" textAnchor="middle" key={t}>
            {t}°
          </text>
        ))}
        <path d={`${path}V${bottom}Z`} fill={`url(#${chartGradId})`} />
        <path
          d={`M${x(stop)} ${bottom}V${y(pct)}H${x(start)}`}
          fill="none"
          stroke="var(--u5-blue)"
          strokeDasharray="3 3"
        />
        <path d={path} fill="none" stroke="var(--u5-blue)" strokeWidth="2.2" strokeLinejoin="round" />
        {points.map(([name, t, p]) => (
          <circle
            key={name}
            cx={x(t)}
            cy={y(p)}
            r="3.2"
            fill="var(--u5-surface)"
            stroke="var(--u5-blue)"
            strokeWidth="1.8"
          >
            <title>{`${name} ${t}°C`}</title>
          </circle>
        ))}
        <path d={`M${x(cpu)} 19V${bottom}`} stroke="var(--rate-up)" strokeDasharray="2 3" />
        <circle cx={x(cpu)} cy={currentY} r="9" className="bk-pulse" fill="var(--rate-up)" />
        <circle
          cx={x(cpu)}
          cy={currentY}
          r="4.5"
          fill="var(--rate-up)"
          stroke="var(--u5-surface)"
          strokeWidth="1.6"
        />
        <text
          x={Math.max(48, Math.min(416, x(cpu)))}
          y="14"
          textAnchor="middle"
          style={{ fill: "var(--rate-up)", fontWeight: 650 }}
        >
          {cpu}°C
        </text>
        {probe != null && (
          <g>
            <path d={`M${x(probe)} 19V${bottom}`} stroke="var(--u5-ink-3)" />
            <circle cx={x(probe)} cy={y(duty(probe))} r="3.5" fill="var(--u5-ink)" />
          </g>
        )}
      </svg>
      <div className="bk-points">
        {points.map(([label, t]) => (
          <span key={label}>
            <span>{label}</span>
            <b>{t}°</b>
          </span>
        ))}
      </div>
    </div>
  );
}

export function FanControlCard({ fan, status }: { fan?: FanTelemetry; status: string }) {
  const [pending, setPending] = useState<FanCommand>();
  const [confirmed, setConfirmed] = useState<FanTelemetry>();
  const [error, setError] = useState("");
  const [draft, setDraft] = useState<number>();
  useEffect(() => {
    setConfirmed(undefined);
  }, [fan, status]);
  const f = confirmed ?? fan;
  if (status || !f?.available)
    return (
      <section className="ui-panel bk-fan">
        <h3>
          <Fan size={17} />
          {tr("散热与风扇")}
        </h3>
        <div role="status">{status || tr("风扇控制器不可用")}</div>
      </section>
    );
  const mode = pending?.mode ?? f.mode;
  const duty = draft ?? pending?.dutyPct ?? f.dutyPct;
  const closestDutyIndex = (val: number) => {
    let bestIdx = 0;
    let bestDist = Infinity;
    for (let i = 0; i < duties.length; i++) {
      const dist = Math.abs(duties[i] - val);
      if (dist < bestDist) {
        bestDist = dist;
        bestIdx = i;
      }
    }
    return bestIdx;
  };
  async function send(command: FanCommand) {
    if (pending) return;
    setPending(command);
    setError("");
    try {
      setConfirmed(await controlFan(command));
    } catch (e) {
      setError(e instanceof Error ? e.message : tr("控制失败，请检查连接"));
    } finally {
      setPending(undefined);
      setDraft(undefined);
    }
  }
  const commit = (n: number) => {
    if (f && n !== f.dutyPct) void send({ mode: "manual", dutyPct: n });
    else setDraft(undefined);
  };
  return (
    <section className="ui-panel bk-fan" aria-busy={!!pending}>
      <div className="bk-line bk-fan-head">
        <h3 title={f.chip ? `${f.chip}${f.hwmonName ? ` (${f.hwmonName})` : ""}` : undefined}>
          <Fan size={17} />
          {tr("散热与风扇")}
        </h3>
        <span role="status" className={"bk-mode" + (f.thermalGuard ? " guarded" : "")}>
          {pending ? tr("正在写入") : f.thermalGuard ? tr("过热保护接管") : (
            <><span className="hidden sm:inline">{badges[f.mode]}</span>
              <span className="sm:hidden">{f.rpm > 0 ? tr("运行中") : tr("已停转")}</span></>
          )}
        </span>
      </div>
      <div className="bk-readings">
        <div className="bk-metric">
          <span className="bk-metric-label">{tr("转速")}</span>
          <div className="bk-speed">
            <b>{f.rpm}</b><span>RPM</span>
          </div>
        </div>
        {[
          ["CPU PECI", "CPU", f.cpuPeciC],
          [tr("主板"), tr("主板"), f.boardTempC],
          [tr("供电 VRM"), tr("供电"), f.vrmTempC],
        ].map(([label, shortLabel, t]) => (
          <div key={String(label)} className="bk-metric">
            <span className="bk-metric-label">
              <span className="hidden sm:inline">{label}</span>
              <span className="sm:hidden">{shortLabel}</span>
            </span>
            <b>{t}°C</b>
          </div>
        ))}
      </div>
      <fieldset disabled={!!pending} className="bk-segments" aria-label={tr("风扇模式")}>
        {(Object.keys(modes) as FanCommand["mode"][]).map((k) => (
          <button
            type="button"
            key={k}
            aria-pressed={mode === k}
            onClick={() => {
              if (k !== mode || f.thermalGuard) void send(k === "manual" ? { mode: k, dutyPct: 60 } : { mode: k });
            }}
          >
            {modes[k]}
          </button>
        ))}
      </fieldset>
      {mode === "auto" ? (
        <>
          <FanCurve fan={f} />
          <fieldset disabled={!!pending} className="bk-presets" aria-label={tr("曲线预设")}>
            {presets.map(({ name, ...curve }) => {
              const active = Object.entries(curve).every(([k, v]) => v === (pending ?? f)[k as keyof FanCommand]);
              return (
                <button
                  key={name}
                  type="button"
                  aria-pressed={active}
                  onClick={() => void send({ mode: "auto", ...curve })}
                >
                  <span className="bk-preset-name">{name}</span>
                  <small className="hidden sm:block">
                    {curve.autoStartC}° / {curve.autoRampC}° / {curve.autoFullC}° ({curve.autoStartPct}%)
                  </small>
                </button>
              );
            })}
          </fieldset>
          <details className="sm:hidden">
            <summary>{tr("预设参数")}</summary>
            <table className="w-full text-right text-[length:var(--u5-fs-xs)] tabular-nums">
              <thead className="text-[var(--u5-ink-3)]">
                <tr><td className="text-left">{tr("模式")}</td><td>{tr("启转")}</td><td>{tr("爬升")}</td><td>{tr("满速")}</td><td>{tr("起步")}</td></tr>
              </thead>
              <tbody>{presets.map(curve => (
                <tr key={curve.name}><th className="py-1 text-left font-medium">{curve.name}</th>
                  <td>{curve.autoStartC}°</td><td>{curve.autoRampC}°</td><td>{curve.autoFullC}°</td><td>{curve.autoStartPct}%</td></tr>
              ))}</tbody>
            </table>
          </details>
        </>
      ) : mode === "manual" ? (
        <div className="bk-manual">
          <div className="bk-line">
            <strong>{tr("手动 PWM")}</strong>
            <b>{duty}%</b>
          </div>
          <input
            aria-label={tr("手动 PWM")}
            aria-valuetext={duty + "%"}
            disabled={!!pending}
            type="range"
            min="0"
            max={duties.length - 1}
            step="1"
            value={closestDutyIndex(duty)}
            onChange={(e) => setDraft(duties[+e.currentTarget.value])}
            onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
            onPointerUp={(e) => commit(duties[+e.currentTarget.value])}
            onPointerCancel={() => setDraft(undefined)}
            onKeyUp={(e) => {
              if (draft != null) commit(duties[+e.currentTarget.value]);
            }}
            onBlur={() => setDraft(undefined)}
          />
          <div className="bk-line">
            <span>45%</span>
            <span>100%</span>
          </div>
          <p>
            <ShieldCheck size={14} />
            {tr("≥75°C 自动移交 BIOS 保护")}
          </p>
        </div>
      ) : (
        <div className="bk-manual">
          <div className="bk-line">
            <strong>{tr("满速散热")}</strong>
            <b>PWM 100%</b>
          </div>
          <progress max={100} value={100} />
        </div>
      )}
      {error && <div role="alert">{error}</div>}
    </section>
  );
}
