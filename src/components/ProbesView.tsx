import { useMemo, useState } from "react";
import { ArrowUpRight, Play, Plus, Trash2 } from "lucide-react";
import type { AvailabilityResponse, EdgeProbeRecord, NodeDto, ProbeTargetDto } from "../../shared/types";
import { formatUptimePct, uptimePercent } from "../lib/insights";
import { CertChip } from "./CertChip";
import { UptimeBar, UptimeStripSkeleton } from "./UptimeBar";
import { formatShortTime } from "../lib/format";
import {
  CARRIER_FILTERS,
  carrierBadgeClasses,
  classifyProbe,
  probeLatencyColor,
  probeTextToneClass,
  type ProbeCarrier,
} from "../lib/probes";
import { LeafSegmentedControl } from "./ui-moments/LeafSegmentedControl";
import { SignalReturnLoader } from "./ui-moments/SignalReturnLoader";

interface ProbesViewProps {
  nodes: NodeDto[];
  probeTargets: ProbeTargetDto[];
  edgeHistory: Record<string, EdgeProbeRecord[]>;
  /** Per-day availability for all hosts and sites; null until the first read returns. */
  availability: AvailabilityResponse | null;
  authenticated: boolean;
  runningProbes: boolean;
  onRunNow: () => void;
  onAddProbe: () => void;
  onRequestDeleteProbe: (target: ProbeTargetDto) => void;
  onSelectNode: (nodeId: string) => void;
}

/**
 * Interactive 45-slot Dock-wave uptime bar strip supporting mouse hover,
 * touch tap/scrub, and keyboard inspection.
 */
function WaveUptimeBars({ bars, targetName }: { bars: EdgeProbeRecord[]; targetName: string }) {
  const [activeIdx, setActiveIdx] = useState<number | null>(null);
  const total = 45;
  const offset = total - bars.length;
  const activeRec = activeIdx !== null && activeIdx >= offset ? bars[activeIdx - offset] : null;

  const updateFromClientX = (clientX: number, rect: DOMRect) => {
    const ratio = Math.max(0, Math.min(1, (clientX - rect.left) / Math.max(1, rect.width)));
    setActiveIdx(Math.min(total - 1, Math.floor(ratio * total)));
  };

  return (
    <div className="relative mt-3.5 pt-1">
      {activeIdx !== null && activeRec && (
        <div
          className="pointer-events-none absolute -top-6 z-20 -translate-x-1/2 whitespace-nowrap rounded-full bg-white/96 px-2.5 py-0.5 font-mono-num text-[11px] font-medium text-[#1d1d1f] shadow-[0_4px_14px_-3px_rgba(15,23,42,0.18),0_0_0_0.5px_rgba(15,23,42,0.12)]"
          style={{ left: `${Math.min(82, Math.max(18, ((activeIdx + 0.5) / total) * 100))}%` }}
        >
          {formatShortTime(activeRec.ts)} ·{" "}
          {activeRec.ok ? `HTTP ${activeRec.statusCode} · ${activeRec.latencyMs} ms` : activeRec.error || "超时"}
        </div>
      )}

      <div
        role="img"
        aria-label={`${targetName} 近 90 分钟可用性记录，可用左右方向键查看采样`}
        tabIndex={0}
        onPointerMove={(e) => {
          if (e.pointerType === "mouse" || e.buttons > 0) {
            updateFromClientX(e.clientX, e.currentTarget.getBoundingClientRect());
          }
        }}
        onPointerDown={(e) => updateFromClientX(e.clientX, e.currentTarget.getBoundingClientRect())}
        onPointerLeave={() => setActiveIdx(null)}
        onFocus={() => setActiveIdx((prev) => prev ?? (bars.length > 0 ? total - 1 : null))}
        onBlur={() => setActiveIdx(null)}
        onKeyDown={(e) => {
          if (bars.length === 0) return;
          if (e.key === "ArrowLeft" || e.key === "ArrowRight") {
            e.preventDefault();
            e.stopPropagation();
            setActiveIdx((prev) => {
              const cur = prev ?? total - 1;
              return Math.min(total - 1, Math.max(offset, cur + (e.key === "ArrowLeft" ? -1 : 1)));
            });
          } else if (e.key === "Home") {
            e.preventDefault();
            e.stopPropagation();
            setActiveIdx(offset);
          } else if (e.key === "End") {
            e.preventDefault();
            e.stopPropagation();
            setActiveIdx(total - 1);
          } else if (e.key === "Escape") {
            e.stopPropagation();
            setActiveIdx(null);
          }
        }}
        className="flex h-7 cursor-crosshair items-end gap-[3px] rounded-sm"
      >
        {Array.from({ length: total }).map((_, idx) => {
          const rec = idx >= offset ? bars[idx - offset] : undefined;
          const wave = activeIdx === null ? 0 : Math.exp(-Math.pow((idx - activeIdx) / 2.4, 2));
          if (!rec) {
            return (
              <div
                key={idx}
                className="flex-1 rounded-full bg-[#1d1d1f]/[0.08] transition-all duration-150"
                style={{ height: `${(13 + wave * 6).toFixed(1)}px` }}
              />
            );
          }
          const color = !rec.ok ? "#FF3B30" : rec.latencyMs > 350 ? "#FF9500" : "#34C759";
          const hPx = 18 + wave * 9;
          return (
            <div
              key={idx}
              className="flex-1 rounded-full transition-all duration-150"
              style={{
                height: `${hPx.toFixed(1)}px`,
                backgroundColor: color,
                opacity: activeIdx === null ? 0.86 : 0.55 + wave * 0.45,
                boxShadow: wave > 0.75 ? `0 0 8px ${color}55` : undefined,
              }}
            />
          );
        })}
      </div>

      <div className="mt-1.5 flex items-center justify-between text-[11.5px] text-[#434a59]">
        <span>90 分钟前</span>
        <span>现在</span>
      </div>
    </div>
  );
}

export function ProbesView({
  nodes,
  probeTargets,
  edgeHistory,
  availability,
  authenticated,
  runningProbes,
  onRunNow,
  onAddProbe,
  onRequestDeleteProbe,
  onSelectNode,
}: ProbesViewProps) {
  const [hoveredCell, setHoveredCell] = useState<{ nodeId: string; targetId: string } | null>(null);
  const [carrierFilter, setCarrierFilter] = useState<"all" | ProbeCarrier>("all");
  const edgeTargets = probeTargets.filter((t) => t.type === "http_edge");
  const certNow = Date.now();
  const nodeTargets = useMemo(
    () => probeTargets.filter((t) => t.type === "tcp_node" || t.type === "http_node"),
    [probeTargets],
  );

  const enrichedTargets = useMemo(
    () =>
      nodeTargets.map((target) => ({
        target,
        meta: classifyProbe(target.name, target.target),
      })),
    [nodeTargets],
  );

  const filteredTargets = useMemo(
    () =>
      carrierFilter === "all"
        ? enrichedTargets
        : enrichedTargets.filter((item) => item.meta.carrier === carrierFilter),
    [enrichedTargets, carrierFilter],
  );

  const groupedTargets = useMemo(() => {
    const groups = new Map<string, { group: string; order: number; items: typeof filteredTargets }>();
    for (const item of filteredTargets) {
      const existing = groups.get(item.meta.regionGroup);
      if (existing) {
        existing.items.push(item);
      } else {
        groups.set(item.meta.regionGroup, {
          group: item.meta.regionGroup,
          order: item.meta.regionOrder,
          items: [item],
        });
      }
    }
    return Array.from(groups.values()).sort((a, b) => a.order - b.order);
  }, [filteredTargets]);

  const nodeSummaries = useMemo(() => {
    const map = new Map<string, { avgMs: number | null; okCount: number; totalCount: number }>();
    const visibleIds = new Set(filteredTargets.map((item) => item.target.id));
    for (const node of nodes) {
      const matched = node.nodeProbes.filter((p) => visibleIds.has(p.targetId));
      const okProbes = matched.filter((p) => p.ok);
      const avgMs =
        okProbes.length > 0
          ? okProbes.reduce((sum, p) => sum + p.latencyMs, 0) / okProbes.length
          : null;
      map.set(node.id, { avgMs, okCount: okProbes.length, totalCount: matched.length });
    }
    return map;
  }, [nodes, filteredTargets]);

  const canManage = authenticated;
  const colSpanAll = Math.max(2, nodes.length + 1 + (canManage ? 1 : 0));

  return (
    <div className="space-y-6">
      {/* External Site Availability */}
      <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div>
            <h2 className="text-[17px] font-semibold tracking-[-0.02em] text-[#1d1d1f]">
              外部站点可用性
            </h2>
            <p className="mt-0.5 text-[12.5px] text-[#3d4350]">
              主控端每 2 分钟独立探测一次，保留近 90 分钟采样
            </p>
          </div>

          {canManage && (
            <div className="flex items-center gap-2">
              <button
                type="button"
                disabled={runningProbes}
                onClick={onRunNow}
                className="liquid-btn inline-flex min-h-[40px] items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium disabled:opacity-60 sm:min-h-[34px]"
              >
                {runningProbes ? (
                  <SignalReturnLoader size={18} label="拨测中..." />
                ) : (
                  <>
                    <Play className="h-3.5 w-3.5 text-[#156230]" />
                    <span>立即拨测</span>
                  </>
                )}
              </button>
              <button
                type="button"
                onClick={onAddProbe}
                className="liquid-btn-primary inline-flex min-h-[40px] items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium sm:min-h-[34px]"
              >
                <Plus className="h-3.5 w-3.5" /> 新增目标
              </button>
            </div>
          )}
        </div>

        <div className="mt-4 grid grid-cols-1 gap-3 md:grid-cols-2">
          {edgeTargets.length === 0 ? (
            <div className="col-span-full py-6 text-center text-[12.5px] text-[#434a59]">
              暂无外部站点拨测目标
            </div>
          ) : (
            edgeTargets.map((target) => {
              const bars = edgeHistory[target.id] ?? [];
              const latest = bars[bars.length - 1];
              const okBars = bars.filter((b) => b.ok);
              const uptimePct = bars.length > 0 ? ((okBars.length / bars.length) * 100).toFixed(1) : "100.0";
              const avgMs =
                okBars.length > 0
                  ? Math.round(okBars.reduce((acc, b) => acc + b.latencyMs, 0) / okBars.length)
                  : 0;
              const isHealthy = !latest || latest.ok;
              const daySeries = availability?.series.find((s) => s.kind === "site" && s.id === target.id);

              return (
                <div
                  key={target.id}
                  className="liquid-inset rounded-[12px] p-3.5"
                >
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span
                          aria-hidden="true"
                          className="h-2 w-2 shrink-0 rounded-full"
                          style={{
                            backgroundColor: isHealthy ? "#34C759" : "#FF3B30",
                            boxShadow: `0 0 0 2.5px ${isHealthy ? "#34C75924" : "#FF3B3024"}`,
                          }}
                        />
                        {/^https?:\/\//i.test(target.target) ? (
                          <a
                            href={target.target}
                            target="_blank"
                            rel="noopener noreferrer"
                            title={`在新标签页打开 ${target.target}`}
                            className="group inline-flex min-w-0 items-center gap-1 truncate text-[14px] font-semibold tracking-[-0.01em] text-[#1d1d1f] transition-colors hover:text-[#0058c4]"
                          >
                            <span className="truncate">{target.name}</span>
                            <ArrowUpRight className="h-3.5 w-3.5 shrink-0 text-[#434a59] opacity-65 transition-transform duration-150 group-hover:translate-x-[1px] group-hover:-translate-y-[1px] group-hover:text-[#0058c4] group-hover:opacity-100" aria-hidden="true" />
                          </a>
                        ) : (
                          <span className="truncate text-[14px] font-semibold tracking-[-0.01em] text-[#1d1d1f]">
                            {target.name}
                          </span>
                        )}
                      </div>
                      <div className="mt-0.5 truncate font-mono-num text-[12px] text-[#434a59]">
                        {target.target}
                      </div>
                      <div className="mt-1.5 empty:hidden">
                        <CertChip target={target} now={certNow} />
                      </div>
                    </div>

                    <div className="flex items-center gap-2">
                      <div className="text-right">
                        <div className="apple-nums text-[13.5px] font-semibold text-[#1d1d1f]">
                          {uptimePct}%
                        </div>
                        <div className="font-mono-num text-[12px] text-[#434a59]">
                          {avgMs > 0 ? `${avgMs} ms` : "待采样"}
                        </div>
                      </div>
                      {canManage && (
                        <button
                          type="button"
                          onClick={() => onRequestDeleteProbe(target)}
                          aria-label={`删除外部拨测 ${target.name}`}
                          className="flex h-9 w-9 items-center justify-center rounded-full text-[#434a59] transition hover:bg-[#FF3B30]/10 hover:text-[#c41e14]"
                          title="删除目标"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      )}
                    </div>
                  </div>

                  <WaveUptimeBars bars={bars} targetName={target.name} />

                  {/* The longer view: one small bar per day */}
                  <div className="mt-3 flex items-center gap-2.5">
                    <span className="shrink-0 text-[11.5px] font-medium text-[#3f4859]">近 90 天</span>
                    <div className="min-w-0 flex-1">
                      {availability ? (
                        <UptimeBar
                          compact
                          height={14}
                          dayKeys={availability.days}
                          series={daySeries}
                          label={target.name}
                          now={availability.serverTime}
                        />
                      ) : (
                        <UptimeStripSkeleton />
                      )}
                    </div>
                    <span className="apple-nums w-[46px] shrink-0 text-right text-[11.5px] font-semibold text-[#111827]">
                      {formatUptimePct(daySeries ? uptimePercent(daySeries.days) : null)}
                    </span>
                  </div>
                </div>
              );
            })
          )}
        </div>
      </section>

      {/* Multi-VPS Latency Matrix (routes as rows grouped by region, VPS hosts as columns) */}
      <section className="liquid-glass rounded-[16px] p-5 sm:p-6">
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div>
            <h2 className="text-[17px] font-semibold tracking-[-0.02em] text-[#1d1d1f]">
              多节点线路延迟矩阵
            </h2>
            <p className="mt-0.5 text-[12.5px] text-[#3d4350]">
              各台 VPS 定时执行 TCPing 三次握手测速，支持按运营商筛选与多机横向对比，点击主机名进入详情页
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <LeafSegmentedControl
              options={CARRIER_FILTERS}
              value={carrierFilter}
              onChange={setCarrierFilter}
              ariaLabel="按运营商筛选拨测线路"
            />
            {canManage && (
              <button
                type="button"
                onClick={onAddProbe}
                className="liquid-btn inline-flex min-h-[40px] items-center gap-1.5 rounded-full px-3.5 text-[12.5px] font-medium sm:min-h-[34px]"
              >
                <Plus className="h-3.5 w-3.5 text-[#0058c4]" /> 添加节点目标
              </button>
            )}
          </div>
        </div>

        <div
          className="mt-4 overflow-x-auto"
          onMouseLeave={() => setHoveredCell(null)}
        >
          <table className="w-full text-left text-[12.5px]">
            <thead className="bg-[#0f172a]/[0.03] text-[12px] text-[#414d61]">
              <tr>
                <th className="min-w-[200px] px-3 py-3 font-medium">
                  拨测线路 <span className="font-mono-num text-[11px] text-[#434a59]">({filteredTargets.length})</span>
                </th>
                {nodes.map((node) => {
                  const colActive = hoveredCell?.nodeId === node.id;
                  const summary = nodeSummaries.get(node.id);
                  return (
                    <th
                      key={node.id}
                      className={`min-w-[144px] px-3 py-3 font-medium transition-colors ${
                        colActive ? "bg-white/60 text-[#0058c4]" : ""
                      }`}
                    >
                      <button
                        type="button"
                        onClick={() => onSelectNode(node.id)}
                        className="group inline-flex min-h-[30px] items-center gap-1.5 text-left transition-colors hover:text-[#0058c4]"
                      >
                        <span aria-hidden="true">{node.flag}</span>
                        <span className={colActive ? "font-semibold text-[#0058c4]" : "font-semibold text-[#1d1d1f] group-hover:text-[#0058c4]"}>
                          {node.name}
                        </span>
                        <span
                          aria-hidden="true"
                          className="h-1.5 w-1.5 rounded-full"
                          style={{ backgroundColor: node.online ? "#34C759" : "#FF3B30" }}
                        />
                      </button>
                      <div className="mt-0.5 font-mono-num text-[11px] font-normal text-[#434a59]">
                        {summary && summary.avgMs !== null
                          ? `均值 ${summary.avgMs.toFixed(1)} ms · ${summary.okCount}/${summary.totalCount}`
                          : "等待采样"}
                      </div>
                    </th>
                  );
                })}
                {canManage && <th className="w-10 px-2 py-3 text-right font-medium" aria-label="操作" />}
              </tr>
            </thead>
            <tbody className="[&>tr:nth-child(even)]:bg-[#0f172a]/[0.018]">
              {nodes.length === 0 ? (
                <tr>
                  <td colSpan={colSpanAll} className="p-8 text-center text-[#434a59]">
                    暂无在线节点数据
                  </td>
                </tr>
              ) : filteredTargets.length === 0 ? (
                <tr>
                  <td colSpan={colSpanAll} className="p-8 text-center text-[#434a59]">
                    当前筛选条件下暂无拨测线路
                  </td>
                </tr>
              ) : (
                groupedTargets.flatMap((section) => {
                  const rows = section.items.map(({ target, meta }) => {
                    const rowActive = hoveredCell?.targetId === target.id;
                    return (
                      <tr
                        key={target.id}
                        className={`transition-colors ${rowActive ? "bg-white/45" : ""}`}
                      >
                        <td className="whitespace-nowrap px-3 py-2.5">
                          <div className="flex items-center gap-2">
                            <span className="font-medium text-[#1d1d1f]">{target.name}</span>
                            <span
                              className={`inline-flex items-center rounded-full px-1.5 py-0.5 text-[10.5px] font-semibold ${carrierBadgeClasses(meta.carrier)}`}
                            >
                              {meta.carrierLabel}
                            </span>
                          </div>
                          <div className="mt-0.5 font-mono-num text-[11px] text-[#434a59]">
                            {target.target}
                          </div>
                        </td>
                        {nodes.map((node) => {
                          const res = node.nodeProbes.find((p) => p.targetId === target.id);
                          const isCrosshair =
                            hoveredCell?.nodeId === node.id || hoveredCell?.targetId === target.id;
                          const isExact =
                            hoveredCell?.nodeId === node.id && hoveredCell?.targetId === target.id;

                          if (!res) {
                            return (
                              <td
                                key={node.id}
                                onMouseEnter={() => setHoveredCell({ nodeId: node.id, targetId: target.id })}
                                className={`px-3 py-2.5 font-mono-num text-[#434a59] transition-colors ${
                                  isExact ? "bg-white/80" : isCrosshair ? "bg-white/35" : ""
                                }`}
                              >
                                —
                              </td>
                            );
                          }
                          const dotColor = probeLatencyColor(res.ok, res.latencyMs);
                          const barWidth = res.ok
                            ? Math.min(100, Math.max(8, (res.latencyMs / 260) * 100))
                            : 100;

                          return (
                            <td
                              key={node.id}
                              onMouseEnter={() => setHoveredCell({ nodeId: node.id, targetId: target.id })}
                              className={`whitespace-nowrap px-3 py-2.5 font-mono-num transition-colors ${
                                isExact ? "bg-white/80" : isCrosshair ? "bg-white/35" : ""
                              }`}
                            >
                              <div className="flex items-center gap-2 text-[#1d1d1f]">
                                <span
                                  aria-hidden="true"
                                  className="h-1.5 w-1.5 rounded-full"
                                  style={{ backgroundColor: dotColor }}
                                />
                                <span className={`font-medium ${probeTextToneClass(res.ok, res.latencyMs, res.lossPct)}`}>
                                  {res.ok ? `${res.latencyMs.toFixed(1)} ms` : "超时"}
                                </span>
                                {res.lossPct > 0 && (
                                  <span className="text-[11px] font-semibold text-[#9a4500]">
                                    {res.lossPct}% 丢包
                                  </span>
                                )}
                              </div>
                              <div className="liquid-track mt-1 h-[3px] w-20 overflow-hidden rounded-full">
                                <div
                                  className="h-full rounded-full transition-all duration-300"
                                  style={{ width: `${barWidth}%`, backgroundColor: dotColor }}
                                />
                              </div>
                            </td>
                          );
                        })}
                        {canManage && (
                          <td className="px-2 py-2.5 text-right">
                            <button
                              type="button"
                              onClick={() => onRequestDeleteProbe(target)}
                              aria-label={`删除节点拨测 ${target.name}`}
                              className="inline-flex h-8 w-8 items-center justify-center rounded-full text-[#434a59] transition hover:bg-[#FF3B30]/10 hover:text-[#c41e14]"
                              title="删除"
                            >
                              <Trash2 className="h-3.5 w-3.5" />
                            </button>
                          </td>
                        )}
                      </tr>
                    );
                  });

                  if (groupedTargets.length <= 1) {
                    return rows;
                  }

                  return [
                    <tr key={`group-${section.group}`} className="bg-[#1d1d1f]/[0.025]">
                      <td
                        colSpan={colSpanAll}
                        className="px-3 py-1.5 text-[11.5px] font-semibold tracking-[0.01em] text-[#3d4350]"
                      >
                        {section.group}
                      </td>
                    </tr>,
                    ...rows,
                  ];
                })
              )}
            </tbody>
          </table>
        </div>
      </section>
    </div>
  );
}
