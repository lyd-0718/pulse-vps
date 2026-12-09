import { lazy, Suspense, useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  ArrowLeft,
  Eye,
  EyeOff,
  LayoutGrid,
  List,
  Lock,
  Menu,
  Plus,
  RefreshCw,
  Search,
} from "lucide-react";
import type {
  AvailabilityResponse,
  BootstrapResponse,
  CurrencyCode,
  NodeDto,
  NodeUpsertPayload,
  ProbeTargetDto,
  ProbeType,
  SettingsDto,
} from "../shared/types";
import * as api from "./lib/api";
import {
  convertCurrency,
  daysUntil,
  formatBytes,
  formatCurrency,
  formatRate,
  formatRelativeTime,
  formatUptime,
  gbToBytes,
  normalizeMonthlyAmount,
  type SpeedUnit,
} from "./lib/format";
import { isNodeWarning } from "./lib/insights";
import { ConfirmDialog, type ConfirmDialogState } from "./components/AccessibleModal";
import { AmbientShader } from "./components/AmbientShader";
import { BrandMark } from "./components/BrandMark";
import { GlassSelect } from "./components/GlassSelect";
import {
  GlassBadge,
  GlassButton,
  GlassButtonGroup,
  GlassButtonGroupItem,
  GlassButtonGroupSeparator,
  GlassCard,
  GlassTabs,
  setGlassTempo,
} from "@/components/liquid-glass";
import { GlassInput } from "@/components/liquid-glass/glass-input";
import { GlassToaster, toast as glassToast } from "@/components/liquid-glass/glass-toast";
import {
  InstallCommandModal,
  LoginModal,
  NodeFormModal,
  ProbeModal,
} from "./components/Modals";
import { NodeCard } from "./components/NodeCard";
import { Sidebar, type TabId } from "./components/Sidebar";
import { LeafSegmentedControl } from "./components/ui-moments/LeafSegmentedControl";
import { RollingNumber } from "./components/ui-moments/RollingNumber";
import { COMMAND_BAR_OPTICS, GATE_CARD_OPTICS, HOST_CARD_OPTICS } from "./lib/glassOptics";

const BillingView = lazy(() => import("./components/BillingView").then((m) => ({ default: m.BillingView })));
const ContainersView = lazy(() => import("./components/ContainersView").then((m) => ({ default: m.ContainersView })));
const NodeDetailPage = lazy(() => import("./components/NodeDetailPage").then((m) => ({ default: m.NodeDetailPage })));
const ProbesView = lazy(() => import("./components/ProbesView").then((m) => ({ default: m.ProbesView })));
const RulesEmbedView = lazy(() => import("./components/RulesEmbedView").then((m) => ({ default: m.RulesEmbedView })));
const SettingsPage = lazy(() => import("./components/SettingsPage").then((m) => ({ default: m.SettingsPage })));
const TeamView = lazy(() => import("./components/TeamView").then((m) => ({ default: m.TeamView })));

type StatusFilter = "all" | "online" | "warn" | "offline";

const CURRENCY_CYCLE: Record<CurrencyCode, CurrencyCode> = {
  CNY: "USD",
  USD: "EUR",
  EUR: "CNY",
};

const TAB_TITLES: Record<TabId, string> = {
  overview: "主机总览",
  probes: "网络与拨测",
  containers: "容器进程",
  billing: "资产与账单",
  team: "团队与订阅",
  rules: "规则与节点",
  settings: "偏好设置",
};

const STATUS_OPTIONS: ReadonlyArray<{ id: StatusFilter; label: string }> = [
  { id: "all", label: "全部" },
  { id: "online", label: "在线" },
  { id: "warn", label: "预警" },
  { id: "offline", label: "离线" },
];

const VALID_TABS: ReadonlySet<TabId> = new Set([
  "overview",
  "probes",
  "containers",
  "billing",
  "team",
  "rules",
  "settings",
]);

function parseHashRoute(): { tab: TabId; nodeId: string | null } {
  try {
    const raw = window.location.hash.replace(/^#\/?/, "");
    if (!raw) return { tab: "overview", nodeId: null };
    if (raw.startsWith("host/")) {
      const id = decodeURIComponent(raw.slice(5));
      if (id) return { tab: "overview", nodeId: id };
    }
    if (VALID_TABS.has(raw as TabId)) {
      return { tab: raw as TabId, nodeId: null };
    }
  } catch {
    // ignore malformed hash
  }
  return { tab: "overview", nodeId: null };
}

export function App() {
  const initialRoute = useMemo(() => parseHashRoute(), []);
  const [tab, setTab] = useState<TabId>(initialRoute.tab);
  const [sidebarCollapsed, setSidebarCollapsed] = useState<boolean>(() => {
    try {
      return localStorage.getItem("pulsevps_sidebar_collapsed") === "1";
    } catch {
      return false;
    }
  });
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [viewMode, setViewMode] = useState<"grid" | "table">("grid");
  const [search, setSearch] = useState("");
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all");
  const [regionFilter, setRegionFilter] = useState("all");

  const [liveData, setLiveData] = useState<BootstrapResponse | null>(null);
  const [liveError, setLiveError] = useState<string>("");
  const [refreshingLive, setRefreshingLive] = useState(false);
  const [wsConnected, setWsConnected] = useState(false);
  const [wsReconnectSeq, setWsReconnectSeq] = useState(0);
  const [wsPaused, setWsPaused] = useState(false);
  const [currencyOverride, setCurrencyOverride] = useState<CurrencyCode | null>(null);
  const [speedUnit, setSpeedUnit] = useState<SpeedUnit>(() => {
    try {
      return localStorage.getItem("prism_speed_unit") === "bits" ? "bits" : "bytes";
    } catch {
      return "bytes";
    }
  });

  const toggleSpeedUnit = useCallback(() => {
    setSpeedUnit((prev) => {
      const next: SpeedUnit = prev === "bytes" ? "bits" : "bytes";
      try {
        localStorage.setItem("prism_speed_unit", next);
      } catch {
        // ignore storage errors
      }
      return next;
    });
  }, []);

  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(initialRoute.nodeId);
  const [loginOpen, setLoginOpen] = useState(false);
  const [gatePassword, setGatePassword] = useState("");
  const [gateShowPwd, setGateShowPwd] = useState(false);
  const [gateBusy, setGateBusy] = useState(false);
  const [gateError, setGateError] = useState("");
  const [nodeFormOpen, setNodeFormOpen] = useState(false);
  const [editingNode, setEditingNode] = useState<NodeDto | null>(null);
  const [installModal, setInstallModal] = useState<{ node: NodeDto; rawToken: string | null } | null>(null);
  const [probeModalOpen, setProbeModalOpen] = useState(false);
  const [confirmState, setConfirmState] = useState<ConfirmDialogState | null>(null);
  const [runningProbes, setRunningProbes] = useState(false);
  const [rotatingToken, setRotatingToken] = useState(false);

  const [availability, setAvailability] = useState<AvailabilityResponse | null>(null);

  const mainScrollRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    setGlassTempo("quick");
  }, []);

  const navigateTab = useCallback((nextTab: TabId) => {
    setSelectedNodeId(null);
    setTab(nextTab);
    const nextHash = nextTab === "overview" ? "#/" : `#/${nextTab}`;
    if (window.location.hash !== nextHash) {
      window.location.hash = nextHash;
    }
    mainScrollRef.current?.scrollTo({ top: 0 });
  }, []);

  const openNodePage = useCallback((nodeId: string) => {
    setSelectedNodeId(nodeId);
    const nextHash = `#/host/${encodeURIComponent(nodeId)}`;
    if (window.location.hash !== nextHash) {
      window.location.hash = nextHash;
    }
    mainScrollRef.current?.scrollTo({ top: 0 });
  }, []);

  useEffect(() => {
    const onHashChange = () => {
      const parsed = parseHashRoute();
      if (parsed.nodeId) {
        setSelectedNodeId(parsed.nodeId);
      } else {
        setSelectedNodeId(null);
        setTab(parsed.tab);
      }
      mainScrollRef.current?.scrollTo({ top: 0 });
    };
    window.addEventListener("hashchange", onHashChange);
    return () => window.removeEventListener("hashchange", onHashChange);
  }, []);

  const showToast = useCallback((text: string, tone: "normal" | "error" = "normal") => {
    if (tone === "error") {
      glassToast.error(text);
    } else {
      glassToast.success(text);
    }
  }, []);

  useEffect(() => {
    document.documentElement.classList.remove("dark");
    try {
      // Theme picker was removed; drop the stale preference left by earlier builds.
      localStorage.removeItem("pulsevps_shader_v2");
    } catch {
      // ignore
    }
  }, []);

  const toggleSidebarCollapsed = useCallback(() => {
    setSidebarCollapsed((prev) => {
      const next = !prev;
      try {
        localStorage.setItem("pulsevps_sidebar_collapsed", next ? "1" : "0");
      } catch {
        // ignore
      }
      return next;
    });
  }, []);

  const loadLive = useCallback(async (manual = false) => {
    if (manual) setRefreshingLive(true);
    try {
      const res = await api.fetchBootstrap();
      setLiveData(res);
      setLiveError("");
    } catch (err) {
      setLiveError(err instanceof Error ? err.message : "连接后端失败");
    } finally {
      if (manual) setRefreshingLive(false);
    }
  }, []);

  // Fetch once on boot so live count is always known
  useEffect(() => {
    loadLive();
  }, [loadLive]);

  const canStreamLive = liveData !== null && !liveData.requiresAuth;

  // Pause background WebSocket streaming after 30s hidden via visibilitychange ONLY
  // (never window.blur, because focusing inside the embedded rules iframe blurs the parent window).
  useEffect(() => {
    let pauseTimer: number | null = null;
    const onVisibility = () => {
      if (document.hidden) {
        if (pauseTimer === null) {
          pauseTimer = window.setTimeout(() => {
            pauseTimer = null;
            if (document.hidden) setWsPaused(true);
          }, 30_000);
        }
      } else {
        if (pauseTimer !== null) {
          window.clearTimeout(pauseTimer);
          pauseTimer = null;
        }
        setWsPaused(false);
      }
    };
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      if (pauseTimer !== null) window.clearTimeout(pauseTimer);
    };
  }, []);

  // WebSocket real-time streaming with automatic reconnect (falls back to HTTP polling if unavailable)
  useEffect(() => {
    if (!canStreamLive || wsPaused) {
      setWsConnected(false);
      return;
    }
    let closed = false;
    let ws: WebSocket | null = null;
    let retryTimer: number | null = null;
    let attempt = 0;

    const connect = () => {
      if (closed) return;
      try {
        ws = new WebSocket(api.buildWebSocketUrl());
      } catch {
        setWsConnected(false);
        return;
      }
      ws.onopen = () => {
        attempt = 0;
        setWsConnected(true);
        setLiveError("");
      };
      ws.onmessage = (ev) => {
        try {
          const parsed = JSON.parse(ev.data) as { type?: string; data?: BootstrapResponse };
          if (parsed.type === "bootstrap" && parsed.data) {
            setLiveData(parsed.data);
            setLiveError("");
          }
        } catch {
          // ignore malformed frames
        }
      };
      ws.onerror = () => {
        ws?.close();
      };
      ws.onclose = () => {
        setWsConnected(false);
        if (closed) return;
        const delay = Math.min(15_000, 1500 * Math.pow(1.6, attempt++));
        retryTimer = window.setTimeout(connect, delay);
      };
    };

    connect();
    return () => {
      closed = true;
      if (retryTimer !== null) window.clearTimeout(retryTimer);
      ws?.close();
    };
  }, [canStreamLive, wsPaused, wsReconnectSeq]);

  // Fallback HTTP polling ONLY when WebSocket is disconnected, visible, and authorized
  useEffect(() => {
    if (wsConnected || wsPaused || !canStreamLive) return;
    const onVisibility = () => {
      if (!document.hidden) loadLive();
    };
    document.addEventListener("visibilitychange", onVisibility);
    const id = window.setInterval(() => {
      if (!document.hidden) loadLive();
    }, 10_000);
    return () => {
      document.removeEventListener("visibilitychange", onVisibility);
      window.clearInterval(id);
    };
  }, [wsConnected, wsPaused, canStreamLive, loadLive]);

  // Global keyboard shortcuts (1-4 switch views, / focus search, r refresh)
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.metaKey || e.ctrlKey || e.altKey) return;
      const target = e.target as HTMLElement | null;
      const tag = target?.tagName;
      if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT" || target?.isContentEditable) return;
      if (
        loginOpen ||
        nodeFormOpen ||
        probeModalOpen ||
        !!installModal ||
        !!confirmState
      ) {
        return;
      }
      if (e.key === "Escape" && selectedNodeId) {
        navigateTab(tab);
      } else if (e.key === "1") navigateTab("overview");
      else if (e.key === "2") navigateTab("probes");
      else if (e.key === "3") navigateTab("containers");
      else if (e.key === "4") navigateTab("billing");
      else if (e.key === "5" && liveData?.authenticated) navigateTab("team");
      else if (e.key === "6" && liveData?.authenticated) navigateTab("rules");
      else if (e.key === "/" && tab === "overview" && !selectedNodeId) {
        e.preventDefault();
        (document.getElementById("prism-host-search") as HTMLInputElement | null)?.focus();
      } else if (e.key === "r") {
        loadLive(true);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [loginOpen, nodeFormOpen, probeModalOpen, installModal, confirmState, selectedNodeId, tab, navigateTab, loadLive, liveData?.authenticated]);

  // Per-day availability changes slowly and is a heavier read than the live feed, so it is fetched
  // on its own and refreshed every five minutes. Host cards, host pages and site rows draw it.
  const loadAvailability = useCallback(async () => {
    try {
      setAvailability(await api.fetchAvailability(90));
    } catch {
      // The strips keep their last data (or stay as placeholders); the next refresh tries again.
    }
  }, []);
  useEffect(() => {
    if (!canStreamLive) return;
    void loadAvailability();
    const id = window.setInterval(() => void loadAvailability(), 5 * 60_000);
    return () => window.clearInterval(id);
  }, [canStreamLive, loadAvailability]);

  const activeData: BootstrapResponse = liveData ?? {
    settings: {
      siteTitle: "Prism",
      siteDomain: "vps.ydiws.xyz",
      publicAccess: "masked",
      displayCurrency: "CNY",
    },
    authenticated: false,
    serverTime: Date.now(),
    nodes: [],
    probeTargets: [],
    edgeProbeHistory: {},
  };

  useEffect(() => {
    document.title = activeData.settings.siteTitle || "Prism";
  }, [activeData.settings.siteTitle]);

  const displayCurrency = currencyOverride ?? activeData.settings.displayCurrency;
  const selectedNode = activeData.nodes.find((n) => n.id === selectedNodeId) ?? null;

  const regions = useMemo(() => {
    return Array.from(new Set(activeData.nodes.map((n) => n.region).filter(Boolean)));
  }, [activeData.nodes]);

  const filteredNodes = useMemo(() => {
    return activeData.nodes.filter((n) => {
      const isWarn = isNodeWarning(n);

      if (statusFilter === "online" && !n.online) return false;
      if (statusFilter === "offline" && n.online) return false;
      if (statusFilter === "warn" && !isWarn) return false;
      if (regionFilter !== "all" && n.region !== regionFilter) return false;

      if (search.trim()) {
        const q = search.trim().toLowerCase();
        const hay = `${n.name} ${n.provider} ${n.region} ${n.ip} ${n.tags.join(" ")}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
  }, [activeData.nodes, statusFilter, regionFilter, search]);

  const hasOverviewFilters = search.trim() !== "" || statusFilter !== "all" || regionFilter !== "all";
  const resetOverviewFilters = () => {
    setSearch("");
    setStatusFilter("all");
    setRegionFilter("all");
  };

  const totalNodes = activeData.nodes.length;
  const onlineNodes = activeData.nodes.filter((n) => n.online).length;
  const totalRxSpeed = activeData.nodes.reduce((s, n) => s + n.netRxSpeed, 0);
  const totalTxSpeed = activeData.nodes.reduce((s, n) => s + n.netTxSpeed, 0);
  const totalMonthTraffic = activeData.nodes.reduce((s, n) => s + n.trafficUsedBytes, 0);

  const edgeTargets = activeData.probeTargets.filter((t) => t.type === "http_edge");
  const allEdgeRecords = edgeTargets.flatMap((t) => activeData.edgeProbeHistory[t.id] ?? []);
  const edgeOkNum =
    allEdgeRecords.length > 0
      ? (allEdgeRecords.filter((r) => r.ok).length / allEdgeRecords.length) * 100
      : 100;
  const edgeOkPct = edgeOkNum.toFixed(1);
  const anyLatestEdgeDown = edgeTargets.some((t) => {
    const list = activeData.edgeProbeHistory[t.id] ?? [];
    return list.length > 0 && !list[list.length - 1].ok;
  });
  const edgeStatusColor =
    anyLatestEdgeDown || edgeOkNum < 95 ? "#FF3B30" : edgeOkNum < 99.5 ? "#FF9500" : "#34C759";
  const edgeStatusLabel =
    anyLatestEdgeDown || edgeOkNum < 95 ? "边缘探测异常" : edgeOkNum < 99.5 ? "边缘存在波动" : "边缘探测正常";

  const nodeLatencySamples = activeData.nodes.flatMap((n) => n.nodeProbes.filter((p) => p.ok).map((p) => p.latencyMs));
  const avgNodeLatency =
    nodeLatencySamples.length > 0
      ? Math.round(nodeLatencySamples.reduce((a, b) => a + b, 0) / nodeLatencySamples.length)
      : null;

  const monthlyCost = activeData.nodes.reduce((s, n) => {
    return s + convertCurrency(normalizeMonthlyAmount(n.price, n.billingCycle), n.currency, displayCurrency);
  }, 0);
  const soonestExpiry = activeData.nodes
    .map((n) => ({ name: n.name, days: daysUntil(n.expireDate) }))
    .filter((x): x is { name: string; days: number } => x.days !== null)
    .sort((a, b) => a.days - b.days)[0];

  /* Admin Action Handlers with unified 401 & error recovery */
  const handleAdminError = useCallback(
    (err: unknown, fallback: string) => {
      if (err instanceof api.ApiError && err.status === 401) {
        api.setStoredToken(null);
        loadLive();
        setLoginOpen(true);
        showToast("管理员登录已失效，请重新登录", "error");
        return;
      }
      const msg = err instanceof Error ? err.message : fallback;
      showToast(msg, "error");
    },
    [loadLive, showToast],
  );

  const handleLogin = async (password: string) => {
    await api.loginAdmin(password);
    await loadLive();
    setWsReconnectSeq((n) => n + 1);
    showToast("已登录管理员后台");
  };

  const handleLogout = () => {
    api.setStoredToken(null);
    loadLive();
    setWsReconnectSeq((n) => n + 1);
    showToast("已退出登录");
  };

  const handleSaveNode = async (payload: NodeUpsertPayload, id?: string) => {
    try {
      if (id) {
        await api.updateNode(id, payload);
        await loadLive();
        showToast("节点已更新");
      } else {
        const created = await api.createNode(payload);
        await loadLive();
        setInstallModal({ node: created.node, rawToken: created.rawToken });
        showToast("节点已创建");
      }
    } catch (err) {
      handleAdminError(err, "保存节点失败");
      throw err;
    }
  };

  const requestDeleteNode = (node: NodeDto) => {
    setConfirmState({
      title: `删除主机「${node.name}」？`,
      description: "将从数据库永久清除该主机的配置、月流量账本与历史采样曲线。VPS 上仍在运行的 Agent 需手动停止或卸载。",
      confirmLabel: "确认删除",
      tone: "danger",
      onConfirm: async () => {
        try {
          await api.deleteNode(node.id);
          setSelectedNodeId(null);
          await loadLive();
          showToast(`已删除主机 ${node.name}`);
        } catch (err) {
          handleAdminError(err, "删除主机失败");
          throw err;
        }
      },
    });
  };

  const requestRotateToken = (node: NodeDto) => {
    setConfirmState({
      title: `重置「${node.name}」的 Agent Token？`,
      description: "重置后旧 Token 会立即失效，该主机当前正在运行的 Agent 将立刻断开上报，直到你用新命令重新部署。",
      confirmLabel: "确认重置 Token",
      tone: "danger",
      onConfirm: async () => {
        setRotatingToken(true);
        try {
          const res = await api.rotateNodeToken(node.id);
          setInstallModal({ node, rawToken: res.rawToken });
          showToast("已生成新 Token，请尽快更新 VPS 上的 Agent");
        } catch (err) {
          handleAdminError(err, "重置 Token 失败");
          throw err;
        } finally {
          setRotatingToken(false);
        }
      },
    });
  };

  const handleRunProbes = async () => {
    setRunningProbes(true);
    try {
      const res = await api.runProbesNow();
      await loadLive();
      showToast(`已完成 ${res.checked} 项边缘拨测`);
    } catch (err) {
      handleAdminError(err, "触发拨测失败");
    } finally {
      setRunningProbes(false);
    }
  };

  const handleCreateProbe = async (payload: {
    name: string;
    type: ProbeType;
    target: string;
    expectedStatus: number;
  }) => {
    try {
      await api.createProbe(payload);
      await loadLive();
      showToast("已添加拨测目标");
    } catch (err) {
      handleAdminError(err, "添加拨测目标失败");
      throw err;
    }
  };

  const requestDeleteProbe = (target: ProbeTargetDto) => {
    setConfirmState({
      title: `删除拨测目标「${target.name}」？`,
      description: `删除后将停止探测 ${target.target} 并移除其可用性记录，操作不可恢复。`,
      confirmLabel: "确认删除",
      tone: "danger",
      onConfirm: async () => {
        try {
          await api.deleteProbe(target.id);
          await loadLive();
          showToast(`已删除拨测目标 ${target.name}`);
        } catch (err) {
          handleAdminError(err, "删除拨测目标失败");
          throw err;
        }
      },
    });
  };

  const handleSaveSettings = async (payload: Partial<SettingsDto>) => {
    try {
      await api.updateSettings(payload);
      await loadLive();
      showToast("偏好设置已存储");
    } catch (err) {
      handleAdminError(err, "保存设置失败");
      throw err;
    }
  };

  const handleChangePassword = async (currentPassword: string, newPassword: string) => {
    try {
      await api.changeAdminPassword(currentPassword, newPassword);
      setWsReconnectSeq((n) => n + 1);
      showToast("管理员密码已更新，其他设备会话已失效");
    } catch (err) {
      handleAdminError(err, "修改管理员密码失败");
      throw err;
    }
  };

  const allOnline = totalNodes > 0 && onlineNodes === totalNodes;
  const anyWarning = activeData.nodes.some(isNodeWarning);
  const fleetDotColor =
    totalNodes === 0 ? "#8e8e93" : onlineNodes === 0 ? "#FF3B30" : !allOnline || anyWarning ? "#FF9500" : "#34C759";
  const isAuthenticatedLive = Boolean(liveData?.authenticated);

  const handleGateLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!gatePassword.trim()) return;
    setGateBusy(true);
    setGateError("");
    try {
      await handleLogin(gatePassword);
      setGatePassword("");
    } catch (err) {
      setGateError(err instanceof Error ? err.message : "管理密码错误");
    } finally {
      setGateBusy(false);
    }
  };

  if (liveData === null && !liveError) {
    return (
      <div className="relative flex h-dvh w-full items-center justify-center overflow-hidden text-[#1d1d1f]">
        <AmbientShader />
        <GlassCard
          role="status"
          aria-label="加载中"
          tint={0.44}
          blur={16}
          optics={GATE_CARD_OPTICS}
          className="relative z-10 inline-flex items-center gap-3 rounded-full px-5 py-3 text-[13.5px] font-medium text-slate-800"
        >
          <BrandMark size={24} />
          <RefreshCw className="h-4 w-4 animate-spin text-[#0052b8]" aria-hidden="true" />
          <span>正在连接控制台…</span>
        </GlassCard>
      </div>
    );
  }

  if (liveData?.requiresAuth && !liveData.authenticated) {
    return (
      <div className="relative flex h-dvh w-full items-center justify-center overflow-hidden px-4 text-[#111827]">
        <AmbientShader />
        <GlassToaster side="top" align="end" title="通知" labels={{ less: "收起", clear: "清空" }} />
        <GlassCard
          role="main"
          tint={0.42}
          blur={16}
          optics={GATE_CARD_OPTICS}
          className="relative z-10 w-full max-w-[404px] rounded-[30px] p-7 sm:p-8"
        >
          <GlassBadge tint={0.45} className="absolute -top-2.5 right-6 bg-[#2e55ac] text-white" dotColor="#dbeafe">
            私密访问
          </GlassBadge>

          <div className="flex flex-col items-center text-center">
            <BrandMark size={52} />
            <h1 className="mt-4 text-[21px] font-semibold tracking-[-0.025em] text-slate-900">
              {activeData.settings.siteTitle || "Prism"}
            </h1>
            <p className="mt-1.5 text-[13.5px] text-slate-700">
              私密监控控制台 · 请输入管理员密码继续
            </p>
          </div>

          <form onSubmit={handleGateLogin} className="mt-6 space-y-3.5">
            <label className="block">
              <span className="sr-only">管理员密码</span>
              <GlassInput
                size="lg"
                type={gateShowPwd ? "text" : "password"}
                autoFocus
                autoComplete="current-password"
                value={gatePassword}
                onValueChange={(next) => setGatePassword(next)}
                clearable={false}
                placeholder="输入管理员密码"
                tint={0.62}
                blur={6}
                className="w-full"
                end={
                  <button
                    type="button"
                    onClick={() => setGateShowPwd((v) => !v)}
                    aria-label={gateShowPwd ? "隐藏密码" : "显示密码"}
                    className="flex h-8 w-8 items-center justify-center rounded-full text-slate-700 transition hover:bg-slate-900/[0.06] hover:text-slate-900"
                  >
                    {gateShowPwd ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}
                  </button>
                }
              />
            </label>

            {gateError && (
              <div
                role="alert"
                className="rounded-2xl border border-rose-600/20 bg-rose-50/90 px-3.5 py-2 text-[12.5px] font-medium text-rose-800"
              >
                {gateError}
              </div>
            )}

            <GlassButton
              type="submit"
              material="clear"
              tint={0.44}
              size="lg"
              disabled={gateBusy || !gatePassword.trim()}
              icon={<Lock className="text-[#2e55ac]" />}
              iconPosition="start"
              className="w-full text-slate-900"
            >
              {gateBusy ? "正在验证…" : "解锁控制台"}
            </GlassButton>
          </form>

          <p className="mt-5 text-center text-[11.5px] text-slate-600">
            独立自托管 · 会话令牌加密保护
          </p>

          <div className="mt-4 border-t border-white/50 pt-3.5 text-center text-[12px] text-slate-700">
            公司员工自助领取 VPN 订阅？{" "}
            <a href="/me" className="font-medium text-[#0052b8] underline-offset-4 transition hover:underline">
              前往 /me 使用 Lark 登录 →
            </a>
          </div>
        </GlassCard>
      </div>
    );
  }

  return (
    <div className="relative flex h-dvh w-full overflow-hidden text-[#1d1d1f]">
      {/* Single diffused mesh-gradient backdrop */}
      <AmbientShader />

      {/* Left Persistent Admin Console Sidebar (locked full height, never scrolls with main workspace) */}
      <Sidebar
        siteTitle={activeData.settings.siteTitle}
        siteDomain={activeData.settings.siteDomain}
        tab={tab}
        onChangeTab={navigateTab}
        nodes={activeData.nodes}
        selectedNodeId={selectedNodeId}
        onSelectNode={openNodePage}
        quickLinks={activeData.settings.quickLinks ?? []}
        probeCount={activeData.probeTargets.length}
        fleetDotColor={fleetDotColor}
        authenticated={isAuthenticatedLive}
        collapsed={sidebarCollapsed}
        onToggleCollapse={toggleSidebarCollapsed}
        mobileOpen={mobileNavOpen}
        onCloseMobile={() => setMobileNavOpen(false)}
        onOpenLogin={() => setLoginOpen(true)}
        onLogout={handleLogout}
        onAddNode={() => {
          setEditingNode(null);
          setNodeFormOpen(true);
        }}
      />

      {/* Right Full-Width Locked Workspace Column */}
      <div className="relative z-10 flex h-full min-w-0 flex-1 flex-col overflow-hidden">
        {/* Transparent workspace header: title sits straight on the canvas, no bar to meet the rail */}
        <header className="z-20 flex h-[72px] shrink-0 items-center justify-between gap-3 px-4 pt-3 sm:px-6 lg:px-7">
          <div className="flex min-w-0 items-center gap-2.5">
            <GlassButton
              material="clear"
              tint={0.48}
              size="sm"
              onClick={() => setMobileNavOpen(true)}
              aria-label="打开导航菜单"
              className="h-9! w-9! px-0! lg:hidden"
            >
              <Menu className="h-4 w-4" />
            </GlassButton>

            {selectedNode ? (
              <div className="flex min-w-0 items-center gap-2">
                <GlassButton
                  material="clear"
                  tint={0.48}
                  size="sm"
                  onClick={() => navigateTab(tab)}
                  icon={<ArrowLeft />}
                  iconPosition="start"
                  className="px-3! text-[12.5px]!"
                >
                  <span className="hidden sm:inline">{TAB_TITLES[tab]}</span>
                </GlassButton>
                <span aria-hidden="true" className="ink-3 opacity-60">/</span>
                <span aria-hidden="true" className="text-[16px] leading-none">{selectedNode.flag || "🌐"}</span>
                <h1 className="truncate text-[18px] font-semibold tracking-[-0.02em] text-[#1d1d1f] sm:text-[19px]">
                  {selectedNode.name}
                </h1>
              </div>
            ) : (
              <>
                <h1 className="truncate text-[19px] font-semibold tracking-[-0.025em] text-[#1d1d1f] sm:text-[20px]">
                  {TAB_TITLES[tab]}
                </h1>
                <div className="ink-2 hidden items-center gap-2 pl-2 text-[12.5px] md:flex">
                  <span className="apple-nums">
                    {onlineNodes} / {totalNodes} 在线
                  </span>
                  <span aria-hidden="true" className="opacity-45">·</span>
                  <span className="apple-nums">本月 {formatBytes(totalMonthTraffic, 1)}</span>
                  <span aria-hidden="true" className="opacity-45">·</span>
                  {wsConnected ? (
                    <span className="inline-flex items-center gap-1.5 font-medium">
                      <span
                        aria-hidden="true"
                        className="h-[7px] w-[7px] rounded-full bg-[#1fb955] shadow-[0_0_0_2px_rgba(255,255,255,0.55)]"
                      />
                      实时推送
                    </span>
                  ) : (
                    activeData.serverTime > 0 && (
                      <span className="apple-nums">
                        同步于 {formatRelativeTime(activeData.serverTime)}
                      </span>
                    )
                  )}
                </div>
              </>
            )}
          </div>

          <div className="flex shrink-0 items-center gap-2">
            {!(tab === "team" || tab === "rules") ? (
              <GlassButtonGroup
                size="md"
                material="clear"
                tint={0.48}
                aria-label="控制台快捷操作"
              >
                <GlassButtonGroupItem
                  onClick={() => loadLive(true)}
                  disabled={refreshingLive}
                  aria-label="手动刷新实时数据"
                  title="手动刷新实时数据 (快捷键 R)"
                  className="text-[13px] font-medium text-slate-900"
                >
                  <RefreshCw className={refreshingLive ? "animate-spin text-[#0052b8]" : "opacity-80"} aria-hidden="true" />
                  <span className="hidden sm:inline">刷新</span>
                </GlassButtonGroupItem>

                <GlassButtonGroupSeparator />

                {isAuthenticatedLive ? (
                  <GlassButtonGroupItem
                    onClick={() => {
                      setEditingNode(null);
                      setNodeFormOpen(true);
                    }}
                    className="text-[13px] font-semibold text-slate-900"
                  >
                    <Plus className="text-[#0052b8]" aria-hidden="true" />
                    <span>添加主机</span>
                  </GlassButtonGroupItem>
                ) : (
                  <GlassButtonGroupItem
                    onClick={() => setLoginOpen(true)}
                    className="text-[13px] font-semibold text-[#0052b8]"
                  >
                    <Lock aria-hidden="true" />
                    <span>登录</span>
                  </GlassButtonGroupItem>
                )}
              </GlassButtonGroup>
            ) : (
              !isAuthenticatedLive && (
                <GlassButton
                  material="clear"
                  tint={0.48}
                  size="md"
                  onClick={() => setLoginOpen(true)}
                  icon={<Lock />}
                  iconPosition="start"
                  className="text-[#0052b8]"
                >
                  登录
                </GlassButton>
              )
            )}
          </div>
        </header>

        {/* Soft edge where the scroll pane is clipped under the header (header is 72px tall) */}
        {!(tab === "rules" && !selectedNode && isAuthenticatedLive) && (
          <div aria-hidden="true" className="scroll-edge-blur pointer-events-none absolute top-[58px] right-0 left-0 z-10 h-[30px]" />
        )}

        {/* The ONLY Scrollable Pane (sidebar & topbar remain 100% locked!) */}
        <main
          ref={mainScrollRef}
          className={
            tab === "rules" && !selectedNode && isAuthenticatedLive
              ? "flex min-h-0 flex-1 flex-col overflow-hidden p-0"
              : "min-h-0 flex-1 overflow-y-auto overscroll-contain space-y-5 px-4 pt-4 pb-6 sm:px-6 lg:space-y-6 lg:px-7 lg:pt-5 lg:pb-7"
          }
        >
        {liveError && (
          <GlassCard
            role="alert"
            tint={0.5}
            blur={16}
            optics={COMMAND_BAR_OPTICS}
            className="flex flex-wrap items-center justify-between gap-3 rounded-[20px] px-4 py-3 text-[13px] font-medium text-[#b91c1c]"
          >
            <span>无法连接监控后端（{liveError}）</span>
            <GlassButton
              material="clear"
              tint={0.5}
              size="sm"
              onClick={() => loadLive(true)}
              className="text-slate-900"
            >
              重试连接
            </GlassButton>
          </GlassCard>
        )}

        {activeData.requiresAuth ? (
          <GlassCard
            tint={0.44}
            blur={16}
            optics={GATE_CARD_OPTICS}
            className="mx-auto my-12 max-w-md rounded-[28px] p-8 text-center"
          >
            <Lock className="mx-auto h-7 w-7 text-[#0052b8]" />
            <h2 className="mt-3 text-[17px] font-semibold text-slate-900">已开启私密访问</h2>
            <p className="mt-1 text-[13px] text-slate-700">请登录管理员账号查看主机监控与账单信息。</p>
            <div className="mt-5 flex justify-center">
              <GlassButton
                material="clear"
                tint={0.46}
                size="md"
                onClick={() => setLoginOpen(true)}
                className="text-slate-900"
              >
                立即登录
              </GlassButton>
            </div>
          </GlassCard>
        ) : (
          <Suspense
            fallback={
              <div className="flex min-h-[40vh] items-center justify-center text-[13px] font-medium text-[#3d4350]">
                正在加载模块…
              </div>
            }
          >
            {selectedNode ? (
              <NodeDetailPage
                node={selectedNode}
                availability={availability}
                now={activeData.serverTime || Date.now()}
                authenticated={activeData.authenticated}
                speedUnit={speedUnit}
                onToggleSpeedUnit={toggleSpeedUnit}
                onEdit={(n) => {
                  setEditingNode(n);
                  setNodeFormOpen(true);
                }}
                onInstallCmd={(n) => setInstallModal({ node: n, rawToken: null })}
                onDelete={requestDeleteNode}
              />
            ) : (
              <>
                {tab === "overview" && (
              <>
                {/* Sculpted Liquid Glass command bar: one-line fleet status strip on top, unified 40px Liquid Glass controls below */}
                <GlassCard
                  role="region"
                  aria-label="舰队状态与筛选"
                  tint={0.42}
                  blur={16}
                  optics={COMMAND_BAR_OPTICS}
                  className="relative z-20 rounded-[24px] px-4 py-3.5 sm:px-5"
                >
                  <div className="mb-3 flex flex-wrap items-center gap-x-7 gap-y-1.5 border-b border-slate-900/[0.06] px-0.5 pb-3 text-[12.5px]">
                    <div className="flex items-baseline gap-1.5 whitespace-nowrap">
                      <span className="font-medium text-[#414d61]">节点</span>
                      <span className="apple-nums text-[14px] font-semibold text-[#111827]">
                        <RollingNumber value={String(onlineNodes)} /> / {totalNodes} 在线
                      </span>
                      {totalNodes > 0 && !allOnline && (
                        <span className="font-medium text-[#c41e14]">{totalNodes - onlineNodes} 台离线</span>
                      )}
                    </div>

                    <div className="flex items-baseline gap-2 whitespace-nowrap">
                      <span className="font-medium text-[#414d61]">带宽</span>
                      <span className="font-mono-num text-[13.5px] font-semibold text-[#0052b8]">↓ {formatRate(totalRxSpeed, speedUnit)}</span>
                      <span className="font-mono-num text-[13.5px] font-semibold text-[#156230]">↑ {formatRate(totalTxSpeed, speedUnit)}</span>
                      <button
                        type="button"
                        onClick={toggleSpeedUnit}
                        aria-label={`切换速率单位，当前 ${speedUnit === "bits" ? "Mbps" : "MB/s"}`}
                        title="点击全局切换 MB/s 与 Mbps"
                        className="inline-flex h-5 items-center self-center rounded-[7px] bg-white/55 px-1.5 font-mono-num text-[10.5px] font-semibold text-[#334155] ring-1 ring-white/75 transition hover:bg-white/80"
                      >
                        {speedUnit === "bits" ? "bps" : "B/s"}
                      </button>
                    </div>

                    <div className="flex items-baseline gap-1.5 whitespace-nowrap" title={edgeStatusLabel}>
                      <span
                        aria-hidden="true"
                        className="inline-block h-2 w-2 self-center rounded-full"
                        style={{ backgroundColor: edgeStatusColor, boxShadow: `0 0 0 3px ${edgeStatusColor}24` }}
                      />
                      <span className="font-medium text-[#414d61]">边缘</span>
                      <span className="apple-nums text-[14px] font-semibold text-[#111827]">
                        <RollingNumber value={`${edgeOkPct}%`} />
                      </span>
                      {avgNodeLatency !== null && (
                        <span className="text-[#3f4859]">
                          均延 <RollingNumber value={`${avgNodeLatency}`} /> ms
                        </span>
                      )}
                    </div>

                    <div className="flex min-w-0 items-baseline gap-1.5 whitespace-nowrap">
                      <span className="font-medium text-[#414d61]">本月</span>
                      <span className="apple-nums text-[14px] font-semibold text-[#111827]">
                        <RollingNumber value={formatCurrency(monthlyCost, displayCurrency)} />
                      </span>
                      <button
                        type="button"
                        onClick={() => setCurrencyOverride(CURRENCY_CYCLE[displayCurrency])}
                        aria-label={`切换结算货币，当前 ${displayCurrency}`}
                        title="点击切换 CNY / USD / EUR"
                        className="inline-flex h-5 items-center self-center rounded-[7px] bg-white/55 px-1.5 font-mono-num text-[10.5px] font-semibold text-[#334155] ring-1 ring-white/75 transition hover:bg-white/80"
                      >
                        {displayCurrency}
                      </button>
                      {soonestExpiry && (
                        <span className={`truncate ${soonestExpiry.days <= 10 ? "font-medium text-[#9a4500]" : "text-[#3f4859]"}`}>
                          {soonestExpiry.name} {soonestExpiry.days <= 0 ? "已到期" : `${soonestExpiry.days} 天后到期`}
                        </span>
                      )}
                    </div>
                  </div>

                  {/* Unified 40px Liquid Glass filter row: GlassInput (droplet clear), GlassTabs (magnifying lens), GlassSelect (liquid popup) */}
                  <div className="flex flex-wrap items-center gap-2.5">
                    <GlassInput
                      id="prism-host-search"
                      size="md"
                      type="text"
                      value={search}
                      onValueChange={(next) => setSearch(next)}
                      start={<Search aria-hidden="true" />}
                      clearable
                      clearLabel="清除搜索"
                      aria-label="搜索主机、地区或 IP"
                      placeholder="搜索主机、地区或 IP"
                      tint={0.6}
                      blur={6}
                      className="w-full sm:w-64"
                    />

                    <LeafSegmentedControl
                      options={STATUS_OPTIONS}
                      value={statusFilter}
                      onChange={setStatusFilter}
                      ariaLabel="状态筛选"
                      size="md"
                    />

                    {regions.length > 1 && (
                      <GlassSelect
                        value={regionFilter}
                        onChange={setRegionFilter}
                        ariaLabel="按地区筛选主机"
                        options={[
                          { value: "all", label: "全部地区" },
                          ...regions.map((r) => ({ value: r, label: r })),
                        ]}
                      />
                    )}

                    <GlassTabs<"grid" | "table">
                      aria-label="视图切换"
                      size="md"
                      value={viewMode}
                      onValueChange={setViewMode}
                      highlightClassName="bg-white/95 shadow-[0_1px_3px_rgba(15,23,42,0.08)]"
                      className="ml-auto bg-slate-900/[0.065] [&_button:not([aria-checked='true'])]:text-slate-700 [&_button:not([aria-checked='true'])]:hover:text-slate-950"
                      options={[
                        { value: "grid", label: "", icon: <LayoutGrid aria-hidden="true" />, "aria-label": "卡片视图" },
                        { value: "table", label: "", icon: <List aria-hidden="true" />, "aria-label": "列表视图" },
                      ]}
                    />
                  </div>
                </GlassCard>

                {filteredNodes.length === 0 ? (
                  <GlassCard
                    tint={0.44}
                    blur={16}
                    optics={HOST_CARD_OPTICS}
                    className="rounded-[24px] p-10 text-center"
                  >
                    <h2 className="text-[16px] font-semibold text-slate-900">
                      {activeData.nodes.length === 0 ? "暂无已接入主机" : "没有匹配的主机"}
                    </h2>
                    <p className="mt-1.5 text-[13px] text-slate-700">
                      {activeData.nodes.length === 0
                        ? "登录后添加第一台 VPS 并部署 Go Agent，即可开始实时监控。"
                        : "当前搜索词或状态筛选下没有结果。"}
                    </p>
                    <div className="mt-5 flex flex-wrap justify-center gap-2.5">
                      {activeData.nodes.length === 0 ? (
                        <GlassButton
                          material="clear"
                          tint={0.46}
                          size="md"
                          onClick={() =>
                            activeData.authenticated ? (setEditingNode(null), setNodeFormOpen(true)) : setLoginOpen(true)
                          }
                          className="text-slate-900"
                        >
                          {activeData.authenticated ? "添加主机" : "登录并添加主机"}
                        </GlassButton>
                      ) : hasOverviewFilters ? (
                        <GlassButton
                          material="clear"
                          tint={0.46}
                          size="md"
                          onClick={resetOverviewFilters}
                          className="text-slate-900"
                        >
                          重置筛选
                        </GlassButton>
                      ) : null}
                    </div>
                  </GlassCard>
                ) : viewMode === "grid" ? (
                  <div
                    className={`grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3 ${
                      filteredNodes.length >= 4 ? "2xl:grid-cols-4" : ""
                    }`}
                  >
                    {filteredNodes.map((node) => (
                      <NodeCard
                        key={node.id}
                        node={node}
                        availability={availability}
                        speedUnit={speedUnit}
                        onToggleSpeedUnit={toggleSpeedUnit}
                        onSelect={(n) => openNodePage(n.id)}
                      />
                    ))}
                  </div>
                ) : (
                  <GlassCard
                    tint={0.44}
                    blur={16}
                    optics={HOST_CARD_OPTICS}
                    className="rounded-[24px] p-3"
                  >
                    <div className="overflow-x-auto">
                      <table className="w-full text-left text-[12.5px]">
                        <thead className="bg-white/40 text-[12px] text-[#414d61]">
                          <tr>
                            <th className="rounded-l-[12px] px-4 py-2.5 font-medium">主机</th>
                            <th className="px-4 py-2.5 font-medium">状态</th>
                            <th className="px-4 py-2.5 text-right font-medium">CPU</th>
                            <th className="px-4 py-2.5 text-right font-medium">内存</th>
                            <th className="px-4 py-2.5 text-right font-medium">磁盘</th>
                            <th className="px-4 py-2.5 text-right font-medium">下行 / 上行</th>
                            <th className="px-4 py-2.5 text-right font-medium">月流量</th>
                            <th className="rounded-r-[12px] px-4 py-2.5 text-right font-medium">运行</th>
                          </tr>
                        </thead>
                        <tbody>
                          {filteredNodes.map((n) => {
                            const memPct = n.memTotal > 0 ? (n.memUsed / n.memTotal) * 100 : 0;
                            const diskPct = n.diskTotal > 0 ? (n.diskUsed / n.diskTotal) * 100 : 0;
                            const unitBase = n.trafficUnitBase === 1000 ? 1000 : 1024;
                            const warn = isNodeWarning(n);
                            const dotColor = !n.online ? "#FF3B30" : warn ? "#FF9500" : "#34C759";
                            const stateLabel = !n.online
                              ? `离线 (${formatRelativeTime(n.lastSeenAt)})`
                              : warn
                                ? n.cpuUsage >= 85
                                  ? "高负载"
                                  : memPct >= 90
                                    ? "内存预警"
                                    : diskPct >= 90
                                      ? "磁盘预警"
                                      : "配额预警"
                                : "在线";
                            return (
                              <tr
                                key={n.id}
                                tabIndex={0}
                                role="link"
                                aria-label={`查看主机 ${n.name} 详情`}
                                onClick={() => openNodePage(n.id)}
                                onKeyDown={(e) => {
                                  if (e.key === "Enter" || e.key === " ") {
                                    e.preventDefault();
                                    openNodePage(n.id);
                                  }
                                }}
                                className="cursor-pointer transition even:bg-white/22 hover:bg-[#007AFF]/[0.07] focus-visible:bg-[#007AFF]/[0.09]"
                              >
                                <td className="whitespace-nowrap px-4 py-3.5 font-semibold text-[#1d1d1f]">
                                  <span aria-hidden="true">{n.flag} </span>
                                  {n.name}
                                  {n.ip && (
                                    <span className="ml-2 font-mono-num text-[11.5px] font-normal text-[#434a59]">{n.ip}</span>
                                  )}
                                </td>
                                <td className="whitespace-nowrap px-4 py-3.5">
                                  <span
                                    className={`inline-flex items-center gap-1.5 text-[12px] ${
                                      !n.online ? "font-medium text-[#c41e14]" : warn ? "font-semibold text-[#9a4500]" : "text-[#1d1d1f]"
                                    }`}
                                  >
                                    <span aria-hidden="true" className="h-2 w-2 rounded-full" style={{ backgroundColor: dotColor }} />
                                    {stateLabel}
                                  </span>
                                </td>
                                <td className="px-4 py-3.5 text-right font-mono-num">
                                  {n.online ? `${n.cpuUsage.toFixed(1)}%` : "—"}
                                </td>
                                <td className="px-4 py-3.5 text-right font-mono-num">
                                  {n.online ? `${memPct.toFixed(0)}%` : "—"}
                                </td>
                                <td className="px-4 py-3.5 text-right font-mono-num">
                                  {n.online && n.diskTotal > 0 ? `${diskPct.toFixed(0)}%` : "—"}
                                </td>
                                <td className="whitespace-nowrap px-4 py-3.5 text-right font-mono-num text-[#3d4350]">
                                  ↓ {formatRate(n.netRxSpeed, speedUnit)} · ↑ {formatRate(n.netTxSpeed, speedUnit)}
                                </td>
                                <td className="whitespace-nowrap px-4 py-3.5 text-right apple-nums text-[#3d4350]">
                                  {formatBytes(n.trafficUsedBytes, 1, unitBase)} / {n.trafficLimitGb} GB
                                </td>
                                <td className="whitespace-nowrap px-4 py-3.5 text-right font-mono-num text-[#3d4350]">
                                  {n.online ? formatUptime(n.uptime) : "—"}
                                </td>
                              </tr>
                            );
                          })}
                        </tbody>
                      </table>
                    </div>
                  </GlassCard>
                )}
              </>
            )}

            {tab === "probes" && (
              <ProbesView
                nodes={activeData.nodes}
                probeTargets={activeData.probeTargets}
                edgeHistory={activeData.edgeProbeHistory}
                availability={availability}
                authenticated={activeData.authenticated}
                runningProbes={runningProbes}
                onRunNow={handleRunProbes}
                onAddProbe={() => setProbeModalOpen(true)}
                onRequestDeleteProbe={requestDeleteProbe}
                onSelectNode={openNodePage}
              />
            )}

            {tab === "containers" && (
              <ContainersView
                nodes={activeData.nodes}
                onSelectNode={openNodePage}
              />
            )}

            {tab === "billing" && (
              <BillingView
                nodes={activeData.nodes}
                displayCurrency={displayCurrency}
                authenticated={activeData.authenticated}
                onChangeCurrency={(c) => setCurrencyOverride(c)}
                onEditNode={(n) => {
                  setEditingNode(n);
                  setNodeFormOpen(true);
                }}
                onSelectNode={openNodePage}
              />
            )}

            {tab === "team" && (
              isAuthenticatedLive ? (
                <TeamView onToast={showToast} />
              ) : (
                <GlassCard
                  tint={0.44}
                  blur={16}
                  optics={GATE_CARD_OPTICS}
                  className="mx-auto my-12 max-w-md rounded-[28px] p-8 text-center"
                >
                  <Lock className="mx-auto h-7 w-7 text-[#0052b8]" />
                  <h2 className="mt-3 text-[17px] font-semibold text-slate-900">需要管理员权限</h2>
                  <p className="mt-1 text-[13px] text-slate-700">请先登录管理员账号管理团队成员与订阅。</p>
                  <div className="mt-5 flex justify-center">
                    <GlassButton
                      material="clear"
                      tint={0.46}
                      size="md"
                      onClick={() => setLoginOpen(true)}
                      className="text-slate-900"
                    >
                      立即登录
                    </GlassButton>
                  </div>
                </GlassCard>
              )
            )}

            {tab === "rules" && (
              isAuthenticatedLive ? (
                <RulesEmbedView />
              ) : (
                <GlassCard
                  tint={0.44}
                  blur={16}
                  optics={GATE_CARD_OPTICS}
                  className="mx-auto my-12 max-w-md rounded-[28px] p-8 text-center"
                >
                  <Lock className="mx-auto h-7 w-7 text-[#0052b8]" />
                  <h2 className="mt-3 text-[17px] font-semibold text-slate-900">需要管理员权限</h2>
                  <p className="mt-1 text-[13px] text-slate-700">请先登录管理员账号管理节点与分流规则。</p>
                  <div className="mt-5 flex justify-center">
                    <GlassButton
                      material="clear"
                      tint={0.46}
                      size="md"
                      onClick={() => setLoginOpen(true)}
                      className="text-slate-900"
                    >
                      立即登录
                    </GlassButton>
                  </div>
                </GlassCard>
              )
            )}

            {tab === "settings" && (
              <SettingsPage
                settings={activeData.settings}
                liveNodeCount={liveData?.nodes.length ?? 0}
                authenticated={isAuthenticatedLive}
                wsConnected={wsConnected}
                onSave={handleSaveSettings}
                onChangePassword={handleChangePassword}
                onOpenLogin={() => setLoginOpen(true)}
              />
            )}
              </>
            )}
          </Suspense>
        )}
        </main>
      </div>

      {/* Accessible Frosted Dialogs (for brief forms & destructive confirmations only) */}
      <LoginModal open={loginOpen} onClose={() => setLoginOpen(false)} onLogin={handleLogin} />
      <NodeFormModal
        key={editingNode?.id ?? "new"}
        open={nodeFormOpen}
        editing={editingNode}
        onClose={() => setNodeFormOpen(false)}
        onSave={handleSaveNode}
      />
      <InstallCommandModal
        node={installModal?.node ?? null}
        rawToken={installModal?.rawToken ?? null}
        domain={activeData.settings.siteDomain}
        rotatingToken={rotatingToken}
        onClose={() => setInstallModal(null)}
        onRequestRotateToken={requestRotateToken}
      />
      <ProbeModal
        open={probeModalOpen}
        onClose={() => setProbeModalOpen(false)}
        onSave={handleCreateProbe}
      />
      <ConfirmDialog state={confirmState} onClose={() => setConfirmState(null)} />

      <GlassToaster side="bottom" align="end" title="通知" labels={{ less: "收起", clear: "清空" }} />
    </div>
  );
}

export default App;
