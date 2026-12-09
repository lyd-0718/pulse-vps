import { useMemo } from "react";
import {
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  CalendarDays,
  Cpu,
  ExternalLink,
  HardDrive,
  MemoryStick,
  RefreshCw,
  TrendingUp,
} from "lucide-react";
import type { AvailabilityResponse, NodeDto } from "../../shared/types";
import { GlassCard } from "@/components/liquid-glass";
import {
  cycleLabel,
  daysUntil,
  formatBytes,
  formatCurrency,
  formatRate,
  formatRelativeTime,
  gbToBytes,
  type SpeedUnit,
} from "../lib/format";
import { HOST_CARD_OPTICS } from "../lib/glassOptics";
import {
  describeForecast,
  diskBarColor,
  FORECAST_TEXT_CLASS,
  formatUptimePct,
  isNodeWarning,
  uptimePercent,
} from "../lib/insights";
import { UptimeBar, UptimeStripSkeleton } from "./UptimeBar";
import {
  classifyProbe,
  probeLatencyColor,
  probeLossColor,
  THREE_CARRIERS,
} from "../lib/probes";

interface NodeCardProps {
  node: NodeDto;
  /** Per-day availability for all hosts; null until the first read returns. */
  availability: AvailabilityResponse | null;
  speedUnit: SpeedUnit;
  onToggleSpeedUnit: () => void;
  onSelect: (node: NodeDto) => void;
}

function shortUptimeDays(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds <= 0) return "在线 <1 天";
  const days = Math.floor(seconds / 86400);
  if (days >= 1) return `在线 ${days} 天`;
  const hours = Math.floor(seconds / 3600);
  if (hours >= 1) return `在线 ${hours} 小时`;
  return `在线 ${Math.max(1, Math.floor(seconds / 60))} 分钟`;
}

function osShortLabel(os: string): string {
  const s = (os || "").toLowerCase();
  if (s.includes("debian")) return "Debian";
  if (s.includes("ubuntu")) return "Ubuntu";
  if (s.includes("alpine")) return "Alpine";
  if (s.includes("centos") || s.includes("rocky") || s.includes("alma")) return "RHEL";
  if (s.includes("arch")) return "Arch";
  return "Linux";
}

/** Days drawn in the card's availability strip. */
const CARD_UPTIME_DAYS = 30;

export function NodeCard({ node, availability, speedUnit, onToggleSpeedUnit, onSelect }: NodeCardProps) {
  const unitBase = node.trafficUnitBase === 1000 ? 1000 : 1024;
  const memPct = node.memTotal > 0 ? Math.min(100, (node.memUsed / node.memTotal) * 100) : 0;
  const diskPct = node.diskTotal > 0 ? Math.min(100, (node.diskUsed / node.diskTotal) * 100) : 0;
  const trafficLimitBytes = gbToBytes(node.trafficLimitGb, unitBase);
  const trafficPct =
    trafficLimitBytes > 0 ? Math.min(100, (node.trafficUsedBytes / trafficLimitBytes) * 100) : 0;

  const expireDays = daysUntil(node.expireDate);
  const forecast = describeForecast(node, Date.now());
  const uptimeSeries = availability?.series.find((s) => s.kind === "node" && s.id === node.id);
  const isWarning = isNodeWarning(node);
  const statusColor = !node.online ? "#dc2626" : isWarning ? "#d97706" : "#16a34a";

  const carrierRows = useMemo(() => {
    return THREE_CARRIERS.map((c) => {
      const probes = node.nodeProbes
        .map((probe) => ({ probe, meta: classifyProbe(probe.name, probe.target) }))
        .filter((item) => item.meta.carrier === c.id)
        .sort((a, b) => a.meta.regionOrder - b.meta.regionOrder)
        .map((item) => item.probe);

      const okList = probes.filter((p) => p.ok);
      const avgMs =
        okList.length > 0
          ? Math.round(okList.reduce((acc, p) => acc + p.latencyMs, 0) / okList.length)
          : null;
      const avgLoss =
        probes.length > 0
          ? probes.reduce((acc, p) => acc + p.lossPct, 0) / probes.length
          : null;

      return { ...c, probes, avgMs, avgLoss };
    });
  }, [node.nodeProbes]);

  const fmtSpeed = (bps: number) => formatRate(bps, speedUnit);
  const priceTag =
    node.price > 0
      ? `${formatCurrency(node.price, node.currency)} / ${cycleLabel(node.billingCycle).replace("付", "")}`
      : null;

  return (
    <GlassCard
      role="article"
      tint={0.44}
      blur={15}
      optics={HOST_CARD_OPTICS}
      onClick={() => onSelect(node)}
      className="group/card relative flex cursor-pointer flex-col gap-3 rounded-[24px] p-4 text-left transition-transform duration-200 ease-[cubic-bezier(0.22,1,0.36,1)] hover:-translate-y-0.5 motion-reduce:hover:translate-y-0"
    >
      {/* Row 1: Crisp Hardware Identity Header */}
      <div>
        <div className="flex items-center justify-between gap-2">
          <button
            type="button"
            onClick={(e) => {
              e.stopPropagation();
              onSelect(node);
            }}
            className="group flex min-w-0 items-center gap-2 rounded-md text-left focus-visible:outline-2"
          >
            <span
              aria-hidden="true"
              className="h-2.5 w-2.5 shrink-0 rounded-full"
              style={{
                backgroundColor: statusColor,
                boxShadow: `0 0 0 3px ${statusColor}22, inset 0 1px 0 rgba(255,255,255,0.45)`,
              }}
            />
            <h2 className="truncate text-[15.5px] font-semibold tracking-[-0.02em] text-[#111827] transition-colors group-hover:text-[#0058c4]">
              {node.name}
            </h2>
          </button>

          <div className="flex shrink-0 items-center gap-1.5">
            <span className="rounded-[7px] bg-white/48 px-1.5 py-0.5 font-mono-num text-[10.5px] font-medium text-[#334155] ring-1 ring-white/70">
              {osShortLabel(node.os)}
            </span>
            <span className="text-[15.5px] leading-none" aria-hidden="true">
              {node.flag || "🌐"}
            </span>
          </div>
        </div>

        {/* Clean inline telemetry metadata row (no puffy nested pills) */}
        <div className="mt-1.5 flex items-center justify-between gap-2 text-[11.5px]">
          <div className="flex min-w-0 items-center gap-1.5 truncate">
            <span
              className={`apple-nums font-medium ${
                !node.online ? "text-[#c41e14]" : "text-[#3f4859]"
              }`}
            >
              {node.online ? shortUptimeDays(node.uptime) : `离线 · ${formatRelativeTime(node.lastSeenAt)}`}
            </span>
            {priceTag && (
              <>
                <span aria-hidden="true" className="text-[#94a3b8]">·</span>
                <span className="apple-nums font-medium text-[#3f4859]">{priceTag}</span>
              </>
            )}
          </div>

          <div className="flex shrink-0 items-center gap-1.5">
            {node.renewUrl && /^https?:\/\//i.test(node.renewUrl) && (
              <a
                href={node.renewUrl}
                target="_blank"
                rel="noopener noreferrer"
                onClick={(e) => e.stopPropagation()}
                title={`直达 ${node.provider || node.name} 续费 / 控制台`}
                className="inline-flex h-6 shrink-0 items-center gap-1 rounded-[8px] bg-[#007AFF]/[0.10] px-2 text-[10.5px] font-medium text-[#0052b8] ring-1 ring-[#007AFF]/[0.16] transition hover:bg-[#007AFF]/[0.18]"
              >
                <span>续费</span>
                <ExternalLink className="h-2.5 w-2.5" aria-hidden="true" />
              </a>
            )}
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onToggleSpeedUnit();
              }}
              aria-label={`切换全局速率单位，当前 ${speedUnit === "bits" ? "Mbps" : "MB/s"}`}
              title="点击全局切换 B/s 与 bps 速率单位"
              className="inline-flex h-6 shrink-0 items-center gap-1 rounded-[8px] bg-white/48 px-2 font-mono-num text-[10.5px] font-medium text-[#334155] ring-1 ring-white/70 transition hover:bg-white/75 hover:text-[#111827]"
            >
              <span>{speedUnit === "bits" ? "Mbps" : "MB/s"}</span>
              <RefreshCw className="h-2.5 w-2.5" aria-hidden="true" />
            </button>
          </div>
        </div>
      </div>

      {/* Row 2: 2x2 Precision Resource Meters (borderless breathing space) */}
      <div className="grid grid-cols-2 gap-x-4 gap-y-2.5 pt-1">
        {/* CPU */}
        <div className="min-w-0">
          <div className="flex items-center justify-between gap-1 text-[12px]">
            <span className="inline-flex items-center gap-1.5 font-medium text-[#3f4859]">
              <Cpu className="h-3.5 w-3.5 text-[#56637a]" aria-hidden="true" />
              CPU
            </span>
            <span className="font-mono-num font-semibold text-[#111827]">
              {node.online ? `${node.cpuUsage.toFixed(1)}%` : "—"}
            </span>
          </div>
          <div className="liquid-track mt-1.5 h-[6px] w-full overflow-hidden rounded-full">
            <div
              className="meter-fill h-full rounded-full transition-all duration-300"
              style={{
                width: `${node.online ? Math.max(2, Math.min(100, node.cpuUsage)) : 0}%`,
                backgroundColor: node.cpuUsage >= 85 ? "#d97706" : "#2563eb",
              }}
            />
          </div>
          <div className="font-mono-num mt-1 truncate text-[11px] text-[#414d61]">
            {node.online
              ? `${node.load1.toFixed(2)}, ${node.load5.toFixed(2)}, ${node.load15.toFixed(2)}`
              : "未连接"}
          </div>
        </div>

        {/* Memory */}
        <div className="min-w-0">
          <div className="flex items-center justify-between gap-1 text-[12px]">
            <span className="inline-flex items-center gap-1.5 font-medium text-[#3f4859]">
              <MemoryStick className="h-3.5 w-3.5 text-[#56637a]" aria-hidden="true" />
              内存
            </span>
            <span className="font-mono-num font-semibold text-[#111827]">
              {node.online ? `${memPct.toFixed(1)}%` : "—"}
            </span>
          </div>
          <div className="liquid-track mt-1.5 h-[6px] w-full overflow-hidden rounded-full">
            <div
              className="meter-fill h-full rounded-full transition-all duration-300"
              style={{
                width: `${node.online ? Math.max(2, memPct) : 0}%`,
                backgroundColor: memPct >= 90 ? "#d97706" : "#10b981",
              }}
            />
          </div>
          <div className="font-mono-num mt-1 truncate text-[11px] text-[#414d61]">
            {node.online && node.memTotal > 0
              ? `${formatBytes(node.memUsed, 1)} / ${formatBytes(node.memTotal, 1)}`
              : "—"}
          </div>
        </div>

        {/* Disk */}
        <div className="min-w-0">
          <div className="flex items-center justify-between gap-1 text-[12px]">
            <span className="inline-flex items-center gap-1.5 font-medium text-[#3f4859]">
              <HardDrive className="h-3.5 w-3.5 text-[#56637a]" aria-hidden="true" />
              硬盘
            </span>
            <span className="font-mono-num font-semibold text-[#111827]">
              {node.online && node.diskTotal > 0 ? `${diskPct.toFixed(1)}%` : "—"}
            </span>
          </div>
          <div className="liquid-track mt-1.5 h-[6px] w-full overflow-hidden rounded-full">
            <div
              className="meter-fill h-full rounded-full transition-all duration-300"
              style={{
                width: `${node.online && node.diskTotal > 0 ? Math.max(2, diskPct) : 0}%`,
                backgroundColor: diskBarColor(diskPct),
              }}
            />
          </div>
          <div className="font-mono-num mt-1 truncate text-[11px] text-[#414d61]">
            {node.online && node.diskTotal > 0
              ? `${formatBytes(node.diskUsed, 1)} / ${formatBytes(node.diskTotal, 1)}`
              : "—"}
          </div>
        </div>

        {/* Monthly Traffic */}
        <div className="min-w-0" title={`每月 ${node.trafficResetDay} 日重置 · ${unitBase} 进制`}>
          <div className="flex items-center justify-between gap-1 text-[12px]">
            <span className="inline-flex items-center gap-1.5 font-medium text-[#3f4859]">
              <ArrowUpDown className="h-3.5 w-3.5 text-[#56637a]" aria-hidden="true" />
              流量
            </span>
            <span
              className={`font-mono-num font-semibold ${
                trafficPct >= 85 ? "text-[#9a4500]" : "text-[#111827]"
              }`}
            >
              {trafficPct.toFixed(1)}%
            </span>
          </div>
          <div className="liquid-track relative mt-1.5 h-[6px] w-full overflow-hidden rounded-full">
            {/* Lighter extension: where usage is expected to be when the cycle ends */}
            {forecast && forecast.projectedPct !== null && forecast.projectedPct > trafficPct && (
              <div
                aria-hidden="true"
                className="absolute inset-y-0 left-0 rounded-full"
                style={{
                  width: `${Math.min(100, forecast.projectedPct)}%`,
                  backgroundColor:
                    forecast.level === "ok" ? "rgba(79, 70, 229, 0.26)" : forecast.level === "warn" ? "rgba(217, 119, 6, 0.36)" : "rgba(220, 38, 38, 0.36)",
                }}
              />
            )}
            <div
              className="meter-fill relative h-full rounded-full transition-all duration-300"
              style={{
                width: `${Math.max(2, trafficPct)}%`,
                backgroundColor: trafficPct >= 85 ? "#d97706" : "#4f46e5",
              }}
            />
          </div>
          <div className="font-mono-num mt-1 truncate text-[11px] text-[#414d61]">
            {formatBytes(node.trafficUsedBytes, 1, unitBase)} / {node.trafficLimitGb} GB
          </div>
          {forecast && (
            <div
              className={`apple-nums mt-0.5 flex items-center gap-1 text-[11px] ${FORECAST_TEXT_CLASS[forecast.level]}`}
              title={forecast.detail}
            >
              <TrendingUp className="h-3 w-3 shrink-0" aria-hidden="true" />
              <span className="truncate">{forecast.headline}</span>
            </div>
          )}
        </div>
      </div>

      {/* Row 3: Luminous Frosted 3-Column Telemetry Well */}
      <div className="grid grid-cols-[1.12fr_0.94fr_0.94fr] gap-1 rounded-[14px] bg-white/38 px-1.5 py-2 text-[11px] ring-1 ring-white/62 shadow-[inset_0_1px_0_rgba(255,255,255,0.75)]">
        <div className="min-w-0 space-y-0.5 px-2">
          <div className="font-mono-num flex items-center gap-0.5 truncate font-medium text-[#156230]">
            <ArrowUp className="h-3 w-3 shrink-0" aria-hidden="true" />
            <span className="truncate">{fmtSpeed(node.netTxSpeed)}</span>
          </div>
          <div className="font-mono-num flex items-center gap-0.5 truncate font-medium text-[#0058c4]">
            <ArrowDown className="h-3 w-3 shrink-0" aria-hidden="true" />
            <span className="truncate">{fmtSpeed(node.netRxSpeed)}</span>
          </div>
        </div>

        <div className="min-w-0 space-y-0.5 px-2">
          <div className="font-mono-num flex items-center gap-0.5 truncate font-medium text-[#111827]" title="本月已用出站">
            <ArrowUp className="h-3 w-3 shrink-0 text-[#56637a]" aria-hidden="true" />
            <span className="truncate">{formatBytes(node.trafficTxCycle, 1, unitBase)}</span>
          </div>
          <div className="font-mono-num flex items-center gap-0.5 truncate text-[#3f4859]" title="本月已用入站">
            <ArrowDown className="h-3 w-3 shrink-0 text-[#56637a]" aria-hidden="true" />
            <span className="truncate">{formatBytes(node.trafficRxCycle, 1, unitBase)}</span>
          </div>
        </div>

        <div className="min-w-0 space-y-0.5 px-2">
          <div
            className={`apple-nums flex items-center gap-0.5 truncate ${
              expireDays !== null && expireDays <= 10
                ? "font-semibold text-[#9a4500]"
                : "font-medium text-[#111827]"
            }`}
            title={node.expireDate ? `到期日 ${node.expireDate}` : "未配置到期日"}
          >
            <CalendarDays className="h-3 w-3 shrink-0 text-[#56637a]" aria-hidden="true" />
            <span className="truncate">
              {expireDays === null ? "长期" : expireDays <= 0 ? "已到期" : `剩余 ${expireDays} 天`}
            </span>
          </div>
          <div
            className="apple-nums flex items-center gap-0.5 truncate text-[#3f4859]"
            title={`每月 ${node.trafficResetDay} 日重置流量周期`}
          >
            <RefreshCw className="h-2.5 w-2.5 shrink-0 text-[#56637a]" aria-hidden="true" />
            <span className="truncate">{node.trafficResetDay} 日重置</span>
          </div>
        </div>
      </div>

      {/* Row 4: Dual-Column 三网 Optical LED Matrices in Luminous Frosted Wells */}
      <div className="grid grid-cols-2 gap-2.5">
        {/* Latency Box */}
        <div className="rounded-[14px] bg-white/38 px-2.5 py-2 ring-1 ring-white/62 shadow-[inset_0_1px_0_rgba(255,255,255,0.75)]">
          <div className="mb-1.5 flex items-center justify-between text-[11px] font-medium text-[#414d61]">
            <span>延迟</span>
            <span>三网</span>
          </div>
          <div className="space-y-1.5">
            {carrierRows.map((row) => (
              <div key={`lat-${row.id}`}>
                <div className="flex items-center justify-between gap-1 text-[11.5px]">
                  <span className="inline-flex items-center gap-1.5 text-[#3f4859]">
                    <span
                      aria-hidden="true"
                      className="h-1.5 w-1.5 rounded-full"
                      style={{ backgroundColor: row.dot }}
                    />
                    {row.label}
                  </span>
                  <span className="font-mono-num font-semibold text-[#111827]">
                    {row.avgMs !== null ? `${row.avgMs} ms` : "—"}
                  </span>
                </div>
                <div className="mt-1 flex h-[6px] items-center gap-[2.5px]">
                  {row.probes.length > 0
                    ? row.probes.map((p) => (
                        <span
                          key={p.targetId}
                          title={`${p.name}: ${p.ok ? `${p.latencyMs.toFixed(1)} ms` : "超时"}`}
                          className="led-seg h-full flex-1 rounded-[2.5px]"
                          style={{ backgroundColor: probeLatencyColor(p.ok, p.latencyMs) }}
                        />
                      ))
                    : Array.from({ length: 7 }).map((_, i) => (
                        <span key={i} className="h-full flex-1 rounded-[2.5px] bg-[#0f172a]/[0.09]" />
                      ))}
                </div>
              </div>
            ))}
          </div>
        </div>

        {/* Packet Loss Box */}
        <div className="rounded-[14px] bg-white/38 px-2.5 py-2 ring-1 ring-white/62 shadow-[inset_0_1px_0_rgba(255,255,255,0.75)]">
          <div className="mb-1.5 flex items-center justify-between text-[11px] font-medium text-[#414d61]">
            <span>丢包</span>
            <span>三网</span>
          </div>
          <div className="space-y-1.5">
            {carrierRows.map((row) => (
              <div key={`loss-${row.id}`}>
                <div className="flex items-center justify-between gap-1 text-[11.5px]">
                  <span className="inline-flex items-center gap-1.5 text-[#3f4859]">
                    <span
                      aria-hidden="true"
                      className="h-1.5 w-1.5 rounded-full"
                      style={{ backgroundColor: row.dot }}
                    />
                    {row.label}
                  </span>
                  <span
                    className={`font-mono-num font-semibold ${
                      row.avgLoss !== null && row.avgLoss > 0 ? "text-[#9a4500]" : "text-[#111827]"
                    }`}
                  >
                    {row.avgLoss !== null ? `${row.avgLoss.toFixed(1)}%` : "—"}
                  </span>
                </div>
                <div className="mt-1 flex h-[6px] items-center gap-[2.5px]">
                  {row.probes.length > 0
                    ? row.probes.map((p) => (
                        <span
                          key={p.targetId}
                          title={`${p.name}: 丢包 ${p.lossPct.toFixed(1)}%`}
                          className="led-seg h-full flex-1 rounded-[2.5px]"
                          style={{ backgroundColor: probeLossColor(p.ok, p.lossPct) }}
                        />
                      ))
                    : Array.from({ length: 7 }).map((_, i) => (
                        <span key={i} className="h-full flex-1 rounded-[2.5px] bg-[#0f172a]/[0.09]" />
                      ))}
                </div>
              </div>
            ))}
          </div>
        </div>
      </div>

      {/* Row 5: availability, one small bar per day */}
      <div className="flex items-center gap-2.5">
        <span className="shrink-0 text-[11.5px] font-medium text-[#3f4859]">可用</span>
        <div className="min-w-0 flex-1">
          {availability ? (
            <UptimeBar
              compact
              height={14}
              days={CARD_UPTIME_DAYS}
              dayKeys={availability.days}
              series={uptimeSeries}
              label={node.name}
              now={availability.serverTime}
            />
          ) : (
            <UptimeStripSkeleton />
          )}
        </div>
        <span
          className="apple-nums w-[46px] shrink-0 text-right text-[11.5px] font-semibold text-[#111827]"
          title={`近 ${CARD_UPTIME_DAYS} 天可用率`}
        >
          {formatUptimePct(uptimeSeries ? uptimePercent(uptimeSeries.days.slice(-CARD_UPTIME_DAYS)) : null)}
        </span>
      </div>
    </GlassCard>
  );
}
