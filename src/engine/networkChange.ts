import { tr } from "../i18n/index.ts";
import { keepPageFor } from "./pageUpdate.ts";
import { httpRaw } from "../lib/http.ts";
type Pending = { id: string; name: "dhcp" | "sqm" | "nikki"; remaining: number };
type Decision = "undo" | "confirm" | "expired";
const names = { dhcp: tr("DHCP 绑定"), sqm: tr("SQM 队列"), nikki: tr("代理规则") };

function decide(p: Pending): Promise<Decision> {
  // The server owns the deadline. Count background time even if Safari suspends timers.
  const deadline = Date.now() + (p.remaining - 1) * 1000;
  return new Promise((resolve) => {
    const dialog = document.createElement("dialog");
    dialog.className = "network-change";
    dialog.setAttribute("aria-labelledby", "network-change-title");
    const title = document.createElement("h2");
    title.id = "network-change-title";
    title.textContent = tr("保留{0}更改？", names[p.name]);
    const status = document.createElement("p");
    const undo = document.createElement("button");
    undo.textContent = tr("立即还原");
    undo.autofocus = true;
    const confirm = document.createElement("button");
    confirm.textContent = tr("保留更改");
    function finish(choice: Decision) {
      clearInterval(timer);
      dialog.close();
      dialog.remove();
      resolve(choice);
    }
    function tick() {
      const left = Math.ceil((deadline - Date.now()) / 1000);
      if (left <= 0) return finish("expired");
      status.textContent = tr("线路检查通过，{0} 秒后自动还原", left);
    }
    undo.onclick = () => finish("undo");
    confirm.onclick = () => finish(Date.now() >= deadline ? "expired" : "confirm");
    dialog.oncancel = e => { e.preventDefault(); finish("undo"); };
    dialog.append(title, status, undo, confirm);
    document.body.append(dialog);
    dialog.showModal();
    const timer = window.setInterval(tick, 500);
    tick();
  });
}

export function networkChange(url: string, init: RequestInit): Promise<Response> {
  return keepPageFor(runChange(url, init));
}

async function runChange(url: string, init: RequestInit): Promise<Response> {
  const response = await httpRaw(url, {
    method: init.method,
    headers: init.headers as Record<string, string> | undefined,
    body: init.body,
    timeoutMs: 40_000,
  });
  if (response.status !== 202) return response;
  const { pending } = (await response.json()) as { pending: Pending };
  if (!pending || !/^[a-f0-9]{32}$/.test(pending.id) || !Object.hasOwn(names, pending.name) ||
      !Number.isInteger(pending.remaining) || pending.remaining < 2 || pending.remaining > 30) {
    throw new Error(tr("无法校验变更，请等待自动还原"));
  }
  const action = await decide(pending);
  if (action === "expired") throw new Error(tr("未确认更改，请等待自动还原"));
  return httpRaw("/api/v1/recovery", {
    method: "POST",
    body: { action, id: pending.id },
    timeoutMs: 26_000,
  });
}
