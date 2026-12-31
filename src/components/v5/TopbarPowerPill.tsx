import { useEffect, useState } from "react";
import { tr } from "../../i18n/index.ts";
import { fetchPowerMode } from "../../engine/api/powerModeApi";

interface CachedPillState {
  watts: number | null;
  mode: "low-power" | "full" | null;
}

let cachedPill: CachedPillState = { watts: null, mode: null };

export function TopbarPowerPill({ onClick }: { onClick?: () => void }) {
  const [state, setState] = useState<CachedPillState>(() => cachedPill);

  useEffect(() => {
    let active = true;
    const load = () => {
      fetchPowerMode(false)
        .then((pm) => {
          if (!active) return;
          const watts =
            typeof pm.currentWatts === "number" && pm.currentWatts > 0
              ? Math.round(pm.currentWatts)
              : cachedPill.watts;
          const mode = pm.mode === "low-power" || pm.mode === "full" ? pm.mode : cachedPill.mode;
          cachedPill = { watts, mode };
          setState(cachedPill);
        })
        .catch((err) => {
          if (active) console.warn("TopbarPowerPill refresh failed", err);
        });
    };
    load();
    const timer = window.setInterval(load, 30000);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, []);

  if (state.watts == null && !state.mode) return null;
  const isLow = state.mode === "low-power";
  const modeLabel = isLow ? tr("低功耗") : state.mode === "full" ? tr("全力") : "";

  return (
    <button
      type="button"
      onClick={onClick}
      title={tr("查看机房功耗与电源模式")}
      className={`u5-power-pill u5-mono ${isLow ? "low" : "full"}`}
    >
      <span
        className={`h-1.5 w-1.5 shrink-0 rounded-full ${
          isLow ? "bg-[var(--u5-ink-3)]" : "bg-[var(--u5-ok)]"
        }`}
      />
      {state.watts != null && <span className="text-[var(--u5-ink)]">{state.watts}W</span>}
      {modeLabel && (
        <span className="hidden text-[var(--u5-ink-3)] xl:inline">
          {state.watts != null ? `· ${modeLabel}` : modeLabel}
        </span>
      )}
    </button>
  );
}
