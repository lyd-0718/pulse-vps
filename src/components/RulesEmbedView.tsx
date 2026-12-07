import { useCallback, useEffect, useRef, useState } from "react";
import { AlertTriangle, ExternalLink, RefreshCw, SlidersHorizontal } from "lucide-react";
import type { EmbedSessionResponse } from "../../shared/types";
import * as api from "../lib/api";

const RENEW_COOLDOWN_MS = 60_000;

export function RulesEmbedView() {
  const [session, setSession] = useState<EmbedSessionResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [iframeKey, setIframeKey] = useState(0);
  const [cookieBlocked, setCookieBlocked] = useState(false);

  const autoRenewCountRef = useRef(0);
  const lastRenewAtRef = useRef(0);

  const loadSession = useCallback(async (isManual = false) => {
    if (isManual) {
      autoRenewCountRef.current = 0;
      setCookieBlocked(false);
    }
    setLoading(true);
    setError("");
    try {
      const res = await api.createSubEmbedSession();
      setSession(res);
      setIframeKey((k) => k + 1);
    } catch (err) {
      setError(err instanceof Error ? err.message : "获取规则页免密票据失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadSession(true);
  }, [loadSession]);

  // Listen to sub-embed-expired from cf-sub-worker iframe, guarded with 60s cooldown + max 1 auto-renew
  // so strict third-party/cross-origin cookie blocking never triggers an infinite reload loop.
  useEffect(() => {
    if (!session?.directUrl) return;
    let workerOrigin = "";
    try {
      workerOrigin = new URL(session.directUrl).origin;
    } catch {
      return;
    }

    const onMessage = (ev: MessageEvent) => {
      if (ev.origin !== workerOrigin) return;
      if (!ev.data || typeof ev.data !== "object" || (ev.data as { type?: string }).type !== "sub-embed-expired") {
        return;
      }
      const now = Date.now();
      if (autoRenewCountRef.current >= 1 || now - lastRenewAtRef.current < RENEW_COOLDOWN_MS) {
        setCookieBlocked(true);
        return;
      }
      autoRenewCountRef.current += 1;
      lastRenewAtRef.current = now;
      void loadSession(false);
    };

    window.addEventListener("message", onMessage);
    return () => window.removeEventListener("message", onMessage);
  }, [session?.directUrl, loadSession]);

  if (loading && !session) {
    return (
      <div className="flex flex-1 items-center justify-center p-6">
        <div className="liquid-glass inline-flex items-center gap-3 rounded-full px-5 py-3 text-[13px] font-medium text-[#3d4350]">
          <RefreshCw className="h-4 w-4 animate-spin text-[#0058c4]" aria-hidden="true" />
          <span>正在建立规则引擎免密会话…</span>
        </div>
      </div>
    );
  }

  if (error) {
    return (
      <div className="flex flex-1 items-center justify-center p-6">
        <div className="liquid-glass max-w-md rounded-[20px] p-7 text-center">
          <AlertTriangle className="mx-auto h-7 w-7 text-[#c41e14]" />
          <h2 className="mt-3 text-[16px] font-semibold text-[#111827]">无法载入规则与节点控制台</h2>
          <p className="mt-1.5 text-[13px] leading-relaxed text-[#3d4350]">{error}</p>
          <button
            type="button"
            onClick={() => void loadSession(true)}
            className="liquid-btn-primary mt-5 min-h-[40px] rounded-full px-5 text-[13px] font-medium"
          >
            重新尝试
          </button>
        </div>
      </div>
    );
  }

  if (!session?.configured || !session.url) {
    return (
      <div className="flex flex-1 items-center justify-center p-6">
        <div className="liquid-glass max-w-lg rounded-[20px] p-7">
          <div className="flex items-center gap-2.5">
            <SlidersHorizontal className="h-5 w-5 text-[#0058c4]" />
            <h2 className="text-[16.5px] font-semibold text-[#111827]">尚未绑定规则引擎（cf-sub-worker）</h2>
          </div>
          <p className="mt-2.5 text-[13px] leading-relaxed text-[#3d4350]">
            配置以下环境变量后，即可在 Prism 左侧栏直接免密内嵌管理节点、套餐模板、域名库和分流规则：
          </p>
          <ul className="mt-3 space-y-1.5 rounded-[12px] bg-[#0f172a]/[0.04] p-3.5 font-mono text-[12px] text-[#111827]">
            <li>Prism：SUB_WORKER_URL=https://sub.example.com</li>
            <li>Prism：SUB_SYNC_TOKEN=&lt;64位随机密钥&gt;</li>
            <li>Worker：SUB_SYNC_TOKEN=&lt;同上密钥&gt; + EMBED_ORIGIN=https://vps.example.com</li>
          </ul>
        </div>
      </div>
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-1 flex-col">
      {/* Slim Utility Strip */}
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 px-4 pb-2.5 sm:px-6 lg:px-7">
        <div className="flex items-center gap-2 text-[12px] text-[#414d61]">
          <span className="inline-block h-2 w-2 rounded-full bg-[#34C759]" aria-hidden="true" />
          <span>规则、节点与套餐模板由 cf-sub-worker 管理；人员权限请回「团队与订阅」操作</span>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void loadSession(true)}
            disabled={loading}
            className="liquid-btn inline-flex h-8 items-center gap-1.5 rounded-full px-3 text-[12px] font-medium disabled:opacity-50"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin text-[#0058c4]" : ""}`} />
            <span>重新载入</span>
          </button>
          <a
            href={session.directUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="liquid-btn inline-flex h-8 items-center gap-1.5 rounded-full px-3 text-[12px] font-medium text-[#0058c4] no-underline"
          >
            <ExternalLink className="h-3.5 w-3.5" />
            <span>在新标签页打开</span>
          </a>
        </div>
      </div>

      {cookieBlocked && (
        <div className="mx-4 mb-2.5 flex flex-wrap items-center justify-between gap-2 rounded-[14px] bg-[#FF9500]/16 px-4 py-2.5 text-[12.5px] text-[#7a3600] sm:mx-6 lg:mx-7">
          <span>
            当前浏览器拦截了内嵌框架的登录 Cookie（已自动停止重试）。请点击右侧按钮在新标签页打开规则管理台。
          </span>
          <a
            href={session.directUrl}
            target="_blank"
            rel="noopener noreferrer"
            className="inline-flex items-center gap-1 rounded-full bg-[#7a3600] px-3 py-1 text-[12px] font-medium text-white no-underline"
          >
            <span>新标签页打开</span>
            <ExternalLink className="h-3 w-3" />
          </a>
        </div>
      )}

      {/* Full-bleed edge-to-edge iframe with clipboard-write permission and zero double scrollbars */}
      <div className="mx-3 mb-3 flex min-h-0 flex-1 overflow-hidden rounded-[18px] bg-white/75 shadow-sm ring-1 ring-[#0f172a]/[0.08] sm:mx-6 lg:mx-7">
        <iframe
          key={iframeKey}
          src={session.url}
          title="规则与节点管理"
          allow="clipboard-write"
          className="h-full w-full flex-1 border-0 bg-transparent"
        />
      </div>
    </div>
  );
}
