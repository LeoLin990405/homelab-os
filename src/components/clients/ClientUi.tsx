import { tr } from "../../i18n/index.ts";
import { CloseButton } from "../ui/Primitives";
import { useCallback, useContext, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import {
  IconCheck as Check,
  IconCopy as Copy,
} from "../v5/KubaiIcons";
import type { AccessBand, ApRadioNode, ClientDevice } from "../../types/network";
import { fetchLiveTrafficAnalytics } from "../../engine/liveAdapter";
import { LiveRefresh, pollVisible } from "../../engine/visiblePolling";
import { useModalDismiss } from "../../hooks/useModalDismiss";
import { CenteredModal } from "../v5/UniFiPrimitives";

// Small shared pieces for the device list and its quick view.

import { fmtBytes } from "../../lib/format";
export { fmtBytes };

export const BAND_LABELS: Record<AccessBand, string> = {
  wired: tr("有线"), "5g": "5G", "2.4g": "2.4G", iot: "IoT", vpn: "VPN",
};
export const AP_LABELS: Record<string, string> = {
  router: tr("主路由"),
};

export function resolveApLabel(
  client: Pick<ClientDevice, "uplinkLabel" | "uplinkNodeId" | "band">,
  apNodes?: ApRadioNode[],
): string {
  if (client.uplinkLabel) return client.uplinkLabel;
  if (client.uplinkNodeId) {
    const matched = apNodes?.find((a) => a.id === client.uplinkNodeId);
    if (matched?.name) return matched.name;
    if (client.uplinkNodeId === "router") return tr("主路由");
    return client.uplinkNodeId;
  }
  return client.band === "wired" ? tr("主路由") : tr("无线 AP");
}

/** Copies on press and shows the tick only once the clipboard accepted it. */
export function CopyValue({ value, label }: { value: string; label: string }) {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = window.setTimeout(() => setCopied(false), 1600);
    return () => window.clearTimeout(t);
  }, [copied]);
  if (!value) return <span className="text-[var(--u5-ink-3)]">—</span>;
  return (
    <button type="button" aria-label={tr("复制 {0}", label)}
      onClick={() => { navigator.clipboard?.writeText(value).then(() => setCopied(true), () => {}); }}
      className="inline-flex min-w-0 items-center gap-1 font-code text-[length:var(--u5-fs-sm)] text-[var(--u5-ink)] hover:text-[var(--u5-blue)]">
      <span className="truncate">{value}</span>
      {copied ? <Check size={11} className="shrink-0 text-[var(--rate-up)]" /> : <Copy size={10} className="shrink-0 opacity-50" />}
    </button>
  );
}

/**
 * Bytes each device moved in the last 24 hours, keyed by MAC and IP. Null until
 * the first answer arrives. The gateway ranks a bounded number of devices, so a
 * missing device stays unknown instead of zero.
 */
export function useClientDayBytes(live: boolean): Map<string, number> | null {
  const [rows, setRows] = useState<Map<string, number> | null>(null);
  const liveRefresh = useContext(LiveRefresh);
  const abort = useRef<AbortController | null>(null);
  const load = useCallback(async () => {
    abort.current?.abort();
    const ctl = new AbortController();
    abort.current = ctl;
    const res = await fetchLiveTrafficAnalytics("24h", "", "", ctl.signal);
    if (ctl.signal.aborted || !res) return;
    const next = new Map<string, number>();
    for (const row of res.topClients ?? []) {
      // A row with a MAC belongs to that device only; a reused IP must not inherit it.
      if (row.mac) next.set(row.mac.toUpperCase(), row.total);
      else if (row.key) next.set(row.key.toUpperCase(), row.total);
    }
    setRows(next);
  }, []);
  useEffect(() => {
    if (!live) { setRows(null); return; }
    return pollVisible(load, () => abort.current?.abort(), 60_000, liveRefresh);
  }, [live, load, liveRefresh]);
  return rows;
}

export function dayBytesOf(map: Map<string, number> | null, c: ClientDevice): number | undefined {
  if (!map) return undefined;
  return map.get(c.mac.toUpperCase()) ?? (c.ip ? map.get(c.ip.toUpperCase()) : undefined);
}

/**
 * Unified modal container for inspector / settings sheets backed by CenteredModal.
 */
export function InspectorDialog({ label, historyKey, onClose, header, children }: {
  label: string;
  /** Lets the browser Back button close it. Leave out when an action inside navigates away. */
  historyKey?: string;
  onClose: () => void;
  header: ReactNode;
  children: ReactNode | ((dismiss: () => void) => ReactNode);
}) {
  const dismiss = useModalDismiss(true, onClose, historyKey);
  useLayoutEffect(() => {
    const previous = document.activeElement as HTMLElement | null;
    return () => {
      if (previous?.isConnected) previous.focus({ preventScroll: true });
    };
  }, []);
  return (
    <CenteredModal open onClose={dismiss} maxWidth={440} ariaLabel={label}>
      <div className="sticky top-0 z-10 flex items-center justify-between gap-3 bg-[var(--u5-surface)] px-4 py-3 ui-hairline-b">
        <div className="flex min-w-0 flex-1 items-center gap-2.5">{header}</div>
        <CloseButton onClick={dismiss} label={tr("关闭{0}", label)} />
      </div>
      {typeof children === "function" ? children(dismiss) : children}
    </CenteredModal>
  );
}
