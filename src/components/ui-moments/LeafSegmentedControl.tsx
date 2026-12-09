import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useLiquidSlide } from "../../lib/liquidSlide";

export interface LeafSegmentOption<T extends string> {
  id: T;
  label: string;
}

interface LeafSegmentedControlProps<T extends string> {
  options: ReadonlyArray<LeafSegmentOption<T>>;
  value: T;
  onChange: (next: T) => void;
  ariaLabel: string;
  size?: "sm" | "md";
  className?: string;
}

/**
 * Segmented control whose selected state is a Liquid Glass lens.
 * The lens slides BEHIND the labels. Text is never seen through the glass, so every label stays
 * crisp while the lens travels, stretches and settles.
 * Two earlier arrangements both produced ghosted text on every switch and were dropped:
 *   - lens above the labels with a second copy of the active label riding on it (the copy moved and
 *     stretched over the stationary real label);
 *   - lens above the labels with no copy (its edge refraction redrew fragments of whatever label
 *     it was crossing a few pixels to the side).
 * Originally adapted from guanmo-ai/ui-moments (Leaf Tabs, MIT); the thumb is measured from the real
 * buttons so arbitrary Chinese / monospace labels align exactly.
 */
export function LeafSegmentedControl<T extends string>({
  options,
  value,
  onChange,
  ariaLabel,
  size = "md",
  className = "",
}: LeafSegmentedControlProps<T>) {
  const trackRef = useRef<HTMLDivElement | null>(null);
  const thumbRef = useRef<HTMLSpanElement | null>(null);
  const btnRefs = useRef<Array<HTMLButtonElement | null>>([]);
  const [thumb, setThumb] = useState<{ x: number; w: number; ready: boolean }>({
    x: 0,
    w: 0,
    ready: false,
  });

  const measure = useCallback(() => {
    const track = trackRef.current;
    const activeIdx = options.findIndex((o) => o.id === value);
    const btn = activeIdx >= 0 ? btnRefs.current[activeIdx] : null;
    if (!track || !btn) return;
    const tRect = track.getBoundingClientRect();
    const bRect = btn.getBoundingClientRect();
    setThumb({
      x: bRect.left - tRect.left,
      w: bRect.width,
      ready: true,
    });
  }, [options, value]);

  useLayoutEffect(() => {
    measure();
  }, [measure]);

  useEffect(() => {
    const track = trackRef.current;
    if (!track || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => measure());
    ro.observe(track);
    return () => ro.disconnect();
  }, [measure]);

  useLiquidSlide(thumbRef, thumb.ready ? { x: thumb.x, y: 0, w: thumb.w } : null);

  const padBtn =
    size === "sm"
      ? "min-h-[28px] px-2.5 text-[11.5px]"
      : "min-h-[38px] px-3 text-[12px] sm:min-h-[32px]";

  return (
    <div
      ref={trackRef}
      role="group"
      aria-label={ariaLabel}
      className={`liquid-segment-track relative inline-flex items-center rounded-full p-[2px] ${className}`}
    >
      {options.map((opt, idx) => {
        const active = opt.id === value;
        return (
          <button
            key={opt.id}
            ref={(el) => {
              btnRefs.current[idx] = el;
            }}
            type="button"
            aria-pressed={active}
            onClick={() => onChange(opt.id)}
            className={`relative z-10 whitespace-nowrap rounded-full font-medium transition-colors duration-150 ${padBtn} ${
              active ? "font-semibold text-[#1d1d1f]" : "text-[#3d4350] hover:text-[#1d1d1f]"
            }`}
          >
            {opt.label}
          </button>
        );
      })}

      {thumb.ready && (
        <span
          ref={thumbRef}
          aria-hidden="true"
          className="liquid-segment-thumb pointer-events-none absolute top-[2px] bottom-[2px] left-0 z-0 rounded-full"
          style={{
            width: `${thumb.w}px`,
            transform: `translateX(${thumb.x}px)`,
            transformOrigin: "center",
          }}
        />
      )}
    </div>
  );
}
