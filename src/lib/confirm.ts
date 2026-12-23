/**
 * Unified two-step confirmation protocol for dangerous gateway mutations.
 * Covers both tools confirmation tokens (X-HL-Confirm) and prepare/commit tickets.
 */

import { tr } from "../i18n/index.ts";
import { CONFIRM_HEADER, expectObject, httpPost } from "./http.ts";

export interface ToolsConfirmToken {
  token: string;
  notBeforeMs: number;
}

export function confirmHeaders(
  token: string,
  extra?: Record<string, string>
): Record<string, string> {
  return { ...(extra ?? {}), [CONFIRM_HEADER]: token };
}

function abortError(): DOMException {
  return new DOMException(tr("已取消"), "AbortError");
}

export function sleepAbortable(ms: number, signal?: AbortSignal): Promise<void> {
  if (ms <= 0) return Promise.resolve();
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(abortError());
      return;
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      clearTimeout(timer);
      reject(abortError());
    };
    signal?.addEventListener("abort", onAbort, { once: true });
  });
}

export async function requestToolsConfirm(
  op: string,
  target: string,
  signal?: AbortSignal,
  extra?: Record<string, unknown>
): Promise<string> {
  const started = Date.now();
  const res = await httpPost<ToolsConfirmToken>(
    "/api/v1/tools/confirm",
    { op, target, ...(extra ?? {}) },
    {
      signal,
      timeoutMs: signal ? 0 : 15_000,
      parse: (raw) => {
        const obj = expectObject(raw, tr("确认令牌"));
        if (typeof obj.token !== "string" || !obj.token) {
          throw new Error(tr("未收到有效确认令牌"));
        }
        return {
          token: obj.token,
          notBeforeMs: typeof obj.notBeforeMs === "number" ? obj.notBeforeMs : 0,
        };
      },
    }
  );
  if (signal?.aborted) throw abortError();
  const wait = res.notBeforeMs > 1_000_000_000_000
    ? res.notBeforeMs - Date.now()
    : res.notBeforeMs > 0
      ? res.notBeforeMs + 60 - (Date.now() - started)
      : 0;
  if (wait > 0) await sleepAbortable(wait, signal);
  if (signal?.aborted) throw abortError();
  return res.token;
}

export async function withConfirm<T>(
  op: string,
  target: string,
  action: (token: string, signal?: AbortSignal) => Promise<T>,
  signal?: AbortSignal,
  existingToken?: string,
  extra?: Record<string, unknown>
): Promise<T> {
  const token = existingToken ?? (await requestToolsConfirm(op, target, signal, extra));
  return action(token, signal);
}

export async function withTicketConfirm<TPrepare, TResult>(
  prepare: () => Promise<TPrepare>,
  commit: (prepared: TPrepare) => Promise<TResult>,
  prepared?: TPrepare
): Promise<TResult> {
  const ticket = prepared !== undefined ? prepared : await prepare();
  return commit(ticket);
}
