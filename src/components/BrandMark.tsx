import { useId } from "react";

interface BrandMarkProps {
  size?: number;
  className?: string;
  title?: string;
}

/** One continuous stroke in a 64×64 box: up the stem, around the bowl, back into the stem. */
const P_PATH = "M20 51 V13 H33 a11.5 11.5 0 0 1 0 23 H20";

/**
 * Prism mark: the letter P drawn as a single bent tube of tinted glass.
 * The tube runs the backdrop's own colours along its length, deep slate blue at the foot of the stem
 * through sky blue to lamp gold at the top of the bowl, so the mark reads as lit from the same
 * corner as the page. Glass is suggested by three strokes on one path: the tinted body, a specular
 * line just inside its upper-left wall, and a faint shade just inside its lower-right wall.
 * It sits straight on the glass rail with no tile behind it, and stays a legible P at 16px.
 * The gradient id is namespaced per instance so several marks can share one page.
 */
export function BrandMark({ size = 24, className = "", title }: BrandMarkProps) {
  const tube = `pm${useId().replace(/[^a-zA-Z0-9]/g, "")}`;

  return (
    <svg
      role={title ? "img" : undefined}
      aria-label={title}
      aria-hidden={title ? undefined : true}
      viewBox="0 0 64 64"
      width={size}
      height={size}
      fill="none"
      className={`inline-block shrink-0 overflow-visible align-middle ${className}`}
      style={{ filter: "drop-shadow(0 2px 5px rgba(22, 40, 84, 0.26))" }}
    >
      <defs>
        <linearGradient id={tube} x1="14" y1="54" x2="48" y2="18" gradientUnits="userSpaceOnUse">
          <stop offset="0" stopColor="#2E55AC" />
          <stop offset="0.5" stopColor="#5C88DC" />
          <stop offset="0.8" stopColor="#94B6F0" />
          <stop offset="1" stopColor="#FFBE57" />
        </linearGradient>
      </defs>
      <g strokeLinecap="round" strokeLinejoin="round">
        <path d={P_PATH} stroke={`url(#${tube})`} strokeWidth="10.5" strokeOpacity="0.94" />
        <path d={P_PATH} stroke="#16264E" strokeOpacity="0.16" strokeWidth="2" transform="translate(2.6 2.8)" />
        <path d={P_PATH} stroke="#FFFFFF" strokeOpacity="0.58" strokeWidth="1.4" transform="translate(-2.5 -2.6)" />
      </g>
    </svg>
  );
}
