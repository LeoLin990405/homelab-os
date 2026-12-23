import { tr } from "../../i18n/index.ts";
import type { LiveDriveFileEntry, LiveDriveFileRoot } from "../../engine/liveAdapter";
import type { DriveAction } from "../../components/DriveActionDialog";
import { fmtBytes } from "../../lib/format";

export type ContextMenuState = {
  x: number;
  y: number;
  entry: LiveDriveFileEntry | null;
};

export type DriveHistoryState = {
  root?: string;
  path?: string;
  preview?: string | null;
};

export type DriveBanner = {
  tone: "ok" | "err";
  text: string;
};

export type DriveSortCol = "name" | "size" | "time";
export type DriveSortDir = "asc" | "desc";
export type DriveRenameMode = "replace" | "affix" | "sequence";

export interface DriveNavState {
  roots: LiveDriveFileRoot[];
  rootsLoaded: boolean;
  activeRoot: string;
  currentPath: string;
  entries: LiveDriveFileEntry[];
  hiddenCount: number;
  showHidden: boolean;
  loading: boolean;
  refreshing: boolean;
  error: string | null;
  readOnly: boolean;
}

export interface DriveUiState {
  search: string;
  sortBy: DriveSortCol;
  sortDir: DriveSortDir;
  mobilePathOpen: boolean;
  banner: DriveBanner | null;
  action: DriveAction | null;
  dragging: boolean;
  shortcutsOpen: boolean;
}

export interface DriveSelectionState {
  selectedNames: string[];
  focusedName: string | null;
  contextMenu: ContextMenuState | null;
}

export interface DriveRenameState {
  open: boolean;
  mode: DriveRenameMode;
  findText: string;
  replaceText: string;
  caseSensitive: boolean;
  keepExt: boolean;
  prefixText: string;
  suffixText: string;
  seqBase: string;
  seqStart: number;
  seqPad: number;
  manualOverrides: Record<string, string>;
  renaming: boolean;
  error: string | null;
}

export interface DrivePreviewState {
  entry: LiveDriveFileEntry | null;
  textContent: string | null;
  textLoading: boolean;
  textTruncated: boolean;
  textError: string | null;
}

export interface DriveRenamePlanRow {
  entry: LiveDriveFileEntry;
  from: string;
  to: string;
  changed: boolean;
  issue: string | null;
}

export const INITIAL_RENAME_STATE: DriveRenameState = {
  open: false,
  mode: "replace",
  findText: "",
  replaceText: "",
  caseSensitive: false,
  keepExt: true,
  prefixText: "",
  suffixText: "",
  seqBase: tr("文件_"),
  seqStart: 1,
  seqPad: 3,
  manualOverrides: {},
  renaming: false,
  error: null,
};

export const INITIAL_PREVIEW_STATE: DrivePreviewState = {
  entry: null,
  textContent: null,
  textLoading: false,
  textTruncated: false,
  textError: null,
};

export function formatFileSize(bytes: number | undefined | null): string {
  return fmtBytes(bytes);
}

export function splitNameAndExt(name: string, isDir: boolean): { base: string; dotExt: string } {
  if (isDir) return { base: name, dotExt: "" };
  const idx = name.lastIndexOf(".");
  if (idx <= 0) return { base: name, dotExt: "" };
  return { base: name.slice(0, idx), dotExt: name.slice(idx) };
}

export function readHistoryDriveState(): DriveHistoryState | null {
  if (typeof window === "undefined") return null;
  const st = window.history.state?.hlDrive;
  return st && typeof st === "object" ? (st as DriveHistoryState) : null;
}

export function computeRenamePlan(
  renameTargetEntries: LiveDriveFileEntry[],
  rename: DriveRenameState,
  allEntries: LiveDriveFileEntry[],
  caseInsensitiveFS: boolean,
): DriveRenamePlanRow[] {
  const norm = (s: string) => (caseInsensitiveFS ? s.toLowerCase() : s);
  const existingAll = new Map<string, string>();
  for (const e of allEntries) existingAll.set(norm(e.name), e.name);

  const rows = renameTargetEntries.map((entry, idx) => {
    let computed = entry.name;
    if (rename.manualOverrides[entry.name] !== undefined) {
      computed = rename.manualOverrides[entry.name];
    } else {
      const { base, dotExt } = splitNameAndExt(entry.name, entry.isDir);
      if (rename.mode === "replace") {
        if (rename.findText.length > 0) {
          const targetStr = rename.keepExt && !entry.isDir ? base : entry.name;
          let replaced: string;
          if (rename.caseSensitive) {
            replaced = targetStr.split(rename.findText).join(rename.replaceText);
          } else {
            const escaped = rename.findText.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
            replaced = targetStr.replace(new RegExp(escaped, "gi"), () => rename.replaceText);
          }
          computed = rename.keepExt && !entry.isDir ? `${replaced}${dotExt}` : replaced;
        }
      } else if (rename.mode === "affix") {
        computed = `${rename.prefixText}${base}${rename.suffixText}${dotExt}`;
      } else if (rename.mode === "sequence") {
        const num = String(Math.max(0, rename.seqStart) + idx).padStart(Math.max(1, rename.seqPad), "0");
        computed = `${rename.seqBase}${num}${dotExt}`;
      }
    }
    return {
      entry,
      from: entry.name,
      to: computed.trim(),
    };
  });

  const targetCounts = new Map<string, number>();
  const selectedFromKeys = new Set(rows.map((r) => norm(r.from)));
  for (const r of rows) {
    const k = norm(r.to);
    targetCounts.set(k, (targetCounts.get(k) ?? 0) + 1);
  }

  return rows.map((r) => {
    let issue: string | null = null;
    if (!r.to || r.to === "." || r.to === ".." || /[/\\]/.test(r.to)) {
      issue = tr("非法文件名");
    } else if (caseInsensitiveFS && (/[*:?"<>|]/.test(r.to) || r.to.endsWith("."))) {
      issue = tr("exFAT 不支持 * : ? \" < > | 或以 . 结尾");
    } else if ((targetCounts.get(norm(r.to)) ?? 0) > 1) {
      issue = tr("目标文件名重复");
    } else {
      const k = norm(r.to);
      if (existingAll.has(k) && !selectedFromKeys.has(k)) {
        issue = tr("与目录中已有文件重名");
      }
    }
    return {
      ...r,
      changed: r.from !== r.to,
      issue,
    };
  });
}
