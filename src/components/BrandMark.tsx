import { useId } from "react";

interface BrandMarkProps {
  size?: number;
  className?: string;
  title?: string;
}

/** Rounded prism cross-section in a 64×64 box, corners softened with quadratic corners. */
const PRISM_PATH = "M27 18.7 Q32 10 37 18.7 L50 41.3 Q55 50 45 50 L19 50 Q9 50 14 41.3 Z";
/** Same outline in objectBoundingBox units so a CSS clip-path can follow any rendered size. */
const PRISM_PATH_OBB =
  "M0.4219 0.2922 Q0.5 0.1563 0.5781 0.2922 L0.7813 0.6453 Q0.8594 0.7813 0.7031 0.7813 L0.2969 0.7813 Q0.1406 0.7813 0.2188 0.6453 Z";

/**
 * Prism mark as a piece of Liquid Glass: the triangle is a lens, not a sticker.
 * Layers, bottom to top:
 *   1. a backdrop-filtered body clipped to the prism, so whatever sits behind the mark is
 *      refracted (blurred, saturated, slightly lifted) through it;
 *   2. a translucent sky → lilac → blush tint that keeps the brand hue without hiding the backdrop;
 *   3. a soft shade at the lower-right and a specular glow at the upper-left, the way light sits in glass;
 *   4. a hairline rim that is brightest top-left and picks up again bottom-right, the lensing edge.
 * Gradient and clip ids are namespaced per instance so several marks can share one page.
 */
export function BrandMark({ size = 24, className = "", title }: BrandMarkProps) {
  const uid = useId().replace(/[^a-zA-Z0-9]/g, "");
  const clip = `pc${uid}`;
  const tint = `pt${uid}`;
  const rim = `pr${uid}`;
  const glow = `pg${uid}`;
  const shade = `ps${uid}`;

  return (
    <span
      role={title ? "img" : undefined}
      aria-label={title}
      aria-hidden={title ? undefined : true}
      className={`relative inline-block shrink-0 align-middle ${className}`}
      style={{
        width: size,
        height: size,
        filter: "drop-shadow(0 3px 8px rgba(52, 46, 102, 0.16))",
      }}
    >
      <span
        aria-hidden="true"
        className="liquid-lens-body absolute inset-0"
        style={{
          clipPath: `url(#${clip})`,
          WebkitClipPath: `url(#${clip})`,
        }}
      />
      <svg viewBox="0 0 64 64" width={size} height={size} fill="none" className="absolute inset-0" aria-hidden="true">
        <defs>
          <clipPath id={clip} clipPathUnits="objectBoundingBox">
            <path d={PRISM_PATH_OBB} />
          </clipPath>
          <linearGradient id={tint} x1="12" y1="12" x2="52" y2="54" gradientUnits="userSpaceOnUse">
            <stop offset="0" stopColor="#86BBEF" stopOpacity="0.42" />
            <stop offset="0.55" stopColor="#A9DCCF" stopOpacity="0.36" />
            <stop offset="1" stopColor="#E8D3B5" stopOpacity="0.42" />
          </linearGradient>
          <radialGradient id={shade} cx="43" cy="49" r="26" gradientUnits="userSpaceOnUse">
            <stop offset="0" stopColor="#3B3570" stopOpacity="0.2" />
            <stop offset="1" stopColor="#3B3570" stopOpacity="0" />
          </radialGradient>
          <radialGradient id={glow} cx="29" cy="20" r="22" gradientUnits="userSpaceOnUse">
            <stop offset="0" stopColor="#FFFFFF" stopOpacity="0.8" />
            <stop offset="1" stopColor="#FFFFFF" stopOpacity="0" />
          </radialGradient>
          <linearGradient id={rim} x1="14" y1="12" x2="52" y2="52" gradientUnits="userSpaceOnUse">
            <stop offset="0" stopColor="#FFFFFF" stopOpacity="0.98" />
            <stop offset="0.5" stopColor="#FFFFFF" stopOpacity="0.28" />
            <stop offset="1" stopColor="#FFFFFF" stopOpacity="0.75" />
          </linearGradient>
        </defs>
        <path d={PRISM_PATH} fill={`url(#${tint})`} />
        <path d={PRISM_PATH} fill={`url(#${shade})`} />
        <path d={PRISM_PATH} fill={`url(#${glow})`} />
        <path d={PRISM_PATH} stroke={`url(#${rim})`} strokeWidth="1.6" />
      </svg>
    </span>
  );
}
