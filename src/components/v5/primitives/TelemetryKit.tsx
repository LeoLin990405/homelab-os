import React, { useId } from "react";

export type TelemetryTone = "default" | "ok" | "warn" | "bad" | "blue" | "offline";

/** Monochrome-first stroke/fill mapping for gauges & sparklines: nominal stays crisp ink; only warn/bad tint. */
function toneStrokeVar(tone: TelemetryTone): string {
  switch (tone) {
    case "warn":
      return "var(--u5-warn)";
    case "bad":
      return "var(--u5-bad)";
    case "offline":
      return "var(--u5-offline)";
    default:
      return "var(--u5-bar-1)";
  }
}

/** Monochrome stepped fill ladder for multi-segment bars (kills multi-hue rainbow bars). */
const MONO_LADDER = [
  "var(--u5-bar-1)",
  "var(--u5-bar-2)",
  "var(--u5-bar-3)",
  "var(--u5-bar-4)",
];

function segmentColorVar(seg: CapacitySegment, activeIndex: number): string {
  if (seg.tone === "offline") return "var(--u5-bar-track)";
  if (seg.tone === "bad") return "var(--u5-bad)";
  return MONO_LADDER[Math.min(activeIndex, MONO_LADDER.length - 1)];
}

/** Restrained numeric readout color: keep nominal digits in deep carbon ink; tint only warnings/faults. */
function toneReadoutCls(tone: TelemetryTone): string {
  switch (tone) {
    case "warn":
      return "text-[var(--u5-warn)]";
    case "bad":
      return "text-[var(--u5-bad)]";
    case "offline":
      return "text-[var(--u5-ink-3)]";
    default:
      return "text-[var(--u5-ink)]";
  }
}

function toneAlertDotCls(tone?: TelemetryTone): string | null {
  if (tone === "warn") return "bg-[var(--u5-warn)]";
  if (tone === "bad") return "bg-[var(--u5-bad)]";
  return null;
}

function toneMetaCls(tone: TelemetryTone): string {
  switch (tone) {
    case "warn":
      return "border-[var(--u5-warn)]/30 bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]";
    case "bad":
      return "border-[var(--u5-bad)]/30 bg-[var(--u5-bad-soft)] text-[var(--u5-bad)]";
    default:
      return "border-[var(--u5-border)] bg-transparent text-[var(--u5-ink-3)]";
  }
}

/**
 * Unified Architectural Section / Cell Surface (Vercel Geist × Linear).
 * - variant="section" (default): continuous flat band separated by a single 1px bottom hairline (no floating card box).
 * - variant="cell": flat 1px bordered architectural cell for multi-column grids (no drop shadow).
 * Section headers omit decorative green dots and pastel pill blobs; dots appear only for genuine warn/bad alerts.
 */
export function InstrumentPanel({
  title,
  subtitle,
  tone,
  badge,
  badgeTone = "default",
  actions,
  children,
  className = "",
  variant = "section",
}: {
  title: string;
  subtitle?: string;
  tone?: TelemetryTone;
  badge?: string;
  badgeTone?: TelemetryTone;
  actions?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
  variant?: "section" | "cell";
}) {
  const alertDot = toneAlertDotCls(tone);
  const isAlertBadge = badgeTone === "warn" || badgeTone === "bad";
  const containerCls =
    variant === "cell"
      ? "flex flex-col gap-3.5 rounded-[var(--u5-r-panel)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)] p-4"
      : "flex flex-col gap-4 border-b border-[var(--u5-hairline)] pb-6 last:border-b-0 last:pb-0";

  return (
    <section className={`${containerCls} ${className}`}>
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 flex-1 flex-col gap-0.5">
          <div className="flex min-w-0 flex-wrap items-baseline gap-x-2.5 gap-y-0.5">
            <div className="flex min-w-0 items-center gap-2">
              {alertDot && <span className={`h-1.5 w-1.5 shrink-0 rounded-full ${alertDot}`} />}
              <h2 className="truncate text-[length:var(--u5-fs-md)] font-semibold tracking-[-0.015em] text-[var(--u5-ink)]">
                {title}
              </h2>
            </div>
            {badge &&
              (isAlertBadge ? (
                <span className={`u5-badge shrink-0 border ${toneMetaCls(badgeTone)}`}>{badge}</span>
              ) : (
                <span className="u5-mono shrink-0 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{badge}</span>
              ))}
          </div>
          {subtitle && (
            <span className="truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{subtitle}</span>
          )}
        </div>
        {actions && <div className="flex shrink-0 flex-wrap items-center gap-1.5">{actions}</div>}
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
      className={`flex min-h-[80px] flex-col justify-between gap-1.5 rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-transparent px-3.5 py-3 ${className}`}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{label}</span>
        {sparkline && sparkline.length >= 2 && (
          <MiniSparkline values={sparkline} tone={tone} width={54} height={18} />
        )}
      </div>
      <div className="u5-mono flex items-baseline gap-1 leading-none">
        <span className={`text-[20px] font-semibold tracking-[-0.025em] ${toneReadoutCls(tone)}`}>{value}</span>
        {unit && <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{unit}</span>}
      </div>
      {detail && <div className="u5-mono truncate text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{detail}</div>}
    </div>
  );
}

/** Crisp 220-degree monochrome SVG arc gauge; tints only when warnAt / badAt is exceeded. */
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
          ? "default"
          : "offline");

  const r = 40;
  const cx = 56;
  const cy = 54;
  const arcLen = Math.PI * r * (220 / 180);
  const dashOffset = arcLen * (1 - ratio);

  return (
    <div className="flex min-w-0 flex-col items-center justify-between gap-1 overflow-hidden rounded-[var(--u5-r-sm)] border border-[var(--u5-hairline)] bg-transparent px-2.5 py-2.5 text-center">
      <span className="w-full truncate text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{label}</span>
      <div className="relative aspect-[112/74] w-full max-w-[108px]">
        <svg viewBox="0 0 112 74" className="h-full w-full" aria-hidden="true">
          <path
            d={`M ${cx - r * Math.cos((20 * Math.PI) / 180)} ${cy + r * Math.sin((20 * Math.PI) / 180)} A ${r} ${r} 0 1 1 ${cx + r * Math.cos((20 * Math.PI) / 180)} ${cy + r * Math.sin((20 * Math.PI) / 180)}`}
            fill="none"
            stroke="var(--u5-bar-track)"
            strokeWidth="5.5"
            strokeLinecap="round"
          />
          <path
            d={`M ${cx - r * Math.cos((20 * Math.PI) / 180)} ${cy + r * Math.sin((20 * Math.PI) / 180)} A ${r} ${r} 0 1 1 ${cx + r * Math.cos((20 * Math.PI) / 180)} ${cy + r * Math.sin((20 * Math.PI) / 180)}`}
            fill="none"
            stroke={toneStrokeVar(resolvedTone)}
            strokeWidth="5.5"
            strokeLinecap="round"
            strokeDasharray={arcLen}
            strokeDashoffset={dashOffset}
            style={{ transition: "stroke-dashoffset 280ms var(--u5-ease-out), stroke 200ms ease" }}
          />
        </svg>
        <div className="u5-mono pointer-events-none absolute inset-0 flex flex-col items-center justify-end pb-1">
          <span className={`text-[17px] font-semibold leading-none tracking-[-0.025em] ${toneReadoutCls(resolvedTone)}`}>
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

/** Stacked Multi-Segment Capacity Bar using stepped monochrome architectural shading (supports click cross-filtering). */
export function SegmentedCapacityBar({
  total,
  segments,
  unit = "GB",
  heightClass = "h-1.5",
  activeSegmentId,
  onSelectSegment,
}: {
  total: number;
  segments: CapacitySegment[];
  unit?: string;
  heightClass?: string;
  activeSegmentId?: string | null;
  onSelectSegment?: (id: string) => void;
}) {
  const safeTotal = total > 0 ? total : Math.max(1, segments.reduce((acc, s) => acc + Math.max(0, s.value), 0));
  let monoIdx = 0;
  const coloredSegments = segments.map((seg) => {
    const color = segmentColorVar(seg, monoIdx);
    if (seg.tone !== "offline" && seg.tone !== "bad") monoIdx += 1;
    return { ...seg, color };
  });

  return (
    <div className="flex flex-col gap-2">
      <div className={`flex w-full gap-[1px] overflow-hidden rounded-[2px] bg-[var(--u5-bar-track)] ${heightClass}`}>
        {coloredSegments.map((seg) => {
          const pct = Math.max(0, Math.min(100, (Math.max(0, seg.value) / safeTotal) * 100));
          if (pct <= 0.2 || seg.tone === "offline") return null;
          const dimmed = Boolean(activeSegmentId && activeSegmentId !== seg.id);
          return (
            <div
              key={seg.id}
              onClick={onSelectSegment ? () => onSelectSegment(seg.id) : undefined}
              className={`h-full ${onSelectSegment ? "cursor-pointer" : ""}`}
              style={{
                width: `${pct.toFixed(2)}%`,
                backgroundColor: seg.color,
                opacity: dimmed ? 0.28 : 1,
                transition: "width 240ms var(--u5-ease-out), opacity 160ms ease",
              }}
              title={`${seg.label}: ${seg.displayValue ?? `${seg.value.toFixed(1)} ${unit}`}`}
            />
          );
        })}
      </div>
      <div className="flex flex-wrap items-center gap-x-5 gap-y-1 text-[length:var(--u5-fs-xs)]">
        {coloredSegments.map((seg) => {
          const interactive = Boolean(onSelectSegment && seg.tone !== "offline");
          const isSelected = activeSegmentId === seg.id;
          const dimmed = Boolean(activeSegmentId && activeSegmentId !== seg.id && seg.tone !== "offline");
          const inner = (
            <>
              <span
                className="h-2 w-2 shrink-0 rounded-[2px]"
                style={{
                  backgroundColor: seg.tone === "offline" ? "var(--u5-bar-track)" : seg.color,
                  boxShadow: seg.tone === "offline" ? "inset 0 0 0 1px var(--u5-border-strong)" : undefined,
                }}
              />
              <span className={isSelected ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-3)]"}>
                {seg.label}
              </span>
              <span className="u5-mono font-medium text-[var(--u5-ink)]">
                {seg.displayValue ?? `${seg.value.toFixed(1)} ${unit}`}
              </span>
            </>
          );
          if (interactive) {
            return (
              <button
                key={seg.id}
                type="button"
                onClick={() => onSelectSegment!(seg.id)}
                className={`inline-flex items-center gap-1.5 rounded-[var(--u5-r-xs)] px-1 py-0.5 transition-opacity hover:bg-[var(--u5-hover)] ${
                  isSelected ? "bg-[var(--u5-selected)]" : ""
                } ${dimmed ? "opacity-45" : ""}`}
              >
                {inner}
              </button>
            );
          }
          return (
            <div key={seg.id} className="flex items-center gap-1.5">
              {inner}
            </div>
          );
        })}
      </div>
    </div>
  );
}

/** Crisp SVG monochrome sparkline using semantic tokens. */
export function MiniSparkline({
  values,
  tone = "default",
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
  const color = toneStrokeVar(tone);

  return (
    <svg width={width} height={height} viewBox={`0 0 ${width} ${height}`} className="shrink-0 overflow-visible" aria-hidden="true">
      <defs>
        <linearGradient id={gradId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={color} stopOpacity="0.14" />
          <stop offset="100%" stopColor={color} stopOpacity="0" />
        </linearGradient>
      </defs>
      <path d={areaPath} fill={`url(#${gradId})`} />
      <polyline fill="none" stroke={color} strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" points={linePts} />
      <circle cx={last.x} cy={last.y} r="2" fill={color} />
    </svg>
  );
}

/** Zero-CLS matched-height placeholder skeleton. */
export function InstrumentSkeleton({ lines = 3, minHeightClass = "min-h-[120px]" }: { lines?: number; minHeightClass?: string }) {
  return (
    <div
      className={`flex flex-col justify-center gap-2.5 border-b border-[var(--u5-hairline)] py-4 ${minHeightClass}`}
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
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-[var(--u5-r-sm)] border border-dashed border-[var(--u5-border)] bg-transparent px-4 py-3.5">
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
