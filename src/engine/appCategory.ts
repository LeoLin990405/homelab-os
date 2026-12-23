import { tr } from "../i18n/index.ts";
// Mirrors classifyAppCategory in agent/app_insights.go. Historical byte totals are aggregated there.
const categories = {
  ai: { id: "ai", label: "AI / LLM", iconId: "message-circle" },
  streaming: { id: "streaming", label: tr("视频与流媒体"), iconId: "play" },
  dev: { id: "dev", label: tr("开发与代码"), iconId: "code" },
  apple: { id: "apple", label: "Apple / iCloud", iconId: "laptop" },
  social: { id: "social", label: tr("社交与通讯"), iconId: "messages-square" },
  cloud: { id: "cloud", label: tr("云服务与办公"), iconId: "cloud" },
  smart: { id: "smart", label: tr("智能家居 / IoT"), iconId: "house" },
  gaming: { id: "gaming", label: tr("游戏与下载"), iconId: "gamepad" },
  homelab: { id: "homelab", label: tr("自建与内网"), iconId: "server" },
  other: { id: "other", label: tr("其他流量"), iconId: "globe" },
} as const;

export function appCategoryById(id: string) {
  return Object.hasOwn(categories, id) ? categories[id as keyof typeof categories] : categories.other;
}

const suffixes = new Map<string, keyof typeof categories>();
const domains: Partial<Record<keyof typeof categories, string[]>> = {
  ai: [
    "openai.com", "chatgpt.com", "oaiusercontent.com", "anthropic.com",
    "claude.ai", "claude.com", "cursor.sh", "cursor.com",
    "perplexity.ai", "perplexity.com", "deepseek.com", "mistral.ai",
    "huggingface.co", "poe.com", "cohere.com", "doubao.com",
    "gemini.google.com", "generativelanguage.googleapis.com", "cloudcode-pa.googleapis.com", "aiplatform.googleapis.com",
    "aistudio.google.com", "x.ai", "grok.com",
  ],
  streaming: [
    "youtube.com", "googlevideo.com", "ytimg.com", "youtu.be",
    "ggpht.com", "bilibili.com", "bilivideo.com", "bilivideo.cn",
    "hdslb.com", "biliapi.net", "acgvideo.com", "douyin.com",
    "douyinvod.com", "douyinpic.com", "douyincdn.com", "tiktok.com",
    "tiktokv.com", "tiktokcdn.com", "netflix.com", "nflxvideo.net",
    "nflxso.net", "twitch.tv", "spotify.com", "scdn.co",
    "iqiyi.com", "youku.com", "v.qq.com", "ixigua.com",
    "plex.tv", "emby.media",
  ],
  dev: [
    "github.com", "githubusercontent.com", "githubassets.com", "gitlab.com",
    "npmjs.org", "npmjs.com", "yarnpkg.com", "pypi.org",
    "pythonhosted.org", "docker.io", "docker.com", "ghcr.io",
    "gcr.io", "vercel.com", "vercel.app", "netlify.com",
    "cloudflare.com", "workers.dev", "sentry.io", "linear.app",
    "figma.com", "crates.io", "brew.sh", "golang.org",
    "go.dev", "stackoverflow.com", "visualstudio.com", "vscode.dev",
  ],
  apple: [
    "apple.com", "icloud.com", "icloud-content.com", "mzstatic.com",
    "cdn-apple.com", "aaplimg.com", "apple-dns.net", "apple-cloudkit.com",
    "apple.news", "me.com", "mac.com",
  ],
  social: [
    "qq.com", "weixin.qq.com", "wechat.com", "qpic.cn",
    "qlogo.cn", "gtimg.cn", "servicewechat.com", "tenpay.com",
    "telegram.org", "t.me", "tdesktop.com", "x.com",
    "twitter.com", "twimg.com", "discord.com", "discordapp.com",
    "discordapp.net", "instagram.com", "cdninstagram.com", "facebook.com",
    "fbcdn.net", "whatsapp.net", "whatsapp.com", "xiaohongshu.com",
    "xhscdn.com", "weibo.com", "zhihu.com", "reddit.com",
    "redd.it",
  ],
  cloud: [
    "google.com", "googleapis.com", "gstatic.com", "googleusercontent.com",
    "gvt1.com", "gvt2.com", "1e100.net", "microsoft.com",
    "microsoftonline.com", "office.com", "office365.com", "live.com",
    "onedrive.com", "sharepoint.com", "azure.com", "windowsupdate.com",
    "feishu.cn", "larksuite.com", "larkoffice.com", "notion.so",
    "amazonaws.com", "aliyuncs.com", "aliyun.com", "myqcloud.com",
    "tencent.com", "tencent-cloud.net", "bytedance.com", "byteimg.com",
    "snssdk.com", "pstatp.com", "dropbox.com",
  ],
  smart: [
    "mi.com", "miui.com", "xiaomi.com", "xiaomi.net",
    "xiaomi.io", "miwifi.com", "mijia.tech", "miot-spec.org",
    "tuyacn.com", "tuyaus.com", "tuya.com", "roborock.com",
    "midea.com", "aqara.com", "yeelight.com", "home-assistant.io",
  ],
  gaming: [
    "steampowered.com", "steamcontent.com", "steamstatic.com", "steamcommunity.com",
    "epicgames.com", "nintendo.net", "nintendo.com", "playstation.net",
    "playstation.com", "xboxlive.com", "battle.net", "blizzard.com",
    "riotgames.com", "mihoyo.com", "hoyoverse.com",
  ],
  homelab: [
    "tailscale.com", "tailscale.io", "lan", "local",
  ],
};
for (const [id, hosts] of Object.entries(domains)) {
  for (const host of hosts) suffixes.set(host, id as keyof typeof categories);
}

let privateDomains: readonly string[] = [];

/** The site's own domains, as reported by the agent. */
export function setPrivateDomains(value: unknown) {
  privateDomains = Array.isArray(value)
    ? value.filter((v): v is string => typeof v === "string" && v.trim() !== "").map((v) => v.trim().toLowerCase())
    : [];
}

export function isPrivateDomain(host: string): boolean {
  return privateDomains.some((d) => host === d || host.endsWith(`.${d}`));
}

export function classifyAppCategory(host: string) {
  let name = host.trim().replace(/\.$/, "").toLowerCase();
  if (!name.includes("]") && /^[^:]+:[^:]*$/.test(name)) name = name.slice(0, name.indexOf(":"));
  if (name.includes("antigravity")) return categories.ai;
  if (isPrivateDomain(name)) return categories.homelab;
  while (name) {
    const id = suffixes.get(name);
    if (id) return categories[id];
    const dot = name.indexOf(".");
    if (dot < 0) break;
    name = name.slice(dot + 1);
  }
  return categories.other;
}
