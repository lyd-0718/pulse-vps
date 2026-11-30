import { useLayoutEffect, useRef, type RefObject } from "react";

export interface LensTarget {
  x: number;
  y: number;
  w?: number;
  h?: number;
}

/**
 * Liquid-glass travel for a sliding lens. Whenever the resting target moves, the element runs a
 * stretch-and-settle animation along the direction of travel: it elongates mid-flight, lands with a
 * small overshoot, then relaxes, the way a bead of glass slides instead of teleporting.
 *
 * The element's own styles must already describe the resting position (transform / width / height);
 * this hook only animates the journey between two resting states, so reduced-motion users and
 * browsers without the Web Animations API simply see the instant move.
 */
export function useLiquidSlide(ref: RefObject<HTMLElement | null>, target: LensTarget | null): void {
  const prev = useRef<LensTarget | null>(null);
  const x = target?.x;
  const y = target?.y;
  const w = target?.w;
  const h = target?.h;

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el || x === undefined || y === undefined) return;
    const next: LensTarget = { x, y, w, h };
    const from = prev.current;
    prev.current = next;
    if (!from) return;

    const dx = next.x - from.x;
    const dy = next.y - from.y;
    const sizeChanged = (from.w ?? -1) !== (next.w ?? -1) || (from.h ?? -1) !== (next.h ?? -1);
    if (dx === 0 && dy === 0 && !sizeChanged) return;
    if (typeof el.animate !== "function") return;
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;

    const dist = Math.hypot(dx, dy);
    const stretch = Math.min(1.42, 1 + dist / 200);
    const squash = 1 / Math.sqrt(stretch);
    const horizontal = Math.abs(dx) >= Math.abs(dy);
    const lerp = (k: number): LensTarget => ({
      x: from.x + dx * k,
      y: from.y + dy * k,
      w: from.w !== undefined && next.w !== undefined ? from.w + (next.w - from.w) * k : undefined,
      h: from.h !== undefined && next.h !== undefined ? from.h + (next.h - from.h) * k : undefined,
    });
    const size = (t: LensTarget): Record<string, string> => {
      const out: Record<string, string> = {};
      if (t.w !== undefined) out.width = `${t.w}px`;
      if (t.h !== undefined) out.height = `${t.h}px`;
      return out;
    };
    const at = (t: LensTarget, sx: number, sy: number) => `translate(${t.x}px, ${t.y}px) scale(${sx}, ${sy})`;
    const along = (s: number) => (horizontal ? `${s}, ${1 / Math.sqrt(s)}` : `${1 / Math.sqrt(s)}, ${s}`);
    const scaled = (t: LensTarget, s: number) => `translate(${t.x}px, ${t.y}px) scale(${along(s)})`;

    // Each segment carries its own easing (the effect itself is linear), so the lens gathers itself,
    // accelerates out of rest, stretches through the middle, overshoots the target and relaxes back,
    // instead of snapping most of the way in the first few frames.
    // The lens also thins out in flight (opacity dips, like glass pulled thin) and firms up again on
    // arrival: it slides behind the labels, and a full-strength rim and shadow sweeping through the
    // text it crosses reads as flicker around the glyphs.
    const overshoot = lerp(1 + Math.min(0.09, 14 / Math.max(dist, 1)));
    el.animate(
      [
        {
          transform: at(from, 1, 1),
          opacity: 1,
          ...size(from),
          offset: 0,
          easing: "cubic-bezier(0.55, 0, 0.9, 0.4)",
        },
        {
          // anticipation: a slight squash before departure
          transform: scaled(lerp(0.02), 0.94),
          opacity: 0.92,
          ...size(from),
          offset: 0.12,
          easing: "cubic-bezier(0.35, 0, 0.15, 1)",
        },
        {
          // mid-flight: elongated along the direction of travel
          transform: scaled(lerp(0.5), stretch),
          opacity: 0.4,
          ...size(lerp(0.5)),
          offset: 0.5,
          easing: "cubic-bezier(0.2, 0, 0.2, 1)",
        },
        {
          // arrival: overshoot the target slightly, still a little stretched
          transform: scaled(overshoot, 1.06),
          opacity: 0.94,
          ...size(next),
          offset: 0.78,
          easing: "cubic-bezier(0.4, 0, 0.3, 1)",
        },
        {
          // settle: ease back onto the target with a soft squash
          transform: scaled(next, 0.985),
          opacity: 1,
          ...size(next),
          offset: 0.9,
          easing: "cubic-bezier(0.3, 0, 0.4, 1)",
        },
        { transform: at(next, 1, 1), opacity: 1, ...size(next), offset: 1 },
      ],
      { duration: 560, easing: "linear" },
    );
  }, [ref, x, y, w, h]);
}
