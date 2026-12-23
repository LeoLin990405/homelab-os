import { tr } from "../i18n/index.ts";
import { useEffect, useRef, useState } from "react";
import {
  IconChevronLeft as ChevronLeft,
  IconChevronRight as ChevronRight,
  IconFolder as Folder,
  IconLoader as Loader2,
} from "./v5/KubaiIcons";
import { deleteDriveFiles, fetchDriveFileList, mkdirDriveFolder, moveDriveFiles, type LiveDriveFileListResponse } from "../engine/liveAdapter";
import { Button } from "./ui/Primitives";
import { CenteredModal } from "./v5/UniFiPrimitives";

export type DriveActionTarget = {
  root: string;
  path: string;
};

export type DriveAction =
  | { kind: "mkdir" | "move" | "delete"; names: string[]; root?: string; path?: string; actionId?: number }
  | { kind: "upload"; names: string[]; progress: number; root?: string; path?: string; actionId?: number };

export function DriveActionDialog({ action, root, label, path, hidden, writable = true, verifyTarget, onClose, onDone }: {
  action: DriveAction;
  root: string;
  label: string;
  path: string;
  hidden: boolean;
  writable?: boolean;
  verifyTarget?: (target: DriveActionTarget) => boolean;
  onClose: () => void;
  onDone: (message: string, error?: boolean, target?: DriveActionTarget, actionId?: number) => void;
}) {
  const targetRoot = action.root ?? root;
  const targetPath = action.path ?? path;
  const inputRef = useRef<HTMLInputElement>(null);
  const [name, setName] = useState("");
  const [dest, setDest] = useState(targetPath);
  const [list, setList] = useState<LiveDriveFileListResponse | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const { kind, names } = action;
  const title = {mkdir:tr("新建文件夹"), move:tr("移动到"), delete:tr("永久删除"), upload:tr("正在上传")}[kind];
  const locked = busy || kind === "upload";
  const valid = writable && (kind === "mkdir" ? !!name.trim() && !/[\\/]/.test(name) && ![".", ".."].includes(name.trim())
    : names.length > 0 && names.length <= 500 && (kind !== "move" || (dest !== targetPath && list?.ok && list.path === dest && !list.readOnly)));

  useEffect(() => {
    if (kind === "mkdir") inputRef.current?.focus();
  }, [kind]);

  useEffect(() => {
    if (kind !== "move") return;
    const ctl = new AbortController();
    setList(null);
    setError("");
    void fetchDriveFileList(targetRoot, dest, hidden, ctl.signal).then((res) => {
      if (!ctl.signal.aborted) setList(res);
    });
    return () => ctl.abort();
  }, [kind, targetRoot, dest, hidden]);

  const submit = async () => {
    if (locked || !valid) return;
    const frozenTarget: DriveActionTarget = { root: targetRoot, path: targetPath };
    if (!writable) {
      onDone(tr("当前目录已变为只读，已取消本次操作"), true, frozenTarget, action.actionId);
      return;
    }
    if (targetRoot !== root || targetPath !== path || (verifyTarget && !verifyTarget(frozenTarget))) {
      onDone(tr("当前目录已切换，已取消本次操作以防误操作"), true, frozenTarget, action.actionId);
      return;
    }
    setBusy(true);
    setError("");
    if (kind === "mkdir") {
      const trimmed = name.trim();
      const res = await mkdirDriveFolder(targetRoot, targetPath, trimmed);
      if (res.ok) return onDone(tr("已新建文件夹 {0}", trimmed), false, frozenTarget, action.actionId);
      if (verifyTarget && !verifyTarget(frozenTarget)) {
        return onDone(res.error || tr("创建失败"), true, frozenTarget, action.actionId);
      }
      setError(res.error || tr("创建失败"));
    } else if (kind === "move") {
      const res = await moveDriveFiles(targetRoot, targetPath, dest, names);
      if (res.ok) return onDone(tr("已移动 {0} 项至 {1}", res.moved, dest), false, frozenTarget, action.actionId);
      if (res.rolledBack === false) return onDone(tr("部分项目未能移回，请检查两个目录。{0}", res.error), true, frozenTarget, action.actionId);
      if (verifyTarget && !verifyTarget(frozenTarget)) {
        return onDone(res.error || tr("移动失败"), true, frozenTarget, action.actionId);
      }
      setError(res.error || tr("移动失败"));
    } else {
      const res = await deleteDriveFiles(targetRoot, targetPath, names);
      return onDone(
        res.ok ? tr("已删除 {0} 项", res.deleted) : tr("已确认删除 {0} 项。{1}", res.deleted, (res.error || tr("请检查剩余文件"))),
        !res.ok,
        frozenTarget,
        action.actionId,
      );
    }
    setBusy(false);
  };

  return <CenteredModal open onClose={onClose} dismissible={!locked} maxWidth={440} ariaLabelledBy="drive-action-title"
    cardClassName="p-5 text-[length:var(--u5-fs-base)] text-[var(--u5-ink)]">
    <h3 id="drive-action-title" className="text-[length:var(--u5-fs-lg)] font-semibold">{title}{names.length ? tr(" / {0} 项", names.length) : ""}</h3>
    <p className="mt-1 break-all text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{label} / {targetPath}</p>
    {kind === "mkdir" && <input ref={inputRef} value={name} onChange={e => setName(e.target.value)}
      onKeyDown={e => {if (e.key === "Enter" && !e.nativeEvent.isComposing) void submit();}}
      className="u5-input mt-4"
      aria-label={tr("文件夹名称")} placeholder={tr("文件夹名称")} disabled={locked}/>}
    {kind === "delete" && <p className="mt-4 font-medium text-[var(--u5-bad)]">{tr("文件夹内的所有内容也会删除。此操作无法撤销。")}</p>}
    {names.length > 0 && <ul className="mt-3 max-h-32 divide-y divide-[var(--u5-hairline)] overflow-y-auto rounded-[var(--u5-r-sm)] bg-[var(--u5-subtle)] px-3">
      {names.map((n,i) => <li key={i} className="break-all py-1.5">{n}</li>)}
    </ul>}
    {action.kind === "upload" && (
      <div className="mt-4 flex items-center gap-3">
        <div
          role="progressbar"
          aria-valuenow={action.progress}
          aria-valuemin={0}
          aria-valuemax={100}
          className="h-2 flex-1 overflow-hidden rounded-full bg-[var(--u5-subtle)]"
        >
          <div
            className="h-full rounded-full bg-[var(--u5-blue)] transition-[width] duration-150"
            style={{ width: `${Math.max(0, Math.min(100, action.progress))}%` }}
          />
        </div>
        <span className="w-10 text-right u5-mono text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)]">
          {action.progress}%
        </span>
      </div>
    )}
    {kind === "move" && <div className="mt-3">
      <button type="button" disabled={dest === "/" || locked} onClick={() => setDest(dest.slice(0,dest.lastIndexOf("/")) || "/")}
        className="flex min-h-10 w-full items-center gap-1 break-all py-2 text-left font-medium text-[var(--u5-blue)]">
        {dest !== "/" && <ChevronLeft size={16} className="shrink-0"/>}{tr("目标路径 {0}", dest)}
      </button>
      <div className="max-h-[30dvh] divide-y divide-[var(--u5-hairline)] overflow-y-auto">
        {!list ? tr("正在读取…") : !list.ok ? list.error : list.readOnly ? tr("此目录只读") : !list.entries.some(e=>e.isDir) ? tr("没有子文件夹")
          : list.entries.filter(e => e.isDir).sort((a,b) => a.name.localeCompare(b.name, "zh-CN", { numeric: true })).map(e => <button key={e.path} type="button" disabled={locked || e.protected || (dest === targetPath && names.includes(e.name))}
            onClick={() => setDest(e.path)} className="flex w-full items-center gap-2 py-2.5 text-left enabled:hover:text-[var(--u5-blue)] disabled:opacity-40">
            <Folder size={16}/><span className="min-w-0 flex-1 truncate">{e.name}</span><ChevronRight size={14}/>
          </button>)}
      </div>
    </div>}
    {(error || names.length > 500) && <p role="alert" className="mt-3 break-all text-[var(--u5-bad)]">{error || tr("一次最多操作 500 项")}</p>}
    {kind !== "upload" && <div className="mt-5 flex justify-end gap-2">
      <Button disabled={locked} onClick={onClose}>{tr("取消")}</Button>
      <Button disabled={locked || !valid} variant={kind === "delete" ? "danger-solid" : "primary"} onClick={() => void submit()}>
        {busy && <Loader2 size={13} className="animate-spin"/>}{kind === "move" ? tr("移到这里") : kind === "mkdir" ? tr("创建") : tr("确认永久删除")}
      </Button>
    </div>}
  </CenteredModal>;
}
