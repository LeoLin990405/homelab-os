/** Turns the agent's Chinese messages into English by matching them against known templates. */

import { fillText, type Messages } from "./index.ts";

/**
 * Placeholders that hold another agent message, by template. "text" translates any known message,
 * a list only those exact words. All other placeholders hold names, paths or numbers and stay as they are.
 */
export const NESTED: Readonly<Record<string, Readonly<Record<number, "text" | readonly string[]>>>> = {
  "[观测模拟] {0}": { 0: "text" },
  "{0} 失败": { 0: "text" },
  "{0}未执行": { 0: "text" },
  "{0} 解析无法确认: {1}": { 1: "text" },
  "协议切换校验失败，已取消依赖操作: {0}": { 0: "text" },
  "切换校验失败: {0}": { 0: "text" },
  "月探测流量持久化失败，已暂停新增带宽探测: {0}": { 0: "text" },
  "提交失败: {0}": { 0: "text" },
  "恢复 BIOS 起步 PWM 失败: {0}": { 0: "text" },
  "保存风扇配置失败: {0}": { 0: "text" },
  "切换自动温控模式失败: {0}": { 0: "text" },
  "切换手动模式失败: {0}": { 0: "text" },
  "写入 PWM 占空比失败: {0}": { 0: "text" },
  "切换满速模式失败: {0}": { 0: "text" },
  "写入满速 PWM 失败: {0}": { 0: "text" },
  "规则加载失败，原有状态未变: {0}": { 0: "text" },
  "规则加载失败，已放行全部设备: {0}": { 0: "text" },
  "nftables 部分下发失败: {0}": { 0: "text" },
  "切换代理模式失败: {0}": { 0: "text" },
  "{0}查询 {1} 次，最近 {2}": { 0: ["该设备", "其他设备"] },
  "其他设备{0}": { 0: "text" },
  "正在连接{0}...": { 0: ["外网测速节点"] },
  "连入 {0}": { 0: ["有线直连 (ETH)", "5G Mesh 回程"] },
  "新设备接入 {0}": { 0: ["有线直连 (ETH)", "5G Mesh 回程"] },
  "切换网络：{0} → {1}": { 0: ["有线直连 (ETH)", "5G Mesh 回程"], 1: ["有线直连 (ETH)", "5G Mesh 回程"] },
};

const HAN = /[\u4e00-\u9fff]/;
const CACHE_LIMIT = 2000;

interface Template {
  pattern: RegExp;
  order: number[];
  english: string;
  nested: Readonly<Record<number, "text" | readonly string[]>>;
}

function compile(source: string, english: string): Template {
  const order: number[] = [];
  const body = source
    .split(/(\{\d+\})/)
    .map((part) => {
      const slot = /^\{(\d+)\}$/.exec(part);
      if (!slot) return part.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
      order.push(Number(slot[1]));
      return "(.+?)";
    })
    .join("");
  return { pattern: new RegExp(`^${body}$`, "s"), order, english, nested: Object.hasOwn(NESTED, source) ? NESTED[source] : {} };
}

export function createServerTranslator(dict: Messages): (text: string) => string {
  // The most specific template wins: longest fixed text first.
  const templates = Object.keys(dict)
    .filter((source) => /\{\d+\}/.test(source))
    .sort((a, b) => b.replace(/\{\d+\}/g, "").length - a.replace(/\{\d+\}/g, "").length)
    .map((source) => compile(source, dict[source]));
  const cache = new Map<string, string>();

  const known = (text: string): string | undefined => {
    if (Object.hasOwn(dict, text)) return dict[text];
    for (const { pattern, order, english, nested } of templates) {
      const match = pattern.exec(text);
      if (!match) continue;
      const args: string[] = [];
      order.forEach((slot, i) => {
        const text = match[i + 1];
        const allowed = nested[slot];
        args[slot] = allowed === "text" || allowed?.includes(text) ? translate(text) : text;
      });
      return fillText(english, args);
    }
    return undefined;
  };

  // Messages are also joined with full-width punctuation. Every part must be known.
  const joined = (text: string): string | undefined => {
    const parts = text.split(/[，；。]/).filter(Boolean);
    if (parts.length < 2 && !/^[，；]/.test(text)) return undefined;
    const out: string[] = [];
    for (let at = 0; at < parts.length; ) {
      let end = parts.length;
      let hit: string | undefined;
      for (; end > at && hit === undefined; end -= 1) {
        const piece = parts.slice(at, end).join("，");
        hit = known(piece) ?? (HAN.test(piece) ? undefined : piece);
      }
      if (hit === undefined) return undefined;
      out.push(hit.replace(/\.$/, ""));
      at = end + 1;
    }
    return out.reduce((text, part) => text + (/^[a-z]/.test(part) ? ", " : ". ") + part);
  };

  function translate(text: string): string {
    if (!HAN.test(text)) return text;
    const cached = cache.get(text);
    if (cached !== undefined) return cached;
    const result = known(text) ?? joined(text) ?? text;
    if (cache.size >= CACHE_LIMIT) cache.clear();
    cache.set(text, result);
    return result;
  }

  return translate;
}
