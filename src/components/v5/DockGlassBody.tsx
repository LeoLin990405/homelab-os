import { useEffect, useRef } from "react";
import { followGlass, GlassLayer, type GlassOptics } from "../../../vendor/liquid-glass/glass-layer";
import GlassLens from "../../../vendor/liquid-glass/glass-lens";

/**
 * After the tab bar of iOS: what lies behind stays legible but dimmed, and only a narrow rim bends it, so far that it folds over.
 * No shading of its own, only a hairline of light on the edge.
 */
const OPTICS: GlassOptics = {
  bendMode: "bezel",
  bendDepth: 0.3,
  refraction: 3.6,
  dispersion: 0.15,
  rimShine: 0.35,
  rim: 0.35,
  fresnel: 0,
  inner: 0,
  reflection: 0,
  caustic: 0,
  mirror: 0.4,
  saturation: 1.3,
  frostEdge: 0.3,
  shadow: 0.7,
  outlineColor: "black",
  outlineAlpha: 0.16,
  outlineWidth: 0.6,
  // Its colour is `--glass-tint` on the dock.
  dark: { tint: 0.62, outlineAlpha: 0 },
};

/** The glass bends a picture of the page. A scroll renews it by itself; a change of the page (live data) renews it at most this often. */
const REFRESH_MS = 400;

function useFreshBackdrop(anchor: React.RefObject<HTMLElement | null>) {
  useEffect(() => {
    const host = anchor.current?.parentElement;
    const page = document.querySelector("main");
    if (!host || !page) return;
    let timer = 0;
    const watch = new MutationObserver(() => {
      timer ||= window.setTimeout(() => {
        timer = 0;
        host.dispatchEvent(new Event("glass-measure"));
      }, REFRESH_MS);
    });
    watch.observe(page, { subtree: true, childList: true, characterData: true, attributes: true });
    return () => {
      watch.disconnect();
      window.clearTimeout(timer);
    };
  }, [anchor]);
}

export default function DockGlassBody({ value, collapsed }: { value: string; collapsed: boolean }) {
  const anchor = useRef<HTMLSpanElement>(null);
  useFreshBackdrop(anchor);
  useEffect(() => {
    // The dock shrinks and grows with a CSS transition: the glass follows it frame by frame.
    if (anchor.current?.parentElement) followGlass(anchor.current.parentElement);
  }, [collapsed]);
  return (
    <>
      <GlassLayer tint={0.55} blur={1.1} swell={false} optics={OPTICS} />
      <span ref={anchor} hidden />
      <GlassLens value={value} orientation="horizontal" disabled={collapsed} />
    </>
  );
}
