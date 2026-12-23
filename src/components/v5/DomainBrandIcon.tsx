// Domain brand glyphs
import { tr } from "../../i18n/index.ts";
import { isPrivateDomain } from "../../engine/appCategory.ts";

export interface DomainBrandInfo {
  id: string;
  name: string;
}

function isTelegramIp(host: string): boolean {
  // Official Telegram DC IPv4 ranges: 149.154.160.0/20, 91.108.4.0/22, 91.108.8.0/22,
  // 91.108.12.0/22, 91.108.16.0/22, 91.108.20.0/22, 91.108.56.0/22, 95.161.64.0/20
  if (/^149\.154\.(16\d|17[0-5])\.\d{1,3}$/.test(host)) return true;
  if (/^91\.108\.(4|5|6|7|8|9|10|11|12|13|14|15|16|17|18|19|20|21|22|23|56|57|58|59)\.\d{1,3}$/.test(host)) return true;
  if (/^95\.161\.(6[4-9]|7\d)\.\d{1,3}$/.test(host)) return true;
  return false;
}

function isCloudflareIp(host: string): boolean {
  return host === "1.1.1.1" || host === "1.0.0.1" || /^104\.(1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3}$/.test(host);
}

const BRAND_RULES: Array<{ id: string; name: string; re: RegExp }> = [
  { id: "youtube", name: "YouTube", re: /(^|\.)(youtube|googlevideo|ytimg|youtu\.be|ggpht)\.(com|be)$/i },
  { id: "openai", name: "OpenAI", re: /(^|\.)(openai|chatgpt|oaiusercontent|oaistatic|sora)\.(com|ai)$/i },
  { id: "anthropic", name: "Anthropic", re: /(^|\.)(anthropic|claude)\.(com|ai)$/i },
  { id: "cursor", name: "Cursor", re: /(^|\.)(cursor|cursorapi)\.(sh|com)$/i },
  { id: "github", name: "GitHub", re: /(^|\.)(github|githubusercontent|githubassets|githubcopilot)\.(com|io)$|(^|\.)ghcr\.io$/i },
  { id: "google", name: "Google", re: /(^|\.)(google|googleapis|gstatic|googleusercontent|gvt1|gvt2|1e100|android|chromium|firebaseio|withgoogle|ggpht|g\.co)\.(com|net|org|cn|co)$/i },
  { id: "telegram", name: "Telegram", re: /(^|\.)(telegram|t\.me|telegra\.ph|tdesktop)\.(org|me|ph|com)$/i },
  { id: "apple", name: "Apple", re: /(^|\.)(apple|icloud|icloud-content|mzstatic|cdn-apple|aaplimg|apple-dns|apple-cloudkit|me|mac)\.(com|net|news)$/i },
  { id: "microsoft", name: "Microsoft", re: /(^|\.)(microsoft|microsoftonline|windows|windowsupdate|azure|onedrive|live|office|office365|sharepoint|msedge|bing|xbox|xboxlive|visualstudio|skype|msn|msftconnecttest|msftncsi|aka)\.(com|net|ms)$/i },
  { id: "cloudflare", name: "Cloudflare", re: /(^|\.)(cloudflare|cloudflare-dns|cloudflareinsights|workers|pages)\.(com|net|dev)$/i },
  { id: "x", name: "X", re: /(^|\.)(x|twitter|twimg|t)\.(com|co)$/i },
  { id: "discord", name: "Discord", re: /(^|\.)(discord|discordapp)\.(com|gg|net)$/i },
  { id: "spotify", name: "Spotify", re: /(^|\.)(spotify|scdn)\.(com|co)$/i },
  { id: "netflix", name: "Netflix", re: /(^|\.)(netflix|nflxvideo|nflximg|nflxso)\.(com|net)$/i },
  { id: "reddit", name: "Reddit", re: /(^|\.)(reddit|redd|redditstatic|redditmedia)\.(com|it)$/i },
  { id: "tencent", name: tr("腾讯 / 微信"), re: /(^|\.)(tencent|qq|weixin|wechat|qpic|qlogo|gtimg|myqcloud|tencent-cloud|tenpay|servicewechat)\.(com|cn)$/i },
  { id: "bytedance", name: tr("字节 / 飞书"), re: /(^|\.)(bytedance|byteimg|bytedns|bytetos|douyin|douyinpic|douyinvod|douyincdn|snssdk|toutiao|pstatp|ixigua|feishu|larksuite|larkoffice|tiktok|tiktokv|tiktokcdn)\.(com|cn)$/i },
  { id: "xiaomi", name: tr("小米 / 米家"), re: /(^|\.)(xiaomi|mi|miui|miwifi|mijia|miot|xiaomiyoupin|duokan)\.(com|net|io|cn)$/i },
  { id: "bilibili", name: "Bilibili", re: /(^|\.)(bilibili|bilivideo|hdslb|biliapi|acgvideo)\.(com|net|tv)$/i },
  { id: "alibaba", name: tr("阿里"), re: /(^|\.)(alibaba|aliyun|aliyuncs|alicdn|alipay|alipayobjects|taobao|tmall|amap|dingtalk|youku|quark|alipan|aliyundrive)\.(com|cn)$/i },
  { id: "datadog", name: "Datadog", re: /(^|\.)datadoghq\.(com|eu)$/i },
  { id: "posthog", name: "PostHog", re: /(^|\.)posthog\.com$/i },
  { id: "vercel", name: "Vercel", re: /(^|\.)(vercel|vercel-insights|vercel-dns)\.(com|app|sh)$/i },
  { id: "docker", name: "Docker", re: /(^|\.)docker\.(com|io)$/i },
  { id: "aws", name: "AWS", re: /(^|\.)(amazonaws|awsstatic|cloudfront)\.(com|net)$/i },
  { id: "npm", name: "npm", re: /(^|\.)(npmjs|yarnpkg)\.(org|com)$/i },
  { id: "notion", name: "Notion", re: /(^|\.)notion\.(so|site|com)$/i },
  { id: "figma", name: "Figma", re: /(^|\.)figma\.com$/i },
  { id: "linear", name: "Linear", re: /(^|\.)linear\.app$/i },
  { id: "steam", name: "Steam", re: /(^|\.)(steampowered|steamcommunity|steamstatic)\.(com|net)$/i },
  { id: "tailscale", name: "Tailscale", re: /(^|\.)tailscale\.(com|io)$/i },
  { id: "homelab", name: "HomeLab", re: /(^|\.)(lan|local)$/i },
];

export function resolveDomainBrand(rawHost: string): DomainBrandInfo | null {
  const host = (rawHost || "").trim().toLowerCase().replace(/:\d+$/, "");
  if (!host) return null;
  if (isPrivateDomain(host)) return { id: "homelab", name: "HomeLab" };
  if (isTelegramIp(host)) return { id: "telegram", name: "Telegram" };
  if (isCloudflareIp(host)) return { id: "cloudflare", name: "Cloudflare" };
  for (const r of BRAND_RULES) {
    if (r.re.test(host)) return { id: r.id, name: r.name };
  }
  return null;
}

export function DomainBrandIcon({
  host,
  isProxy,
  size = 14,
}: {
  host: string;
  isProxy?: boolean;
  size?: number;
}) {
  const brand = resolveDomainBrand(host);
  if (!brand) {
    return (
      <span
        className={`inline-block shrink-0 rounded-full ${
          isProxy ? "bg-[var(--u5-blue)]" : "bg-[var(--u5-ok)]"
        }`}
        style={{ width: Math.max(6, Math.round(size * 0.45)), height: Math.max(6, Math.round(size * 0.45)) }}
      />
    );
  }

  const common = {
    width: size,
    height: size,
    viewBox: "0 0 20 20",
    fill: "none",
    "aria-hidden": true as const,
    className: "shrink-0",
  };

  switch (brand.id) {
    case "google":
      return (
        <svg {...common}>
          <path d="M17.8 10.2c0-.6-.1-1.2-.2-1.7H10v3.3h4.4c-.2 1-.8 1.9-1.7 2.5v2.1h2.7c1.6-1.5 2.4-3.7 2.4-6.2Z" fill="#4285F4" />
          <path d="M10 18c2.2 0 4.1-.7 5.4-2l-2.7-2.1c-.7.5-1.7.8-2.7.8-2.1 0-3.9-1.4-4.5-3.3H2.7v2.2C4.1 16.3 6.8 18 10 18Z" fill="#34A853" />
          <path d="M5.5 11.4c-.2-.5-.3-1-.3-1.4s.1-1 .3-1.4V6.4H2.7C2.1 7.5 1.8 8.7 1.8 10s.3 2.5.9 3.6l2.8-2.2Z" fill="#FBBC05" />
          <path d="M10 5.2c1.2 0 2.3.4 3.1 1.2l2.3-2.3C14 2.8 12.2 2 10 2 6.8 2 4.1 3.7 2.7 6.4l2.8 2.2c.6-1.9 2.4-3.4 4.5-3.4Z" fill="#EA4335" />
        </svg>
      );

    case "youtube":
      return (
        <svg {...common}>
          <rect x="1.5" y="4" width="17" height="12" rx="3.2" fill="#FF0000" />
          <path d="M8.3 7.3L13.2 10L8.3 12.7V7.3Z" fill="#FFFFFF" />
        </svg>
      );

    case "openai":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#111827" className="dark:fill-[#f3f4f6]" />
          <circle cx="10" cy="10" r="4.4" stroke="#ffffff" className="dark:stroke-[#111827]" strokeWidth="1.6" />
          <path d="M10 5.6V10M13.8 7.8L10 10M13.8 12.2L10 10M10 14.4V10M6.2 12.2L10 10M6.2 7.8L10 10" stroke="#ffffff" className="dark:stroke-[#111827]" strokeWidth="1.25" strokeLinecap="round" />
        </svg>
      );

    case "anthropic":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#D97757" />
          <path d="M7.6 14.2L10.3 5.8H12.1L14.8 14.2H13L12.4 12.1H9.9L9.3 14.2H7.6ZM10.4 10.6H12L11.2 7.8L10.4 10.6ZM5.4 14.2L8.1 5.8H9.7L7 14.2H5.4Z" fill="#FFFFFF" />
        </svg>
      );

    case "cursor":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#18181B" className="dark:fill-[#27272A]" />
          <path d="M10 4.2L15.2 7.2V12.8L10 15.8L4.8 12.8V7.2L10 4.2Z" stroke="#F4F4F5" strokeWidth="1.35" strokeLinejoin="round" />
          <path d="M10 10L15.2 7.2M10 10V15.8M10 10L4.8 7.2" stroke="#F4F4F5" strokeWidth="1.2" strokeLinejoin="round" />
        </svg>
      );

    case "github":
      return (
        <svg {...common}>
          <path
            fillRule="evenodd"
            clipRule="evenodd"
            d="M10 1.8a8.2 8.2 0 0 0-2.6 16c.4.1.6-.2.6-.4v-1.5c-2.3.5-2.8-1-2.8-1-.4-1-.9-1.2-.9-1.2-.8-.5.1-.5.1-.5.8.1 1.3.9 1.3.9.7 1.3 1.9.9 2.4.7.1-.5.3-.9.5-1.1-1.8-.2-3.8-.9-3.8-4.1 0-.9.3-1.6.9-2.2-.1-.2-.4-1 .1-2.2 0 0 .7-.2 2.3.9a7.9 7.9 0 0 1 4.1 0c1.6-1.1 2.3-.9 2.3-.9.5 1.2.2 2 .1 2.2.5.6.9 1.3.9 2.2 0 3.2-2 3.9-3.8 4.1.3.3.6.8.6 1.5v2.3c0 .2.2.5.6.4A8.2 8.2 0 0 0 10 1.8Z"
            fill="#181717"
            className="dark:fill-[#F3F4F6]"
          />
        </svg>
      );

    case "telegram":
      return (
        <svg {...common}>
          <circle cx="10" cy="10" r="8.5" fill="#26A5E4" />
          <path d="M14.4 6.5L12.8 14.1c-.1.5-.4.7-.9.4l-2.5-1.8-1.2 1.2c-.1.1-.3.3-.5.3l.2-2.6 4.7-4.3c.2-.2 0-.3-.3-.1L6.5 10.8 4 10c-.5-.2-.5-.5.1-.8l9.6-3.7c.5-.2.9.1.7 1Z" fill="#FFFFFF" />
        </svg>
      );

    case "apple":
      return (
        <svg {...common}>
          <path
            d="M13.5 10.4c0-1.6 1.3-2.4 1.4-2.5-.8-1.1-2-1.3-2.4-1.3-1-.1-2 .6-2.5.6s-1.3-.6-2.2-.6c-1.1 0-2.2.7-2.8 1.7-1.2 2.1-.3 5.2.8 6.9.6.8 1.2 1.8 2.1 1.7.8 0 1.2-.5 2.2-.5s1.3.5 2.2.5c.9 0 1.5-.8 2.1-1.7.7-1 .9-1.9 1-2-.1 0-1.9-.7-1.9-2.8ZM11.8 5.4c.5-.6.8-1.4.7-2.2-.7 0-1.5.5-2 1-.4.5-.8 1.3-.7 2.1.8.1 1.6-.4 2-.9Z"
            fill="#111827"
            className="dark:fill-[#F3F4F6]"
          />
        </svg>
      );

    case "microsoft":
      return (
        <svg {...common}>
          <rect x="2.5" y="2.5" width="6.8" height="6.8" rx="0.8" fill="#F25022" />
          <rect x="10.7" y="2.5" width="6.8" height="6.8" rx="0.8" fill="#7FBA00" />
          <rect x="2.5" y="10.7" width="6.8" height="6.8" rx="0.8" fill="#00A4EF" />
          <rect x="10.7" y="10.7" width="6.8" height="6.8" rx="0.8" fill="#FFB900" />
        </svg>
      );

    case "cloudflare":
      return (
        <svg {...common}>
          <path d="M14.8 13.8H5.6a3 3 0 0 1-.4-5.9A4.2 4.2 0 0 1 13.1 7a2.8 2.8 0 0 1 1.7 5.3v1.5Z" fill="#F38020" />
          <path d="M15.4 9.5a2.4 2.4 0 0 1 2.1 2.4 2.2 2.2 0 0 1-2.2 1.9h-1.8" fill="#FAAE40" />
        </svg>
      );

    case "x":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#111827" className="dark:fill-[#F3F4F6]" />
          <path d="M11.1 9.2L14.8 5H13.9L10.7 8.6L8.2 5H5.2L9.1 10.6L5.2 15H6.1L9.5 11.2L12.1 15H15.1L11.1 9.2ZM9.9 10.6L9.5 10L6.4 5.7H7.8L10.2 9.1L10.6 9.7L13.9 14.3H12.5L9.9 10.6Z" fill="#FFFFFF" className="dark:fill-[#111827]" />
        </svg>
      );

    case "discord":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#5865F2" />
          <path d="M13.8 6.8a9 9 0 0 0-2.2-.7l-.3.6a8 8 0 0 0-2.6 0l-.3-.6a9 9 0 0 0-2.2.7C4.8 9 4.4 11.1 4.6 13.2a9 9 0 0 0 2.7 1.4l.6-1a6 6 0 0 1-.9-.4l.2-.2a6.4 6.4 0 0 0 5.6 0l.2.2c-.3.2-.6.3-.9.4l.6 1a9 9 0 0 0 2.7-1.4c.3-2.4-.4-4.5-1.6-6.4ZM8.2 11.8c-.5 0-.9-.5-.9-1s.4-1 .9-1 .9.5.9 1-.4 1-.9 1Zm3.6 0c-.5 0-.9-.5-.9-1s.4-1 .9-1 .9.5.9 1-.4 1-.9 1Z" fill="#FFFFFF" />
        </svg>
      );

    case "spotify":
      return (
        <svg {...common}>
          <circle cx="10" cy="10" r="8.5" fill="#1DB954" />
          <path d="M6 8.3c2.5-.7 5.5-.6 8 .5M6.6 10.7c2-.5 4.4-.4 6.5.5M7.2 13c1.6-.4 3.5-.3 5 .4" stroke="#FFFFFF" strokeWidth="1.4" strokeLinecap="round" />
        </svg>
      );

    case "netflix":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#141414" />
          <path d="M6.8 15V5H8.6L11.4 11.4V5H13.2V15H11.4L8.6 8.6V15H6.8Z" fill="#E50914" />
        </svg>
      );

    case "reddit":
      return (
        <svg {...common}>
          <circle cx="10" cy="10" r="8.5" fill="#FF4500" />
          <ellipse cx="10" cy="11.2" rx="4.6" ry="3.2" fill="#FFFFFF" />
          <circle cx="8.3" cy="10.8" r="0.85" fill="#FF4500" />
          <circle cx="11.7" cy="10.8" r="0.85" fill="#FF4500" />
          <path d="M10 8L10.9 5.5L13.1 6" stroke="#FFFFFF" strokeWidth="1.2" strokeLinecap="round" strokeLinejoin="round" />
          <circle cx="13.5" cy="6.1" r="0.9" fill="#FFFFFF" />
        </svg>
      );

    case "tencent":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#07C160" />
          <ellipse cx="8.6" cy="9.2" rx="4.1" ry="3.3" fill="#FFFFFF" />
          <ellipse cx="12.2" cy="11.6" rx="3.2" ry="2.6" fill="#FFFFFF" fillOpacity="0.92" />
          <circle cx="7.4" cy="8.8" r="0.65" fill="#07C160" />
          <circle cx="9.8" cy="8.8" r="0.65" fill="#07C160" />
        </svg>
      );

    case "bytedance":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#325AB4" />
          <rect x="4.8" y="6.8" width="2" height="7.4" rx="1" fill="#3C8CFF" />
          <rect x="7.8" y="8.8" width="2" height="5.4" rx="1" fill="#00C8D2" />
          <rect x="10.8" y="7.6" width="2" height="6.6" rx="1" fill="#46D6B0" />
          <rect x="13.8" y="5.4" width="2" height="8.8" rx="1" fill="#7CE8D8" />
        </svg>
      );

    case "xiaomi":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="5.2" fill="#FF6900" />
          <path d="M5.4 13.5V7.3h4.2c1.1 0 1.8.6 1.8 1.7v4.5H9.8V9.2c0-.4-.2-.6-.6-.6H7v4.9H5.4ZM12.8 7.3h1.7v6.2h-1.7V7.3ZM8 10h1.1v3.5H8V10Z" fill="#FFFFFF" />
        </svg>
      );

    case "bilibili":
      return (
        <svg {...common}>
          <rect x="2.2" y="5.2" width="15.6" height="11.2" rx="3" fill="#FB7299" />
          <path d="M6.8 3L8.7 5.2M13.2 3L11.3 5.2" stroke="#FB7299" strokeWidth="1.6" strokeLinecap="round" />
          <rect x="6" y="9" width="2" height="2.8" rx="0.9" fill="#FFFFFF" />
          <rect x="12" y="9" width="2" height="2.8" rx="0.9" fill="#FFFFFF" />
        </svg>
      );

    case "alibaba":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#FF6A00" />
          <path d="M5.5 10h9M7.2 7.2c-1.4.6-2.2 1.6-2.2 2.8s.8 2.2 2.2 2.8M12.8 7.2c1.4.6 2.2 1.6 2.2 2.8s-.8 2.2-2.2 2.8" stroke="#FFFFFF" strokeWidth="1.6" strokeLinecap="round" />
        </svg>
      );

    case "datadog":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#632CA6" />
          <path d="M6.2 13.5V6.5h2.5c2 0 3.3 1.3 3.3 3.5s-1.3 3.5-3.3 3.5H6.2Zm1.7-1.5h.7c1 0 1.7-.7 1.7-2s-.7-2-1.7-2h-.7v4Z" fill="#FFFFFF" />
          <circle cx="13.8" cy="12.6" r="1.1" fill="#C4B5FD" />
        </svg>
      );

    case "posthog":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#1D4AFF" />
          <path d="M5.5 12.8c.5-2.6 2.3-4.6 4.8-4.6 2.2 0 3.8 1.5 4.2 3.8H5.5Z" fill="#F9BD2B" />
          <circle cx="12.2" cy="10.2" r="0.9" fill="#111827" />
        </svg>
      );

    case "vercel":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#111827" className="dark:fill-[#F3F4F6]" />
          <path d="M10 5.3L14.8 13.6H5.2L10 5.3Z" fill="#FFFFFF" className="dark:fill-[#111827]" />
        </svg>
      );

    case "docker":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#0DB7ED" />
          <rect x="5" y="9" width="2.2" height="2" rx="0.4" fill="#FFFFFF" />
          <rect x="7.8" y="9" width="2.2" height="2" rx="0.4" fill="#FFFFFF" />
          <rect x="10.6" y="9" width="2.2" height="2" rx="0.4" fill="#FFFFFF" />
          <rect x="7.8" y="6.4" width="2.2" height="2" rx="0.4" fill="#FFFFFF" />
          <path d="M4.5 11.6h10.8c-.4 2-2 3.2-4.8 3.2-3 0-5.4-1-6-3.2Z" fill="#FFFFFF" />
        </svg>
      );

    case "aws":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#232F3E" />
          <path d="M5.2 12.2c2.8 1.8 6.8 1.8 9.6 0M13.5 11.6l1.7.4-.6 1.6" stroke="#FF9900" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" />
          <path d="M7 9.8L8.4 6.2L9.8 9.8M11 6.4L12.1 9.6L13.2 6.4" stroke="#FFFFFF" strokeWidth="1.35" strokeLinecap="round" strokeLinejoin="round" />
        </svg>
      );

    case "npm":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4" fill="#CB3837" />
          <path d="M5 14V6h10v8h-2.5V8.5H10V14H5Z" fill="#FFFFFF" />
        </svg>
      );

    case "notion":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4" fill="#FFFFFF" stroke="#18181B" strokeWidth="1.2" />
          <path d="M6.8 14V6.2H8.4L11.7 11.2V6.2H13.3V14H11.8L8.4 8.9V14H6.8Z" fill="#18181B" />
        </svg>
      );

    case "figma":
      return (
        <svg {...common}>
          <circle cx="8.2" cy="5.5" r="2.3" fill="#F24E1E" />
          <circle cx="11.8" cy="5.5" r="2.3" fill="#FF7262" />
          <circle cx="8.2" cy="10" r="2.3" fill="#A259FF" />
          <circle cx="11.8" cy="10" r="2.3" fill="#1ABCFE" />
          <circle cx="8.2" cy="14.5" r="2.3" fill="#0ACF83" />
        </svg>
      );

    case "linear":
      return (
        <svg {...common}>
          <circle cx="10" cy="10" r="8" fill="#5E6AD2" />
          <path d="M5.6 11.4L8.6 14.4M5.4 8.6L11.4 14.6M7.2 6.4L13.6 12.8" stroke="#FFFFFF" strokeWidth="1.4" strokeLinecap="round" />
        </svg>
      );

    case "steam":
      return (
        <svg {...common}>
          <circle cx="10" cy="10" r="8.5" fill="#1B2838" />
          <circle cx="12.2" cy="7.8" r="2.4" stroke="#FFFFFF" strokeWidth="1.4" />
          <circle cx="7.4" cy="12.6" r="1.8" fill="#FFFFFF" />
          <path d="M8.7 11.3L10.7 9.3" stroke="#FFFFFF" strokeWidth="1.6" strokeLinecap="round" />
        </svg>
      );

    case "tailscale":
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#1F2937" />
          <circle cx="6.2" cy="6.2" r="1.2" fill="#9CA3AF" />
          <circle cx="10" cy="6.2" r="1.2" fill="#9CA3AF" />
          <circle cx="13.8" cy="6.2" r="1.2" fill="#9CA3AF" />
          <circle cx="6.2" cy="10" r="1.2" fill="#FFFFFF" />
          <circle cx="10" cy="10" r="1.2" fill="#FFFFFF" />
          <circle cx="13.8" cy="10" r="1.2" fill="#FFFFFF" />
          <circle cx="10" cy="13.8" r="1.2" fill="#FFFFFF" />
        </svg>
      );

    case "homelab":
    default:
      return (
        <svg {...common}>
          <rect x="1.5" y="1.5" width="17" height="17" rx="4.5" fill="#006FFF" />
          <path d="M6.4 5.5H8.4V9.1H11.6V5.5H13.6V14.5H11.6V10.9H8.4V14.5H6.4V5.5Z" fill="#FFFFFF" />
        </svg>
      );
  }
}
