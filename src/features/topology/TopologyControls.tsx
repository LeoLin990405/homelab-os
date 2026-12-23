import { tr } from "../../i18n/index.ts";
import {
  IconArrowDown as ArrowDown,
  IconArrowRight as ArrowRight,
  IconLocateFixed as LocateFixed,
  IconMinus as Minus,
  IconPlus as Plus,
} from "../../components/v5/KubaiIcons";

export function TopologyControls({
  zoom,
  orientation,
  onOrientationChange,
  onZoomByButton,
  onFitView,
}: {
  zoom: number;
  orientation: "horizontal" | "vertical";
  onOrientationChange: (next: "horizontal" | "vertical") => void;
  onZoomByButton: (next: number) => void;
  onFitView: () => void;
}) {
  const button = "grid size-8 place-items-center text-[var(--u5-ink-2)] hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)] disabled:opacity-35";
  const card = "overflow-hidden rounded-[var(--u5-r-sm)] border border-[var(--u5-border)] bg-[var(--u5-surface)]";
  const vertical = orientation === "vertical";
  const switchLabel = vertical ? tr("切换为横向") : tr("切换为竖向");
  return (
    <div role="group" aria-label={tr("画布控制")} className="flex flex-col gap-2">
      <div className={`divide-y divide-[var(--u5-border)] ${card}`}>
        <button
          type="button"
          className={button}
          onClick={() => onOrientationChange(vertical ? "horizontal" : "vertical")}
          aria-label={switchLabel}
          title={switchLabel}
        >
          {vertical ? <ArrowRight size={15} /> : <ArrowDown size={15} />}
        </button>
        <button type="button" className={button} onClick={onFitView} aria-label={tr("适应当前屏幕")} title={tr("适应当前屏幕")}>
          <LocateFixed size={15} />
        </button>
      </div>
      <div className={`divide-y divide-[var(--u5-border)] ${card}`}>
        <button
          type="button"
          className={button}
          aria-label={tr("放大")}
          disabled={zoom >= 2.5}
          onClick={() => onZoomByButton(Math.min(2.5, +(zoom + 0.1).toFixed(2)))}
        >
          <Plus size={15} />
        </button>
        <button
          type="button"
          className={button}
          aria-label={tr("缩小")}
          disabled={zoom <= 0.24}
          onClick={() => onZoomByButton(Math.max(0.24, +(zoom - 0.1).toFixed(2)))}
        >
          <Minus size={15} />
        </button>
      </div>
    </div>
  );
}
