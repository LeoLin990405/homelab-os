export type ThemePreference = "system" | "light" | "dark";

export const THEME_STORAGE_KEY = "homelab-theme";

export const THEME_SURFACE = {
  light: {
    app: "#f4f5f7",
    desktop: "#ffffff",
    topbar: "#ffffff",
  },
  dark: {
    app: "#0d0e11",
    desktop: "#0d0e11",
    topbar: "#121316",
  },
} as const;

export function readThemePreference(): ThemePreference {
  try {
    const raw = localStorage.getItem(THEME_STORAGE_KEY);
    if (raw === "dark" || raw === "light" || raw === "system") return raw;
  } catch (err) {
    console.warn("[theme] failed to read preference:", err);
  }
  return "system";
}

export function getSystemDark(): boolean {
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false;
  return window.matchMedia("(prefers-color-scheme: dark)").matches;
}

export function resolveDark(pref: ThemePreference, systemDark: boolean): boolean {
  return pref === "system" ? systemDark : pref === "dark";
}

export function isStandalonePwa(): boolean {
  if (typeof window === "undefined") return false;
  const nav = window.navigator as Navigator & { standalone?: boolean };
  return (
    nav.standalone === true ||
    (typeof window.matchMedia === "function" && window.matchMedia("(display-mode: standalone)").matches)
  );
}

/**
 * Synchronizes document root class, color-scheme, and <meta name="theme-color">
 * while leaving page background colors strictly to CSS tokens in src/index.css.
 */
export function applyDocumentTheme(isDark: boolean, surfaceColor?: string): void {
  if (typeof document === "undefined") return;
  const tokens = isDark ? THEME_SURFACE.dark : THEME_SURFACE.light;
  const scheme = isDark ? "dark" : "light";
  const isDesktop =
    typeof window !== "undefined" &&
    typeof window.matchMedia === "function" &&
    window.matchMedia("(min-width: 768px)").matches;
  const resolvedThemeColor = surfaceColor || (isDesktop ? tokens.desktop : tokens.app);

  const root = document.documentElement;
  root.classList.toggle("dark", isDark);
  root.style.colorScheme = scheme;

  let schemeMeta = document.querySelector('meta[name="color-scheme"]');
  if (!schemeMeta) {
    schemeMeta = document.createElement("meta");
    schemeMeta.setAttribute("name", "color-scheme");
    document.head.appendChild(schemeMeta);
  }
  schemeMeta.setAttribute("content", scheme);

  // Replace meta[name="theme-color"] cleanly so WebKit UIProcess re-reads it on live toggle
  const existing = document.querySelectorAll('meta[name="theme-color"]');
  existing.forEach((node) => node.remove());
  const nextMeta = document.createElement("meta");
  nextMeta.setAttribute("name", "theme-color");
  nextMeta.setAttribute("content", resolvedThemeColor);
  document.head.appendChild(nextMeta);
}
