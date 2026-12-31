import { tr } from "../../../i18n/index.ts";
import React, { useEffect, useRef, useState } from "react";
import {
  IconCheck as Check,
  IconChevronDown as ChevronDown,
  IconChevronLeft as ChevronLeft,
  IconCopy as Copy,
  IconShieldAlert as ShieldAlert,
} from "../KubaiIcons";
import type { MihomoMode } from "../../../types/network";
import { CenteredModal, ModalHeader } from "./ModalPrimitives";

import { useBrandProfile, type BrandEmblemId } from "../../../lib/brandProfile";

/** Bespoke Monochrome Geometric Emblem for Leo's HomeLab Pro Super Control Plane */
export function HomeLabBrandH({ size = 24, emblem }: { size?: number; emblem?: BrandEmblemId }) {
  const profile = useBrandProfile();
  const activeEmblem = emblem ?? profile.emblem;

  if (activeEmblem === "rack") {
    return (
      <svg width={size} height={size} viewBox="0 0 24 24" fill="none" className="shrink-0 text-[var(--u5-ink)]" aria-label="HomeLab Pro">
        <rect x="2.5" y="3" width="19" height="4.8" rx="1.4" stroke="currentColor" strokeWidth="1.75" />
        <rect x="2.5" y="9.6" width="19" height="4.8" rx="1.4" stroke="currentColor" strokeWidth="1.75" />
        <rect x="2.5" y="16.2" width="19" height="4.8" rx="1.4" fill="currentColor" />
        <circle cx="6.2" cy="5.4" r="0.95" fill="currentColor" />
        <circle cx="6.2" cy="12" r="0.95" fill="currentColor" />
        <rect x="14.2" y="4.7" width="4.5" height="1.4" rx="0.7" fill="currentColor" fillOpacity="0.45" />
        <rect x="14.2" y="11.3" width="4.5" height="1.4" rx="0.7" fill="currentColor" fillOpacity="0.45" />
      </svg>
    );
  }

  if (activeEmblem === "monogram") {
    return (
      <svg width={size} height={size} viewBox="0 0 24 24" fill="none" className="shrink-0 text-[var(--u5-ink)]" aria-label="HomeLab Pro">
        <rect x="2.25" y="2.25" width="19.5" height="19.5" rx="4.5" fill="currentColor" />
        <path
          d="M7.6 6.8V16.8H13.4"
          stroke="var(--u5-canvas)"
          strokeWidth="2.35"
          strokeLinecap="square"
          strokeLinejoin="miter"
        />
        <rect x="13.8" y="6.8" width="3.2" height="3.2" rx="0.6" fill="var(--u5-canvas)" />
        <rect x="13.8" y="11.4" width="3.2" height="1.9" rx="0.5" fill="var(--u5-canvas)" fillOpacity="0.55" />
      </svg>
    );
  }

  // Default "core": Architectural L-Frame + Super Control-Plane Node Matrix
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" className="shrink-0 text-[var(--u5-ink)]" aria-label="HomeLab Pro">
      <path
        d="M4.5 3.5V19.5H20.5"
        stroke="currentColor"
        strokeWidth="2.4"
        strokeLinecap="square"
        strokeLinejoin="miter"
      />
      <rect x="9" y="4.5" width="4.6" height="4.6" rx="1" fill="currentColor" />
      <rect x="15.2" y="4.5" width="4.6" height="4.6" rx="1" fill="currentColor" fillOpacity="0.32" />
      <rect x="9" y="10.7" width="4.6" height="4.6" rx="1" fill="currentColor" fillOpacity="0.55" />
      <rect x="15.2" y="10.7" width="4.6" height="4.6" rx="1" fill="currentColor" />
    </svg>
  );
}

/** Realistic Metallic 8-Pin RJ45 Physical Port Socket SVG */
export function PortSocketSvg({ up, speedMbps, selected }: { up: boolean; speedMbps?: number; selected?: boolean }) {
  const is25g = (speedMbps ?? 0) >= 2500;
  return (
    <svg viewBox="0 0 48 34" width="40" height="28" fill="none" aria-hidden="true" className="block">
      <rect x="1" y="1" width="46" height="32" rx="4" stroke={selected ? "var(--u5-blue)" : up ? "var(--u5-ink-3)" : "var(--u5-border)"} strokeWidth="1.5" fill={selected ? "var(--u5-selected)" : "var(--u5-subtle)"} />
      <path d="M6 6H42V19H37V23H31V28H17V23H11V19H6Z" fill={up ? "var(--u5-ink)" : "var(--u5-ink-2)"} />
      <path d="M10 7v6m4-6v6m4-6v6m4-6v6m4-6v6m4-6v6m4-6v6m4-6v6" stroke={up ? "var(--u5-warn)" : "var(--u5-ink-3)"} strokeWidth="1.8" />
      <rect x="5" y="25" width="8" height="4" rx="1" fill={up ? (is25g ? "var(--u5-port-25g)" : "var(--u5-port-1g)") : "var(--u5-border)"} />
      <rect x="35" y="25" width="8" height="4" rx="1" fill={up ? "var(--u5-ok)" : "var(--u5-border)"} />
    </svg>
  );
}

/** Drive Bay Dual-Color Read/Write Activity LEDs (Blue = Read, Green = Write) */
export function DriveActivityLeds({ readMBs = 0, writeMBs = 0, sleeping = false }: { readMBs?: number; writeMBs?: number; sleeping?: boolean }) {
  const reading = !sleeping && readMBs > 0.01;
  const writing = !sleeping && writeMBs > 0.01;
  return (
    <span className="inline-flex items-center gap-1" title={sleeping ? tr("磁盘休眠待机") : tr("读取 {0} MB/s  写入 {1} MB/s", readMBs.toFixed(1), writeMBs.toFixed(1))}>
      <span className={`inline-block h-[6px] w-[6px] rounded-full ${reading ? "u5-led-read-active" : sleeping ? "bg-[var(--u5-offline)]" : "bg-[var(--u5-blue)]/45"}`} />
      <span className={`inline-block h-[6px] w-[6px] rounded-full ${writing ? "u5-led-write-active" : sleeping ? "bg-[var(--u5-offline)]" : "bg-[var(--u5-ok)]/45"}`} />
    </span>
  );
}

const MODE_LABELS: Record<MihomoMode, { name: string; desc: string; risk?: string }> = {
  rule: { name: tr("智能分流"), desc: tr("按规则自动分流") },
  global: { name: tr("全局代理"), desc: tr("全部外网走代理"), risk: tr("可能影响国内站点速度") },
  direct: { name: tr("全部直连"), desc: tr("全部直连出站"), risk: tr("将中断海外代理服务") },
};

/** Safe Proxy Mode Selector (Prevents Accidental 1-Tap Switch to Global / Direct!) */
export function SafeModePicker({ mode, onConfirmMode, compact = false }: { mode: MihomoMode; onConfirmMode: (next: MihomoMode) => void; compact?: boolean }) {
  const [open, setOpen] = useState(false);
  const [pending, setPending] = useState<MihomoMode | null>(null);
  const currentLabel = MODE_LABELS[mode]?.name ?? tr("智能分流");

  return (
    <>
      <button
        type="button"
        onClick={() => { setPending(null); setOpen(true); }}
        className={`u5-btn u5-btn-secondary shrink-0 ${compact ? "!h-8" : "!h-[28px]"}`}
      >
        <span>{compact ? currentLabel : tr("当前模式：{0}", currentLabel)}</span>
        <ChevronDown size={13} className="text-[var(--u5-ink-3)]" />
      </button>

      <CenteredModal open={open} onClose={() => setOpen(false)} maxWidth={420}>
        <ModalHeader
          title={tr("切换代理运行模式")}
          icon={<div className="flex h-8 w-8 items-center justify-center rounded-[var(--u5-r-sm)] bg-[var(--u5-warn-soft)] text-[var(--u5-warn)]"><ShieldAlert size={16} variant="fill" /></div>}
          onClose={() => setOpen(false)}
        />
        <div className="flex flex-col gap-2.5 px-5 pb-5">
          {(["rule", "global", "direct"] as MihomoMode[]).map((m) => {
            const info = MODE_LABELS[m];
            const isSel = m === pending;
            return (
              <button
                key={m}
                type="button"
                onClick={() => setPending(m === mode ? null : m)}
                className={`flex flex-col gap-1 rounded-[var(--u5-r-panel)] p-3 text-left transition ${isSel ? "bg-[var(--u5-selected)] ring-1 ring-[var(--u5-blue)]" : "bg-[var(--u5-subtle)] hover:bg-[var(--u5-hover)]"}`}
              >
                <div className="flex items-center justify-between">
                  <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{info.name}</span>
                  {m === mode && <span className="text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ok)]">{tr("当前使用中")}</span>}
                </div>
                <div className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{info.desc}</div>
                {info.risk && <div className="text-[length:var(--u5-fs-xs)] text-[var(--u5-warn)]">{tr("提示：{0}", info.risk)}</div>}
              </button>
            );
          })}
          <div className="mt-2 flex items-center justify-end gap-2">
            <button type="button" className="u5-btn u5-btn-secondary" onClick={() => setOpen(false)}>{tr("取消")}</button>
            <button
              type="button"
              disabled={!pending || pending === mode}
              className="u5-btn u5-btn-primary"
              onClick={() => {
                if (pending && pending !== mode) {
                  onConfirmMode(pending);
                  setOpen(false);
                }
              }}
            >
              {tr("确认切换为{0}", pending ? MODE_LABELS[pending].name : "")}
            </button>
          </div>
        </div>
      </CenteredModal>
    </>
  );
}

/** Custom Apple/UniFi-grade Interactive Slider (Zero native <input type="range">!) */
export function UniFiSlider({
  value,
  onChange,
  stops,
  min = 0,
  max = 100,
  step = 1,
  disabled = false,
  ariaLabel,
  formatLabel,
}: {
  value: number;
  onChange: (next: number) => void;
  stops?: number[];
  min?: number;
  max?: number;
  step?: number;
  disabled?: boolean;
  ariaLabel: string;
  formatLabel?: (v: number) => string;
}) {
  const trackRef = useRef<HTMLDivElement>(null);
  const [dragging, setDragging] = useState(false);

  const hasStops = Boolean(stops && stops.length >= 2);
  const stopList = hasStops ? stops! : [];

  const toFraction = (val: number): number => {
    if (hasStops) {
      if (val <= stopList[0]) return 0;
      if (val >= stopList[stopList.length - 1]) return 1;
      for (let i = 0; i < stopList.length - 1; i++) {
        const a = stopList[i];
        const b = stopList[i + 1];
        if (val >= a && val <= b) return (i + (b > a ? (val - a) / (b - a) : 0)) / (stopList.length - 1);
      }
      return 0;
    }
    return max > min ? Math.max(0, Math.min(1, (val - min) / (max - min))) : 0;
  };

  const fromFraction = (frac: number): number => {
    const f = Math.max(0, Math.min(1, frac));
    if (hasStops) return stopList[Math.max(0, Math.min(stopList.length - 1, Math.round(f * (stopList.length - 1))))];
    return Number(Math.max(min, Math.min(max, Math.round((min + f * (max - min)) / step) * step)).toFixed(4));
  };

  const updateFromClientX = (clientX: number) => {
    const el = trackRef.current;
    if (!el || disabled) return;
    const rect = el.getBoundingClientRect();
    const next = fromFraction((clientX - rect.left) / Math.max(1, rect.width));
    if (next !== value) onChange(next);
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (disabled || (e.key !== "ArrowLeft" && e.key !== "ArrowRight" && e.key !== "Home" && e.key !== "End")) return;
    e.preventDefault();
    if (hasStops) {
      let nearest = 0;
      let bestDist = Infinity;
      for (let i = 0; i < stopList.length; i++) {
        const d = Math.abs(stopList[i] - value);
        if (d < bestDist) { bestDist = d; nearest = i; }
      }
      const nextIdx = e.key === "Home" ? 0 : e.key === "End" ? stopList.length - 1 : Math.max(0, Math.min(stopList.length - 1, nearest + (e.key === "ArrowRight" ? 1 : -1)));
      onChange(stopList[nextIdx]);
    } else {
      const nextVal = e.key === "Home" ? min : e.key === "End" ? max : Math.max(min, Math.min(max, value + (e.key === "ArrowRight" ? step : -step)));
      onChange(Number(nextVal.toFixed(4)));
    }
  };

  const pct = toFraction(value) * 100;

  return (
    <div className="flex flex-col gap-1.5 select-none">
      <div
        ref={trackRef}
        role="slider"
        tabIndex={disabled ? -1 : 0}
        aria-label={ariaLabel}
        aria-valuemin={hasStops ? stopList[0] : min}
        aria-valuemax={hasStops ? stopList[stopList.length - 1] : max}
        aria-valuenow={value}
        aria-valuetext={formatLabel ? formatLabel(value) : String(value)}
        aria-disabled={disabled}
        onPointerDown={(e) => {
          if (disabled) return;
          e.preventDefault();
          e.currentTarget.setPointerCapture(e.pointerId);
          setDragging(true);
          updateFromClientX(e.clientX);
        }}
        onPointerMove={(e) => { if (dragging && !disabled) updateFromClientX(e.clientX); }}
        onPointerUp={(e) => {
          if (dragging) {
            if (e.currentTarget.hasPointerCapture?.(e.pointerId)) e.currentTarget.releasePointerCapture(e.pointerId);
            setDragging(false);
          }
        }}
        onPointerCancel={() => setDragging(false)}
        onKeyDown={handleKeyDown}
        className={`group relative flex h-6 w-full items-center touch-none outline-none ${disabled ? "cursor-not-allowed opacity-50" : "cursor-pointer"}`}
      >
        <div className="relative h-[5px] w-full overflow-hidden rounded-full bg-[var(--u5-border)]">
          <div className="h-full rounded-full bg-[var(--u5-blue)] transition-[width] duration-75" style={{ width: `${pct}%` }} />
        </div>
        {hasStops &&
          stopList.map((st, idx) => (
            <span
              key={st}
              aria-hidden="true"
              style={{ left: `${(idx / (stopList.length - 1)) * 100}%` }}
              className={`pointer-events-none absolute top-1/2 h-[5px] w-[2px] -translate-x-1/2 -translate-y-1/2 rounded-full ${st <= value ? "bg-white/60" : "bg-[var(--u5-ink-3)]/35"}`}
            />
          ))}
        <span
          aria-hidden="true"
          style={{ left: `${pct}%` }}
          className={`pointer-events-none absolute top-1/2 h-[18px] w-[18px] -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-[var(--u5-blue)] bg-white shadow-[0_1px_4px_rgba(15,23,42,0.22)] transition-transform duration-100 group-focus-visible:ring-4 group-focus-visible:ring-[var(--u5-blue)]/25 ${
            dragging ? "scale-110 ring-4 ring-[var(--u5-blue)]/20" : "group-hover:scale-105"
          }`}
        />
      </div>
      {hasStops && formatLabel && (
        <div className="u5-mono flex items-center justify-between text-[length:var(--u5-fs-xs)] leading-none text-[var(--u5-ink-3)]">
          <span>{formatLabel(stopList[0])}</span>
          <span>{formatLabel(stopList[Math.floor(stopList.length / 2)])}</span>
          <span>{formatLabel(stopList[stopList.length - 1])}</span>
        </div>
      )}
    </div>
  );
}

/** Custom UniFi Checkbox (Zero native browser checkbox!) */
export function UniFiCheckbox({ checked, onChange, disabled = false, ariaLabel }: { checked: boolean; onChange: (checked: boolean) => void; disabled?: boolean; ariaLabel?: string }) {
  return (
    <button
      type="button"
      role="checkbox"
      aria-checked={checked}
      aria-label={ariaLabel}
      disabled={disabled}
      onClick={(e) => { e.stopPropagation(); if (!disabled) onChange(!checked); }}
      className={`inline-flex h-[16px] w-[16px] shrink-0 items-center justify-center rounded-[var(--u5-r-xs)] border transition ${
        checked ? "border-[var(--u5-blue)] bg-[var(--u5-blue)] text-white" : "border-[var(--u5-border)] bg-[var(--u5-surface)] text-transparent hover:border-[var(--u5-blue)]/70"
      } ${disabled ? "cursor-not-allowed opacity-50" : "cursor-pointer"}`}
    >
      <Check size={11} strokeWidth={3} />
    </button>
  );
}

/** Custom UniFi Dropdown Select */
export function UniFiSelect<T extends string>({
  value,
  onChange,
  options,
  disabled = false,
  ariaLabel,
  className = "",
  pill = false,
  size = "sm",
}: {
  value: T;
  onChange: (next: T) => void;
  options: Array<{ value: T; label: string; icon?: React.ReactNode }>;
  disabled?: boolean;
  ariaLabel?: string;
  className?: string;
  pill?: boolean;
  size?: "sm" | "md";
}) {
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: PointerEvent) => { if (rootRef.current && !rootRef.current.contains(e.target as Node)) setOpen(false); };
    const onKey = (e: KeyboardEvent) => { if (e.key === "Escape") setOpen(false); };
    document.addEventListener("pointerdown", onDown);
    document.addEventListener("keydown", onKey);
    return () => { document.removeEventListener("pointerdown", onDown); document.removeEventListener("keydown", onKey); };
  }, [open]);

  const current = options.find((o) => o.value === value) ?? options[0];
  const heightCls = size === "md" ? "h-[32px] min-h-[32px]" : "h-[36px] min-h-[36px] md:h-[28px] md:min-h-[28px]";

  return (
    <div ref={rootRef} className={`relative inline-block max-w-full ${className}`}>
      <button
        type="button"
        disabled={disabled}
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        title={current?.label ?? value}
        onClick={() => !disabled && setOpen((v) => !v)}
        className={`inline-flex w-full max-w-full min-w-0 items-center justify-between gap-2 ${heightCls} rounded-[var(--u5-r-ctrl)] border border-[var(--u5-border)] bg-[var(--u5-surface)] text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink)] transition hover:border-[var(--u5-blue)]/60 disabled:opacity-50 ${pill ? "px-3 md:px-2.5" : "px-2.5"}`}
      >
        <span className="flex min-w-0 items-center gap-1.5">{current?.icon}<span className="truncate">{current?.label ?? value}</span></span>
        <ChevronDown size={13} className={`shrink-0 text-[var(--u5-ink-3)] transition-transform ${open ? "rotate-180" : ""}`} />
      </button>

      {open && (
        <div role="listbox" className="absolute left-0 top-full z-40 mt-1.5 max-h-[260px] min-w-full max-w-[320px] overflow-y-auto rounded-[var(--u5-r-panel)] border border-[var(--u5-border)] bg-[var(--u5-surface)] p-1 shadow-[0_10px_28px_rgba(15,23,42,0.12)]">
          {options.map((opt) => {
            const active = opt.value === value;
            return (
              <button
                key={opt.value}
                type="button"
                role="option"
                aria-selected={active}
                onClick={() => { onChange(opt.value); setOpen(false); }}
                className={`flex w-full items-center justify-between gap-3 whitespace-nowrap rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[length:var(--u5-fs-sm)] transition ${active ? "bg-[var(--u5-selected)] text-[var(--u5-blue)]" : "text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"}`}
              >
                <span className="flex min-w-0 items-center gap-1.5">{opt.icon}<span className="truncate">{opt.label}</span></span>
                {active && <Check size={12.5} className="shrink-0 text-[var(--u5-blue)]" />}
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
}

/** Mobile Floating Top Header (Circular Back / Centered Title / Right Action) */
export function MobileGlassHeader({
  title,
  leadingIcon,
  onBack,
  backLabel = tr("返回"),
  left,
  right,
  className = "",
}: {
  title?: React.ReactNode;
  leadingIcon?: React.ReactNode;
  onBack?: () => void;
  backLabel?: string;
  left?: React.ReactNode;
  right?: React.ReactNode;
  className?: string;
}) {
  return (
    <div className={`relative flex min-h-[44px] items-center justify-between gap-2 md:hidden ${className}`}>
      <div className="z-10 flex min-w-[38px] items-center">
        {onBack ? (
          <button type="button" onClick={onBack} aria-label={backLabel} className="u5-glass-btn">
            <ChevronLeft size={19} strokeWidth={2.1} />
          </button>
        ) : left}
      </div>
      {title != null && (
        <div className="pointer-events-none absolute inset-x-14 flex items-center justify-center gap-1.5">
          {leadingIcon && <span className="shrink-0">{leadingIcon}</span>}
          <span className="truncate text-[length:var(--u5-fs-lg)] font-semibold tracking-[-0.015em] text-[var(--u5-ink)]">{title}</span>
        </div>
      )}
      <div className="z-10 flex min-w-[38px] items-center justify-end">{right}</div>
    </div>
  );
}

/** Clean Single-Line Inset Key-Value Row with Optional 1-Tap Copy */
export function InsetKeyValueRow({ label, value, copyValue, valueClassName = "" }: { label: string; value: React.ReactNode; copyValue?: string; valueClassName?: string }) {
  const [copied, setCopied] = useState(false);
  const handleCopy = () => {
    if (!copyValue || typeof navigator === "undefined" || !navigator.clipboard) return;
    void navigator.clipboard.writeText(copyValue).then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1400);
    });
  };
  return (
    <div className="flex min-h-[46px] items-center justify-between gap-3 px-4 py-2.5 text-[length:var(--u5-fs-md)]">
      <span className="shrink-0 font-normal text-[var(--u5-ink)]">{label}</span>
      <div className="flex min-w-0 items-center justify-end gap-2">
        <span className={`u5-mono truncate text-right text-[length:var(--u5-fs-md)] font-normal text-[var(--u5-ink-2)] ${valueClassName}`}>{value}</span>
        {copyValue && (
          <button
            type="button"
            onClick={handleCopy}
            aria-label={tr("复制{0}", label)}
            className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-[var(--u5-r-xs)] text-[var(--u5-ink-3)] transition active:bg-[var(--u5-hover)] active:text-[var(--u5-blue)]"
          >
            {copied ? <Check size={14} className="text-[var(--u5-ok)]" /> : <Copy size={14} />}
          </button>
        )}
      </div>
    </div>
  );
}
