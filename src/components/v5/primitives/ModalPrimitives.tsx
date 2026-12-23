import { tr } from "../../../i18n/index.ts";
import { CloseButton } from "../../ui/Primitives";
import React, { useEffect, useLayoutEffect, useRef } from "react";

/** Centered Modal Dialog */
export function CenteredModal({
  open,
  onClose,
  maxWidth = 760,
  dismissible = true,
  ariaLabel,
  ariaLabelledBy,
  cardClassName = "",
  children,
}: {
  open: boolean;
  onClose: () => void;
  maxWidth?: number;
  dismissible?: boolean;
  ariaLabel?: string;
  ariaLabelledBy?: string;
  cardClassName?: string;
  children: React.ReactNode;
}) {
  const dialogRef = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    if (!open) return;
    const previousFocus =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    const dialog = dialogRef.current;
    if (dialog) {
      const activeInside =
        document.activeElement instanceof Node && dialog.contains(document.activeElement);
      if (!activeInside) {
        const focusable = dialog.querySelector<HTMLElement>(
          'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])',
        );
        if (focusable) {
          focusable.focus();
        } else {
          dialog.focus();
        }
      }
    }
    return () => {
      if (previousFocus && previousFocus.isConnected) {
        previousFocus.focus();
      }
    };
  }, [open]);

  useEffect(() => {
    if (!open || !dismissible) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, dismissible, onClose]);

  if (!open) return null;
  return (
    <div className="u5-modal-backdrop" onClick={dismissible ? onClose : undefined}>
      <div
        ref={dialogRef}
        tabIndex={-1}
        className={`u5-modal-card rounded-[var(--u5-r-modal)] focus:outline-none ${cardClassName}`}
        style={{ maxWidth }}
        onClick={(e) => e.stopPropagation()}
        role="dialog"
        aria-modal="true"
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
      >
        {children}
      </div>
    </div>
  );
}

/** Modal Header (Zero Bottom Divider Line!) */
export function ModalHeader({
  title,
  subtitle,
  icon,
  badge,
  actions,
  onClose,
}: {
  title: React.ReactNode;
  subtitle?: React.ReactNode;
  icon?: React.ReactNode;
  badge?: React.ReactNode;
  actions?: React.ReactNode;
  onClose: () => void;
}) {
  return (
    <div className="flex flex-col gap-2.5 px-5 pt-5 pb-3">
      <div className="flex items-start justify-between gap-3">
        <div className="flex min-w-0 flex-1 items-center gap-3">
          {icon && <div className="shrink-0">{icon}</div>}
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-1.5 text-[length:var(--u5-fs-lg)] font-semibold text-[var(--u5-ink)]">
              <span className="truncate">{title}</span>
              {badge}
            </div>
            {subtitle && (
              <div className="u5-mono mt-0.5 truncate text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                {subtitle}
              </div>
            )}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {actions && <div className="hidden items-center gap-2 sm:flex">{actions}</div>}
          <CloseButton onClick={onClose} />
        </div>
      </div>
      {actions && (
        <div className="flex flex-wrap items-center gap-2 sm:hidden">
          {actions}
        </div>
      )}
    </div>
  );
}

/** Reusable Confirmation Dialog built on CenteredModal + ModalHeader */
export function ConfirmDialog({
  open,
  title,
  description,
  icon,
  confirmLabel = tr("确认"),
  cancelLabel = tr("取消"),
  danger = false,
  busy = false,
  maxWidth = 420,
  onConfirm,
  onCancel,
  children,
}: {
  open: boolean;
  title: React.ReactNode;
  description?: React.ReactNode;
  icon?: React.ReactNode;
  confirmLabel?: string;
  cancelLabel?: string;
  danger?: boolean;
  busy?: boolean;
  maxWidth?: number;
  onConfirm: () => void;
  onCancel: () => void;
  children?: React.ReactNode;
}) {
  return (
    <CenteredModal open={open} onClose={onCancel} maxWidth={maxWidth} dismissible={!busy}>
      <ModalHeader title={title} icon={icon} onClose={onCancel} />
      <div className="flex flex-col gap-3 px-5 pb-5">
        {description && (
          <div className="text-[length:var(--u5-fs-base)] leading-relaxed text-[var(--u5-ink-2)]">
            {description}
          </div>
        )}
        {children}
        <div className="mt-1 flex items-center justify-end gap-2">
          <button
            type="button"
            disabled={busy}
            className="u5-btn u5-btn-secondary"
            onClick={onCancel}
          >
            {cancelLabel}
          </button>
          <button
            type="button"
            disabled={busy}
            className={`u5-btn ${danger ? "u5-btn-danger-solid" : "u5-btn-primary"}`}
            onClick={onConfirm}
          >
            {confirmLabel}
          </button>
        </div>
      </div>
    </CenteredModal>
  );
}
