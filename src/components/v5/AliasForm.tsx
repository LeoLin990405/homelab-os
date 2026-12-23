import { tr } from "../../i18n/index.ts";
import { useDeferPageUpdate, keepPageFor } from "../../engine/pageUpdate.ts";
import { useRef, useState } from "react";

export function AliasForm({ initial, save, close }: {
  initial: string;
  save: (alias: string) => Promise<boolean>;
  close: () => void;
}) {
  const [draft, setDraft] = useState(initial);
  useDeferPageUpdate(true);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const saving = useRef(false);
  const form = useRef<HTMLFormElement>(null);
  return (
    <form ref={form} className="flex w-full min-w-0 flex-wrap items-center justify-end gap-2"
      onKeyDown={(e) => {
        if (e.key === "Escape" && !e.nativeEvent.isComposing) {
          e.stopPropagation();
          if (!saving.current) close();
        }
      }}
      onSubmit={async (e) => {
        e.preventDefault();
        if (saving.current) return;
        saving.current = true;
        setBusy(true);
        setFailed(false);
        try {
          const ok = await keepPageFor(save(draft.trim()));
          if (!form.current) return;
          if (ok) close();
          else setFailed(true);
        } catch (err) {
          console.warn("[AliasForm]", err);
          setFailed(true);
        } finally {
          saving.current = false;
          setBusy(false);
        }
      }}>
      <input aria-label={tr("设备别名")} autoFocus maxLength={64} value={draft} disabled={busy}
        onChange={(e) => setDraft(e.target.value)}
        className="u5-input md:w-60 md:flex-1" />
      <button type="button" disabled={busy} onClick={close} className="u5-btn u5-btn-secondary">{tr("取消")}</button>
      <button type="submit" disabled={busy} className="u5-btn u5-btn-primary">{busy ? tr("保存中…") : tr("保存")}</button>
      {failed && <span role="alert" className="w-full text-[length:var(--u5-fs-sm)] text-[var(--u5-bad)]">{tr("保存失败，修改已保留，请重试")}</span>}
    </form>
  );
}
