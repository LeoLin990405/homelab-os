import { useCallback, useEffect, useRef } from "react";

/**
 * Unified modal / drawer dismiss controller:
 * 1. Capture-phase Escape key listener (closes topmost modal without leaking to underlying pages)
 * 2. Optional browser history entry (Mouse Back / trackpad swipe closes modal instead of leaving the page)
 */
export function useModalDismiss(
  open: boolean,
  onClose: () => void,
  historyKey?: string
): () => void {
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const pushedRef = useRef(false);

  // Capture-phase Escape dismiss (fires before underlying page keydown handlers)
  const dismiss = useCallback(() => {
    const shouldPop =
      Boolean(historyKey) &&
      pushedRef.current &&
      typeof window !== "undefined" &&
      window.history.state &&
      typeof window.history.state === "object" &&
      (window.history.state as { hlModal?: unknown }).hlModal === historyKey;
    pushedRef.current = false;
    onCloseRef.current();
    if (shouldPop) {
      window.history.back();
    }
  }, [historyKey]);

  useEffect(() => {
    if (!open) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key !== "Escape" || e.isComposing) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      dismiss();
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [open, dismiss]);

  // History stack integration so Mouse Back closes the modal cleanly
  useEffect(() => {
    if (!open || !historyKey || typeof window === "undefined") {
      pushedRef.current = false;
      return;
    }

    const cur =
      window.history.state && typeof window.history.state === "object"
        ? (window.history.state as Record<string, unknown>)
        : {};
    if (cur.hlModal !== historyKey) {
      window.history.pushState({ ...cur, hlModal: historyKey }, "", window.location.href);
    }
    pushedRef.current = true;

    const onPopState = (e: PopStateEvent) => {
      const st = e.state && typeof e.state === "object" ? (e.state as { hlModal?: unknown }) : null;
      if (pushedRef.current && st?.hlModal !== historyKey) {
        pushedRef.current = false;
        onCloseRef.current();
      }
    };
    window.addEventListener("popstate", onPopState);
    return () => {
      window.removeEventListener("popstate", onPopState);
    };
  }, [open, historyKey]);

  return dismiss;
}
