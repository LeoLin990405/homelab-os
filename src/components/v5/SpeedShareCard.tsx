import { tr } from "../../i18n/index.ts";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { LiveSpeedHistoryItem } from "../../engine/liveAdapter";
import { IconCheck as Check, IconCopy as Copy, IconDownload as Download, IconX as X } from "./KubaiIcons";
import { buildSpeedShareMeta } from "../../features/speed/speedShareMeta";
import { drawSpeedDetail, drawSpeedPoster, type ShareTheme } from "../../features/speed/speedShareCanvas";
import { pickBackdrop } from "../../features/speed/speedPosterBackdrop";

export { buildSpeedShareMeta };

// Kept across dialogs so consecutive exports never repeat a backdrop.
let lastBackdrop: number | null = null;

const ICON_BTN =
  "inline-flex h-10 w-9 items-center justify-center rounded-full text-[var(--u5-ink-2)] transition hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)] sm:h-8 sm:w-8";

function canvasToPngBlob(canvas: HTMLCanvasElement): Promise<Blob> {
  return new Promise((resolve, reject) => {
    canvas.toBlob((blob) => {
      if (blob) resolve(blob);
      else reject(new Error(tr("PNG 导出失败")));
    }, "image/png");
  });
}

function triggerPngDownload(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1500);
}

function HalfMoonIcon({ size = 16 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 20 20" fill="none" aria-hidden="true">
      <circle cx="10" cy="10" r="7.2" stroke="currentColor" strokeWidth="1.6" />
      <path d="M10 2.8A7.2 7.2 0 0 1 10 17.2Z" fill="currentColor" />
    </svg>
  );
}

export function SpeedShareModal({
  item,
  ispName,
  has25g,
  onClose,
}: {
  item: LiveSpeedHistoryItem;
  ispName?: string | null;
  has25g?: boolean;
  onClose: () => void;
}) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const [theme, setTheme] = useState<ShareTheme>(() =>
    typeof document !== "undefined" && document.documentElement.classList.contains("dark") ? "dark" : "light",
  );
  const [done, setDone] = useState<"copied" | "saved" | "failed" | null>(null);

  const meta = useMemo(() => buildSpeedShareMeta(item, { ispName, has25g }), [item, ispName, has25g]);

  useEffect(() => {
    const canvas = canvasRef.current;
    const host = canvas?.parentElement;
    if (!canvas || !host) return;
    const paint = () => {
      if (host.clientWidth > 0) drawSpeedDetail(canvas, meta, theme, host.clientWidth, Math.max(2, window.devicePixelRatio || 1));
    };
    paint();
    const observer = new ResizeObserver(paint);
    observer.observe(host);
    return () => observer.disconnect();
  }, [meta, theme]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);

  useEffect(() => {
    if (!done) return;
    const timer = window.setTimeout(() => setDone(null), 2000);
    return () => window.clearTimeout(timer);
  }, [done]);

  const renderPoster = useCallback(() => {
    const canvas = document.createElement("canvas");
    lastBackdrop = pickBackdrop(lastBackdrop);
    drawSpeedPoster(canvas, meta, theme, lastBackdrop);
    return canvasToPngBlob(canvas);
  }, [meta, theme]);

  // Encoding the full-size PNG takes a second or so; one export at a time.
  const exporting = useRef(false);
  const [busy, setBusy] = useState(false);
  const runExport = useCallback(async (job: () => Promise<void>) => {
    if (exporting.current) return;
    exporting.current = true;
    setDone(null);
    setBusy(true);
    try {
      await job();
    } finally {
      exporting.current = false;
      setBusy(false);
    }
  }, []);

  const handleSave = useCallback(async (ready?: Promise<Blob>) => {
    try {
      const stamp = (item.timestamp || "result").replace(/[^\d]+/g, "").slice(0, 12);
      triggerPngDownload(await (ready ?? renderPoster()), `homelab-speed-${item.type}-${stamp}.png`);
      setDone("saved");
    } catch (err) {
      console.warn("[speed-share] png export failed:", err);
      setDone("failed");
    }
  }, [item.timestamp, item.type, renderPoster]);

  const handleCopy = useCallback(async () => {
    // Image clipboard needs a secure context; plain http on the LAN saves the file instead.
    let png: Promise<Blob> | undefined;
    if (typeof navigator.clipboard?.write === "function" && "ClipboardItem" in window) {
      try {
        png = renderPoster();
        await navigator.clipboard.write([new window.ClipboardItem({ "image/png": png })]);
        setDone("copied");
        return;
      } catch (err) {
        console.warn("[speed-share] clipboard write unavailable, saving PNG instead:", err);
      }
    }
    await handleSave(png);
  }, [handleSave, renderPoster]);

  const themeLabel = theme === "dark" ? tr("切换浅色") : tr("切换深色");
  const status = busy ? tr("正在生成图片") : done === "copied" ? tr("已复制图片") : done === "saved" ? tr("已保存图片") : done === "failed" ? tr("图片生成失败") : "";

  return (
    <div role="dialog" aria-modal="true" aria-label={tr("测速详情")} onClick={onClose} className="u5-modal-backdrop">
      <div
        onClick={(e) => e.stopPropagation()}
        className={`${theme} flex max-h-[90dvh] w-full max-w-[440px] flex-col overflow-hidden rounded-[var(--u5-r-lg)] bg-[var(--u5-m-bg)] text-[var(--u5-ink)] shadow-[var(--u5-shadow-modal)]`}
      >
        <div className="flex shrink-0 items-center justify-between gap-1 py-2.5 pl-5 pr-3">
          <div className="flex min-w-0 items-baseline gap-2">
            <span className="shrink-0 text-[length:var(--u5-fs-lg)] font-semibold">{tr("测速详情")}</span>
            <span
              role="status"
              className={`truncate text-[length:var(--u5-fs-sm)] ${busy ? "text-[var(--u5-ink-3)]" : done === "failed" ? "text-[var(--u5-bad)]" : "text-[var(--u5-ok)]"}`}
            >
              {status}
            </span>
          </div>
          <div className="flex shrink-0 items-center sm:gap-1">
            <button
              type="button"
              onClick={() => setTheme((t) => (t === "dark" ? "light" : "dark"))}
              aria-label={themeLabel}
              title={themeLabel}
              className={ICON_BTN}
            >
              <HalfMoonIcon size={16} />
            </button>
            <button type="button" onClick={() => void runExport(handleCopy)} aria-disabled={busy} aria-label={tr("复制图片")} title={tr("复制图片")} className={ICON_BTN}>
              {done === "copied" ? <Check size={17} className="text-[var(--u5-ok)]" /> : <Copy size={16} />}
            </button>
            <button type="button" onClick={() => void runExport(handleSave)} aria-disabled={busy} aria-label={tr("保存图片")} title={tr("保存图片")} className={ICON_BTN}>
              {done === "saved" ? <Check size={17} className="text-[var(--u5-ok)]" /> : <Download size={16} />}
            </button>
            <button type="button" onClick={onClose} aria-label={tr("关闭")} title={tr("关闭")} className={ICON_BTN}>
              <X size={18} strokeWidth={1.9} />
            </button>
          </div>
        </div>

        <div className="min-h-0 overflow-y-auto px-3 pb-3">
          <div className="overflow-hidden rounded-[var(--u5-r-md)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)]">
            <canvas
              ref={canvasRef}
              role="img"
              className="block w-full"
              aria-label={[
                tr("上传 {0}", meta.up.value),
                tr("下载 {0}", meta.down.value),
                meta.latency,
                meta.secondary,
                ...meta.rows.map((r) => `${r.label} ${r.value}`),
              ].filter(Boolean).join(tr("，"))}
            />
          </div>
        </div>
      </div>
    </div>
  );
}
