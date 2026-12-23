import { tr } from "../../i18n/index.ts";
import React, { useCallback, useEffect, useState } from "react";
import type { DevicePolicyRecord } from "../../engine/policy6Api";
import { ToggleSwitch } from "../ui/Primitives";
import { CapsuleSeg } from "./UniFiPrimitives";
function parseHHMM(s: string): number {
  const [h, m] = s.split(":").map(Number);
  return (Number.isFinite(h) ? h : 0) * 60 + (Number.isFinite(m) ? m : 0);
}

function isHourBlocked(hour: number, startStr: string, endStr: string): boolean {
  const cur = hour * 60 + 30;
  const st = parseHHMM(startStr);
  const en = parseHHMM(endStr);
  if (st === en) return false;
  if (st > en) return cur >= st || cur < en;
  return cur >= st && cur < en;
}

const WEEK_DAYS = [tr("周一"), tr("周二"), tr("周三"), tr("周四"), tr("周五"), tr("周六"), tr("周日")] as const;
const EMPTY_WEEKLY_MASK = [0, 0, 0, 0, 0, 0, 0];
export const SPEED_STOPS = [0, 1, 2, 5, 10, 20, 30, 50, 100, 200, 500];
export const QUOTA_STOPS = [0, 0.5, 1, 2, 3, 5, 8, 10, 15, 20, 30, 50];

function maskFromHours(hours: number[]): number {
  let m = 0;
  for (const h of hours) {
    if (h >= 0 && h < 24) m |= 1 << h;
  }
  return m;
}

function maskFromTimes(weekdayStart: string, weekdayEnd: string, weekendStart: string, weekendEnd: string): number[] {
  return Array.from({ length: 7 }, (_, dIdx) => {
    const isWknd = dIdx >= 5;
    let m = 0;
    for (let h = 0; h < 24; h++) {
      if (isHourBlocked(h, isWknd ? weekendStart : weekdayStart, isWknd ? weekendEnd : weekdayEnd)) {
        m |= 1 << h;
      }
    }
    return m;
  });
}

export function getEffectiveWeeklyMask(p: DevicePolicyRecord): number[] {
  if (!p.scheduleEnabled) return [...EMPTY_WEEKLY_MASK];
  if (p.weeklyMask && p.weeklyMask.length === 7) return p.weeklyMask.map((v) => v & 0xffffff);
  return maskFromTimes(
    p.weekdayStart || "22:30",
    p.weekdayEnd || "07:00",
    p.weekendStart || "23:30",
    p.weekendEnd || "07:30",
  );
}

export function countBlockedHours(mask: number[]): number {
  let total = 0;
  for (const dayMask of mask) {
    let v = dayMask & 0xffffff;
    while (v) {
      v &= v - 1;
      total += 1;
    }
  }
  return total;
}

const WORKDAY_NIGHT_MASK = (() => {
  const night = maskFromHours([22, 23, 0, 1, 2, 3, 4, 5, 6]);
  return [night, night, night, night, night, 0, 0];
})();

const ALLWEEK_NIGHT_MASK = (() => {
  const night = maskFromHours([23, 0, 1, 2, 3, 4, 5, 6]);
  return [night, night, night, night, night, night, night];
})();

export function WeeklySchedule({
  draft,
  setDraft,
}: {
  draft: DevicePolicyRecord;
  setDraft: React.Dispatch<React.SetStateAction<DevicePolicyRecord>>;
}) {
  const [day, setDay] = useState(0);
  const [paintMode, setPaintMode] = useState<"block" | "allow" | null>(null);

  useEffect(() => {
    if (!paintMode) return;
    const stop = () => setPaintMode(null);
    window.addEventListener("pointerup", stop);
    window.addEventListener("pointercancel", stop);
    return () => {
      window.removeEventListener("pointerup", stop);
      window.removeEventListener("pointercancel", stop);
    };
  }, [paintMode]);

  const applyScheduleMask = useCallback(
    (updater: (prevMask: number[]) => number[]) => {
      setDraft((prev) => {
        if (!prev) return prev;
        const base = getEffectiveWeeklyMask(prev);
        const next = updater(base).map((v) => v & 0xffffff);
        const hours = countBlockedHours(next);
        return {
          ...prev,
          weeklyMask: next,
          scheduleEnabled: hours > 0,
        };
      });
    },
    [setDraft],
  );

  const paintScheduleCell = useCallback(
    (dayIdx: number, hour: number, mode: "block" | "allow") => {
      applyScheduleMask((prev) => {
        const next = [...prev];
        if (mode === "block") next[dayIdx] = (next[dayIdx] ?? 0) | (1 << hour);
        else next[dayIdx] = (next[dayIdx] ?? 0) & ~(1 << hour);
        return next;
      });
    },
    [applyScheduleMask],
  );

  const toggleScheduleDay = useCallback(
    (dayIdx: number) => {
      applyScheduleMask((prev) => {
        const next = [...prev];
        next[dayIdx] = (next[dayIdx] ?? 0) > 0 ? 0 : 0xffffff;
        return next;
      });
    },
    [applyScheduleMask],
  );

  const toggleScheduleHourCol = useCallback(
    (hour: number) => {
      applyScheduleMask((prev) => {
        const bit = 1 << hour;
        const allBlocked = prev.every((m) => (m & bit) !== 0);
        return prev.map((m) => (allBlocked ? m & ~bit : m | bit));
      });
    },
    [applyScheduleMask],
  );

  const handleMatrixPointerMove = useCallback(
    (e: React.PointerEvent<HTMLDivElement>) => {
      if (!paintMode) return;
      const el = document
        .elementFromPoint(e.clientX, e.clientY)
        ?.closest?.("button[data-day][data-hour]") as HTMLElement | null;
      if (!el || !e.currentTarget.contains(el)) return;
      const dIdx = Number(el.dataset.day);
      const h = Number(el.dataset.hour);
      if (Number.isInteger(dIdx) && Number.isInteger(h)) {
        paintScheduleCell(dIdx, h, paintMode);
      }
    },
    [paintMode, paintScheduleCell],
  );

  const activeMask = getEffectiveWeeklyMask(draft);
  const blockedTotal = countBlockedHours(activeMask);
  const isWorkdayNight = WORKDAY_NIGHT_MASK.every((m, i) => activeMask[i] === m);
  const isAllWeekNight = ALLWEEK_NIGHT_MASK.every((m, i) => activeMask[i] === m);
  return (
    <div className="flex min-w-0 flex-col gap-3 pb-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <ToggleSwitch
            checked={draft.scheduleEnabled && blockedTotal > 0}
            ariaLabel={tr("切换每周定时断网排期")}
            onChange={() => {
              setDraft((prev) => {
                if (!prev) return prev;
                const curHours = countBlockedHours(getEffectiveWeeklyMask(prev));
                if (prev.scheduleEnabled && curHours > 0) {
                  return { ...prev, scheduleEnabled: false };
                }
                const restored =
                  prev.weeklyMask && countBlockedHours(prev.weeklyMask) > 0 ? prev.weeklyMask : WORKDAY_NIGHT_MASK;
                return { ...prev, scheduleEnabled: true, weeklyMask: [...restored] };
              });
            }}
          />
          <span className="u5-mono text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            {blockedTotal > 0 ? tr("已选 {0} 小时断网", blockedTotal) : tr("全周放行")}
          </span>
        </div>

        <CapsuleSeg
          value={isWorkdayNight ? "workday" : isAllWeekNight ? "week" : blockedTotal === 0 ? "none" : ""}
          onChange={(preset) => {
            const mask = preset === "workday" ? WORKDAY_NIGHT_MASK : preset === "week" ? ALLWEEK_NIGHT_MASK : EMPTY_WEEKLY_MASK;
            setDraft((prev) => (prev ? { ...prev, scheduleEnabled: preset !== "none", weeklyMask: [...mask] } : prev));
          }}
          options={[
            { id: "workday", label: tr("工作日夜间") },
            { id: "week", label: tr("全周夜间") },
            { id: "none", label: tr("全天放行") },
          ]}
        />
      </div>

      {/* Interactive 7x24 Multi-Select Grid */}

      <div className="dp-hours">
        <div className="grid grid-cols-7 gap-1">
          {WEEK_DAYS.map((label, i) => (
            <button key={label} type="button" aria-pressed={day === i} onClick={() => setDay(i)} className="dp-day">
              {label}
              <span>{countBlockedHours([activeMask[i]])}h</span>
            </button>
          ))}
        </div>
        <div className="my-2 grid grid-cols-6 gap-1" onPointerMove={handleMatrixPointerMove}>
          {Array.from({ length: 24 }, (_, h) => {
            const on = Boolean(activeMask[day] & (1 << h));
            const toggle = () => paintScheduleCell(day, h, on ? "allow" : "block");
            return (
              <button
                key={h}
                type="button"
                data-day={day}
                data-hour={h}
                aria-label={tr("{0} {1} 点断网", WEEK_DAYS[day], h)}
                aria-pressed={on}
                onClick={(e) => {
                  if (e.detail === 0) toggle();
                }}
                onPointerDown={(e) => {
                  e.preventDefault();
                  setPaintMode(on ? "allow" : "block");
                  toggle();
                }}
                className="dp-hour"
              >
                {String(h).padStart(2, "0")}
              </button>
            );
          })}
        </div>
        <div className="flex items-center justify-between text-xs">
          <span className="text-[var(--u5-bad)]">{tr("选中时段断网")}</span>
          <button type="button" className="u5-btn" onClick={() => toggleScheduleDay(day)}>
            {activeMask[day] ? tr("当天放行") : tr("全天断网")}
          </button>
        </div>
      </div>
      <div className="dp-matrix">
        <div
          onPointerMove={handleMatrixPointerMove}
          className="flex select-none flex-col gap-1 rounded-[var(--u5-r-ctrl)] border border-[var(--u5-hairline)] bg-[var(--u5-subtle)]/55 p-3"
        >
          <div className="u5-mono grid grid-cols-[44px_repeat(24,minmax(0,1fr))] gap-1 text-center text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <span />
            {Array.from({ length: 24 }, (_, h) => (
              <button
                key={h}
                type="button"
                title={tr("整列切换 {0}:00", String(h).padStart(2, "0"))}
                onClick={() => toggleScheduleHourCol(h)}
                className="rounded py-0.5 transition hover:bg-[var(--u5-hover)] hover:text-[var(--u5-ink)]"
              >
                {String(h).padStart(2, "0")}
              </button>
            ))}
          </div>
          {WEEK_DAYS.map((day, dIdx) => {
            const dayMask = activeMask[dIdx] ?? 0;
            const dayBlockedCount = countBlockedHours([dayMask]);
            return (
              <div key={day} className="grid grid-cols-[44px_repeat(24,minmax(0,1fr))] items-center gap-1">
                <button
                  type="button"
                  title={tr("整行切换{0}", day)}
                  onClick={() => toggleScheduleDay(dIdx)}
                  className={`rounded px-1 py-0.5 text-left text-[length:var(--u5-fs-xs)] font-medium transition hover:bg-[var(--u5-hover)] ${
                    dayBlockedCount > 0 ? "text-[var(--u5-ink)]" : "text-[var(--u5-ink-2)]"
                  }`}
                >
                  {day}
                </button>
                {Array.from({ length: 24 }, (_, h) => {
                  const blocked = (dayMask & (1 << h)) !== 0;
                  return (
                    <button
                      key={h}
                      type="button"
                      data-day={dIdx}
                      data-hour={h}
                      data-blocked={blocked ? "1" : "0"}
                      aria-label={tr("{0} {1}点 {2}", day, String(h).padStart(2, "0"), blocked ? tr("断网") : tr("正常"))}
                      title={`${day} ${String(h).padStart(2, "0")}:00 ${blocked ? tr("断网（点击或拖拽取消）") : tr("正常（点击或拖拽设为断网）")}`}
                      aria-pressed={blocked}
                      onClick={(e) => {
                        if (e.detail === 0) paintScheduleCell(dIdx, h, blocked ? "allow" : "block");
                      }}
                      onPointerDown={(e) => {
                        e.preventDefault();
                        const nextMode: "block" | "allow" = blocked ? "allow" : "block";
                        setPaintMode(nextMode);
                        paintScheduleCell(dIdx, h, nextMode);
                      }}
                      onPointerEnter={() => {
                        if (paintMode) paintScheduleCell(dIdx, h, paintMode);
                      }}
                      className={`h-[18px] cursor-pointer rounded-[var(--u5-r-xs)] transition-colors touch-none ${
                        blocked
                          ? "bg-[color-mix(in_srgb,var(--u5-bad)_78%,transparent)] hover:bg-[var(--u5-bad)]"
                          : "bg-[var(--u5-ok-soft)] hover:bg-[color-mix(in_srgb,var(--u5-ok)_24%,transparent)]"
                      }`}
                    />
                  );
                })}
              </div>
            );
          })}
          <div className="mt-1.5 flex flex-wrap items-center justify-between gap-2 border-t border-[var(--u5-hairline)] pt-2 text-[length:var(--u5-fs-xs)] text-[var(--u5-ink-3)]">
            <div className="flex items-center gap-3">
              <span className="inline-flex items-center gap-1.5">
                <span className="h-2.5 w-2.5 rounded-[var(--u5-r-xs)] bg-[color-mix(in_srgb,var(--u5-ok)_24%,transparent)]" />
                <span>{tr("正常通行")}</span>
              </span>
              <span className="inline-flex items-center gap-1.5">
                <span className="h-2.5 w-2.5 rounded-[var(--u5-r-xs)] bg-[color-mix(in_srgb,var(--u5-bad)_78%,transparent)]" />
                <span>{tr("定时断网")}</span>
              </span>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
