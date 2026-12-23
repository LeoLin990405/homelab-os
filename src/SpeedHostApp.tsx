import { tr } from "./i18n/index.ts";
import { Suspense, lazy, useState } from "react";
import { createLiveBaseSnapshot } from "./engine/liveAdapter";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { useTheme } from "./hooks/useTheme";
import { useCompactLayout } from "./hooks/useCompactLayout";
import { CapsuleSeg, OutlineSeg } from "./components/v5/UniFiPrimitives";
import type { SpeedMode } from "./components/v5/SpeedV5";

const SpeedV5 = lazy(() => import("./components/v5/SpeedV5").then((m) => ({ default: m.SpeedV5 })));

function HalfMoonIcon({ size = 15 }: { size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 20 20" fill="none">
      <circle cx="10" cy="10" r="7.5" stroke="currentColor" strokeWidth="1.6" />
      <path d="M10 2.5A7.5 7.5 0 0 1 10 17.5Z" fill="currentColor" />
    </svg>
  );
}

const SPEED_HOST_OPTIONS: Array<{ id: SpeedMode; label: string }> = [
  { id: "wan", label: tr("外网") },
  { id: "lan", label: tr("内网") },
];

/** Dedicated lean shell for the standalone speed.* host. */
export function SpeedHostApp() {
  const { toggleTheme } = useTheme();
  const compact = useCompactLayout();
  const [speedMode, setSpeedMode] = useState<SpeedMode>("wan");
  const [snap] = useState(() => createLiveBaseSnapshot());

  const modePicker = compact ? (
    <OutlineSeg<SpeedMode>
      ariaLabel={tr("测速模式")}
      className="u5-speed-modes"
      value={speedMode}
      onChange={setSpeedMode}
      options={SPEED_HOST_OPTIONS}
    />
  ) : (
    <CapsuleSeg<SpeedMode>
      className="u5-speed-modes"
      value={speedMode}
      onChange={setSpeedMode}
      options={SPEED_HOST_OPTIONS}
    />
  );

  return (
    <div className="min-h-dvh bg-[var(--u5-canvas)] text-[var(--u5-ink)] md:flex md:h-dvh md:flex-col md:overflow-hidden">
      <header className="u5-topbar px-4">
        {compact ? modePicker : <span className="text-[length:var(--u5-fs-md)] font-semibold tracking-tight text-[var(--u5-ink)]">{tr("HomeLab 测速")}</span>}
        <button
          type="button"
          onClick={toggleTheme}
          aria-label={tr("切换明暗主题")}
          className="inline-flex h-8 w-8 items-center justify-center rounded-full text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)]"
        >
          <HalfMoonIcon size={16} />
        </button>
      </header>
      <div className="md:min-h-0 md:flex-1 md:overflow-y-auto md:overscroll-y-contain">
        <ErrorBoundary resetKey={speedMode}>
          <Suspense fallback={<div className="py-16 text-center text-[length:var(--u5-fs-base)] text-[var(--u5-ink-3)]">{tr("加载测速模块…")}</div>}>
            <SpeedV5 snap={snap} mode={speedMode} modePicker={!compact && modePicker} />
          </Suspense>
        </ErrorBoundary>
      </div>
    </div>
  );
}
