import type { ComponentPropsWithoutRef, ReactNode } from "react";
import { Dialog as RadixDialog, Popover as RadixPopover, Tooltip as RadixTooltip } from "radix-ui";
import { Drawer as VaulDrawer } from "vaul";
import { toast } from "sonner";
import { cn } from "../../lib/cn";

// ── Tooltip (Radix UI, Emil Kowalski instant-group timing) ────────────────────

export function AppTooltipProvider({ children }: { children: ReactNode }) {
  return (
    <RadixTooltip.Provider delayDuration={240} skipDelayDuration={250}>
      {children}
    </RadixTooltip.Provider>
  );
}

export function ModernTooltip({
  content,
  side = "top",
  sideOffset = 6,
  disabled = false,
  children,
}: {
  content: ReactNode;
  side?: "top" | "right" | "bottom" | "left";
  sideOffset?: number;
  disabled?: boolean;
  children: ReactNode;
}) {
  if (disabled || !content) return <>{children}</>;
  return (
    <RadixTooltip.Root>
      <RadixTooltip.Trigger asChild>{children}</RadixTooltip.Trigger>
      <RadixTooltip.Portal>
        <RadixTooltip.Content
          side={side}
          sideOffset={sideOffset}
          className="u5-radix-tooltip z-[80] max-w-[260px] select-none rounded-[var(--u5-r-xs)] border border-[var(--u5-border)] bg-[var(--u5-ink)] px-2.5 py-1.5 text-[length:var(--u5-fs-xs)] font-medium leading-snug text-[var(--u5-surface)] shadow-lg dark:border-[var(--u5-border-strong)] dark:bg-[var(--u5-surface)] dark:text-[var(--u5-ink)]"
        >
          {content}
        </RadixTooltip.Content>
      </RadixTooltip.Portal>
    </RadixTooltip.Root>
  );
}

// ── Popover (Radix UI, origin-aware scale & collision detection) ──────────────

export const Popover = RadixPopover.Root;
export const PopoverTrigger = RadixPopover.Trigger;

export function PopoverContent({
  className,
  align = "center",
  sideOffset = 6,
  ...props
}: ComponentPropsWithoutRef<typeof RadixPopover.Content>) {
  return (
    <RadixPopover.Portal>
      <RadixPopover.Content
        align={align}
        sideOffset={sideOffset}
        className={cn(
          "u5-radix-popover z-[70] rounded-[var(--u5-r-md)] border border-[var(--u5-border)] bg-[var(--u5-surface)] p-3 text-[var(--u5-ink)] shadow-[var(--u5-shadow-modal)] outline-none",
          className,
        )}
        {...props}
      />
    </RadixPopover.Portal>
  );
}

// ── Dialog (Radix UI, focus-trap + frosted backdrop + physical scale) ─────────

export const ModalDialog = RadixDialog.Root;
export const ModalDialogTrigger = RadixDialog.Trigger;
export const ModalDialogClose = RadixDialog.Close;
export const ModalDialogTitle = RadixDialog.Title;
export const ModalDialogDescription = RadixDialog.Description;

export function ModalDialogContent({
  className,
  children,
  ...props
}: ComponentPropsWithoutRef<typeof RadixDialog.Content>) {
  return (
    <RadixDialog.Portal>
      <RadixDialog.Overlay className="u5-modal-backdrop fixed inset-0 z-[var(--u5-z-modal)]" />
      <RadixDialog.Content
        className={cn(
          "u5-modal-card fixed top-1/2 left-1/2 z-[calc(var(--u5-z-modal)+1)] w-[min(560px,calc(100vw-24px))] -translate-x-1/2 -translate-y-1/2 outline-none",
          className,
        )}
        {...props}
      >
        {children}
      </RadixDialog.Content>
    </RadixDialog.Portal>
  );
}

// ── Drawer (Vaul native-feel swipeable bottom sheet for mobile) ───────────────

export const MobileDrawer = VaulDrawer.Root;
export const MobileDrawerTrigger = VaulDrawer.Trigger;
export const MobileDrawerClose = VaulDrawer.Close;
export const MobileDrawerTitle = VaulDrawer.Title;
export const MobileDrawerDescription = VaulDrawer.Description;

export function MobileDrawerContent({
  className,
  children,
  ...props
}: ComponentPropsWithoutRef<typeof VaulDrawer.Content>) {
  return (
    <VaulDrawer.Portal>
      <VaulDrawer.Overlay className="fixed inset-0 z-[var(--u5-z-modal)] bg-[var(--u5-backdrop)] backdrop-blur-sm" />
      <VaulDrawer.Content
        className={cn(
          "fixed inset-x-0 bottom-0 z-[calc(var(--u5-z-modal)+1)] mt-24 flex max-h-[88dvh] flex-col rounded-t-[20px] border-t border-[var(--u5-border)] bg-[var(--u5-surface)] pb-[env(safe-area-inset-bottom)] text-[var(--u5-ink)] shadow-[var(--u5-shadow-modal)] outline-none",
          className,
        )}
        {...props}
      >
        <div className="mx-auto my-2.5 h-1 w-10 shrink-0 rounded-full bg-[var(--u5-border-strong)]" />
        <div className="min-h-0 flex-1 overflow-y-auto px-4 pb-4">{children}</div>
      </VaulDrawer.Content>
    </VaulDrawer.Portal>
  );
}

// ── Linear × Apple Precision Card Primitive ───────────────────────────────────

export function PrecisionCard({
  className,
  children,
  ...props
}: ComponentPropsWithoutRef<"section">) {
  return (
    <section className={cn("u5-precision-card", className)} {...props}>
      {children}
    </section>
  );
}

// ── Sonner Toast Helper ───────────────────────────────────────────────────────

export const notify = toast;
