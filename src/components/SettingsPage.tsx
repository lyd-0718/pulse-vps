import { useEffect, useState } from "react";
import { Eye, EyeOff, KeyRound, Lock, Plus, Trash2 } from "lucide-react";
import type { CurrencyCode, PublicAccessMode, QuickLink, SettingsDto } from "../../shared/types";
import { GlassSelect } from "./GlassSelect";

interface SettingsPageProps {
  settings: SettingsDto;
  liveNodeCount: number;
  authenticated: boolean;
  wsConnected: boolean;
  onSave: (payload: Partial<SettingsDto>) => Promise<void>;
  onChangePassword: (currentPassword: string, newPassword: string) => Promise<void>;
  onOpenLogin: () => void;
}

export function SettingsPage({
  settings,
  liveNodeCount,
  authenticated,
  wsConnected,
  onSave,
  onChangePassword,
  onOpenLogin,
}: SettingsPageProps) {
  const [siteTitle, setSiteTitle] = useState(settings.siteTitle);
  const [siteDomain, setSiteDomain] = useState(settings.siteDomain);
  const [publicAccess, setPublicAccess] = useState<PublicAccessMode>(settings.publicAccess);
  const [displayCurrency, setDisplayCurrency] = useState<CurrencyCode>(settings.displayCurrency);
  const [quickLinks, setQuickLinks] = useState<QuickLink[]>(settings.quickLinks ?? []);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [saved, setSaved] = useState(false);

  const [currentPwd, setCurrentPwd] = useState("");
  const [newPwd, setNewPwd] = useState("");
  const [confirmPwd, setConfirmPwd] = useState("");
  const [showPwd, setShowPwd] = useState(false);
  const [pwdBusy, setPwdBusy] = useState(false);
  const [pwdError, setPwdError] = useState("");
  const [pwdSuccess, setPwdSuccess] = useState("");

  const quickLinksKey = JSON.stringify(settings.quickLinks ?? []);

  useEffect(() => {
    setSiteTitle(settings.siteTitle);
    setSiteDomain(settings.siteDomain);
    setPublicAccess(settings.publicAccess);
    setDisplayCurrency(settings.displayCurrency);
    setQuickLinks(settings.quickLinks ?? []);
  }, [settings.siteTitle, settings.siteDomain, settings.publicAccess, settings.displayCurrency, quickLinksKey]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!authenticated) return;
    setError("");
    setSaved(false);
    const cleanedLinks: QuickLink[] = [];
    for (const item of quickLinks) {
      const name = item.name.trim();
      const url = item.url.trim();
      if (!name && !url) continue;
      if (!name) {
        setError("快捷入口名称不能为空");
        return;
      }
      if (!/^https?:\/\/.+/i.test(url)) {
        setError(`快捷入口「${name}」的链接需以 http:// 或 https:// 开头`);
        return;
      }
      cleanedLinks.push({ name, url });
    }
    setBusy(true);
    try {
      await onSave({
        siteTitle: siteTitle.trim() || "Prism",
        siteDomain: siteDomain.trim(),
        publicAccess,
        displayCurrency,
        quickLinks: cleanedLinks,
      });
      setQuickLinks(cleanedLinks);
      setSaved(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存偏好设置失败，请重试");
    } finally {
      setBusy(false);
    }
  };

  const handlePasswordSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!authenticated) return;
    setPwdError("");
    setPwdSuccess("");
    const trimmedNew = newPwd.trim();
    if (!currentPwd) {
      setPwdError("请输入当前管理员密码");
      return;
    }
    if (trimmedNew.length < 6) {
      setPwdError("新密码长度不能少于 6 位");
      return;
    }
    if (trimmedNew !== confirmPwd.trim()) {
      setPwdError("两次输入的新密码不一致");
      return;
    }
    if (currentPwd === trimmedNew) {
      setPwdError("新密码不能与当前密码相同");
      return;
    }
    setPwdBusy(true);
    try {
      await onChangePassword(currentPwd, trimmedNew);
      setCurrentPwd("");
      setNewPwd("");
      setConfirmPwd("");
      setPwdSuccess("密码已更新并生效，其他设备的旧登录态已自动失效。");
    } catch (err) {
      setPwdError(err instanceof Error ? err.message : "修改密码失败，请重试");
    } finally {
      setPwdBusy(false);
    }
  };

  return (
    <div className="grid grid-cols-1 gap-5 xl:grid-cols-12">
      {/* Left 7 Cols: Site Settings */}
      <form onSubmit={handleSubmit} className="space-y-5 xl:col-span-7">
        <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="text-[16px] font-semibold tracking-[-0.02em] text-[#111827]">
                控制台与访客权限
              </h2>
              <p className="mt-0.5 text-[12.5px] text-[#3d4350]">
                配置站点标题、绑定域名、访客可见性与默认结算货币
              </p>
            </div>
            {!authenticated && (
              <button
                type="button"
                onClick={onOpenLogin}
                className="liquid-btn inline-flex min-h-[34px] items-center gap-1.5 rounded-full px-3.5 text-[12px] font-semibold text-[#0058c4]"
              >
                <Lock className="h-3.5 w-3.5" /> 登录以修改
              </button>
            )}
          </div>

          <div className="mt-4 grid grid-cols-1 gap-3.5 text-[12.5px] sm:grid-cols-2">
            <label className="block">
              <span className="text-[#3d4350]">站点名称</span>
              <input
                disabled={!authenticated}
                value={siteTitle}
                onChange={(e) => setSiteTitle(e.target.value)}
                className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 text-[15px] disabled:opacity-60 sm:text-[13px]"
              />
            </label>
            <label className="block">
              <span className="text-[#3d4350]">绑定域名</span>
              <input
                disabled={!authenticated}
                value={siteDomain}
                onChange={(e) => setSiteDomain(e.target.value)}
                className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 font-mono-num text-[15px] disabled:opacity-60 sm:text-[13px]"
              />
            </label>
            <div className="block">
              <span className="text-[#3d4350]">访客权限</span>
              <div className="mt-1">
                <GlassSelect<PublicAccessMode>
                  variant="field"
                  disabled={!authenticated}
                  value={publicAccess}
                  onChange={setPublicAccess}
                  ariaLabel="访客权限"
                  options={[
                    { value: "masked", label: "公开脱敏总览（隐藏真实 IP 与备注）" },
                    { value: "private", label: "全站私密（需管理员登录）" },
                  ]}
                />
              </div>
            </div>
            <div className="block">
              <span className="text-[#3d4350]">默认结算货币</span>
              <div className="mt-1">
                <GlassSelect<CurrencyCode>
                  variant="field"
                  disabled={!authenticated}
                  value={displayCurrency}
                  onChange={setDisplayCurrency}
                  ariaLabel="默认结算货币"
                  options={[
                    { value: "CNY", label: "CNY (¥)" },
                    { value: "USD", label: "USD ($)" },
                    { value: "EUR", label: "EUR (€)" },
                  ]}
                />
              </div>
            </div>
          </div>

          {authenticated && (
            <div className="mt-5">
              <div className="flex items-center justify-between gap-2">
                <div>
                  <h3 className="text-[13.5px] font-semibold text-[#111827]">侧边栏快捷入口</h3>
                  <p className="mt-0.5 text-[12px] text-[#3d4350]">
                    仅管理员登录可见，可在左侧栏一键直达聚合订阅等关联服务
                  </p>
                </div>
                {quickLinks.length < 12 && (
                  <button
                    type="button"
                    onClick={() => setQuickLinks((prev) => [...prev, { name: "", url: "" }])}
                    className="liquid-btn inline-flex min-h-[32px] shrink-0 items-center gap-1 rounded-full px-3 text-[12px] font-medium"
                  >
                    <Plus className="h-3.5 w-3.5 text-[#0058c4]" />
                    <span>添加入口</span>
                  </button>
                )}
              </div>

              <div className="mt-3 space-y-2">
                {quickLinks.length === 0 ? (
                  <div className="liquid-inset rounded-[12px] px-3.5 py-3 text-[12px] text-[#434a59]">
                    暂无快捷入口，点击右上角「添加入口」即可配置。
                  </div>
                ) : (
                  quickLinks.map((item, idx) => (
                    <div
                      key={idx}
                      className="liquid-inset grid grid-cols-1 gap-2 rounded-[12px] p-2.5 sm:grid-cols-[136px_minmax(0,1fr)_auto] sm:items-center"
                    >
                      <input
                        type="text"
                        value={item.name}
                        onChange={(e) =>
                          setQuickLinks((prev) =>
                            prev.map((row, i) => (i === idx ? { ...row, name: e.target.value } : row)),
                          )
                        }
                        aria-label={`快捷入口 ${idx + 1} 名称`}
                        placeholder="名称，如聚合订阅"
                        className="liquid-input w-full rounded-[10px] px-3 py-1.5 text-[14px] sm:text-[12.5px]"
                      />
                      <input
                        type="url"
                        value={item.url}
                        onChange={(e) =>
                          setQuickLinks((prev) =>
                            prev.map((row, i) => (i === idx ? { ...row, url: e.target.value } : row)),
                          )
                        }
                        aria-label={`快捷入口 ${idx + 1} 链接`}
                        placeholder="https://sub.ydiws.xyz/admin"
                        className="liquid-input w-full rounded-[10px] px-3 py-1.5 font-mono-num text-[14px] sm:text-[12.5px]"
                      />
                      <button
                        type="button"
                        onClick={() => setQuickLinks((prev) => prev.filter((_, i) => i !== idx))}
                        aria-label={`删除快捷入口 ${item.name || idx + 1}`}
                        title="删除"
                        className="flex h-8 w-8 shrink-0 items-center justify-center self-end rounded-full text-[#434a59] transition hover:bg-[#FF3B30]/10 hover:text-[#c41e14] sm:self-center"
                      >
                        <Trash2 className="h-3.5 w-3.5" />
                      </button>
                    </div>
                  ))
                )}
              </div>
            </div>
          )}

          {authenticated && (
            <div className="mt-5 flex flex-wrap items-center justify-end gap-3">
              {error && (
                <div role="alert" className="mr-auto rounded-[10px] bg-[#dc2626]/10 px-3 py-2 text-[12.5px] font-medium text-[#b91c1c]">
                  {error}
                </div>
              )}
              {!error && saved && (
                <div role="status" className="mr-auto text-[12.5px] font-medium text-[#156230]">
                  设置已保存
                </div>
              )}
              <button
                type="submit"
                disabled={busy}
                className="liquid-btn-primary min-h-[38px] rounded-full px-5 text-[13px] font-medium disabled:opacity-60"
              >
                {busy ? "保存中..." : "保存设置"}
              </button>
            </div>
          )}
        </section>
      </form>

      {/* Right 5 Cols: Self-Hosted Engine Status + Admin Password Security */}
      <aside className="space-y-5 xl:col-span-5">
        <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
          <h2 className="text-[16px] font-semibold tracking-[-0.02em] text-[#111827]">
            自托管主控运行概览
          </h2>
          <p className="mt-0.5 text-[12.5px] text-[#3d4350]">
            独立 VPS 单二进制运行，零云端额度限制，与受监控主机完全物理隔离
          </p>

          <div className="mt-4 liquid-inset space-y-0.5 rounded-[12px] p-2 text-[12.5px] text-[#3f4859]">
            <div className="flex items-center justify-between rounded-[8px] px-3 py-2">
              <span>实时传输通道</span>
              <span className="inline-flex items-center gap-1.5 font-medium text-[#111827]">
                <span
                  aria-hidden="true"
                  className="h-2 w-2 rounded-full"
                  style={{ backgroundColor: wsConnected ? "#16a34a" : "#d97706" }}
                />
                {wsConnected ? "WebSocket 已连接" : "HTTP 轮询兜底"}
              </span>
            </div>
            <div className="flex items-center justify-between rounded-[8px] bg-white/55 px-3 py-2">
              <span>接入节点数</span>
              <span className="font-mono-num font-semibold text-[#111827]">{liveNodeCount} 台</span>
            </div>
            <div className="flex items-center justify-between rounded-[8px] px-3 py-2">
              <span>控制面引擎</span>
              <span className="font-mono-num text-[#111827]">Go + SQLite (WAL)</span>
            </div>
            <div className="flex items-center justify-between rounded-[8px] bg-white/55 px-3 py-2">
              <span>采集节拍</span>
              <span className="text-[#111827]">指标 2s · 三网异步 20s</span>
            </div>
            <div className="flex items-center justify-between rounded-[8px] px-3 py-2">
              <span>历史数据保留</span>
              <span className="text-[#111827]">采样曲线 30 天 · 可用率 120 天</span>
            </div>
            <div className="flex items-center justify-between rounded-[8px] bg-white/55 px-3 py-2">
              <span>外部站点巡检</span>
              <span className="text-[#111827]">每 2 分钟自动探测</span>
            </div>
          </div>
        </section>

        {/* Admin Password Change */}
        <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <KeyRound className="h-4.5 w-4.5 text-[#0058c4]" aria-hidden="true" />
              <div>
                <h2 className="text-[16px] font-semibold tracking-[-0.02em] text-[#111827]">
                  管理员密码安全
                </h2>
                <p className="mt-0.5 text-[12px] text-[#3d4350]">
                  PBKDF2-SHA256 加盐存入 SQLite，改密后自动轮换会话密钥
                </p>
              </div>
            </div>
            {authenticated && (
              <button
                type="button"
                onClick={() => setShowPwd((v) => !v)}
                aria-label={showPwd ? "隐藏密码明文" : "显示密码明文"}
                className="liquid-btn inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-full text-[#3f4859]"
              >
                {showPwd ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
              </button>
            )}
          </div>

          {!authenticated ? (
            <div className="liquid-inset mt-4 rounded-[12px] p-4 text-[12.5px] text-[#414d61]">
              登录管理员账号后可直接在线修改登录密码。
            </div>
          ) : (
            <form onSubmit={handlePasswordSubmit} className="mt-4 space-y-3 text-[12.5px]">
              <label className="block">
                <span className="text-[#3d4350]">当前密码</span>
                <input
                  type={showPwd ? "text" : "password"}
                  autoComplete="current-password"
                  value={currentPwd}
                  onChange={(e) => setCurrentPwd(e.target.value)}
                  placeholder="输入当前管理员密码"
                  className="liquid-input mt-1 w-full rounded-[10px] px-3 py-2 text-[14px] sm:text-[13px]"
                />
              </label>

              <label className="block">
                <span className="text-[#3d4350]">新密码（至少 6 位）</span>
                <input
                  type={showPwd ? "text" : "password"}
                  autoComplete="new-password"
                  value={newPwd}
                  onChange={(e) => setNewPwd(e.target.value)}
                  placeholder="建议使用字母 + 数字组合"
                  className="liquid-input mt-1 w-full rounded-[10px] px-3 py-2 text-[14px] sm:text-[13px]"
                />
              </label>

              <label className="block">
                <span className="text-[#3d4350]">确认新密码</span>
                <input
                  type={showPwd ? "text" : "password"}
                  autoComplete="new-password"
                  value={confirmPwd}
                  onChange={(e) => setConfirmPwd(e.target.value)}
                  placeholder="再次输入新密码"
                  className="liquid-input mt-1 w-full rounded-[10px] px-3 py-2 text-[14px] sm:text-[13px]"
                />
              </label>

              {pwdError && (
                <div role="alert" className="rounded-[10px] bg-[#dc2626]/10 px-3 py-2 text-[12px] font-medium text-[#b91c1c]">
                  {pwdError}
                </div>
              )}

              {pwdSuccess && (
                <div role="status" className="rounded-[10px] bg-[#16a34a]/12 px-3 py-2 text-[12px] font-medium text-[#156230]">
                  {pwdSuccess}
                </div>
              )}

              <div className="flex justify-end pt-1">
                <button
                  type="submit"
                  disabled={pwdBusy || !currentPwd || !newPwd || !confirmPwd}
                  className="liquid-btn-primary min-h-[38px] rounded-full px-5 text-[13px] font-medium disabled:opacity-50"
                >
                  {pwdBusy ? "正在更新..." : "更新管理员密码"}
                </button>
              </div>
            </form>
          )}
        </section>
      </aside>
    </div>
  );
}
