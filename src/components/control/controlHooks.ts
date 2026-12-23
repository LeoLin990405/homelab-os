import { tr } from "../../i18n/index.ts";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";
import { armGuard, commitControl, controlStore, prepareControl, type ControlIntent, type ControlStatus } from "./controlModel";

export function useControlStatus(): ControlStatus | null {
  return useSyncExternalStore(controlStore.subscribe, controlStore.get, controlStore.get);
}

export interface ArmedIntent { intent: ControlIntent; ticket: string; label: string }

// Two-step confirmation backed by a gateway ticket. The first press asks the
// gateway to name the action; the second, at least 400 ms later, spends it.
export function useConfirmedAction(onDone?: (result: { status?: ControlStatus }) => void) {
  const [armed, setArmed] = useState<ArmedIntent | null>(null);
  const [busy, setBusy] = useState(false);
  useDeferPageUpdate(busy || !!armed);
  const [error, setError] = useState<string | null>(null);
  const guard = useRef(armGuard());
  const expiry = useRef<number | undefined>(undefined);

  const cancel = useCallback(() => {
    window.clearTimeout(expiry.current);
    guard.current.reset();
    setArmed(null);
  }, []);
  useEffect(() => () => window.clearTimeout(expiry.current), []);

  const request = useCallback(async (intent: ControlIntent, label: string) => {
    setError(null);
    setBusy(true);
    try {
      const ticket = await prepareControl(intent);
      guard.current.arm();
      setArmed({ intent, ticket, label });
      window.clearTimeout(expiry.current);
      expiry.current = window.setTimeout(cancel, 55_000);
    } catch (e) {
      setError(e instanceof Error ? e.message : tr("请求失败"));
    } finally {
      setBusy(false);
    }
  }, [cancel]);

  const confirm = useCallback(async () => {
    if (!armed || !guard.current.ready()) return;
    setBusy(true);
    try {
      const result = await commitControl<{ status?: ControlStatus }>(armed.intent, armed.ticket);
      if (result.status) controlStore.set(result.status);
      onDone?.(result);
    } catch (e) {
      setError(e instanceof Error ? e.message : tr("操作失败"));
    } finally {
      cancel();
      setBusy(false);
    }
  }, [armed, cancel, onDone]);

  return { armed, busy, error, setError, request, confirm, cancel };
}
