import { currentLang, tr, trServer } from "../../i18n/index.ts";
import { useDeferPageUpdate } from "../../engine/pageUpdate.ts";
import { useCallback, useEffect, useRef, useState, type FormEvent } from "react";
import { Button, ToggleSwitch } from "../ui/Primitives";
import { httpGet, httpRaw } from "../../lib/http";
import { pollVisible } from "../../engine/visiblePolling";

const events = {
  wan: tr("WAN 断线与恢复"), address: tr("公网地址变化"), device: tr("未确认设备接入"),
  temperature: tr("磁盘温度"), rollback: tr("配置自动回滚"), collection: tr("采集连续失败"),
};
type Kind = keyof typeof events;
type Status = {
  enabled: boolean; events: Record<Kind, boolean>;
  webhookConfigured: boolean; telegramConfigured: boolean; configUnavailable: boolean;
  last: { at: string; event: string; channels: Record<string, string> } | null;
  dropped: number;
};
const fieldClass = "u5-input";

export function NotifyPanel() {
  const [status, setStatus] = useState<Status>();
  const [enabled, setEnabled] = useState<boolean>();
  const [edited, setEdited] = useState<Partial<Record<Kind, boolean>>>({});
  const [creds, setCreds] = useState({ webhook: "", token: "", chat: "" });
  const [busy, setBusy] = useState(false);
  const [feedback, setFeedback] = useState("");
  const [error, setError] = useState("");
  const readVersion = useRef(0);
  const pollAbort = useRef<AbortController | null>(null);
  const refresh = useCallback(async () => {
    pollAbort.current?.abort();
    const ctrl = new AbortController();
    pollAbort.current = ctrl;
    const version = ++readVersion.current;
    try {
      const data = await httpGet<Status>("/api/v1/notify", { signal: ctrl.signal, cache: "no-store" });
      if (version === readVersion.current && !ctrl.signal.aborted) { setStatus(data); setError(""); }
    } catch (err) {
      if (!ctrl.signal.aborted && version === readVersion.current) {
        console.warn("[NotifyPanel]", err);
        setError(tr("通知状态读取失败"));
      }
    }
  }, []);
  useEffect(() => {
    return pollVisible(refresh, () => pollAbort.current?.abort(), 30_000, true);
  }, [refresh]);

  async function submit(test: boolean) {
    setBusy(true); setFeedback("");
    try {
      const res = await httpRaw(test ? "/api/v1/notify/test" : "/api/v1/notify", {
        method: "POST",
        body: test ? undefined : { enabled, events: edited, webhook: creds.webhook, token: creds.token, chat: creds.chat, lang: currentLang() },
      });
      if (!res.ok) throw new Error((await res.text()).trim() || tr("操作失败"));
      if (test) setFeedback(tr("测试通知已加入队列"));
      else {
        const data: Status = await res.json();
        ++readVersion.current;
        setStatus(data); setEnabled(undefined); setEdited({}); setCreds({ webhook: "", token: "", chat: "" }); setFeedback(tr("已保存"));
      }
    } catch (e) { setFeedback(e instanceof Error ? e.message : tr("操作失败")); }
    finally { setBusy(false); }
  }
  const onSubmit = (e: FormEvent) => { e.preventDefault(); void submit(false); };
  const on = enabled ?? status?.enabled ?? false;
  const dirty = enabled !== undefined || Object.keys(edited).length > 0 || !!creds.webhook || !!creds.token || !!creds.chat;
  useDeferPageUpdate(busy || dirty);
  const configured = !!status && (status.webhookConfigured || status.telegramConfigured);
  const blocked = busy || !!status?.configUnavailable;
  return (
    <section className="ui-panel overflow-hidden">
      <div className="flex min-h-[52px] items-center justify-between gap-2 px-4 py-2 ui-hairline-b">
        <h2 className="text-[length:var(--u5-fs-md)] font-semibold text-[var(--u5-ink)]">{tr("事件通知")}</h2>
        {status && <ToggleSwitch checked={on} ariaLabel={tr("启用通知")} onChange={() => { if (!blocked) setEnabled(!on); }} />}
      </div>
      {error && <p role="alert" className="control-error mx-4 mt-3">{error}</p>}
      {!status && !error && <p role="status" className="px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{tr("读取中")}</p>}
      {status?.configUnavailable && <p role="alert" className="control-error mx-4 mt-3">{tr("通知配置不可读")}</p>}
      {status && <form onSubmit={onSubmit}>
        <fieldset disabled={blocked} className="min-w-0">
          {on && <>
            <div className="divide-y divide-[var(--u5-hairline)]">
              {(Object.entries(events) as [Kind, string][]).map(([key, label]) => {
                const checked = edited[key] ?? status.events[key];
                return (
                  <div key={key} className="flex min-h-11 items-center justify-between gap-2 px-4 py-1.5">
                    <span className="text-[length:var(--u5-fs-base)] text-[var(--u5-ink)]">{label}</span>
                    <ToggleSwitch checked={checked} ariaLabel={label} onChange={() => { if (!blocked) setEdited({ ...edited, [key]: !checked }); }} />
                  </div>
                );
              })}
            </div>
            <div className="grid gap-2.5 px-4 py-3 ui-hairline-t">
              <input className={fieldClass} type="password" autoComplete="new-password" aria-label={tr("Webhook 地址")} value={creds.webhook}
                placeholder={status.webhookConfigured ? tr("Webhook 已配置") : tr("Webhook 地址")} onChange={e => setCreds((prev) => ({ ...prev, webhook: e.target.value }))} />
              <div className="grid gap-2.5 sm:grid-cols-2">
                <input className={fieldClass} type="password" autoComplete="new-password" aria-label={tr("Telegram Bot 令牌")} value={creds.token}
                  placeholder={status.telegramConfigured ? tr("Telegram 令牌已配置") : tr("Telegram Bot 令牌")} onChange={e => setCreds((prev) => ({ ...prev, token: e.target.value }))} />
                <input className={fieldClass} type="password" autoComplete="new-password" aria-label={tr("Telegram 会话 ID")} value={creds.chat}
                  placeholder={status.telegramConfigured ? tr("会话 ID 已配置") : tr("Telegram 会话 ID")} onChange={e => setCreds((prev) => ({ ...prev, chat: e.target.value }))} />
              </div>
            </div>
          </>}
          {(dirty || (on && configured)) && (
            <div className="flex flex-wrap items-center justify-end gap-2 px-4 py-3 ui-hairline-t">
              {feedback && <span role="status" className="mr-auto min-w-0 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{feedback}</span>}
              {on && configured && !dirty && <Button className="control-action" variant="secondary" onClick={() => void submit(true)}>{tr("测试通知")}</Button>}
              {dirty && <Button className="control-action" variant="primary" type="submit">{tr("保存")}</Button>}
            </div>
          )}
        </fieldset>
      </form>}
      {status?.last && (
        <p className="px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-2)] ui-hairline-t">
          {tr("上次 {0}", (events as Record<string, string>)[status.last.event] ?? trServer(status.last.event))}
          <time className="ml-2 u5-mono">{new Date(status.last.at).toLocaleString("zh-CN", { month: "numeric", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false })}</time>
          {Object.entries(status.last.channels).map(([k, v]) => <span key={k} className="ml-2">{k === "telegram" ? "Telegram" : "Webhook"} {trServer(v)}</span>)}
          {status.dropped > 0 && <span className="ml-2 text-[var(--u5-warn)]">{tr("丢弃 {0} 条", status.dropped)}</span>}
        </p>
      )}
      {feedback && !(dirty || (on && configured)) && <p role="status" className="px-4 py-3 text-[length:var(--u5-fs-sm)] text-[var(--u5-ink-3)]">{feedback}</p>}
    </section>
  );
}
