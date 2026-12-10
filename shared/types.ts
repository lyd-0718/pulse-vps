export type PublicAccessMode = "masked" | "private";
export type TrafficMode = "both" | "tx" | "max";
export type TrafficUnitBase = 1000 | 1024;
export type BillingCycle = "monthly" | "quarterly" | "semiannual" | "annual";
export type CurrencyCode = "CNY" | "USD" | "EUR";
export type ProbeType = "http_edge" | "tcp_node" | "http_node";

export interface ContainerInfo {
  id: string;
  name: string;
  image: string;
  state: string;
  status: string;
  cpuPct: number;
  memUsed: number;
  memLimit: number;
}

export interface NodeProbeResult {
  targetId: string;
  name: string;
  type: ProbeType;
  target: string;
  ok: boolean;
  latencyMs: number;
  lossPct: number;
  statusCode?: number;
  ts: number;
}

/** [tsMs, cpuPct, rxBytesPerSec, txBytesPerSec] */
export type SparkPoint = [number, number, number, number];

export interface NodeDto {
  id: string;
  name: string;
  tokenHint: string;
  region: string;
  flag: string;
  provider: string;
  tags: string[];
  sortOrder: number;

  online: boolean;
  lastSeenAt: number;
  uptime: number;

  ip: string;
  ipv6: string;
  os: string;
  arch: string;
  kernel: string;
  agentVersion?: string;
  netIface?: string;
  cpuModel: string;
  cpuCores: number;
  memTotal: number;
  swapTotal: number;
  diskTotal: number;

  cpuUsage: number;
  load1: number;
  load5: number;
  load15: number;
  memUsed: number;
  swapUsed: number;
  diskUsed: number;
  netRxSpeed: number;
  netTxSpeed: number;
  netRxTotal: number;
  netTxTotal: number;
  tcpConns: number;
  procCount: number;

  containers: ContainerInfo[];
  nodeProbes: NodeProbeResult[];
  sparkline: SparkPoint[];

  trafficLimitGb: number;
  trafficMode: TrafficMode;
  trafficUnitBase: TrafficUnitBase;
  trafficResetDay: number;
  trafficCycleKey: string;
  trafficRxCycle: number;
  trafficTxCycle: number;
  trafficUsedBytes: number;

  price: number;
  currency: CurrencyCode;
  billingCycle: BillingCycle;
  purchaseDate: string;
  expireDate: string;
  autoRenew: boolean;
  renewUrl?: string;
  notes: string;
  /** Where this cycle's usage is heading; absent in the first hours of a cycle. */
  trafficForecast?: TrafficForecast;
  proxySyncConfig?: ProxySyncConfigDto;
  proxySyncStatus?: ProxySyncStatusDto;
}

export interface TrafficForecast {
  /** Estimated usage per day, by the host's counting mode. */
  dailyBytes: number;
  /** recent = average of the last full days; cycle = average since the cycle began. */
  basis: "recent" | "cycle";
  basisDays: number;
  /** Expected usage when the cycle ends. */
  projectedBytes: number;
  /** When the quota runs out, if that is before the cycle ends. */
  exhaustAt?: number;
  cycleStart: number;
  cycleEnd: number;
}

export interface NodeUpsertPayload extends Partial<NodeDto> {
  calibrateRxGb?: number;
  calibrateTxGb?: number;
}

export interface ProbeHistorySummary {
  ctMs?: number;
  cuMs?: number;
  cmMs?: number;
  ctLoss?: number;
  cuLoss?: number;
  cmLoss?: number;
}

export interface HistoryPoint {
  ts: number;
  cpu: number;
  memPct: number;
  swapPct: number;
  diskPct: number;
  load1: number;
  rxSpeed: number;
  txSpeed: number;
  probes?: ProbeHistorySummary;
}

export interface ProbeTargetDto {
  id: string;
  name: string;
  type: ProbeType;
  target: string;
  expectedStatus: number;
  enabled: boolean;
  /** TLS certificate of an https target, read while probing it. */
  certNotAfter?: number;
  certIssuer?: string;
  certCheckedAt?: number;
  /** Set when the certificate itself is why the last request failed. */
  certError?: string;
}

/** One calendar day (UTC+8) of availability: seconds seen up and seconds seen down. */
export interface AvailabilityDay {
  u: number;
  d: number;
}

export interface AvailabilityIncident {
  s: number;
  /** 0 while still ongoing. */
  e: number;
}

export interface AvailabilitySeries {
  kind: "node" | "site";
  id: string;
  /** Aligned with AvailabilityResponse.days; null means nothing was recorded that day. */
  days: Array<AvailabilityDay | null>;
  incidents: AvailabilityIncident[];
}

export interface AvailabilityResponse {
  /** Day keys (YYYY-MM-DD, UTC+8), oldest first. */
  days: string[];
  series: AvailabilitySeries[];
  serverTime: number;
}

export interface EdgeProbeRecord {
  ts: number;
  ok: boolean;
  statusCode: number;
  latencyMs: number;
  error?: string;
}

export type AlertChannel = "telegram" | "feishu" | "webhook";

export interface AlertConfig {
  enabled: boolean;
  channel: AlertChannel;
  webhookUrl: string;
  telegramToken: string;
  telegramChatId: string;
  trafficWarnPct: number;
  expireWarnDays: number;
  notifyOffline: boolean;
  notifyEdgeDown: boolean;
}

export interface QuickLink {
  name: string;
  url: string;
}

export interface SettingsDto {
  siteTitle: string;
  siteDomain: string;
  publicAccess: PublicAccessMode;
  displayCurrency: CurrencyCode;
  quickLinks?: QuickLink[];
  alerts?: AlertConfig;
}

export interface BootstrapResponse {
  settings: SettingsDto;
  authenticated: boolean;
  requiresAuth?: boolean;
  serverTime: number;
  serverMode?: string;
  nodes: NodeDto[];
  probeTargets: ProbeTargetDto[];
  edgeProbeHistory: Record<string, EdgeProbeRecord[]>;
}

export interface AgentReportPayload {
  ip?: string;
  ipv6?: string;
  os?: string;
  arch?: string;
  kernel?: string;
  agentVersion?: string;
  netIface?: string;
  cpuModel?: string;
  cpuCores?: number;
  memTotal?: number;
  swapTotal?: number;
  diskTotal?: number;
  uptime?: number;
  cpuUsage?: number;
  load1?: number;
  load5?: number;
  load15?: number;
  memUsed?: number;
  swapUsed?: number;
  diskUsed?: number;
  netRxSpeed?: number;
  netTxSpeed?: number;
  netRxTotal?: number;
  netTxTotal?: number;
  tcpConns?: number;
  procCount?: number;
  containers?: ContainerInfo[];
  probes?: NodeProbeResult[];
}

export type MemberKind = "human" | "device";
export type MemberStatus = "active" | "disabled";

export interface MemberTrafficDto {
  cycleKey: string;
  resetAt: number;
  quotaGb: number;
  effectiveQuotaGb: number;
  quotaBytes: number;
  stdUp: number;
  stdDown: number;
  resUp: number;
  resDown: number;
  usedBytes: number;
  remainingBytes: number;
  usagePct: number;
  exceeded: boolean;
  enforced: boolean;
  updatedAt: number;
}

export interface MemberTrafficMonthlyRow {
  cycleKey: string;
  stdUp: number;
  stdDown: number;
  resUp: number;
  resDown: number;
  usedBytes: number;
  updatedAt: number;
}

export interface MemberTrafficDailyRow {
  dayKey: string;
  stdBytes: number;
  resBytes: number;
  usedBytes: number;
}

export interface MemberDto {
  id: string;
  kind: MemberKind;
  larkOpenId?: string;
  larkBound: boolean;
  name: string;
  email?: string;
  avatarUrl?: string;
  status: MemberStatus;
  roleId: string;
  subToken?: string;
  subTokenHint: string;
  subTokenRotatedAt: number;
  proxyUser?: string;
  hasProxyPassStd?: boolean;
  hasProxyPassRes?: boolean;
  legacyProfileId?: string;
  lastLoginAt: number;
  createdAt: number;
  updatedAt: number;
  notes?: string;
  quotaGb?: number;
  traffic?: MemberTrafficDto;
}

export interface MemberUpsertPayload {
  kind?: MemberKind;
  name?: string;
  email?: string;
  roleId?: string;
  status?: MemberStatus;
  notes?: string;
  quotaGb?: number;
}

export interface MemberAuditDto {
  id: number;
  actorType: string;
  actorId: string;
  action: string;
  targetMemberId?: string;
  detailJson?: string;
  ip?: string;
  createdAt: number;
}

export interface SubRoleDto {
  id: string;
  name: string;
  description: string;
  mode: string;
  hasRestricted: boolean;
  memberCount: number;
}

export interface SubHitDto {
  ua: string;
  ip: string;
  fmt: string;
  at: number;
  first: number;
  country?: string;
  city?: string;
}

export interface SubSyncStatusDto {
  configured: boolean;
  workerUrl?: string;
  workerManaged: boolean;
  dirty: boolean;
  hash?: string;
  lastSyncedAt: number;
  lastError?: string;
  larkEnabled: boolean;
  autoProvision: boolean;
  defaultRoleId: string;
  allowedDomains?: string;
  defaultQuotaGb?: number;
  quotaEnforce?: boolean;
  trafficCycleKey?: string;
  nextResetAt?: number;
}

export interface LegacyProfileDto {
  id: string;
  name: string;
  token: string;
  enabled: boolean;
  roleId?: string;
  mode?: string;
  note?: string;
  hasCustomPols: boolean;
  alreadyImported: boolean;
}

export interface LegacyImportItem {
  legacyId: string;
  name: string;
  kind: MemberKind;
  email: string;
  roleId: string;
  status: MemberStatus;
  notes: string;
}

export interface MeResponse {
  authenticated: boolean;
  larkEnabled: boolean;
  subWorkerUrl?: string;
  member?: MemberDto;
  role?: SubRoleDto;
  syncNotice?: boolean;
  siteTitle: string;
}

export interface MembersListResponse {
  members: MemberDto[];
  roles: SubRoleDto[];
  sync: SubSyncStatusDto;
}

export interface EmbedSessionResponse {
  url: string;
  directUrl: string;
  expiresAt: number;
  configured: boolean;
}

export interface ProxySyncConfigDto {
  enabled: boolean;
  serviceName: string;
  singBoxBin: string;
  configPath: string;
  inboundTag: string;
  manageRes: boolean;
  resOutboundTag?: string;
  resSniffAuthRule?: boolean;
  legacyStdUsers?: string[];
  legacyResUsers?: string[];
  statsListen?: string;
  staggerSec?: number;
}

export interface ProxySyncStatusDto {
  state: "idle" | "ok" | "error";
  appliedHash?: string;
  appliedAt?: number;
  stdCount?: number;
  resCount?: number;
  staticCount?: number;
  keepLegacy: boolean;
  statsDegraded?: boolean;
  statsWarning?: string;
  lastError?: string;
  lastAttemptAt?: number;
}

export interface ProxyNodeOverviewDto {
  nodeId: string;
  name: string;
  flag: string;
  region: string;
  online: boolean;
  agentVersion?: string;
  config?: ProxySyncConfigDto;
  status?: ProxySyncStatusDto;
  desiredHash?: string;
  inSync: boolean;
  pendingDelaySec?: number;
}

export interface MemberRefreshStatusDto {
  id: string;
  name: string;
  kind: MemberKind;
  roleId: string;
  lastHitAt: number;
  lastHitUa?: string;
  refreshed: boolean;
  hasCreds: boolean;
}

export interface ProxySyncOverviewDto {
  keepLegacy: boolean;
  phase2EnabledAt: number;
  activeMembers: number;
  provisionedMembers: number;
  restrictedMembers: number;
  configuredNodes: number;
  syncedNodes: number;
  nodes: ProxyNodeOverviewDto[];
  staleMembers: MemberRefreshStatusDto[];
  hitsCheckError?: string;
}
