import { useMemo, useState } from "react";
import type { AvailabilitySeries } from "../../shared/types";
import {
  DAY_LEVEL_COLOR,
  DAY_LEVEL_LABEL,
  dayLevel,
  formatClockCST,
  formatDayKey,
  formatDowntime,
  formatUptimePct,
  incidentsOnDay,
} from "../lib/insights";

interface UptimeBarProps {
  /** Day keys, oldest first. */
  dayKeys: string[];
  series: AvailabilitySeries | undefined;
  /** Name of the thing being measured, for the accessible label. */
  label: string;
  now: number;
  /** Draw only the most recent N days. */
  days?: number;
  /** Bar height in px. */
  height?: number;
  /** A bare strip with no "N days ago / today" caption, for cards and table rows. */
  compact?: boolean;
}

/**
 * One bar per day, in the manner of a public status page: green for a clean day, amber for a short
 * interruption, red for an outage, grey where nothing was recorded. Pointing at a day (or moving
 * with the arrow keys once focused) shows that day's uptime and when it was interrupted.
 * The full form drops to the most recent half of its days on narrow screens.
 */
export function UptimeBar({ dayKeys, series, label, now, days, height = 30, compact = false }: UptimeBarProps) {
  const [active, setActive] = useState<number | null>(null);
  const total = dayKeys.length;
  const from = Math.max(0, total - (days ?? total));
  const shown = total - from;
  const data = series?.days ?? [];
  // The full bar keeps only its newer half on phones; a compact strip is short enough already.
  const mobileFrom = compact ? from : from + Math.floor(shown / 2);

  const summary = useMemo(() => {
    let bad = 0;
    let recorded = 0;
    for (let i = from; i < total; i++) {
      const level = dayLevel(data[i]);
      if (level !== "none") recorded++;
      if (level === "minor" || level === "major") bad++;
    }
    return { bad, recorded };
  }, [from, total, data]);

  const pick = (clientX: number, el: HTMLElement) => {
    const bars = el.querySelectorAll<HTMLElement>("[data-day]");
    for (const bar of bars) {
      if (bar.offsetParent === null) continue; // hidden on narrow screens
      if (clientX <= bar.getBoundingClientRect().right + 1) {
        setActive(Number(bar.dataset.day));
        return;
      }
    }
    setActive(total - 1);
  };

  const activeDay = active !== null ? data[active] ?? null : null;
  const activeLevel = active !== null ? dayLevel(activeDay) : "none";
  const activeIncidents = active !== null ? incidentsOnDay(series, dayKeys[active], now) : [];
  const activePct =
    activeDay && activeDay.u + activeDay.d > 0 ? (activeDay.u / (activeDay.u + activeDay.d)) * 100 : null;
  // Anchor the popover near the bar, clamped so it stays inside the row.
  const visibleFrom = typeof window !== "undefined" && window.innerWidth < 640 ? mobileFrom : from;
  const anchorPct =
    active !== null
      ? Math.min(84, Math.max(16, ((active - visibleFrom + 0.5) / Math.max(1, total - visibleFrom)) * 100))
      : 50;

  return (
    <div className="relative">
      {active !== null && (
        <div
          className="liquid-popover pointer-events-none absolute bottom-full z-30 mb-2 w-max max-w-[min(340px,86vw)] -translate-x-1/2 rounded-[12px] px-3 py-2 text-left text-[12px] leading-[1.5] font-normal text-[#1d1d1f]"
          style={{ left: `${anchorPct}%` }}
        >
          <div className="flex items-center gap-1.5 font-semibold">
            <span
              aria-hidden="true"
              className="h-2 w-2 shrink-0 rounded-full"
              style={{ backgroundColor: DAY_LEVEL_COLOR[activeLevel] }}
            />
            {formatDayKey(dayKeys[active])}
          </div>
          {activeLevel === "none" ? (
            <div className="text-[#3d4350]">这一天没有记录</div>
          ) : (
            <>
              <div className="apple-nums text-[#3d4350]">
                {DAY_LEVEL_LABEL[activeLevel]} · 可用率 {formatUptimePct(activePct)}
                {activeDay && activeDay.d > 0 ? ` · 中断共 ${formatDowntime(activeDay.d)}` : ""}
              </div>
              {activeIncidents.slice(0, 3).map((incident) => (
                <div key={incident.start} className="apple-nums text-[#3d4350]">
                  {formatClockCST(incident.start)}
                  {incident.ongoing
                    ? " 起，仍在中断"
                    : ` – ${formatClockCST(incident.end)} · ${formatDowntime((incident.end - incident.start) / 1000)}`}
                </div>
              ))}
              {activeIncidents.length > 3 && (
                <div className="text-[#3d4350]">另有 {activeIncidents.length - 3} 次</div>
              )}
            </>
          )}
        </div>
      )}

      <div
        role="img"
        tabIndex={0}
        aria-label={`${label}近 ${shown} 天可用状态：${summary.recorded} 天有记录，其中 ${summary.bad} 天出现中断。可用左右方向键逐天查看。`}
        onClick={(e) => e.stopPropagation()}
        onPointerMove={(e) => pick(e.clientX, e.currentTarget)}
        onPointerDown={(e) => {
          e.stopPropagation();
          pick(e.clientX, e.currentTarget);
        }}
        onPointerLeave={() => setActive(null)}
        onFocus={() => setActive((prev) => prev ?? total - 1)}
        onBlur={() => setActive(null)}
        onKeyDown={(e) => {
          if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
            e.preventDefault();
            e.stopPropagation();
            setActive((prev) => {
              const current = prev ?? total - 1;
              return Math.min(total - 1, Math.max(from, current + (e.key === "ArrowLeft" ? -1 : 1)));
            });
          } else if (e.key === "Home") {
            e.preventDefault();
            e.stopPropagation();
            setActive(from);
          } else if (e.key === "End") {
            e.preventDefault();
            e.stopPropagation();
            setActive(total - 1);
          } else if (e.key === "Escape") {
            e.stopPropagation();
            setActive(null);
          }
        }}
        className={`flex w-full cursor-default items-stretch rounded-[4px] ${compact ? "gap-[1.5px]" : "gap-[2px]"}`}
        style={{ height }}
      >
        {dayKeys.slice(from).map((key, offset) => {
          const i = from + offset;
          const level = dayLevel(data[i]);
          return (
            <span
              key={key}
              data-day={i}
              className={`min-w-0 flex-1 transition-transform duration-150 ${compact ? "rounded-[2px]" : "rounded-[3px]"} ${
                i < mobileFrom ? "hidden sm:block" : ""
              } ${active === i ? "scale-y-[1.18]" : ""}`}
              style={{
                backgroundColor: DAY_LEVEL_COLOR[level],
                opacity: active !== null && active !== i ? 0.72 : 1,
              }}
            />
          );
        })}
      </div>

      {!compact && (
        <div className="mt-1.5 flex items-center justify-between text-[11.5px] text-[#434a59]">
          <span>
            <span className="sm:hidden">{total - mobileFrom} 天前</span>
            <span className="hidden sm:inline">{shown} 天前</span>
          </span>
          <span>今天</span>
        </div>
      )}
      <span className="sr-only" aria-live="polite">
        {active !== null
          ? `${formatDayKey(dayKeys[active])}，${DAY_LEVEL_LABEL[activeLevel]}${
              activePct !== null ? `，可用率 ${formatUptimePct(activePct)}` : ""
            }`
          : ""}
      </span>
    </div>
  );
}

/** Same footprint as a compact strip, shown while the availability data is still loading. */
export function UptimeStripSkeleton({ height = 14 }: { height?: number }) {
  return <div aria-hidden="true" className="w-full animate-pulse rounded-[3px] bg-[#0f172a]/[0.07]" style={{ height }} />;
}
