import { useEffect, useState } from "react";
import { Bell, Eye, EyeOff, KeyRound, Lock, Send } from "lucide-react";
import type { AlertChannel, AlertConfig, CurrencyCode, PublicAccessMode, SettingsDto } from "../../shared/types";
import type { ShaderPreset } from "./AmbientShader";
import { InkSwitch } from "./ui-moments/InkSwitch";
import { LeafSegmentedControl } from "./ui-moments/LeafSegmentedControl";
import { PlanPicker } from "./ui-moments/PlanPicker";

const SHADER_OPTIONS: ReadonlyArray<{ id: ShaderPreset; label: string; desc: string; swatch: string }> = [
  {
    id: "silk-mesh",
    label: "Silk Mesh",
    desc: "晨光弥散 · 晴空蓝紫蜜桃",
    swatch: "radial-gradient(circle at 22% 25%, #d2e4fd, transparent 62%), radial-gradient(circle at 80% 78%, #fde2dc, transparent 64%), linear-gradient(135deg, #e6ddfd, #d5f2ef)",
  },
  {
    id: "soft-dunes",
    label: "Soft Dunes",
    desc: "暖阳弥散 · 香槟樱花象牙",
    swatch: "radial-gradient(circle at 24% 28%, #fce6d2, transparent 62%), radial-gradient(circle at 78% 72%, #e4e3f8, transparent 64%), linear-gradient(135deg, #fbdfe5, #f9eedd)",
  },
  {
    id: "lagoon-mist",
    label: "Lagoon Mist",
    desc: "海雾弥散 · 青釉冰湖薄荷",
    swatch: "radial-gradient(circle at 22% 28%, #d0f0ee, transparent 62%), radial-gradient(circle at 78% 76%, #e3e4fb, transparent 64%), linear-gradient(135deg, #d4e8fd, #dcf4ea)",
  },
];

const DEFAULT_ALERTS: AlertConfig = {
  enabled: false,
  channel: "telegram",
  webhookUrl: "",
  telegramToken: "",
  telegramChatId: "",
  trafficWarnPct: 85,
  expireWarnDays: 7,
  notifyOffline: true,
  notifyEdgeDown: true,
};

interface SettingsPageProps {
  settings: SettingsDto;
  liveNodeCount: number;
  shaderPreset: ShaderPreset;
  authenticated: boolean;
  wsConnected: boolean;
  onChangeShader: (preset: ShaderPreset) => void;
  onSave: (payload: Partial<SettingsDto>) => Promise<void>;
  onTestAlert: (alerts: AlertConfig) => Promise<void>;
  onChangePassword: (currentPassword: string, newPassword: string) => Promise<void>;
  onOpenLogin: () => void;
}

export function SettingsPage({
  settings,
  liveNodeCount,
  shaderPreset,
  authenticated,
  wsConnected,
  onChangeShader,
  onSave,
  onTestAlert,
  onChangePassword,
  onOpenLogin,
}: SettingsPageProps) {
  const [siteTitle, setSiteTitle] = useState(settings.siteTitle);
  const [siteDomain, setSiteDomain] = useState(settings.siteDomain);
  const [publicAccess, setPublicAccess] = useState<PublicAccessMode>(settings.publicAccess);
  const [displayCurrency, setDisplayCurrency] = useState<CurrencyCode>(settings.displayCurrency);
  const [alerts, setAlerts] = useState<AlertConfig>(settings.alerts ?? DEFAULT_ALERTS);
  const [busy, setBusy] = useState(false);
  const [testingAlert, setTestingAlert] = useState(false);
  const [error, setError] = useState("");

  const [currentPwd, setCurrentPwd] = useState("");
  const [newPwd, setNewPwd] = useState("");
  const [confirmPwd, setConfirmPwd] = useState("");
  const [showPwd, setShowPwd] = useState(false);
  const [pwdBusy, setPwdBusy] = useState(false);
  const [pwdError, setPwdError] = useState("");
  const [pwdSuccess, setPwdSuccess] = useState("");

  useEffect(() => {
    setSiteTitle(settings.siteTitle);
    setSiteDomain(settings.siteDomain);
    setPublicAccess(settings.publicAccess);
    setDisplayCurrency(settings.displayCurrency);
    if (settings.alerts) setAlerts(settings.alerts);
  }, [settings]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!authenticated) return;
    setError("");
    setBusy(true);
    try {
      await onSave({
        siteTitle: siteTitle.trim() || "PulseVPS",
        siteDomain: siteDomain.trim(),
        publicAccess,
        displayCurrency,
        alerts,
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : "保存偏好设置失败，请重试");
    } finally {
      setBusy(false);
    }
  };

  const handleTest = async () => {
    setError("");
    setTestingAlert(true);
    try {
      await onTestAlert(alerts);
    } catch (err) {
      setError(err instanceof Error ? err.message : "测试告警发送失败");
    } finally {
      setTestingAlert(false);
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
      {/* Left 7 Cols: Appearance, Site Settings & Alert Rules */}
      <form onSubmit={handleSubmit} className="space-y-5 xl:col-span-7">
        <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
          <h2 className="text-[16px] font-semibold tracking-[-0.02em] text-[#1d1d1f]">
            浅色玻璃环境光场
          </h2>
          <p className="mt-0.5 text-[12.5px] text-[#4c515c]">
            即时切换本机浏览器背景光场色彩，无需登录，自动保存在本地
          </p>
          <div className="mt-4">
            <PlanPicker
              options={SHADER_OPTIONS}
              value={shaderPreset}
              onChange={onChangeShader}
              legend="选择浅色玻璃环境光场"
            />
          </div>
        </section>

        <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div>
              <h2 className="text-[16px] font-semibold tracking-[-0.02em] text-[#111827]">
                控制台与访客权限
              </h2>
              <p className="mt-0.5 text-[12.5px] text-[#4c515c]">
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
              <span className="text-[#4c515c]">站点名称</span>
              <input
                disabled={!authenticated}
                value={siteTitle}
                onChange={(e) => setSiteTitle(e.target.value)}
                className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 text-[15px] disabled:opacity-60 sm:text-[13px]"
              />
            </label>
            <label className="block">
              <span className="text-[#4c515c]">绑定域名</span>
              <input
                disabled={!authenticated}
                value={siteDomain}
                onChange={(e) => setSiteDomain(e.target.value)}
                className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 font-mono-num text-[15px] disabled:opacity-60 sm:text-[13px]"
              />
            </label>
            <label className="block">
              <span className="text-[#4c515c]">访客权限</span>
              <select
                disabled={!authenticated}
                value={publicAccess}
                onChange={(e) => setPublicAccess(e.target.value as PublicAccessMode)}
                className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 text-[15px] disabled:opacity-60 sm:text-[13px]"
              >
                <option value="masked">公开脱敏总览（隐藏真实 IP 与备注）</option>
                <option value="private">全站私密（需管理员登录）</option>
              </select>
            </label>
            <label className="block">
              <span className="text-[#4c515c]">默认结算货币</span>
              <select
                disabled={!authenticated}
                value={displayCurrency}
                onChange={(e) => setDisplayCurrency(e.target.value as CurrencyCode)}
                className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 text-[15px] disabled:opacity-60 sm:text-[13px]"
              >
                <option value="CNY">CNY (¥)</option>
                <option value="USD">USD ($)</option>
                <option value="EUR">EUR (€)</option>
              </select>
            </label>
          </div>
        </section>

        {/* Active Alert Push Settings */}
        <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Bell className="h-4.5 w-4.5 text-[#0058c4]" aria-hidden="true" />
              <div>
                <h2 className="text-[16px] font-semibold tracking-[-0.02em] text-[#111827]">
                  主动告警推送
                </h2>
                <p className="mt-0.5 text-[12px] text-[#4c515c]">
                  后台每 30 秒巡检一次：主机失联/恢复、流量超限、手动续费到期与外部站点异常
                </p>
              </div>
            </div>
          </div>

          {!authenticated ? (
            <div className="liquid-inset mt-4 rounded-[16px] p-4 text-[12.5px] text-[#555a66]">
              登录管理员账号后可配置 Telegram Bot、飞书机器人或自定义 Webhook 告警通知。
            </div>
          ) : (
            <div className="mt-4 space-y-4 text-[12.5px]">
              <div className="liquid-inset rounded-[16px] p-3.5">
                <InkSwitch
                  checked={alerts.enabled}
                  onChange={(v) => setAlerts((a) => ({ ...a, enabled: v }))}
                  label="启用主动告警通知"
                  description="带状态去重：同一异常只提醒一次，恢复在线时自动补发恢复通知"
                />
              </div>

              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="font-medium text-[#4c515c]">通知渠道</span>
                <LeafSegmentedControl
                  size="sm"
                  ariaLabel="选择通知渠道"
                  value={alerts.channel}
                  onChange={(ch: AlertChannel) => setAlerts((a) => ({ ...a, channel: ch }))}
                  options={[
                    { id: "telegram", label: "Telegram" },
                    { id: "feishu", label: "飞书机器人" },
                    { id: "webhook", label: "Webhook" },
                  ]}
                />
              </div>

              {alerts.channel === "telegram" ? (
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <label className="block">
                    <span className="text-[#4c515c]">Bot Token</span>
                    <input
                      type="password"
                      value={alerts.telegramToken}
                      onChange={(e) => setAlerts((a) => ({ ...a, telegramToken: e.target.value }))}
                      placeholder="123456:ABC-DEF..."
                      className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 font-mono-num text-[13px]"
                    />
                  </label>
                  <label className="block">
                    <span className="text-[#4c515c]">Chat ID</span>
                    <input
                      value={alerts.telegramChatId}
                      onChange={(e) => setAlerts((a) => ({ ...a, telegramChatId: e.target.value }))}
                      placeholder="例如 123456789"
                      className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 font-mono-num text-[13px]"
                    />
                  </label>
                </div>
              ) : (
                <label className="block">
                  <span className="text-[#4c515c]">
                    {alerts.channel === "feishu" ? "飞书自定义机器人 Webhook URL" : "Webhook URL (JSON POST)"}
                  </span>
                  <input
                    value={alerts.webhookUrl}
                    onChange={(e) => setAlerts((a) => ({ ...a, webhookUrl: e.target.value }))}
                    placeholder={
                      alerts.channel === "feishu"
                        ? "https://open.feishu.cn/open-apis/bot/v2/hook/..."
                        : "https://example.com/webhook"
                    }
                    className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 font-mono-num text-[13px]"
                  />
                </label>
              )}

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <label className="block">
                  <span className="text-[#4c515c]">月流量预警阈值 (%)</span>
                  <input
                    type="number"
                    min={0}
                    max={100}
                    value={alerts.trafficWarnPct}
                    onChange={(e) => setAlerts((a) => ({ ...a, trafficWarnPct: Number(e.target.value) || 0 }))}
                    className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 font-mono-num text-[13px]"
                  />
                </label>
                <label className="block">
                  <span className="text-[#4c515c]">手动续费提前提醒 (天)</span>
                  <input
                    type="number"
                    min={0}
                    max={90}
                    value={alerts.expireWarnDays}
                    onChange={(e) => setAlerts((a) => ({ ...a, expireWarnDays: Number(e.target.value) || 0 }))}
                    className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 font-mono-num text-[13px]"
                  />
                </label>
              </div>

              <div className="liquid-inset space-y-3 rounded-[12px] p-3.5">
                <InkSwitch
                  checked={alerts.notifyOffline}
                  onChange={(v) => setAlerts((a) => ({ ...a, notifyOffline: v }))}
                  label="主机离线 / 恢复上线通知"
                />
                <InkSwitch
                  checked={alerts.notifyEdgeDown}
                  onChange={(v) => setAlerts((a) => ({ ...a, notifyEdgeDown: v }))}
                  label="外部站点不可用通知"
                />
              </div>

              {error && (
                <div role="alert" className="rounded-[12px] bg-[#FF3B30]/10 px-3 py-2 text-[12.5px] font-medium text-[#c41e14]">
                  {error}
                </div>
              )}

              <div className="flex flex-wrap items-center justify-end gap-2 pt-1">
                <button
                  type="button"
                  disabled={testingAlert}
                  onClick={handleTest}
                  className="liquid-btn inline-flex min-h-[38px] items-center gap-1.5 rounded-full px-4 text-[12.5px] font-medium text-[#0058c4] disabled:opacity-60"
                >
                  <Send className="h-3.5 w-3.5" />
                  {testingAlert ? "发送中..." : "发送测试通知"}
                </button>
                <button
                  type="submit"
                  disabled={busy}
                  className="liquid-btn-primary min-h-[38px] rounded-full px-5 text-[13px] font-medium disabled:opacity-60"
                >
                  {busy ? "保存中..." : "保存全部设置"}
                </button>
              </div>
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
          <p className="mt-0.5 text-[12.5px] text-[#4c515c]">
            独立 VPS 单二进制运行，零云端额度限制，与受监控主机完全物理隔离
          </p>

          <div className="mt-4 liquid-inset space-y-0.5 rounded-[12px] p-2 text-[12.5px] text-[#4c5565]">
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
              <span className="text-[#111827]">性能与三网 30 天 · 站点 14 天</span>
            </div>
            <div className="flex items-center justify-between rounded-[8px] bg-white/55 px-3 py-2">
              <span>外部站点巡检</span>
              <span className="text-[#111827]">每 2 分钟自动探测</span>
            </div>
            <div className="flex items-center justify-between rounded-[8px] px-3 py-2">
              <span>告警巡检频率</span>
              <span className="text-[#111827]">每 30 秒判定一次</span>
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
                <p className="mt-0.5 text-[12px] text-[#4c515c]">
                  PBKDF2-SHA256 加盐存入 SQLite，改密后自动轮换会话密钥
                </p>
              </div>
            </div>
            {authenticated && (
              <button
                type="button"
                onClick={() => setShowPwd((v) => !v)}
                aria-label={showPwd ? "隐藏密码明文" : "显示密码明文"}
                className="liquid-btn inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-full text-[#4c5565]"
              >
                {showPwd ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
              </button>
            )}
          </div>

          {!authenticated ? (
            <div className="liquid-inset mt-4 rounded-[12px] p-4 text-[12.5px] text-[#556070]">
              登录管理员账号后可直接在线修改登录密码。
            </div>
          ) : (
            <form onSubmit={handlePasswordSubmit} className="mt-4 space-y-3 text-[12.5px]">
              <label className="block">
                <span className="text-[#4c515c]">当前密码</span>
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
                <span className="text-[#4c515c]">新密码（至少 6 位）</span>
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
                <span className="text-[#4c515c]">确认新密码</span>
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
