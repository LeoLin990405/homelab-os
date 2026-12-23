import {
  IconArrowDownToLine as ArrowDownToLine,
  IconCode as Code2,
  IconCoins as Coins,
  IconCompass as Compass,
  IconFilm as Film,
  IconGamepad as Gamepad2,
  IconHome as Home,
  IconLayers as Layers,
  IconMusic as Music,
  IconRoute as Route,
  IconSend as Send,
  IconServer as Server,
  IconShield as Shield,
  IconZap as Zap,
} from "../../components/v5/KubaiIcons";
import { cleanPolicyGroupName } from "./ProxyHelpers";

function BrandSvg({ children }: { children: React.ReactNode }) {
  return (
    <svg
      width={15}
      height={15}
      viewBox="0 0 20 20"
      fill="none"
      aria-hidden="true"
      className="shrink-0"
    >
      {children}
    </svg>
  );
}

function renderGroupGlyph(name: string) {
  const hay = `${name} ${cleanPolicyGroupName(name)}`.toLowerCase();
  const iconProps = { size: 15, strokeWidth: 1.85, className: "shrink-0", "aria-hidden": true as const };

  // Brand-specific monochrome vector logos (currentColor, zero multi-color clutter)
  if (/chatgpt|openai/.test(hay)) {
    return (
      <BrandSvg>
        <circle cx="10" cy="10" r="6.4" stroke="currentColor" strokeWidth="1.7" />
        <path
          d="M10 3.6V10M15.5 6.8L10 10M15.5 13.2L10 10M10 16.4V10M4.5 13.2L10 10M4.5 6.8L10 10"
          stroke="currentColor"
          strokeWidth="1.4"
          strokeLinecap="round"
        />
      </BrandSvg>
    );
  }
  if (/claude|anthropic/.test(hay)) {
    return (
      <BrandSvg>
        <path
          d="M8.3 15.2L11.4 4.8H13.5L16.6 15.2H14.5L13.8 12.7H10.9L10.2 15.2H8.3ZM11.4 11H13.3L12.35 7.5L11.4 11ZM3.4 15.2L6.5 4.8H8.4L5.3 15.2H3.4Z"
          fill="currentColor"
        />
      </BrandSvg>
    );
  }
  if (/apple|icloud|appstore|苹果/.test(hay)) {
    return (
      <BrandSvg>
        <path
          d="M13.9 10.4c0-1.7 1.4-2.6 1.5-2.7-.8-1.2-2.1-1.4-2.6-1.4-1.1-.1-2.1.6-2.7.6s-1.4-.6-2.4-.6c-1.2 0-2.3.7-3 1.8-1.3 2.2-.3 5.6.9 7.4.6.9 1.3 1.9 2.2 1.8.9 0 1.3-.6 2.4-.6s1.4.6 2.4.6c1 0 1.6-.9 2.2-1.8.7-1.1 1-2.1 1-2.2-.1 0-1.9-.8-1.9-2.9ZM12 5c.5-.6.9-1.5.8-2.4-.8 0-1.7.5-2.2 1.1-.5.5-.9 1.4-.8 2.3.9.1 1.7-.4 2.2-1Z"
          fill="currentColor"
        />
      </BrandSvg>
    );
  }
  if (/microsoft|onedrive|office|windows|微软/.test(hay)) {
    return (
      <BrandSvg>
        <rect x="2.6" y="2.6" width="6.6" height="6.6" rx="1" fill="currentColor" />
        <rect x="10.8" y="2.6" width="6.6" height="6.6" rx="1" fill="currentColor" opacity="0.82" />
        <rect x="2.6" y="10.8" width="6.6" height="6.6" rx="1" fill="currentColor" opacity="0.82" />
        <rect x="10.8" y="10.8" width="6.6" height="6.6" rx="1" fill="currentColor" opacity="0.65" />
      </BrandSvg>
    );
  }
  if (/google|gemini|谷歌/.test(hay)) {
    return (
      <BrandSvg>
        <path
          d="M17.4 10.2c0-.6-.1-1.1-.2-1.6H10.1v3.1h4.1c-.2 1-.8 1.9-1.7 2.4-.7.5-1.6.8-2.6.8-2.1 0-3.9-1.4-4.5-3.4-.2-.5-.3-1-.3-1.5s.1-1 .3-1.5c.6-2 2.4-3.4 4.5-3.4 1.2 0 2.2.4 3 1.2l2.1-2.1C13.7 2.9 12 2.2 10.1 2.2c-3.1 0-5.8 1.8-7.1 4.4-.6 1-.9 2.2-.9 3.4s.3 2.4.9 3.4c1.3 2.6 4 4.4 7.1 4.4 2.1 0 3.9-.7 5.2-1.9 1.4-1.3 2.1-3.3 2.1-5.7Z"
          fill="currentColor"
        />
      </BrandSvg>
    );
  }

  // Distinct semantic icons for every non-brand policy group (zero collisions)
  if (/download|\b(bt|pt)\b|aria|下载/.test(hay)) {
    return <ArrowDownToLine {...iconProps} />;
  }
  if (/crypto|btc|eth|binance|okx|coin|币|链|金融/.test(hay)) {
    return <Coins {...iconProps} />;
  }
  if (/core|auto|speed|fast|low-latency|fallback|url-test|自动|测速|核心/.test(hay)) {
    return <Zap {...iconProps} />;
  }
  if (/bulk|pool|backup|node|relay|大流量|备用|线路/.test(hay)) {
    return <Server {...iconProps} />;
  }
  if (/github|dev|code|docker|scholar|开发|代码|学术/.test(hay)) {
    return <Code2 {...iconProps} />;
  }
  if (/media|video|stream|youtube|netflix|disney|bilibili|tiktok|emby|流媒体|影视|视频/.test(hay)) {
    return <Film {...iconProps} />;
  }
  if (/music|spotify|音乐|音频/.test(hay)) {
    return <Music {...iconProps} />;
  }
  if (/telegram|discord|twitter|social|whatsapp|chat|电报|社交|通讯/.test(hay)) {
    return <Send {...iconProps} />;
  }
  if (/game|gaming|steam|playstation|xbox|nintendo|游戏/.test(hay)) {
    return <Gamepad2 {...iconProps} />;
  }
  if (/reject|block|adblock|adguard|privacy|shield|拦截|广告|过滤/.test(hay)) {
    return <Shield {...iconProps} />;
  }
  if (/direct|domestic|local|lan|home|直连|国内|内网|家庭/.test(hay)) {
    return <Home {...iconProps} />;
  }
  if (/final|match|兜底|漏网/.test(hay)) {
    return <Route {...iconProps} />;
  }
  if (/proxy|global|select|代理|国外|海外/.test(hay)) {
    return <Compass {...iconProps} />;
  }
  return <Layers {...iconProps} />;
}

export function PolicyGroupIcon({
  name,
  active = false,
  compact = false,
}: {
  name: string;
  active?: boolean;
  compact?: boolean;
}) {
  return (
    <span
      aria-hidden="true"
      className={`inline-flex shrink-0 items-center justify-center rounded-[var(--u5-r-sm)] transition-colors ${
        compact ? "h-7 w-7" : "h-7 w-7"
      } ${
        active
          ? "bg-[var(--u5-blue-soft)] text-[var(--u5-blue)]"
          : "bg-[var(--u5-subtle)] text-[var(--u5-ink-2)]"
      }`}
    >
      {renderGroupGlyph(name)}
    </span>
  );
}
