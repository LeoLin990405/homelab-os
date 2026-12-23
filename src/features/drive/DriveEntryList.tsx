import { tr } from "../../i18n/index.ts";
import type { MouseEvent as ReactMouseEvent, MutableRefObject } from "react";
import { getDriveFileRawUrl, type LiveDriveFileEntry } from "../../engine/liveAdapter";
import { useCompactLayout } from "../../hooks/useCompactLayout";
import { formatFileSize, type DriveSortCol, type DriveSortDir } from "./driveTypes";
import { DriveCheckbox, renderEntryIcon } from "./DriveShared";
import {
  IconArrowDown as ArrowDown,
  IconArrowUp as ArrowUp,
  IconDownload as Download,
  IconMore as Ellipsis,
  IconEye as Eye,
  IconRefresh as RefreshCw,
} from "../../components/v5/KubaiIcons";

export interface DriveEntryListProps {
  activeRoot: string;
  loading: boolean;
  error: string | null;
  search: string;
  entries: LiveDriveFileEntry[];
  writable: boolean;
  selectableCount: number;
  allVisibleSelected: boolean;
  someVisibleSelected: boolean;
  selectedSet: Set<string>;
  focusedName: string | null;
  sortBy: DriveSortCol;
  sortDir: DriveSortDir;
  rowRefs: MutableRefObject<Record<string, HTMLElement | null>>;
  onRetry: () => void;
  onToggleSort: (col: DriveSortCol) => void;
  onToggleSelectAll: () => void;
  onToggleSelectName: (name: string, shiftKey?: boolean) => void;
  onEntryClick: (entry: LiveDriveFileEntry, e?: ReactMouseEvent) => void;
  onOpenPreview: (entry: LiveDriveFileEntry) => void;
  onOpenContextMenu: (e: ReactMouseEvent, entry: LiveDriveFileEntry | null) => void;
}

export function DriveEntryList(p: DriveEntryListProps) {
  const compact = useCompactLayout();

  if (p.loading) {
    return (
      <div className="flex flex-col items-center justify-center gap-2 py-14 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
        <RefreshCw size={20} className="animate-spin text-[var(--u5-blue)]" />
        <div>{tr("正在读取磁盘目录…")}</div>
      </div>
    );
  }

  if (p.error) {
    return (
      <div className="flex flex-col items-center justify-center gap-2.5 px-4 py-12 text-center">
        <div className="text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-bad)]">{tr("读取失败：{0}", p.error)}</div>
        <button
          type="button"
          onClick={p.onRetry}
          className="u5-btn u5-btn-primary"
        >
          {tr("重新加载")}
        </button>
      </div>
    );
  }

  if (p.entries.length === 0) {
    return (
      <div className="py-14 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">
        {p.search.trim() ? tr("当前目录没有匹配该关键词的文件") : tr("该目录为空")}
      </div>
    );
  }

  if (compact) {
    return (
      <div className="divide-y divide-[var(--u5-hairline)]">
        {p.entries.map((entry) => {
          const checked = p.selectedSet.has(entry.name);
          return (
            <div
              key={entry.path}
              ref={(el) => {
                if (el) p.rowRefs.current[entry.path] = el;
                else delete p.rowRefs.current[entry.path];
              }}
              onContextMenu={(e) => p.onOpenContextMenu(e, entry)}
              className={`flex items-center gap-1.5 px-2.5 py-1.5 ${checked ? "bg-[var(--u5-selected)]/50" : ""}`}
            >
              {p.writable && (
                <div className="flex h-10 w-8 shrink-0 items-center justify-center">
                  {entry.protected ? (
                    <span className="w-4" />
                  ) : (
                    <DriveCheckbox
                      checked={checked}
                      ariaLabel={tr("选择 {0}", entry.name)}
                      onClick={(e) => {
                        e.stopPropagation();
                        p.onToggleSelectName(entry.name, e.shiftKey);
                      }}
                    />
                  )}
                </div>
              )}
              <button
                type="button"
                aria-label={tr("打开 {0}", entry.name)}
                onClick={(e) => p.onEntryClick(entry, e)}
                className="flex min-h-11 min-w-0 flex-1 items-center gap-2 text-left active:bg-[var(--u5-hover)]"
              >
                {renderEntryIcon(entry)}
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[length:var(--u5-fs-base)] font-medium text-[var(--u5-ink)]">{entry.name}</span>
                  <span className="block truncate u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
                    {!entry.isDir && `${formatFileSize(entry.size)} / `}
                    {entry.modTime}
                  </span>
                </span>
              </button>
              {entry.protected && <span className="text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">{tr("只读")}</span>}
              <button
                type="button"
                aria-label={tr("更多操作 {0}", entry.name)}
                aria-haspopup="menu"
                onClick={(e) => p.onOpenContextMenu(e, entry)}
                className="inline-flex h-10 w-9 shrink-0 items-center justify-center rounded-[var(--u5-r-sm)] text-[var(--u5-ink-2)] active:bg-[var(--u5-subtle)]"
              >
                <Ellipsis size={18} />
              </button>
            </div>
          );
        })}
      </div>
    );
  }

  return (
    <div>
      <table className="w-full table-fixed border-collapse text-left text-[length:var(--u5-fs-base)]">
        <thead>
          <tr className="ui-hairline-b bg-[var(--u5-subtle)]/40 text-[length:var(--u5-fs-sm)] font-medium text-[var(--u5-ink-3)]">
            <th className="w-11 py-2.5 pl-4 pr-2">
              {p.writable && (
                <DriveCheckbox
                  checked={p.allVisibleSelected}
                  indeterminate={p.someVisibleSelected}
                  disabled={p.selectableCount === 0}
                  ariaLabel={tr("全选")}
                  title={tr("全选 / 取消全选 (⌘A)")}
                  onClick={(e) => {
                    e.stopPropagation();
                    p.onToggleSelectAll();
                  }}
                />
              )}
            </th>
            <th className="px-3 py-2.5 font-medium">
              <button
                type="button"
                onClick={() => p.onToggleSort("name")}
                className={`inline-flex items-center gap-1 transition hover:text-[var(--u5-ink)] ${
                  p.sortBy === "name" ? "text-[var(--u5-ink)]" : ""
                }`}
              >
                <span>{tr("名称")}</span>
                {p.sortBy === "name" && (p.sortDir === "asc" ? <ArrowUp size={11} /> : <ArrowDown size={11} />)}
              </button>
            </th>
            <th className="w-[104px] whitespace-nowrap px-3 py-2.5 text-right font-medium">
              <button
                type="button"
                onClick={() => p.onToggleSort("size")}
                className={`inline-flex items-center gap-1 transition hover:text-[var(--u5-ink)] ${
                  p.sortBy === "size" ? "text-[var(--u5-ink)]" : ""
                }`}
              >
                <span>{tr("大小")}</span>
                {p.sortBy === "size" && (p.sortDir === "asc" ? <ArrowUp size={11} /> : <ArrowDown size={11} />)}
              </button>
            </th>
            <th className="w-[156px] whitespace-nowrap px-3 py-2.5 text-right font-medium">
              <button
                type="button"
                onClick={() => p.onToggleSort("time")}
                className={`inline-flex items-center gap-1 transition hover:text-[var(--u5-ink)] ${
                  p.sortBy === "time" ? "text-[var(--u5-ink)]" : ""
                }`}
              >
                <span>{tr("修改时间")}</span>
                {p.sortBy === "time" && (p.sortDir === "asc" ? <ArrowUp size={11} /> : <ArrowDown size={11} />)}
              </button>
            </th>
            <th className="w-[116px] whitespace-nowrap py-2.5 pl-2 pr-4 text-right font-medium">{tr("操作")}</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-[var(--u5-hairline)]">
          {p.entries.map((entry) => {
            const isChecked = p.selectedSet.has(entry.name);
            const isFocused = p.focusedName === entry.name;
            return (
              <tr
                key={entry.path}
                ref={(el) => {
                  if (el) p.rowRefs.current[entry.path] = el;
                  else delete p.rowRefs.current[entry.path];
                }}
                className={`group cursor-pointer select-none transition ${
                  isChecked
                    ? "bg-[var(--u5-selected)]/55"
                    : isFocused
                      ? "bg-[var(--u5-hover)]"
                      : "hover:bg-[var(--u5-hover)]/80"
                } ${isFocused && !isChecked ? "outline outline-1 -outline-offset-1 outline-[var(--u5-blue)]/45" : ""}`}
                onClick={(e) => p.onEntryClick(entry, e)}
                onContextMenu={(e) => p.onOpenContextMenu(e, entry)}
              >
                <td className="w-11 py-2.5 pl-4 pr-2" onClick={(e) => e.stopPropagation()}>
                  {p.writable && (
                    <DriveCheckbox
                      checked={isChecked}
                      disabled={entry.protected}
                      ariaLabel={tr("选择 {0}", entry.name)}
                      title={entry.protected ? tr("受保护目录不可操作") : tr("选中（支持 Shift 范围连选）")}
                      onClick={(e) => {
                        e.stopPropagation();
                        p.onToggleSelectName(entry.name, e.shiftKey);
                      }}
                    />
                  )}
                </td>
                <td className="px-3 py-2.5">
                  <div className="flex min-w-0 items-center gap-2.5">
                    {renderEntryIcon(entry)}
                    <span title={entry.name} className="truncate font-medium text-[var(--u5-ink)]">
                      {entry.name}
                    </span>
                    {!entry.isDir && entry.ext && (
                      <span className="u5-badge bg-[var(--u5-subtle)] font-code uppercase text-[var(--u5-ink-3)]">
                        {entry.ext}
                      </span>
                    )}
                    {entry.protected && (
                      <span className="u5-badge bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]">
                        {tr("只读")}
                      </span>
                    )}
                  </div>
                </td>
                <td className="whitespace-nowrap px-3 py-2.5 text-right u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                  {entry.isDir ? "-" : formatFileSize(entry.size)}
                </td>
                <td className="whitespace-nowrap px-3 py-2.5 text-right u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">
                  {entry.modTime}
                </td>
                <td className="whitespace-nowrap py-2 pl-2 pr-4 text-right" onClick={(e) => e.stopPropagation()}>
                  <div className="inline-flex items-center justify-end gap-0.5">
                    {!entry.isDir && entry.previewable && (
                      <button
                        type="button"
                        onClick={() => p.onOpenPreview(entry)}
                        title={tr("预览 (Space)")}
                        aria-label={tr("预览 {0}", entry.name)}
                        className="inline-flex h-7 w-7 items-center justify-center rounded-[var(--u5-r-xs)] text-[var(--u5-ink-3)] opacity-0 transition hover:bg-[var(--u5-subtle)] hover:text-[var(--u5-blue)] group-hover:opacity-100 focus-visible:opacity-100"
                      >
                        <Eye size={14} />
                      </button>
                    )}
                    {!entry.isDir && (
                      <a
                        href={getDriveFileRawUrl(p.activeRoot, entry.path, true)}
                        download={entry.name}
                        title={tr("下载文件")}
                        aria-label={tr("下载 {0}", entry.name)}
                        className="inline-flex h-7 w-7 items-center justify-center rounded-[var(--u5-r-xs)] text-[var(--u5-ink-3)] opacity-0 transition hover:bg-[var(--u5-subtle)] hover:text-[var(--u5-blue)] group-hover:opacity-100 focus-visible:opacity-100"
                      >
                        <Download size={14} />
                      </a>
                    )}
                    <button
                      type="button"
                      aria-label={tr("更多操作 {0}", entry.name)}
                      aria-haspopup="menu"
                      title={tr("更多操作")}
                      onClick={(e) => p.onOpenContextMenu(e, entry)}
                      className="inline-flex h-7 w-7 items-center justify-center rounded-[var(--u5-r-xs)] text-[var(--u5-ink-3)] transition hover:bg-[var(--u5-subtle)] hover:text-[var(--u5-ink)]"
                    >
                      <Ellipsis size={15} />
                    </button>
                  </div>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}
