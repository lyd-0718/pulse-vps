import { useEffect, useRef } from "react";

export type ShaderPreset = "silk-mesh" | "soft-dunes" | "lagoon-mist";

interface AmbientShaderProps {
  preset: ShaderPreset;
}

const VERT_SRC = `
attribute vec2 a_pos;
varying vec2 v_uv;
void main() {
  v_uv = a_pos * 0.5 + 0.5;
  gl_Position = vec4(a_pos, 0.0, 1.0);
}
`;

// True C-infinity Gaussian Diffused Mesh Gradient (弥散渐变):
// - Pure analytic wide-radius Gaussian emitters (zero fbm ridges / zero hard boundaries)
// - Linear-light weighted color blending (no muddy sRGB midtones)
// - Triangular dithering (zero 8-bit color banding)
const FRAG_SRC = `
precision highp float;

varying vec2 v_uv;
uniform float u_time;
uniform vec2 u_resolution;
uniform vec2 u_mouse;
uniform int u_mode;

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
  // Subtle aspect normalization so orbs stay organic across ultrawide & mobile
  vec2 scale = vec2(mix(1.0, aspect, 0.35), 1.0);
  vec2 pos = (uv - 0.5) * scale + 0.5;

  // Very gentle pointer parallax
  vec2 parallax = (u_mouse - 0.5) * 0.03;

  // Slow, meditative Lissajous drift
  float t = u_time * 0.11;

  vec2 c1 = vec2(0.16 + 0.12 * sin(t * 0.90),       0.84 + 0.10 * cos(t * 0.72)) + parallax * 0.7;
  vec2 c2 = vec2(0.84 + 0.11 * cos(t * 0.78 + 1.4), 0.80 + 0.12 * sin(t * 0.68 + 0.8)) - parallax * 0.5;
  vec2 c3 = vec2(0.82 + 0.12 * sin(t * 0.65 + 2.6), 0.16 + 0.11 * cos(t * 0.84 + 1.9)) + parallax * 0.6;
  vec2 c4 = vec2(0.18 + 0.11 * cos(t * 0.74 + 3.8), 0.18 + 0.10 * sin(t * 0.80 + 2.5)) - parallax * 0.6;
  vec2 c5 = vec2(0.50 + 0.14 * sin(t * 0.52 + 0.9), 0.52 + 0.10 * cos(t * 0.58 + 2.1)) + parallax * 0.4;

  // Ultra-wide diffusion radii so every hue blends seamlessly edge-to-edge
  float w0 = 0.58;
  float w1 = gauss(pos, c1, vec2(0.76, 0.74)) * 1.15;
  float w2 = gauss(pos, c2, vec2(0.78, 0.72)) * 1.08;
  float w3 = gauss(pos, c3, vec2(0.80, 0.76)) * 1.12;
  float w4 = gauss(pos, c4, vec2(0.76, 0.78)) * 1.05;
  float w5 = gauss(pos, c5, vec2(0.85, 0.82)) * 0.72;

  vec3 colBase, col1, col2, col3, col4, col5;

  if (u_mode == 0) {
    // Silk Mesh — 晨光弥散 (天青蓝 × 浅丁香 × 暖蜜桃 × 清薄荷)
    colBase = vec3(0.955, 0.963, 0.978);
    col1    = vec3(0.825, 0.896, 0.992);
    col2    = vec3(0.902, 0.866, 0.992);
    col3    = vec3(0.992, 0.888, 0.864);
    col4    = vec3(0.836, 0.950, 0.942);
    col5    = vec3(0.986, 0.989, 0.996);
  } else if (u_mode == 1) {
    // Soft Dunes — 暖阳弥散 (香槟杏 × 樱花雾粉 × 淡薰衣草 × 象牙瓷白)
    colBase = vec3(0.968, 0.957, 0.943);
    col1    = vec3(0.990, 0.900, 0.826);
    col2    = vec3(0.986, 0.876, 0.898);
    col3    = vec3(0.896, 0.892, 0.974);
    col4    = vec3(0.976, 0.934, 0.868);
    col5    = vec3(0.994, 0.986, 0.976);
  } else {
    // Lagoon Mist — 海雾弥散 (海盐青釉 × 冰湖浅蓝 × 晴空淡紫 × 翡翠薄荷)
    colBase = vec3(0.948, 0.968, 0.976);
    col1    = vec3(0.818, 0.940, 0.934);
    col2    = vec3(0.832, 0.908, 0.990);
    col3    = vec3(0.892, 0.896, 0.986);
    col4    = vec3(0.866, 0.954, 0.916);
    col5    = vec3(0.985, 0.993, 0.997);
  }

  // Normalized linear-light Gaussian accumulation (100% smooth, zero boundaries)
  vec3 linSum =
    toLinear(colBase) * w0 +
    toLinear(col1)    * w1 +
    toLinear(col2)    * w2 +
    toLinear(col3)    * w3 +
    toLinear(col4)    * w4 +
    toLinear(col5)    * w5;

  float wTotal = w0 + w1 + w2 + w3 + w4 + w5;
  vec3 col = toSRGB(linSum / wTotal);

  // Triangular dithering (~1 LSB) eliminates 8-bit pastel banding completely
  float n1 = hash12(gl_FragCoord.xy + fract(u_time) * 19.3);
  float n2 = hash12(gl_FragCoord.xy + vec2(17.1, 31.7) + fract(u_time) * 11.7);
  float dither = (n1 + n2 - 1.0) * (1.25 / 255.0);
  col = clamp(col + dither, 0.0, 1.0);

  gl_FragColor = vec4(col, 1.0);
}
`;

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

export function AmbientShader({ preset }: AmbientShaderProps) {
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const modeRef = useRef<number>(0);
  const drawOnceRef = useRef<(() => void) | null>(null);

  useEffect(() => {
    modeRef.current = preset === "silk-mesh" ? 0 : preset === "soft-dunes" ? 1 : 2;
    drawOnceRef.current?.();
  }, [preset]);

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
    const uMode = gl.getUniformLocation(prog, "u_mode");

    const motionQuery = window.matchMedia("(prefers-reduced-motion: reduce)");
    let reduceMotion = motionQuery.matches;

    let targetMx = 0.5;
    let targetMy = 0.5;
    let mx = 0.5;
    let my = 0.5;
    const start = performance.now();

    const renderFrame = (elapsedSec: number) => {
      gl.uniform1f(uTime, elapsedSec);
      gl.uniform2f(uRes, canvas.width, canvas.height);
      gl.uniform2f(uMouse, mx, my);
      gl.uniform1i(uMode, modeRef.current);
      gl.drawArrays(gl.TRIANGLES, 0, 3);
    };

    const resize = () => {
      const dpr = Math.min(window.devicePixelRatio || 1, 1.5);
      const w = Math.floor(window.innerWidth * dpr);
      const h = Math.floor(window.innerHeight * dpr);
      if (canvas.width !== w || canvas.height !== h) {
        canvas.width = w;
        canvas.height = h;
      }
      gl.viewport(0, 0, canvas.width, canvas.height);
      renderFrame(reduceMotion ? 1.5 : (performance.now() - start) * 0.001);
    };

    drawOnceRef.current = () => renderFrame(reduceMotion ? 1.5 : (performance.now() - start) * 0.001);

    const onMove = (e: PointerEvent) => {
      if (reduceMotion) return;
      targetMx = e.clientX / Math.max(1, window.innerWidth);
      targetMy = 1.0 - e.clientY / Math.max(1, window.innerHeight);
    };
    window.addEventListener("pointermove", onMove, { passive: true });
    window.addEventListener("resize", resize);

    let rafId = 0;
    let lastDraw = 0;
    let lastMode = -1;

    const frame = (now: number) => {
      if (reduceMotion) return;
      rafId = requestAnimationFrame(frame);
      if (document.hidden) return;
      const modeChanged = modeRef.current !== lastMode;
      if (!modeChanged && now - lastDraw < 34) return;
      lastDraw = now;
      lastMode = modeRef.current;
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
      drawOnceRef.current = null;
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
