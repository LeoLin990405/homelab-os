import { useEffect, type MutableRefObject, type RefObject } from "react";
import type { LiveDriveFileEntry } from "../../engine/liveAdapter";
import type { DriveAction } from "../../components/DriveActionDialog";
import type { ContextMenuState } from "./driveTypes";

interface UseDriveKeyboardParams {
  action: DriveAction | null;
  renameOpen: boolean;
  renaming: boolean;
  setRenameOpen: (open: boolean) => void;
  submitBatchRename: () => Promise<void>;
  previewEntry: LiveDriveFileEntry | null;
  closePreview: () => void;
  previewableEntries: LiveDriveFileEntry[];
  activePreviewIdx: number;
  openPreview: (entry: LiveDriveFileEntry) => void;
  contextMenu: ContextMenuState | null;
  setContextMenu: (menu: ContextMenuState | null) => void;
  search: string;
  setSearch: (q: string) => void;
  searchInputRef: RefObject<HTMLInputElement | null>;
  filteredEntries: LiveDriveFileEntry[];
  writable: boolean;
  selectable: LiveDriveFileEntry[];
  goParent: () => void;
  selectedNames: string[];
  setSelectedNames: (names: string[]) => void;
  focusedName: string | null;
  setFocusedName: (name: string | null) => void;
  anchorNameRef: MutableRefObject<string | null>;
  rowRefs: MutableRefObject<Record<string, HTMLElement | null>>;
  setAction: (action: DriveAction | null) => void;
  openBatchRename: (onlyEntry?: LiveDriveFileEntry) => void;
  toggleSelectName: (name: string, shiftKey?: boolean) => void;
  openEntry: (entry: LiveDriveFileEntry) => void;
  refreshDir: () => void;
  shortcutsOpen: boolean;
  toggleShortcuts: () => void;
  closeShortcuts: () => void;
}

export function useDriveKeyboard(p: UseDriveKeyboardParams) {
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      if (p.action) return;

      if (p.renameOpen) {
        if (e.key === "Escape" && !p.renaming) {
          e.preventDefault();
          p.setRenameOpen(false);
        } else if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
          e.preventDefault();
          void p.submitBatchRename();
        }
        return;
      }

      if (p.previewEntry) {
        if (e.key === "Escape") {
          e.preventDefault();
          p.closePreview();
          return;
        }
        const tag = (document.activeElement?.tagName || "").toUpperCase();
        if (e.key === " " && !["VIDEO", "AUDIO", "BUTTON", "A"].includes(tag)) {
          e.preventDefault();
          p.closePreview();
          return;
        }
        if ((e.key === "ArrowLeft" || e.key === "ArrowRight") && p.previewableEntries.length > 1 && p.activePreviewIdx >= 0) {
          if (tag === "VIDEO" || tag === "AUDIO") return;
          e.preventDefault();
          const delta = e.key === "ArrowLeft" ? -1 : 1;
          const nextIdx = (p.activePreviewIdx + delta + p.previewableEntries.length) % p.previewableEntries.length;
          p.openPreview(p.previewableEntries[nextIdx]);
        }
        return;
      }

      if (p.contextMenu && e.key === "Escape") {
        e.preventDefault();
        p.setContextMenu(null);
        return;
      }

      const activeEl = document.activeElement as HTMLElement | null;
      const isTyping =
        activeEl &&
        (activeEl.tagName === "INPUT" ||
          activeEl.tagName === "TEXTAREA" ||
          activeEl.tagName === "SELECT" ||
          activeEl.isContentEditable);

      if (isTyping) {
        if (activeEl === p.searchInputRef.current) {
          if (e.key === "Escape") {
            e.preventDefault();
            if (p.search) {
              p.setSearch("");
              p.setSelectedNames([]);
            }
            activeEl.blur();
          } else if (e.key === "ArrowDown" && p.filteredEntries.length > 0) {
            e.preventDefault();
            activeEl.blur();
            p.setFocusedName(p.filteredEntries[0].name);
          }
        }
        return;
      }

      const mod = e.metaKey || e.ctrlKey;

      if ((mod && e.key.toLowerCase() === "f") || (!mod && !e.altKey && e.key === "/")) {
        e.preventDefault();
        p.searchInputRef.current?.focus();
        p.searchInputRef.current?.select();
        return;
      }

      if (mod && e.key.toLowerCase() === "a") {
        if (!p.writable || p.selectable.length === 0) return;
        e.preventDefault();
        p.setSelectedNames(p.selectable.map((item) => item.name));
        return;
      }

      if (mod && e.shiftKey && e.key.toLowerCase() === "n") {
        if (!p.writable) return;
        e.preventDefault();
        p.setAction({ kind: "mkdir", names: [] });
        return;
      }

      if ((e.metaKey && e.key === "[") || (e.altKey && e.key === "ArrowLeft")) {
        e.preventDefault();
        window.history.back();
        return;
      }
      if ((e.metaKey && e.key === "]") || (e.altKey && e.key === "ArrowRight")) {
        e.preventDefault();
        window.history.forward();
        return;
      }

      if (
        (!mod && !e.altKey && !e.shiftKey && e.key === "Backspace") ||
        ((e.metaKey || e.altKey) && e.key === "ArrowUp")
      ) {
        e.preventDefault();
        p.goParent();
        return;
      }

      if (e.key === "Delete" || (e.metaKey && e.key === "Backspace")) {
        if (!p.writable) return;
        const targets =
          p.selectedNames.length > 0
            ? p.selectedNames
            : p.focusedName && !p.filteredEntries.find((x) => x.name === p.focusedName)?.protected
              ? [p.focusedName]
              : [];
        if (targets.length > 0) {
          e.preventDefault();
          p.setAction({ kind: "delete", names: targets });
        }
        return;
      }

      if (e.key === "F2") {
        if (!p.writable) return;
        e.preventDefault();
        if (p.selectedNames.length > 0) {
          p.openBatchRename();
        } else if (p.focusedName) {
          const item = p.filteredEntries.find((x) => x.name === p.focusedName);
          if (item && !item.protected) p.openBatchRename(item);
        }
        return;
      }

      if (!mod && !e.altKey && (e.key === "ArrowDown" || e.key === "ArrowUp")) {
        if (p.filteredEntries.length === 0) return;
        e.preventDefault();
        const curIdx = p.focusedName ? p.filteredEntries.findIndex((x) => x.name === p.focusedName) : -1;
        const nextIdx =
          e.key === "ArrowDown"
            ? curIdx < 0
              ? 0
              : Math.min(p.filteredEntries.length - 1, curIdx + 1)
            : curIdx < 0
              ? p.filteredEntries.length - 1
              : Math.max(0, curIdx - 1);
        const nextEntry = p.filteredEntries[nextIdx];
        if (!nextEntry) return;
        p.setFocusedName(nextEntry.name);
        if (e.shiftKey && p.writable && !nextEntry.protected) {
          if (!p.anchorNameRef.current) p.anchorNameRef.current = p.focusedName || nextEntry.name;
          p.toggleSelectName(nextEntry.name, true);
        }
        p.rowRefs.current[nextEntry.path]?.scrollIntoView({ block: "nearest" });
        return;
      }

      if ((e.key === "Enter" && !mod && !e.altKey) || (e.metaKey && e.key === "ArrowDown")) {
        const target = p.focusedName ? p.filteredEntries.find((x) => x.name === p.focusedName) : null;
        if (target) {
          e.preventDefault();
          p.openEntry(target);
        }
        return;
      }

      if (e.key === " " && !mod && !e.altKey && !e.shiftKey) {
        const target = p.focusedName ? p.filteredEntries.find((x) => x.name === p.focusedName) : null;
        if (target && !target.isDir && target.previewable) {
          e.preventDefault();
          p.openPreview(target);
        }
        return;
      }

      if (!mod && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "r") {
        e.preventDefault();
        p.refreshDir();
        return;
      }

      if (!mod && !e.altKey && e.key === "?") {
        e.preventDefault();
        p.toggleShortcuts();
        return;
      }

      if (e.key === "Escape") {
        if (p.shortcutsOpen) {
          p.closeShortcuts();
        } else if (p.selectedNames.length > 0) {
          p.setSelectedNames([]);
        } else if (p.search) {
          p.setSearch("");
        } else if (p.focusedName) {
          p.setFocusedName(null);
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [p]);
}
