import { useLayoutEffect } from "react";
import { httpRaw } from "../lib/http.ts";

// An editor lives as long as its component. A write or upload may outlive it.
let holds = 0;

export function useDeferPageUpdate(active: boolean) {
  useLayoutEffect(() => {
    if (!active) return;
    holds++;
    return () => { holds--; };
  }, [active]);
}

export async function keepPageFor<T>(work: Promise<T>): Promise<T> {
  holds++;
  try {
    return await work;
  } finally {
    holds--;
  }
}

function busy() {
  return holds > 0 || !!document.querySelector(
    'dialog[open], [role="dialog"], [role="alertdialog"], [aria-busy="true"], ' +
    'input:focus, textarea:focus, select:focus, [contenteditable="true"]:focus-within'
  );
}

// A failed lazy import and a foreground check must not cause a reload loop.
export function reloadIfIdle() {
  if (document.hidden || busy() || navigator.onLine === false) return false;
  try {
    const key = "hl-preload-reloaded";
    const last = Number(sessionStorage.getItem(key));
    if (Date.now() - last < 15_000) return false;
    sessionStorage.setItem(key, String(Date.now()));
    window.location.reload();
    return true;
  } catch (err) {
    // If storage is unavailable we cannot enforce the loop guard.
    console.warn("[pageUpdate]", err);
    return false;
  }
}

// Check the actual entry files, including CSS-only releases of the same version.
// Only accept the production HomeLab shell, never a redirect or a login/error page.
export function shellKey(root: ParentNode) {
  const script = root.querySelector('script[type="module"][src]')?.getAttribute("src");
  const style = root.querySelector('link[rel="stylesheet"][href^="/assets/index-"]')?.getAttribute("href");
  const title = (root.querySelector("title")?.textContent ?? "").trim();
  const isHomeLabShell = title === "HomeLab" || title.startsWith("HomeLab ") || title.includes("HomeLab Pro");
  if (!script || !/^\/assets\/index-[\w-]+\.js$/.test(script) ||
      !style || !/^\/assets\/index-[\w-]+\.css$/.test(style) ||
      !root.querySelector("#root") || !isHomeLabShell) return null;
  return script + "|" + style;
}

async function readShell(signal: AbortSignal) {
  const response = await httpRaw("/", { cache: "no-store", redirect: "error", signal, timeoutMs: 0, ignoreUnauthorized: true });
  if (response.status !== 200 || !/^text\/html\b/i.test(response.headers.get("Content-Type") ?? "")) return null;
  const template = document.createElement("template");
  template.innerHTML = await response.text();
  return shellKey(template.content);
}

export function watchPageUpdates(read = readShell) {
  const current = shellKey(document);
  if (!current) return () => {};
  const desktop = window.matchMedia("(min-width: 48rem)");
  let background = document.hidden;
  let request: AbortController | undefined;
  const cancel = () => request?.abort();
  const hide = () => {
    background = true;
    cancel();
  };
  const activity = ["pointerdown", "keydown", "input", "click", "popstate", "wheel", "touchstart"];
  const resume = async () => {
    // pagehide/pageshow and visibilitychange may both fire on a single return.
    if (!background || document.hidden) return;
    background = false;
    if (desktop.matches || busy() || navigator.onLine === false) return;
    const controller = new AbortController();
    request = controller;
    const { signal } = controller;
    const timeout = window.setTimeout(() => controller.abort(), 4000);
    for (const name of activity) window.addEventListener(name, cancel, { capture: true, passive: true, signal });
    try {
      const next = await read(signal);
      if (!signal.aborted && next && next !== current && !desktop.matches) reloadIfIdle();
    } catch (err) {
      // The network may still be reconnecting. Keep this page until another resume.
      if (!signal.aborted) console.warn("[pageUpdate] resume check failed:", err);
    } finally {
      window.clearTimeout(timeout);
      controller.abort();
      if (request === controller) request = undefined;
    }
  };
  const visibility = () => document.hidden ? hide() : void resume();
  window.addEventListener("pagehide", hide);
  window.addEventListener("pageshow", resume);
  document.addEventListener("visibilitychange", visibility);
  return () => {
    cancel();
    window.removeEventListener("pagehide", hide);
    window.removeEventListener("pageshow", resume);
    document.removeEventListener("visibilitychange", visibility);
  };
}
