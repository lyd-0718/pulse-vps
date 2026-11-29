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
 * The lens sits ABOVE the labels so that, while it travels, the labels it passes over are refracted
 * through it; a crisp copy of the active label rides on top of the lens so the selection stays legible.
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
  const labelRef = useRef<HTMLSpanElement | null>(null);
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

  // The label riding on the lens fades in during the second half of the journey, so the lens is
  // seen arriving over the new label rather than carrying a word across the track.
  const lastValue = useRef(value);
  useLayoutEffect(() => {
    if (lastValue.current === value) return;
    lastValue.current = value;
    const label = labelRef.current;
    if (!label || typeof label.animate !== "function") return;
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    label.animate(
      [
        { opacity: 0, offset: 0 },
        { opacity: 0, offset: 0.5 },
        { opacity: 1, offset: 0.85 },
        { opacity: 1, offset: 1 },
      ],
      { duration: 560, easing: "linear" },
    );
  }, [value]);

  const padBtn =
    size === "sm"
      ? "min-h-[28px] px-2.5 text-[11.5px]"
      : "min-h-[38px] px-3 text-[12px] sm:min-h-[32px]";
  const activeLabel = options.find((o) => o.id === value)?.label ?? "";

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
            className={`relative z-0 whitespace-nowrap rounded-full font-medium transition-colors duration-150 ${padBtn} ${
              active ? "font-semibold text-[#1d1d1f]" : "text-[#4c515c] hover:text-[#1d1d1f]"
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
          className={`liquid-segment-thumb pointer-events-none absolute top-[2px] bottom-[2px] left-0 z-10 flex items-center justify-center rounded-full ${padBtn}`}
          style={{
            width: `${thumb.w}px`,
            transform: `translateX(${thumb.x}px)`,
            transformOrigin: "center",
          }}
        >
          <span ref={labelRef} className="whitespace-nowrap font-semibold text-[#1d1d1f]">
            {activeLabel}
          </span>
        </span>
      )}
    </div>
  );
}
