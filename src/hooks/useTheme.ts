import { useCallback, useEffect, useLayoutEffect, useState } from "react";
import { safeLocalSet } from "../lib/storage";
import {
  THEME_STORAGE_KEY,
  applyDocumentTheme,
  getSystemDark,
  readThemePreference,
  resolveDark,
  type ThemePreference,
} from "../utils/theme";

export function useTheme(surfaceColor?: string) {
  const [themePref, setThemePref] = useState<ThemePreference>(() => readThemePreference());
  const [systemDark, setSystemDark] = useState<boolean>(() => getSystemDark());
  const dark = resolveDark(themePref, systemDark);

  useEffect(() => {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") return;
    const mq = window.matchMedia("(prefers-color-scheme: dark)");
    const onChange = (e: MediaQueryListEvent) => setSystemDark(e.matches);
    setSystemDark(mq.matches);
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);

  useLayoutEffect(() => {
    applyDocumentTheme(dark, surfaceColor);
    safeLocalSet(THEME_STORAGE_KEY, themePref);
  }, [dark, themePref, surfaceColor]);

  const toggleTheme = useCallback(() => {
    setThemePref((prev) => (resolveDark(prev, getSystemDark()) ? "light" : "dark"));
  }, []);

  return { themePref, setThemePref, dark, toggleTheme };
}
