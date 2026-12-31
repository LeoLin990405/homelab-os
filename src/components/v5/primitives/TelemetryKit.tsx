import React, { useId } from "react";

export type TelemetryTone = "default" | "ok" | "warn" | "bad" | "blue" | "offline";

function toneColorVar(tone: TelemetryTone): string {
  switch (tone) {
    case "ok":
      return "var(--u5-ok)";
    case "warn":
      return "var(--u5-warn)";
    case "bad":
      return "var(--u5-bad)";
    case "blue":
      return "var(--u5-blue)";
    case "offline":
      return "var(--u5-offline)";
    default:
      return "var(--u5-ink)";
  }
}

function toneTextCls(tone: TelemetryTone): string {
  switch (tone) {
    case "ok":
      return "text-[var(--u5-ok)]";
    case "warn":
      return "text-[var(--u5-warn)]";
    case "bad":
      return "text-[var(--u5-bad)]";
    case "blue":
      return "text-[var(--u5-blue)]";
    case "offline":
      return "text-[var(--u5-offline)]";
    default:
      return "text-[var(--u5-ink)]";
  }
}

function toneDotCls(tone: TelemetryTone): string {
  switch (tone) {
    case "ok":
      return "bg-[var(--u5-ok)]";
    case "warn":
      return "bg-[var(--u5-warn)]";
    case "bad":
      return "bg-[var(--u5-bad)]";
    case "blue":
      return "bg-[var(--u5-blue)]";
    default:
      return "bg-[var(--u5-offline)]";
  }
}

function toneBadgeCls(tone: TelemetryTone): string {
  switch (tone) {
    case "ok":
      return "bg-[var(--u5-ok-soft)] text-[var(--u5-ok)]";
    case "warn":
      return "bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]";
    case "bad":
      return "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
    case "blue":
      return "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]";
    default:
      return "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]";
  }
}

/** Unified Precision Panel Surface across all Homelab OS domains. */
export function InstrumentPanel({
  title,
  subtitle,
  tone,
  badge,
  badgeTone = "default",
  actions,
  children,
  className = "",
}: {
  title: string;
  subtitle?: string;
  tone?: TelemetryTone;
  badge?: string;
  badgeTone?: TelemetryTone;
  actions?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <section
      className={`flex flex-col gap-3.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4 shadow-[var(--u5-shadow-card)] ${className}`}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          {tone && <span className={`h-2 w-2 shrink-0 rounded-full ${toneDotCls(tone)}`} />}
          <h2 className="truncate text-[length:var(--u5-fs-md)] font-semibold tracking-[-0.01em] text-[var(--u5-ink)]">
            {title}
          </h2>
          {badge && <span className={`u5-badge shrink-0 ${toneBadgeCls(badgeTone)}`}>{badge}</span>}
          {subtitle && (
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{subtitle}</span>
          )}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-1.5">{actions}</div>}
      </div>
      {children}
    </section>
  );
}

/** Zero-CLS Precision Metric Tile with fixed-width tabular readout and optional sparkline. */
export function KpiMetricTile({
  label,
  value,
  unit,
  detail,
  tone = "default",
  sparkline,
  className = "",
}: {
  label: string;
  value: string | number;
  unit?: string;
  detail?: React.ReactNode;
  tone?: TelemetryTone;
  sparkline?: number[];
  className?: string;
}) {
  return (
    <div
      className={`flex min-h-[84px] flex-col justify-between gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 px-3.5 py-3 ${className}`}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{label}</span>
        {sparkline && sparkline.length >= 2 && (
          <MiniSparkline values={sparkline} tone={tone === "default" ? "blue" : tone} width={54} height={18} />
        )}
      </div>
      <div className="u5-mono flex items-baseline gap-1 leading-none">
        <span className={`text-[20px] font-semibold tracking-[-0.02em] ${toneTextCls(tone)}`}>{value}</span>
        {unit && <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{unit}</span>}
      </div>
      {detail && <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{detail}</div>}
    </div>
  );
}

/** Braun/Apple-style 220-degree precision SVG arc gauge for Temp, Fan RPM, Load, or Utilization. */
export function PrecisionGauge({
  label,
  value,
  max,
  unit,
  displayValue,
  sublabel,
  warnAt,
  badAt,
  tone,
}: {
  label: string;
  value: number;
  max: number;
  unit?: string;
  displayValue?: string;
  sublabel?: string;
  warnAt?: number;
  badAt?: number;
  tone?: TelemetryTone;
}) {
  const safeMax = max > 0 ? max : 100;
  const clamped = Math.max(0, Math.min(safeMax, Number.isFinite(value) ? value : 0));
  const ratio = clamped / safeMax;
  const resolvedTone: TelemetryTone =
    tone ??
    (typeof badAt === "number" && clamped >= badAt
      ? "bad"
      : typeof warnAt === "number" && clamped >= warnAt
        ? "warn"
        : clamped > 0
          ? "blue"
          : "offline");

  const r = 40;
  const cx = 56;
  const cy = 54;
  const arcLen = Math.PI * r * (220 / 180);
  const dashOffset = arcLen * (1 - ratio);

  return (
    <div className="flex min-w-0 flex-col items-center justify-between gap-1 overflow-hidden rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 px-2.5 py-2.5 text-center">
      <span className="w-full truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{label}</span>
      <div className="relative aspect-[112/74] w-full max-w-[112px]">
        <svg viewBox="0 0 112 74" className="h-full w-full" aria-hidden="true">
          <path
            d={`M ${cx - r * Math.cos((20 * Math.PI) / 180)} ${cy + r * Math.sin((20 * Math.PI) / 180)} A ${r} ${r} 0 1 1 ${cx + r * Math.cos((20 * Math.PI) / 180)} ${cy + r * Math.sin((20 * Math.PI) / 180)}`}
            fill="none"
            stroke="var(--u5-border)"
            strokeWidth="7"
            strokeLinecap="round"
          />
          <path
            d={`M ${cx - r * Math.cos((20 * Math.PI) / 180)} ${cy + r * Math.sin((20 * Math.PI) / 180)} A ${r} ${r} 0 1 1 ${cx + r * Math.cos((20 * Math.PI) / 180)} ${cy + r * Math.sin((20 * Math.PI) / 180)}`}
            fill="none"
            stroke={toneColorVar(resolvedTone)}
            strokeWidth="7"
            strokeLinecap="round"
            strokeDasharray={arcLen}
            strokeDashoffset={dashOffset}
            style={{ transition: "stroke-dashoffset 280ms var(--u5-ease-out), stroke 200ms ease" }}
          />
        </svg>
        <div className="u5-mono pointer-events-none absolute inset-0 flex flex-col items-center justify-end pb-1">
          <span className={`text-[17px] font-semibold leading-none tracking-[-0.02em] ${toneTextCls(resolvedTone)}`}>
            {displayValue ?? (Number.isInteger(clamped) ? String(clamped) : clamped.toFixed(1))}
          </span>
          {unit && <span className="mt-0.5 text-[11px] text-[var(--u5-ink-3)]">{unit}</span>}
        </div>
      </div>
      {sublabel && <span className="u5-mono w-full truncate text-[11px] text-[var(--u5-ink-3)]">{sublabel}</span>}
    </div>
  );
}

export interface CapacitySegment {
  id: string;
  label: string;
  value: number;
  tone: TelemetryTone;
  displayValue?: string;
}

/** Stacked Multi-Segment Capacity Bar with aligned tabular legend. */
export function SegmentedCapacityBar({
  total,
  segments,
  unit = "GB",
  heightClass = "h-2.5",
}: {
  total: number;
  segments: CapacitySegment[];
  unit?: string;
  heightClass?: string;
}) {
  const safeTotal = total > 0 ? total : Math.max(1, segments.reduce((acc, s) => acc + Math.max(0, s.value), 0));
  return (
    <div className="flex flex-col gap-2">
      <div className={`flex w-full overflow-hidden rounded-full bg-[var(--u5-pill-track)] ${heightClass}`}>
        {segments.map((seg) => {
          const pct = Math.max(0, Math.min(100, (Math.max(0, seg.value) / safeTotal) * 100));
          if (pct <= 0.2) return null;
          return (
            <div
              key={seg.id}
              className="h-full first:rounded-l-full last:rounded-r-full"
              style={{
                width: `${pct.toFixed(2)}%`,
                backgroundColor: toneColorVar(seg.tone),
                transition: "width 240ms var(--u5-ease-out)",
              }}
              title={`${seg.label}: ${seg.displayValue ?? `${seg.value.toFixed(1)} ${unit}`}`}
            />
          );
        })}
      </div>
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-[length:var(--u5-fs-xs)]">
        {segments.map((seg) => (
          <div key={seg.id} className="flex items-center gap-1.5">
            <span
              className="h-2 w-2 shrink-0 rounded-full"
              style={{ backgroundColor: toneColorVar(seg.tone) }}
            />
            <span className="text-[var(--u5-ink-2)]">{seg.label}</span>
            <span className="u5-mono font-medium text-[var(--u5-ink)]">
              {seg.displayValue ?? `${seg.value.toFixed(1)} ${unit}`}
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}

/** Crisp SVG area+stroke sparkline using semantic tokens. */
export function MiniSparkline({
  values,
  tone = "blue",
  width = 120,
  height = 28,
}: {
  values: number[];
  tone?: TelemetryTone;
  width?: number;
  height?: number;
}) {
  const gradId = useId();
  if (values.length < 2) return null;
  const minV = Math.min(...values);
  const maxV = Math.max(...values);
  const span = Math.max(1e-6, maxV - minV);
  const padY = 3;
  const innerH = Math.max(4, height - padY * 2);
  const coords = values.map((v, idx) => {
    const x = (idx / (values.length - 1)) * width;
    const y = padY + (1 - (v - minV) / span) * innerH;
    return { x, y };
  });
  const linePts = coords.map((c) => `${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(" ");
  const areaPath = `M 0,${height} L ${coords.map((c) => `${c.x.toFixed(1)},${c.y.toFixed(1)}`).join(" L ")} L ${width},${height} Z`;
  const last = coords[coords.length - 1];
  const color = toneColorVar(tone);

  return (
    <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} className="shrink-0 overflow-visible" aria-hidden="true">
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={color} stopOpacity="0.22" />
          <stop offset="100%" stopColor={color} stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d={areaPath} fill={`url(#${gradId})`} />
      <polyline fill="none" stroke={color} strokeWidth="1.65" strokeLinecap="round" strokeLinejoin="round" points={linePts} />
      <circle cx={last.x} cy={last.y} r="2.2" fill={color} />
    </svg>
  );
}

/** Zero-CLS matched-height placeholder skeleton. */
export function InstrumentSkeleton({ lines = 3, minHeightClass = "min-h-[120px]" }: { lines?: number; minHeightClass?: string }) {
  return (
    <div
      className={`flex flex-col justify-center gap-2.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4 ${minHeightClass}`}
      aria-busy="true"
    >
      {Array.from({ length: lines }, (_, i) => (
        <div
          key={i}
          className="h-3 animate-pulse rounded-[var(--u5-r-xs)] bg-[var(--u5-subtle)]"
          style={{ width: i === 0 ? "38%" : i === lines - 1 ? "64%" : "92%" }}
        />
      ))}
    </div>
  );
}

/** Actionable empty / error surface that directs the user instead of apologizing. */
export function ActionEmptyState({
  title,
  detail,
  actionLabel,
  onAction,
}: {
  title: string;
  detail?: string;
  actionLabel?: string;
  onAction?: () => void;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-[var(--u5-r-sm)] border border-dashed border-[var(--u5-border)] bg-[var(--u5-subtle)]/35 px-4 py-3.5">
      <div className="flex min-w-0 flex-col gap-0.5">
        <span className="text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)]">{title}</span>
        {detail && <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{detail}</span>}
      </div>
      {actionLabel && onAction && (
        <button type="button" onClick={onAction} className="u5-btn u5-btn-secondary h-[28px] px-3 text-[length:var(--u5-fs-xs)]">
          {actionLabel}
        </button>
      )}
    </div>
  );
}
