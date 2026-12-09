import { SegmentedControl, SegmentedControlItem } from "@ui-sdk/react/segmented-control";
import {
  AlertTriangle,
  ChevronRight,
  Copy,
  Download,
  Eye,
  EyeOff,
  Gauge,
  KeyRound,
  LogOut,
  QrCode,
  RefreshCw,
  Shield,
  Sparkles,
  X,
} from "lucide-react";
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import type { MeResponse } from "../../shared/types";
import * as api from "../lib/api";
import { formatBytes } from "../lib/format";
import {
  buildSubUrl,
  copyTextToClipboard,
  encodeQrSvgPath,
  SUB_CLIENTS,
  type SubClientKey,
} from "../lib/qr";
import { BrandMark } from "./BrandMark";
import {
  GlassActionButton,
  GlassBadge,
  GlassButton,
  GlassCard,
  GlassLayer,
  followGlass,
  setGlassTempo,
  type GlassOptics,
} from "@/components/liquid-glass";
import { Switch } from "@/components/liquid-glass/controls/Switch";
import {
  GlassDialog,
  GlassDialogClose,
  GlassDialogContent,
  GlassDialogDescription,
  GlassDialogFooter,
  GlassDialogTitle,
} from "@/components/liquid-glass/glass-dialog";
import { GlassToaster, toast } from "@/components/liquid-glass/glass-toast";

const ERROR_MESSAGES: Record<string, string> = {
  disabled: "你的账号已被管理员停用，如需恢复访问请联系管理员。",
  tenant_mismatch: "仅限本公司 Lark 企业账号登录，外部企业账号已被拒绝。",
  not_provisioned: "当前暂未开启自助开通（或该邮箱需要管理员手动绑定），请联系管理员。",
  lark_not_configured: "管理员尚未完成 Lark 登录配置，请联系管理员获取订阅链接。",
  oauth_denied: "你已取消 Lark 授权登录，可点击下方按钮重新登录。",
  invalid_state: "登录校验已过期或无效，请重新点击登录按钮。",
  token_exchange_failed: "Lark 授权验证失败，请稍后重试。",
  userinfo_failed: "读取 Lark 用户资料失败，请稍后重试。",
  server_error: "服务端处理登录时出错，请稍后重试。",
};

const CLIENT_STORAGE_KEY = "prism_me_client";
const NORULES_STORAGE_KEY = "prism_me_norules";

const GRID_COLS = 17;
const GRID_ROWS = 22;

const HERO_CARD_OPTICS: GlassOptics = {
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

const PASS_CARD_OPTICS: GlassOptics = {
  ...HERO_CARD_OPTICS,
  rimWidth: 0.85,
  inner: 0.92,
};

const TAB_PILL_OPTICS: GlassOptics = {
  tintColor: "#ffffff",
  bendMode: "edge",
  refraction: 1.42,
  dispersion: 0.24,
  bevel: 1.04,
  light: 1.2,
  rim: 1.42,
  rimWidth: 0.88,
  fresnel: 1.48,
  inner: 0.72,
  reflection: 1.12,
  caustic: 0.88,
  mirror: 1,
  saturation: 1.55,
  frostMix: 0.45,
  frostEdge: 1.15,
  cursorLight: true,
  shadow: 0.45,
};

const FAQ_ITEMS = [
  {
    id: "clash",
    title: "电脑端：Clash Verge Rev / Mihomo Party / FlClash",
    content: (
      <>
        切换到「Clash」标签后，点击「一键导入 Clash」即可自动唤起客户端；或复制订阅地址，在客户端「订阅 / Profiles」页面粘贴并更新，随后开启「系统代理」或「TUN 模式」即可。
      </>
    ),
  },
  {
    id: "surge",
    title: "macOS / iOS：Surge 6（原生 AnyTLS 支持）",
    content: (
      <>
        需使用 Surge Mac ≥ 6.4.3 或 Surge iOS ≥ 5.17（Surge 6）以完整支持 AnyTLS 协议。选择「Surge」标签后可直接点击「一键导入 Surge」或扫码导入；如需完全自建规则，开启上方「仅下发节点」开关，再在本地配置中使用{" "}
        <code className="rounded bg-slate-900/[0.06] px-1.5 py-0.5 font-mono text-[12px] text-slate-900">
          policy-path
        </code>{" "}
        引用即可。
      </>
    ),
  },
  {
    id: "shadowrocket",
    title: "iOS / iPadOS：Shadowrocket 小火箭",
    content: (
      <>
        切换到「Shadowrocket」标签后，用手机打开本页直接点「一键导入」；或在电脑上点击「二维码」→ 默认即为「一键导入码」，用小火箭首页左上角扫码即可一键添加。
      </>
    ),
  },
  {
    id: "rules",
    title: "公司智能分流 vs 零规则纯节点模式",
    content: (
      <>
        默认模式由公司统一维护分流规则（公司内网与国内站点直连、海外办公与 AI 服务自动走对应专线）；开启「仅下发节点」后将完整下发你当前套餐内的全部节点（含已授权的专属/家宽节点），仅剥离预设策略组与分流规则，方便高阶用户自行编写分流配置。
      </>
    ),
  },
] as const;

function gridFade(col: number, row: number): number {
  const dx = (col - (GRID_COLS - 1) / 2) / (GRID_COLS / 2);
  const dy = (row - (GRID_ROWS - 1) / 2) / (GRID_ROWS / 2);
  return Math.min(1, Math.max(0, (1 - Math.hypot(dx, dy)) / 0.48));
}

function maskSubUrl(url: string): string {
  return url.replace(/([?&]token=)([^&]+)/, (_match, prefix: string, tok: string) =>
    tok.length > 8 ? `${prefix}${tok.slice(0, 4)}••••••${tok.slice(-4)}` : `${prefix}••••••`,
  );
}

function formatRotatedAt(rawTs?: number): string {
  if (!rawTs || rawTs <= 0) return "";
  const ms = rawTs < 1e12 ? rawTs * 1000 : rawTs;
  try {
    return new Intl.DateTimeFormat("zh-CN", {
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
    }).format(new Date(ms));
  } catch {
    return "";
  }
}

/**
 * Continuous WebGL2 Liquid Glass segmented control.
 * Keeps ONE persistent GlassLayer capsule mounted across switches (never unmounts, never hands
 * off through an opaque white GlassLens landing frame), gliding smoothly via GPU transform while
 * `followGlass` updates refraction live on every frame and `lightGlass` pulses on arrival.
 */
function LiquidSegmentedTabs<T extends string>({
  options,
  value,
  onValueChange,
  ariaLabel,
  className = "",
  itemClassName = "",
  pillRadiusClass = "rounded-xl sm:rounded-full",
  getItemExtraClass,
}: {
  options: ReadonlyArray<{ value: T; label: string }>;
  value: T;
  onValueChange: (next: T) => void;
  ariaLabel: string;
  className?: string;
  itemClassName?: string;
  pillRadiusClass?: string;
  getItemExtraClass?: (index: number, total: number) => string;
}) {
  const wrapRef = useRef<HTMLDivElement | null>(null);
  const pillRef = useRef<HTMLSpanElement | null>(null);
  const readyRef = useRef(false);
  const [pill, setPill] = useState<{ x: number; y: number; w: number; h: number; animate: boolean } | null>(null);

  const measure = useCallback(
    (animate: boolean) => {
      const wrap = wrapRef.current;
      if (!wrap) return;
      const group = wrap.querySelector<HTMLElement>('[role="radiogroup"]');
      const activeBtn = group?.querySelector<HTMLElement>(`[data-seg-val="${CSS.escape(value)}"]`);
      if (!group || !activeBtn) return;
      const gRect = group.getBoundingClientRect();
      const bRect = activeBtn.getBoundingClientRect();
      if (bRect.width < 2 || bRect.height < 2) return;
      setPill({
        x: bRect.left - gRect.left,
        y: bRect.top - gRect.top,
        w: bRect.width,
        h: bRect.height,
        animate,
      });
      if (animate) {
        followGlass(group);
      }
    },
    [value],
  );

  useLayoutEffect(() => {
    const shouldAnimate = readyRef.current;
    measure(shouldAnimate);
    readyRef.current = true;
  }, [measure]);

  useEffect(() => {
    const wrap = wrapRef.current;
    const group = wrap?.querySelector<HTMLElement>('[role="radiogroup"]');
    if (!group || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => {
      measure(false);
      followGlass(group);
    });
    ro.observe(group);
    return () => ro.disconnect();
  }, [measure]);

  return (
    <div ref={wrapRef}>
      <SegmentedControl<T>
        aria-label={ariaLabel}
        value={value}
        onValueChange={(next) => {
          if (next !== null) onValueChange(next);
        }}
        className={`relative isolate bg-slate-950/[0.06] p-1.5 ring-1 ring-white/45 shadow-[inset_0_1px_2px_rgba(15,23,42,0.06)] ${className}`}
      >
        {pill && (
          <span
            ref={pillRef}
            aria-hidden="true"
            data-glass-host=""
            style={{
              transform: `translate3d(${pill.x}px, ${pill.y}px, 0)`,
              width: `${pill.w}px`,
              height: `${pill.h}px`,
            }}
            className={`pointer-events-none absolute top-0 left-0 z-10 bg-white/20 ring-1 ring-white/65 ${pillRadiusClass} ${
              pill.animate
                ? "transition-[transform,width,height] duration-300 ease-[cubic-bezier(0.22,1,0.36,1)] motion-reduce:transition-none"
                : ""
            }`}
          >
            <GlassLayer
              material="clear"
              tint={0.38}
              blur={4}
              swell={false}
              pull={false}
              slack={{ x: 640, y: 140 }}
              optics={TAB_PILL_OPTICS}
            />
          </span>
        )}
        {options.map((opt, idx) => {
          const selected = opt.value === value;
          const extra = getItemExtraClass?.(idx, options.length) ?? "";
          return (
            <SegmentedControlItem
              key={opt.value}
              value={opt.value}
              data-seg-val={opt.value}
              className={`relative z-20 inline-flex cursor-pointer items-center justify-center font-semibold whitespace-nowrap select-none outline-none transition-colors duration-200 focus-visible:ring-2 focus-visible:ring-[#0a6cff] ${itemClassName} ${extra} ${
                selected ? "text-slate-950" : "text-slate-700 hover:text-slate-950"
              }`}
            >
              <span data-glass-skip="" className="relative z-20">
                {opt.label}
              </span>
            </SegmentedControlItem>
          );
        })}
      </SegmentedControl>
    </div>
  );
}

/**
 * Pure DOM backdrop in Prism's BrandMark spectrum + an optical ruled hairline grid.
 * Because Liquid Glass captures real DOM elements (linear/radial backgrounds, shapes, lines)
 * rather than ::before/::after or CSS shadows, placing real colour fields and ruled hairlines
 * behind GlassCard / GlassAccordion / GlassDialog lets their rims bend real lines and hues.
 */
function PrismOpticalStage() {
  return (
    <div
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 -z-10 overflow-hidden bg-[#dfe8f8]"
      style={{
        backgroundImage:
          "radial-gradient(960px 640px at 14% 10%, rgba(37, 99, 235, 0.28), transparent 64%), radial-gradient(880px 600px at 86% 18%, rgba(56, 189, 248, 0.28), transparent 60%), radial-gradient(860px 620px at 82% 88%, rgba(245, 158, 11, 0.30), transparent 60%), radial-gradient(780px 580px at 18% 82%, rgba(99, 102, 241, 0.24), transparent 62%)",
      }}
    >
      <span
        className="absolute top-[3%] left-[max(0px,calc(50%-430px))] size-[420px] rounded-full opacity-75"
        style={{ background: "radial-gradient(circle, rgba(37, 99, 235, 0.42), transparent 68%)" }}
      />
      <span
        className="absolute top-[18%] right-[max(0px,calc(50%-440px))] size-[400px] rounded-full opacity-75"
        style={{ background: "radial-gradient(circle, rgba(14, 165, 233, 0.38), transparent 68%)" }}
      />
      <span
        className="absolute top-[48%] left-[max(0px,calc(50%-410px))] size-[420px] rounded-full opacity-75"
        style={{ background: "radial-gradient(circle, rgba(79, 112, 229, 0.34), transparent 68%)" }}
      />
      <span
        className="absolute bottom-[4%] right-[max(0px,calc(50%-420px))] size-[440px] rounded-full opacity-80"
        style={{ background: "radial-gradient(circle, rgba(245, 158, 11, 0.38), transparent 68%)" }}
      />
      <div
        className="absolute top-1/2 left-1/2 grid -translate-x-1/2 -translate-y-1/2"
        style={{ gridTemplateColumns: `repeat(${GRID_COLS}, 44px)` }}
      >
        {Array.from({ length: GRID_COLS * GRID_ROWS }, (_, idx) => {
          const col = idx % GRID_COLS;
          const row = Math.floor(idx / GRID_COLS);
          return (
            <span key={idx} className="relative size-11" style={{ opacity: gridFade(col, row) }}>
              <span className="absolute inset-x-0 top-0 h-px bg-slate-900/[0.065]" />
              <span className="absolute inset-y-0 left-0 w-px bg-slate-900/[0.065]" />
            </span>
          );
        })}
      </div>
    </div>
  );
}

export function MemberPortal() {
  const [data, setData] = useState<MeResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [errorBanner, setErrorBanner] = useState<string>(() => {
    try {
      const code = new URLSearchParams(window.location.search).get("error") || "";
      return code ? ERROR_MESSAGES[code] || `登录失败（${code}），请重试` : "";
    } catch {
      return "";
    }
  });

  const [clientKey, setClientKey] = useState<SubClientKey>(() => {
    try {
      const saved = localStorage.getItem(CLIENT_STORAGE_KEY) as SubClientKey | null;
      if (saved && SUB_CLIENTS.some((c) => c.key === saved)) return saved;
    } catch {
      // ignore
    }
    return "clash";
  });

  const [noRules, setNoRules] = useState<boolean>(() => {
    try {
      return localStorage.getItem(NORULES_STORAGE_KEY) === "1";
    } catch {
      return false;
    }
  });

  const [urlRevealed, setUrlRevealed] = useState(false);
  const [avatarBroken, setAvatarBroken] = useState(false);
  const [qrOpen, setQrOpen] = useState(false);
  const [qrMode, setQrMode] = useState<"sub" | "import">("import");
  const [rotateConfirmOpen, setRotateConfirmOpen] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const [syncNoticeDismissed, setSyncNoticeDismissed] = useState(false);
  const [openFaqId, setOpenFaqId] = useState<string | null>(null);
  const guideWrapRef = useRef<HTMLDivElement | null>(null);
  const lastSilentRefreshAtRef = useRef<number>(0);

  const toggleFaq = (id: string) => {
    setOpenFaqId((prev) => (prev === id ? null : id));
    if (guideWrapRef.current) {
      followGlass(guideWrapRef.current);
    }
  };

  useEffect(() => {
    setGlassTempo("quick");
  }, []);

  const loadMe = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.fetchMe();
      setData(res);
      lastSilentRefreshAtRef.current = Date.now();
      setAvatarBroken(false);
      document.title = `${res.siteTitle || "Prism"} · 我的订阅`;
    } catch (err) {
      setErrorBanner(err instanceof Error ? err.message : "加载失败，请刷新重试");
    } finally {
      setLoading(false);
    }
  }, []);

  const refreshMeSilent = useCallback(async () => {
    const now = Date.now();
    if (now - lastSilentRefreshAtRef.current < 5000) return;
    lastSilentRefreshAtRef.current = now;
    try {
      const fresh = await api.fetchMe();
      setData((prev) => ({
        ...fresh,
        syncNotice: prev?.syncNotice ?? fresh.syncNotice,
      }));
      if (fresh.siteTitle) {
        document.title = `${fresh.siteTitle} · 我的订阅`;
      }
    } catch {
      // ignore transient focus refresh error
    }
  }, []);

  useEffect(() => {
    void loadMe();
    try {
      if (window.location.search.includes("error=")) {
        window.history.replaceState({}, "", "/me");
      }
    } catch {
      // ignore
    }
  }, [loadMe]);

  useEffect(() => {
    if (!data?.authenticated) return;
    const onFocus = () => {
      void refreshMeSilent();
    };
    const onVisibility = () => {
      if (document.visibilityState === "visible") {
        void refreshMeSilent();
      }
    };
    window.addEventListener("focus", onFocus);
    document.addEventListener("visibilitychange", onVisibility);
    const pollTimer = window.setInterval(() => {
      if (document.visibilityState === "visible") {
        void refreshMeSilent();
      }
    }, 30_000);
    return () => {
      window.removeEventListener("focus", onFocus);
      document.removeEventListener("visibilitychange", onVisibility);
      window.clearInterval(pollTimer);
    };
  }, [data?.authenticated, refreshMeSilent]);

  const selectClient = (key: SubClientKey) => {
    setClientKey(key);
    try {
      localStorage.setItem(CLIENT_STORAGE_KEY, key);
    } catch {
      // ignore
    }
  };

  const handleSetNoRules = (next: boolean) => {
    setNoRules(next);
    try {
      localStorage.setItem(NORULES_STORAGE_KEY, next ? "1" : "0");
    } catch {
      // ignore
    }
  };

  const activeClient = useMemo(
    () => SUB_CLIENTS.find((c) => c.key === clientKey) ?? SUB_CLIENTS[0],
    [clientKey],
  );

  const subUrl = useMemo(() => {
    if (!data?.authenticated || !data.member?.subToken || !data.subWorkerUrl) return "";
    return buildSubUrl(data.subWorkerUrl, data.member.subToken, activeClient, { noRules });
  }, [data, activeClient, noRules]);

  const importUrl = useMemo(() => {
    if (!subUrl || !activeClient.importUrl || !data?.member) return "";
    return activeClient.importUrl(subUrl, `${data.siteTitle || "公司网络"} - ${data.member.name}`);
  }, [subUrl, activeClient, data]);

  const effectiveQrMode = qrMode === "import" && importUrl ? "import" : "sub";
  const qrContent = effectiveQrMode === "import" ? importUrl : subUrl;

  const qrSvg = useMemo(() => {
    if (!qrOpen || !qrContent) return null;
    try {
      return encodeQrSvgPath(qrContent);
    } catch {
      return null;
    }
  }, [qrOpen, qrContent]);

  const displayedUrl = useMemo(() => {
    if (!subUrl) return "";
    return urlRevealed ? subUrl : maskSubUrl(subUrl);
  }, [subUrl, urlRevealed]);

  const rotatedAtLabel = useMemo(
    () => formatRotatedAt(data?.member?.subTokenRotatedAt),
    [data?.member?.subTokenRotatedAt],
  );

  const isZeroRulesActive = noRules && activeClient.key !== "share";

  const handleCopyAction = async () => {
    if (!subUrl) {
      throw new Error("订阅地址尚未就绪");
    }
    const ok = await copyTextToClipboard(subUrl);
    if (!ok) {
      toast.error("复制失败", { description: "请先显示完整地址后再手动复制" });
      throw new Error("复制失败，请手动复制上方链接");
    }
  };

  const handleRotate = async () => {
    try {
      const res = await api.rotateMyToken();
      let synced = false;
      try {
        const fresh = await api.fetchMe();
        setData({
          ...fresh,
          syncNotice: res.syncNotice ?? fresh.syncNotice,
        });
        lastSilentRefreshAtRef.current = Date.now();
        synced = true;
      } catch {
        // fallback to optimistic token merge if fetchMe fails transiently
      }
      if (!synced) {
        setData((prev) =>
          prev && prev.member
            ? {
                ...prev,
                syncNotice: res.syncNotice,
                member: {
                  ...prev.member,
                  subToken: res.subToken,
                  subTokenHint: res.subTokenHint,
                  subTokenRotatedAt: res.subTokenRotatedAt,
                },
              }
            : prev,
        );
      }
      setSyncNoticeDismissed(false);
      setUrlRevealed(false);
      toast.success("新订阅链接已生成", {
        description: "旧订阅地址已立即作废，请在客户端重新导入",
      });
    } catch (err) {
      toast.error("重置失败", {
        description: err instanceof Error ? err.message : "请稍后重试",
      });
    }
  };

  const handleLogout = async () => {
    setLoggingOut(true);
    try {
      await api.logoutMe();
      setData((prev) => (prev ? { ...prev, authenticated: false, member: undefined, role: undefined } : prev));
    } catch (err) {
      toast.error("退出登录失败", {
        description: err instanceof Error ? err.message : "请稍后重试",
      });
    } finally {
      setLoggingOut(false);
    }
  };

  return (
    <div className="h-dvh w-full overflow-x-hidden overflow-y-auto overscroll-y-contain text-[#111827]">
      <div className="relative isolate min-h-full w-full px-4 py-7 sm:px-6 sm:py-11">
        <PrismOpticalStage />
        <GlassToaster side="top" align="end" title="通知" labels={{ less: "收起", clear: "清空" }} />

      {loading ? (
        <div className="flex min-h-[70vh] items-center justify-center">
          <GlassCard
            role="status"
            aria-label="加载中"
            tint={0.44}
            blur={16}
            optics={PASS_CARD_OPTICS}
            className="inline-flex items-center gap-3.5 rounded-full px-6 py-3.5 text-[13.5px] font-medium text-slate-800"
          >
            <BrandMark size={26} />
            <RefreshCw className="h-4 w-4 animate-spin text-[#0058c4]" aria-hidden="true" />
            <span>正在验证企业身份…</span>
          </GlassCard>
        </div>
      ) : !data?.authenticated || !data.member ? (
        /* ---------- Unauthenticated Lark Login View ---------- */
        <div className="flex min-h-[calc(100dvh-5.5rem)] items-center justify-center">
          <GlassCard
            role="main"
            tint={0.42}
            blur={16}
            optics={HERO_CARD_OPTICS}
            className="relative w-full max-w-[432px] rounded-[30px] p-7 sm:p-8"
          >
            <GlassBadge tint={0.45} className="absolute -top-2.5 right-6 bg-[#2e55ac] text-white" dotColor="#dbeafe">
              Lark
            </GlassBadge>

            <div className="flex flex-col items-center text-center">
              <BrandMark size={52} />
              <h1 className="mt-4 text-[22px] font-semibold tracking-[-0.025em] text-slate-900">
                {data?.siteTitle || "Prism"} · 我的订阅
              </h1>
              <p className="mt-1.5 text-[13.5px] leading-relaxed text-slate-700">
                使用公司 Lark 企业账号登录，自助领取个人专属代理订阅并一键导入客户端
              </p>
            </div>

            {errorBanner && (
              <div
                role="alert"
                className="mt-5 flex items-start gap-2.5 rounded-2xl border border-rose-600/20 bg-rose-50/90 px-3.5 py-2.5 text-[12.5px] leading-relaxed font-medium text-rose-800"
              >
                <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-rose-600" aria-hidden="true" />
                <span>{errorBanner}</span>
              </div>
            )}

            <div className="mt-6">
              {data?.larkEnabled ? (
                <GlassButton
                  asChild
                  material="clear"
                  tint={0.44}
                  size="lg"
                  className="w-full text-slate-900"
                  icon={<Shield className="text-[#2e55ac]" />}
                  iconPosition="start"
                >
                  <a href="/api/auth/lark/login">使用 Lark 企业账号登录</a>
                </GlassButton>
              ) : (
                <div className="rounded-2xl border border-amber-500/25 bg-amber-50/90 px-4 py-3 text-center text-[12.5px] leading-relaxed text-amber-900">
                  管理员尚未完成 Lark 应用配置，暂时无法自助登录，请联系管理员获取订阅链接。
                </div>
              )}
            </div>

            <div className="mt-6 flex items-center justify-between border-t border-white/50 pt-4 text-[12px] text-slate-700">
              <span>仅限本公司内部成员使用</span>
              <a href="/" className="font-medium text-[#0052b8] underline-offset-4 transition hover:underline">
                管理员入口 →
              </a>
            </div>
          </GlassCard>
        </div>
      ) : (
        /* ---------- Authenticated Employee Self-Service Workbench ---------- */
        <main className="mx-auto flex w-full max-w-[700px] flex-col gap-4 pb-10">
          {/* 1. Member Pass Identity Header (GlassCard over Optical Stage) */}
          <GlassCard
            role="group"
            aria-label="成员通行证"
            tint={0.4}
            blur={16}
            optics={PASS_CARD_OPTICS}
            className="relative rounded-[28px] p-5 sm:px-6"
          >
            <div className="flex flex-wrap items-center justify-between gap-4">
              <div className="flex min-w-0 flex-1 items-center gap-3.5">
                {data.member.avatarUrl && !avatarBroken ? (
                  <img
                    src={data.member.avatarUrl}
                    alt={data.member.name}
                    referrerPolicy="no-referrer"
                    onError={() => setAvatarBroken(true)}
                    className="h-12 w-12 shrink-0 rounded-full object-cover ring-2 ring-white/90"
                  />
                ) : (
                  <div className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-[#0058c4]/14 text-[17px] font-semibold text-[#004499] ring-1 ring-white/70">
                    {data.member.name.slice(0, 1).toUpperCase()}
                  </div>
                )}

                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <h1 className="truncate text-[18px] font-semibold tracking-[-0.025em] text-slate-900">
                      {data.member.name}
                    </h1>
                    <span className="inline-flex items-center rounded-full bg-[#0058c4]/12 px-2.5 py-0.5 text-[11.5px] font-semibold text-[#004499] ring-1 ring-white/55">
                      {data.role?.name || data.member.roleId}
                    </span>
                  </div>
                  <p className="mt-0.5 truncate text-[12.5px] text-slate-700">
                    {data.member.email || "Lark 企业认证成员"}
                    {data.role?.description ? ` · ${data.role.description}` : ""}
                  </p>
                </div>
              </div>

              <GlassButton
                size="sm"
                material="clear"
                tint={0.48}
                className="text-slate-800"
                icon={<LogOut />}
                iconPosition="start"
                disabled={loggingOut}
                onClick={handleLogout}
              >
                {loggingOut ? "退出中" : "退出"}
              </GlassButton>
            </div>

            {(data.member.hasProxyPassStd || data.role?.hasRestricted || data.member.subTokenHint || rotatedAtLabel) && (
              <div className="mt-3.5 flex flex-wrap items-center gap-2 border-t border-white/45 pt-3 text-[11.5px] text-slate-800">
                {data.member.hasProxyPassStd && (
                  <span className="inline-flex items-center gap-1 rounded-full bg-emerald-600/12 px-2.5 py-0.5 font-medium text-emerald-900 ring-1 ring-white/55">
                    独立直出凭据
                  </span>
                )}
                {data.role?.hasRestricted && (
                  <span className="inline-flex items-center gap-1 rounded-full bg-amber-500/18 px-2.5 py-0.5 font-medium text-amber-950 ring-1 ring-white/55">
                    <Sparkles className="h-3 w-3" aria-hidden="true" />
                    含 AI 专属节点
                  </span>
                )}
                {data.member.subTokenHint && (
                  <span className="rounded-full bg-white/42 px-2.5 py-0.5 font-mono-num font-medium text-slate-800 ring-1 ring-white/55">
                    密钥 {data.member.subTokenHint}
                  </span>
                )}
                {rotatedAtLabel && (
                  <span className="rounded-full bg-white/42 px-2.5 py-0.5 font-mono-num text-slate-700 ring-1 ring-white/55">
                    上次重置 {rotatedAtLabel}
                  </span>
                )}
              </div>
            )}

            {data.member.traffic && (() => {
              const tr = data.member.traffic;
              const isUnlimited = tr.effectiveQuotaGb <= 0 || tr.quotaBytes <= 0;
              const pct = isUnlimited ? 0 : tr.usagePct;
              const clampedPct = Math.min(100, Math.max(0, pct));
              const upTotal = tr.stdUp + tr.resUp;
              const downTotal = tr.stdDown + tr.resDown;
              const resTotal = tr.resUp + tr.resDown;
              const quotaLabel = isUnlimited
                ? "不限配额"
                : `${Number.isInteger(tr.effectiveQuotaGb) ? tr.effectiveQuotaGb : tr.effectiveQuotaGb.toFixed(1)} GB`;
              const overBytes = !isUnlimited && tr.usedBytes > tr.quotaBytes ? tr.usedBytes - tr.quotaBytes : 0;
              const fillGrad = tr.exceeded
                ? "from-rose-500 to-red-600"
                : pct >= 80
                  ? "from-amber-400 to-orange-500"
                  : "from-[#2563eb] to-[#0ea5e9]";
              return (
                <div className="mt-3.5 border-t border-white/45 pt-3.5">
                  <div className="flex flex-wrap items-baseline justify-between gap-2">
                    <div className="flex flex-wrap items-center gap-2 text-[12.5px]">
                      <Gauge className="h-3.5 w-3.5 text-[#0058c4]" aria-hidden="true" />
                      <span className="font-semibold text-slate-900">本月自建流量</span>
                      <span className="text-[11.5px] text-slate-600">每月 1 日重置</span>
                      {resTotal > 0 && (
                        <span className="inline-flex items-center rounded-full bg-amber-500/16 px-2 py-0.5 font-mono-num text-[11px] font-medium text-amber-950 ring-1 ring-white/50">
                          家宽 {formatBytes(resTotal)}
                        </span>
                      )}
                    </div>

                    <div className="flex items-baseline gap-1.5 font-mono-num">
                      <span
                        className={`text-[15px] font-semibold tracking-[-0.02em] ${
                          tr.exceeded ? "text-rose-700" : "text-slate-950"
                        }`}
                      >
                        {formatBytes(tr.usedBytes)}
                      </span>
                      <span className="text-[12px] text-slate-600">/ {quotaLabel}</span>
                      {tr.enforced ? (
                        <span className="ml-1 inline-flex items-center rounded-full bg-rose-600/15 px-2 py-0.5 text-[11px] font-semibold text-rose-800 ring-1 ring-rose-500/25">
                          已超额暂停
                        </span>
                      ) : tr.exceeded ? (
                        <span className="ml-1 inline-flex items-center rounded-full bg-rose-600/14 px-2 py-0.5 text-[11px] font-semibold text-rose-800 ring-1 ring-rose-500/20">
                          已超额
                        </span>
                      ) : !isUnlimited && pct >= 80 ? (
                        <span className="ml-1 inline-flex items-center rounded-full bg-amber-500/18 px-2 py-0.5 text-[11px] font-semibold text-amber-950 ring-1 ring-white/55">
                          已用 {pct.toFixed(0)}%
                        </span>
                      ) : !isUnlimited ? (
                        <span className="ml-1 rounded-full bg-white/38 px-2 py-0.5 text-[11px] font-medium text-slate-700 ring-1 ring-white/55">
                          {pct >= 10 ? `${pct.toFixed(0)}%` : `${pct.toFixed(1)}%`}
                        </span>
                      ) : null}
                    </div>
                  </div>

                  {!isUnlimited && (
                    <div
                      role="progressbar"
                      aria-label="本月自建流量使用进度"
                      aria-valuenow={Math.round(clampedPct)}
                      aria-valuemin={0}
                      aria-valuemax={100}
                      className="mt-2.5 h-2 w-full overflow-hidden rounded-full bg-slate-950/[0.08] ring-1 ring-white/55 shadow-[inset_0_1px_2px_rgba(15,23,42,0.08)]"
                    >
                      <div
                        className={`h-full rounded-full bg-gradient-to-r transition-[width] duration-500 ease-out ${fillGrad}`}
                        style={{ width: `${clampedPct}%` }}
                      />
                    </div>
                  )}

                  <div className="mt-2 flex flex-wrap items-center justify-between gap-2 text-[11.5px] text-slate-700">
                    <span>
                      {isUnlimited
                        ? "当前账号不限月流量"
                        : tr.exceeded
                          ? `已超出配额 ${formatBytes(overBytes)}`
                          : `剩余 ${formatBytes(Math.max(0, tr.remainingBytes))}`}
                      <span className="text-slate-500"> · 不含印度与公司内网</span>
                    </span>
                    <span className="font-mono-num text-slate-600">
                      ↑ {formatBytes(upTotal)} · ↓ {formatBytes(downTotal)}
                    </span>
                  </div>

                  {tr.exceeded && (
                    <div
                      role="alert"
                      className="mt-2.5 flex items-start gap-2 rounded-2xl bg-rose-500/12 px-3 py-2 text-[12px] leading-relaxed text-rose-900 ring-1 ring-rose-500/20"
                    >
                      <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-rose-600" aria-hidden="true" />
                      <span>
                        {tr.enforced
                          ? "本月自建流量已超额，自建节点已自动暂停；下月 1 日 00:00 自动恢复，如需临时提额请联系管理员。"
                          : "本月自建流量已超出配额（当前仅提醒不断网），请合理安排使用或联系管理员调整配额。"}
                      </span>
                    </div>
                  )}
                </div>
              );
            })()}
          </GlassCard>

          {/* 2. 60-Second Edge Propagation Notice after Creation or Rotation */}
          {data.syncNotice && !syncNoticeDismissed && (
            <GlassCard
              role="status"
              tint={0.42}
              blur={15}
              optics={PASS_CARD_OPTICS}
              className="relative flex items-start justify-between gap-3 rounded-[22px] px-4 py-3.5 text-[12.5px] leading-relaxed text-[#003a8c]"
            >
              <div className="flex items-start gap-2.5">
                <RefreshCw className="mt-0.5 h-4 w-4 shrink-0 animate-spin text-[#0058c4]" aria-hidden="true" />
                <span>
                  你的订阅链接刚刚开通或重置，全球边缘节点正在同步（约需 30～60 秒）。如果客户端首次导入提示失败，请稍等半分钟再重试一次。
                </span>
              </div>
              <button
                type="button"
                onClick={() => setSyncNoticeDismissed(true)}
                aria-label="关闭同步提示"
                className="shrink-0 rounded-full p-1 text-slate-700 transition hover:bg-white/60 hover:text-slate-900"
              >
                <X className="h-3.5 w-3.5" aria-hidden="true" />
              </button>
            </GlassCard>
          )}

          {/* 3. Main Subscription Workbench (3D Sculpted Liquid GlassCard) */}
          <GlassCard
            role="region"
            aria-labelledby="me-sub-heading"
            tint={0.4}
            blur={16}
            optics={HERO_CARD_OPTICS}
            className="relative rounded-[30px] p-5 sm:p-6"
          >
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div>
                <h2 id="me-sub-heading" className="text-[16px] font-semibold tracking-[-0.02em] text-slate-900">
                  专属订阅链接
                </h2>
                <p className="mt-0.5 text-[12.5px] text-slate-700">
                  先选择你的客户端，再一键导入、复制地址或扫码同步
                </p>
              </div>
              <span
                className={`inline-flex items-center rounded-full px-2.5 py-1 text-[11.5px] font-semibold ring-1 ring-white/60 ${
                  isZeroRulesActive
                    ? "bg-amber-500/18 text-amber-950"
                    : "bg-[#0058c4]/12 text-[#004499]"
                }`}
              >
                {isZeroRulesActive ? "零规则 · 纯节点池" : "公司智能分流"}
              </span>
            </div>

            {/* Responsive 2D Client Selector with ONE persistent sliding WebGL2 Liquid Glass pill (zero white flash) */}
            <LiquidSegmentedTabs<SubClientKey>
              ariaLabel="选择代理客户端"
              value={activeClient.key}
              onValueChange={selectClient}
              options={SUB_CLIENTS.map((c) => ({ value: c.key, label: c.label }))}
              className="mt-4 grid w-full grid-cols-2 gap-1 rounded-2xl sm:grid-cols-5 sm:rounded-full"
              itemClassName="h-10 rounded-xl px-3 text-[13px] sm:rounded-full"
              pillRadiusClass="rounded-xl sm:rounded-full"
              getItemExtraClass={(idx, total) => (idx === total - 1 ? "col-span-2 sm:col-span-1" : "")}
            />

            <p className="mt-2.5 text-[12px] leading-relaxed text-slate-700">{activeClient.hint}</p>

            {/* Zero-Rules Switch (Liquid Glass WebGL2 Switch) */}
            {activeClient.key !== "share" && (
              <div className="mt-3.5 rounded-2xl bg-white/22 px-4 py-3 ring-1 ring-white/52 shadow-[inset_0_1px_0_rgba(255,255,255,0.68)] [&>div]:flex [&>div]:w-full [&>div]:items-center [&>div]:justify-between [&>div]:gap-4 [&_label]:min-w-0 [&_label]:flex-1">
                <Switch
                  checked={noRules}
                  onChange={handleSetNoRules}
                  label="仅下发节点（零规则 · 自定义配置）"
                  description={
                    noRules
                      ? "已切换为纯净节点池（完整下发当前套餐全部节点，仅剥离预设分流规则与策略组），可自行编写覆写规则或填入 Surge policy-path / Clash proxy-providers"
                      : "默认包含公司分流规则（内网直达、国内直连、办公与 AI 自动分流），推荐绝大多数同事保持关闭"
                  }
                  labelSide="left"
                  size="md"
                  color="#0a6cff"
                  theme="light"
                />
              </div>
            )}

            {/* Subscription URL Well + Primary 48px Glass Action Row */}
            {subUrl ? (
              <>
                <div className="mt-4 flex items-center justify-between gap-2 rounded-2xl bg-white/22 px-4 py-3 ring-1 ring-white/52 shadow-[inset_0_1px_0_rgba(255,255,255,0.68)]">
                  <div
                    className={`min-w-0 flex-1 break-all font-mono text-[12.5px] leading-relaxed text-slate-900 ${
                      urlRevealed ? "select-all" : "select-none"
                    }`}
                  >
                    {displayedUrl}
                  </div>
                  <button
                    type="button"
                    onClick={() => setUrlRevealed((prev) => !prev)}
                    aria-label={urlRevealed ? "隐藏完整订阅密钥" : "显示完整订阅地址"}
                    aria-pressed={urlRevealed}
                    className="inline-flex h-8 shrink-0 cursor-pointer items-center gap-1 rounded-xl bg-white/38 px-2.5 text-[11.5px] font-medium text-slate-800 ring-1 ring-white/70 shadow-[inset_0_1px_0_rgba(255,255,255,0.88)] transition hover:bg-white/58 hover:text-slate-950"
                  >
                    {urlRevealed ? (
                      <>
                        <EyeOff className="h-3.5 w-3.5" aria-hidden="true" />
                        <span>隐藏</span>
                      </>
                    ) : (
                      <>
                        <Eye className="h-3.5 w-3.5" aria-hidden="true" />
                        <span>显示</span>
                      </>
                    )}
                  </button>
                </div>

                {/* Single 48px control row with >= 8px gaps (gap-3 = 12px) */}
                <div className="mt-4 flex flex-wrap items-center gap-3">
                  <GlassActionButton
                    size="lg"
                    material="tinted"
                    className="bg-[#0a6cff] text-white"
                    icon={<Copy />}
                    pendingLabel="正在复制"
                    successLabel="已复制地址"
                    errorLabel="复制失败，点击重试"
                    resetAfter={2400}
                    resetKey={`${activeClient.key}-${noRules}`}
                    onAction={handleCopyAction}
                  >
                    复制订阅地址
                  </GlassActionButton>

                  {importUrl && (
                    <GlassButton
                      asChild
                      size="lg"
                      material="clear"
                      tint={0.48}
                      className="text-slate-900"
                      icon={<Download />}
                      iconPosition="start"
                    >
                      <a href={importUrl}>一键导入 {activeClient.label}</a>
                    </GlassButton>
                  )}

                  <GlassButton
                    size="lg"
                    material="clear"
                    tint={0.48}
                    className="text-slate-900"
                    icon={<QrCode />}
                    iconPosition="start"
                    onClick={() => {
                      setQrMode(importUrl ? "import" : "sub");
                      setQrOpen(true);
                    }}
                  >
                    二维码
                  </GlassButton>
                </div>
              </>
            ) : (
              <div className="mt-4 rounded-2xl border border-amber-500/25 bg-amber-50/90 px-4 py-3 text-[12.5px] text-amber-900">
                管理员尚未配置订阅服务地址（SUB_WORKER_URL），请联系管理员检查配置。
              </div>
            )}

            {/* Security & Reset Strip */}
            <div className="mt-5 flex flex-wrap items-center justify-between gap-3 border-t border-slate-900/[0.08] pt-4">
              <p className="text-[12px] text-slate-700">
                请勿将此链接转发他人或贴入公开文档；若怀疑泄露可随时重置。
              </p>
              <GlassButton
                size="sm"
                material="tinted"
                className="border border-rose-600/20 bg-rose-50/90 text-rose-700"
                icon={<KeyRound />}
                iconPosition="start"
                onClick={() => setRotateConfirmOpen(true)}
              >
                重置订阅链接
              </GlassButton>
            </div>
          </GlassCard>

          {/* 4. Satin-style Collapse inside ONE unified 3D Liquid GlassCard (no colliding tile seams or dividers) */}
          <section aria-labelledby="me-guide-heading" className="pt-2">
            <h2
              id="me-guide-heading"
              className="mb-2.5 px-1 text-[14.5px] font-semibold tracking-[-0.015em] text-slate-900"
            >
              接入步骤与分流说明
            </h2>

            <div ref={guideWrapRef}>
              <GlassCard
                tint={0.42}
                blur={16}
                optics={PASS_CARD_OPTICS}
                className="rounded-[26px] p-2"
              >
                <div className="space-y-1">
                  {FAQ_ITEMS.map((item) => {
                    const isOpen = openFaqId === item.id;
                    const panelId = `me-faq-panel-${item.id}`;
                    const headingId = `me-faq-head-${item.id}`;
                    return (
                      <div
                        key={item.id}
                        data-open={isOpen ? "true" : "false"}
                        className="satin-acc-item rounded-[18px] transition-colors duration-150"
                      >
                        <button
                          id={headingId}
                          type="button"
                          aria-expanded={isOpen}
                          aria-controls={panelId}
                          onClick={() => toggleFaq(item.id)}
                          className={`flex min-h-[48px] w-full cursor-pointer items-center gap-2.5 rounded-[18px] px-3.5 py-2.5 text-left text-[14px] font-semibold text-slate-900 outline-none transition-colors duration-100 focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-[#0a6cff] ${
                            isOpen ? "bg-white/24" : "hover:bg-white/30"
                          }`}
                        >
                          <ChevronRight
                            aria-hidden="true"
                            className="satin-acc-ic h-4 w-4 shrink-0 text-slate-600"
                          />
                          <span className="min-w-0 flex-1 leading-snug">{item.title}</span>
                        </button>

                        <div
                          id={panelId}
                          role="region"
                          aria-labelledby={headingId}
                          className="satin-acc-bd"
                        >
                          <div>
                            <p className="satin-acc-copy pt-1 pr-4 pb-3.5 pl-[40px] text-[13px] leading-relaxed text-slate-700">
                              {item.content}
                            </p>
                          </div>
                        </div>
                      </div>
                    );
                  })}
                </div>
              </GlassCard>
            </div>
          </section>
        </main>
      )}

      {/* QR Code Dialog (Liquid GlassDialog) */}
      <GlassDialog open={qrOpen} onOpenChange={setQrOpen}>
        <GlassDialogContent className="items-center text-center">
          <GlassDialogTitle>扫码导入 {activeClient.label}</GlassDialogTitle>
          <GlassDialogDescription>
            {effectiveQrMode === "import" && importUrl
              ? `用手机相机或 ${activeClient.label} 扫描下方二维码，直接唤起导入`
              : "扫描获取纯订阅地址，可在客户端手动添加订阅"}
          </GlassDialogDescription>

          {importUrl && (
            <LiquidSegmentedTabs<"import" | "sub">
              ariaLabel="二维码类型"
              value={effectiveQrMode}
              onValueChange={(next) => setQrMode(next)}
              className="mx-auto inline-flex items-center gap-1 rounded-full"
              itemClassName="h-8 rounded-full px-3.5 text-[13px]"
              pillRadiusClass="rounded-full"
              options={[
                { value: "import", label: "一键导入码" },
                { value: "sub", label: "纯订阅链接" },
              ]}
            />
          )}

          <div className="flex justify-center py-1">
            {qrSvg ? (
              <div className="rounded-2xl bg-white p-3.5 shadow-sm ring-1 ring-slate-900/[0.08]">
                <svg
                  xmlns="http://www.w3.org/2000/svg"
                  viewBox={`0 0 ${qrSvg.viewBoxSize} ${qrSvg.viewBoxSize}`}
                  width={216}
                  height={216}
                  shapeRendering="crispEdges"
                  aria-label="订阅二维码图像"
                >
                  <rect width={qrSvg.viewBoxSize} height={qrSvg.viewBoxSize} fill="#ffffff" />
                  <path fill="#000000" d={qrSvg.path} />
                </svg>
              </div>
            ) : (
              <p className="py-10 text-[13px] text-slate-600">无法生成二维码</p>
            )}
          </div>

          <GlassDialogFooter className="w-full">
            <GlassDialogClose>关闭</GlassDialogClose>
            {importUrl && (
              <GlassDialogClose
                variant="solid"
                onClick={() => {
                  window.location.href = importUrl;
                }}
              >
                本机打开
              </GlassDialogClose>
            )}
          </GlassDialogFooter>
        </GlassDialogContent>
      </GlassDialog>

      {/* Token Reset Alert Dialog (Liquid GlassDialog alert) */}
      <GlassDialog alert open={rotateConfirmOpen} onOpenChange={setRotateConfirmOpen}>
        <GlassDialogContent>
          <GlassDialogTitle>重置专属订阅链接？</GlassDialogTitle>
          <GlassDialogDescription>
            重置后原订阅地址将立即作废，电脑和手机上已导入的旧配置无法再拉取更新，需要重新导入新链接（每小时最多重置 3 次）。
          </GlassDialogDescription>
          <GlassDialogFooter>
            <GlassDialogClose>取消</GlassDialogClose>
            <GlassDialogClose variant="solid" className="bg-[#dc2626]! text-white!" action={handleRotate}>
              确认重置
            </GlassDialogClose>
          </GlassDialogFooter>
        </GlassDialogContent>
      </GlassDialog>
      </div>
    </div>
  );
}

export default MemberPortal;
