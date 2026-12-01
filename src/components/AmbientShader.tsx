import { useEffect, useRef } from "react";

const VERT_SRC = `
attribute vec2 a_pos;
varying vec2 v_uv;
void main() {
  v_uv = a_pos * 0.5 + 0.5;
  gl_Position = vec4(a_pos, 0.0, 1.0);
}
`;

// One diffused mesh gradient (弥散渐变) for the whole console:
// - six very wide analytic Gaussian emitters, so no two points on screen are separated by a
//   color edge (exp(-d²) has no shoulder);
// - the emitters wander, swell and recede, and the plane they sit on is gently bent, so the
//   fields flow into each other like liquid instead of sliding as rigid blobs;
// - weighted blending in linear light so midtones never turn grey;
// - triangular dithering so 8-bit panels show no banding.
const FRAG_SRC = `
precision highp float;

varying vec2 v_uv;
uniform float u_time;
uniform vec2 u_resolution;
uniform vec2 u_mouse;
uniform vec3 u_base;
uniform vec3 u_col[6];
uniform float u_w0;
uniform float u_spread;
uniform float u_phase;
uniform float u_amp;
uniform float u_flow;

float hash12(vec2 p) {
  vec3 p3 = fract(vec3(p.xyx) * 0.1031);
  p3 += dot(p3, p3.yzx + 33.33);
  return fract((p3.x + p3.y) * p3.z);
}

vec3 toLinear(vec3 c) {
  return pow(max(c, vec3(0.0)), vec3(2.2));
}

vec3 toSRGB(vec3 c) {
  return pow(max(c, vec3(0.0)), vec3(1.0 / 2.2));
}

float gauss(vec2 uv, vec2 center, vec2 radius) {
  vec2 d = (uv - center) / radius;
  return exp(-dot(d, d));
}

void main() {
  vec2 uv = v_uv;
  float aspect = u_resolution.x / max(1.0, u_resolution.y);
  vec2 scale = vec2(mix(1.0, aspect, 0.35), 1.0);
  vec2 pos = (uv - 0.5) * scale + 0.5;

  vec2 parallax = (u_mouse - 0.5) * 0.025;
  // u_phase is the motion clock (seconds x speed); u_amp scales how far the emitters travel;
  // u_flow scales everything that makes the motion read as liquid (warp, second harmonic, breathing).
  float t = u_phase * 0.09;
  float a = u_amp;
  float f = u_flow;

  // Liquid warp: bend the sampling plane with two slow sine waves per axis. The waves are longer
  // than the screen and shallow (slope < 0.2), so the bend stretches the fields without folding
  // them, and no edge can appear.
  pos += f * 0.036 * vec2(
    sin(pos.y * 2.6 + t * 1.30) + 0.5 * sin(pos.y * 4.1 - t * 0.90 + 1.7),
    cos(pos.x * 2.3 - t * 1.10) + 0.5 * cos(pos.x * 3.7 + t * 0.80 + 0.6)
  );

  // Each emitter wanders around its home corner on two incommensurate sines, so its path never
  // visibly loops.
  vec2 c1 = vec2(0.14, 0.82) + a * vec2(0.10 * sin(t * 0.90),       0.09 * cos(t * 0.72))
          + f * 0.05 * vec2(sin(t * 1.63 + 0.4), cos(t * 1.37 + 2.1)) + parallax * 0.7;
  vec2 c2 = vec2(0.86, 0.78) + a * vec2(0.10 * cos(t * 0.78 + 1.4), 0.10 * sin(t * 0.68 + 0.8))
          + f * 0.05 * vec2(cos(t * 1.49 + 3.0), sin(t * 1.71 + 0.2)) - parallax * 0.5;
  vec2 c3 = vec2(0.84, 0.16) + a * vec2(0.11 * sin(t * 0.65 + 2.6), 0.10 * cos(t * 0.84 + 1.9))
          + f * 0.05 * vec2(sin(t * 1.57 + 5.1), cos(t * 1.29 + 4.0)) + parallax * 0.6;
  vec2 c4 = vec2(0.16, 0.18) + a * vec2(0.10 * cos(t * 0.74 + 3.8), 0.09 * sin(t * 0.80 + 2.5))
          + f * 0.05 * vec2(cos(t * 1.41 + 1.2), sin(t * 1.67 + 5.6)) - parallax * 0.6;
  vec2 c5 = vec2(0.52, 0.56) + a * vec2(0.14 * sin(t * 0.52 + 0.9), 0.10 * cos(t * 0.58 + 2.1))
          + f * 0.06 * vec2(sin(t * 1.19 + 2.2), cos(t * 1.33 + 0.7)) + parallax * 0.4;
  vec2 c6 = vec2(0.50, 0.06) + a * vec2(0.16 * cos(t * 0.47 + 4.2), 0.08 * sin(t * 0.61 + 3.3))
          + f * 0.05 * vec2(cos(t * 1.11 + 0.5), sin(t * 1.53 + 2.9)) - parallax * 0.3;

  // u_w0 is the weight of the neutral base: low keeps the hues' identity instead of averaging to grey.
  // u_spread scales every emitter radius: below 1 the colour fields separate more, and because each
  // one is still a pure Gaussian there is no shoulder, so no edge appears however tight it gets.
  // Each emitter also breathes: its weight swells and recedes on its own period.
  float w0 = u_w0;
  float sp = u_spread;
  float br = 0.14 * f;
  float w1 = gauss(pos, c1, vec2(0.74, 0.72) * sp) * 1.15 * (1.0 + br * sin(t * 0.83));
  float w2 = gauss(pos, c2, vec2(0.76, 0.70) * sp) * 1.08 * (1.0 + br * sin(t * 0.71 + 1.9));
  float w3 = gauss(pos, c3, vec2(0.78, 0.74) * sp) * 1.12 * (1.0 + br * sin(t * 0.94 + 3.7));
  float w4 = gauss(pos, c4, vec2(0.74, 0.76) * sp) * 1.05 * (1.0 + br * sin(t * 0.77 + 5.2));
  float w5 = gauss(pos, c5, vec2(0.86, 0.82) * sp) * 0.70 * (1.0 + br * sin(t * 0.59 + 0.8));
  float w6 = gauss(pos, c6, vec2(0.84, 0.66) * sp) * 0.85 * (1.0 + br * sin(t * 0.66 + 2.6));

  vec3 colBase = u_base;
  vec3 col1 = u_col[0];
  vec3 col2 = u_col[1];
  vec3 col3 = u_col[2];
  vec3 col4 = u_col[3];
  vec3 col5 = u_col[4];
  vec3 col6 = u_col[5];

  vec3 linSum =
    toLinear(colBase) * w0 +
    toLinear(col1)    * w1 +
    toLinear(col2)    * w2 +
    toLinear(col3)    * w3 +
    toLinear(col4)    * w4 +
    toLinear(col5)    * w5 +
    toLinear(col6)    * w6;

  float wTotal = w0 + w1 + w2 + w3 + w4 + w5 + w6;
  vec3 col = toSRGB(linSum / wTotal);

  float n1 = hash12(gl_FragCoord.xy + fract(u_time) * 19.3);
  float n2 = hash12(gl_FragCoord.xy + vec2(17.1, 31.7) + fract(u_time) * 11.7);
  float dither = (n1 + n2 - 1.0) * (1.25 / 255.0);
  col = clamp(col + dither, 0.0, 1.0);

  gl_FragColor = vec4(col, 1.0);
}
`;

type RGB = [number, number, number];
/**
 * cols are the six emitters in screen order: top-left, top-right, bottom-right, bottom-left,
 * centre, bottom-centre. baseWeight (default 0.40) and spread (default 1) tune how far the
 * fields keep their own colour before they melt into each other.
 */
interface Palette {
  base: RGB;
  cols: [RGB, RGB, RGB, RGB, RGB, RGB];
  baseWeight?: number;
  spread?: number;
}

/**
 * Diffused-gradient palettes. Each keeps real light/dark variation (so the frosted panels have
 * something to refract) without leaning on the lilac/pink pastel cliché.
 * Preview any of them on the live site with ?bg=<name>; DEFAULT_PALETTE is what everyone sees.
 */
export const PALETTES: Record<string, Palette> = {
  // 晨雾：浅天蓝 × 薄荷 × 象牙 × 浅沙，冷中带暖
  haze: {
    base: [0.94, 0.95, 0.96],
    cols: [
      [0.72, 0.83, 0.95],
      [0.8, 0.92, 0.88],
      [0.97, 0.94, 0.88],
      [0.9, 0.85, 0.77],
      [0.98, 0.98, 0.985],
      [0.8, 0.85, 0.92],
    ],
  },
  // 晴空：单一蓝色相，从天顶的湛蓝退到地平线的白
  sky: {
    base: [0.95, 0.97, 1.0],
    cols: [
      [0.28, 0.58, 0.98],
      [0.5, 0.76, 1.0],
      [0.97, 0.97, 0.98],
      [0.7, 0.87, 1.0],
      [0.9, 0.95, 1.0],
      [0.93, 0.96, 1.0],
    ],
    baseWeight: 0.22,
    spread: 0.72,
  },
  // 湖光：深湖蓝 × 松石绿 × 浅水沫，同一片水里的冷色
  lagoon: {
    base: [0.9, 0.96, 0.96],
    cols: [
      [0.14, 0.52, 0.78],
      [0.22, 0.76, 0.74],
      [0.78, 0.96, 0.84],
      [0.32, 0.62, 0.95],
      [0.88, 0.98, 0.96],
      [0.55, 0.87, 0.88],
    ],
    baseWeight: 0.22,
    spread: 0.72,
  },
  // 朝霞：上方晴蓝，下方一线金杏色的地平线
  dawn: {
    base: [0.98, 0.97, 0.93],
    cols: [
      [0.4, 0.72, 0.97],
      [0.6, 0.8, 0.98],
      [1.0, 0.82, 0.48],
      [1.0, 0.86, 0.6],
      [1.0, 0.97, 0.91],
      [1.0, 0.76, 0.46],
    ],
    baseWeight: 0.22,
    spread: 0.72,
  },
  // 青瓷：玉绿 × 竹青，右下一点暖瓷光
  celadon: {
    base: [0.94, 0.96, 0.93],
    cols: [
      [0.36, 0.68, 0.6],
      [0.7, 0.88, 0.8],
      [0.99, 0.93, 0.76],
      [0.68, 0.84, 0.64],
      [0.96, 0.98, 0.94],
      [0.54, 0.8, 0.76],
    ],
    baseWeight: 0.22,
    spread: 0.72,
  },
  // 蓝调：入夜前的石青蓝，角上一盏暖灯
  dusk: {
    base: [0.9, 0.92, 0.95],
    cols: [
      [0.26, 0.46, 0.74],
      [0.48, 0.64, 0.86],
      [1.0, 0.86, 0.56],
      [0.42, 0.6, 0.82],
      [0.9, 0.93, 0.97],
      [0.99, 0.9, 0.72],
    ],
    baseWeight: 0.22,
    spread: 0.72,
  },
  // 琥珀：杏橙 × 蜂蜜 × 奶油，整片暖光
  amber: {
    base: [0.99, 0.96, 0.92],
    cols: [
      [1.0, 0.76, 0.46],
      [1.0, 0.92, 0.72],
      [0.99, 0.84, 0.46],
      [0.99, 0.74, 0.46],
      [1.0, 0.97, 0.92],
      [0.99, 0.84, 0.66],
    ],
    baseWeight: 0.22,
    spread: 0.72,
  },
  // 海盐：水蓝 × 浅青 × 一点沙色
  sea: {
    base: [0.92, 0.95, 0.96],
    cols: [
      [0.66, 0.85, 0.94],
      [0.72, 0.91, 0.89],
      [0.95, 0.91, 0.83],
      [0.7, 0.82, 0.95],
      [0.96, 0.985, 0.985],
      [0.78, 0.91, 0.93],
    ],
  },
  // 暖沙：杏 × 奶油 × 淡金 × 鼠尾草
  dune: {
    base: [0.955, 0.94, 0.92],
    cols: [
      [0.97, 0.84, 0.73],
      [0.985, 0.93, 0.85],
      [0.95, 0.88, 0.72],
      [0.83, 0.89, 0.81],
      [0.99, 0.975, 0.94],
      [0.93, 0.8, 0.73],
    ],
  },
  // 石墨：冷灰为主，一点暖光
  graphite: {
    base: [0.92, 0.93, 0.945],
    cols: [
      [0.8, 0.84, 0.9],
      [0.88, 0.9, 0.94],
      [0.95, 0.93, 0.89],
      [0.78, 0.82, 0.88],
      [0.965, 0.97, 0.98],
      [0.86, 0.89, 0.93],
    ],
  },
};

export const DEFAULT_PALETTE = "dusk";

/**
 * How alive the backdrop is. speed multiplies the motion clock, amp how far the emitters travel,
 * flow the liquid deformation. A colour field takes roughly 78 s / speed to cross and come back:
 * about 25 s at "flow", 12 s at "swift" (the owner asked for a little faster than "lively").
 * Preview on the live site with ?motion=<name>.
 */
interface Motion {
  speed: number;
  amp: number;
  flow: number;
}
export const MOTIONS: Record<string, Motion> = {
  calm: { speed: 2.0, amp: 1.4, flow: 0.6 },
  flow: { speed: 3.2, amp: 1.8, flow: 1.0 },
  lively: { speed: 5.0, amp: 2.2, flow: 1.3 },
  swift: { speed: 6.5, amp: 2.2, flow: 1.3 },
};

export const DEFAULT_MOTION = "swift";

function pickFromQuery<T>(param: string, table: Record<string, T>, fallback: string): T {
  try {
    const key = new URLSearchParams(window.location.search).get(param);
    if (key && table[key]) return table[key];
  } catch {
    // ignore
  }
  return table[fallback];
}

function compileShader(gl: WebGLRenderingContext, type: number, src: string): WebGLShader | null {
  const shader = gl.createShader(type);
  if (!shader) return null;
  gl.shaderSource(shader, src);
  gl.compileShader(shader);
  if (!gl.getShaderParameter(shader, gl.COMPILE_STATUS)) {
    gl.deleteShader(shader);
    return null;
  }
  return shader;
}

/**
 * Fixed full-viewport backdrop. When WebGL is unavailable the canvas stays transparent and the
 * CSS gradient declared on <html> in index.css shows through instead.
 */
export function AmbientShader() {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const gl = canvas.getContext("webgl", { alpha: false, antialias: false, powerPreference: "low-power" });
    if (!gl) return;

    const vs = compileShader(gl, gl.VERTEX_SHADER, VERT_SRC);
    const fs = compileShader(gl, gl.FRAGMENT_SHADER, FRAG_SRC);
    if (!vs || !fs) return;

    const prog = gl.createProgram();
    if (!prog) return;
    gl.attachShader(prog, vs);
    gl.attachShader(prog, fs);
    gl.linkProgram(prog);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) return;

    gl.useProgram(prog);
    const buf = gl.createBuffer();
    gl.bindBuffer(gl.ARRAY_BUFFER, buf);
    gl.bufferData(gl.ARRAY_BUFFER, new Float32Array([-1, -1, 3, -1, -1, 3]), gl.STATIC_DRAW);

    const aPos = gl.getAttribLocation(prog, "a_pos");
    gl.enableVertexAttribArray(aPos);
    gl.vertexAttribPointer(aPos, 2, gl.FLOAT, false, 0, 0);

    const uTime = gl.getUniformLocation(prog, "u_time");
    const uRes = gl.getUniformLocation(prog, "u_resolution");
    const uMouse = gl.getUniformLocation(prog, "u_mouse");
    const uPhase = gl.getUniformLocation(prog, "u_phase");
    const palette = pickFromQuery("bg", PALETTES, DEFAULT_PALETTE);
    const motion = pickFromQuery("motion", MOTIONS, DEFAULT_MOTION);
    gl.uniform1f(gl.getUniformLocation(prog, "u_amp"), motion.amp);
    gl.uniform1f(gl.getUniformLocation(prog, "u_flow"), motion.flow);
    gl.uniform3f(gl.getUniformLocation(prog, "u_base"), ...palette.base);
    gl.uniform3fv(gl.getUniformLocation(prog, "u_col[0]"), new Float32Array(palette.cols.flat()));
    gl.uniform1f(gl.getUniformLocation(prog, "u_w0"), palette.baseWeight ?? 0.4);
    gl.uniform1f(gl.getUniformLocation(prog, "u_spread"), palette.spread ?? 1);

    const motionQuery = window.matchMedia("(prefers-reduced-motion: reduce)");
    let reduceMotion = motionQuery.matches;

    let targetMx = 0.5;
    let targetMy = 0.5;
    let mx = 0.5;
    let my = 0.5;
    const start = performance.now();
    const elapsed = () => (reduceMotion ? 1.5 : (performance.now() - start) * 0.001);

    const renderFrame = (elapsedSec: number) => {
      gl.uniform1f(uTime, elapsedSec);
      gl.uniform1f(uPhase, elapsedSec * motion.speed);
      gl.uniform2f(uRes, canvas.width, canvas.height);
      gl.uniform2f(uMouse, mx, my);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
    };

    const resize = () => {
      // The gradient is low-frequency; rendering at 1.25x DPR max keeps it smooth and cheap.
      const dpr = Math.min(window.devicePixelRatio || 1, 1.25);
      const w = Math.floor(window.innerWidth * dpr);
      const h = Math.floor(window.innerHeight * dpr);
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
      }
      gl.viewport(0, 0, canvas.width, canvas.height);
      renderFrame(elapsed());
    };

    const onMove = (e: PointerEvent) => {
      if (reduceMotion) return;
      targetMx = e.clientX / Math.max(1, window.innerWidth);
      targetMy = 1.0 - e.clientY / Math.max(1, window.innerHeight);
    };
    window.addEventListener("pointermove", onMove, { passive: true });
    window.addEventListener("resize", resize);

    let rafId = 0;
    let lastDraw = 0;

    const frame = (now: number) => {
      if (reduceMotion) return;
      rafId = requestAnimationFrame(frame);
      if (document.hidden) return;
      if (now - lastDraw < 48) return;
      lastDraw = now;
      mx += (targetMx - mx) * 0.05;
      my += (targetMy - my) * 0.05;
      renderFrame((now - start) * 0.001);
    };

    const onMotionChange = (e: MediaQueryListEvent) => {
      reduceMotion = e.matches;
      cancelAnimationFrame(rafId);
      if (reduceMotion) {
        mx = 0.5;
        my = 0.5;
        renderFrame(1.5);
      } else {
        rafId = requestAnimationFrame(frame);
      }
    };
    motionQuery.addEventListener("change", onMotionChange);

    resize();
    if (!reduceMotion) {
      rafId = requestAnimationFrame(frame);
    }

    return () => {
      cancelAnimationFrame(rafId);
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("resize", resize);
      motionQuery.removeEventListener("change", onMotionChange);
    };
  }, []);

  return (
    <canvas
      ref={canvasRef}
      aria-hidden="true"
      className="pointer-events-none fixed inset-0 z-0 h-full w-full"
    />
  );
}
