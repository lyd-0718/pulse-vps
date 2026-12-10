import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  AlertTriangle,
  ArrowUpDown,
  Check,
  CheckCircle2,
  ChevronDown,
  ChevronUp,
  ClipboardList,
  Copy,
  Download,
  Gauge,
  History,
  KeyRound,
  Laptop,
  Lock,
  Pencil,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  Server,
  ShieldCheck,
  Sparkles,
  Trash2,
  User,
  Users,
  X,
} from "lucide-react";
import type {
  LegacyImportItem,
  LegacyProfileDto,
  MemberAuditDto,
  MemberDto,
  MemberKind,
  MemberStatus,
  MemberTrafficDailyRow,
  MemberTrafficMonthlyRow,
  ProxySyncOverviewDto,
  SubHitDto,
  SubRoleDto,
  SubSyncStatusDto,
} from "../../shared/types";
import * as api from "../lib/api";
import { formatBytes, formatRelativeTime } from "../lib/format";
import { buildSubUrl, copyTextToClipboard, SUB_CLIENTS } from "../lib/qr";
import { AccessibleModal } from "./AccessibleModal";
import { GlassSelect } from "./GlassSelect";
import { InkSwitch } from "./ui-moments/InkSwitch";

interface TeamViewProps {
  onToast: (text: string, tone?: "normal" | "error") => void;
}

const AUDIT_LABELS: Record<string, string> = {
  lark_login: "Lark 登录",
  auto_claim: "新员工自助开通",
  legacy_bind: "老订阅邮箱认领",
  lark_login_disabled: "禁用账号尝试登录",
  lark_tenant_rejected: "外部企业登录被拒",
  lark_provision_blocked: "未开启自助开通",
  lark_email_protected: "受保护邮箱拦截认领",
  member_create: "管理员新增",
  member_update: "管理员编辑",
  member_delete: "管理员删除",
  role_change: "变更套餐模板",
  disable: "停用账号",
  enable: "重新启用",
  rotate_token: "重置订阅链接",
  sync_worker: "手动全量同步",
  legacy_import: "批量迁入旧订阅",
  member_settings_update: "修改团队与配额设置",
  proxy_sync_settings: "调整一人一密同步设置",
  node_proxy_sync_config: "配置节点 AnyTLS 同步",
  quota_change: "调整流量配额",
  quota_reset_usage: "重置本月流量",
};

type MemberFilter = "all" | "human" | "device" | "disabled";
type QuotaMode = "default" | "custom" | "unlimited";

function formatQuotaLabel(gb: number): string {
  if (!Number.isFinite(gb) || gb <= 0) return "不限";
  return Number.isInteger(gb) ? `${gb} GB` : `${gb.toFixed(1)} GB`;
}

function formatTs(ts: number): string {
  if (!ts) return "—";
  try {
    return new Date(ts).toLocaleString("zh-CN", {
      month: "2-digit",
      day: "2-digit",
      hour: "2-digit",
      minute: "2-digit",
    });
  } catch {
    return "—";
  }
}

export function TeamView({ onToast }: TeamViewProps) {
  const [members, setMembers] = useState<MemberDto[]>([]);
  const [roles, setRoles] = useState<SubRoleDto[]>([]);
  const [sync, setSync] = useState<SubSyncStatusDto | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [syncing, setSyncing] = useState(false);

  const [search, setSearch] = useState("");
  const [filter, setFilter] = useState<MemberFilter>("all");
  const [roleFilter, setRoleFilter] = useState("all");
  const [sortByTraffic, setSortByTraffic] = useState(false);
  const [copiedId, setCopiedId] = useState<string | null>(null);
  const [busyIds, setBusyIds] = useState<Record<string, boolean>>({});
  const [defaultQuotaDraft, setDefaultQuotaDraft] = useState("500");
  const [quotaSettingsBusy, setQuotaSettingsBusy] = useState(false);

  // Create / Edit modal state
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<MemberDto | null>(null);
  const [formKind, setFormKind] = useState<MemberKind>("human");
  const [formName, setFormName] = useState("");
  const [formEmail, setFormEmail] = useState("");
  const [formRoleId, setFormRoleId] = useState("member_basic");
  const [formStatus, setFormStatus] = useState<MemberStatus>("active");
  const [formQuotaMode, setFormQuotaMode] = useState<QuotaMode>("default");
  const [formQuotaCustomGb, setFormQuotaCustomGb] = useState("500");
  const [formNotes, setFormNotes] = useState("");
  const [formBusy, setFormBusy] = useState(false);
  const [formError, setFormError] = useState("");

  // Confirm delete / rotate / resetTraffic modal
  const [confirmAction, setConfirmAction] = useState<
    | { type: "delete"; member: MemberDto }
    | { type: "rotate"; member: MemberDto }
    | { type: "resetTraffic"; member: MemberDto }
    | null
  >(null);

  // Member Hits, Traffic & Audit detail modal
  const inspectReqIdRef = useRef(0);
  const inspectTrafficReqIdRef = useRef(0);
  const [inspectMember, setInspectMember] = useState<MemberDto | null>(null);
  const [hits, setHits] = useState<SubHitDto[]>([]);
  const [hitsLoading, setHitsLoading] = useState(false);
  const [hitsError, setHitsError] = useState("");
  const [memberAudit, setMemberAudit] = useState<MemberAuditDto[]>([]);
  const [memberMonthlyTraffic, setMemberMonthlyTraffic] = useState<MemberTrafficMonthlyRow[]>([]);
  const [memberDailyTraffic, setMemberDailyTraffic] = useState<MemberTrafficDailyRow[]>([]);

  // Global Audit modal
  const [globalAuditOpen, setGlobalAuditOpen] = useState(false);
  const [globalAudit, setGlobalAudit] = useState<MemberAuditDto[]>([]);
  const [globalAuditLoading, setGlobalAuditLoading] = useState(false);

  // Legacy Import Wizard modal
  const [legacyOpen, setLegacyOpen] = useState(false);
  const [legacyLoading, setLegacyLoading] = useState(false);
  const [legacyError, setLegacyError] = useState("");
  const [legacyProfiles, setLegacyProfiles] = useState<LegacyProfileDto[]>([]);
  const [legacyRoles, setLegacyRoles] = useState<SubRoleDto[]>([]);
  const [legacyDrafts, setLegacyDrafts] = useState<Record<string, LegacyImportItem>>({});
  const [legacySubmitting, setLegacySubmitting] = useState(false);

  // Phase 2 Per-User AnyTLS Proxy Sync state
  const [proxyOverview, setProxyOverview] = useState<ProxySyncOverviewDto | null>(null);
  const [proxyBusy, setProxyBusy] = useState(false);
  const [staleExpanded, setStaleExpanded] = useState(false);
  const [confirmRetireLegacy, setConfirmRetireLegacy] = useState(false);

  const loadProxyStatus = useCallback(async () => {
    try {
      const ov = await api.fetchProxySyncStatus();
      setProxyOverview(ov);
    } catch {
      // keep previous overview on transient errors
    }
  }, []);

  const loadData = useCallback(async (refresh = false) => {
    setLoading(true);
    setError("");
    try {
      const [res, ov] = await Promise.all([
        api.fetchMembers(refresh),
        api.fetchProxySyncStatus().catch(() => null),
      ]);
      setMembers(res.members);
      setRoles(res.roles);
      setSync(res.sync);
      if (typeof res.sync.defaultQuotaGb === "number") {
        setDefaultQuotaDraft(String(res.sync.defaultQuotaGb));
      }
      if (ov) setProxyOverview(ov);
    } catch (err) {
      setError(err instanceof Error ? err.message : "加载团队列表失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadData(true);
    const timer = window.setInterval(() => {
      void loadProxyStatus();
    }, 10000);
    return () => window.clearInterval(timer);
  }, [loadData, loadProxyStatus]);

  const roleMap = useMemo(() => {
    const m = new Map<string, SubRoleDto>();
    for (const r of roles) m.set(r.id, r);
    return m;
  }, [roles]);

  const roleOptions = useMemo(() => {
    const opts = roles.map((r) => ({
      value: r.id,
      label: r.hasRestricted ? `${r.name} (含 AI 家宽)` : r.name,
    }));
    // Ensure existing assigned roles remain selectable even if Worker is temporarily unreachable
    const seen = new Set(opts.map((o) => o.value));
    for (const m of members) {
      if (m.roleId && !seen.has(m.roleId)) {
        seen.add(m.roleId);
        opts.push({ value: m.roleId, label: m.roleId });
      }
    }
    if (opts.length === 0) {
      opts.push({ value: "member_basic", label: "member_basic" });
    }
    return opts;
  }, [roles, members]);

  const filteredMembers = useMemo(() => {
    const q = search.trim().toLowerCase();
    const list = members.filter((m) => {
      if (filter === "human" && m.kind !== "human") return false;
      if (filter === "device" && m.kind !== "device") return false;
      if (filter === "disabled" && m.status !== "disabled") return false;
      if (roleFilter !== "all" && m.roleId !== roleFilter) return false;
      if (q) {
        const hay = `${m.name} ${m.email || ""} ${m.notes || ""} ${m.roleId}`.toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });
    if (!sortByTraffic) return list;
    return [...list].sort((a, b) => (b.traffic?.usedBytes || 0) - (a.traffic?.usedBytes || 0));
  }, [members, filter, roleFilter, search, sortByTraffic]);

  const stats = useMemo(() => {
    let active = 0;
    let humans = 0;
    let devices = 0;
    let larkBound = 0;
    let totalUsedBytes = 0;
    let totalResBytes = 0;
    let exceededCount = 0;
    for (const m of members) {
      if (m.status === "active") active++;
      if (m.kind === "device") devices++;
      else humans++;
      if (m.larkBound) larkBound++;
      if (m.traffic) {
        totalUsedBytes += m.traffic.usedBytes || 0;
        totalResBytes += (m.traffic.resUp || 0) + (m.traffic.resDown || 0);
        if (m.traffic.exceeded) exceededCount++;
      }
    }
    return { total: members.length, active, humans, devices, larkBound, totalUsedBytes, totalResBytes, exceededCount };
  }, [members]);

  const setRowBusy = (id: string, val: boolean) => {
    setBusyIds((prev) => ({ ...prev, [id]: val }));
  };

  const handleSyncNow = async () => {
    setSyncing(true);
    try {
      const res = await api.syncMembersNow(members.length === 0);
      setSync(res.sync);
      onToast(`已同步 ${res.count} 份订阅投影到 Cloudflare Worker`);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "同步失败", "error");
      void loadData(false);
    } finally {
      setSyncing(false);
    }
  };

  const handleUpdateSettings = async (patch: {
    autoProvision?: boolean;
    defaultRoleId?: string;
    defaultQuotaGb?: number;
    quotaEnforce?: boolean;
  }) => {
    const isQuotaChange = patch.defaultQuotaGb !== undefined || patch.quotaEnforce !== undefined;
    if (isQuotaChange) setQuotaSettingsBusy(true);
    try {
      const res = await api.updateMemberSettings(patch);
      setSync(res.sync);
      if (typeof res.sync.defaultQuotaGb === "number") {
        setDefaultQuotaDraft(String(res.sync.defaultQuotaGb));
      }
      if (isQuotaChange) {
        const fresh = await api.fetchMembers(false);
        setMembers(fresh.members);
        setSync(fresh.sync);
        void loadProxyStatus();
        if (patch.quotaEnforce !== undefined) {
          onToast(
            patch.quotaEnforce
              ? "已开启「超额自动断自建节点」，超额成员将在几秒内自动停用自建通道"
              : "已切回「仅标红提醒不断网」，超额成员可继续正常使用",
          );
        } else {
          onToast(
            patch.defaultQuotaGb === 0
              ? "已将默认月配额设为「不限流量」"
              : `已将默认月配额更新为 ${patch.defaultQuotaGb} GB`,
          );
        }
      } else {
        onToast("自助开通配置已更新");
      }
    } catch (err) {
      onToast(err instanceof Error ? err.message : "保存失败", "error");
    } finally {
      if (isQuotaChange) setQuotaSettingsBusy(false);
    }
  };

  const handleSaveDefaultQuota = () => {
    const trimmed = defaultQuotaDraft.trim();
    if (trimmed === "") {
      onToast("默认月配额不能为空；如需不限流量请明确填写 0", "error");
      return;
    }
    const parsed = Number(trimmed);
    if (!Number.isFinite(parsed) || (parsed !== 0 && (parsed < 1 || parsed > 100000))) {
      onToast("默认月配额请填 0（不限）或 1 ~ 100000 之间的数字", "error");
      return;
    }
    void handleUpdateSettings({ defaultQuotaGb: Math.round(parsed * 100) / 100 });
  };

  const handleBackfillProxyCreds = async () => {
    setProxyBusy(true);
    try {
      const res = await api.updateProxySyncSettings({ backfill: true });
      setProxyOverview(res.overview);
      await loadData(false);
      onToast(
        res.changedCreds > 0
          ? `已为 ${res.changedCreds} 位成员补齐独立 AnyTLS 密码，正在同步到全部节点`
          : "全员独立 AnyTLS 密码已完整，已触发节点核对同步",
      );
    } catch (err) {
      onToast(err instanceof Error ? err.message : "补齐独立密码失败", "error");
    } finally {
      setProxyBusy(false);
    }
  };

  const handleToggleKeepLegacy = async (nextKeepLegacy: boolean) => {
    if (!nextKeepLegacy) {
      setConfirmRetireLegacy(true);
      return;
    }
    setProxyBusy(true);
    try {
      const res = await api.updateProxySyncSettings({ keepLegacy: true });
      setProxyOverview(res.overview);
      onToast("已重新开启旧共享密码过渡兼容，各节点正在立即下发");
    } catch (err) {
      onToast(err instanceof Error ? err.message : "切换过渡开关失败", "error");
    } finally {
      setProxyBusy(false);
    }
  };

  const handleConfirmRetireLegacy = async () => {
    setProxyBusy(true);
    try {
      const res = await api.updateProxySyncSettings({ keepLegacy: false });
      setProxyOverview(res.overview);
      setConfirmRetireLegacy(false);
      onToast("已下线旧共享密码，全部 VPS 将在几秒内生效（纯一人一密模式）");
    } catch (err) {
      onToast(err instanceof Error ? err.message : "下线旧密码失败", "error");
    } finally {
      setProxyBusy(false);
    }
  };

  const openCreateModal = () => {
    setEditing(null);
    setFormKind("human");
    setFormName("");
    setFormEmail("");
    setFormRoleId(sync?.defaultRoleId || roleOptions[0]?.value || "member_basic");
    setFormStatus("active");
    setFormQuotaMode("default");
    setFormQuotaCustomGb(String(sync?.defaultQuotaGb || 500));
    setFormNotes("");
    setFormError("");
    setFormOpen(true);
  };

  const openEditModal = (m: MemberDto) => {
    setEditing(m);
    setFormKind(m.kind);
    setFormName(m.name);
    setFormEmail(m.email || "");
    setFormRoleId(m.roleId);
    setFormStatus(m.status);
    const q = m.quotaGb ?? -1;
    if (q === 0) {
      setFormQuotaMode("unlimited");
      setFormQuotaCustomGb(String(sync?.defaultQuotaGb || 500));
    } else if (q > 0) {
      setFormQuotaMode("custom");
      setFormQuotaCustomGb(String(q));
    } else {
      setFormQuotaMode("default");
      setFormQuotaCustomGb(String(sync?.defaultQuotaGb || 500));
    }
    setFormNotes(m.notes || "");
    setFormError("");
    setFormOpen(true);
  };

  const handleFormSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!formName.trim()) {
      setFormError("名称不能为空");
      return;
    }
    let quotaGb = -1;
    if (formQuotaMode === "unlimited") {
      quotaGb = 0;
    } else if (formQuotaMode === "custom") {
      const trimmed = formQuotaCustomGb.trim();
      const parsed = trimmed === "" ? Number.NaN : Number(trimmed);
      if (!Number.isFinite(parsed) || parsed < 1 || parsed > 100000) {
        setFormError("自定义月配额需为 1 ~ 100000 之间的数字（单位 GB）");
        return;
      }
      quotaGb = Math.round(parsed * 100) / 100;
    }
    setFormBusy(true);
    setFormError("");
    try {
      const payload = {
        kind: formKind,
        name: formName.trim(),
        email: formEmail.trim(),
        roleId: formRoleId,
        status: formStatus,
        notes: formNotes.trim(),
        quotaGb,
      };
      if (editing) {
        const res = await api.updateMember(editing.id, payload);
        setMembers((prev) => prev.map((x) => (x.id === editing.id ? res.member : x)));
        setSync(res.sync);
        void loadProxyStatus();
        onToast(`已更新「${res.member.name}」`);
      } else {
        const res = await api.createMember(payload);
        setMembers((prev) => [res.member, ...prev]);
        setSync(res.sync);
        void loadProxyStatus();
        onToast(`已新增「${res.member.name}」`);
      }
      setFormOpen(false);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "保存失败");
    } finally {
      setFormBusy(false);
    }
  };

  const handleQuickRoleChange = async (m: MemberDto, nextRoleId: string) => {
    if (nextRoleId === m.roleId) return;
    setRowBusy(m.id, true);
    try {
      const res = await api.updateMember(m.id, { roleId: nextRoleId });
      setMembers((prev) => prev.map((x) => (x.id === m.id ? res.member : x)));
      setSync(res.sync);
      void loadProxyStatus();
      onToast(`已将「${m.name}」切换至套餐 ${roleMap.get(nextRoleId)?.name || nextRoleId}`);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "切换套餐失败", "error");
    } finally {
      setRowBusy(m.id, false);
    }
  };

  const handleToggleStatus = async (m: MemberDto, enabled: boolean) => {
    const nextStatus: MemberStatus = enabled ? "active" : "disabled";
    setRowBusy(m.id, true);
    try {
      const res = await api.updateMember(m.id, { status: nextStatus });
      setMembers((prev) => prev.map((x) => (x.id === m.id ? res.member : x)));
      setSync(res.sync);
      void loadProxyStatus();
      onToast(
        enabled
          ? `已重新启用「${m.name}」`
          : `已停用「${m.name}」，登录态与全部 VPS 代理密码将即时失效`,
      );
    } catch (err) {
      onToast(err instanceof Error ? err.message : "更新状态失败", "error");
    } finally {
      setRowBusy(m.id, false);
    }
  };

  const handleCopyMemberSub = async (m: MemberDto) => {
    if (!m.subToken || !sync?.workerUrl) {
      onToast("请先配置 SUB_WORKER_URL", "error");
      return;
    }
    const url = buildSubUrl(sync.workerUrl, m.subToken, SUB_CLIENTS[0]);
    const ok = await copyTextToClipboard(url);
    if (ok) {
      setCopiedId(m.id);
      onToast(`已复制「${m.name}」的 Clash 订阅链接`);
      window.setTimeout(() => setCopiedId((cur) => (cur === m.id ? null : cur)), 1600);
    } else {
      onToast("复制失败，请检查浏览器剪贴板权限", "error");
    }
  };

  const handleConfirmAction = async () => {
    if (!confirmAction) return;
    const { type, member } = confirmAction;
    setRowBusy(member.id, true);
    try {
      if (type === "delete") {
        const res = await api.deleteMember(member.id);
        setMembers((prev) => prev.filter((x) => x.id !== member.id));
        setSync(res.sync);
        if (inspectMember?.id === member.id) {
          closeInspectMember();
        }
        void loadProxyStatus();
        onToast(`已删除「${member.name}」并通知全部节点吊销代理密码`);
      } else if (type === "resetTraffic") {
        const res = await api.resetMemberTraffic(member.id);
        setMembers((prev) => prev.map((x) => (x.id === member.id ? res.member : x)));
        setSync(res.sync);
        if (inspectMember?.id === member.id) {
          setInspectMember(res.member);
          const trafficReqId = ++inspectTrafficReqIdRef.current;
          void Promise.allSettled([
            api.fetchMemberTraffic(member.id, 14),
            api.fetchMemberAudit(member.id, 30),
          ]).then(([trafficRes, auditRes]) => {
            if (inspectTrafficReqIdRef.current !== trafficReqId) return;
            if (trafficRes.status === "fulfilled") {
              setMemberMonthlyTraffic(trafficRes.value.monthly);
              setMemberDailyTraffic(trafficRes.value.daily);
              setInspectMember((cur) => (cur?.id === member.id ? { ...cur, traffic: trafficRes.value.current } : cur));
            }
            if (auditRes.status === "fulfilled") {
              setMemberAudit(auditRes.value.logs);
            }
          });
        }
        void loadProxyStatus();
        onToast(`已清空「${member.name}」${res.cycleKey} 本月自建流量统计`);
      } else {
        const res = await api.rotateMemberToken(member.id);
        setMembers((prev) => prev.map((x) => (x.id === member.id ? res.member : x)));
        setSync(res.sync);
        void loadProxyStatus();
        onToast(`已重置「${member.name}」的订阅链接与独立代理密码`);
      }
      setConfirmAction(null);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "操作失败", "error");
    } finally {
      setRowBusy(member.id, false);
    }
  };

  const closeInspectMember = () => {
    inspectReqIdRef.current += 1;
    inspectTrafficReqIdRef.current += 1;
    setInspectMember(null);
    setHitsLoading(false);
  };

  const openInspectMember = async (m: MemberDto) => {
    const reqId = ++inspectReqIdRef.current;
    const trafficReqId = ++inspectTrafficReqIdRef.current;
    setInspectMember(m);
    setHits([]);
    setHitsError("");
    setMemberAudit([]);
    setMemberMonthlyTraffic([]);
    setMemberDailyTraffic([]);
    setHitsLoading(true);
    try {
      const [hitsRes, auditRes, trafficRes] = await Promise.allSettled([
        api.fetchMemberHits(m.id),
        api.fetchMemberAudit(m.id, 30),
        api.fetchMemberTraffic(m.id, 14),
      ]);
      if (inspectReqIdRef.current === reqId) {
        if (hitsRes.status === "fulfilled") {
          setHits(hitsRes.value.hits);
        } else {
          setHitsError(hitsRes.reason instanceof Error ? hitsRes.reason.message : "无法获取拉取日志");
        }
      }
      if (inspectTrafficReqIdRef.current === trafficReqId) {
        if (auditRes.status === "fulfilled") {
          setMemberAudit(auditRes.value.logs);
        }
        if (trafficRes.status === "fulfilled") {
          setMemberMonthlyTraffic(trafficRes.value.monthly);
          setMemberDailyTraffic(trafficRes.value.daily);
          setInspectMember((cur) => (cur?.id === m.id ? { ...cur, traffic: trafficRes.value.current } : cur));
        }
      }
    } finally {
      if (inspectReqIdRef.current === reqId) {
        setHitsLoading(false);
      }
    }
  };

  const openGlobalAudit = async () => {
    setGlobalAuditOpen(true);
    setGlobalAuditLoading(true);
    try {
      const res = await api.fetchMemberAudit(undefined, 100);
      setGlobalAudit(res.logs);
    } catch (err) {
      onToast(err instanceof Error ? err.message : "读取审计日志失败", "error");
    } finally {
      setGlobalAuditLoading(false);
    }
  };

  const openLegacyWizard = async () => {
    setLegacyOpen(true);
    setLegacyLoading(true);
    setLegacyError("");
    try {
      const res = await api.fetchLegacyPreview();
      setLegacyProfiles(res.profiles);
      setLegacyRoles(res.roles);
      const fallbackRole =
        res.roles.find((r) => r.id === (sync?.defaultRoleId || "member_basic"))?.id ||
        res.roles[0]?.id ||
        "";
      const drafts: Record<string, LegacyImportItem> = {};
      for (const p of res.profiles) {
        if (p.alreadyImported) continue;
        const looksLikeDevice = /路由|router|openwrt|群晖|nas|家庭/i.test(`${p.name} ${p.note || ""}`);
        const guessedRole =
          p.roleId && res.roles.some((r) => r.id === p.roleId)
            ? p.roleId
            : looksLikeDevice && res.roles.some((r) => r.id === "router")
              ? "router"
              : fallbackRole;
        drafts[p.id] = {
          legacyId: p.id,
          name: p.name,
          kind: looksLikeDevice ? "device" : "human",
          email: p.note && p.note.includes("@") ? p.note.trim() : "",
          roleId: guessedRole,
          status: p.enabled ? "active" : "disabled",
          notes: p.note || "",
        };
      }
      setLegacyDrafts(drafts);
    } catch (err) {
      setLegacyError(err instanceof Error ? err.message : "读取现网订阅失败");
    } finally {
      setLegacyLoading(false);
    }
  };

  const pendingLegacyProfiles = useMemo(
    () => legacyProfiles.filter((p) => !p.alreadyImported),
    [legacyProfiles],
  );

  const canSubmitLegacy = useMemo(() => {
    if (pendingLegacyProfiles.length === 0 || legacyRoles.length === 0) return false;
    return pendingLegacyProfiles.every((p) => {
      const d = legacyDrafts[p.id];
      return Boolean(d && d.name.trim() && d.roleId && legacyRoles.some((r) => r.id === d.roleId));
    });
  }, [pendingLegacyProfiles, legacyDrafts, legacyRoles]);

  const handleSubmitLegacy = async () => {
    if (!canSubmitLegacy) return;
    setLegacySubmitting(true);
    setLegacyError("");
    try {
      const items = pendingLegacyProfiles.map((p) => legacyDrafts[p.id]);
      const res = await api.importLegacyMembers(items);
      setSync(res.sync);
      setLegacyOpen(false);
      await loadData(true);
      if (res.syncWarning) {
        onToast(res.syncWarning, "error");
      } else {
        onToast(`已无损迁入 ${res.imported} 份现网订阅并完成同步`);
      }
    } catch (err) {
      setLegacyError(err instanceof Error ? err.message : "导入失败");
    } finally {
      setLegacySubmitting(false);
    }
  };

  return (
    <div className="space-y-4">
      {/* Top Sync & Provisioning Bar */}
      <section className="liquid-glass relative z-20 rounded-[18px] p-4 sm:p-5">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="flex flex-wrap items-center gap-2.5 text-[12.5px]">
            <div className="flex items-center gap-2">
              <Users className="h-4.5 w-4.5 text-[#0058c4]" aria-hidden="true" />
              <span className="text-[14.5px] font-semibold text-[#111827]">
                {stats.total} 份订阅
              </span>
              <span className="text-[#414d61]">
                （{stats.active} 启用 · {stats.humans} 员工 · {stats.devices} 设备 · {stats.larkBound} 已绑 Lark）
              </span>
            </div>

            {sync && (
              <>
                {!sync.configured ? (
                  <span className="inline-flex items-center gap-1 rounded-full bg-[#FF9500]/16 px-2.5 py-0.5 text-[11.5px] font-semibold text-[#7a3600]">
                    <AlertTriangle className="h-3 w-3" /> 未配置 Worker 同步
                  </span>
                ) : sync.lastError ? (
                  <span
                    title={sync.lastError}
                    className="inline-flex items-center gap-1 rounded-full bg-[#dc2626]/12 px-2.5 py-0.5 text-[11.5px] font-semibold text-[#b91c1c]"
                  >
                    <AlertTriangle className="h-3 w-3" /> 同步失败（自动重试中）
                  </span>
                ) : sync.dirty ? (
                  <span className="inline-flex items-center gap-1 rounded-full bg-[#FF9500]/16 px-2.5 py-0.5 text-[11.5px] font-semibold text-[#7a3600]">
                    <RefreshCw className="h-3 w-3 animate-spin" /> 待同步到边缘
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 rounded-full bg-[#34C759]/18 px-2.5 py-0.5 text-[11.5px] font-semibold text-[#0f5226]">
                    <CheckCircle2 className="h-3 w-3" />
                    边缘已同步{sync.lastSyncedAt ? ` · ${formatRelativeTime(sync.lastSyncedAt)}` : ""}
                  </span>
                )}

                {sync.configured && (
                  <span
                    className={`inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-[11px] font-semibold ${
                      sync.workerManaged
                        ? "bg-[#0058c4]/12 text-[#0058c4]"
                        : "bg-[#0f172a]/[0.06] text-[#414d61]"
                    }`}
                  >
                    <ShieldCheck className="h-3 w-3" />
                    {sync.workerManaged ? "单真源已锁定" : "迁移过渡模式"}
                  </span>
                )}
              </>
            )}
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={handleSyncNow}
              disabled={syncing || !sync?.configured}
              className="liquid-btn inline-flex h-9 items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium disabled:opacity-50"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${syncing ? "animate-spin text-[#0058c4]" : ""}`} />
              <span>立即同步</span>
            </button>

            <button
              type="button"
              onClick={openLegacyWizard}
              disabled={!sync?.configured}
              className="liquid-btn inline-flex h-9 items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium disabled:opacity-50"
            >
              <Download className="h-3.5 w-3.5" />
              <span>导入现网订阅</span>
            </button>

            <button
              type="button"
              onClick={openGlobalAudit}
              className="liquid-btn inline-flex h-9 items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium"
            >
              <ClipboardList className="h-3.5 w-3.5" />
              <span>审计日志</span>
            </button>

            <button
              type="button"
              onClick={openCreateModal}
              className="liquid-btn-primary inline-flex h-9 items-center gap-1.5 rounded-full px-4 text-[12.5px] font-medium"
            >
              <Plus className="h-3.5 w-3.5" />
              <span>添加成员 / 设备</span>
            </button>
          </div>
        </div>

        {/* Lark Auto-Provisioning Controls */}
        {sync && (
          <div className="mt-3.5 flex flex-wrap items-center justify-between gap-3 border-t border-[#0f172a]/[0.07] pt-3.5 text-[12.5px]">
            <div className="flex flex-wrap items-center gap-4">
              <div className="flex items-center gap-2">
                <span
                  className={`h-2 w-2 rounded-full ${sync.larkEnabled ? "bg-[#34C759]" : "bg-[#9ca3af]"}`}
                  aria-hidden="true"
                />
                <span className="font-medium text-[#111827]">
                  Lark 自助入口 <code className="rounded bg-[#0f172a]/[0.05] px-1.5 py-0.5 font-mono text-[11.5px]">/me</code>
                </span>
                <span className="text-[#414d61]">
                  {sync.larkEnabled
                    ? sync.allowedDomains
                      ? `已启用（老用户认领域名：${sync.allowedDomains}）`
                      : "已启用（已锁定企业租户）"
                    : "待配置 LARK_APP_ID / LARK_TENANT_KEY"}
                </span>
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-4">
              <InkSwitch
                label="新员工首次登录自动开通"
                checked={sync.autoProvision}
                onChange={(v) => void handleUpdateSettings({ autoProvision: v })}
              />

              <div className="flex items-center gap-2">
                <span className="text-[#414d61]">默认套餐</span>
                <GlassSelect
                  value={sync.defaultRoleId}
                  onChange={(v) => void handleUpdateSettings({ defaultRoleId: v })}
                  ariaLabel="新员工默认套餐"
                  options={roleOptions}
                />
              </div>
            </div>
          </div>
        )}

        {/* Monthly Quota & Traffic Policy Row */}
        {sync && (
          <div className="mt-3.5 flex flex-wrap items-center justify-between gap-3 border-t border-[#0f172a]/[0.07] pt-3.5 text-[12.5px]">
            <div className="flex flex-wrap items-center gap-2.5">
              <Gauge className="h-4 w-4 text-[#0058c4]" aria-hidden="true" />
              <span className="font-medium text-[#111827]">
                本月自建流量
                {sync.trafficCycleKey ? (
                  <span className="ml-1.5 rounded bg-[#0f172a]/[0.05] px-1.5 py-0.5 font-mono text-[11px] text-[#414d61]">
                    {sync.trafficCycleKey}
                  </span>
                ) : null}
              </span>
              <span className="font-mono-num font-semibold text-[#111827]">
                {formatBytes(stats.totalUsedBytes)}
              </span>
              {stats.totalResBytes > 0 && (
                <span className="rounded-full bg-[#FF9500]/14 px-2 py-0.5 font-mono-num text-[11px] font-medium text-[#7a3600]">
                  含家宽 {formatBytes(stats.totalResBytes)}
                </span>
              )}
              {stats.exceededCount > 0 && (
                <span className="inline-flex items-center gap-1 rounded-full bg-[#dc2626]/12 px-2 py-0.5 text-[11px] font-semibold text-[#b91c1c]">
                  <AlertTriangle className="h-3 w-3" />
                  {stats.exceededCount} 人超额
                </span>
              )}
              <span className="text-[11.5px] text-[#566176]">
                每月 1 日 00:00 重置 · 不含印度与公司内网
              </span>
            </div>

            <div className="flex flex-wrap items-center gap-3.5">
              <div className="flex items-center gap-1.5">
                <label htmlFor="default-quota-gb-input" className="text-[#414d61]">
                  默认月配额
                </label>
                <div className="relative flex items-center">
                  <input
                    id="default-quota-gb-input"
                    type="number"
                    min={0}
                    max={100000}
                    step="any"
                    value={defaultQuotaDraft}
                    onChange={(e) => setDefaultQuotaDraft(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === "Enter") {
                        e.preventDefault();
                        handleSaveDefaultQuota();
                      }
                    }}
                    title="0 表示默认不限流量"
                    className="liquid-input h-8 w-20 rounded-[10px] pr-7 pl-2.5 text-right font-mono-num text-[12.5px] font-medium text-[#111827]"
                  />
                  <span className="pointer-events-none absolute right-2 text-[11px] text-[#566176]">GB</span>
                </div>
                {defaultQuotaDraft.trim() !== "" && Number(defaultQuotaDraft.trim()) !== (sync.defaultQuotaGb ?? 500) && (
                  <button
                    type="button"
                    disabled={quotaSettingsBusy}
                    onClick={handleSaveDefaultQuota}
                    className="liquid-btn-primary inline-flex h-8 items-center rounded-full px-3 text-[11.5px] font-medium disabled:opacity-50"
                  >
                    保存
                  </button>
                )}
              </div>

              <div className="flex items-center gap-2">
                <InkSwitch
                  label="超额自动断自建节点"
                  checked={Boolean(sync.quotaEnforce)}
                  disabled={quotaSettingsBusy}
                  onChange={(v) => void handleUpdateSettings({ quotaEnforce: v })}
                />
                <span
                  className={`rounded-full px-2 py-0.5 text-[11px] font-semibold ${
                    sync.quotaEnforce
                      ? "bg-[#dc2626]/12 text-[#b91c1c]"
                      : "bg-[#0058c4]/10 text-[#0058c4]"
                  }`}
                >
                  {sync.quotaEnforce ? "超额断网" : "仅标红不断网"}
                </span>
              </div>
            </div>
          </div>
        )}

        {sync?.lastError && (
          <div className="mt-3 rounded-[12px] bg-[#dc2626]/10 px-3.5 py-2 text-[12px] text-[#b91c1c]">
            最近同步错误：{sync.lastError}
          </div>
        )}
      </section>

      {/* Phase 2: Per-User AnyTLS Sync Overview Card */}
      {proxyOverview && (proxyOverview.configuredNodes > 0 || proxyOverview.provisionedMembers > 0) && (
        <section className="liquid-glass relative z-15 rounded-[18px] p-4 sm:p-5">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex flex-wrap items-center gap-2.5 text-[12.5px]">
              <div className="flex items-center gap-2">
                <Lock className="h-4 w-4 text-[#0058c4]" aria-hidden="true" />
                <span className="text-[14px] font-semibold text-[#111827]">
                  一人一密 AnyTLS 全网踢线
                </span>
              </div>

              <span
                className={`inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-[11.5px] font-semibold ${
                  proxyOverview.configuredNodes > 0 && proxyOverview.syncedNodes === proxyOverview.configuredNodes
                    ? "bg-[#34C759]/18 text-[#0f5226]"
                    : "bg-[#FF9500]/16 text-[#7a3600]"
                }`}
              >
                <Server className="h-3 w-3" />
                节点同步 {proxyOverview.syncedNodes}/{proxyOverview.configuredNodes}
              </span>

              <span className="text-[#414d61]">
                独立密码 {proxyOverview.provisionedMembers}/{proxyOverview.activeMembers} · 家宽独立凭据 {proxyOverview.restrictedMembers} 人
              </span>

              {proxyOverview.phase2EnabledAt > 0 && proxyOverview.staleMembers.length > 0 && (
                <button
                  type="button"
                  onClick={() => setStaleExpanded((v) => !v)}
                  className="inline-flex items-center gap-1 rounded-full bg-[#FF9500]/16 px-2.5 py-0.5 text-[11.5px] font-semibold text-[#7a3600] transition hover:bg-[#FF9500]/24"
                >
                  <AlertTriangle className="h-3 w-3" />
                  <span>{proxyOverview.staleMembers.length} 人尚未刷新订阅</span>
                  {staleExpanded ? <ChevronUp className="h-3 w-3" /> : <ChevronDown className="h-3 w-3" />}
                </button>
              )}
              {proxyOverview.phase2EnabledAt > 0 &&
                proxyOverview.staleMembers.length === 0 &&
                !proxyOverview.hitsCheckError && (
                  <span className="inline-flex items-center gap-1 rounded-full bg-[#34C759]/18 px-2.5 py-0.5 text-[11.5px] font-semibold text-[#0f5226]">
                    <CheckCircle2 className="h-3 w-3" /> 全员已刷新至独立密码
                  </span>
                )}
            </div>

            <div className="flex flex-wrap items-center gap-3">
              <InkSwitch
                label="保留旧共享密码过渡"
                checked={proxyOverview.keepLegacy}
                disabled={proxyBusy}
                onChange={(v) => void handleToggleKeepLegacy(v)}
              />

              {proxyOverview.provisionedMembers < proxyOverview.activeMembers && (
                <button
                  type="button"
                  onClick={() => void handleBackfillProxyCreds()}
                  disabled={proxyBusy}
                  className="liquid-btn-primary inline-flex h-8 items-center gap-1.5 rounded-full px-3.5 text-[12px] font-medium disabled:opacity-50"
                >
                  <KeyRound className="h-3.5 w-3.5" />
                  <span>补齐个人密码并同步</span>
                </button>
              )}

              <button
                type="button"
                onClick={() => void loadProxyStatus()}
                title="刷新节点下发状态"
                className="liquid-btn inline-flex h-8 w-8 items-center justify-center rounded-full text-[#3d4350]"
              >
                <RefreshCw className="h-3.5 w-3.5" />
              </button>
            </div>
          </div>

          {/* Per-node AnyTLS sync chips */}
          {proxyOverview.nodes.length > 0 && (
            <div className="mt-3 flex flex-wrap gap-2 border-t border-[#0f172a]/[0.07] pt-3">
              {proxyOverview.nodes.map((node) => {
                const st = node.status;
                const isErr = st?.state === "error";
                const isOk = node.inSync;
                const isDegraded = isOk && Boolean(st?.statsDegraded);
                return (
                  <div
                    key={node.nodeId}
                    title={
                      isErr && st?.lastError
                        ? `同步失败：${st.lastError}`
                        : isDegraded
                          ? st?.statsWarning || "sing-box 未编译 with_v2ray_api，流量统计已降级（账号同步正常）"
                          : `配置：${node.config?.configPath || ""} · 期望哈希 ${node.desiredHash?.slice(0, 8) || "—"}`
                    }
                    className={`inline-flex items-center gap-2 rounded-[12px] px-3 py-1.5 text-[12px] ${
                      isErr
                        ? "bg-[#dc2626]/10 text-[#b91c1c]"
                        : isOk
                          ? "bg-[#0f172a]/[0.035] text-[#111827]"
                          : "bg-[#FF9500]/12 text-[#7a3600]"
                    }`}
                  >
                    <span
                      className={`h-2 w-2 rounded-full ${
                        isErr ? "bg-[#dc2626]" : isOk ? "bg-[#34C759]" : "bg-[#FF9500]"
                      }`}
                    />
                    <span className="font-semibold">
                      {node.flag} {node.name}
                    </span>
                    <span className="text-[11.5px] opacity-80">
                      {!node.online
                        ? "离线"
                        : isErr
                          ? "同步异常"
                          : isOk
                            ? `已同步 · ${st?.stdCount ?? 0} 标准${node.config?.manageRes ? ` / ${st?.resCount ?? 0} 家宽` : ""}`
                            : node.pendingDelaySec
                              ? `滚动排队 (${node.pendingDelaySec}s)`
                              : "等待 Agent 拉取"}
                    </span>
                    {isDegraded && (
                      <span className="rounded-full bg-[#FF9500]/16 px-1.5 py-0.5 text-[10.5px] font-semibold text-[#7a3600]">
                        统计降级
                      </span>
                    )}
                  </div>
                );
              })}
            </div>
          )}

          {/* Expandable stale-member refresh checklist */}
          {staleExpanded && proxyOverview.staleMembers.length > 0 && (
            <div className="mt-3 rounded-[12px] bg-[#FF9500]/10 px-3.5 py-2.5 text-[12px] text-[#5c2b00]">
              <div className="font-semibold">
                以下 {proxyOverview.staleMembers.length} 位成员自 {formatTs(proxyOverview.phase2EnabledAt)} 后尚未刷新订阅（特别是 iOS Shadowrocket 需手动下拉更新）：
              </div>
              <div className="mt-2 flex flex-wrap gap-1.5">
                {proxyOverview.staleMembers.map((sm) => (
                  <span
                    key={sm.id}
                    title={sm.lastHitUa ? `上次客户端：${sm.lastHitUa}` : "尚无拉取记录"}
                    className="inline-flex items-center gap-1 rounded-full bg-white/75 px-2.5 py-0.5 text-[11.5px] font-medium text-[#3d2500]"
                  >
                    <span>{sm.name}</span>
                    <span className="opacity-70">
                      {sm.lastHitAt ? `· ${formatRelativeTime(sm.lastHitAt)}` : "· 未拉取"}
                    </span>
                  </span>
                ))}
              </div>
            </div>
          )}
        </section>
      )}

      {/* Search & Filter Strip */}
      <section className="liquid-glass relative z-10 flex flex-wrap items-center justify-between gap-2.5 rounded-[16px] px-4 py-3">
        <div className="flex flex-1 flex-wrap items-center gap-2">
          <div className="relative w-full sm:w-64">
            <Search className="pointer-events-none absolute top-1/2 left-3.5 h-4 w-4 -translate-y-1/2 text-[#434a59]" />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="搜索姓名、邮箱或备注"
              className="liquid-input min-h-[36px] w-full rounded-full py-1.5 pr-4 pl-9 text-[13px]"
            />
          </div>

          <div className="liquid-segment-track inline-flex rounded-full p-0.5 text-[12.5px]">
            {(
              [
                ["all", "全部"],
                ["human", "员工"],
                ["device", "设备"],
                ["disabled", "已停用"],
              ] as const
            ).map(([k, label]) => (
              <button
                key={k}
                type="button"
                onClick={() => setFilter(k)}
                className={`min-h-[30px] rounded-full px-3 transition ${
                  filter === k
                    ? "liquid-segment-thumb font-semibold text-[#111827]"
                    : "font-medium text-[#3d4350] hover:text-[#111827]"
                }`}
              >
                {label}
              </button>
            ))}
          </div>

          <GlassSelect
            value={roleFilter}
            onChange={setRoleFilter}
            ariaLabel="按套餐筛选"
            options={[{ value: "all", label: "全部套餐" }, ...roleOptions]}
          />
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => setSortByTraffic((v) => !v)}
            className={`inline-flex h-8 items-center gap-1.5 rounded-full px-3 text-[12px] font-medium transition ${
              sortByTraffic
                ? "liquid-btn-primary"
                : "liquid-btn text-[#3d4350]"
            }`}
          >
            <ArrowUpDown className="h-3.5 w-3.5" />
            <span>{sortByTraffic ? "已按流量降序" : "按流量排行"}</span>
          </button>

          <button
            type="button"
            onClick={() => void loadData(true)}
            disabled={loading}
            className="liquid-btn inline-flex h-8 items-center gap-1.5 rounded-full px-3 text-[12px] font-medium"
          >
            <RefreshCw className={`h-3.5 w-3.5 ${loading ? "animate-spin text-[#0058c4]" : ""}`} />
            <span>刷新列表</span>
          </button>
        </div>
      </section>

      {error && (
        <div role="alert" className="liquid-glass rounded-[16px] px-4 py-3 text-[13px] text-[#b91c1c]">
          {error}
        </div>
      )}

      {/* Members Table */}
      {loading && members.length === 0 ? (
        <div className="liquid-glass rounded-[18px] p-10 text-center text-[13px] text-[#414d61]">
          正在载入团队成员与套餐数据…
        </div>
      ) : filteredMembers.length === 0 ? (
        <div className="liquid-glass rounded-[18px] p-10 text-center">
          <h2 className="text-[15.5px] font-semibold text-[#111827]">
            {members.length === 0 ? "尚未录入任何团队订阅" : "当前筛选条件下无匹配成员"}
          </h2>
          <p className="mt-1.5 text-[13px] text-[#414d61]">
            {members.length === 0
              ? "可点击右上角「导入现网订阅」一次性迁入现有同事，或「添加成员 / 设备」新建。"
              : "尝试清空搜索词或切换状态筛选。"}
          </p>
        </div>
      ) : (
        <div className="liquid-glass overflow-x-auto rounded-[18px] p-3">
          <table className="w-full text-left text-[13px]">
            <thead className="bg-[#0f172a]/[0.028] text-[12px] text-[#414d61]">
              <tr>
                <th className="whitespace-nowrap rounded-l-[10px] px-2.5 py-2.5 font-medium">成员 / 设备</th>
                <th className="whitespace-nowrap px-2.5 py-2.5 font-medium">套餐模板</th>
                <th className="whitespace-nowrap px-2.5 py-2.5 font-medium">状态</th>
                <th className="whitespace-nowrap px-2.5 py-2.5 font-medium">本月自建流量</th>
                <th className="whitespace-nowrap px-2.5 py-2.5 font-medium">订阅链接</th>
                <th className="whitespace-nowrap px-2.5 py-2.5 font-medium">最近登录</th>
                <th className="whitespace-nowrap rounded-r-[10px] px-2.5 py-2.5 text-right font-medium">操作</th>
              </tr>
            </thead>
            <tbody>
              {filteredMembers.map((m) => {
                const role = roleMap.get(m.roleId);
                const busy = Boolean(busyIds[m.id]);
                const disabled = m.status !== "active";
                return (
                  <tr
                    key={m.id}
                    className={`border-b border-[#0f172a]/[0.05] last:border-0 transition hover:bg-[#007AFF]/[0.03] ${
                      disabled ? "opacity-65" : ""
                    }`}
                  >
                    <td className="px-2.5 py-3">
                      <div className="flex items-center gap-2">
                        {m.avatarUrl ? (
                          <img
                            src={m.avatarUrl}
                            alt={m.name}
                            referrerPolicy="no-referrer"
                            className="h-8 w-8 shrink-0 rounded-full object-cover"
                          />
                        ) : (
                          <div
                            className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-full ${
                              m.kind === "device"
                                ? "bg-[#6366f1]/12 text-[#4f46e5]"
                                : "bg-[#0058c4]/12 text-[#0058c4]"
                            }`}
                          >
                            {m.kind === "device" ? <Laptop className="h-4 w-4" /> : <User className="h-4 w-4" />}
                          </div>
                        )}
                        <div className="min-w-0">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="font-semibold text-[#111827]">{m.name}</span>
                            {m.kind === "device" ? (
                              <span className="rounded-full bg-[#6366f1]/12 px-2 py-0.5 text-[10.5px] font-semibold text-[#4f46e5]">
                                设备
                              </span>
                            ) : m.larkBound ? (
                              <span className="rounded-full bg-[#34C759]/16 px-2 py-0.5 text-[10.5px] font-semibold text-[#0f5226]">
                                Lark 已绑
                              </span>
                            ) : (
                              <span className="rounded-full bg-[#0f172a]/[0.06] px-2 py-0.5 text-[10.5px] font-medium text-[#414d61]">
                                待首次登录认领
                              </span>
                            )}
                          </div>
                          <div className="mt-0.5 truncate text-[12px] text-[#414d61]">
                            {m.email || (m.kind === "device" ? "无邮箱（非 Lark 设备）" : "未填邮箱")}
                            {m.notes ? ` · ${m.notes}` : ""}
                          </div>
                        </div>
                      </div>
                    </td>

                    <td className="px-2.5 py-3">
                      <div className="flex items-center gap-1">
                        <select
                          aria-label={`${m.name} 套餐模板`}
                          disabled={busy}
                          value={m.roleId}
                          onChange={(e) => void handleQuickRoleChange(m, e.target.value)}
                          className="liquid-input h-8 max-w-[136px] rounded-[10px] px-2 text-[12px] font-medium text-[#111827] disabled:opacity-50"
                        >
                          {roleOptions.map((o) => (
                            <option key={o.value} value={o.value}>
                              {o.label}
                            </option>
                          ))}
                        </select>
                        {role?.hasRestricted && (
                          <span
                            title="该套餐包含家宽 AI 专属节点"
                            className="inline-flex h-5 w-5 items-center justify-center rounded-full bg-[#FF9500]/16 text-[#7a3600]"
                          >
                            <Sparkles className="h-3 w-3" />
                          </span>
                        )}
                      </div>
                    </td>

                    <td className="whitespace-nowrap px-2.5 py-3">
                      <button
                        type="button"
                        role="switch"
                        aria-checked={!disabled}
                        aria-label={`切换 ${m.name} 启用状态`}
                        disabled={busy}
                        onClick={() => void handleToggleStatus(m, disabled)}
                        className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 py-1 text-[12px] font-medium transition disabled:opacity-50 ${
                          disabled
                            ? "bg-[#dc2626]/10 text-[#b91c1c] hover:bg-[#dc2626]/16"
                            : "bg-[#34C759]/16 text-[#0f5226] hover:bg-[#34C759]/24"
                        }`}
                      >
                        <span
                          aria-hidden="true"
                          className={`h-2 w-2 shrink-0 rounded-full ${disabled ? "bg-[#dc2626]" : "bg-[#34C759]"}`}
                        />
                        <span>{disabled ? "已停用" : "正常"}</span>
                      </button>
                    </td>

                    <td className="whitespace-nowrap px-2.5 py-3">
                      {(() => {
                        const tr = m.traffic;
                        const used = tr?.usedBytes ?? 0;
                        const effGb = tr?.effectiveQuotaGb ?? sync?.defaultQuotaGb ?? 500;
                        const isUnlimited = effGb <= 0;
                        const pct = tr?.usagePct ?? 0;
                        const clampedPct = Math.min(100, Math.max(0, pct));
                        const resBytes = (tr?.resUp ?? 0) + (tr?.resDown ?? 0);
                        const stdBytes = (tr?.stdUp ?? 0) + (tr?.stdDown ?? 0);
                        const barColor = tr?.exceeded
                          ? "bg-[#dc2626]"
                          : pct >= 80
                            ? "bg-[#d97706]"
                            : "bg-[#0058c4]";
                        return (
                          <div className="min-w-[172px]">
                            <div className="flex items-center justify-between gap-2">
                              <div className="flex items-baseline gap-1 whitespace-nowrap font-mono-num text-[12px]">
                                <span
                                  className={`font-semibold ${
                                    tr?.exceeded ? "text-[#b91c1c]" : "text-[#111827]"
                                  }`}
                                >
                                  {formatBytes(used)}
                                </span>
                                <span className="text-[11px] text-[#566176]">
                                  / {isUnlimited ? "不限" : formatQuotaLabel(effGb)}
                                </span>
                              </div>
                              <div className="flex shrink-0 items-center gap-1">
                                {tr?.enforced ? (
                                  <span className="whitespace-nowrap rounded-full bg-[#dc2626]/14 px-1.5 py-0.5 text-[10px] font-semibold text-[#b91c1c]">
                                    已断线
                                  </span>
                                ) : tr?.exceeded ? (
                                  <span className="whitespace-nowrap rounded-full bg-[#dc2626]/12 px-1.5 py-0.5 text-[10px] font-semibold text-[#b91c1c]">
                                    已超额
                                  </span>
                                ) : (m.quotaGb ?? -1) >= 0 ? (
                                  <span className="whitespace-nowrap rounded-full bg-[#0f172a]/[0.06] px-1.5 py-0.5 text-[10px] font-medium text-[#414d61]">
                                    {(m.quotaGb ?? -1) === 0 ? "不限" : "自定义"}
                                  </span>
                                ) : null}
                                {used > 0 && (
                                  <button
                                    type="button"
                                    disabled={busy}
                                    onClick={() => setConfirmAction({ type: "resetTraffic", member: m })}
                                    title="清零本月自建流量"
                                    className="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-[#566176] transition hover:bg-[#0f172a]/[0.07] hover:text-[#111827] disabled:opacity-40"
                                  >
                                    <RotateCcw className="h-3 w-3" />
                                  </button>
                                )}
                              </div>
                            </div>

                            {!isUnlimited && (
                              <div className="mt-1.5 h-1.5 w-full overflow-hidden rounded-full bg-[#0f172a]/[0.08]">
                                <div
                                  className={`h-full rounded-full transition-[width] duration-300 ${barColor}`}
                                  style={{ width: `${clampedPct}%` }}
                                />
                              </div>
                            )}

                            <div className="mt-1 flex items-center justify-between gap-2 whitespace-nowrap text-[11px] text-[#566176]">
                              {resBytes > 0 ? (
                                <span className="font-mono-num">
                                  常规 {formatBytes(stdBytes)} · 家宽 {formatBytes(resBytes)}
                                </span>
                              ) : used > 0 ? (
                                <span className="font-mono-num">
                                  ↑ {formatBytes((tr?.stdUp ?? 0) + (tr?.resUp ?? 0))} · ↓ {formatBytes((tr?.stdDown ?? 0) + (tr?.resDown ?? 0))}
                                </span>
                              ) : (
                                <span>本月暂无自建流量</span>
                              )}
                              {!isUnlimited && used > 0 && (
                                <span className={`font-mono-num ${tr?.exceeded ? "font-semibold text-[#b91c1c]" : ""}`}>
                                  {pct >= 10 ? `${pct.toFixed(0)}%` : `${pct.toFixed(1)}%`}
                                </span>
                              )}
                            </div>
                          </div>
                        );
                      })()}
                    </td>

                    <td className="whitespace-nowrap px-2.5 py-3">
                      <div className="flex items-center gap-1">
                        <code className="whitespace-nowrap rounded bg-[#0f172a]/[0.05] px-1.5 py-0.5 font-mono text-[11px] text-[#3d4350]">
                          {m.subTokenHint}
                        </code>
                        {m.hasProxyPassStd && (
                          <span
                            title={`独立 AnyTLS 账号：${m.proxyUser || ""}${m.hasProxyPassRes ? "（含独立家宽密码）" : ""}`}
                            className={`whitespace-nowrap rounded-full px-1.5 py-0.5 text-[10px] font-semibold ${
                              m.hasProxyPassRes
                                ? "bg-[#FF9500]/16 text-[#7a3600]"
                                : "bg-[#0058c4]/10 text-[#0058c4]"
                            }`}
                          >
                            {m.hasProxyPassRes ? "独立+家宽" : "独立密码"}
                          </span>
                        )}
                        <button
                          type="button"
                          onClick={() => void handleCopyMemberSub(m)}
                          title="复制 Clash 订阅地址"
                          className="inline-flex h-7 w-7 items-center justify-center rounded-full text-[#3d4350] transition hover:bg-[#0f172a]/[0.06] hover:text-[#0058c4]"
                        >
                          {copiedId === m.id ? <Check className="h-3.5 w-3.5 text-[#0f5226]" /> : <Copy className="h-3.5 w-3.5" />}
                        </button>
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => setConfirmAction({ type: "rotate", member: m })}
                          title="重置订阅链接（旧链接立即作废）"
                          className="inline-flex h-7 w-7 items-center justify-center rounded-full text-[#3d4350] transition hover:bg-[#FF9500]/15 hover:text-[#9a4500]"
                        >
                          <KeyRound className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </td>

                    <td className="whitespace-nowrap px-2.5 py-3 text-[11.5px] text-[#414d61]">
                      {m.lastLoginAt ? formatTs(m.lastLoginAt) : "—"}
                    </td>

                    <td className="whitespace-nowrap px-2.5 py-3 text-right">
                      <div className="inline-flex items-center gap-1">
                        <button
                          type="button"
                          onClick={() => void openInspectMember(m)}
                          title="查看拉取记录与审计日志"
                          className="inline-flex h-8 items-center gap-1 rounded-full px-2.5 text-[12px] font-medium text-[#0058c4] transition hover:bg-[#0058c4]/10"
                        >
                          <History className="h-3.5 w-3.5" />
                          <span>拉取</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => openEditModal(m)}
                          title="编辑"
                          className="inline-flex h-8 w-8 items-center justify-center rounded-full text-[#3d4350] transition hover:bg-[#0f172a]/[0.06] hover:text-[#111827]"
                        >
                          <Pencil className="h-3.5 w-3.5" />
                        </button>
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => setConfirmAction({ type: "delete", member: m })}
                          title="删除"
                          className="inline-flex h-8 w-8 items-center justify-center rounded-full text-[#3d4350] transition hover:bg-[#dc2626]/10 hover:text-[#b91c1c]"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}

      {/* Create / Edit Member Modal */}
      <AccessibleModal open={formOpen} onClose={() => setFormOpen(false)} ariaLabel={editing ? "编辑成员" : "添加成员或设备"}>
        <form onSubmit={handleFormSubmit} className="liquid-sheet w-full max-w-[460px] rounded-[22px] p-6">
          <div className="flex items-center justify-between">
            <h3 className="text-[17px] font-semibold text-[#111827]">
              {editing ? `编辑：${editing.name}` : "添加成员 / 设备"}
            </h3>
            <button
              type="button"
              onClick={() => setFormOpen(false)}
              aria-label="关闭窗口"
              className="liquid-btn flex h-8 w-8 items-center justify-center rounded-full text-[#3d4350]"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="mt-4 space-y-3.5 text-[13px]">
            <div>
              <span className="text-[#414d61]">类型</span>
              <div className="liquid-segment-track mt-1 grid grid-cols-2 gap-1 rounded-[12px] p-1">
                <button
                  type="button"
                  onClick={() => setFormKind("human")}
                  className={`min-h-[34px] rounded-[9px] text-[12.5px] font-medium ${
                    formKind === "human" ? "liquid-segment-thumb font-semibold text-[#111827]" : "text-[#3d4350]"
                  }`}
                >
                  员工账号（可 Lark 认领）
                </button>
                <button
                  type="button"
                  onClick={() => setFormKind("device")}
                  className={`min-h-[34px] rounded-[9px] text-[12.5px] font-medium ${
                    formKind === "device" ? "liquid-segment-thumb font-semibold text-[#111827]" : "text-[#3d4350]"
                  }`}
                >
                  独立设备（如软路由）
                </button>
              </div>
            </div>

            <label className="block">
              <span className="text-[#414d61]">名称 *</span>
              <input
                required
                value={formName}
                onChange={(e) => setFormName(e.target.value)}
                placeholder={formKind === "device" ? "例如：办公室软路由" : "例如：张三"}
                className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 text-[13.5px]"
              />
            </label>

            <label className="block">
              <span className="text-[#414d61]">
                企业邮箱 {formKind === "device" ? "（设备可留空）" : "（用于首次 Lark 登录自动认领）"}
              </span>
              <input
                type="email"
                value={formEmail}
                onChange={(e) => setFormEmail(e.target.value)}
                placeholder="name@company.com"
                className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 text-[13.5px]"
              />
            </label>

            <div className="grid grid-cols-2 gap-3">
              <label className="block">
                <span className="text-[#414d61]">套餐模板</span>
                <select
                  value={formRoleId}
                  onChange={(e) => setFormRoleId(e.target.value)}
                  className="liquid-input mt-1 h-[38px] w-full rounded-[12px] px-3 text-[13px]"
                >
                  {roleOptions.map((o) => (
                    <option key={o.value} value={o.value}>
                      {o.label}
                    </option>
                  ))}
                </select>
              </label>

              <label className="block">
                <span className="text-[#414d61]">状态</span>
                <select
                  value={formStatus}
                  onChange={(e) => setFormStatus(e.target.value as MemberStatus)}
                  className="liquid-input mt-1 h-[38px] w-full rounded-[12px] px-3 text-[13px]"
                >
                  <option value="active">启用</option>
                  <option value="disabled">停用</option>
                </select>
              </label>
            </div>

            <div>
              <div className="flex items-center justify-between">
                <span className="text-[#414d61]">月流量配额（自建 + 家宽）</span>
                {editing?.traffic && (
                  <span className="font-mono-num text-[11.5px] text-[#566176]">
                    本月已用 {formatBytes(editing.traffic.usedBytes)}
                  </span>
                )}
              </div>
              <div className="liquid-segment-track mt-1 grid grid-cols-3 gap-1 rounded-[12px] p-1">
                <button
                  type="button"
                  onClick={() => setFormQuotaMode("default")}
                  className={`min-h-[32px] rounded-[9px] text-[12px] font-medium ${
                    formQuotaMode === "default" ? "liquid-segment-thumb font-semibold text-[#111827]" : "text-[#3d4350]"
                  }`}
                >
                  默认 ({formatQuotaLabel(sync?.defaultQuotaGb ?? 500)})
                </button>
                <button
                  type="button"
                  onClick={() => setFormQuotaMode("custom")}
                  className={`min-h-[32px] rounded-[9px] text-[12px] font-medium ${
                    formQuotaMode === "custom" ? "liquid-segment-thumb font-semibold text-[#111827]" : "text-[#3d4350]"
                  }`}
                >
                  自定义 GB
                </button>
                <button
                  type="button"
                  onClick={() => setFormQuotaMode("unlimited")}
                  className={`min-h-[32px] rounded-[9px] text-[12px] font-medium ${
                    formQuotaMode === "unlimited" ? "liquid-segment-thumb font-semibold text-[#111827]" : "text-[#3d4350]"
                  }`}
                >
                  不限流量
                </button>
              </div>
              {formQuotaMode === "custom" && (
                <div className="relative mt-2 flex items-center">
                  <input
                    type="number"
                    min={1}
                    max={100000}
                    step="any"
                    value={formQuotaCustomGb}
                    onChange={(e) => setFormQuotaCustomGb(e.target.value)}
                    placeholder="例如：200"
                    className="liquid-input w-full rounded-[12px] py-2 pr-10 pl-3 font-mono-num text-[13.5px]"
                  />
                  <span className="pointer-events-none absolute right-3 text-[12px] text-[#566176]">GB / 月</span>
                </div>
              )}
            </div>

            <label className="block">
              <span className="text-[#414d61]">备注</span>
              <input
                value={formNotes}
                onChange={(e) => setFormNotes(e.target.value)}
                placeholder="部门、用途或设备位置（可选）"
                className="liquid-input mt-1 w-full rounded-[12px] px-3 py-2 text-[13.5px]"
              />
            </label>

            {formError && (
              <div role="alert" className="rounded-[10px] bg-[#dc2626]/10 px-3 py-2 text-[12.5px] font-medium text-[#b91c1c]">
                {formError}
              </div>
            )}
          </div>

          <div className="mt-5 flex justify-end gap-2">
            <button type="button" onClick={() => setFormOpen(false)} className="liquid-btn min-h-[40px] rounded-full px-4 text-[13px] font-medium">
              取消
            </button>
            <button
              type="submit"
              disabled={formBusy}
              className="liquid-btn-primary min-h-[40px] rounded-full px-5 text-[13px] font-medium disabled:opacity-50"
            >
              {formBusy ? "保存中…" : editing ? "保存更改" : "确认添加"}
            </button>
          </div>
        </form>
      </AccessibleModal>

      {/* Confirm Rotate / Delete Modal */}
      <AccessibleModal
        open={confirmAction !== null}
        onClose={() => setConfirmAction(null)}
        ariaLabel="确认危险操作"
      >
        {confirmAction && (
          <div className="liquid-sheet w-full max-w-[390px] rounded-[20px] p-6">
            <h3 className="text-[16.5px] font-semibold text-[#111827]">
              {confirmAction.type === "delete"
                ? `确认删除「${confirmAction.member.name}」？`
                : confirmAction.type === "resetTraffic"
                  ? `清空「${confirmAction.member.name}」本月流量？`
                  : `重置「${confirmAction.member.name}」的订阅链接？`}
            </h3>
            <p className="mt-2 text-[13px] leading-relaxed text-[#3d4350]">
              {confirmAction.type === "delete"
                ? "删除后将立即从 Cloudflare Worker 与全部 AnyTLS VPS 移除该成员（1 分钟内全网断线）。若只是暂停权限，建议直接关闭「状态」开关。"
                : confirmAction.type === "resetTraffic"
                  ? `将清零该成员 ${confirmAction.member.traffic?.cycleKey || "本月"} 的自建已用流量统计（当前已用 ${formatBytes(confirmAction.member.traffic?.usedBytes ?? 0)}）。如因超额被断线，清零后会自动恢复自建节点。`
                  : "重置后原订阅链接及旧 AnyTLS 代理密码将同步吊销（1 分钟内全网生效），对方需刷新订阅或打开 /me 获取新链接。"}
            </p>
            <div className="mt-5 flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setConfirmAction(null)}
                className="liquid-btn min-h-[40px] rounded-full px-4 text-[13px] font-medium"
              >
                取消
              </button>
              <button
                type="button"
                onClick={() => void handleConfirmAction()}
                className={`inline-flex min-h-[40px] items-center rounded-full px-5 text-[13px] font-medium text-white transition ${
                  confirmAction.type === "resetTraffic"
                    ? "bg-[#0058c4] hover:bg-[#004499]"
                    : "bg-[#dc2626] hover:bg-[#b91c1c]"
                }`}
              >
                {confirmAction.type === "delete"
                  ? "确认删除"
                  : confirmAction.type === "resetTraffic"
                    ? "确认清零"
                    : "确认重置"}
              </button>
            </div>
          </div>
        )}
      </AccessibleModal>

      {/* Confirm Retire Legacy Shared Passwords Modal */}
      <AccessibleModal
        open={confirmRetireLegacy}
        onClose={() => setConfirmRetireLegacy(false)}
        ariaLabel="确认下线旧共享密码"
      >
        <div className="liquid-sheet w-full max-w-[430px] rounded-[20px] p-6">
          <h3 className="text-[16.5px] font-semibold text-[#111827]">
            确认下线旧共享密码？
          </h3>
          <p className="mt-2 text-[13px] leading-relaxed text-[#3d4350]">
            关闭过渡开关后，所有 AnyTLS 节点会在几秒内移除旧共享密码（<code className="font-mono text-[12px]">dmit / direct / exit47 / hk-user-01</code>），只保留每人独立的专属密码。
          </p>
          {proxyOverview && proxyOverview.staleMembers.length > 0 && (
            <div className="mt-3 rounded-[12px] bg-[#dc2626]/10 px-3.5 py-2.5 text-[12.5px] text-[#991b1b]">
              <div className="font-semibold">
                注意：当前还有 {proxyOverview.staleMembers.length} 位成员尚未刷新订阅，立刻下线会导致他们断网：
              </div>
              <div className="mt-1 leading-relaxed">
                {proxyOverview.staleMembers.map((x) => x.name).join("、")}
              </div>
            </div>
          )}
          <div className="mt-5 flex justify-end gap-2">
            <button
              type="button"
              onClick={() => setConfirmRetireLegacy(false)}
              className="liquid-btn min-h-[40px] rounded-full px-4 text-[13px] font-medium"
            >
              先保留过渡
            </button>
            <button
              type="button"
              disabled={proxyBusy}
              onClick={() => void handleConfirmRetireLegacy()}
              className="inline-flex min-h-[40px] items-center rounded-full bg-[#dc2626] px-5 text-[13px] font-medium text-white transition hover:bg-[#b91c1c] disabled:opacity-50"
            >
              {proxyBusy ? "下发中…" : "确认下线旧密码"}
            </button>
          </div>
        </div>
      </AccessibleModal>

      {/* Member Hits & Audit Modal */}
      <AccessibleModal
        open={inspectMember !== null}
        onClose={closeInspectMember}
        ariaLabel="订阅拉取记录与审计"
      >
        {inspectMember && (
          <div className="liquid-sheet flex max-h-[84vh] w-full max-w-[640px] flex-col overflow-hidden rounded-[22px] p-6">
            <div className="flex items-center justify-between gap-2">
              <div>
                <h3 className="text-[17px] font-semibold text-[#111827]">
                  {inspectMember.name} · 拉取记录与审计
                </h3>
                <p className="mt-0.5 text-[12px] text-[#414d61]">
                  {inspectMember.email || inspectMember.id} · 套餐：{roleMap.get(inspectMember.roleId)?.name || inspectMember.roleId}
                </p>
              </div>
              <button
                type="button"
                onClick={closeInspectMember}
                aria-label="关闭窗口"
                className="liquid-btn flex h-8 w-8 items-center justify-center rounded-full text-[#3d4350]"
              >
                <X className="h-4 w-4" />
              </button>
            </div>

            <div className="mt-4 flex-1 space-y-5 overflow-y-auto pr-1">
              {inspectMember.traffic && (
                <div>
                  <div className="flex items-center justify-between gap-2">
                    <h4 className="text-[13px] font-semibold text-[#111827]">
                      自建流量明细（{inspectMember.traffic.cycleKey} · 每月 1 日重置）
                    </h4>
                    {inspectMember.traffic.usedBytes > 0 && (
                      <button
                        type="button"
                        onClick={() => setConfirmAction({ type: "resetTraffic", member: inspectMember })}
                        className="inline-flex items-center gap-1 rounded-full bg-[#0f172a]/[0.06] px-2.5 py-1 text-[11.5px] font-medium text-[#3d4350] transition hover:bg-[#0f172a]/[0.1] hover:text-[#111827]"
                      >
                        <RotateCcw className="h-3 w-3" />
                        <span>清零本月</span>
                      </button>
                    )}
                  </div>
                  <div className="mt-2 grid grid-cols-3 gap-2 text-[12px]">
                    <div className="rounded-[12px] bg-[#0f172a]/[0.035] px-3 py-2">
                      <div className="text-[11px] text-[#566176]">本月合计 / 配额</div>
                      <div className="mt-0.5 font-mono-num font-semibold text-[#111827]">
                        {formatBytes(inspectMember.traffic.usedBytes)} /{" "}
                        {inspectMember.traffic.effectiveQuotaGb <= 0
                          ? "不限"
                          : formatQuotaLabel(inspectMember.traffic.effectiveQuotaGb)}
                      </div>
                    </div>
                    <div className="rounded-[12px] bg-[#0f172a]/[0.035] px-3 py-2">
                      <div className="text-[11px] text-[#566176]">常规线路（上/下）</div>
                      <div className="mt-0.5 font-mono-num font-semibold text-[#111827]">
                        {formatBytes(inspectMember.traffic.stdUp + inspectMember.traffic.stdDown)}
                      </div>
                    </div>
                    <div className="rounded-[12px] bg-[#0f172a]/[0.035] px-3 py-2">
                      <div className="text-[11px] text-[#566176]">美西家宽（上/下）</div>
                      <div className="mt-0.5 font-mono-num font-semibold text-[#111827]">
                        {formatBytes(inspectMember.traffic.resUp + inspectMember.traffic.resDown)}
                      </div>
                    </div>
                  </div>
                  {memberDailyTraffic.length > 0 && (
                    <div className="mt-2 flex flex-wrap gap-1.5">
                      {memberDailyTraffic.slice(0, 7).map((d) => (
                        <span
                          key={d.dayKey}
                          className="rounded-full bg-[#0f172a]/[0.04] px-2.5 py-0.5 font-mono-num text-[11px] text-[#414d61]"
                        >
                          {d.dayKey.slice(5)} · {formatBytes(d.usedBytes)}
                        </span>
                      ))}
                    </div>
                  )}
                  {memberMonthlyTraffic.length > 1 && (
                    <div className="mt-2 flex flex-wrap items-center gap-1.5 text-[11px] text-[#566176]">
                      <span>历史月份：</span>
                      {memberMonthlyTraffic.slice(1, 7).map((mo) => (
                        <span
                          key={mo.cycleKey}
                          className="rounded bg-[#0f172a]/[0.04] px-1.5 py-0.5 font-mono-num"
                        >
                          {mo.cycleKey} {formatBytes(mo.usedBytes)}
                        </span>
                      ))}
                    </div>
                  )}
                </div>
              )}

              <div>
                <h4 className="text-[13px] font-semibold text-[#111827]">近期客户端拉取记录（来自 Worker 边缘）</h4>
                {hitsLoading ? (
                  <p className="mt-2 text-[12.5px] text-[#414d61]">正在查询边缘拉取记录…</p>
                ) : hitsError ? (
                  <p className="mt-2 rounded-[10px] bg-[#dc2626]/10 px-3 py-2 text-[12px] text-[#b91c1c]">{hitsError}</p>
                ) : hits.length === 0 ? (
                  <p className="mt-2 text-[12.5px] text-[#414d61]">暂无拉取记录（尚未在客户端更新订阅）</p>
                ) : (
                  <div className="mt-2 space-y-2">
                    {hits.map((h, i) => (
                      <div
                        key={`${h.ip}-${h.ua}-${i}`}
                        className="rounded-[12px] bg-[#0f172a]/[0.035] px-3.5 py-2.5 text-[12px]"
                      >
                        <div className="flex flex-wrap items-center justify-between gap-2">
                          <span className="font-mono font-semibold text-[#111827]">
                            {h.ip || "未知 IP"}
                            {h.country ? ` · ${h.country}${h.city ? ` / ${h.city}` : ""}` : ""}
                          </span>
                          <span className="rounded-full bg-[#0058c4]/10 px-2 py-0.5 text-[11px] font-semibold text-[#0058c4]">
                            {h.fmt || "clash"}
                          </span>
                        </div>
                        <div className="mt-1 truncate font-mono text-[11.5px] text-[#3d4350]">{h.ua || "无 UA"}</div>
                        <div className="mt-1 text-[11px] text-[#414d61]">
                          最近拉取：{formatTs(h.at)} · 首次出现：{formatTs(h.first)}
                        </div>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              <div>
                <h4 className="text-[13px] font-semibold text-[#111827]">账号操作审计</h4>
                {memberAudit.length === 0 ? (
                  <p className="mt-2 text-[12.5px] text-[#414d61]">暂无审计记录</p>
                ) : (
                  <div className="mt-2 space-y-1.5">
                    {memberAudit.map((log) => (
                      <div
                        key={log.id}
                        className="flex flex-wrap items-center justify-between gap-2 rounded-[10px] bg-[#0f172a]/[0.03] px-3 py-2 text-[12px]"
                      >
                        <span className="font-medium text-[#111827]">
                          {AUDIT_LABELS[log.action] || log.action}
                          <span className="ml-2 text-[11.5px] font-normal text-[#414d61]">({log.actorType})</span>
                        </span>
                        <span className="font-mono text-[11.5px] text-[#414d61]">
                          {log.ip ? `${log.ip} · ` : ""}
                          {formatTs(log.createdAt)}
                        </span>
                      </div>
                    ))}
                  </div>
                )}
              </div>
            </div>
          </div>
        )}
      </AccessibleModal>

      {/* Global Audit Log Modal */}
      <AccessibleModal open={globalAuditOpen} onClose={() => setGlobalAuditOpen(false)} ariaLabel="团队安全审计日志">
        <div className="liquid-sheet flex max-h-[84vh] w-full max-w-[700px] flex-col overflow-hidden rounded-[22px] p-6">
          <div className="flex items-center justify-between">
            <div>
              <h3 className="text-[17px] font-semibold text-[#111827]">团队与订阅审计日志</h3>
              <p className="mt-0.5 text-[12px] text-[#414d61]">自动保留 180 天，记录所有登录、认领、改权限、重置与同步事件</p>
            </div>
            <button
              type="button"
              onClick={() => setGlobalAuditOpen(false)}
              aria-label="关闭窗口"
              className="liquid-btn flex h-8 w-8 items-center justify-center rounded-full text-[#3d4350]"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="mt-4 flex-1 overflow-y-auto pr-1">
            {globalAuditLoading ? (
              <p className="py-8 text-center text-[13px] text-[#414d61]">加载中…</p>
            ) : globalAudit.length === 0 ? (
              <p className="py-8 text-center text-[13px] text-[#414d61]">暂无审计记录</p>
            ) : (
              <div className="space-y-1.5">
                {globalAudit.map((log) => (
                  <div
                    key={log.id}
                    className="rounded-[12px] bg-[#0f172a]/[0.03] px-3.5 py-2.5 text-[12px]"
                  >
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <span className="font-semibold text-[#111827]">
                        {AUDIT_LABELS[log.action] || log.action}
                        <span className="ml-2 rounded bg-[#0f172a]/[0.06] px-1.5 py-0.5 text-[11px] font-normal text-[#414d61]">
                          {log.actorType}: {log.actorId}
                        </span>
                      </span>
                      <span className="font-mono text-[11.5px] text-[#414d61]">
                        {log.ip ? `${log.ip} · ` : ""}
                        {formatTs(log.createdAt)}
                      </span>
                    </div>
                    {log.detailJson && log.detailJson !== "{}" && (
                      <div className="mt-1 break-all font-mono text-[11px] text-[#414d61]">{log.detailJson}</div>
                    )}
                  </div>
                ))}
              </div>
            )}
          </div>
        </div>
      </AccessibleModal>

      {/* Legacy 12-Person Migration Wizard Modal */}
      <AccessibleModal open={legacyOpen} onClose={() => setLegacyOpen(false)} ariaLabel="导入现网订阅向导">
        <div className="liquid-sheet flex max-h-[88vh] w-full max-w-[820px] flex-col overflow-hidden rounded-[22px] p-6">
          <div className="flex items-center justify-between gap-2">
            <div>
              <h3 className="text-[17px] font-semibold text-[#111827]">导入现网订阅（零停机迁入向导）</h3>
              <p className="mt-0.5 text-[12.5px] text-[#414d61]">
                保留每位同事原有订阅 Token 与历史拉取记录；为防止漏迁导致断网，需一次性完成全部待迁入项的套餐映射。
              </p>
            </div>
            <button
              type="button"
              onClick={() => setLegacyOpen(false)}
              aria-label="关闭向导"
              className="liquid-btn flex h-8 w-8 items-center justify-center rounded-full text-[#3d4350]"
            >
              <X className="h-4 w-4" />
            </button>
          </div>

          <div className="mt-4 flex-1 overflow-y-auto pr-1">
            {legacyLoading ? (
              <p className="py-10 text-center text-[13px] text-[#414d61]">正在从 Worker 读取现网订阅列表与套餐模板…</p>
            ) : legacyError ? (
              <div className="rounded-[12px] bg-[#dc2626]/10 p-4 text-[13px] text-[#b91c1c]">{legacyError}</div>
            ) : legacyRoles.length === 0 ? (
              <div className="rounded-[12px] bg-[#FF9500]/14 p-4 text-[13px] leading-relaxed text-[#7a3600]">
                Worker 上尚未创建任何套餐模板（roles）。请先前往左侧「规则与节点」创建套餐模板（如管理员全量、AI 套餐、基础套餐、软路由），再回到此处导入。
              </div>
            ) : pendingLegacyProfiles.length === 0 ? (
              <div className="rounded-[14px] bg-[#34C759]/14 p-6 text-center text-[13.5px] font-medium text-[#0f5226]">
                现网全部 {legacyProfiles.length} 份订阅均已导入 Prism，无需重复迁入。
              </div>
            ) : (
              <div className="space-y-3">
                <div className="rounded-[12px] bg-[#0058c4]/[0.07] px-3.5 py-2.5 text-[12px] text-[#004499]">
                  共发现 {legacyProfiles.length} 份现网订阅，其中 {legacyProfiles.length - pendingLegacyProfiles.length} 份已迁入，待映射 {pendingLegacyProfiles.length} 份。填写企业邮箱后，老同事首次在 <code className="font-mono">/me</code> 登录 Lark 将自动认领原链接。
                </div>

                {pendingLegacyProfiles.map((p) => {
                  const d = legacyDrafts[p.id];
                  if (!d) return null;
                  const updateDraft = (patch: Partial<LegacyImportItem>) =>
                    setLegacyDrafts((prev) => ({ ...prev, [p.id]: { ...prev[p.id], ...patch } }));
                  return (
                    <div
                      key={p.id}
                      className="rounded-[14px] bg-[#0f172a]/[0.03] p-3.5 ring-1 ring-[#0f172a]/[0.06]"
                    >
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <div className="flex flex-wrap items-center gap-2 text-[12.5px]">
                          <span className="font-semibold text-[#111827]">{p.name}</span>
                          <code className="rounded bg-white/80 px-1.5 py-0.5 font-mono text-[11px] text-[#414d61]">
                            {p.id}
                          </code>
                          {!p.enabled && (
                            <span className="rounded-full bg-[#dc2626]/12 px-2 py-0.5 text-[11px] font-semibold text-[#b91c1c]">
                              原已停用
                            </span>
                          )}
                          {p.mode === "blacklist" && (
                            <span className="rounded-full bg-[#FF9500]/18 px-2 py-0.5 text-[11px] font-semibold text-[#7a3600]">
                              原为黑名单模式
                            </span>
                          )}
                          {p.hasCustomPols && (
                            <span className="rounded-full bg-[#FF9500]/18 px-2 py-0.5 text-[11px] font-semibold text-[#7a3600]">
                              含专属策略，请核对目标套餐
                            </span>
                          )}
                        </div>
                      </div>

                      <div className="mt-2.5 grid grid-cols-1 gap-2 sm:grid-cols-12">
                        <input
                          value={d.name}
                          onChange={(e) => updateDraft({ name: e.target.value })}
                          placeholder="显示名称"
                          className="liquid-input rounded-[10px] px-2.5 py-1.5 text-[12.5px] sm:col-span-3"
                        />
                        <select
                          value={d.kind}
                          onChange={(e) => updateDraft({ kind: e.target.value as MemberKind })}
                          className="liquid-input rounded-[10px] px-2 py-1.5 text-[12.5px] sm:col-span-2"
                        >
                          <option value="human">员工</option>
                          <option value="device">设备/软路由</option>
                        </select>
                        <input
                          type="email"
                          value={d.email}
                          onChange={(e) => updateDraft({ email: e.target.value })}
                          placeholder={d.kind === "device" ? "设备可留空" : "企业邮箱 (自动认领)"}
                          className="liquid-input rounded-[10px] px-2.5 py-1.5 text-[12.5px] sm:col-span-3"
                        />
                        <select
                          value={d.roleId}
                          onChange={(e) => updateDraft({ roleId: e.target.value })}
                          className="liquid-input rounded-[10px] px-2 py-1.5 text-[12.5px] sm:col-span-2"
                        >
                          {legacyRoles.map((r) => (
                            <option key={r.id} value={r.id}>
                              {r.name}
                            </option>
                          ))}
                        </select>
                        <select
                          value={d.status}
                          onChange={(e) => updateDraft({ status: e.target.value as MemberStatus })}
                          className="liquid-input rounded-[10px] px-2 py-1.5 text-[12.5px] sm:col-span-2"
                        >
                          <option value="active">启用</option>
                          <option value="disabled">停用</option>
                        </select>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>

          <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-[#0f172a]/[0.07] pt-4">
            <span className="text-[12px] text-[#414d61]">
              导入时将自动携带 <code className="font-mono">migrateHits</code> 无损保留原拉取记录
            </span>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={() => setLegacyOpen(false)}
                className="liquid-btn min-h-[40px] rounded-full px-4 text-[13px] font-medium"
              >
                取消
              </button>
              <button
                type="button"
                disabled={!canSubmitLegacy || legacySubmitting}
                onClick={() => void handleSubmitLegacy()}
                className="liquid-btn-primary min-h-[40px] rounded-full px-5 text-[13px] font-medium disabled:opacity-50"
              >
                {legacySubmitting ? "迁入并同步中…" : `确认迁入全部 ${pendingLegacyProfiles.length} 份并同步`}
              </button>
            </div>
          </div>
        </div>
      </AccessibleModal>
    </div>
  );
}
