import { isEn, t } from "./util.ts";

const REPO = "https://github.com/imetn/homelab-os";
const CSS = `
.hl-demo{position:fixed;z-index:40;left:50%;top:max(6px,env(safe-area-inset-top));transform:translateX(-50%);display:flex;align-items:center;gap:8px;height:28px;padding:0 12px;
border:1px solid var(--u5-border);border-radius:9999px;background:var(--u5-surface);color:var(--u5-ink-2);font-size:12px;line-height:1;white-space:nowrap;box-shadow:0 2px 8px rgba(15,23,42,.08)}
.hl-demo a{color:var(--u5-blue);font-weight:500;text-decoration:none}
.hl-demo a:hover{text-decoration:underline}
.hl-demo i{width:1px;height:12px;background:var(--u5-border)}
.hl-demo button{display:none;margin:0 -8px 0 -4px;padding:6px;border:0;background:none;color:var(--u5-ink-3);font-size:14px;line-height:1}
/* On a phone the header is full, so the strip sits above the tab bar and can be put away. */
@media (max-width:767px){.hl-demo{top:auto;bottom:calc(84px + env(safe-area-inset-bottom))}.hl-demo button{display:block}}
.hl-demo-toast{position:fixed;z-index:9999;left:50%;bottom:calc(128px + env(safe-area-inset-bottom));transform:translateX(-50%);padding:10px 16px;border-radius:10px;background:var(--u5-ink);color:var(--u5-surface);font-size:13px;
opacity:0;transition:opacity .2s;pointer-events:none;white-space:nowrap}
.hl-demo-toast[data-on]{opacity:1}`;

let note: HTMLElement | undefined;
let timer = 0;
export function toast(text: string): void {
  if (!note) {
    note = document.createElement("div");
    note.className = "hl-demo-toast";
    note.setAttribute("role", "status");
  }
  // An open dialog covers everything outside it, so the message goes inside.
  (document.querySelector("dialog[open]") ?? document.body).append(note);
  note.textContent = text;
  note.toggleAttribute("data-on", true);
  clearTimeout(timer);
  timer = window.setTimeout(() => note?.toggleAttribute("data-on", false), 2600);
}

export function showBadge(): void {
  const style = document.createElement("style");
  style.textContent = CSS;
  document.head.append(style);
  const bar = document.createElement("div");
  bar.className = "hl-demo";
  const label = document.createElement("span");
  label.textContent = t("演示数据", "Demo data");
  const link = document.createElement("a");
  link.href = isEn ? `${REPO}/blob/main/README.en.md` : REPO;
  link.target = "_blank";
  link.rel = "noopener";
  link.textContent = "GitHub";
  const close = document.createElement("button");
  close.type = "button";
  close.textContent = "×";
  close.setAttribute("aria-label", t("关闭提示", "Dismiss"));
  close.onclick = () => bar.remove();
  bar.append(label, document.createElement("i"), link, close);
  document.body.append(bar);
}
