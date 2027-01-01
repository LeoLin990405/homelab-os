import { currentLang, localizePayload, tr, trServer } from "../i18n/index.ts";
/**
 * Single HTTP client boundary for HomeLab Console.
 * Enforces timeouts, AbortSignal propagation, global 401 session lock broadcast,
 * consistent error parsing, and optional runtime response validation.
 */

export const CONFIRM_HEADER = "X-HL-Confirm";
export const DEFAULT_HTTP_TIMEOUT_MS = 15_000;

export class HttpError extends Error {
  readonly status: number;
  readonly body: unknown;

  constructor(status: number, message: string, body?: unknown) {
    super(message);
    this.name = "HttpError";
    this.status = status;
    this.body = body;
  }
}

type UnauthorizedListener = () => void;
const unauthorizedListeners = new Set<UnauthorizedListener>();

export function subscribeUnauthorized(listener: UnauthorizedListener): () => void {
  unauthorizedListeners.add(listener);
  return () => {
    unauthorizedListeners.delete(listener);
  };
}

export function emitUnauthorized(): void {
  for (const listener of unauthorizedListeners) {
    listener();
  }
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent("homelab:unauthorized"));
  }
}

export const notifyUnauthorized = emitUnauthorized;

export interface HttpRawOptions extends Omit<RequestInit, "body" | "headers"> {
  headers?: Record<string, string>;
  body?: BodyInit | Record<string, unknown> | unknown[] | null;
  timeoutMs?: number;
  confirmToken?: string;
  ignoreUnauthorized?: boolean;
}

export interface HttpRequestOptions<T> extends HttpRawOptions {
  parse?: (raw: unknown) => T;
}

function composeSignal(
  callerSignal: AbortSignal | null | undefined,
  timeoutMs: number
): { signal: AbortSignal | undefined; cleanup: () => void } {
  const hasTimeout = timeoutMs > 0;
  if (!callerSignal && !hasTimeout) {
    return { signal: undefined, cleanup: () => {} };
  }
  if (!hasTimeout) {
    return { signal: callerSignal ?? undefined, cleanup: () => {} };
  }

  // Prefer AbortSignal.timeout + AbortSignal.any when available so tests mocking AbortSignal.timeout work seamlessly.
  if (typeof AbortSignal !== "undefined" && typeof AbortSignal.timeout === "function") {
    const timeoutSignal = AbortSignal.timeout(timeoutMs);
    if (!callerSignal) {
      return { signal: timeoutSignal, cleanup: () => {} };
    }
    if (typeof AbortSignal.any === "function") {
      return { signal: AbortSignal.any([callerSignal, timeoutSignal]), cleanup: () => {} };
    }
  }

  const ctrl = new AbortController();
  const timer = setTimeout(() => ctrl.abort(new DOMException("Request timeout", "TimeoutError")), timeoutMs);
  const onCallerAbort = () => ctrl.abort(callerSignal?.reason);
  if (callerSignal) {
    if (callerSignal.aborted) {
      clearTimeout(timer);
      ctrl.abort(callerSignal.reason);
      return { signal: ctrl.signal, cleanup: () => {} };
    }
    callerSignal.addEventListener("abort", onCallerAbort, { once: true });
  }
  return {
    signal: ctrl.signal,
    cleanup: () => {
      clearTimeout(timer);
      callerSignal?.removeEventListener("abort", onCallerAbort);
    },
  };
}

function isPlainBody(body: HttpRawOptions["body"]): body is Record<string, unknown> | unknown[] {
  if (body == null || typeof body !== "object") return false;
  if (typeof FormData !== "undefined" && body instanceof FormData) return false;
  if (typeof Blob !== "undefined" && body instanceof Blob) return false;
  if (typeof URLSearchParams !== "undefined" && body instanceof URLSearchParams) return false;
  if (body instanceof ArrayBuffer || ArrayBuffer.isView(body)) return false;
  if (typeof ReadableStream !== "undefined" && body instanceof ReadableStream) return false;
  return true;
}

async function parseErrorMessage(res: Response): Promise<{ message: string; body: unknown }> {
  let text = "";
  try {
    text = (await res.text()).trim();
  } catch (err) {
    void err;
  }
  if (!text) return { message: `HTTP ${res.status}`, body: null };
  try {
    const parsed = JSON.parse(text) as { error?: unknown; message?: unknown };
    const msg =
      (typeof parsed.error === "string" && parsed.error) ||
      (typeof parsed.message === "string" && parsed.message) ||
      text;
    return { message: msg, body: parsed };
  } catch (err) {
    void err;
    return { message: text, body: text };
  }
}

/** Lets every reader of an API response see the agent's messages in the interface language. */
function localizeResponse(url: string, res: Response): Response {
  if (currentLang() === "zh" || !url.startsWith("/api/v1/")) return res;
  const readJson = res.json.bind(res);
  const readText = res.text.bind(res);
  res.json = async () => localizePayload(await readJson());
  if (!res.ok) {
    res.text = async () => {
      const text = await readText();
      try {
        return JSON.stringify(localizePayload(JSON.parse(text)));
      } catch (err) {
        void err;
        return trServer(text.trim());
      }
    };
  }
  return res;
}

/**
 * Low-level fetch wrapper returning the raw Response after applying timeout,
 * JSON body serialization, confirm header, and global 401 notification.
 */
export async function httpRaw(url: string, options: HttpRawOptions = {}): Promise<Response> {
  const {
    headers: rawHeaders,
    body,
    timeoutMs = DEFAULT_HTTP_TIMEOUT_MS,
    confirmToken,
    ignoreUnauthorized = false,
    signal: callerSignal,
    ...rest
  } = options;

  const headers: Record<string, string> = { ...(rawHeaders ?? {}) };
  let serializedBody: BodyInit | undefined;
  if (body !== undefined && body !== null) {
    if (isPlainBody(body)) {
      if (!headers["Content-Type"] && !headers["content-type"]) {
        headers["Content-Type"] = "application/json";
      }
      serializedBody = JSON.stringify(body);
    } else {
      serializedBody = body as BodyInit;
    }
  }
  if (confirmToken) {
    headers[CONFIRM_HEADER] = confirmToken;
  }

  const { signal, cleanup } = composeSignal(callerSignal, timeoutMs);
  try {
    const init: RequestInit = {
      ...rest,
      ...(Object.keys(headers).length > 0 ? { headers } : {}),
      ...(serializedBody !== undefined ? { body: serializedBody } : {}),
      ...(signal ? { signal } : {}),
    };
    const res = await fetch(url, init);
    signal?.throwIfAborted();
    if (res.status === 401 && !ignoreUnauthorized) {
      emitUnauthorized();
    }
    return localizeResponse(url, res);
  } finally {
    cleanup();
  }
}

export async function httpRequest<T>(url: string, options: HttpRequestOptions<T> = {}): Promise<T> {
  const { parse, ...rawOpts } = options;
  const res = await httpRaw(url, rawOpts);
  if (!res.ok) {
    const { message, body } = await parseErrorMessage(res);
    throw new HttpError(res.status, message, body);
  }
  const raw: unknown = await res.json();
  rawOpts.signal?.throwIfAborted();
  return parse ? parse(raw) : (raw as T);
}

export function httpGet<T>(url: string, options: Omit<HttpRequestOptions<T>, "method" | "body"> = {}): Promise<T> {
  return httpRequest<T>(url, { ...options, method: "GET" });
}

export function httpPost<T>(
  url: string,
  body?: HttpRawOptions["body"],
  options: Omit<HttpRequestOptions<T>, "method" | "body"> = {}
): Promise<T> {
  return httpRequest<T>(url, { ...options, method: "POST", body });
}

export function httpDelete<T>(
  url: string,
  options: Omit<HttpRequestOptions<T>, "method"> = {}
): Promise<T> {
  return httpRequest<T>(url, { ...options, method: "DELETE" });
}

/** Runtime guard checking that an unknown value is a non-null plain object. */
export function isRecord(raw: unknown): raw is Record<string, unknown> {
  return Boolean(raw) && typeof raw === "object" && !Array.isArray(raw);
}

/** Runtime guard helper ensuring a JSON payload is a non-null plain object. */
export function expectObject<T extends Record<string, unknown>>(raw: unknown, label = tr("API 响应")): T {
  if (!isRecord(raw)) {
    throw new Error(tr("{0}格式无效", label));
  }
  return raw as T;
}

export interface HttpUploadOptions<T> {
  onProgress?: (pct: number, loaded: number, total: number) => void;
  signal?: AbortSignal;
  timeoutMs?: number;
  confirmToken?: string;
  ignoreUnauthorized?: boolean;
  parse?: (raw: unknown) => T;
}

/**
 * Unified multipart/FormData upload transport wrapping XMLHttpRequest with
 * progress callbacks, AbortSignal propagation, timeout, and global 401 broadcast.
 */
export function httpUpload<T>(
  url: string,
  formData: FormData,
  options: HttpUploadOptions<T> = {}
): Promise<T> {
  const {
    onProgress,
    signal,
    timeoutMs = 0,
    confirmToken,
    ignoreUnauthorized = false,
    parse,
  } = options;

  return new Promise<T>((resolve, reject) => {
    if (signal?.aborted) {
      reject(new DOMException(tr("已取消"), "AbortError"));
      return;
    }

    const xhr = new XMLHttpRequest();
    let settled = false;

    const cleanup = () => {
      signal?.removeEventListener("abort", onAbort);
    };

    const fail = (err: unknown) => {
      if (settled) return;
      settled = true;
      cleanup();
      reject(err);
    };

    const onAbort = () => {
      xhr.abort();
      fail(new DOMException(tr("已取消"), "AbortError"));
    };

    signal?.addEventListener("abort", onAbort, { once: true });
    xhr.open("POST", url);
    if (timeoutMs > 0) {
      xhr.timeout = timeoutMs;
    }
    if (confirmToken) {
      xhr.setRequestHeader(CONFIRM_HEADER, confirmToken);
    }

    xhr.upload.onprogress = (ev) => {
      if (ev.lengthComputable && ev.total > 0 && onProgress) {
        onProgress(Math.min(99, Math.round((ev.loaded / ev.total) * 100)), ev.loaded, ev.total);
      }
    };

    xhr.onload = () => {
      if (settled) return;
      if (xhr.status === 401 && !ignoreUnauthorized) {
        emitUnauthorized();
      }
      const text = (xhr.responseText ?? "").trim();
      let parsed: unknown = null;
      if (text) {
        try {
          parsed = localizePayload(JSON.parse(text));
        } catch (err) {
          void err;
          if (xhr.status >= 200 && xhr.status < 300) {
            fail(new HttpError(xhr.status, tr("响应解析失败 (HTTP {0})", xhr.status), text));
            return;
          }
          parsed = trServer(text);
        }
      }

      if (xhr.status < 200 || xhr.status >= 300) {
        const msg =
          isRecord(parsed) && typeof parsed.error === "string" && parsed.error
            ? parsed.error
            : isRecord(parsed) && typeof parsed.message === "string" && parsed.message
              ? parsed.message
              : typeof parsed === "string" && parsed
                ? parsed
                : `HTTP ${xhr.status}`;
        fail(new HttpError(xhr.status, msg, parsed));
        return;
      }

      try {
        const result = parse ? parse(parsed) : (parsed as T);
        settled = true;
        cleanup();
        onProgress?.(100, 1, 1);
        resolve(result);
      } catch (err) {
        fail(err);
      }
    };

    xhr.onerror = () => fail(new Error(tr("上传网络中断")));
    xhr.ontimeout = () => fail(new DOMException("Upload timeout", "TimeoutError"));
    xhr.onabort = () => fail(new DOMException(tr("已取消"), "AbortError"));
    xhr.send(formData);
  });
}

export interface HttpEventSourceOptions<T = unknown> {
  onMessage: (data: T, rawEvent: MessageEvent) => void;
  onError?: (reason: "error" | "timeout") => void;
  onClose?: () => void;
  /** Optional named SSE event (e.g. "workqueue") instead of default "message". */
  eventName?: string;
  /** Optional callback fired on named "ready" SSE event. */
  onReady?: () => void;
  signal?: AbortSignal;
  timeoutMs?: number;
  /** Inactivity watchdog in ms; resets on every incoming frame. */
  idleTimeoutMs?: number;
  parse?: (raw: unknown) => T;
  /** Probe /api/v1/auth/status on stream error in browser contexts to broadcast 401 locks. */
  checkAuthOnError?: boolean;
}

export interface HttpEventSourceHandle {
  close: () => void;
  resetIdleTimer: () => void;
}

function probeUnauthorizedOnStreamError(): void {
  if (typeof window === "undefined") return;
  void httpRaw("/api/v1/auth/status", {
    cache: "no-store",
    credentials: "same-origin",
    ignoreUnauthorized: true,
    timeoutMs: 5_000,
  })
    .then(async (res) => {
      if (res.status === 401) {
        emitUnauthorized();
        return;
      }
      if (!res.ok) return;
      let raw: unknown;
      try {
        raw = await res.json();
      } catch (err) {
        void err;
        return;
      }
      if (isRecord(raw) && raw.authenticated === false) {
        emitUnauthorized();
      }
    })
    .catch((err: unknown) => {
      if (!(err instanceof DOMException && err.name === "AbortError")) {
        console.warn("[http] auth status probe failed:", err);
      }
    });
}

/**
 * Unified Server-Sent Events transport wrapping EventSource with AbortSignal,
 * optional hard/idle timeouts, non-reconnecting error handling, and 401 auth probing.
 */
export function httpEventSource<T = unknown>(
  url: string,
  options: HttpEventSourceOptions<T>
): HttpEventSourceHandle {
  const {
    onMessage,
    onError,
    onClose,
    eventName,
    onReady,
    signal,
    timeoutMs = 0,
    idleTimeoutMs = 0,
    parse,
    checkAuthOnError = true,
  } = options;

  let done = false;
  let hardTimer: ReturnType<typeof setTimeout> | null = null;
  let idleTimer: ReturnType<typeof setTimeout> | null = null;

  const clearTimers = () => {
    if (hardTimer !== null) {
      clearTimeout(hardTimer);
      hardTimer = null;
    }
    if (idleTimer !== null) {
      clearTimeout(idleTimer);
      idleTimer = null;
    }
  };

  if (signal?.aborted) {
    done = true;
    onClose?.();
    return { close: () => {}, resetIdleTimer: () => {} };
  }

  const es = new EventSource(url);

  const finish = (kind: "closed" | "error" | "timeout") => {
    if (done) return;
    done = true;
    clearTimers();
    signal?.removeEventListener("abort", onAbort);
    es.close();
    if (kind === "closed") {
      onClose?.();
    } else {
      onError?.(kind);
    }
  };

  const onAbort = () => finish("closed");
  signal?.addEventListener("abort", onAbort, { once: true });

  const resetIdleTimer = () => {
    if (done || idleTimeoutMs <= 0) return;
    if (idleTimer !== null) clearTimeout(idleTimer);
    idleTimer = setTimeout(() => finish("timeout"), idleTimeoutMs);
  };

  if (timeoutMs > 0) {
    hardTimer = setTimeout(() => finish("timeout"), timeoutMs);
  }
  resetIdleTimer();

  const handleFrame = (ev: MessageEvent) => {
    if (done) return;
    resetIdleTimer();
    try {
      const raw: unknown = localizePayload(JSON.parse(ev.data));
      const data = parse ? parse(raw) : (raw as T);
      onMessage(data, ev);
    } catch (err) {
      console.warn("[httpEventSource] malformed frame:", err);
    }
  };

  if (onReady) {
    es.addEventListener("ready", () => {
      if (!done) onReady();
    });
  }
  if (eventName) {
    es.addEventListener(eventName, (ev) => handleFrame(ev as MessageEvent));
  } else {
    es.onmessage = handleFrame;
  }

  // Never let the browser auto-reconnect and silently restart server jobs.
  es.onerror = () => {
    if (done) return;
    finish("error");
    if (checkAuthOnError) {
      probeUnauthorizedOnStreamError();
    }
  };

  return {
    close: () => finish("closed"),
    resetIdleTimer,
  };
}
