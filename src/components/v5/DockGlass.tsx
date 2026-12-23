import { lazy, Suspense, useEffect, useState } from "react";

// Liquid Glass UI (MIT, vendor/liquid-glass): WebGL glass for the phone's bottom navigation only, so it stays out of the main bundle.
// If it cannot load, the CSS look of the dock and its flat highlight stay as they are.
const DockGlassBody = lazy(() =>
  import("./DockGlassBody").catch((err: unknown) => {
    console.warn("[dock] liquid glass unavailable:", err);
    return { default: () => <></> };
  }),
);

/** First child of the tab list, which carries `data-glass-host`. The selected tab holds the `data-glass-highlight` element. */
export function DockGlass({ value, collapsed }: { value: string; collapsed: boolean }) {
  const [ready, setReady] = useState(false);
  useEffect(() => {
    // The page's own data comes first: compiling the shader can wait.
    const timer = window.setTimeout(() => setReady(true), 600);
    return () => window.clearTimeout(timer);
  }, []);
  if (!ready) return null;
  return (
    <Suspense fallback={null}>
      <DockGlassBody value={value} collapsed={collapsed} />
    </Suspense>
  );
}
