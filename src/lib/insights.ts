import type {
  AvailabilityDay,
  AvailabilityIncident,
  AvailabilitySeries,
  NodeDto,
  ProbeTargetDto,
} from "../../shared/types";
import { formatBytes, gbToBytes } from "./format";

const DAY_MS = 24 * 3600_000;
const CST_OFFSET_MS = 8 * 3600_000;

// ---------------------------------------------------------------- availability

export type DayLevel = "ok" | "minor" | "major" | "none";

/** A day is fine below 30 s of downtime, a short interruption below 15 min, an outage beyond that. */
export function dayLevel(day: AvailabilityDay | null | undefined): DayLevel {
  if (!day || day.u + day.d <= 0) return "none";
  if (day.d < 30) return "ok";
  if (day.d < 15 * 60) return "minor";
  return "major";
}

export const DAY_LEVEL_COLOR: Record<DayLevel, string> = {
  ok: "#2fb667",
  minor: "#f2a31b",
  major: "#e5484d",
  none: "rgba(18, 28, 50, 0.12)",
};

export const DAY_LEVEL_LABEL: Record<DayLevel, string> = {
  ok: "正常运行",
  minor: "短暂中断",
  major: "中断",
  none: "无数据",
};

/** Uptime over the given days, or null when nothing was recorded. */
export function uptimePercent(days: ReadonlyArray<AvailabilityDay | null>): number | null {
  let up = 0;
  let down = 0;
  for (const day of days) {
    if (!day) continue;
    up += day.u;
    down += day.d;
  }
  return up + down > 0 ? (up / (up + down)) * 100 : null;
}

/** 100% only when it really is; otherwise two decimals, never rounded up to 100. */
export function formatUptimePct(pct: number | null): string {
  if (pct === null) return "—";
  if (pct >= 100) return "100%";
  return `${Math.min(99.99, pct).toFixed(2)}%`;
}

export function formatDowntime(secs: number): string {
  if (secs < 60) return `${Math.max(1, Math.round(secs))} 秒`;
  const minutes = Math.round(secs / 60);
  if (minutes < 60) return `${minutes} 分钟`;
  const hours = Math.floor(minutes / 60);
  const rest = minutes % 60;
  if (hours < 24) return rest > 0 ? `${hours} 小时 ${rest} 分` : `${hours} 小时`;
  const daysCount = Math.floor(hours / 24);
  const restHours = hours % 24;
  return restHours > 0 ? `${daysCount} 天 ${restHours} 小时` : `${daysCount} 天`;
}

/** Start (ms) of the UTC+8 calendar day named by a YYYY-MM-DD key. */
export function dayKeyStart(key: string): number {
  const [y, m, d] = key.split("-").map(Number);
  return Date.UTC(y, m - 1, d) - CST_OFFSET_MS;
}

const WEEKDAYS = ["周日", "周一", "周二", "周三", "周四", "周五", "周六"];

export function formatDayKey(key: string): string {
  const [y, m, d] = key.split("-").map(Number);
  const weekday = WEEKDAYS[new Date(Date.UTC(y, m - 1, d)).getUTCDay()];
  return `${m} 月 ${d} 日 ${weekday}`;
}

/** Clock time in UTC+8, independent of the viewer's own time zone. */
export function formatClockCST(ts: number): string {
  const t = new Date(ts + CST_OFFSET_MS);
  return `${String(t.getUTCHours()).padStart(2, "0")}:${String(t.getUTCMinutes()).padStart(2, "0")}`;
}

/** Incidents that touch the given day, clipped to it. */
export function incidentsOnDay(
  series: AvailabilitySeries | undefined,
  dayKey: string,
  now: number,
): Array<{ start: number; end: number; ongoing: boolean }> {
  if (!series) return [];
  const dayStart = dayKeyStart(dayKey);
  const dayEnd = dayStart + DAY_MS;
  const out: Array<{ start: number; end: number; ongoing: boolean }> = [];
  for (const incident of series.incidents as AvailabilityIncident[]) {
    const end = incident.e > 0 ? incident.e : now;
    if (incident.s >= dayEnd || end <= dayStart) continue;
    out.push({
      start: Math.max(incident.s, dayStart),
      end: Math.min(end, dayEnd),
      ongoing: incident.e === 0 && now < dayEnd,
    });
  }
  return out;
}

// ---------------------------------------------------------------- traffic forecast

export type ForecastLevel = "ok" | "warn" | "over" | "exceeded";

export interface ForecastView {
  level: ForecastLevel;
  /** Projected share of the quota at the end of the cycle; null without a quota. */
  projectedPct: number | null;
  /** Short line for a card. */
  headline: string;
  /** Full sentence for the detail page and tooltips. */
  detail: string;
}

function formatMonthDayCST(ts: number): string {
  const t = new Date(ts + CST_OFFSET_MS);
  return `${t.getUTCMonth() + 1} 月 ${t.getUTCDate()} 日`;
}

export function describeForecast(node: NodeDto, now: number): ForecastView | null {
  const forecast = node.trafficForecast;
  if (!forecast) return null;
  const base = node.trafficUnitBase === 1000 ? 1000 : 1024;
  const limit = gbToBytes(node.trafficLimitGb, base);
  const projectedPct = limit > 0 ? (forecast.projectedBytes / limit) * 100 : null;
  const basisText =
    forecast.basis === "recent" ? `近 ${forecast.basisDays} 天日均` : "本周期日均";
  const rate = `按${basisText} ${formatBytes(forecast.dailyBytes, 1, base)} 估算`;
  const projected = formatBytes(forecast.projectedBytes, 1, base);

  if (limit > 0 && node.trafficUsedBytes >= limit) {
    return {
      level: "exceeded",
      projectedPct,
      headline: "已超出配额",
      detail: `本周期流量已超出配额。${rate}，到 ${formatMonthDayCST(forecast.cycleEnd)} 重置前约用到 ${projected}。`,
    };
  }
  if (forecast.exhaustAt) {
    const daysEarly = Math.max(1, Math.round((forecast.cycleEnd - forecast.exhaustAt) / DAY_MS));
    const when = formatMonthDayCST(forecast.exhaustAt);
    const daysLeft = (forecast.exhaustAt - now) / DAY_MS;
    return {
      level: "over",
      projectedPct,
      headline: daysLeft < 1 ? "预计今天用完" : `预计 ${when}用完`,
      detail: `${rate}，预计 ${when}用完配额，比重置日早 ${daysEarly} 天。`,
    };
  }
  if (projectedPct === null) {
    return {
      level: "ok",
      projectedPct,
      headline: `预计周期末 ${projected}`,
      detail: `${rate}，周期末约用到 ${projected}。`,
    };
  }
  return {
    level: projectedPct >= 85 ? "warn" : "ok",
    projectedPct,
    headline: `预计周期末 ${projectedPct.toFixed(0)}%`,
    detail: `${rate}，周期末约用到 ${projected}，占配额的 ${projectedPct.toFixed(0)}%。`,
  };
}

export const FORECAST_TEXT_CLASS: Record<ForecastLevel, string> = {
  ok: "text-[#3f4859]",
  warn: "font-semibold text-[#8a3d00]",
  over: "font-semibold text-[#b3170e]",
  exceeded: "font-semibold text-[#b3170e]",
};

// ---------------------------------------------------------------- certificates

export type CertLevel = "ok" | "soon" | "urgent" | "bad" | "unknown";

export interface CertView {
  level: CertLevel;
  label: string;
  title: string;
  /** Whole days until expiry (negative once expired); null when not known. */
  daysLeft: number | null;
}

/** null for targets that have no certificate to speak of (plain http). */
export function describeCertificate(target: ProbeTargetDto, now: number): CertView | null {
  if (!/^https:/i.test(target.target)) return null;
  const notAfter = target.certNotAfter ?? 0;
  const daysLeft = notAfter > 0 ? Math.floor((notAfter - now) / DAY_MS) : null;
  const expiry = notAfter > 0 ? `到期日 ${new Date(notAfter + CST_OFFSET_MS).toISOString().slice(0, 10)}` : "";
  const issuer = target.certIssuer ? `签发方 ${target.certIssuer}` : "";
  const title = [expiry, issuer].filter(Boolean).join(" · ");

  if (target.certError) {
    return { level: "bad", label: target.certError, title: title || target.certError, daysLeft };
  }
  if (daysLeft === null) {
    return { level: "unknown", label: "证书待检测", title: "下一次探测成功后显示证书到期时间", daysLeft };
  }
  if (daysLeft < 0) return { level: "bad", label: "证书已过期", title, daysLeft };
  if (daysLeft === 0) return { level: "urgent", label: "证书今天到期", title, daysLeft };
  const label = `证书余 ${daysLeft} 天`;
  // Auto-renewing certificates are replaced with weeks to spare, so two weeks left means a renewal
  // has probably failed; anything longer is normal and stays quiet.
  if (daysLeft <= 7) return { level: "urgent", label, title, daysLeft };
  if (daysLeft <= 14) return { level: "soon", label, title, daysLeft };
  return { level: "ok", label, title, daysLeft };
}

export const CERT_CHIP_CLASS: Record<CertLevel, string> = {
  ok: "bg-[#0f172a]/[0.06] text-[#3d4350]",
  soon: "bg-[#FF9500]/20 font-semibold text-[#7a3600]",
  urgent: "bg-[#FF3B30]/[0.14] font-semibold text-[#b3170e]",
  bad: "bg-[#FF3B30]/[0.14] font-semibold text-[#b3170e]",
  unknown: "bg-[#0f172a]/[0.06] text-[#434a59]",
};

// ---------------------------------------------------------------- host health

export function isNodeWarning(node: NodeDto): boolean {
  if (!node.online) return false;
  const memPct = node.memTotal > 0 ? (node.memUsed / node.memTotal) * 100 : 0;
  const diskPct = node.diskTotal > 0 ? (node.diskUsed / node.diskTotal) * 100 : 0;
  const base = node.trafficUnitBase === 1000 ? 1000 : 1024;
  const limitBytes = gbToBytes(node.trafficLimitGb, base);
  const trafficPct = limitBytes > 0 ? (node.trafficUsedBytes / limitBytes) * 100 : 0;
  return node.cpuUsage >= 85 || memPct >= 90 || diskPct >= 90 || trafficPct >= 85;
}

/** Calm cyan-teal under normal disk fill; amber >= 80%, red >= 90%. */
export function diskBarColor(diskPct: number): string {
  if (diskPct >= 90) return "#dc2626";
  if (diskPct >= 80) return "#d97706";
  return "#0891b2";
}
