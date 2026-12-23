/**
 * HomeLab OS Unified Kubai Icon System (Tree-Shakable, Hierarchical)
 *
 * Visual Hierarchy Rules:
 *   - Primary CTA buttons & active navigation tabs: variant="fill" (solid filled glyph)
 *   - Section headers, category emblems, hub cards: variant="line-duo" (tinted subtle fill + crisp line)
 *   - Secondary/auxiliary buttons, inactive navigation, table/list utility actions: variant="outline" (pure stroke line)
 */
import React, { useEffect, useId, useRef } from "react";
import type { KubaiIconComponent, KubaiIconProps } from "kubai-icons-react";

import KActivity from "kubai-icons-react/line/icons/activity";
import KArchive from "kubai-icons-react/line/icons/archive";
import KArrowDown from "kubai-icons-react/line/icons/arrow-down";
import KArrowLeft from "kubai-icons-react/line/icons/arrow-left";
import KArrowRight from "kubai-icons-react/line/icons/arrow-right";
import KArrowUp from "kubai-icons-react/line/icons/arrow-up";
import KArrowUpRight from "kubai-icons-react/line/icons/arrow-up-right";
import KBell from "kubai-icons-react/line/icons/bell";
import KCheck from "kubai-icons-react/line/icons/check";
import KCheckbox from "kubai-icons-react/line/icons/checkbox";
import KChevronDown from "kubai-icons-react/line/icons/chevron-down";
import KChevronLeft from "kubai-icons-react/line/icons/chevron-left";
import KChevronRight from "kubai-icons-react/line/icons/chevron-right";
import KChevronsUpDown from "kubai-icons-react/line/icons/chevrons-up-down";
import KCircleAlert from "kubai-icons-react/line/icons/circle-alert";
import KCircleCheck from "kubai-icons-react/line/icons/circle-check";
import KCircleX from "kubai-icons-react/line/icons/circle-x";
import KClock from "kubai-icons-react/line/icons/clock";
import KCloud from "kubai-icons-react/line/icons/cloud";
import KCode from "kubai-icons-react/line/icons/code";
import KContainer from "kubai-icons-react/line/icons/container";
import KCopy from "kubai-icons-react/line/icons/copy";
import KCpu from "kubai-icons-react/line/icons/cpu";
import KCube from "kubai-icons-react/line/icons/cube";
import KDownload from "kubai-icons-react/line/icons/download";
import KExternalLink from "kubai-icons-react/line/icons/external-link";
import KEye from "kubai-icons-react/line/icons/eye";
import KEyeOff from "kubai-icons-react/line/icons/eye-off";
import KFile from "kubai-icons-react/line/icons/file";
import KFileCode from "kubai-icons-react/line/icons/file-code";
import KFileText from "kubai-icons-react/line/icons/file-text";
import KFilm from "kubai-icons-react/line/icons/film";
import KFolder from "kubai-icons-react/line/icons/folder";
import KFolderInput from "kubai-icons-react/line/icons/folder-input";
import KFolderOpen from "kubai-icons-react/line/icons/folder-open";
import KFolderPlus from "kubai-icons-react/line/icons/folder-plus";
import KGamepad from "kubai-icons-react/line/icons/gamepad";
import KGitBranch from "kubai-icons-react/line/icons/git-branch";
import KGlobe from "kubai-icons-react/line/icons/globe";
import KGrid from "kubai-icons-react/line/icons/grid";
import KHardDrive from "kubai-icons-react/line/icons/hard-drive";
import KHistory from "kubai-icons-react/line/icons/history";
import KImage from "kubai-icons-react/line/icons/image";
import KKeyboard from "kubai-icons-react/line/icons/keyboard";
import KLaptop from "kubai-icons-react/line/icons/laptop";
import KLock from "kubai-icons-react/line/icons/lock";
import KMessagesSquare from "kubai-icons-react/line/icons/messages-square";
import KMinus from "kubai-icons-react/line/icons/minus";
import KMoreHorizontal from "kubai-icons-react/line/icons/more-horizontal";
import KMusic from "kubai-icons-react/line/icons/music";
import KNetwork from "kubai-icons-react/line/icons/network";
import KPause from "kubai-icons-react/line/icons/pause";
import KPencil from "kubai-icons-react/line/icons/pencil";
import KPlay from "kubai-icons-react/line/icons/play";
import KPlus from "kubai-icons-react/line/icons/plus";
import KPower from "kubai-icons-react/line/icons/power";
import KRadio from "kubai-icons-react/line/icons/radio";
import KRotateCw from "kubai-icons-react/line/icons/rotate-cw";
import KSearch from "kubai-icons-react/line/icons/search";
import KServer from "kubai-icons-react/line/icons/server";
import KSettings from "kubai-icons-react/line/icons/settings";
import KShare2 from "kubai-icons-react/line/icons/share-2";
import KShield from "kubai-icons-react/line/icons/shield";
import KShieldAlert from "kubai-icons-react/line/icons/shield-alert";
import KShieldCheck from "kubai-icons-react/line/icons/shield-check";
import KSliders from "kubai-icons-react/line/icons/sliders";
import KSquare from "kubai-icons-react/line/icons/square";
import KTrash from "kubai-icons-react/line/icons/trash";
import KTriangleAlert from "kubai-icons-react/line/icons/triangle-alert";
import KUpload from "kubai-icons-react/line/icons/upload";
import KWifi from "kubai-icons-react/line/icons/wifi";
import KX from "kubai-icons-react/line/icons/x";
import KZap from "kubai-icons-react/line/icons/zap";
import KCable from "kubai-icons-react/line/icons/cable";
import KCamera from "kubai-icons-react/line/icons/camera";
import KCoins from "kubai-icons-react/line/icons/coins";
import KCompass from "kubai-icons-react/line/icons/compass";
import KCrosshair from "kubai-icons-react/line/icons/crosshair";
import KFan from "kubai-icons-react/line/icons/fan";
import KKey from "kubai-icons-react/line/icons/key-round";
import KHome from "kubai-icons-react/line/icons/home";
import KLayers from "kubai-icons-react/line/icons/layers";
import KLoader from "kubai-icons-react/line/icons/loader-circle";
import KLocateFixed from "kubai-icons-react/line/icons/locate-fixed";
import KLockOpen from "kubai-icons-react/line/icons/lock-open";
import KMap from "kubai-icons-react/line/icons/map";
import KRadar from "kubai-icons-react/line/icons/radar";
import KRotateCcw from "kubai-icons-react/line/icons/rotate-ccw";
import KRoute from "kubai-icons-react/line/icons/route";
import KSend from "kubai-icons-react/line/icons/send";
import KTv from "kubai-icons-react/line/icons/tv";
import KArrowDownToLine from "kubai-icons-react/line/icons/arrow-down-to-line";

export type UIIconProps = Omit<KubaiIconProps, "variant"> & {
  /**
   * "outline"  = crisp pure stroke line (secondary / auxiliary / inactive)
   * "fill"     = solid filled glyph (primary CTA / active nav / emphasis)
   * "line-duo" = subtle tinted fill + stroke (category / header / card)
   * "solid-tint" = soft tinted solid
   */
  variant?: "outline" | "fill" | "line-duo" | "solid-tint";
};

function makeIcon(Comp: KubaiIconComponent, defaultVariant: UIIconProps["variant"] = "outline") {
  const Wrapped: React.FC<UIIconProps> = ({
    variant = defaultVariant,
    strokeWidth = 1.85,
    trigger = "auto",
    ...rest
  }) => <Comp variant={variant} strokeWidth={strokeWidth} trigger={trigger} {...rest} />;
  Wrapped.displayName = Comp.displayName || "KubaiUI";
  return Wrapped;
}

// Navigation & Module Icons (support dynamic variant={active ? "fill" : "outline"})
export const IconTopology = makeIcon(KShare2);
export const IconNetwork = makeIcon(KNetwork);
export const IconLaptop = makeIcon(KLaptop);
export const IconCpu = makeIcon(KCpu);
export const IconGlobe = makeIcon(KGlobe);
export const IconShieldCheck = makeIcon(KShieldCheck);
export const IconShield = makeIcon(KShield);
export const IconShieldAlert = makeIcon(KShieldAlert);
export const IconActivity = makeIcon(KActivity);
export const IconContainer = makeIcon(KContainer);
export const IconCube = makeIcon(KCube);
export const IconHardDrive = makeIcon(KHardDrive);
export const IconSettings = makeIcon(KSettings);
export const IconGrid = makeIcon(KGrid);

// Primary & Media Control Icons (default to solid fill on primary actions or overrideable)
export const IconPlay = makeIcon(KPlay);
export const IconPause = makeIcon(KPause);
export const IconSquare = makeIcon(KSquare);
export const IconUpload = makeIcon(KUpload);
export const IconZap = makeIcon(KZap);
export const IconPower = makeIcon(KPower);

// Status & Semantic Icons
export const IconCircleAlert = makeIcon(KCircleAlert);
export const IconCircleCheck = makeIcon(KCircleCheck);
export const IconCheckSquare = makeIcon(KCheckbox);
export const IconTriangleAlert = makeIcon(KTriangleAlert);
export const IconCircleX = makeIcon(KCircleX);
export const IconBell = makeIcon(KBell);
export const IconLock = makeIcon(KLock);
export const IconWifi = makeIcon(KWifi);
export const IconRadio = makeIcon(KRadio);

// Secondary / Auxiliary / Utility Icons (crisp pure stroke outline by default)
export const IconSearch = makeIcon(KSearch);
export const IconRefresh = makeIcon(KRotateCw);
export const IconDownload = makeIcon(KDownload);
export const IconTrash = makeIcon(KTrash);
export const IconPlus = makeIcon(KPlus);
export const IconMinus = makeIcon(KMinus);
export const IconCheck = makeIcon(KCheck);
export const IconX = makeIcon(KX);
export const IconPencil = makeIcon(KPencil);
export const IconCopy = makeIcon(KCopy);
export const IconExternalLink = makeIcon(KExternalLink);
export const IconMore = makeIcon(KMoreHorizontal);
export const IconEye = makeIcon(KEye);
export const IconEyeOff = makeIcon(KEyeOff);
export const IconSliders = makeIcon(KSliders);
export const IconClock = makeIcon(KClock);
export const IconHistory = makeIcon(KHistory);

/** Speed test: the page's own dial, open at the bottom, needle at two thirds and fading to the centre. */
export const IconSpeed: React.FC<UIIconProps> = ({ size = 24, className, style }) => {
  const fade = useId();
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" className={className} style={style} aria-hidden="true">
      <linearGradient id={fade} gradientUnits="userSpaceOnUse" x1="11.43" y1="13.87" x2="16.74" y2="8.56">
        <stop offset="0" stopColor="currentColor" stopOpacity={0.1} />
        <stop offset="0.6" stopColor="currentColor" />
      </linearGradient>
      <path d="M5.64 19.66A9 9 0 1 1 18.36 19.66" stroke="currentColor" strokeWidth={2} />
      <path d="M12.46 14.89L17.2 9.02L16.28 8.1L10.41 12.84Z" fill={`url(#${fade})`} />
    </svg>
  );
};

const REWIND: Array<[string, number]> = [["ring", 1], ["hour", 1], ["minute", 2]];

/**
 * Time machine: a clock whose rim is nine arcs from twelve on, each shorter than the one before,
 * the last a dot. Pointing at the control around it turns the hands back, to the same pose.
 */
export const IconTimeMachine: React.FC<UIIconProps> = ({ size = 24, strokeWidth = 1.85, className, style }) => {
  const svg = useRef<SVGSVGElement>(null);
  useEffect(() => {
    const host = svg.current?.closest("button, a");
    if (!host) return;
    const rewind = () => {
      if (window.matchMedia?.("(prefers-reduced-motion: reduce)").matches) return;
      for (const [part, turns] of REWIND) {
        const el = svg.current?.querySelector(`[data-part="${part}"]`);
        // Runs to its end even when the pointer leaves, so the hands never jump.
        if (!el?.animate || el.getAnimations().length > 0) continue;
        el.animate([{ transform: "rotate(0deg)" }, { transform: `rotate(${-360 * turns}deg)` }], {
          duration: 1200,
          easing: "cubic-bezier(0.45, 0, 0.2, 1)",
        });
      }
    };
    host.addEventListener("pointerenter", rewind);
    return () => host.removeEventListener("pointerenter", rewind);
  }, []);
  const pivot: React.CSSProperties = { transformBox: "view-box", transformOrigin: "50% 50%" };
  return (
    <svg ref={svg} width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={strokeWidth}
      strokeLinecap="round" className={className} style={style} aria-hidden="true">
      <path data-part="ring" style={pivot} strokeWidth={1.75} d="M12.87 3.04A9 9 0 0 1 19.91 7.72M20.94 10.92A9 9 0 0 1 19.54 16.92M17.2 19.34A9 9 0 0 1 13.15 20.93M9.79 20.72A9 9 0 0 1 7.07 19.53M4.65 17.19A9 9 0 0 1 3.73 15.55M3 12.26A9 9 0 0 1 3.04 11.16M3.97 7.93A9 9 0 0 1 4.2 7.51M6.39 4.96A9 9 0 0 1 6.52 4.86M9.52 3.35h.01" />
      <path data-part="minute" style={pivot} d="M12 12V7" />
      <path data-part="hour" style={pivot} d="M12 12l3 2" />
    </svg>
  );
};
export const IconGitBranch = makeIcon(KGitBranch);

// Directional & Chevrons
export const IconArrowLeft = makeIcon(KArrowLeft);
export const IconArrowRight = makeIcon(KArrowRight);
export const IconArrowUp = makeIcon(KArrowUp);
export const IconArrowDown = makeIcon(KArrowDown);
export const IconArrowUpRight = makeIcon(KArrowUpRight);
export const IconChevronLeft = makeIcon(KChevronLeft);
export const IconChevronRight = makeIcon(KChevronRight);
export const IconChevronDown = makeIcon(KChevronDown);
export const IconChevronsUpDown = makeIcon(KChevronsUpDown);

// Files, Folders & Category Emblems
export const IconFolder = makeIcon(KFolder);
export const IconFolderInput = makeIcon(KFolderInput);
export const IconFolderOpen = makeIcon(KFolderOpen);
export const IconFolderPlus = makeIcon(KFolderPlus);
export const IconFile = makeIcon(KFile);
export const IconFileCode = makeIcon(KFileCode);
export const IconFileText = makeIcon(KFileText);
export const IconKeyboard = makeIcon(KKeyboard);
export const IconImage = makeIcon(KImage);
export const IconFilm = makeIcon(KFilm);
export const IconMusic = makeIcon(KMusic);
export const IconArchive = makeIcon(KArchive);
export const IconHome = makeIcon(KHome);
export const IconCloud = makeIcon(KCloud);
export const IconServer = makeIcon(KServer);
export const IconCode = makeIcon(KCode);
export const IconGamepad = makeIcon(KGamepad);
export const IconMessages = makeIcon(KMessagesSquare);

// Topology, tools & policy glyphs
export const IconCable = makeIcon(KCable);
export const IconCamera = makeIcon(KCamera);
export const IconCoins = makeIcon(KCoins);
export const IconCompass = makeIcon(KCompass);
export const IconCrosshair = makeIcon(KCrosshair);
export const IconFan = makeIcon(KFan);
export const IconKey = makeIcon(KKey);
export const IconLayers = makeIcon(KLayers);
export const IconLoader = makeIcon(KLoader);
export const IconLocateFixed = makeIcon(KLocateFixed);
export const IconLockOpen = makeIcon(KLockOpen);
export const IconMap = makeIcon(KMap);
export const IconRadar = makeIcon(KRadar);
export const IconRotateCcw = makeIcon(KRotateCcw);
export const IconRoute = makeIcon(KRoute);
export const IconSend = makeIcon(KSend);
export const IconTv = makeIcon(KTv);
export const IconArrowDownToLine = makeIcon(KArrowDownToLine);
