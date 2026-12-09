import type { GlassOptics } from "@/components/liquid-glass";

/**
 * Shared 3D sculpted Liquid Glass optics profiles for Prism.
 * Calibrated against Prism's pure-DOM optical stage so every surface shows genuine
 * refractive bevels, luminous rim caustics, and crisp WCAG AA text legibility
 * without looking like a flat opaque white card.
 */

export const GATE_CARD_OPTICS: GlassOptics = {
  bendMode: "edge",
  refraction: 1.35,
  dispersion: 0.22,
  bevel: 1.05,
  light: 1.08,
  rim: 1.2,
  rimWidth: 0.42,
  fresnel: 1.35,
  inner: 0.88,
  reflection: 0.92,
  caustic: 0.8,
  mirror: 1,
  saturation: 1.65,
  frostMix: 0.82,
  frostEdge: 1.22,
  cursorLight: true,
  shadow: 0,
};

export const DASHBOARD_RAIL_OPTICS: GlassOptics = {
  bendMode: "edge",
  refraction: 1.28,
  dispersion: 0.18,
  bevel: 1.0,
  light: 1.04,
  rim: 1.18,
  rimWidth: 0.72,
  fresnel: 1.28,
  inner: 0.88,
  reflection: 0.9,
  caustic: 0.72,
  mirror: 1,
  saturation: 1.6,
  frostMix: 0.84,
  frostEdge: 1.2,
  cursorLight: true,
  shadow: 0,
};

export const COMMAND_BAR_OPTICS: GlassOptics = {
  bendMode: "edge",
  refraction: 1.32,
  dispersion: 0.2,
  bevel: 1.02,
  light: 1.06,
  rim: 1.2,
  rimWidth: 0.8,
  fresnel: 1.32,
  inner: 0.9,
  reflection: 0.92,
  caustic: 0.76,
  mirror: 1,
  saturation: 1.62,
  frostMix: 0.82,
  frostEdge: 1.22,
  cursorLight: true,
  shadow: 0,
};

export const HOST_CARD_OPTICS: GlassOptics = {
  bendMode: "edge",
  refraction: 1.34,
  dispersion: 0.2,
  bevel: 1.04,
  light: 1.08,
  rim: 1.22,
  rimWidth: 0.78,
  fresnel: 1.34,
  inner: 0.88,
  reflection: 0.92,
  caustic: 0.78,
  mirror: 1,
  saturation: 1.64,
  frostMix: 0.82,
  frostEdge: 1.22,
  cursorLight: true,
  shadow: 0,
};
