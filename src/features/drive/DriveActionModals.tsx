import { tr } from "../../i18n/index.ts";
import type { RefObject } from "react";
import { getDriveFileRawUrl, type LiveDriveFileEntry, type LiveDriveFileRoot } from "../../engine/liveAdapter";
import type { DriveAction } from "../../components/DriveActionDialog";
import { CloseButton } from "../../components/ui/Primitives";
import { CapsuleSeg, CenteredModal, UniFiCheckbox, UniFiSelect } from "../../components/v5/UniFiPrimitives";
import type { ContextMenuState, DriveRenamePlanRow, DriveRenameState } from "./driveTypes";
import { renderEntryIcon } from "./DriveShared";
import {
  IconArrowLeft as ArrowLeft,
  IconArrowRight as ArrowRight,
  IconCheckSquare as CheckSquare,
  IconCopy as Copy,
  IconDownload as Download,
  IconEye as Eye,
  IconEyeOff as EyeOff,
  IconFolderInput as FolderInput,
  IconFolderOpen as FolderOpen,
  IconFolderPlus as FolderPlus,
  IconPencil as Pencil,
  IconRefresh as RefreshCw,
  IconSquare as Square,
  IconTrash as Trash2,
  IconUpload as Upload,
  IconX as X,
} from "../../components/v5/KubaiIcons";

const SHORTCUTS: ReadonlyArray<[string, string]> = [
  [tr("鼠标侧键 / ⌘[ ⌘]"), tr("后退 / 前进目录")],
  ["Backspace / ⌘↑", tr("返回上级目录")],
  ["↑ / ↓", tr("上下移动焦点（Shift 连选）")],
  ["Enter / ⌘↓", tr("打开文件夹 / 预览文件")],
  ["Space", tr("Quick Look 预览 / 关闭")],
  ["F2", tr("重命名当前或已选项")],
  ["Del / ⌘⌫", tr("删除当前或已选项")],
  [tr("⌘A / Shift+点"), tr("全选 / 范围连选")],
  [tr("/ 或 ⌘F"), tr("聚焦文件名筛选")],
  ["⌘⇧N / R", tr("新建文件夹 / 刷新")],
  [tr("右键点击"), tr("打开文件上下文菜单")],
  ["Esc", tr("关闭弹窗 / 取消选择")],
];

export function DriveShortcutsModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  return (
    <CenteredModal open={open} onClose={onClose} maxWidth={340}>
      <div
        aria-label={tr("文件管理器快捷键")}
        className="w-full p-4 text-[length:var(--u5-fs-sm)]"
      >
        <div className="mb-3 flex items-center justify-between border-b border-[var(--u5-hairline)] pb-2.5">
          <span className="text-[length:var(--u5-fs-base)] font-semibold text-[var(--u5-ink)]">{tr("文件管理器快捷键")}</span>
          <button
            type="button"
            onClick={onClose}
            className="rounded-[var(--u5-r-xs)] p-1 text-[var(--u5-ink-3)] transition hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
            aria-label={tr("关闭快捷键说明")}
          >
            <X size={14} />
          </button>
        </div>
        <div className="space-y-2 text-[var(--u5-ink-2)]">
          {SHORTCUTS.map(([key, desc]) => (
            <div key={key} className="flex items-center justify-between gap-3">
              <span>{desc}</span>
              <kbd className="shrink-0 rounded-[var(--u5-r-xs)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)] px-1.5 py-0.5 font-code text-[length:var(--u5-fs-xs)] text-[var(--u5-ink)]">
                {key}
              </kbd>
            </div>
          ))}
        </div>
      </div>
    </CenteredModal>
  );
}

export function DriveSelectionDock({
  hideRootCards,
  selectedNames,
  writable,
  selectableCount,
  allVisibleSelected,
  singlePreviewableSelected,
  downloadableCount,
  onToggleSelectAll,
  onPreview,
  onDownload,
  onRename,
  onMove,
  onCopyPaths,
  onDelete,
  onClear,
}: {
  hideRootCards: boolean;
  selectedNames: string[];
  writable: boolean;
  selectableCount: number;
  allVisibleSelected: boolean;
  singlePreviewableSelected: LiveDriveFileEntry | null;
  downloadableCount: number;
  onToggleSelectAll: () => void;
  onPreview: (entry: LiveDriveFileEntry) => void;
  onDownload: () => void;
  onRename: () => void;
  onMove: () => void;
  onCopyPaths: () => void;
  onDelete: () => void;
  onClear: () => void;
}) {
  if (selectedNames.length === 0) return null;
  return (
    <div
      className={`pointer-events-none fixed inset-x-0 bottom-5 z-40 flex justify-center px-3 max-lg:bottom-[calc(76px+env(safe-area-inset-bottom))] ${
        hideRootCards ? "lg:pl-[282px]" : ""
      }`}
    >
      <div
        role="toolbar"
        aria-label={tr("已选文件批量操作")}
        className="u5-float-dock pointer-events-auto flex max-w-full items-center gap-1 overflow-x-auto rounded-[var(--u5-r-modal)] border px-2 py-1.5 text-white backdrop-blur-md"
      >
        <div className="flex shrink-0 items-center gap-1.5 pl-1.5 pr-1">
          <span className="inline-flex h-5 min-w-5 items-center justify-center rounded-full bg-[var(--u5-blue)] px-1.5 u5-mono text-[length:var(--u5-fs-xs)] font-semibold text-white">
            {selectedNames.length}
          </span>
          <span className="hidden whitespace-nowrap text-[length:var(--u5-fs-sm)] font-medium text-white/90 sm:inline">{tr("项已选")}</span>
          {writable && selectableCount > 1 && (
            <button
              type="button"
              onClick={onToggleSelectAll}
              className="ml-0.5 rounded-[var(--u5-r-sm)] px-2 py-1 text-[length:var(--u5-fs-sm)] font-medium whitespace-nowrap text-white/70 transition hover:bg-white/10 hover:text-white"
            >
              {allVisibleSelected ? tr("全不选") : tr("全选")}
            </button>
          )}
        </div>
        <span aria-hidden="true" className="mx-0.5 h-4 w-px shrink-0 bg-white/15" />

        {singlePreviewableSelected && (
          <button
            type="button"
            onClick={() => onPreview(singlePreviewableSelected)}
            title={tr("预览 (Space)")}
            className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[var(--u5-r-panel)] px-2.5 text-[length:var(--u5-fs-sm)] font-medium whitespace-nowrap text-white/90 transition hover:bg-white/10 hover:text-white"
          >
            <Eye size={14} />
            <span className="hidden sm:inline">{tr("预览")}</span>
          </button>
        )}

        {downloadableCount > 0 && (
          <button
            type="button"
            onClick={onDownload}
            title={tr("下载 {0} 个文件", downloadableCount)}
            className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[var(--u5-r-panel)] px-2.5 text-[length:var(--u5-fs-sm)] font-medium whitespace-nowrap text-white/90 transition hover:bg-white/10 hover:text-white"
          >
            <Download size={14} />
            <span className="hidden sm:inline">{downloadableCount > 1 ? tr("下载 ({0})", downloadableCount) : tr("下载")}</span>
          </button>
        )}

        {writable && (
          <>
            <button
              type="button"
              onClick={onRename}
              title={selectedNames.length > 1 ? tr("批量重命名 (F2)") : tr("重命名 (F2)")}
              className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[var(--u5-r-panel)] px-2.5 text-[length:var(--u5-fs-sm)] font-medium whitespace-nowrap text-white/90 transition hover:bg-white/10 hover:text-white"
            >
              <Pencil size={13.5} />
              <span className="hidden sm:inline">{selectedNames.length > 1 ? tr("批量重命名") : tr("重命名")}</span>
            </button>
            <button
              type="button"
              onClick={onMove}
              title={tr("移动到目标目录")}
              className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[var(--u5-r-panel)] px-2.5 text-[length:var(--u5-fs-sm)] font-medium whitespace-nowrap text-white/90 transition hover:bg-white/10 hover:text-white"
            >
              <FolderInput size={14} />
              <span className="hidden sm:inline">{tr("移动")}</span>
            </button>
          </>
        )}

        <button
          type="button"
          onClick={onCopyPaths}
          title={tr("复制完整路径")}
          className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[var(--u5-r-panel)] px-2.5 text-[length:var(--u5-fs-sm)] font-medium whitespace-nowrap text-white/90 transition hover:bg-white/10 hover:text-white"
        >
          <Copy size={13.5} />
          <span className="hidden sm:inline">{tr("复制路径")}</span>
        </button>

        {writable && (
          <button
            type="button"
            onClick={onDelete}
            title={tr("永久删除 (Del)")}
            className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-[var(--u5-r-panel)] px-2.5 text-[length:var(--u5-fs-sm)] font-medium whitespace-nowrap text-[color-mix(in_srgb,var(--u5-bad)_75%,white)] transition hover:bg-[var(--u5-bad-soft)] hover:text-white"
          >
            <Trash2 size={14} />
            <span className="hidden sm:inline">{tr("删除")}</span>
          </button>
        )}

        <span aria-hidden="true" className="mx-0.5 h-4 w-px shrink-0 bg-white/15" />

        <button
          type="button"
          onClick={onClear}
          title={tr("取消选择 (Esc)")}
          aria-label={tr("取消选择")}
          className="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[var(--u5-r-panel)] text-white/65 transition hover:bg-white/10 hover:text-white"
        >
          <X size={15} />
        </button>
      </div>
    </div>
  );
}

export function DriveBatchRenameModal({
  rename,
  activeRoot,
  activeRootObj,
  currentPath,
  targetCount,
  renamePlan,
  changedCount,
  issueCount,
  singleRenameInputRef,
  onPatch,
  onSubmit,
}: {
  rename: DriveRenameState;
  activeRoot: string;
  activeRootObj: LiveDriveFileRoot | undefined;
  currentPath: string;
  targetCount: number;
  renamePlan: DriveRenamePlanRow[];
  changedCount: number;
  issueCount: number;
  singleRenameInputRef: RefObject<HTMLInputElement | null>;
  onPatch: (patch: Partial<DriveRenameState>) => void;
  onSubmit: () => void;
}) {
  if (!rename.open) return null;
  return (
    <div
      className="u5-modal-backdrop"
      onClick={() => {
        if (!rename.renaming) onPatch({ open: false });
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={tr("批量重命名")}
        className="flex max-h-[90dvh] w-full max-w-3xl flex-col overflow-hidden rounded-[var(--u5-r-modal)] bg-[var(--u5-surface)] shadow-[var(--u5-shadow-modal)]"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-center justify-between gap-3 px-4 py-3.5 ui-hairline-b">
          <div>
            <h3 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("批量重命名 / {0} 项", targetCount)}</h3>
            <div className="mt-0.5 font-code text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
              {activeRootObj?.mountPoint || activeRoot}
              {currentPath === "/" ? "" : currentPath}
            </div>
          </div>
          <CloseButton disabled={rename.renaming} onClick={() => onPatch({ open: false })} />
        </div>

        <div className="space-y-3 bg-[var(--u5-m-bg)]/50 px-4 py-3.5 ui-hairline-b">
          <CapsuleSeg
            value={rename.mode}
            onChange={(mode) => onPatch({ mode, manualOverrides: {} })}
            options={[
              { id: "replace", label: tr("查找替换") },
              { id: "affix", label: tr("添加前后缀") },
              { id: "sequence", label: tr("规范编号") },
            ]}
          />

          {rename.mode === "replace" && (
            <div className="grid gap-2.5 sm:grid-cols-2">
              <label className="space-y-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                <span>{tr("查找内容")}</span>
                <input
                  type="text"
                  value={rename.findText}
                  onChange={(e) => onPatch({ findText: e.target.value, manualOverrides: {} })}
                  placeholder={tr("例如：IMG_ 或 空格")}
                  className="u5-input"
                />
              </label>
              <label className="space-y-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                <span>{tr("替换为（留空即删除）")}</span>
                <input
                  type="text"
                  value={rename.replaceText}
                  onChange={(e) => onPatch({ replaceText: e.target.value, manualOverrides: {} })}
                  placeholder={tr("新文本...")}
                  className="u5-input"
                />
              </label>
              <div className="flex flex-wrap items-center gap-4 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)] sm:col-span-2">
                <div
                  onClick={() => onPatch({ keepExt: !rename.keepExt })}
                  className="flex cursor-pointer select-none items-center gap-2"
                >
                  <UniFiCheckbox
                    checked={rename.keepExt}
                    onChange={(v) => onPatch({ keepExt: v })}
                    ariaLabel={tr("保留原扩展名不参与替换")}
                  />
                  <span>{tr("保留原扩展名不参与替换")}</span>
                </div>
                <div
                  onClick={() => onPatch({ caseSensitive: !rename.caseSensitive })}
                  className="flex cursor-pointer select-none items-center gap-2"
                >
                  <UniFiCheckbox
                    checked={rename.caseSensitive}
                    onChange={(v) => onPatch({ caseSensitive: v })}
                    ariaLabel={tr("区分大小写")}
                  />
                  <span>{tr("区分大小写")}</span>
                </div>
              </div>
            </div>
          )}

          {rename.mode === "affix" && (
            <div className="grid gap-2.5 sm:grid-cols-2">
              <label className="space-y-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                <span>{tr("统一前缀")}</span>
                <input
                  type="text"
                  value={rename.prefixText}
                  onChange={(e) => onPatch({ prefixText: e.target.value, manualOverrides: {} })}
                  placeholder={tr("例如：2026-12_")}
                  className="u5-input"
                />
              </label>
              <label className="space-y-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                <span>{tr("统一后缀")}</span>
                <input
                  type="text"
                  value={rename.suffixText}
                  onChange={(e) => onPatch({ suffixText: e.target.value, manualOverrides: {} })}
                  placeholder={tr("例如：_精修")}
                  className="u5-input"
                />
              </label>
            </div>
          )}

          {rename.mode === "sequence" && (
            <div className="grid gap-2.5 sm:grid-cols-3">
              <label className="space-y-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)] sm:col-span-1">
                <span>{tr("基础名称")}</span>
                <input
                  type="text"
                  value={rename.seqBase}
                  onChange={(e) => onPatch({ seqBase: e.target.value, manualOverrides: {} })}
                  placeholder={tr("例如：旅行_")}
                  className="u5-input"
                />
              </label>
              <label className="space-y-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                <span>{tr("起始编号")}</span>
                <input
                  type="number"
                  min={0}
                  value={rename.seqStart}
                  onChange={(e) => onPatch({ seqStart: Number(e.target.value) || 0, manualOverrides: {} })}
                  className="u5-input u5-mono"
                />
              </label>
              <div className="space-y-1 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                <span>{tr("编号位数")}</span>
                <UniFiSelect
                  value={String(rename.seqPad)}
                  onChange={(v) => onPatch({ seqPad: Number(v), manualOverrides: {} })}
                  ariaLabel={tr("编号位数")}
                  className="w-full"
                  options={[
                    { value: "1", label: tr("1 位（1, 2, 3）") },
                    { value: "2", label: tr("2 位（01, 02, 03）") },
                    { value: "3", label: tr("3 位（001, 002, 003）") },
                    { value: "4", label: tr("4 位（0001, 0002）") },
                  ]}
                />
              </div>
            </div>
          )}
        </div>

        <div className="flex-1 divide-y divide-[var(--u5-hairline)] overflow-auto px-4 py-1">
          {renamePlan.map((row, idx) => (
            <div key={row.from} className="flex flex-col gap-1.5 py-2.5 sm:flex-row sm:items-center sm:gap-3">
              <div className="flex min-w-0 flex-1 items-center gap-2 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
                {renderEntryIcon(row.entry)}
                <span className="truncate font-code">{row.from}</span>
              </div>
              <ArrowRight size={13} className="hidden shrink-0 text-[var(--u5-ink-3)] sm:block" />
              <div className="min-w-0 flex-1">
                <input
                  ref={renamePlan.length === 1 && idx === 0 ? singleRenameInputRef : undefined}
                  type="text"
                  value={rename.manualOverrides[row.from] ?? row.to}
                  onChange={(e) =>
                    onPatch({ manualOverrides: { ...rename.manualOverrides, [row.from]: e.target.value } })
                  }
                  onKeyDown={(e) => {
                    if (e.key === "Enter" && !e.nativeEvent.isComposing && renamePlan.length === 1) {
                      e.preventDefault();
                      onSubmit();
                    }
                  }}
                  className={`u5-input font-code ${
                    row.issue
                      ? "bg-[var(--u5-bad-soft)] text-[var(--u5-bad)] border-[var(--u5-bad)]"
                      : row.changed
                        ? "bg-[var(--u5-selected)]/60 text-[var(--u5-blue)] border-[var(--u5-blue)]/40"
                        : "bg-[var(--u5-subtle)] text-[var(--u5-ink-3)]"
                  }`}
                />
                {row.issue && <div className="mt-0.5 text-[length:var(--u5-fs-xs)] text-[var(--u5-bad)]">{row.issue}</div>}
              </div>
            </div>
          ))}
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2.5 px-4 py-3 ui-hairline-t">
          <div className="text-[length:var(--u5-fs-sm)]">
            {rename.error ? (
              <span className="font-medium text-[var(--u5-bad)]">{rename.error}</span>
            ) : issueCount > 0 ? (
              <span className="font-medium text-[var(--u5-bad)]">{tr("存在 {0} 处冲突或非法名称，请先调整", issueCount)}</span>
            ) : (
              <span className="text-[var(--u5-ink-2)]">
                {tr("将重命名")}{" "}<strong className="u5-mono text-[var(--u5-ink)]">{changedCount}</strong>{" "}{tr("/ {0} 项", renamePlan.length)}
              </span>
            )}
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              disabled={rename.renaming}
              onClick={() => onPatch({ open: false })}
              className="u5-btn u5-btn-secondary"
            >
              {tr("取消")}
            </button>
            <button
              type="button"
              disabled={rename.renaming || changedCount === 0 || issueCount > 0}
              onClick={onSubmit}
              className="u5-btn u5-btn-primary"
            >
              {rename.renaming ? tr("正在重命名…") : tr("确认重命名 ({0})", changedCount)}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}

interface DriveContextMenuProps {
  contextMenu: ContextMenuState | null;
  activeRoot: string;
  activeRootObj: LiveDriveFileRoot | undefined;
  breadcrumbs: Array<{ name: string; path: string }>;
  writable: boolean;
  selectableCount: number;
  allVisibleSelected: boolean;
  showHidden: boolean;
  hiddenCount: number;
  selectedNames: string[];
  selectedSet: Set<string>;
  onClose: () => void;
  onOpenEntry: (entry: LiveDriveFileEntry) => void;
  onOpenPreview: (entry: LiveDriveFileEntry) => void;
  onOpenBatchRename: (onlyEntry?: LiveDriveFileEntry) => void;
  onSetAction: (action: DriveAction) => void;
  onCopyFullPath: (entry: LiveDriveFileEntry) => void;
  onToggleSelectName: (name: string) => void;
  onToggleSelectAll: () => void;
  onClearSelection: () => void;
  onTriggerUpload: () => void;
  onRefresh: () => void;
  onToggleShowHidden: () => void;
}

function ContextMenuMultiItems(p: DriveContextMenuProps) {
  return (
    <>
      <div className="px-2.5 py-1.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{tr("已选 {0} 项", p.selectedNames.length)}</div>
      {p.writable && (
        <>
          <button
            type="button"
            onClick={() => p.onOpenBatchRename()}
            className="flex w-full items-center justify-between rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-selected)] hover:text-[var(--u5-blue)]"
          >
            <span className="flex items-center gap-2"><Pencil size={13} />{" "}{tr("批量重命名 ({0})", p.selectedNames.length)}</span>
            <span className="font-code text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">F2</span>
          </button>
          <button
            type="button"
            onClick={() => {
              p.onClose();
              p.onSetAction({ kind: "move", names: p.selectedNames });
            }}
            className="flex w-full items-center gap-2 rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-selected)] hover:text-[var(--u5-blue)]"
          >
            <FolderInput size={13} />{" "}{tr("移动 {0} 项到…", p.selectedNames.length)}
          </button>
          <div className="my-1 border-t border-[var(--u5-hairline)]" />
          <button
            type="button"
            onClick={() => {
              p.onClose();
              p.onSetAction({ kind: "delete", names: p.selectedNames });
            }}
            className="flex w-full items-center justify-between rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-bad)] hover:bg-[var(--u5-bad-soft)]"
          >
            <span className="flex items-center gap-2"><Trash2 size={13} />{" "}{tr("永久删除 ({0})", p.selectedNames.length)}</span>
            <span className="font-code text-[length:var(--u5-fs-xs)] opacity-70">Del</span>
          </button>
          <div className="my-1 border-t border-[var(--u5-hairline)]" />
        </>
      )}
      <button
        type="button"
        onClick={() => {
          p.onClearSelection();
          p.onClose();
        }}
        className="flex w-full items-center justify-between rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)]"
      >
        <span>{tr("取消全选")}</span>
        <span className="font-code text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">Esc</span>
      </button>
    </>
  );
}

function ContextMenuSingleItem(p: DriveContextMenuProps & { item: LiveDriveFileEntry }) {
  const { item } = p;
  const checked = p.selectedSet.has(item.name);
  const canMutate = p.writable && !item.protected;
  return (
    <>
      <div className="truncate px-2.5 py-1.5 text-[length:var(--u5-fs-xs)] font-medium text-[var(--u5-ink-3)]">{item.name}</div>
      {item.isDir ? (
        <button
          type="button"
          onClick={() => p.onOpenEntry(item)}
          className="flex w-full items-center justify-between rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-selected)] hover:text-[var(--u5-blue)]"
        >
          <span className="flex items-center gap-2"><FolderOpen size={13} />{" "}{tr("打开文件夹")}</span>
          <span className="font-code text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">Enter</span>
        </button>
      ) : (
        <>
          {item.previewable && (
            <button
              type="button"
              onClick={() => p.onOpenPreview(item)}
              className="flex w-full items-center justify-between rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-selected)] hover:text-[var(--u5-blue)]"
            >
              <span className="flex items-center gap-2"><Eye size={13} />{" "}{tr("预览 / 播放")}</span>
              <span className="font-code text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">Space</span>
            </button>
          )}
          <a
            href={getDriveFileRawUrl(p.activeRoot, item.path, true)}
            download={item.name}
            onClick={p.onClose}
            className="flex w-full items-center gap-2 rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-selected)] hover:text-[var(--u5-blue)]"
          >
            <Download size={13} />{" "}{tr("下载文件")}
          </a>
        </>
      )}
      <div className="my-1 border-t border-[var(--u5-hairline)]" />
      {canMutate && (
        <>
          <button
            type="button"
            onClick={() => p.onOpenBatchRename(item)}
            className="flex w-full items-center justify-between rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-selected)] hover:text-[var(--u5-blue)]"
          >
            <span className="flex items-center gap-2"><Pencil size={13} />{" "}{tr("重命名")}</span>
            <span className="font-code text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">F2</span>
          </button>
          <button
            type="button"
            onClick={() => {
              p.onClose();
              p.onSetAction({ kind: "move", names: [item.name] });
            }}
            className="flex w-full items-center gap-2 rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-selected)] hover:text-[var(--u5-blue)]"
          >
            <FolderInput size={13} />{" "}{tr("移动到…")}
          </button>
        </>
      )}
      <button
        type="button"
        onClick={() => p.onCopyFullPath(item)}
        className="flex w-full items-center gap-2 rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-selected)] hover:text-[var(--u5-blue)]"
      >
        <Copy size={13} />{" "}{tr("复制完整路径")}
      </button>
      {canMutate && (
        <>
          <button
            type="button"
            onClick={() => {
              p.onToggleSelectName(item.name);
              p.onClose();
            }}
            className="flex w-full items-center gap-2 rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)]"
          >
            {checked ? <Square size={13} /> : <CheckSquare size={13} />}
            <span>{checked ? tr("取消选中") : tr("选中此项")}</span>
          </button>
          <div className="my-1 border-t border-[var(--u5-hairline)]" />
          <button
            type="button"
            onClick={() => {
              p.onClose();
              p.onSetAction({ kind: "delete", names: [item.name] });
            }}
            className="flex w-full items-center justify-between rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-bad)] hover:bg-[var(--u5-bad-soft)]"
          >
            <span className="flex items-center gap-2"><Trash2 size={13} />{" "}{tr("永久删除")}</span>
            <span className="font-code text-[length:var(--u5-fs-xs)] opacity-70">Del</span>
          </button>
        </>
      )}
    </>
  );
}

function ContextMenuEmptyItems(p: DriveContextMenuProps) {
  return (
    <>
      <div className="flex items-center justify-between gap-2 border-b border-[var(--u5-hairline)] px-2.5 pb-1 md:hidden">
        <span className="min-w-0 truncate font-medium">
          {p.breadcrumbs.at(-1)?.name ?? p.activeRootObj?.label ?? p.activeRoot}
        </span>
        <div className="flex shrink-0 items-center">
          <button
            type="button"
            aria-label={tr("后退")}
            className="inline-flex w-10 items-center justify-center"
            onClick={() => {
              p.onClose();
              window.history.back();
            }}
          >
            <ArrowLeft size={15} />
          </button>
          <button
            type="button"
            aria-label={tr("前进")}
            className="inline-flex w-10 items-center justify-center"
            onClick={() => {
              p.onClose();
              window.history.forward();
            }}
          >
            <ArrowRight size={15} />
          </button>
        </div>
      </div>
      {p.writable && (
        <>
          {p.selectableCount > 0 && (
            <button
              type="button"
              onClick={() => p.onOpenBatchRename()}
              className="flex w-full items-center gap-2 px-2.5 py-1.5 text-left md:hidden"
            >
              <Pencil size={13} />
              {tr("批量重命名")}
            </button>
          )}
          <button
            type="button"
            onClick={() => {
              p.onClose();
              p.onSetAction({ kind: "mkdir", names: [] });
            }}
            className="flex w-full items-center justify-between rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-selected)] hover:text-[var(--u5-blue)]"
          >
            <span className="flex items-center gap-2"><FolderPlus size={13} />{" "}{tr("新建文件夹")}</span>
            <span className="font-code text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">⌘⇧N</span>
          </button>
          <button
            type="button"
            onClick={() => {
              p.onClose();
              p.onTriggerUpload();
            }}
            className="flex w-full items-center gap-2 rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-selected)] hover:text-[var(--u5-blue)]"
          >
            <Upload size={13.5} variant="fill" />{" "}{tr("上传文件")}
          </button>
          <div className="my-1 border-t border-[var(--u5-hairline)]" />
        </>
      )}
      <button
        type="button"
        onClick={() => {
          p.onClose();
          p.onRefresh();
        }}
        className="flex w-full items-center justify-between rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"
      >
        <span className="flex items-center gap-2"><RefreshCw size={13} />{" "}{tr("刷新目录")}</span>
        <span className="font-code text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">R</span>
      </button>
      {p.writable && p.selectableCount > 0 && (
        <button
          type="button"
          onClick={() => {
            p.onToggleSelectAll();
            p.onClose();
          }}
          className="flex w-full items-center justify-between rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink)] hover:bg-[var(--u5-hover)]"
        >
          <span className="flex items-center gap-2">
            <CheckSquare size={13} /> {p.allVisibleSelected ? tr("取消全选") : tr("全选当前列表")}
          </span>
          <span className="font-code text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">⌘A</span>
        </button>
      )}
      <button
        type="button"
        onClick={() => {
          p.onToggleShowHidden();
          p.onClose();
        }}
        className="flex w-full items-center gap-2 rounded-[var(--u5-r-sm)] px-2.5 py-1.5 text-left text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)]"
      >
        {p.showHidden ? <EyeOff size={13} /> : <Eye size={13} />}
        <span>{p.showHidden ? tr("隐藏系统文件") : tr("显示隐藏文件 ({0})", p.hiddenCount)}</span>
      </button>
    </>
  );
}

export function DriveContextMenu(props: DriveContextMenuProps) {
  const { contextMenu } = props;
  if (!contextMenu) return null;
  const item = contextMenu.entry;
  const multiSelected = item ? props.selectedSet.has(item.name) && props.selectedNames.length > 1 : false;

  return (
    <>
      <button
        type="button"
        aria-label={tr("关闭文件菜单")}
        className="u5-modal-backdrop !z-[59] md:!hidden"
        onClick={props.onClose}
      />
      <div
        role="menu"
        style={{ left: contextMenu.x, top: contextMenu.y }}
        className="fixed z-[60] w-[228px] overflow-y-auto max-md:inset-x-3! max-md:top-auto! max-md:bottom-[calc(16px+env(safe-area-inset-bottom))] max-md:max-h-[80dvh] max-md:w-auto max-md:[&_button]:min-h-11 max-md:[&_a]:min-h-11 max-md:[&_.font-code]:hidden rounded-[var(--u5-r-modal)] border border-[var(--u5-hairline)] bg-[var(--u5-surface)]/95 p-1.5 text-[length:var(--u5-fs-base)] shadow-[var(--u5-shadow-modal)] backdrop-blur-md"
        onClick={(e) => e.stopPropagation()}
        onContextMenu={(e) => e.preventDefault()}
      >
        {item ? (
          multiSelected ? (
            <ContextMenuMultiItems {...props} />
          ) : (
            <ContextMenuSingleItem {...props} item={item} />
          )
        ) : (
          <ContextMenuEmptyItems {...props} />
        )}
      </div>
    </>
  );
}
