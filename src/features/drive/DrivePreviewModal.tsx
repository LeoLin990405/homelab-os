import { tr } from "../../i18n/index.ts";
import { CloseButton } from "../../components/ui/Primitives";
import { getDriveFileRawUrl, type LiveDriveFileEntry } from "../../engine/liveAdapter";
import { formatFileSize, type DrivePreviewState } from "./driveTypes";
import { renderEntryIcon } from "./DriveShared";
import {
  IconChevronLeft as ChevronLeft,
  IconChevronRight as ChevronRight,
  IconDownload as Download,
  IconFileText as FileText,
  IconMusic as Music,
} from "../../components/v5/KubaiIcons";

export interface DrivePreviewModalProps {
  activeRoot: string;
  preview: DrivePreviewState;
  imageEntries: LiveDriveFileEntry[];
  activeImageIdx: number;
  onOpenPreview: (entry: LiveDriveFileEntry) => void;
  onClose: () => void;
}

export function DrivePreviewModal({
  activeRoot,
  preview,
  imageEntries,
  activeImageIdx,
  onOpenPreview,
  onClose,
}: DrivePreviewModalProps) {
  const previewEntry = preview.entry;
  if (!previewEntry) return null;

  return (
    <div
      className="u5-modal-backdrop"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={previewEntry.name}
        className="flex max-h-[90dvh] w-full max-w-4xl flex-col overflow-hidden rounded-[var(--u5-r-modal)] bg-[var(--u5-surface)] shadow-[var(--u5-shadow-modal)]"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between gap-3 px-4 py-3 ui-hairline-b">
          <div className="flex min-w-0 items-center gap-2">
            {renderEntryIcon(previewEntry)}
            <div className="min-w-0">
              <div className="truncate text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{previewEntry.name}</div>
              <div className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                {formatFileSize(previewEntry.size)} / {previewEntry.modTime}
              </div>
            </div>
          </div>
          <div className="flex shrink-0 items-center gap-1.5">
            <a
              href={getDriveFileRawUrl(activeRoot, previewEntry.path, true)}
              download={previewEntry.name}
              className="u5-btn u5-btn-primary"
            >
              <Download size={13} />{" "}{tr("下载")}
            </a>
            <CloseButton onClick={onClose} label={tr("关闭预览")} />
          </div>
        </div>

        <div className="relative flex min-h-[260px] flex-1 items-center justify-center overflow-auto bg-[var(--u5-m-bg)] p-4">
          {previewEntry.previewable === "image" && (
            <>
              <img
                src={getDriveFileRawUrl(activeRoot, previewEntry.path, false)}
                alt={previewEntry.name}
                className="max-h-[72vh] max-w-full rounded-[var(--u5-r-sm)] object-contain shadow"
              />
              {imageEntries.length > 1 && activeImageIdx >= 0 && (
                <>
                  <button
                    type="button"
                    onClick={() => {
                      const prev = (activeImageIdx - 1 + imageEntries.length) % imageEntries.length;
                      onOpenPreview(imageEntries[prev]);
                    }}
                    className="absolute left-3 top-1/2 flex h-10 w-10 -translate-y-1/2 items-center justify-center rounded-full bg-black/55 text-white hover:bg-black/75"
                    aria-label={tr("上一张")}
                  >
                    <ChevronLeft size={20} />
                  </button>
                  <button
                    type="button"
                    onClick={() => {
                      const next = (activeImageIdx + 1) % imageEntries.length;
                      onOpenPreview(imageEntries[next]);
                    }}
                    className="absolute right-3 top-1/2 flex h-10 w-10 -translate-y-1/2 items-center justify-center rounded-full bg-black/55 text-white hover:bg-black/75"
                    aria-label={tr("下一张")}
                  >
                    <ChevronRight size={20} />
                  </button>
                </>
              )}
            </>
          )}

          {previewEntry.previewable === "video" && (
            <video
              key={previewEntry.path}
              src={getDriveFileRawUrl(activeRoot, previewEntry.path, false)}
              controls
              playsInline
              preload="metadata"
              className="max-h-[72vh] w-full rounded-[var(--u5-r-sm)] bg-black"
            />
          )}

          {previewEntry.previewable === "audio" && (
            <div className="flex w-full max-w-md flex-col items-center gap-4 py-8">
              <Music size={40} className="text-[var(--u5-blue)]" />
              <div className="text-center text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink)]">{previewEntry.name}</div>
              <audio
                key={previewEntry.path}
                src={getDriveFileRawUrl(activeRoot, previewEntry.path, false)}
                controls
                className="w-full"
              />
            </div>
          )}

          {previewEntry.previewable === "pdf" && (
            <div className="flex flex-col items-center gap-3 py-10 text-center">
              <FileText size={38} className="text-[var(--u5-blue)]" />
              <div className="text-[length:var(--u5-fs-md)] font-medium text-[var(--u5-ink)]">{previewEntry.name}</div>
              <div className="flex items-center gap-2">
                <a
                  href={getDriveFileRawUrl(activeRoot, previewEntry.path, false)}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="rounded-[var(--u5-r-sm)] bg-[var(--u5-blue)] px-4 py-2 text-[length:var(--u5-fs-base)] font-medium text-white"
                >
                  {tr("新标签页打开 PDF")}
                </a>
                <a
                  href={getDriveFileRawUrl(activeRoot, previewEntry.path, true)}
                  download={previewEntry.name}
                  className="rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-4 py-2 text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]"
                >
                  {tr("下载到本地")}
                </a>
              </div>
            </div>
          )}

          {previewEntry.previewable === "text" && (
            <div className="w-full self-stretch">
              {preview.textLoading ? (
                <div className="py-12 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">{tr("正在加载文本内容…")}</div>
              ) : preview.textError ? (
                <div className="py-12 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-bad)]">{tr("加载失败：{0}", preview.textError)}</div>
              ) : (
                <div className="space-y-2">
                  {preview.textTruncated && (
                    <div className="rounded-[var(--u5-r-sm)] bg-[var(--u5-warn-soft)] px-3 py-1.5 text-[length:var(--u5-fs-sm)] text-[var(--u5-warn)]">
                      {tr("仅预览前 256 KB")}
                    </div>
                  )}
                  <pre className="max-h-[66vh] overflow-auto rounded-[var(--u5-r-panel)] bg-[var(--u5-surface)] p-3.5 font-code text-[length:var(--u5-fs-sm)] leading-relaxed text-[var(--u5-ink)]">
                    {preview.textContent ?? ""}
                  </pre>
                </div>
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
