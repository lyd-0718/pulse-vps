export type SubClientKey = "clash" | "surge" | "shadowrocket" | "singbox" | "share";

export interface SubClientDef {
  key: SubClientKey;
  label: string;
  hint: string;
  query: string;
  importUrl: ((subUrl: string, name: string) => string) | null;
}

function toBase64Url(input: string): string {
  const bytes = new TextEncoder().encode(input);
  let bin = "";
  for (let i = 0; i < bytes.length; i++) {
    bin += String.fromCharCode(bytes[i]);
  }
  return btoa(bin).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

export const SUB_CLIENTS: ReadonlyArray<SubClientDef> = [
  {
    key: "clash",
    label: "Clash",
    hint: "适用于 Clash Verge Rev、Mihomo Party、FlClash、Stash、Clash Meta for Android 等 mihomo 内核客户端",
    query: "",
    importUrl: (u, n) => `clash://install-config?url=${encodeURIComponent(u)}&name=${encodeURIComponent(n)}`,
  },
  {
    key: "surge",
    label: "Surge",
    hint: "适用于 Surge Mac (≥ 6.4.3) 与 Surge iOS (≥ 5.17 / Surge 6)，原生支持 AnyTLS 协议与托管自动更新",
    query: "&fmt=surge",
    importUrl: (u) => `surge:///install-config?url=${encodeURIComponent(u)}`,
  },
  {
    key: "shadowrocket",
    label: "Shadowrocket",
    hint: "适用于 iOS / macOS 小火箭。显式附带原生 conf 格式参数，自动匹配分流规则",
    query: "&fmt=shadowrocket",
    importUrl: (u, n) => `shadowrocket://add/sub://${toBase64Url(u)}?remark=${encodeURIComponent(n)}`,
  },
  {
    key: "singbox",
    label: "sing-box",
    hint: "适用于 sing-box 1.12+ 官方客户端（SFI / SFA / SFM），含 TUN 入站与完整分流规则",
    query: "&fmt=singbox",
    importUrl: (u, n) => `sing-box://import-remote-profile?url=${encodeURIComponent(u)}#${encodeURIComponent(n)}`,
  },
  {
    key: "share",
    label: "通用节点",
    hint: "适用于 v2rayN、v2rayNG、Hiddify 等仅识别节点列表的客户端（不含分流规则，完整下发当前套餐全部节点）",
    query: "&fmt=share",
    importUrl: null,
  },
];

export function buildSubUrl(
  workerUrl: string,
  token: string,
  client: SubClientDef,
  opts?: { noRules?: boolean },
): string {
  const base = workerUrl.replace(/\/+$/, "");
  const noRulesQuery = opts?.noRules && client.key !== "share" ? "&norules=1" : "";
  return `${base}/sub?token=${encodeURIComponent(token)}${client.query}${noRulesQuery}`;
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fall through to textarea fallback
  }
  try {
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand("copy");
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}

/**
 * Pure TypeScript ISO/IEC 18004 QR Code encoder (Error Correction Level M, Versions 1-40).
 * Zero external dependencies; returns merged SVG path data for crisp native React rendering.
 */
function qrMatrix(text: string): boolean[][] {
  const EXP: number[] = [];
  const LOG: number[] = [];
  for (let i = 0, x = 1; i < 255; i++) {
    EXP[i] = x;
    LOG[x] = i;
    x = (x << 1) ^ (x & 128 ? 0x11d : 0);
  }
  const mul = (a: number, b: number) => (a && b ? EXP[(LOG[a] + LOG[b]) % 255] : 0);

  const rs = (data: number[], n: number): number[] => {
    const g = [1];
    const r: number[] = [];
    for (let a = 0; a < n; a++) {
      g.push(0);
      r.push(0);
      for (let b = a + 1; b > 0; b--) g[b] ^= mul(g[b - 1], EXP[a]);
    }
    for (let a = 0; a < data.length; a++) {
      const f = data[a] ^ (r.shift() ?? 0);
      r.push(0);
      for (let b = 0; b < n; b++) r[b] ^= mul(g[b + 1], f);
    }
    return r;
  };

  const bch = (d: number, poly: number, deg: number): number => {
    let r = d << deg;
    for (let t = 17; t >= deg; t--) if ((r >> t) & 1) r ^= poly << (t - deg);
    return (d << deg) | r;
  };

  const applyFormat = (m: (boolean | null)[][], mask: number) => {
    const n = m.length;
    const bits = bch(mask, 0x537, 10) ^ 0x5412;
    for (let t = 0; t < 15; t++) {
      const b = ((bits >> t) & 1) === 1;
      m[t < 6 ? t : t < 8 ? t + 1 : 8][t < 8 ? 8 : t === 8 ? 7 : 14 - t] = b;
      m[t < 8 ? 8 : n - 15 + t][t < 8 ? n - 1 - t : 8] = b;
    }
    m[n - 8][8] = true;
  };

  type Cell = [number, number, number[]?];
  const build = (v: number): { m: (boolean | null)[][]; cells: Cell[] } => {
    const n = v * 4 + 17;
    const m: (boolean | null)[][] = Array.from({ length: n }, () => Array<boolean | null>(n).fill(null));
    const cells: Cell[] = [];
    const box = (cr: number, cc: number, pat: string) => {
      for (let dr = 1 - pat.length; dr < pat.length; dr++) {
        for (let dc = 1 - pat.length; dc < pat.length; dc++) {
          if (m[cr + dr] && cc + dc >= 0 && cc + dc < n) {
            m[cr + dr][cc + dc] = pat[Math.max(Math.abs(dr), Math.abs(dc))] === "1";
          }
        }
      }
    };
    box(3, 3, "11010");
    box(3, n - 4, "11010");
    box(n - 4, 3, "11010");
    if (v > 1) {
      const k = Math.floor(v / 7) + 2;
      const al = [6];
      const step = v === 32 ? 26 : Math.ceil((v * 4 + 4) / (k * 2 - 2)) * 2;
      for (let t = n - 7; al.length < k; t -= step) al.splice(1, 0, t);
      for (const r of al) {
        for (const c of al) {
          if (m[r][c] === null) box(r, c, "101");
        }
      }
    }
    for (let t = 8; t < n - 8; t++) m[6][t] = m[t][6] = t % 2 === 0;
    applyFormat(m, 0);
    if (v > 6) {
      const bits = bch(v, 0x1f25, 12);
      for (let t = 0; t < 18; t++) {
        m[Math.floor(t / 3)][n - 11 + (t % 3)] = m[n - 11 + (t % 3)][Math.floor(t / 3)] = ((bits >> t) & 1) === 1;
      }
    }
    for (let c = n - 1, up = true; c > 0; c -= 2, up = !up) {
      if (c === 6) c = 5;
      for (let t = 0; t < n; t++) {
        const r = up ? n - 1 - t : t;
        for (let h = 0; h < 2; h++) {
          if (m[r][c - h] === null) cells.push([r, c - h]);
        }
      }
    }
    return { m, cells };
  };

  const EC = [10, 16, 26, 18, 24, 16, 18, 22, 22, 26, 30, 22, 22, 24, 24, 28, 28, 26, 26, 26, 26];
  const NB = [
    1, 1, 1, 2, 2, 4, 4, 4, 5, 5, 5, 8, 9, 9, 10, 10, 11, 13, 14, 16, 17, 17, 18, 20, 21, 23, 25, 26, 28, 29, 31, 33,
    35, 37, 38, 40, 43, 45, 47, 49,
  ];
  const bytes = new TextEncoder().encode(text);
  const len = bytes.length;
  let v = 1;
  let q!: { m: (boolean | null)[][]; cells: Cell[] };
  let ecn = 0;
  let nb = 0;
  let dn = 0;
  for (; ; v++) {
    if (v > 40) throw new Error(`QR content too long (${len} UTF-8 bytes)`);
    q = build(v);
    ecn = EC[v - 1] || 28;
    nb = NB[v - 1];
    dn = (q.cells.length >> 3) - ecn * nb;
    if (4 + (v < 10 ? 8 : 16) + len * 8 <= dn * 8) break;
  }

  const bits: number[] = [];
  const put = (val: number, w: number) => {
    while (w--) bits.push((val >> w) & 1);
  };
  put(4, 4);
  put(len, v < 10 ? 8 : 16);
  for (let i = 0; i < len; i++) put(bytes[i], 8);
  put(0, Math.min(4, dn * 8 - bits.length));
  while (bits.length % 8) bits.push(0);

  const data: number[] = [];
  for (let i = 0; i < bits.length; i += 8) {
    data.push(parseInt(bits.slice(i, i + 8).join(""), 2));
  }
  for (let i = 0; data.length < dn; i++) data.push(i % 2 ? 0x11 : 0xec);

  const blocks: number[][] = [];
  const ecs: number[][] = [];
  for (let i = 0, x = 0; i < nb; i++) {
    const size = Math.floor(dn / nb) + (i < nb - (dn % nb) ? 0 : 1);
    blocks.push(data.slice(x, (x += size)));
    ecs.push(rs(blocks[i], ecn));
  }
  const out: number[] = [];
  for (let i = 0; i <= dn / nb; i++) {
    for (const b of blocks) if (i < b.length) out.push(b[i]);
  }
  for (let i = 0; i < ecn; i++) {
    for (const e of ecs) out.push(e[i]);
  }

  q.cells.forEach((p, k) => {
    const [r, c] = p;
    q.m[r][c] = ((out[k >> 3] >> (7 - (k & 7))) & 1) === 1;
    p[2] = [
      (r + c) % 2,
      r % 2,
      c % 3,
      (r + c) % 3,
      (Math.floor(r / 2) + Math.floor(c / 3)) % 2,
      ((r * c) % 2) + ((r * c) % 3),
      (((r * c) % 2) + ((r * c) % 3)) % 2,
      (((r + c) % 2) + ((r * c) % 3)) % 2,
    ];
  });

  const flip = (k: number) => {
    for (const p of q.cells) {
      if (p[2] && !p[2][k]) q.m[p[0]][p[1]] = !q.m[p[0]][p[1]];
    }
  };

  const penalty = (m: (boolean | null)[][]): number => {
    const n = m.length;
    let s = 0;
    let dark = 0;
    const lines: string[] = [];
    for (let r = 0; r < n; r++) {
      const a = m[r];
      const b = m[r - 1];
      let row = "";
      let col = "";
      for (let c = 0; c < n; c++) {
        row += a[c] ? "1" : "0";
        col += m[c][r] ? "1" : "0";
        if (a[c]) dark++;
        if (b && c && a[c] === b[c] && a[c] === a[c - 1] && a[c] === b[c - 1]) s += 3;
      }
      lines.push(row, col);
    }
    for (const l of lines) {
      for (const run of l.match(/0{5,}|1{5,}/g) || []) s += run.length - 2;
      s += (("0000" + l + "0000").match(/(?=10111010000|00001011101)/g) || []).length * 40;
    }
    return s + Math.floor(Math.abs(dark * 20 - n * n * 10) / (n * n)) * 10;
  };

  let best = 0;
  let bestP = Infinity;
  for (let i = 0; i < 8; i++) {
    flip(i);
    applyFormat(q.m, i);
    const p = penalty(q.m);
    flip(i);
    if (p < bestP) {
      bestP = p;
      best = i;
    }
  }
  flip(best);
  applyFormat(q.m, best);
  return q.m as boolean[][];
}

export function encodeQrSvgPath(text: string): { viewBoxSize: number; path: string } {
  const m = qrMatrix(text);
  const n = m.length;
  let d = "";
  for (let r = 0; r < n; r++) {
    for (let c = 0; c < n; c++) {
      if (m[r][c]) {
        const s = c;
        while (c + 1 < n && m[r][c + 1]) c++;
        d += `M${s + 4} ${r + 4}h${c - s + 1}v1H${s + 4}z`;
      }
    }
  }
  return { viewBoxSize: n + 8, path: d };
}
