import React, { useRef } from "react";

export interface SegOption<T extends string> {
  id: T;
  label: string;
  icon?: React.ReactNode;
  iconOnly?: boolean;
  disabled?: boolean;
}

export interface SegProps<T extends string> {
  options: ReadonlyArray<SegOption<T>>;
  value: T;
  onChange: (id: T) => void;
  variant?: "toolbar" | "card" | "underline";
  ariaLabel?: string;
  idPrefix?: string;
  className?: string;
}

/**
 * Canonical Segmented Switcher supporting toolbar (desktop 28px/8px),
 * card (mobile inset 12px/8px), and underline variants with ARIA roving tabindex
 * and ArrowLeft / ArrowRight / Home / End keyboard navigation.
 */
export function Seg<T extends string>({
  options,
  value,
  onChange,
  variant = "toolbar",
  ariaLabel,
  idPrefix,
  className = "",
}: SegProps<T>) {
  const tabRefs = useRef<Array<HTMLButtonElement | null>>([]);

  const enabledIndices: number[] = [];
  for (let i = 0; i < options.length; i++) {
    if (!options[i].disabled) enabledIndices.push(i);
  }
  const activeEnabledIdx = options.findIndex((o) => o.id === value && !o.disabled);
  const focusableIdx = activeEnabledIdx >= 0 ? activeEnabledIdx : (enabledIndices[0] ?? -1);

  const handleKeyDown = (e: React.KeyboardEvent<HTMLButtonElement>, currentIdx: number) => {
    if (enabledIndices.length === 0) return;
    let targetIdx: number;
    const pos = enabledIndices.indexOf(currentIdx);

    if (e.key === "ArrowRight") {
      targetIdx = enabledIndices[(pos + 1) % enabledIndices.length];
    } else if (e.key === "ArrowLeft") {
      targetIdx = enabledIndices[(pos - 1 + enabledIndices.length) % enabledIndices.length];
    } else if (e.key === "Home") {
      targetIdx = enabledIndices[0];
    } else if (e.key === "End") {
      targetIdx = enabledIndices[enabledIndices.length - 1];
    } else {
      return;
    }

    e.preventDefault();
    const targetOpt = options[targetIdx];
    if (targetOpt && !targetOpt.disabled) {
      onChange(targetOpt.id);
      tabRefs.current[targetIdx]?.focus();
    }
  };

  const containerCls =
    variant === "card"
      ? `u5-seg-outline ${className}`
      : variant === "underline"
        ? `flex items-center gap-4 border-b border-[var(--u5-hairline)] ${className}`
        : `u5-capsule-seg ${className}`;

  return (
    <div role="tablist" aria-label={ariaLabel} className={containerCls}>
      {options.map((opt, idx) => {
        const active = value === opt.id;
        const btnCls =
          variant === "card"
            ? `u5-seg-outline-btn ${active ? "on" : ""}`
            : variant === "underline"
              ? `u5-top-tab !h-9 ${active ? "on" : ""}`
              : active
                ? "on"
                : "";

        return (
          <button
            key={opt.id}
            ref={(el) => {
              tabRefs.current[idx] = el;
            }}
            type="button"
            role="tab"
            id={idPrefix ? `${idPrefix}-tab-${opt.id}` : undefined}
            aria-controls={idPrefix ? `${idPrefix}-panel-${opt.id}` : undefined}
            aria-selected={active}
            aria-label={variant === "card" ? opt.label : undefined}
            title={variant === "card" ? opt.label : undefined}
            disabled={opt.disabled}
            tabIndex={idx === focusableIdx ? 0 : -1}
            onClick={() => {
              if (!opt.disabled) onChange(opt.id);
            }}
            onKeyDown={(e) => handleKeyDown(e, idx)}
            className={btnCls}
          >
            {opt.icon}
            {!(variant === "card" && (opt.iconOnly || !opt.label)) && <span>{opt.label}</span>}
          </button>
        );
      })}
    </div>
  );
}

/** Toolbar Segmented Switcher alias backed by canonical <Seg variant="toolbar" /> */
export function CapsuleSeg<T extends string>({
  options,
  value,
  onChange,
  ariaLabel,
  idPrefix,
  className = "",
}: {
  options: ReadonlyArray<{ id: T; label: string; icon?: React.ReactNode; disabled?: boolean }>;
  value: T;
  onChange: (id: T) => void;
  ariaLabel?: string;
  idPrefix?: string;
  className?: string;
}) {
  return (
    <Seg
      variant="toolbar"
      options={options}
      value={value}
      onChange={onChange}
      ariaLabel={ariaLabel}
      idPrefix={idPrefix}
      className={className}
    />
  );
}

/** Card-inset Segmented Control alias backed by canonical <Seg variant="card" /> */
export function OutlineSeg<T extends string>({
  value,
  onChange,
  options,
  className = "",
  ariaLabel,
  idPrefix,
}: {
  value: T;
  onChange: (next: T) => void;
  options: ReadonlyArray<SegOption<T>>;
  className?: string;
  ariaLabel?: string;
  idPrefix?: string;
}) {
  return (
    <Seg
      variant="card"
      value={value}
      onChange={onChange}
      options={options}
      className={className}
      ariaLabel={ariaLabel}
      idPrefix={idPrefix}
    />
  );
}

/** Accessible tabpanel paired with <Seg idPrefix="..." /> */
export function TabPanel({
  id,
  labelledBy,
  ariaLabelledBy,
  idPrefix,
  tabId,
  active = true,
  hidden,
  className = "",
  children,
}: {
  id?: string;
  labelledBy?: string;
  ariaLabelledBy?: string;
  idPrefix?: string;
  tabId?: string;
  active?: boolean;
  hidden?: boolean;
  className?: string;
  children: React.ReactNode;
}) {
  const resolvedId = id ?? (idPrefix && tabId ? `${idPrefix}-panel-${tabId}` : undefined);
  const resolvedLabelledBy =
    ariaLabelledBy ?? labelledBy ?? (idPrefix && tabId ? `${idPrefix}-tab-${tabId}` : undefined);
  const isHidden = hidden ?? !active;

  return (
    <div
      role="tabpanel"
      id={resolvedId}
      aria-labelledby={resolvedLabelledBy}
      hidden={isHidden}
      tabIndex={isHidden ? undefined : 0}
      className={className || undefined}
    >
      {children}
    </div>
  );
}
