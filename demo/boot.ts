// Runs before the app. Every request the page makes to a gateway is answered here, in the browser.
import { api, refuse } from "./api.ts";
import { showBadge } from "./badge.ts";
import { layout } from "./floorplan.ts";
import { playSpeedTest } from "./speed.ts";
import { containers } from "./telemetry.ts";
import { logLine } from "./tools.ts";

const isApi = (url: URL): boolean =>
  url.origin === location.origin && (url.pathname.startsWith("/api/") || url.pathname === "/mcp");

const realFetch = window.fetch.bind(window);
window.fetch = (input, init) => {
  const url = new URL(input instanceof Request ? input.url : String(input), location.href);
  if (isApi(url)) return api(url, init);
  if (url.origin === location.origin && url.pathname === "/floorplan-layout.json") {
    return Promise.resolve(new Response(JSON.stringify(layout), { headers: { "content-type": "application/json" } }));
  }
  return realFetch(input, init);
};

type Frame = (data: Record<string, unknown>) => void;
function playLogs(url: URL, send: Frame): () => void {
  const name = containers.find((c) => c.id === url.searchParams.get("id"))?.name ?? "app";
  let i = 0;
  const first = window.setTimeout(() => {
    send({ start: true, maxLines: 100 });
    for (; i < 40; i++) send({ line: logLine(name, i, Date.now() - (40 - i) * 1400) });
  }, 80);
  const more = window.setInterval(() => send({ line: logLine(name, i++, Date.now()) }), 900);
  return () => { clearTimeout(first); clearInterval(more); };
}

class DemoEventSource extends EventTarget {
  onmessage: ((ev: MessageEvent) => void) | null = null;
  onerror: ((ev: Event) => void) | null = null;
  readonly url: string;
  private stop: () => void = () => {};
  constructor(target: string | URL) {
    super();
    const url = new URL(target, location.href);
    this.url = url.href;
    const send: Frame = (data) => this.onmessage?.(new MessageEvent("message", { data: JSON.stringify(data) }));
    if (url.pathname.endsWith("speedtest/stream")) this.stop = playSpeedTest(url, send);
    else if (url.pathname.endsWith("docker/logs/stream")) this.stop = playLogs(url, send);
    else {
      console.error(`[demo] no stream for ${url.pathname}`);
      setTimeout(() => this.onerror?.(new Event("error")), 50);
    }
  }
  close(): void { this.stop(); }
}
window.EventSource = DemoEventSource as unknown as typeof EventSource;

// Uploads use XMLHttpRequest. They must not leave the browser either.
const open = XMLHttpRequest.prototype.open;
const send = XMLHttpRequest.prototype.send;
const blocked = new WeakSet<XMLHttpRequest>();
XMLHttpRequest.prototype.open = function (this: XMLHttpRequest, method: string, url: string | URL, ...rest: unknown[]): void {
  if (isApi(new URL(url, location.href))) blocked.add(this);
  (open as (...args: unknown[]) => void).call(this, method, url, ...rest);
};
XMLHttpRequest.prototype.send = function (this: XMLHttpRequest, body?: Document | XMLHttpRequestBodyInit | null): void {
  if (!blocked.has(this)) return send.call(this, body);
  void refuse().text().then((text) => {
    Object.defineProperties(this, { status: { value: 403 }, responseText: { value: text } });
    this.onload?.(new ProgressEvent("load"));
  });
};

// Downloads are plain links and new windows.
document.addEventListener("click", (ev) => {
  const link = (ev.target as Element | null)?.closest?.("a[href]");
  if (!(link instanceof HTMLAnchorElement) || !isApi(new URL(link.href, location.href))) return;
  ev.preventDefault();
  refuse();
}, true);
const realOpen = window.open.bind(window);
window.open = (url, ...rest) => {
  if (url && isApi(new URL(url, location.href))) { refuse(); return null; }
  return realOpen(url, ...rest);
};

// The demo has nothing to keep for offline use.
Object.defineProperty(navigator, "serviceWorker", { value: { register: () => Promise.resolve() }, configurable: true });

showBadge();
