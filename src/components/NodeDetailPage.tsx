import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react";
import {
  AlertCircle,
  ArrowDown,
  ArrowUp,
  Cpu,
  ExternalLink,
  HardDrive,
  MemoryStick,
  Pencil,
  Terminal,
  Trash2,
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
import type { HistoryPoint, NodeDto, NodeProbeResult } from "../../shared/types";
import { fetchNodeHistory } from "../lib/api";
import {
  cycleLabel,
  daysUntil,
  formatBytes,
  formatCurrency,
  formatRelativeTime,
  formatShortDateTime,
  formatShortTime,
  formatSpeed,
  formatUptime,
  gbToBytes,
} from "../lib/format";
import { classifyProbe, type ProbeCarrier } from "../lib/probes";
import { PrecisionTunerBar } from "./PrecisionTunerBar";
import { CopyMorphButton } from "./ui-moments/CopyMorphButton";
import { LeafSegmentedControl } from "./ui-moments/LeafSegmentedControl";
import { SignalReturnLoader } from "./ui-moments/SignalReturnLoader";

interface NodeDetailPageProps {
  node: NodeDto;
  authenticated: boolean;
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

const CARRIER_COLUMNS: ReadonlyArray<{ id: MatrixCarrier; label: string; dot: string }> = [
  { id: "ct", label: "电信", dot: "#2563eb" },
  { id: "cu", label: "联通", dot: "#e11d48" },
  { id: "cm", label: "移动", dot: "#16a34a" },
];

const TOOLTIP_STYLE = {
  backgroundColor: "rgba(255, 255, 255, 0.96)",
  backdropFilter: "blur(20px)",
  border: "none",
  borderRadius: "12px",
  boxShadow: "0 2px 6px rgba(15, 23, 42, 0.06), 0 14px 32px -10px rgba(15, 23, 42, 0.18)",
  fontSize: "12px",
  color: "#1d1d1f",
};

const AXIS_TICK = { fontSize: 10.5, fill: "#555a66" };
const GRID_STROKE = "rgba(29,29,31,0.07)";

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

function latencyTone(p: NodeProbeResult): string {
  if (!p.ok || p.lossPct >= 20) return "text-[#c41e14]";
  if (p.lossPct > 0 || p.latencyMs > 250) return "text-[#9a4500]";
  return "text-[#1d1d1f]";
}

function LatencyCell({ probe }: { probe?: NodeProbeResult }) {
  if (!probe) {
    return <span className="text-[#9ca3af]">—</span>;
  }
  if (!probe.ok) {
    return <span className="font-mono-num font-semibold text-[#c41e14]">超时</span>;
  }
  return (
    <span className={`font-mono-num font-semibold ${latencyTone(probe)}`} title={`${probe.name} · ${probe.target}`}>
      {probe.latencyMs.toFixed(1)}
      <span className="ml-0.5 text-[10.5px] font-medium text-[#6b7280]">ms</span>
      {probe.lossPct > 0 && (
        <span className="ml-1.5 text-[10.5px] font-semibold text-[#9a4500]">{probe.lossPct.toFixed(0)}% 丢包</span>
      )}
    </span>
  );
}

function VitalMeter({
  icon,
  label,
  value,
  percent,
  detail,
  fill,
  offline,
}: {
  icon: ReactNode;
  label: string;
  value: string;
  percent: number;
  detail: string;
  fill: string;
  offline: boolean;
}) {
  return (
    <div className="min-w-0">
      <div className="flex items-center gap-1.5 text-[12.5px] font-medium text-[#4c5565]">
        <span className="text-[#64748b]" aria-hidden="true">
          {icon}
        </span>
        {label}
      </div>
      <div className="font-mono-num mt-2 text-[24px] font-semibold leading-none tracking-[-0.02em] text-[#111827]">
        {offline ? "—" : value}
      </div>
      <div className="liquid-track mt-3 h-[6px] w-full overflow-hidden rounded-full">
        <div
          className="meter-fill h-full rounded-full transition-all duration-300"
          style={{
            width: `${offline ? 0 : Math.max(2, Math.min(100, percent))}%`,
            backgroundColor: fill,
          }}
        />
      </div>
      <div className="font-mono-num mt-2 truncate text-[11.5px] text-[#556070]">{detail}</div>
    </div>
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
        {note && <p className="mt-0.5 text-[12px] text-[#555a66]">{note}</p>}
      </div>
      {children}
    </div>
  );
}

function ChartCaption({ title, legend }: { title: string; legend: Array<{ label: string; color: string }> }) {
  return (
    <div className="mb-2.5 flex items-center justify-between gap-3 text-[12.5px]">
      <span className="font-medium text-[#1d1d1f]">{title}</span>
      <div className="flex items-center gap-3 text-[11.5px] text-[#4c515c]">
        {legend.map((item) => (
          <span key={item.label} className="flex items-center gap-1.5">
            <i aria-hidden="true" className="h-1.5 w-1.5 rounded-full" style={{ backgroundColor: item.color }} />
            {item.label}
          </span>
        ))}
      </div>
    </div>
  );
}

function LedgerGroup({ title, children }: { title: string; children: ReactNode }) {
  return (
    <div>
      <div className="text-[11.5px] font-semibold tracking-[0.01em] text-[#6b7280]">{title}</div>
      <dl className="mt-1">{children}</dl>
    </div>
  );
}

function LedgerRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex items-baseline justify-between gap-4 py-[7px]">
      <dt className="shrink-0 text-[12.5px] text-[#4c515c]">{label}</dt>
      <dd className="min-w-0 text-right text-[12.5px] text-[#1d1d1f]">{children}</dd>
    </div>
  );
}

export function NodeDetailPage({
  node,
  authenticated,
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

  const chartData = useMemo(
    () =>
      history.map((h) => ({
        label: range === "7d" || range === "30d" ? formatShortDateTime(h.ts) : formatShortTime(h.ts),
        cpu: h.cpu,
        memPct: h.memPct,
        rxMBs: Number((h.rxSpeed / (1024 * 1024)).toFixed(2)),
        txMBs: Number((h.txSpeed / (1024 * 1024)).toFixed(2)),
        ctMs: h.probes?.ctMs ?? null,
        cuMs: h.probes?.cuMs ?? null,
        cmMs: h.probes?.cmMs ?? null,
      })),
    [history, range],
  );
  const hasProbeHistory = chartData.some((d) => d.ctMs !== null || d.cuMs !== null || d.cmMs !== null);

  const probeMatrix = useMemo(() => buildProbeMatrix(node.nodeProbes), [node.nodeProbes]);

  const trafficModeLabel =
    node.trafficMode === "tx" ? "仅出站 (Tx)" : node.trafficMode === "max" ? "取最大值" : "双向累加 (Rx+Tx)";

  return (
    <div className="space-y-6">
      {/* Identity row sits directly on the canvas; the panels below carry the data. */}
      <header className="flex flex-wrap items-start justify-between gap-x-6 gap-y-4 px-1">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <h2 className="text-[24px] font-semibold leading-none tracking-[-0.025em] text-[#1d1d1f]">
              {node.name}
            </h2>
            <span
              className={`inline-flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[12px] font-medium ${
                online ? "bg-[#16a34a]/[0.10] text-[#156230]" : "bg-[#dc2626]/[0.10] text-[#c41e14]"
              }`}
            >
              <span
                aria-hidden="true"
                className="h-1.5 w-1.5 rounded-full"
                style={{ backgroundColor: online ? "#16a34a" : "#dc2626" }}
              />
              {online ? `在线 · 已运行 ${formatUptime(node.uptime)}` : `离线 · ${formatRelativeTime(node.lastSeenAt)}失联`}
            </span>
            {node.tags.map((tag) => (
              <span
                key={tag}
                className="rounded-full bg-[#007AFF]/[0.08] px-2.5 py-1 text-[11.5px] font-medium text-[#0058c4]"
              >
                {tag}
              </span>
            ))}
          </div>

          <div className="mt-2.5 flex flex-wrap items-center gap-x-2 gap-y-1 text-[12.5px] text-[#4c515c]">
            {node.provider && <span className="font-medium text-[#1d1d1f]">{node.provider}</span>}
            {node.region && (
              <>
                {node.provider && <span aria-hidden="true" className="text-[#b0b5bf]">·</span>}
                <span>{node.region}</span>
              </>
            )}
            <span aria-hidden="true" className="text-[#b0b5bf]">·</span>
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
            <span aria-hidden="true" className="text-[#b0b5bf]">·</span>
            <span>
              {node.os || "Linux"} · {node.arch || "amd64"}
            </span>
            {node.agentVersion && (
              <>
                <span aria-hidden="true" className="text-[#b0b5bf]">·</span>
                <span className="font-mono-num">Agent v{node.agentVersion}</span>
              </>
            )}
            {online && (
              <>
                <span aria-hidden="true" className="text-[#b0b5bf]">·</span>
                <span className="apple-nums">更新于 {formatRelativeTime(node.lastSeenAt)}</span>
              </>
            )}
          </div>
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
              className="liquid-btn-primary inline-flex min-h-[36px] items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium"
            >
              <Terminal className="h-3.5 w-3.5" /> 部署命令
            </button>
            <button
              type="button"
              onClick={() => onEdit(node)}
              className="liquid-btn inline-flex min-h-[36px] items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium"
            >
              <Pencil className="h-3.5 w-3.5 text-[#4c515c]" /> 编辑配置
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

      {/* Live vitals: four meters and the throughput column share one panel, then the traffic ruler. */}
      <section className="liquid-glass rounded-[16px] p-5 sm:p-6" aria-label="实时状态">
        <div className="grid grid-cols-2 gap-x-6 gap-y-6 sm:gap-x-8 lg:grid-cols-4">
          <VitalMeter
            icon={<Cpu className="h-3.5 w-3.5" />}
            label="CPU"
            value={`${node.cpuUsage.toFixed(1)}%`}
            percent={node.cpuUsage}
            detail={online ? `负载 ${node.load1.toFixed(2)} / ${node.load5.toFixed(2)} / ${node.load15.toFixed(2)}` : "未连接"}
            fill={node.cpuUsage >= 85 ? "#d97706" : "#2563eb"}
            offline={!online}
          />
          <VitalMeter
            icon={<MemoryStick className="h-3.5 w-3.5" />}
            label="内存"
            value={`${memPct.toFixed(1)}%`}
            percent={memPct}
            detail={
              online && node.memTotal > 0
                ? `${formatBytes(node.memUsed, 1)} / ${formatBytes(node.memTotal, 1)}${
                    node.swapTotal > 0 ? ` · Swap ${swapPct.toFixed(0)}%` : ""
                  }`
                : "—"
            }
            fill={memPct >= 90 ? "#d97706" : "#10b981"}
            offline={!online}
          />
          <VitalMeter
            icon={<HardDrive className="h-3.5 w-3.5" />}
            label="硬盘"
            value={`${diskPct.toFixed(1)}%`}
            percent={diskPct}
            detail={
              online && node.diskTotal > 0
                ? `${formatBytes(node.diskUsed, 1)} / ${formatBytes(node.diskTotal, 1)}`
                : "—"
            }
            fill={diskPct >= 90 ? "#dc2626" : "#d97706"}
            offline={!online || node.diskTotal === 0}
          />

          <div className="min-w-0">
            <div className="text-[12.5px] font-medium text-[#4c5565]">实时吞吐</div>
            <div className="mt-2 space-y-1.5">
              <div className="font-mono-num flex items-center gap-1 text-[18px] font-semibold leading-none tracking-[-0.02em] text-[#0058c4]">
                <ArrowDown className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                <span className="truncate">{online ? formatSpeed(node.netRxSpeed) : "—"}</span>
              </div>
              <div className="font-mono-num flex items-center gap-1 text-[18px] font-semibold leading-none tracking-[-0.02em] text-[#156230]">
                <ArrowUp className="h-3.5 w-3.5 shrink-0" aria-hidden="true" />
                <span className="truncate">{online ? formatSpeed(node.netTxSpeed) : "—"}</span>
              </div>
            </div>
            <div className="font-mono-num mt-2.5 truncate text-[11.5px] text-[#556070]">
              {online ? `${node.tcpConns} TCP 连接 · ${node.procCount} 进程` : "未连接"}
            </div>
          </div>
        </div>

        <div className="mt-7">
          <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1 text-[12.5px]">
            <span className="font-medium text-[#1d1d1f]">
              本月流量
              <span className="ml-2 text-[11.5px] font-normal text-[#555a66]">
                每月 {node.trafficResetDay} 日重置 · {trafficModeLabel} · {unitBase} 进制
              </span>
            </span>
            <span className="apple-nums font-semibold text-[#1d1d1f]">
              {formatBytes(node.trafficUsedBytes, 2, unitBase)}
              <span className="font-normal text-[#555a66]"> / {node.trafficLimitGb} GB</span>
              <span className={`ml-2 ${trafficPct >= 85 ? "text-[#9a4500]" : "text-[#4c515c]"}`}>
                {trafficPct.toFixed(1)}%
              </span>
            </span>
          </div>
          <PrecisionTunerBar
            percent={trafficPct}
            rxPercent={rxShare}
            rxBytes={node.trafficRxCycle}
            txBytes={node.trafficTxCycle}
            limitGb={node.trafficLimitGb}
            unitBase={unitBase}
            warning={trafficPct >= 85}
          />
        </div>
      </section>

      {/* History */}
      <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
        <SectionHeading title="历史趋势" note="每分钟采样一次，保留 30 天">
          <LeafSegmentedControl
            size="sm"
            ariaLabel="选择历史时间范围"
            value={range}
            onChange={setRange}
            options={RANGE_OPTIONS}
          />
        </SectionHeading>

        {loadingHistory ? (
          <div className="mt-6 flex h-56 items-center justify-center">
            <SignalReturnLoader size={44} label="正在加载历史采样..." />
          </div>
        ) : historyError ? (
          <div className="mt-6 flex h-48 flex-col items-center justify-center gap-3 px-4 text-center">
            <div className="flex items-center gap-1.5 text-[13px] font-medium text-[#c41e14]">
              <AlertCircle className="h-4 w-4" />
              历史曲线加载失败：{historyError}
            </div>
            <button
              type="button"
              onClick={loadHistory}
              className="liquid-btn min-h-[36px] rounded-full px-4 text-[12px] font-medium"
            >
              重新加载
            </button>
          </div>
        ) : chartData.length === 0 ? (
          <div className="mt-6 flex h-48 items-center justify-center px-4 text-center text-[12.5px] text-[#555a66]">
            该时间段暂无采样，Agent 上线后每分钟写入一次
          </div>
        ) : (
          <div className="mt-6 grid grid-cols-1 gap-x-10 gap-y-8 xl:grid-cols-2">
            <div className="min-w-0">
              <ChartCaption
                title="CPU 与内存 (%)"
                legend={[
                  { label: "CPU", color: "#007AFF" },
                  { label: "内存", color: "#5856D6" },
                ]}
              />
              <div className="h-52 w-full">
                <ResponsiveContainer width="100%" height="100%">
                  <AreaChart data={chartData} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
                    <defs>
                      <linearGradient id="pageCpuGrad" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor="#007AFF" stopOpacity={0.22} />
                        <stop offset="100%" stopColor="#007AFF" stopOpacity={0.0} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid vertical={false} stroke={GRID_STROKE} />
                    <XAxis dataKey="label" axisLine={false} tickLine={false} tick={AXIS_TICK} minTickGap={28} />
                    <YAxis domain={[0, 100]} axisLine={false} tickLine={false} tick={AXIS_TICK} width={30} />
                    <Tooltip contentStyle={TOOLTIP_STYLE} />
                    <Area type="monotone" dataKey="cpu" name="CPU %" stroke="#007AFF" fill="url(#pageCpuGrad)" strokeWidth={1.8} isAnimationActive={false} />
                    <Area type="monotone" dataKey="memPct" name="内存 %" stroke="#5856D6" fill="none" strokeWidth={1.6} isAnimationActive={false} />
                  </AreaChart>
                </ResponsiveContainer>
              </div>
            </div>

            <div className="min-w-0">
              <ChartCaption
                title="带宽 (MB/s)"
                legend={[
                  { label: "下行", color: "#007AFF" },
                  { label: "上行", color: "#30B0C7" },
                ]}
              />
              <div className="h-52 w-full">
                <ResponsiveContainer width="100%" height="100%">
                  <AreaChart data={chartData} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
                    <defs>
                      <linearGradient id="pageNetGrad" x1="0" y1="0" x2="0" y2="1">
                        <stop offset="0%" stopColor="#30B0C7" stopOpacity={0.2} />
                        <stop offset="100%" stopColor="#30B0C7" stopOpacity={0.0} />
                      </linearGradient>
                    </defs>
                    <CartesianGrid vertical={false} stroke={GRID_STROKE} />
                    <XAxis dataKey="label" axisLine={false} tickLine={false} tick={AXIS_TICK} minTickGap={28} />
                    <YAxis axisLine={false} tickLine={false} tick={AXIS_TICK} width={36} />
                    <Tooltip contentStyle={TOOLTIP_STYLE} />
                    <Area type="monotone" dataKey="rxMBs" name="下行 MB/s" stroke="#007AFF" fill="none" strokeWidth={1.8} isAnimationActive={false} />
                    <Area type="monotone" dataKey="txMBs" name="上行 MB/s" stroke="#30B0C7" fill="url(#pageNetGrad)" strokeWidth={1.8} isAnimationActive={false} />
                  </AreaChart>
                </ResponsiveContainer>
              </div>
            </div>

            {hasProbeHistory && (
              <div className="min-w-0 xl:col-span-2">
                <ChartCaption
                  title="三网平均延迟 (ms)"
                  legend={[
                    { label: "电信", color: "#2563eb" },
                    { label: "联通", color: "#e11d48" },
                    { label: "移动", color: "#16a34a" },
                  ]}
                />
                <div className="h-48 w-full">
                  <ResponsiveContainer width="100%" height="100%">
                    <LineChart data={chartData} margin={{ top: 4, right: 4, bottom: 0, left: 0 }}>
                      <CartesianGrid vertical={false} stroke={GRID_STROKE} />
                      <XAxis dataKey="label" axisLine={false} tickLine={false} tick={AXIS_TICK} minTickGap={28} />
                      <YAxis axisLine={false} tickLine={false} tick={AXIS_TICK} width={34} />
                      <Tooltip contentStyle={TOOLTIP_STYLE} />
                      <Line type="monotone" dataKey="ctMs" name="电信 ms" stroke="#2563eb" strokeWidth={1.8} dot={false} connectNulls isAnimationActive={false} />
                      <Line type="monotone" dataKey="cuMs" name="联通 ms" stroke="#e11d48" strokeWidth={1.8} dot={false} connectNulls isAnimationActive={false} />
                      <Line type="monotone" dataKey="cmMs" name="移动 ms" stroke="#16a34a" strokeWidth={1.8} dot={false} connectNulls isAnimationActive={false} />
                    </LineChart>
                  </ResponsiveContainer>
                </div>
              </div>
            )}
          </div>
        )}
      </section>

      {/* Probe matrix + ledger */}
      <div className="grid grid-cols-1 gap-6 xl:grid-cols-12">
        <section className="liquid-glass rounded-[16px] p-5 sm:p-6 xl:col-span-7">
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
            <div className="mt-6 py-10 text-center text-[12.5px] text-[#555a66]">暂无线路拨测数据</div>
          ) : (
            <div className="mt-4">
              {probeMatrix.matrixRows.length > 0 && (
                <table className="w-full border-separate border-spacing-0 text-[12.5px]">
                  <thead>
                    <tr className="text-[11.5px] text-[#556070]">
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
                            {city && <span className="ml-1.5 text-[11px] font-normal text-[#6b7280]">{area}</span>}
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
                      <th scope="row" className="pt-3 pr-3 pl-2.5 text-left font-medium text-[#556070]">
                        均值
                      </th>
                      {CARRIER_COLUMNS.map((col) => {
                        const avg = probeMatrix.carrierAvg[col.id];
                        return (
                          <td key={col.id} className="px-2.5 pt-3 text-right whitespace-nowrap">
                            {avg !== null ? (
                              <span className="font-mono-num font-semibold text-[#1d1d1f]">
                                {avg.toFixed(1)}
                                <span className="ml-0.5 text-[10.5px] font-medium text-[#6b7280]">ms</span>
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
                  <span className="text-[11.5px] font-semibold tracking-[0.01em] text-[#6b7280]">海外基准</span>
                  {probeMatrix.globalProbes.map((p) => (
                    <span key={p.targetId} className="inline-flex items-baseline gap-2">
                      <span className="text-[#4c515c]">{p.name}</span>
                      <LatencyCell probe={p} />
                    </span>
                  ))}
                </div>
              )}

              {probeMatrix.customProbes.length > 0 && (
                <div className="mt-4 px-2.5">
                  <div className="text-[11.5px] font-semibold tracking-[0.01em] text-[#6b7280]">其他线路</div>
                  <ul className="mt-1">
                    {probeMatrix.customProbes.map(({ probe, carrierLabel }) => (
                      <li key={probe.targetId} className="flex items-baseline justify-between gap-3 py-1.5 text-[12.5px]">
                        <span className="min-w-0 truncate text-[#1d1d1f]">
                          {probe.name}
                          <span className="ml-1.5 text-[11px] text-[#6b7280]">{carrierLabel}</span>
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

        <section className="liquid-glass rounded-[16px] p-5 sm:p-6 xl:col-span-5">
          <SectionHeading title="规格与账单" />
          <div className="mt-4 space-y-5">
            <LedgerGroup title="硬件">
              <LedgerRow label="处理器">
                <span className="font-medium">{node.cpuModel || "Unknown"}</span>
                <span className="ml-1.5 text-[#4c515c]">{node.cpuCores} vCPU</span>
              </LedgerRow>
              <LedgerRow label="内核">
                <span className="font-mono-num">{node.kernel || "—"}</span>
              </LedgerRow>
              <LedgerRow label="采集端">
                <span className="font-mono-num">
                  {node.agentVersion ? `v${node.agentVersion}` : "v1.0"} · {node.netIface || "自动选择网卡"}
                </span>
              </LedgerRow>
              <LedgerRow label="Swap">
                <span className="font-mono-num">
                  {node.swapTotal > 0
                    ? `${formatBytes(node.swapUsed, 1)} / ${formatBytes(node.swapTotal, 0)} (${swapPct.toFixed(0)}%)`
                    : "未启用"}
                </span>
              </LedgerRow>
            </LedgerGroup>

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
                      <span className={`ml-1.5 ${expireDays <= 10 ? "font-semibold text-[#9a4500]" : "text-[#4c515c]"}`}>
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
              <LedgerRow label="流量口径">
                {trafficModeLabel} · {unitBase} 进制
              </LedgerRow>
              {node.notes && (
                <LedgerRow label="备注">
                  <span className="inline-block max-w-[280px] text-left sm:text-right">{node.notes}</span>
                </LedgerRow>
              )}
            </LedgerGroup>
          </div>
        </section>
      </div>

      {/* Containers */}
      <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
        <SectionHeading
          title={
            <>
              Docker 容器
              <span className="ml-1.5 font-normal text-[#555a66]">{node.containers.length}</span>
            </>
          }
          note={node.containers.length === 0 ? "主机未挂载 Docker Socket，或当前没有容器" : undefined}
        />
        {node.containers.length > 0 && (
          <div className="mt-4 overflow-x-auto">
            <table className="w-full border-separate border-spacing-0 text-left text-[12.5px]">
              <thead className="text-[11.5px] text-[#556070]">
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
                    <td className="max-w-[260px] truncate px-3 py-2.5 font-mono-num text-[12px] text-[#555a66]">{c.image}</td>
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
                    <td className="rounded-r-[8px] px-3 py-2.5 text-right font-mono-num text-[#4c515c]">{formatBytes(c.memUsed)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}
