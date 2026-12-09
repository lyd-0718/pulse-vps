import { useEffect, useRef } from "react";
import {
  Activity,
  ArrowUpRight,
  Box,
  CreditCard,
  LayoutDashboard,
  Lock,
  LogOut,
  PanelLeftClose,
  Plus,
  Settings,
  SlidersHorizontal,
  Users,
  Waypoints,
  X,
} from "lucide-react";
import type { NodeDto, QuickLink } from "../../shared/types";
import { GlassCard, followGlass } from "@/components/liquid-glass";
import { daysUntil } from "../lib/format";
import { DASHBOARD_RAIL_OPTICS } from "../lib/glassOptics";
import { isNodeWarning } from "../lib/insights";
import { AccessibleModal } from "./AccessibleModal";
import { BrandMark } from "./BrandMark";
import { useLiquidSlide } from "../lib/liquidSlide";

/** Sliding Liquid Glass lens behind the active navigation item (rows are 40px tall on a 44px pitch). */
function NavLens({ index }: { index: number }) {
  const ref = useRef<HTMLSpanElement | null>(null);
  useLiquidSlide(ref, { x: 0, y: index * 44 });
  return (
    <span
      ref={ref}
      aria-hidden="true"
      className="liquid-segment-thumb pointer-events-none absolute right-0 left-0 h-[40px] rounded-[12px]"
      style={{ transform: `translateY(${index * 44}px)`, transformOrigin: "center" }}
    />
  );
}

export type TabId = "overview" | "probes" | "containers" | "billing" | "team" | "rules" | "settings";

interface SidebarProps {
  siteTitle: string;
  siteDomain: string;
  tab: TabId;
  onChangeTab: (tab: TabId) => void;
  nodes: NodeDto[];
  selectedNodeId: string | null;
  onSelectNode: (nodeId: string) => void;
  quickLinks: QuickLink[];
  probeCount: number;
  fleetDotColor: string;
  authenticated: boolean;
  collapsed: boolean;
  onToggleCollapse: () => void;
  mobileOpen: boolean;
  onCloseMobile: () => void;
  onOpenLogin: () => void;
  onLogout: () => void;
  onAddNode: () => void;
}

const NAV_DEFS: ReadonlyArray<{
  id: Exclude<TabId, "settings">;
  label: string;
  shortcut: string;
  icon: typeof LayoutDashboard;
  adminOnly?: boolean;
}> = [
  { id: "overview", label: "主机总览", shortcut: "1", icon: LayoutDashboard },
  { id: "probes", label: "网络拨测", shortcut: "2", icon: Activity },
  { id: "containers", label: "容器进程", shortcut: "3", icon: Box },
  { id: "billing", label: "资产账单", shortcut: "4", icon: CreditCard },
  { id: "team", label: "团队与订阅", shortcut: "5", icon: Users, adminOnly: true },
  { id: "rules", label: "规则与节点", shortcut: "6", icon: SlidersHorizontal, adminOnly: true },
];

export function Sidebar({
  siteTitle,
  siteDomain,
  tab,
  onChangeTab,
  nodes,
  selectedNodeId,
  onSelectNode,
  quickLinks,
  probeCount,
  fleetDotColor,
  authenticated,
  collapsed,
  onToggleCollapse,
  mobileOpen,
  onCloseMobile,
  onOpenLogin,
  onLogout,
  onAddNode,
}: SidebarProps) {
  const railAsideRef = useRef<HTMLElement | null>(null);
  const firstCollapseRenderRef = useRef(true);
  useEffect(() => {
    if (firstCollapseRenderRef.current) {
      firstCollapseRenderRef.current = false;
      return;
    }
    if (railAsideRef.current) {
      followGlass(railAsideRef.current);
    }
  }, [collapsed]);

  const onlineCount = nodes.filter((n) => n.online).length;
  const runningContainers = nodes.reduce(
    (sum, n) => sum + n.containers.filter((c) => c.state === "running").length,
    0,
  );
  const urgentRenewals = nodes.filter((n) => {
    const d = daysUntil(n.expireDate);
    return d !== null && d <= 10;
  }).length;

  const badgeFor = (id: TabId): { text: string; tone?: "warn" } | null => {
    if (id === "overview") return { text: `${onlineCount}/${nodes.length}` };
    if (id === "probes") return probeCount > 0 ? { text: String(probeCount) } : null;
    if (id === "containers") return runningContainers > 0 ? { text: String(runningContainers) } : null;
    if (id === "billing" && urgentRenewals > 0) return { text: `${urgentRenewals} 临期`, tone: "warn" };
    return null;
  };

  const visibleNavDefs = NAV_DEFS.filter((item) => !item.adminOnly || authenticated);
  const activeNavIndex =
    selectedNodeId === null ? visibleNavDefs.findIndex((item) => item.id === tab) : -1;
  const isSettingsActive = selectedNodeId === null && tab === "settings";
  const validQuickLinks = quickLinks.filter(
    (link) => link.name.trim() !== "" && /^https?:\/\//i.test(link.url.trim()),
  );

  const renderInner = (isCompact: boolean, isMobileDrawer: boolean) => (
    <div className="flex h-full flex-col overflow-hidden rounded-[inherit]">
      {/* Brand Row (vertically aligned with the transparent workspace header outside the rail) */}
      <div
        className={`flex h-[60px] shrink-0 items-center ${
          isCompact ? "justify-center px-2" : "justify-between gap-2 px-4"
        }`}
      >
        {isCompact ? (
          /* Collapsed rail: the mark itself is the expand control, with the fleet status as a corner badge */
          <button
            type="button"
            onClick={onToggleCollapse}
            aria-label="展开侧边栏"
            title={`${siteTitle} · 展开侧边栏`}
            className="relative flex h-10 w-10 items-center justify-center rounded-[12px] transition hover:bg-white/30"
          >
            <BrandMark size={30} />
            <span
              aria-hidden="true"
              className="absolute right-1 bottom-1 h-2 w-2 rounded-full"
              style={{ backgroundColor: fleetDotColor }}
            />
          </button>
        ) : (
          <div className="flex min-w-0 items-center gap-2">
            {/* Mark sits straight on the glass; no tile behind it */}
            <BrandMark size={34} className="shrink-0" />
            <div className="min-w-0 leading-tight">
              <div className="truncate text-[15.5px] font-semibold tracking-[-0.02em] text-[#111827]">
                {siteTitle}
              </div>
              <div className="ink-3 flex min-w-0 items-center gap-1.5 font-mono-num text-[11px]">
                <span
                  aria-hidden="true"
                  className="h-1.5 w-1.5 shrink-0 rounded-full"
                  style={{ backgroundColor: fleetDotColor }}
                />
                <span className="truncate">{siteDomain}</span>
              </div>
            </div>
          </div>
        )}

        {isMobileDrawer ? (
          <button
            type="button"
            onClick={onCloseMobile}
            aria-label="关闭侧边栏"
            className="ink-3 flex h-9 w-9 shrink-0 items-center justify-center rounded-full transition hover:bg-white/35 hover:text-[#111827]"
          >
            <X className="h-4 w-4" />
          </button>
        ) : (
          !isCompact && (
            <button
              type="button"
              onClick={onToggleCollapse}
              aria-label="折叠侧边栏"
              title="折叠侧边栏"
              className="ink-3 flex h-8 w-8 shrink-0 items-center justify-center rounded-full transition hover:bg-white/35 hover:text-[#111827]"
            >
              <PanelLeftClose className="h-4 w-4" />
            </button>
          )
        )}
      </div>

      {/* Scrollable Navigation + Live Fleet List */}
      <div className="flex-1 space-y-6 overflow-y-auto px-2.5 pt-2 pb-4">
        {/* Primary navigation: four destinations need no group label; the glass lens marks the current one */}
        <nav aria-label="主导航">
          <div className="relative flex flex-col gap-1">
            {activeNavIndex >= 0 && <NavLens index={activeNavIndex} />}
            {visibleNavDefs.map((item) => {
              const Icon = item.icon;
              const active = selectedNodeId === null && tab === item.id;
              const badge = badgeFor(item.id);
              return (
                <button
                  key={item.id}
                  type="button"
                  aria-current={active ? "page" : undefined}
                  title={isCompact ? `${item.label} (快捷键 ${item.shortcut})` : undefined}
                  onClick={() => {
                    onChangeTab(item.id);
                    if (isMobileDrawer) onCloseMobile();
                  }}
                  className={`relative z-10 flex h-[40px] w-full items-center rounded-[12px] text-[13.5px] transition-colors ${
                    isCompact ? "justify-center px-0" : "justify-between gap-2.5 px-3"
                  } ${
                    active
                      ? "font-semibold text-[#111827]"
                      : "ink-2 font-medium hover:bg-white/25 hover:text-[#111827]"
                  }`}
                >
                  <span className="flex min-w-0 items-center gap-3">
                    <Icon
                      className={`h-[18px] w-[18px] shrink-0 transition-colors ${
                        active ? "text-[#0058c4]" : "opacity-80"
                      }`}
                      strokeWidth={1.9}
                      aria-hidden="true"
                    />
                    {!isCompact && <span className="truncate">{item.label}</span>}
                  </span>
                  {!isCompact && badge && (
                    <span
                      className={`apple-nums shrink-0 text-[11.5px] ${
                        badge.tone === "warn"
                          ? "rounded-full bg-[#FF9500]/20 px-2 py-0.5 font-semibold text-[#7a3600]"
                          : active
                            ? "font-semibold text-[#0058c4]"
                            : "ink-3 font-medium"
                      }`}
                    >
                      {badge.text}
                    </span>
                  )}
                </button>
              );
            })}
          </div>
        </nav>

        {/* Quick-Jump Fleet List */}
        <div>
          {!isCompact ? (
            <div className="mb-1 flex h-7 items-center justify-between pr-1 pl-3">
              <span className="ink-3 text-[11.5px] font-semibold">主机</span>
              {authenticated && (
                <button
                  type="button"
                  onClick={() => {
                    onAddNode();
                    if (isMobileDrawer) onCloseMobile();
                  }}
                  aria-label="添加新主机"
                  title="添加新主机"
                  className="ink-3 flex h-7 w-7 items-center justify-center rounded-full transition hover:bg-white/35 hover:text-[#0058c4]"
                >
                  <Plus className="h-3.5 w-3.5" />
                </button>
              )}
            </div>
          ) : (
            <div className="my-2" aria-hidden="true" />
          )}

          <div className="space-y-1">
            {nodes.length === 0 ? (
              !isCompact && (
                <div className="ink-3 px-3 py-2 text-[12px]">暂无接入节点</div>
              )
            ) : (
              nodes.map((node) => {
                const selected = selectedNodeId === node.id;
                const warn = isNodeWarning(node);
                const dotColor = !node.online
                  ? "#FF3B30"
                  : warn
                    ? "#FF9500"
                    : "#34C759";
                const sideMetric = !node.online
                  ? "离线"
                  : warn && node.cpuUsage < 85
                    ? "预警"
                    : `${node.cpuUsage.toFixed(0)}%`;
                return (
                  <button
                    key={node.id}
                    type="button"
                    onClick={() => {
                      onSelectNode(node.id);
                      if (isMobileDrawer) onCloseMobile();
                    }}
                    title={`${node.name} · ${node.online ? `${warn ? "预警 · " : ""}CPU ${node.cpuUsage.toFixed(0)}%` : "离线"}`}
                    className={`flex min-h-[36px] w-full items-center rounded-[11px] text-left text-[13px] transition-colors ${
                      isCompact ? "justify-center px-0" : "justify-between gap-2 px-3 py-1.5"
                    } ${
                      selected
                        ? "liquid-segment-thumb font-semibold text-[#111827]"
                        : "ink-2 hover:bg-white/25 hover:text-[#111827]"
                    }`}
                  >
                    {isCompact ? (
                      <span className="relative flex h-7 w-7 items-center justify-center rounded-lg bg-[#0f172a]/[0.06] text-[13px]">
                        <span aria-hidden="true">{node.flag || "🌐"}</span>
                        <span
                          aria-hidden="true"
                          className="absolute -right-0.5 -bottom-0.5 h-2 w-2 rounded-full ring-2 ring-white/85"
                          style={{ backgroundColor: dotColor }}
                        />
                      </span>
                    ) : (
                      <>
                        <span className="flex min-w-0 items-center gap-3">
                          <span className="flex h-[18px] w-[18px] shrink-0 items-center justify-center" aria-hidden="true">
                            <span className="h-2 w-2 rounded-full" style={{ backgroundColor: dotColor }} />
                          </span>
                          <span className="truncate font-medium">{node.name}</span>
                        </span>
                        <span
                          className={`apple-nums shrink-0 text-[11.5px] ${
                            !node.online
                              ? "font-semibold text-[#b3170e]"
                              : warn
                                ? "font-semibold text-[#7a3600]"
                                : "ink-3 font-medium"
                          }`}
                        >
                          {sideMetric}
                        </span>
                      </>
                    )}
                  </button>
                );
              })
            )}
          </div>
        </div>

        {/* External Service Quick Links (authenticated owner only) */}
        {validQuickLinks.length > 0 && (
          <div>
            {!isCompact ? (
              <div className="mb-1 flex h-7 items-center justify-between pr-1 pl-3">
                <span className="ink-3 text-[11.5px] font-semibold">快捷入口</span>
              </div>
            ) : (
              <div className="my-2" aria-hidden="true" />
            )}
            <div className="space-y-1">
              {validQuickLinks.map((link) => (
                <a
                  key={`${link.name}-${link.url}`}
                  href={link.url}
                  target="_blank"
                  rel="noopener noreferrer"
                  onClick={() => {
                    if (isMobileDrawer) onCloseMobile();
                  }}
                  aria-label={isCompact ? `打开 ${link.name}` : undefined}
                  title={`${link.name} · ${link.url}`}
                  className={`group ink-2 flex min-h-[36px] w-full items-center rounded-[11px] text-[13px] transition-colors hover:bg-white/25 hover:text-[#111827] ${
                    isCompact ? "justify-center px-0" : "justify-between gap-2 px-3 py-1.5"
                  }`}
                >
                  <span className="flex min-w-0 items-center gap-3">
                    <Waypoints
                      className="h-[17px] w-[17px] shrink-0 opacity-80 transition-colors group-hover:text-[#0058c4] group-hover:opacity-100"
                      strokeWidth={1.9}
                      aria-hidden="true"
                    />
                    {!isCompact && <span className="truncate font-medium">{link.name}</span>}
                  </span>
                  {!isCompact && (
                    <ArrowUpRight
                      className="ink-3 h-3.5 w-3.5 shrink-0 opacity-65 transition-transform duration-150 group-hover:translate-x-[1px] group-hover:-translate-y-[1px] group-hover:text-[#0058c4] group-hover:opacity-100"
                      aria-hidden="true"
                    />
                  )}
                </a>
              ))}
            </div>
          </div>
        )}
      </div>

      {/* Bottom Utility Footer (borderless tonal spacing) */}
      <div className="shrink-0 space-y-0.5 p-2.5 pt-2">
        <button
          type="button"
          aria-current={isSettingsActive ? "page" : undefined}
          onClick={() => {
            onChangeTab("settings");
            if (isMobileDrawer) onCloseMobile();
          }}
          title={isCompact ? "偏好设置与外观" : undefined}
          className={`flex h-[38px] w-full items-center rounded-[11px] text-[13px] transition-colors ${
            isCompact ? "justify-center px-0" : "gap-3 px-3"
          } ${
            isSettingsActive
              ? "liquid-segment-thumb font-semibold text-[#111827]"
              : "ink-2 font-medium hover:bg-white/25 hover:text-[#111827]"
          }`}
        >
          <Settings
            className={`h-[18px] w-[18px] shrink-0 ${isSettingsActive ? "text-[#0058c4]" : "opacity-80"}`}
            strokeWidth={1.9}
            aria-hidden="true"
          />
          {!isCompact && <span>偏好设置</span>}
        </button>

        {authenticated ? (
          <button
            type="button"
            onClick={() => {
              onLogout();
              if (isMobileDrawer) onCloseMobile();
            }}
            title={isCompact ? "退出管理员登录" : undefined}
            className={`ink-2 flex h-[38px] w-full items-center rounded-[11px] text-[13px] font-medium transition-colors hover:bg-white/25 hover:text-[#111827] ${
              isCompact ? "justify-center px-0" : "justify-between gap-2 px-3"
            }`}
          >
            <span className="flex items-center gap-3">
              <LogOut className="h-[18px] w-[18px] shrink-0 opacity-80" strokeWidth={1.9} aria-hidden="true" />
              {!isCompact && <span>退出登录</span>}
            </span>
            {!isCompact && (
              <span className="rounded-full bg-[#34C759]/20 px-2 py-0.5 text-[11px] font-semibold text-[#0f5226]">
                管理员
              </span>
            )}
          </button>
        ) : (
          <button
            type="button"
            onClick={() => {
              onOpenLogin();
              if (isMobileDrawer) onCloseMobile();
            }}
            title={isCompact ? "管理员登录" : undefined}
            className={`flex h-[38px] w-full items-center rounded-[11px] text-[13px] font-semibold text-[#0058c4] transition-colors hover:bg-white/25 ${
              isCompact ? "justify-center px-0" : "gap-3 px-3"
            }`}
          >
            <Lock className="h-[18px] w-[18px] shrink-0" strokeWidth={1.9} aria-hidden="true" />
            {!isCompact && <span>管理员登录</span>}
          </button>
        )}
      </div>
    </div>
  );

  return (
    <>
      {/* Desktop: floating WebGL2 Liquid Glass rail with breathing room on three sides */}
      <aside ref={railAsideRef} aria-label="后台导航侧边栏" className="z-30 hidden h-full shrink-0 py-3 pl-3 lg:flex">
        <GlassCard
          tint={0.44}
          blur={16}
          optics={DASHBOARD_RAIL_OPTICS}
          className={`flex h-full flex-col rounded-[24px] transition-[width] duration-200 ease-out ${
            collapsed ? "w-[72px]" : "w-[248px]"
          }`}
        >
          {renderInner(collapsed, false)}
        </GlassCard>
      </aside>

      {/* Mobile and tablet drawer. The scrim carries no backdrop-filter (variant="nav-drawer"). */}
      <AccessibleModal
        open={mobileOpen}
        onClose={onCloseMobile}
        ariaLabel="移动端导航侧边栏"
        variant="nav-drawer"
      >
        <GlassCard
          role="complementary"
          tint={0.72}
          blur={18}
          optics={DASHBOARD_RAIL_OPTICS}
          className="m-3 flex h-[calc(100%-24px)] w-[268px] max-w-[82vw] flex-col rounded-[24px]"
        >
          {renderInner(false, true)}
        </GlassCard>
      </AccessibleModal>
    </>
  );
}
