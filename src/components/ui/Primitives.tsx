import React from "react";
import { tr } from "../../i18n/index.ts";
import { IconX } from "../v5/KubaiIcons";

export interface SummaryStripItem {
  label: string;
  value: React.ReactNode;
  detail?: React.ReactNode;
  tone?: "default" | "blue" | "green" | "amber" | "red";
}

/**
 * UniFi-grade single-row compact summary strip (replaces clunky 2x2 KPI grids).
 * Zero decorative icons, crisp vertical hairlines, responsive typography.
 */
export function SummaryStrip({
  items,
  embedded = false,
  noBottomBorder = false,
  className = "",
  ariaBusy,
}: {
  items: ReadonlyArray<SummaryStripItem>;
  embedded?: boolean;
  noBottomBorder?: boolean;
  className?: string;
  ariaBusy?: boolean;
}) {
  const toneClass = (tone?: SummaryStripItem["tone"]) =>
    tone === "blue"
      ? "text-[var(--u5-blue)]"
      : tone === "green"
        ? "text-[var(--u5-ok)]"
        : tone === "amber"
          ? "text-[var(--u5-warn)]"
          : tone === "red"
            ? "text-[var(--u5-bad)]"
            : "text-[var(--u5-ink)]";
  const stripCls = [
    "ui-summary-strip",
    embedded ? "ui-summary-strip--embedded" : "",
    noBottomBorder ? "ui-summary-strip--no-bottom" : "",
    className,
  ]
    .filter(Boolean)
    .join(" ");
  return (
    <div
      className={stripCls}
      style={{ ["--strip-cols" as string]: items.length }}
      aria-busy={ariaBusy}
    >
      {items.map((item) => (
        <div key={item.label} className="ui-summary-cell">
          <span className="text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{item.label}</span>
          <span className={`u5-mono font-semibold leading-5 sm:leading-6 ${toneClass(item.tone)}`}>
            {item.value}
          </span>
          {item.detail != null && (
            <span className="hidden text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)] sm:block">{item.detail}</span>
          )}
        </div>
      ))}
    </div>
  );
}

export type ButtonVariant =
  | "primary"
  | "secondary"
  | "ghost"
  | "danger"
  | "danger-solid";

/** The one text button: `.u5-btn` with a look. "danger-solid" is the press that carries the action out. */
export function Button({
  variant = "secondary",
  fullWidth = false,
  className = "",
  children,
  ...props
}: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: ButtonVariant;
  fullWidth?: boolean;
}) {
  return (
    <button
      type="button"
      {...props}
      className={`u5-btn u5-btn-${variant} shrink-0 ${fullWidth ? "w-full" : ""} ${className}`}
    >
      {children}
    </button>
  );
}

/** Same button, square, holding a single icon. */
export function IconButton({ className = "", ...props }: React.ComponentProps<typeof Button>) {
  return <Button {...props} className={`u5-btn-icon ${className}`} />;
}

/** The one close button for dialogs, sheets and detail cards. */
export function CloseButton({ label, className = "", ...props }: Omit<React.ButtonHTMLAttributes<HTMLButtonElement>, "children"> & { label?: string }) {
  return (
    <button type="button" {...props} aria-label={label ?? tr("关闭")} className={`u5-close ${className}`}>
      <IconX size={15} />
    </button>
  );
}

/**
 * Clean Pill Toggle Switch (iOS / UniFi standard, 44px mobile touch target via padding).
 */
export function ToggleSwitch({
  checked,
  onChange,
  ariaLabel,
  disabled = false,
}: {
  checked: boolean;
  onChange: () => void;
  ariaLabel?: string;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={ariaLabel}
      disabled={disabled}
      onClick={onChange}
      className="relative -my-2 -mx-1 inline-flex min-h-[44px] min-w-[44px] shrink-0 items-center justify-center disabled:opacity-50 sm:my-0 sm:mx-0 sm:min-h-0 sm:min-w-0"
    >
      <span
        className={`relative inline-flex h-5 w-9 shrink-0 items-center rounded-full transition-colors duration-150 ${
          checked ? "bg-[var(--u5-blue)]" : "bg-[var(--u5-border-strong)]"
        }`}
      >
        <span
          className={`inline-block h-3.5 w-3.5 rounded-full bg-white shadow-2xs transition-transform duration-150 ${
            checked ? "translate-x-[19px]" : "translate-x-[3px]"
          }`}
        />
      </span>
    </button>
  );
}

/**
 * Refined UniFi / Apple Live Status Dot with smooth breathing halo ring.
 */
export function StatusPulseDot({
  tone = "green",
  pulse = true,
  size = "sm",
  className = "",
}: {
  tone?: "green" | "amber" | "red" | "muted";
  pulse?: boolean;
  size?: "xs" | "sm";
  className?: string;
}) {
  const dim = size === "xs" ? "h-1.5 w-1.5" : "h-2 w-2";
  const core =
    tone === "green"
      ? "bg-[var(--u5-ok)]"
      : tone === "amber"
        ? "bg-[var(--u5-warn)]"
        : tone === "red"
          ? "bg-[var(--u5-bad)]"
          : "bg-[var(--u5-offline)]";
  const ring =
    tone === "green"
      ? "bg-[var(--u5-ok)]/55"
      : tone === "amber"
        ? "bg-[var(--u5-warn)]/50"
        : tone === "red"
          ? "bg-[var(--u5-bad)]/50"
          : "";
  return (
    <span className={`relative inline-flex shrink-0 items-center justify-center ${dim} ${className}`}>
      {pulse && tone !== "muted" && (
        <span className={`status-pulse-ring absolute inset-0 rounded-full ${ring}`} />
      )}
      <span className={`relative inline-block rounded-full ${dim} ${core}`} />
    </span>
  );
}
