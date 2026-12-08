import { useCallback, useEffect, useMemo, useState } from "react";
import {
  AlertTriangle,
  Check,
  ChevronDown,
  ChevronUp,
  Copy,
  Download,
  ExternalLink,
  KeyRound,
  LogOut,
  QrCode,
  RefreshCw,
  Shield,
  Sparkles,
  X,
} from "lucide-react";
import type { MeResponse } from "../../shared/types";
import * as api from "../lib/api";
import {
  buildSubUrl,
  copyTextToClipboard,
  encodeQrSvgPath,
  SUB_CLIENTS,
  type SubClientKey,
} from "../lib/qr";
import { AccessibleModal } from "./AccessibleModal";
import { BrandMark } from "./BrandMark";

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
  const [actionMsg, setActionMsg] = useState<{ text: string; tone: "ok" | "err" } | null>(null);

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

  const [copied, setCopied] = useState(false);
  const [qrOpen, setQrOpen] = useState(false);
  const [qrMode, setQrMode] = useState<"sub" | "import">("sub");
  const [rotateConfirmOpen, setRotateConfirmOpen] = useState(false);
  const [rotating, setRotating] = useState(false);
  const [loggingOut, setLoggingOut] = useState(false);
  const [guideOpen, setGuideOpen] = useState(false);
  const [syncNoticeDismissed, setSyncNoticeDismissed] = useState(false);

  const loadMe = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.fetchMe();
      setData(res);
      document.title = `${res.siteTitle || "Prism"} · 我的订阅`;
    } catch (err) {
      setErrorBanner(err instanceof Error ? err.message : "加载失败，请刷新重试");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadMe();
    // Clean ?error=... from address bar after capturing it once
    try {
      if (window.location.search.includes("error=")) {
        window.history.replaceState({}, "", "/me");
      }
    } catch {
      // ignore
    }
  }, [loadMe]);

  const selectClient = (key: SubClientKey) => {
    setClientKey(key);
    try {
      localStorage.setItem(CLIENT_STORAGE_KEY, key);
    } catch {
      // ignore
    }
  };

  const toggleNoRules = () => {
    setNoRules((prev) => {
      const next = !prev;
      try {
        localStorage.setItem(NORULES_STORAGE_KEY, next ? "1" : "0");
      } catch {
        // ignore
      }
      return next;
    });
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

  const qrContent = qrMode === "import" && importUrl ? importUrl : subUrl;
  const qrSvg = useMemo(() => {
    if (!qrOpen || !qrContent) return null;
    try {
      return encodeQrSvgPath(qrContent);
    } catch {
      return null;
    }
  }, [qrOpen, qrContent]);

  const handleCopy = async () => {
    if (!subUrl) return;
    const ok = await copyTextToClipboard(subUrl);
    if (ok) {
      setCopied(true);
      setActionMsg({ text: "订阅地址已复制到剪贴板", tone: "ok" });
      window.setTimeout(() => setCopied(false), 1800);
    } else {
      setActionMsg({ text: "复制失败，请手动选中上方链接复制", tone: "err" });
    }
  };

  const handleRotate = async () => {
    setRotating(true);
    setActionMsg(null);
    try {
      const res = await api.rotateMyToken();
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
      setSyncNoticeDismissed(false);
      setRotateConfirmOpen(false);
      setActionMsg({ text: "订阅链接已重置，旧链接已作废，请重新导入客户端", tone: "ok" });
    } catch (err) {
      setActionMsg({ text: err instanceof Error ? err.message : "重置失败，请稍后重试", tone: "err" });
      setRotateConfirmOpen(false);
    } finally {
      setRotating(false);
    }
  };

  const handleLogout = async () => {
    setLoggingOut(true);
    try {
      await api.logoutMe();
      setData((prev) => (prev ? { ...prev, authenticated: false, member: undefined, role: undefined } : prev));
      setActionMsg(null);
    } catch (err) {
      setActionMsg({ text: err instanceof Error ? err.message : "退出失败", tone: "err" });
    } finally {
      setLoggingOut(false);
    }
  };

  return (
    <div
      className="relative min-h-dvh w-full overflow-x-hidden px-4 py-8 text-[#111827] sm:px-6 sm:py-12"
      style={{
        background:
          "radial-gradient(960px 620px at 14% 8%, rgba(160, 206, 255, 0.45), transparent 65%), radial-gradient(820px 580px at 88% 16%, rgba(186, 230, 253, 0.42), transparent 62%), radial-gradient(760px 640px at 50% 96%, rgba(219, 234, 254, 0.55), transparent 65%), #eef3fb",
      }}
    >
      <div className="mx-auto w-full max-w-[680px]">
        {loading ? (
          <div className="flex min-h-[60vh] items-center justify-center">
            <div className="liquid-glass inline-flex items-center gap-3 rounded-full px-5 py-3 text-[13px] font-medium text-[#3d4350]">
              <RefreshCw className="h-4 w-4 animate-spin text-[#0058c4]" aria-hidden="true" />
              <span>正在检查登录状态…</span>
            </div>
          </div>
        ) : !data?.authenticated || !data.member ? (
          /* ---------- Unauthenticated Lark Login Card ---------- */
          <div className="mx-auto mt-10 max-w-[420px]">
            <main className="liquid-glass rounded-[22px] p-7 sm:p-8">
              <div className="flex flex-col items-center text-center">
                <BrandMark size={54} />
                <h1 className="mt-4 text-[21px] font-semibold tracking-[-0.025em] text-[#111827]">
                  {data?.siteTitle || "Prism"} · 我的订阅
                </h1>
                <p className="mt-1.5 text-[13px] leading-relaxed text-[#3f4859]">
                  使用公司 Lark 企业账号登录，自助领取个人专属代理订阅并一键导入客户端
                </p>
              </div>

              {errorBanner && (
                <div
                  role="alert"
                  className="mt-5 flex items-start gap-2.5 rounded-[12px] bg-[#dc2626]/10 px-3.5 py-2.5 text-[12.5px] leading-relaxed font-medium text-[#b91c1c]"
                >
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" aria-hidden="true" />
                  <span>{errorBanner}</span>
                </div>
              )}

              <div className="mt-6">
                {data?.larkEnabled ? (
                  <a
                    href="/api/auth/lark/login"
                    className="liquid-btn-primary inline-flex min-h-[46px] w-full items-center justify-center gap-2 rounded-full px-5 text-[14px] font-medium no-underline"
                  >
                    <Shield className="h-4 w-4" aria-hidden="true" />
                    <span>使用 Lark 企业账号登录</span>
                  </a>
                ) : (
                  <div className="rounded-[12px] bg-[#FF9500]/12 px-4 py-3 text-center text-[12.5px] leading-relaxed text-[#7a3600]">
                    管理员尚未完成 Lark 应用配置，暂时无法自助登录，请联系管理员获取订阅链接。
                  </div>
                )}
              </div>

              <div className="mt-6 flex items-center justify-between border-t border-[#0f172a]/[0.07] pt-4 text-[12px] text-[#414d61]">
                <span>仅限本公司内部成员使用</span>
                <a href="/" className="font-medium text-[#0058c4] transition hover:underline">
                  管理员入口 →
                </a>
              </div>
            </main>
          </div>
        ) : (
          /* ---------- Authenticated Employee Self-Service View ---------- */
          <div className="space-y-4">
            {/* Header identity card */}
            <header className="liquid-glass flex flex-wrap items-center justify-between gap-3 rounded-[20px] px-5 py-4">
              <div className="flex min-w-0 items-center gap-3.5">
                {data.member.avatarUrl ? (
                  <img
                    src={data.member.avatarUrl}
                    alt={data.member.name}
                    referrerPolicy="no-referrer"
                    className="h-11 w-11 shrink-0 rounded-full object-cover ring-2 ring-white/80"
                  />
                ) : (
                  <div className="flex h-11 w-11 shrink-0 items-center justify-center rounded-full bg-[#0058c4]/12 text-[16px] font-semibold text-[#0058c4]">
                    {data.member.name.slice(0, 1).toUpperCase()}
                  </div>
                )}
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <h1 className="truncate text-[17px] font-semibold tracking-[-0.02em] text-[#111827]">
                      {data.member.name}
                    </h1>
                    <span className="inline-flex items-center gap-1 rounded-full bg-[#0058c4]/12 px-2.5 py-0.5 text-[11.5px] font-semibold text-[#0058c4]">
                      {data.role?.name || data.member.roleId}
                    </span>
                    {data.role?.hasRestricted && (
                      <span className="inline-flex items-center gap-1 rounded-full bg-[#FF9500]/16 px-2.5 py-0.5 text-[11px] font-semibold text-[#7a3600]">
                        <Sparkles className="h-3 w-3" aria-hidden="true" />
                        含 AI 专属节点
                      </span>
                    )}
                  </div>
                  <p className="mt-0.5 truncate text-[12.5px] text-[#414d61]">
                    {data.member.email || "Lark 企业认证成员"}
                    {data.role?.description ? ` · ${data.role.description}` : ""}
                  </p>
                </div>
              </div>

              <button
                type="button"
                onClick={handleLogout}
                disabled={loggingOut}
                className="liquid-btn inline-flex h-9 items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium text-[#3d4350] disabled:opacity-50"
              >
                <LogOut className="h-3.5 w-3.5" aria-hidden="true" />
                <span>退出</span>
              </button>
            </header>

            {/* 60-second edge propagation notice after creation or rotation */}
            {data.syncNotice && !syncNoticeDismissed && (
              <div className="liquid-glass flex items-start justify-between gap-3 rounded-[16px] border border-[#0058c4]/20 bg-[#0058c4]/[0.06] px-4 py-3 text-[12.5px] leading-relaxed text-[#004499]">
                <div className="flex items-start gap-2.5">
                  <RefreshCw className="mt-0.5 h-4 w-4 shrink-0 animate-spin" aria-hidden="true" />
                  <span>
                    你的订阅链接刚刚开通或重置，全球边缘节点正在同步（约需 30～60 秒）。如果客户端首次导入提示失败，请稍等半分钟再重试一次。
                  </span>
                </div>
                <button
                  type="button"
                  onClick={() => setSyncNoticeDismissed(true)}
                  aria-label="关闭同步提示"
                  className="shrink-0 rounded-full p-1 transition hover:bg-white/40"
                >
                  <X className="h-3.5 w-3.5" />
                </button>
              </div>
            )}

            {actionMsg && (
              <div
                role="status"
                className={`liquid-glass rounded-[14px] px-4 py-2.5 text-[12.5px] font-medium ${
                  actionMsg.tone === "err" ? "text-[#b91c1c]" : "text-[#0f5226]"
                }`}
              >
                {actionMsg.text}
              </div>
            )}

            {/* Main Subscription Card */}
            <section className="liquid-glass rounded-[20px] p-5 sm:p-6">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div>
                  <h2 className="text-[15.5px] font-semibold tracking-[-0.02em] text-[#111827]">
                    专属订阅链接
                  </h2>
                  <p className="mt-0.5 text-[12.5px] text-[#414d61]">
                    先选择你的代理客户端，再一键导入或扫码使用
                  </p>
                </div>
              </div>

              {/* Client Selector */}
              <div
                role="tablist"
                aria-label="选择代理客户端"
                className="liquid-segment-track mt-4 grid grid-cols-2 gap-1 rounded-[14px] p-1 sm:grid-cols-5"
              >
                {SUB_CLIENTS.map((c) => {
                  const active = c.key === activeClient.key;
                  return (
                    <button
                      key={c.key}
                      type="button"
                      role="tab"
                      aria-selected={active}
                      onClick={() => selectClient(c.key)}
                      className={`min-h-[36px] rounded-[11px] px-3 text-[13px] transition ${
                        active
                          ? "liquid-segment-thumb font-semibold text-[#111827]"
                          : "font-medium text-[#3d4350] hover:text-[#111827]"
                      }`}
                    >
                      {c.label}
                    </button>
                  );
                })}
              </div>

              <p className="mt-2.5 text-[12px] leading-relaxed text-[#414d61]">{activeClient.hint}</p>

              {activeClient.key !== "share" && (
                <div className="mt-3 flex items-center justify-between gap-3 rounded-[14px] bg-[#0f172a]/[0.035] px-3.5 py-2.5 ring-1 ring-[#0f172a]/[0.06]">
                  <div className="min-w-0">
                    <div className="text-[12.5px] font-semibold text-[#111827]">
                      仅下发节点（零规则 · 自定义配置）
                    </div>
                    <p className="mt-0.5 text-[11.5px] leading-relaxed text-[#414d61]">
                      {noRules
                        ? "已切换为纯净节点池（剔除预设策略组与受限家宽节点），可直接导入自行写覆写，或填入 Clash proxy-providers / Surge policy-path"
                        : "默认包含公司分流规则（内网直达、国内直连、办公与 AI 自动分流），推荐绝大多数同事保持关闭"}
                    </p>
                  </div>
                  <button
                    type="button"
                    role="switch"
                    aria-checked={noRules}
                    aria-label="仅下发节点（零规则 · 自定义配置）"
                    onClick={toggleNoRules}
                    className={`relative inline-flex h-6 w-11 shrink-0 cursor-pointer items-center rounded-full transition-colors ${
                      noRules ? "bg-[#0058c4]" : "bg-[#0f172a]/20"
                    }`}
                  >
                    <span
                      className={`inline-block h-5 w-5 transform rounded-full bg-white shadow-sm transition-transform ${
                        noRules ? "translate-x-5" : "translate-x-0.5"
                      }`}
                    />
                  </button>
                </div>
              )}

              {/* URL Display + Actions */}
              {subUrl ? (
                <>
                  <div className="mt-4 rounded-[14px] bg-[#0f172a]/[0.04] px-3.5 py-3 ring-1 ring-[#0f172a]/[0.06]">
                    <div className="select-all break-all font-mono text-[12.5px] leading-relaxed text-[#111827]">
                      {subUrl}
                    </div>
                  </div>

                  <div className="mt-4 flex flex-wrap items-center gap-2.5">
                    <button
                      type="button"
                      onClick={handleCopy}
                      className="liquid-btn-primary inline-flex min-h-[42px] items-center gap-1.5 rounded-full px-5 text-[13.5px] font-medium"
                    >
                      {copied ? <Check className="h-4 w-4" /> : <Copy className="h-4 w-4" />}
                      <span>{copied ? "已复制" : "复制订阅地址"}</span>
                    </button>

                    {importUrl && (
                      <a
                        href={importUrl}
                        className="liquid-btn inline-flex min-h-[42px] items-center gap-1.5 rounded-full px-4 text-[13.5px] font-medium text-[#0058c4] no-underline"
                      >
                        <Download className="h-4 w-4" aria-hidden="true" />
                        <span>一键导入 {activeClient.label}</span>
                      </a>
                    )}

                    <button
                      type="button"
                      onClick={() => {
                        setQrMode("sub");
                        setQrOpen(true);
                      }}
                      className="liquid-btn inline-flex min-h-[42px] items-center gap-1.5 rounded-full px-4 text-[13.5px] font-medium"
                    >
                      <QrCode className="h-4 w-4" aria-hidden="true" />
                      <span>二维码</span>
                    </button>
                  </div>
                </>
              ) : (
                <div className="mt-4 rounded-[12px] bg-[#FF9500]/12 px-4 py-3 text-[12.5px] text-[#7a3600]">
                  管理员尚未配置订阅服务地址（SUB_WORKER_URL），请联系管理员检查配置。
                </div>
              )}

              {/* Security & Reset Strip */}
              <div className="mt-5 flex flex-wrap items-center justify-between gap-3 border-t border-[#0f172a]/[0.07] pt-4 text-[12px] text-[#414d61]">
                <span>请勿将此链接发给他人或贴入公开文档；若怀疑泄露可随时一键重置。</span>
                <button
                  type="button"
                  onClick={() => setRotateConfirmOpen(true)}
                  className="inline-flex items-center gap-1.5 rounded-full px-3 py-1.5 font-medium text-[#b91c1c] transition hover:bg-[#dc2626]/10"
                >
                  <KeyRound className="h-3.5 w-3.5" aria-hidden="true" />
                  <span>重置订阅链接</span>
                </button>
              </div>
            </section>

            {/* Collapsible Quick Start Guide */}
            <section className="liquid-glass rounded-[18px] px-5 py-3.5">
              <button
                type="button"
                onClick={() => setGuideOpen((v) => !v)}
                aria-expanded={guideOpen}
                className="flex w-full items-center justify-between gap-2 text-left text-[13.5px] font-semibold text-[#111827]"
              >
                <span>新手导入步骤说明</span>
                {guideOpen ? (
                  <ChevronUp className="h-4 w-4 text-[#414d61]" />
                ) : (
                  <ChevronDown className="h-4 w-4 text-[#414d61]" />
                )}
              </button>
              {guideOpen && (
                <div className="mt-3 space-y-3 border-t border-[#0f172a]/[0.07] pt-3 text-[12.5px] leading-relaxed text-[#3d4350]">
                  <div>
                    <div className="font-semibold text-[#111827]">电脑端（Clash Verge Rev / Mihomo Party / FlClash）</div>
                    <p className="mt-0.5">
                      点击上方「一键导入 Clash」自动唤起客户端；或复制订阅地址，在客户端「订阅 / Profiles」页面粘贴并更新，然后开启「系统代理」或「TUN 模式」即可。
                    </p>
                  </div>
                  <div>
                    <div className="font-semibold text-[#111827]">macOS / iOS（Surge）</div>
                    <p className="mt-0.5">
                      需使用 Surge Mac ≥ 6.4.3 或 Surge iOS ≥ 5.17（Surge 6）以支持 AnyTLS 协议。切换到「Surge」标签后可直接点击「一键导入 Surge」或扫码导入；如自建规则，可开启「仅下发节点」后在本地配置里用 <code className="rounded bg-[#0f172a]/[0.06] px-1 py-0.5 font-mono text-[11.5px]">policy-path</code> 引用。
                    </p>
                  </div>
                  <div>
                    <div className="font-semibold text-[#111827]">iOS / iPadOS（Shadowrocket 小火箭）</div>
                    <p className="mt-0.5">
                      切换到「Shadowrocket」标签后，用手机打开本页直接点「一键导入」，或在电脑上点「二维码」→ 切换到「一键导入」码，用小火箭左上角扫码导入。
                    </p>
                  </div>
                  <div>
                    <div className="font-semibold text-[#111827]">重要提示</div>
                    <p className="mt-0.5">
                      分流规则已由公司统一维护（内网与国内直连、办公与 AI 服务自动走专线），无需手动改规则；如遇节点调整，在客户端点击一次「更新订阅」即可同步。
                    </p>
                  </div>
                </div>
              )}
            </section>
          </div>
        )}
      </div>

      {/* QR Code Modal */}
      <AccessibleModal open={qrOpen} onClose={() => setQrOpen(false)} ariaLabel="订阅二维码">
        <div className="liquid-sheet w-full max-w-[360px] rounded-[22px] p-6 text-center">
          <div className="flex items-center justify-between">
            <h3 className="text-[16px] font-semibold text-[#111827]">扫码导入（{activeClient.label}）</h3>
            <button
              type="button"
              onClick={() => setQrOpen(false)}
              aria-label="关闭二维码"
              className="liquid-btn flex h-8 w-8 items-center justify-center rounded-full text-[#3d4350]"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          {importUrl && (
            <div className="liquid-segment-track mt-4 grid grid-cols-2 gap-1 rounded-[12px] p-1">
              <button
                type="button"
                onClick={() => setQrMode("sub")}
                className={`min-h-[32px] rounded-[9px] text-[12.5px] font-medium ${
                  qrMode === "sub" ? "liquid-segment-thumb font-semibold text-[#111827]" : "text-[#3d4350]"
                }`}
              >
                订阅地址
              </button>
              <button
                type="button"
                onClick={() => setQrMode("import")}
                className={`min-h-[32px] rounded-[9px] text-[12.5px] font-medium ${
                  qrMode === "import" ? "liquid-segment-thumb font-semibold text-[#111827]" : "text-[#3d4350]"
                }`}
              >
                一键导入码
              </button>
            </div>
          )}

          <div className="mt-4 flex justify-center">
            {qrSvg ? (
              <div className="rounded-[16px] bg-white p-3 shadow-sm ring-1 ring-[#0f172a]/[0.08]">
                <svg
                  xmlns="http://www.w3.org/2000/svg"
                  viewBox={`0 0 ${qrSvg.viewBoxSize} ${qrSvg.viewBoxSize}`}
                  width={220}
                  height={220}
                  shapeRendering="crispEdges"
                  aria-label="订阅二维码图像"
                >
                  <rect width={qrSvg.viewBoxSize} height={qrSvg.viewBoxSize} fill="#ffffff" />
                  <path fill="#000000" d={qrSvg.path} />
                </svg>
              </div>
            ) : (
              <p className="py-10 text-[12.5px] text-[#414d61]">无法生成二维码</p>
            )}
          </div>

          <p className="mt-3 text-[12px] text-[#414d61]">
            {qrMode === "import"
              ? `用手机相机或 ${activeClient.label} 扫码直接唤起导入`
              : "扫出纯订阅链接，可在客户端手动添加订阅"}
          </p>
          {importUrl && (
            <a
              href={importUrl}
              className="liquid-btn mt-4 inline-flex min-h-[38px] items-center gap-1.5 rounded-full px-4 text-[12.5px] font-medium text-[#0058c4] no-underline"
            >
              <ExternalLink className="h-3.5 w-3.5" aria-hidden="true" />
              <span>直接在本机打开 {activeClient.label}</span>
            </a>
          )}
        </div>
      </AccessibleModal>

      {/* Rotate Token Confirmation Modal */}
      <AccessibleModal open={rotateConfirmOpen} onClose={() => setRotateConfirmOpen(false)} ariaLabel="确认重置订阅链接">
        <div className="liquid-sheet w-full max-w-[390px] rounded-[20px] p-6">
          <h3 className="text-[16.5px] font-semibold text-[#111827]">确认重置订阅链接？</h3>
          <p className="mt-2 text-[13px] leading-relaxed text-[#3d4350]">
            重置后，你原来的订阅地址将立即作废，电脑和手机上原有的订阅将无法再拉取更新，需要重新导入一次新链接。每小时最多重置 3 次。
          </p>
          <div className="mt-5 flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setRotateConfirmOpen(false)}
              disabled={rotating}
              className="liquid-btn min-h-[40px] rounded-full px-4 text-[13px] font-medium"
            >
              取消
            </button>
            <button
              type="button"
              onClick={handleRotate}
              disabled={rotating}
              className="inline-flex min-h-[40px] items-center gap-1.5 rounded-full bg-[#dc2626] px-5 text-[13px] font-medium text-white transition hover:bg-[#b91c1c] disabled:opacity-50"
            >
              {rotating ? "重置中…" : "确认重置"}
            </button>
          </div>
        </div>
      </AccessibleModal>
    </div>
  );
}

export default MemberPortal;
