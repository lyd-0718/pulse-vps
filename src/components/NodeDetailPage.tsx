import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import {
  Activity,
  AlertCircle,
  ArrowDown,
  ArrowUp,
  ArrowUpDown,
  Cpu,
  ExternalLink,
  MemoryStick,
  Pencil,
  Terminal,
  Trash2,
  TrendingUp,
} from "lucide-react";
import {
  Area,
  AreaChart,
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from "recharts";
import type { AvailabilityResponse, HistoryPoint, NodeDto, NodeProbeResult } from "../../shared/types";
import { fetchNodeHistory } from "../lib/api";
import {
  cycleLabel,
  daysUntil,
  formatBytes,
  formatCurrency,
  formatRate,
  formatRelativeTime,
  formatShortDateTime,
  formatShortTime,
  formatUptime,
  gbToBytes,
  type SpeedUnit,
} from "../lib/format";
import { classifyProbe, probeTextToneClass, THREE_CARRIERS, type ProbeCarrier } from "../lib/probes";
import { describeForecast, diskBarColor, FORECAST_TEXT_CLASS, formatUptimePct, uptimePercent } from "../lib/insights";
import { PrecisionTunerBar } from "./PrecisionTunerBar";
import { UptimeBar, UptimeStripSkeleton } from "./UptimeBar";
import { CopyMorphButton } from "./ui-moments/CopyMorphButton";
import { LeafSegmentedControl } from "./ui-moments/LeafSegmentedControl";

interface NodeDetailPageProps {
  node: NodeDto;
  /** Per-day availability for all hosts and sites; null until the first read returns. */
  availability: AvailabilityResponse | null;
  now: number;
  authenticated: boolean;
  speedUnit: SpeedUnit;
  onToggleSpeedUnit: () => void;
  onEdit: (node: NodeDto) => void;
  onInstallCmd: (node: NodeDto) => void;
  onDelete: (node: NodeDto) => void;
}

type HistoryRange = "1h" | "6h" | "24h" | "7d" | "30d";
type MatrixCarrier = Exclude<ProbeCarrier, "global">;

const RANGE_OPTIONS: ReadonlyArray<{ id: HistoryRange; label: string }> = [
  { id: "1h", label: "1h" },
  { id: "6h", label: "6h" },
  { id: "24h", label: "24h" },
  { id: "7d", label: "7d" },
  { id: "30d", label: "30d" },
];

const CARRIER_COLUMNS = THREE_CARRIERS;

const TOOLTIP_STYLE = {
  backgroundColor: "rgba(255, 255, 255, 0.96)",
  backdropFilter: "blur(20px)",
  border: "none",
  borderRadius: "10px",
  boxShadow: "0 2px 6px rgba(15, 23, 42, 0.06), 0 14px 32px -10px rgba(15, 23, 42, 0.18)",
  fontSize: "11.5px",
  lineHeight: 1.45,
  padding: "6px 10px",
  color: "#1d1d1f",
};
const TOOLTIP_ITEM_STYLE = { padding: 0 };
const TOOLTIP_LABEL_STYLE = { color: "#3d4350", marginBottom: 2 };

const AXIS_TICK = { fontSize: 10.5, fill: "#434a59" };
const GRID_STROKE = "rgba(29,29,31,0.07)";

/** Height of one metric plot; the last one adds room for the shared time axis. */
const PLOT_HEIGHT = 84;
const TIME_AXIS_HEIGHT = 20;
/** Days drawn in the page's availability bar (the side column is narrow). */
const PAGE_UPTIME_DAYS = 60;

interface MatrixRow {
  group: string;
  order: number;
  cells: Partial<Record<MatrixCarrier, NodeProbeResult>>;
}

function buildProbeMatrix(probes: NodeProbeResult[]) {
  const rows = new Map<string, MatrixRow>();
  const globalProbes: NodeProbeResult[] = [];
  const customProbes: Array<{ probe: NodeProbeResult; carrierLabel: string }> = [];

  for (const probe of probes) {
    const meta = classifyProbe(probe.name, probe.target);
    if (meta.carrier === "global") {
      globalProbes.push(probe);
      continue;
    }
    const carrier = meta.carrier as MatrixCarrier;
    if (meta.regionOrder >= 9) {
      customProbes.push({ probe, carrierLabel: meta.carrierLabel });
      continue;
    }
    const row = rows.get(meta.regionGroup) ?? { group: meta.regionGroup, order: meta.regionOrder, cells: {} };
    if (row.cells[carrier]) {
      customProbes.push({ probe, carrierLabel: meta.carrierLabel });
    } else {
      row.cells[carrier] = probe;
    }
    rows.set(meta.regionGroup, row);
  }

  const matrixRows = [...rows.values()].sort((a, b) => a.order - b.order);

  const carrierAvg: Record<MatrixCarrier, number | null> = { ct: null, cu: null, cm: null };
  for (const col of CARRIER_COLUMNS) {
    const ok = matrixRows
      .map((row) => row.cells[col.id])
      .filter((p): p is NodeProbeResult => !!p && p.ok);
    carrierAvg[col.id] = ok.length > 0 ? ok.reduce((sum, p) => sum + p.latencyMs, 0) / ok.length : null;
  }

  const okAll = probes.filter((p) => p.ok);
  const avgMs = okAll.length > 0 ? okAll.reduce((sum, p) => sum + p.latencyMs, 0) / okAll.length : null;
  const latestProbeTs = probes.reduce((max, p) => Math.max(max, p.ts || 0), 0);

  return {
    matrixRows,
    globalProbes,
    customProbes,
    carrierAvg,
    okCount: okAll.length,
    totalCount: probes.length,
    avgMs,
    latestProbeTs,
  };
}

function LatencyCell({ probe }: { probe?: NodeProbeResult }) {
  if (!probe) {
    return <span className="text-[#9ca3af]">—</span>;
  }
  if (!probe.ok) {
    return <span className="font-mono-num font-semibold text-[#c41e14]">超时</span>;
  }
  return (
    <span
      className={`font-mono-num font-semibold ${probeTextToneClass(probe.ok, probe.latencyMs, probe.lossPct)}`}
      title={`${probe.name} · ${probe.target}`}
    >
      {probe.latencyMs.toFixed(1)}
      <span className="ml-0.5 text-[10.5px] font-medium text-[#474e5c]">ms</span>
      {probe.lossPct > 0 && (
        <span className="ml-1.5 text-[10.5px] font-semibold text-[#9a4500]">{probe.lossPct.toFixed(0)}% 丢包</span>
      )}
    </span>
  );
}

function SectionHeading({
  title,
  note,
  children,
}: {
  title: ReactNode;
  note?: ReactNode;
  children?: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-x-4 gap-y-2">
      <div className="min-w-0">
        <h3 className="text-[15.5px] font-semibold tracking-[-0.015em] text-[#1d1d1f]">{title}</h3>
        {note && <p className="mt-0.5 text-[12px] text-[#434a59]">{note}</p>}
      </div>
      {children}
    </div>
  );
}

/** A live reading on the left, its history on the right. Rows share one column grid so both align. */
function MetricRow({
  icon,
  label,
  readout,
  children,
}: {
  icon: ReactNode;
  label: ReactNode;
  readout: ReactNode;
  children: ReactNode;
}) {
  return (
    <div className="grid items-start gap-x-4 gap-y-2 sm:grid-cols-[176px_minmax(0,1fr)]">
      <div className="min-w-0">
        <div className="flex items-center gap-1.5 text-[12.5px] font-medium text-[#3f4859]">
          <span className="text-[#56637a]" aria-hidden="true">
            {icon}
          </span>
          {label}
        </div>
        <div className="mt-1.5">{readout}</div>
      </div>
      <div className="min-w-0">{children}</div>
    </div>
  );
}

function BigReading({ children }: { children: ReactNode }) {
  return (
    <div className="font-mono-num text-[22px] font-semibold leading-none tracking-[-0.02em] text-[#111827]">
      {children}
    </div>
  );
}

function ReadingNote({ children }: { children: ReactNode }) {
  return <div className="font-mono-num mt-1.5 text-[11.5px] leading-[1.5] text-[#414d61]">{children}</div>;
}

function LedgerGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div>
      <div className="text-[11.5px] font-semibold tracking-[0.01em] text-[#474e5c]">{title}</div>
      <dl className="mt-1">{children}</dl>
    </div>
  );
}

function LedgerRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-4 py-[7px]">
      <dt className="shrink-0 text-[12.5px] text-[#3d4350]">{label}</dt>
      <dd className="min-w-0 text-right text-[12.5px] text-[#1d1d1f]">{children}</dd>
    </div>
  );
}

/**
 * Host page. Two columns on wide screens:
 *   - main: what the host is doing (each live reading beside its own history, on one shared time
 *     axis), how its routes to the three carriers look, and what it runs;
 *   - side: what the host is (availability, quota and where it is heading, disk, bill, hardware).
 * On narrower screens the side column splits around the main one: state and quota first, the
 * reference ledger last.
 */
export function NodeDetailPage({
  node,
  availability,
  now,
  authenticated,
  speedUnit,
  onToggleSpeedUnit,
  onEdit,
  onInstallCmd,
  onDelete,
}: NodeDetailPageProps) {
  const [range, setRange] = useState<HistoryRange>("1h");
  const [history, setHistory] = useState<HistoryPoint[]>([]);
  const [loadingHistory, setLoadingHistory] = useState(false);
  const [historyError, setHistoryError] = useState("");
  const [retrySeq, setRetrySeq] = useState(0);

  const loadHistory = useCallback(() => {
    setRetrySeq((n) => n + 1);
  }, []);

  useEffect(() => {
    let active = true;
    setHistoryError("");
    setLoadingHistory(true);
    fetchNodeHistory(node.id, range)
      .then((res) => {
        if (active) setHistory(res.points);
      })
      .catch((err) => {
        if (active) {
          setHistory([]);
          setHistoryError(err instanceof Error ? err.message : "历史趋势加载失败");
        }
      })
      .finally(() => {
        if (active) setLoadingHistory(false);
      });
    return () => {
      active = false;
    };
  }, [node.id, range, retrySeq]);

  const online = node.online;
  const unitBase = node.trafficUnitBase === 1000 ? 1000 : 1024;
  const memPct = node.memTotal > 0 ? (node.memUsed / node.memTotal) * 100 : 0;
  const swapPct = node.swapTotal > 0 ? (node.swapUsed / node.swapTotal) * 100 : 0;
  const diskPct = node.diskTotal > 0 ? (node.diskUsed / node.diskTotal) * 100 : 0;
  const trafficLimitBytes = gbToBytes(node.trafficLimitGb, unitBase);
  const trafficPct =
    trafficLimitBytes > 0 ? Math.min(100, (node.trafficUsedBytes / trafficLimitBytes) * 100) : 0;
  const rxShare =
    trafficLimitBytes > 0 ? Math.min(100, (node.trafficRxCycle / trafficLimitBytes) * 100) : 0;
  const expireDays = daysUntil(node.expireDate);
  const hasRenewUrl = !!node.renewUrl && /^https?:\/\//i.test(node.renewUrl);
  const forecast = describeForecast(node, now);
  const uptimeSeries = availability?.series.find((s) => s.kind === "node" && s.id === node.id);

  const rateUnitLabel = speedUnit === "bits" ? "Mbps" : "MB/s";
  const chartData = useMemo(
    () =>
      history.map((h) => ({
        label: range === "7d" || range === "30d" ? formatShortDateTime(h.ts) : formatShortTime(h.ts),
        cpu: h.cpu,
        memPct: h.memPct,
        rxRate:
          speedUnit === "bits"
            ? Number(((h.rxSpeed * 8) / 1_000_000).toFixed(2))
            : Number((h.rxSpeed / (1024 * 1024)).toFixed(2)),
        txRate:
          speedUnit === "bits"
            ? Number(((h.txSpeed * 8) / 1_000_000).toFixed(2))
            : Number((h.txSpeed / (1024 * 1024)).toFixed(2)),
        ctMs: h.probes?.ctMs ?? null,
        cuMs: h.probes?.cuMs ?? null,
        cmMs: h.probes?.cmMs ?? null,
      })),
    [history, range, speedUnit],
  );
  const hasProbeHistory = chartData.some((d) => d.ctMs !== null || d.cuMs !== null || d.cmMs !== null);

  const probeMatrix = useMemo(() => buildProbeMatrix(node.nodeProbes), [node.nodeProbes]);
  const showLatencyRow = hasProbeHistory || probeMatrix.matrixRows.length > 0;

  const trafficModeLabel =
    node.trafficMode === "tx" ? "仅出站 (Tx)" : node.trafficMode === "max" ? "取最大值" : "双向累加 (Rx+Tx)";

  /** A plot area that holds its height while loading or when there is nothing to draw. */
  const plot = (withTimeAxis: boolean, chart: ReactNode) => {
    const height = PLOT_HEIGHT + (withTimeAxis ? TIME_AXIS_HEIGHT : 0);
    if (loadingHistory && chartData.length === 0) {
      return <div aria-hidden="true" className="animate-pulse rounded-[8px] bg-[#0f172a]/[0.05]" style={{ height }} />;
    }
    if (chartData.length === 0) {
      return <div aria-hidden="true" className="rounded-[8px] bg-[#0f172a]/[0.03]" style={{ height }} />;
    }
    return (
      <div className={`w-full transition-opacity ${loadingHistory ? "opacity-50" : ""}`} style={{ height }}>
        <ResponsiveContainer width="100%" height="100%">
          {chart}
        </ResponsiveContainer>
      </div>
    );
  };
  const timeAxis = (visible: boolean) => (
    <XAxis
      dataKey="label"
      hide={!visible}
      height={TIME_AXIS_HEIGHT}
      axisLine={false}
      tickLine={false}
      tick={AXIS_TICK}
      minTickGap={40}
    />
  );
  const tooltip = (
    <Tooltip
      contentStyle={TOOLTIP_STYLE}
      itemStyle={TOOLTIP_ITEM_STYLE}
      labelStyle={TOOLTIP_LABEL_STYLE}
      wrapperStyle={{ zIndex: 20 }}
    />
  );
  const chartMargin = { top: 4, right: 2, bottom: 0, left: 0 };

  return (
    <div className="space-y-5">
      {/* On the canvas: state, where the host is and how to reach it. The name is in the page header above. */}
      <header className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 px-1">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2.5 gap-y-2">
          <span
            className={`inline-flex items-center gap-1.5 rounded-full bg-white/55 px-2.5 py-1 text-[12px] font-medium ${
              online ? "text-[#0f5226]" : "text-[#b3170e]"
            }`}
          >
            <span
              aria-hidden="true"
              className="h-1.5 w-1.5 rounded-full"
              style={{ backgroundColor: online ? "#16a34a" : "#dc2626" }}
            />
            {online ? `在线 · 已运行 ${formatUptime(node.uptime)}` : `离线 · ${formatRelativeTime(node.lastSeenAt)}失联`}
          </span>
          <span className="ink-2 flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1 text-[12.5px]">
            {node.provider && <span className="font-medium text-[#1d1d1f]">{node.provider}</span>}
            {node.region && (
              <>
                {node.provider && <span aria-hidden="true" className="opacity-45">·</span>}
                <span>{node.region}</span>
              </>
            )}
            <span aria-hidden="true" className="opacity-45">·</span>
            <span className="font-mono-num text-[#1d1d1f]">{node.ip || "未上报 IP"}</span>
            {node.ip && !node.ip.includes("*") && (
              <CopyMorphButton
                text={node.ip}
                variant="inline"
                label="复制"
                copiedLabel="已复制"
                className="!min-h-[22px] !px-1.5 text-[11px]"
              />
            )}
          </span>
          {node.tags.map((tag) => (
            <span key={tag} className="rounded-full bg-white/45 px-2.5 py-1 text-[11.5px] font-medium text-[#004aa8]">
              {tag}
            </span>
          ))}
        </div>

        {authenticated && (
          <div className="flex flex-wrap items-center gap-2">
            {hasRenewUrl && (
              <a
                href={node.renewUrl}
                target="_blank"
                rel="noopener noreferrer"
                className="liquid-btn inline-flex min-h-[36px] items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium text-[#0058c4]"
              >
                <ExternalLink className="h-3.5 w-3.5" /> 前往续费
              </a>
            )}
            <button
              type="button"
              onClick={() => onInstallCmd(node)}
              className="liquid-btn inline-flex min-h-[36px] items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium"
            >
              <Terminal className="h-3.5 w-3.5 opacity-75" /> 部署命令
            </button>
            <button
              type="button"
              onClick={() => onEdit(node)}
              className="liquid-btn inline-flex min-h-[36px] items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium"
            >
              <Pencil className="h-3.5 w-3.5 opacity-75" /> 编辑配置
            </button>
            <button
              type="button"
              onClick={() => onDelete(node)}
              className="liquid-btn inline-flex min-h-[36px] items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium text-[#c41e14]"
            >
              <Trash2 className="h-3.5 w-3.5" /> 删除主机
            </button>
          </div>
        )}
      </header>

      <div className="grid gap-5 xl:grid-cols-[minmax(0,1fr)_336px] xl:items-start">
        {/* Side, first half: availability, quota, disk. Leads the page on narrow screens. */}
        <section
          className="liquid-glass order-1 grid gap-x-10 gap-y-6 rounded-[16px] p-5 md:grid-cols-2 xl:col-start-2 xl:row-start-1 xl:grid-cols-1"
          aria-label="状态与配额"
        >
          <div className="space-y-6">
            <div>
              <div className="mb-2.5 flex items-baseline justify-between gap-3">
                <h3 className="text-[13.5px] font-semibold text-[#1d1d1f]">可用状态</h3>
                <span className="apple-nums text-[13.5px] font-semibold text-[#1d1d1f]">
                  {formatUptimePct(uptimeSeries ? uptimePercent(uptimeSeries.days.slice(-PAGE_UPTIME_DAYS)) : null)}
                </span>
              </div>
              {availability ? (
                <UptimeBar
                  dayKeys={availability.days}
                  days={PAGE_UPTIME_DAYS}
                  height={22}
                  series={uptimeSeries}
                  label={node.name}
                  now={now}
                />
              ) : (
                <>
                  <UptimeStripSkeleton height={22} />
                  <div className="mt-1.5 h-[17px]" />
                </>
              )}
            </div>

            <div>
              <div className="flex items-baseline justify-between gap-3">
                <h3 className="text-[13.5px] font-semibold text-[#1d1d1f]">硬盘</h3>
                <span className="font-mono-num text-[13.5px] font-semibold text-[#1d1d1f]">
                  {node.diskTotal > 0 ? `${diskPct.toFixed(1)}%` : "—"}
                </span>
              </div>
              <div className="liquid-track mt-2.5 h-[6px] w-full overflow-hidden rounded-full">
                <div
                  className="meter-fill h-full rounded-full transition-all duration-300"
                  style={{
                    width: `${node.diskTotal > 0 ? Math.max(2, Math.min(100, diskPct)) : 0}%`,
                    backgroundColor: diskBarColor(diskPct),
                  }}
                />
              </div>
              <div className="font-mono-num mt-2 text-[11.5px] text-[#414d61]">
                {node.diskTotal > 0
                  ? `${formatBytes(node.diskUsed, 1)} / ${formatBytes(node.diskTotal, 1)}`
                  : "未上报"}
              </div>
            </div>
          </div>

          <div>
            <div className="flex items-baseline justify-between gap-3">
              <h3 className="text-[13.5px] font-semibold text-[#1d1d1f]">本月流量</h3>
              <span className={`font-mono-num text-[13.5px] font-semibold ${trafficPct >= 85 ? "text-[#9a4500]" : "text-[#1d1d1f]"}`}>
                {trafficPct.toFixed(1)}%
              </span>
            </div>
            <div className="apple-nums mt-1 text-[12.5px] text-[#3d4350]">
              <span className="font-semibold text-[#1d1d1f]">{formatBytes(node.trafficUsedBytes, 2, unitBase)}</span>
              {" / "}
              {node.trafficLimitGb} GB
            </div>
            <div className="mt-0.5">
              <PrecisionTunerBar
                percent={trafficPct}
                rxPercent={rxShare}
                rxBytes={node.trafficRxCycle}
                txBytes={node.trafficTxCycle}
                limitGb={node.trafficLimitGb}
                unitBase={unitBase}
                warning={trafficPct >= 85}
                projectedPercent={forecast?.projectedPct ?? null}
              />
            </div>
            {forecast && (
              <p className={`mt-2.5 flex items-start gap-1.5 text-[12.5px] leading-[1.5] ${FORECAST_TEXT_CLASS[forecast.level]}`}>
                <TrendingUp className="mt-[2px] h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                <span>{forecast.detail}</span>
              </p>
            )}
            <p className="mt-2 text-[11.5px] text-[#434a59]">
              每月 {node.trafficResetDay} 日重置 · {trafficModeLabel} · {unitBase} 进制
            </p>
          </div>
        </section>

        {/* Main column */}
        <div className="order-2 min-w-0 space-y-5 xl:col-start-1 xl:row-span-2 xl:row-start-1">
          {/* Each live reading beside its own history; every plot shares one time axis and one cursor */}
          <section className="liquid-glass rounded-[16px] p-5 sm:p-6" aria-label="指标">
            <SectionHeading title="指标" note="此刻的读数与它的历史，每分钟采样">
              <LeafSegmentedControl
                size="sm"
                ariaLabel="选择历史时间范围"
                value={range}
                onChange={setRange}
                options={RANGE_OPTIONS}
              />
            </SectionHeading>

            {historyError ? (
              <div className="mt-4 flex flex-wrap items-center gap-3 text-[12.5px] font-medium text-[#c41e14]">
                <span className="inline-flex items-center gap-1.5">
                  <AlertCircle className="h-4 w-4" aria-hidden="true" />
                  历史曲线加载失败：{historyError}
                </span>
                <button
                  type="button"
                  onClick={loadHistory}
                  className="liquid-btn min-h-[32px] rounded-full px-3.5 text-[12px] font-medium text-[#1d1d1f]"
                >
                  重新加载
                </button>
              </div>
            ) : (
              !loadingHistory &&
              chartData.length === 0 && (
                <p className="mt-4 text-[12.5px] text-[#434a59]">这个时间段还没有采样，采集端上线后每分钟写入一次。</p>
              )
            )}

            <div className="mt-5 space-y-6">
              <MetricRow
                icon={<Cpu className="h-3.5 w-3.5" />}
                label="CPU"
                readout={
                  <>
                    <BigReading>{online ? `${node.cpuUsage.toFixed(1)}%` : "—"}</BigReading>
                    <ReadingNote>
                      {online ? (
                        <>
                          负载 {node.load1.toFixed(2)} / {node.load5.toFixed(2)} / {node.load15.toFixed(2)}
                          <br />
                          {node.cpuCores} 核
                        </>
                      ) : (
                        "未连接"
                      )}
                    </ReadingNote>
                  </>
                }
              >
                {plot(
                  false,
                  <AreaChart data={chartData} syncId="host-metrics" margin={chartMargin}>
                    <defs>
                      <linearGradient id="hostCpuFill" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor="#007AFF" stopOpacity={0.24} />
                        <stop offset="100%" stopColor="#007AFF" stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid vertical={false} stroke={GRID_STROKE} />
                    {timeAxis(false)}
                    <YAxis domain={[0, 100]} ticks={[0, 50, 100]} axisLine={false} tickLine={false} tick={AXIS_TICK} width={34} />
                    {tooltip}
                    <Area type="monotone" dataKey="cpu" name="CPU %" stroke="#007AFF" fill="url(#hostCpuFill)" strokeWidth={1.7} isAnimationActive={false} />
                  </AreaChart>,
                )}
              </MetricRow>

              <MetricRow
                icon={<MemoryStick className="h-3.5 w-3.5" />}
                label="内存"
                readout={
                  <>
                    <BigReading>{online && node.memTotal > 0 ? `${memPct.toFixed(1)}%` : "—"}</BigReading>
                    <ReadingNote>
                      {node.memTotal > 0 ? (
                        <>
                          {formatBytes(node.memUsed, 1)} / {formatBytes(node.memTotal, 1)}
                          <br />
                          {node.swapTotal > 0 ? `Swap ${swapPct.toFixed(0)}%` : "未启用 Swap"}
                        </>
                      ) : (
                        "未上报"
                      )}
                    </ReadingNote>
                  </>
                }
              >
                {plot(
                  false,
                  <AreaChart data={chartData} syncId="host-metrics" margin={chartMargin}>
                    <defs>
                      <linearGradient id="hostMemFill" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor="#10b981" stopOpacity={0.24} />
                        <stop offset="100%" stopColor="#10b981" stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid vertical={false} stroke={GRID_STROKE} />
                    {timeAxis(false)}
                    <YAxis domain={[0, 100]} ticks={[0, 50, 100]} axisLine={false} tickLine={false} tick={AXIS_TICK} width={34} />
                    {tooltip}
                    <Area type="monotone" dataKey="memPct" name="内存 %" stroke="#10b981" fill="url(#hostMemFill)" strokeWidth={1.7} isAnimationActive={false} />
                  </AreaChart>,
                )}
              </MetricRow>

              <MetricRow
                icon={<ArrowUpDown className="h-3.5 w-3.5" />}
                label={
                  <span className="inline-flex items-center gap-1.5">
                    <span>带宽</span>
                    <button
                      type="button"
                      onClick={onToggleSpeedUnit}
                      aria-label={`切换全局速率单位，当前 ${rateUnitLabel}`}
                      title="点击切换 MB/s 与 Mbps"
                      className="rounded-[5px] bg-[#0f172a]/[0.06] px-1.5 py-0.5 font-mono-num text-[10px] font-semibold text-[#334155] transition hover:bg-[#0f172a]/[0.11]"
                    >
                      {rateUnitLabel}
                    </button>
                  </span>
                }
                readout={
                  <>
                    <div className="font-mono-num space-y-1 text-[15.5px] font-semibold leading-none tracking-[-0.01em]">
                      <div className="flex items-center gap-1 text-[#0058c4]">
                        <ArrowDown className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                        <span className="truncate">{online ? formatRate(node.netRxSpeed, speedUnit) : "—"}</span>
                      </div>
                      <div className="flex items-center gap-1 text-[#0b6b78]">
                        <ArrowUp className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                        <span className="truncate">{online ? formatRate(node.netTxSpeed, speedUnit) : "—"}</span>
                      </div>
                    </div>
                    <ReadingNote>{online ? `${node.tcpConns} 连接 · ${node.procCount} 进程` : "未连接"}</ReadingNote>
                  </>
                }
              >
                {plot(
                  !showLatencyRow,
                  <AreaChart data={chartData} syncId="host-metrics" margin={chartMargin}>
                    <defs>
                      <linearGradient id="hostTxFill" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor="#30B0C7" stopOpacity={0.22} />
                        <stop offset="100%" stopColor="#30B0C7" stopOpacity={0} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid vertical={false} stroke={GRID_STROKE} />
                    {timeAxis(!showLatencyRow)}
                    <YAxis tickCount={3} axisLine={false} tickLine={false} tick={AXIS_TICK} width={34} />
                    {tooltip}
                    <Area type="monotone" dataKey="rxRate" name={`下行 ${rateUnitLabel}`} stroke="#007AFF" fill="none" strokeWidth={1.7} isAnimationActive={false} />
                    <Area type="monotone" dataKey="txRate" name={`上行 ${rateUnitLabel}`} stroke="#30B0C7" fill="url(#hostTxFill)" strokeWidth={1.7} isAnimationActive={false} />
                  </AreaChart>,
                )}
              </MetricRow>

              {showLatencyRow && (
                <MetricRow
                  icon={<Activity className="h-3.5 w-3.5" />}
                  label="三网延迟"
                  readout={
                    <ul className="font-mono-num space-y-1 text-[12.5px]">
                      {CARRIER_COLUMNS.map((col) => {
                        const avg = probeMatrix.carrierAvg[col.id];
                        return (
                          <li key={col.id} className="flex items-center justify-between gap-2 sm:max-w-[140px]">
                            <span className="inline-flex items-center gap-1.5 text-[#3d4350]">
                              <i aria-hidden="true" className="h-1.5 w-1.5 rounded-full" style={{ backgroundColor: col.dot }} />
                              {col.label}
                            </span>
                            <span className="font-semibold text-[#111827]">
                              {avg !== null ? `${avg.toFixed(0)} ms` : "—"}
                            </span>
                          </li>
                        );
                      })}
                    </ul>
                  }
                >
                  {plot(
                    true,
                    <LineChart data={chartData} syncId="host-metrics" margin={chartMargin}>
                      <CartesianGrid vertical={false} stroke={GRID_STROKE} />
                      {timeAxis(true)}
                      <YAxis tickCount={3} axisLine={false} tickLine={false} tick={AXIS_TICK} width={34} />
                      {tooltip}
                      <Line type="monotone" dataKey="ctMs" name="电信 ms" stroke="#2563eb" strokeWidth={1.6} dot={false} connectNulls isAnimationActive={false} />
                      <Line type="monotone" dataKey="cuMs" name="联通 ms" stroke="#e11d48" strokeWidth={1.6} dot={false} connectNulls isAnimationActive={false} />
                      <Line type="monotone" dataKey="cmMs" name="移动 ms" stroke="#16a34a" strokeWidth={1.6} dot={false} connectNulls isAnimationActive={false} />
                    </LineChart>,
                  )}
                </MetricRow>
              )}
            </div>
          </section>

          {/* Routes to the three carriers, measured from this host */}
          <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
            <SectionHeading
              title="三网线路拨测"
              note={
                probeMatrix.totalCount > 0
                  ? `${probeMatrix.okCount} / ${probeMatrix.totalCount} 条线路可达${
                      probeMatrix.avgMs !== null ? ` · 均值 ${probeMatrix.avgMs.toFixed(1)} ms` : ""
                    }${
                      !online && probeMatrix.latestProbeTs > 0
                        ? ` · 主机离线，显示 ${formatRelativeTime(probeMatrix.latestProbeTs)}的结果`
                        : ""
                    }`
                  : "Agent 每 20 秒从主机侧向各运营商发起一次 TCPing"
              }
            />

            {probeMatrix.totalCount === 0 ? (
              <div className="mt-6 py-10 text-center text-[12.5px] text-[#434a59]">暂无线路拨测数据</div>
            ) : (
              <div className="mt-4">
                {probeMatrix.matrixRows.length > 0 && (
                  <table className="w-full border-separate border-spacing-0 text-[12.5px]">
                    <thead>
                      <tr className="text-[11.5px] text-[#414d61]">
                        <th scope="col" className="py-1.5 pr-3 pl-2.5 text-left font-medium">
                          地区
                        </th>
                        {CARRIER_COLUMNS.map((col) => (
                          <th key={col.id} scope="col" className="px-2.5 py-1.5 text-right font-medium">
                            <span className="inline-flex items-center gap-1.5">
                              <i aria-hidden="true" className="h-1.5 w-1.5 rounded-full" style={{ backgroundColor: col.dot }} />
                              {col.label}
                            </span>
                          </th>
                        ))}
                      </tr>
                    </thead>
                    <tbody>
                      {probeMatrix.matrixRows.map((row, idx) => {
                        const [area, city] = row.group.split(" · ");
                        return (
                          <tr key={row.group} className={idx % 2 === 0 ? "bg-[#0f172a]/[0.028]" : ""}>
                            <th
                              scope="row"
                              className="rounded-l-[8px] py-2.5 pr-3 pl-2.5 text-left font-medium text-[#1d1d1f]"
                            >
                              {city ?? area}
                              {city && <span className="ml-1.5 text-[11px] font-normal text-[#474e5c]">{area}</span>}
                            </th>
                            {CARRIER_COLUMNS.map((col, colIdx) => (
                              <td
                                key={col.id}
                                className={`px-2.5 py-2.5 text-right whitespace-nowrap ${
                                  colIdx === CARRIER_COLUMNS.length - 1 ? "rounded-r-[8px]" : ""
                                }`}
                              >
                                <LatencyCell probe={row.cells[col.id]} />
                              </td>
                            ))}
                          </tr>
                        );
                      })}
                    </tbody>
                    <tfoot>
                      <tr className="text-[12px]">
                        <th scope="row" className="pt-3 pr-3 pl-2.5 text-left font-medium text-[#414d61]">
                          均值
                        </th>
                        {CARRIER_COLUMNS.map((col) => {
                          const avg = probeMatrix.carrierAvg[col.id];
                          return (
                            <td key={col.id} className="px-2.5 pt-3 text-right whitespace-nowrap">
                              {avg !== null ? (
                                <span className="font-mono-num font-semibold text-[#1d1d1f]">
                                  {avg.toFixed(1)}
                                  <span className="ml-0.5 text-[10.5px] font-medium text-[#474e5c]">ms</span>
                                </span>
                              ) : (
                                <span className="text-[#9ca3af]">—</span>
                              )}
                            </td>
                          );
                        })}
                      </tr>
                    </tfoot>
                  </table>
                )}

                {probeMatrix.globalProbes.length > 0 && (
                  <div className="mt-5 flex flex-wrap items-baseline gap-x-5 gap-y-1.5 px-2.5 text-[12.5px]">
                    <span className="text-[11.5px] font-semibold tracking-[0.01em] text-[#474e5c]">海外基准</span>
                    {probeMatrix.globalProbes.map((p) => (
                      <span key={p.targetId} className="inline-flex items-baseline gap-2">
                        <span className="text-[#3d4350]">{p.name}</span>
                        <LatencyCell probe={p} />
                      </span>
                    ))}
                  </div>
                )}

                {probeMatrix.customProbes.length > 0 && (
                  <div className="mt-4 px-2.5">
                    <div className="text-[11.5px] font-semibold tracking-[0.01em] text-[#474e5c]">其他线路</div>
                    <ul className="mt-1">
                      {probeMatrix.customProbes.map(({ probe, carrierLabel }) => (
                        <li key={probe.targetId} className="flex items-baseline justify-between gap-3 py-1.5 text-[12.5px]">
                          <span className="min-w-0 truncate text-[#1d1d1f]">
                            {probe.name}
                            <span className="ml-1.5 text-[11px] text-[#474e5c]">{carrierLabel}</span>
                          </span>
                          <LatencyCell probe={probe} />
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
              </div>
            )}
          </section>

          {/* Containers */}
          <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
            <SectionHeading
              title={
                <>
                  Docker 容器
                  <span className="ml-1.5 font-normal text-[#434a59]">{node.containers.length}</span>
                </>
              }
              note={node.containers.length === 0 ? "主机未挂载 Docker Socket，或当前没有容器" : undefined}
            />
            {node.containers.length > 0 && (
              <div className="mt-4 overflow-x-auto">
                <table className="w-full border-separate border-spacing-0 text-left text-[12.5px]">
                  <thead className="text-[11.5px] text-[#414d61]">
                    <tr>
                      <th className="rounded-l-[8px] bg-[#0f172a]/[0.03] px-3 py-2 font-medium">容器</th>
                      <th className="bg-[#0f172a]/[0.03] px-3 py-2 font-medium">镜像</th>
                      <th className="bg-[#0f172a]/[0.03] px-3 py-2 font-medium">状态</th>
                      <th className="bg-[#0f172a]/[0.03] px-3 py-2 text-right font-medium">CPU</th>
                      <th className="rounded-r-[8px] bg-[#0f172a]/[0.03] px-3 py-2 text-right font-medium">内存</th>
                    </tr>
                  </thead>
                  <tbody>
                    {node.containers.map((c) => (
                      <tr key={c.id} className="transition hover:bg-[#0f172a]/[0.025]">
                        <td className="whitespace-nowrap rounded-l-[8px] px-3 py-2.5 font-medium text-[#1d1d1f]">{c.name}</td>
                        <td className="max-w-[260px] truncate px-3 py-2.5 font-mono-num text-[12px] text-[#434a59]">{c.image}</td>
                        <td className="whitespace-nowrap px-3 py-2.5">
                          <span className="inline-flex items-center gap-1.5 text-[12px] text-[#1d1d1f]">
                            <span
                              aria-hidden="true"
                              className="h-1.5 w-1.5 rounded-full"
                              style={{ backgroundColor: c.state === "running" ? "#16a34a" : "#dc2626" }}
                            />
                            {c.status || (c.state === "running" ? "运行中" : c.state)}
                          </span>
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono-num text-[#1d1d1f]">{c.cpuPct.toFixed(1)}%</td>
                        <td className="rounded-r-[8px] px-3 py-2.5 text-right font-mono-num text-[#3d4350]">{formatBytes(c.memUsed)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        </div>

        {/* Side, second half: the reference ledger. Last on narrow screens. */}
        <section
          className="liquid-glass order-3 rounded-[16px] p-5 xl:col-start-2 xl:row-start-2"
          aria-label="账单与规格"
        >
          <div className="grid gap-x-10 gap-y-5 sm:grid-cols-2 xl:grid-cols-1">
            <LedgerGroup title="账单">
              <LedgerRow label="费用">
                <span className="apple-nums font-medium">
                  {node.price > 0
                    ? `${formatCurrency(node.price, node.currency)} / ${cycleLabel(node.billingCycle)}`
                    : "未登记"}
                </span>
              </LedgerRow>
              <LedgerRow label="到期">
                {node.expireDate ? (
                  <span className="apple-nums">
                    <span className="font-mono-num">{node.expireDate}</span>
                    {expireDays !== null && (
                      <span className={`ml-1.5 ${expireDays <= 10 ? "font-semibold text-[#9a4500]" : "text-[#3d4350]"}`}>
                        {expireDays <= 0 ? "已到期" : `余 ${expireDays} 天`}
                      </span>
                    )}
                  </span>
                ) : (
                  "—"
                )}
              </LedgerRow>
              <LedgerRow label="续费方式">
                <span className={node.autoRenew ? "text-[#156230]" : "text-[#1d1d1f]"}>
                  {node.autoRenew ? "自动续费" : "手动续费"}
                </span>
                {hasRenewUrl && (
                  <a
                    href={node.renewUrl}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="ml-2 inline-flex items-center gap-1 font-medium text-[#0058c4] hover:underline"
                  >
                    厂商控制台
                    <ExternalLink className="h-3 w-3" aria-hidden="true" />
                  </a>
                )}
              </LedgerRow>
              {node.notes && (
                <LedgerRow label="备注">
                  <span className="inline-block max-w-[240px] text-left sm:text-right">{node.notes}</span>
                </LedgerRow>
              )}
            </LedgerGroup>

            <LedgerGroup title="规格">
              <LedgerRow label="处理器">
                <span className="font-medium">{node.cpuModel || "未知"}</span>
                <span className="ml-1.5 text-[#3d4350]">{node.cpuCores} 核</span>
              </LedgerRow>
              <LedgerRow label="内存">
                <span className="font-mono-num">
                  {node.memTotal > 0 ? formatBytes(node.memTotal, 1) : "—"}
                  {node.swapTotal > 0 && (
                    <span className="text-[#3d4350]"> · Swap {formatBytes(node.swapTotal, 0)}</span>
                  )}
                </span>
              </LedgerRow>
              <LedgerRow label="系统">
                {node.os || "Linux"} · {node.arch || "amd64"}
              </LedgerRow>
              <LedgerRow label="内核">
                <span className="font-mono-num">{node.kernel || "—"}</span>
              </LedgerRow>
              <LedgerRow label="采集端">
                <span className="font-mono-num">
                  {node.agentVersion ? `v${node.agentVersion}` : "v1.0"} · {node.netIface || "自动选择网卡"}
                </span>
              </LedgerRow>
              <LedgerRow label="最近上报">
                <span className="apple-nums">{node.lastSeenAt > 0 ? formatRelativeTime(node.lastSeenAt) : "从未上报"}</span>
              </LedgerRow>
            </LedgerGroup>
          </div>
        </section>
      </div>
    </div>
  );
}
