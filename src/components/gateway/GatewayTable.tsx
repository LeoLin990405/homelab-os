import { tr } from "../../i18n/index.ts";
import { useEffect, useState, type ReactNode } from "react";
import { pollVisible } from "../../engine/visiblePolling";
import { getJSON } from "../tools/toolsApi";

export function useGatewayData<T>(path: string) {
  const [data, setData] = useState<T>();
  const [error, setError] = useState(false);
  useEffect(() => {
    let controller: AbortController | undefined;
    // Re-read after a write on the same page, and slowly while visible so an
    // open-ended WAN fault closes without leaving the page.
    const load = async () => {
      if (document.hidden) return;
      controller?.abort();
      const c = (controller = new AbortController());
      try {
        const value = await getJSON<T>(path, c.signal);
        if (!c.signal.aborted) {
          setData(value);
          setError(false);
        }
      } catch (err) {
        if (!c.signal.aborted) {
          console.warn("[GatewayTable]", err);
          setError(true);
        }
      }
    };
    const onChanged = () => {
      void load();
    };
    const stop = pollVisible(
      load,
      () => {
        controller?.abort();
      },
      30_000,
      true,
    );
    window.addEventListener("hl-gateway-changed", onChanged);
    return () => {
      stop();
      controller?.abort();
      window.removeEventListener("hl-gateway-changed", onChanged);
    };
  }, [path]);
  return { data, status: error && !data ? tr("读取失败") : !data ? tr("读取中") : error ? tr("刷新失败") : "" };
}

/** Same shell as the UPnP mapping panel: hairline header, rows below. */
export function GatewayPanel({ title, status, action, children }: {
  title: string; status: string; action?: ReactNode; children: ReactNode;
}) {
  return (
    <section className="ui-panel overflow-hidden">
      <div className="flex min-h-[52px] flex-wrap items-center justify-between gap-2 px-4 py-2 ui-hairline-b">
        <h2 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{title}</h2>
        {action}
      </div>
      {status && <p role="status" className="px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{status}</p>}
      {children}
    </section>
  );
}

export function unknownSources(sources: Record<string, boolean>, labels: Record<string, string>) {
  const missing = Object.entries(labels).filter(([key]) => !sources[key]).map(([, label]) => label);
  return missing.length ? tr("{0}未知", missing.join(tr("、"))) : "";
}

/** A two-line list row: name over a muted detail on the left, a short value on the right. */
export function GatewayRow({ name, detail, value }: { name: ReactNode; detail?: ReactNode; value?: ReactNode }) {
  return (
    <div className="flex min-h-14 items-center justify-between gap-3 px-4 py-2.5">
      <div className="min-w-0">
        <div className="truncate text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">{name}</div>
        {detail && <div className="truncate font-code text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{detail}</div>}
      </div>
      {value != null && <div className="shrink-0 text-right text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">{value}</div>}
    </div>
  );
}

export function MoreButton({ open, count, onClick }: { open: boolean; count: number; onClick: () => void }) {
  return (
    <div className="px-4 py-2 ui-hairline-t">
      <button type="button" onClick={onClick} className="u5-btn u5-btn-ghost text-[var(--u5-blue)]">
        {open ? tr("收起") : tr("全部 {0}", count)}
      </button>
    </div>
  );
}

export function gatewayTime(seconds: number) {
  return new Date(seconds * 1000).toLocaleString("zh-CN", {
    month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false,
  });
}
