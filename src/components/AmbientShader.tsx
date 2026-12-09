import { useMemo } from "react";

type RGB = [number, number, number];

interface Palette {
  base: RGB;
  cols: [RGB, RGB, RGB, RGB, RGB, RGB];
}

/**
 * Diffused-gradient palettes (previewable with ?bg=<name>).
 * Keeps rich cool-to-warm contrast so WebGL2 Liquid Glass rims bend genuine hues
 * across the sidebar, command bar, and host grid.
 */
export const PALETTES: Record<string, Palette> = {
  // 蓝调：入夜前的石青蓝，右下角一盏暖金灯
  dusk: {
    base: [0.89, 0.92, 0.96],
    cols: [
      [0.24, 0.45, 0.76],
      [0.44, 0.64, 0.88],
      [1.0, 0.83, 0.5],
      [0.39, 0.58, 0.84],
      [0.86, 0.91, 0.97],
      [0.99, 0.88, 0.68],
    ],
  },
  // 晴空：天顶湛蓝到地平线柔白
  sky: {
    base: [0.93, 0.96, 1.0],
    cols: [
      [0.26, 0.56, 0.96],
      [0.46, 0.74, 0.98],
      [0.95, 0.96, 0.99],
      [0.64, 0.84, 0.99],
      [0.88, 0.94, 1.0],
      [0.9, 0.95, 1.0],
    ],
  },
  // 朝霞：上方晴蓝，下方金杏色地平线
  dawn: {
    base: [0.96, 0.96, 0.93],
    cols: [
      [0.36, 0.68, 0.95],
      [0.54, 0.78, 0.97],
      [1.0, 0.8, 0.45],
      [0.99, 0.84, 0.58],
      [0.98, 0.95, 0.9],
      [0.99, 0.74, 0.44],
    ],
  },
  // 湖光：深湖蓝 × 松石绿
  lagoon: {
    base: [0.89, 0.95, 0.96],
    cols: [
      [0.14, 0.52, 0.78],
      [0.22, 0.76, 0.74],
      [0.78, 0.95, 0.84],
      [0.32, 0.62, 0.94],
      [0.88, 0.97, 0.96],
      [0.55, 0.87, 0.88],
    ],
  },
  // 晨雾：浅天蓝 × 薄荷 × 浅沙
  haze: {
    base: [0.93, 0.95, 0.97],
    cols: [
      [0.64, 0.79, 0.94],
      [0.74, 0.89, 0.86],
      [0.96, 0.91, 0.82],
      [0.86, 0.82, 0.76],
      [0.96, 0.97, 0.99],
      [0.76, 0.82, 0.92],
    ],
  },
};

export const DEFAULT_PALETTE = "dusk";

function rgbStr([r, g, b]: RGB, alpha?: number): string {
  const rr = Math.round(r * 255);
  const gg = Math.round(g * 255);
  const bb = Math.round(b * 255);
  return alpha === undefined ? `rgb(${rr}, ${gg}, ${bb})` : `rgba(${rr}, ${gg}, ${bb}, ${alpha})`;
}

function pickPalette(): Palette {
  try {
    const key = new URLSearchParams(window.location.search).get("bg");
    if (key && PALETTES[key]) return PALETTES[key];
  } catch {
    // ignore
  }
  return PALETTES[DEFAULT_PALETTE];
}

/**
 * Pure-DOM Luminous Optical Stage for Prism.
 *
 * Replaces the legacy WebGL1 shader canvas (which cleared its drawing buffer between frames and
 * prevented Liquid Glass's DOM snapshot engine from capturing real backdrop pixels) with real
 * CSS radial color fields, soft diffused orbs, and a subtle architectural hairline grid.
 * Because every layer is standard DOM, Liquid Glass v3.2's shared WebGL2 engine snapshots real
 * colors and grid hairlines at full clarity and refracts them cleanly around every card's 3D rim.
 */
export function AmbientShader() {
  const palette = useMemo(() => pickPalette(), []);
  const [c1, c2, c3, c4, c5, c6] = palette.cols;

  return (
    <div
      aria-hidden="true"
      className="pointer-events-none fixed inset-0 z-0 overflow-hidden"
      style={{
        backgroundColor: rgbStr(palette.base),
        backgroundImage: [
          `radial-gradient(66% 58% at 10% 8%, ${rgbStr(c1, 0.82)}, transparent 72%)`,
          `radial-gradient(62% 54% at 88% 12%, ${rgbStr(c2, 0.78)}, transparent 70%)`,
          `radial-gradient(66% 62% at 88% 90%, ${rgbStr(c3, 0.88)}, transparent 72%)`,
          `radial-gradient(60% 56% at 12% 88%, ${rgbStr(c4, 0.72)}, transparent 70%)`,
          `radial-gradient(64% 50% at 52% 98%, ${rgbStr(c6, 0.76)}, transparent 70%)`,
          `radial-gradient(56% 48% at 48% 42%, ${rgbStr(c5, 0.55)}, transparent 68%)`,
        ].join(", "),
      }}
    >
      {/* Sculpted optical color fields positioned behind the rail, command bar, and host grid */}
      <span
        className="absolute -top-[10%] left-[4%] h-[540px] w-[540px] rounded-full opacity-70"
        style={{ background: `radial-gradient(circle, ${rgbStr(c1, 0.42)}, transparent 68%)` }}
      />
      <span
        className="absolute top-[6%] right-[8%] h-[520px] w-[520px] rounded-full opacity-65"
        style={{ background: `radial-gradient(circle, ${rgbStr(c2, 0.4)}, transparent 68%)` }}
      />
      <span
        className="absolute top-[42%] left-[26%] h-[500px] w-[500px] rounded-full opacity-55"
        style={{ background: `radial-gradient(circle, ${rgbStr(c4, 0.34)}, transparent 68%)` }}
      />
      <span
        className="absolute right-[6%] -bottom-[8%] h-[580px] w-[580px] rounded-full opacity-80"
        style={{ background: `radial-gradient(circle, ${rgbStr(c3, 0.48)}, transparent 68%)` }}
      />
      <span
        className="absolute bottom-[6%] left-[42%] h-[460px] w-[460px] rounded-full opacity-65"
        style={{ background: `radial-gradient(circle, ${rgbStr(c6, 0.4)}, transparent 68%)` }}
      />

      {/* Crisp 60px architectural optical hairline grid (natively tiled by dom-snapshot) */}
      <div
        className="absolute inset-0"
        style={{
          backgroundImage:
            "linear-gradient(to right, rgba(15, 23, 42, 0.045) 1px, transparent 1px), linear-gradient(to bottom, rgba(15, 23, 42, 0.045) 1px, transparent 1px)",
          backgroundSize: "60px 60px",
          backgroundPosition: "center top",
        }}
      />
    </div>
  );
}
