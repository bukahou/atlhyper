"use client";

/**
 * 一台机器的七张图：CPU、内存、内存压力、磁盘读写、网络、温度，加一张整行宽的磁盘空间（系统盘的使用率，看哪天开始涨）。
 * 集群里的节点与不在 K8s 里的机器同一套，历史由各自的页取了给进来。时间范围跟着顶栏（历史接口按小时取）。
 * 引擎的基线还在学的图，说明后面写学了几个点（节点详情接口给）。
 */
import type { UseQueryResult } from "@tanstack/react-query";
import type { NicDropMark } from "@/api/node-metrics";
import type { NodeChartBaseline, Point } from "@/types/node-metrics";
import { useI18n } from "@/i18n/context";
import { formatBytes } from "@/lib/format";
import { ChartCard, TimeChart } from "@/ui/charts/TimeChart";
import type { TimePoint } from "@/ui/charts/timechart";
import { fill } from "@/ui/format/template";
import { useUiRange, useUiRangeSpan, type UiRange } from "@/ui/hooks/useUiRange";
import { NodeNics } from "@/ui/infra/NodeNics";
import type { NodeNic } from "@/ui/infra/nic-text";
import { tempLines } from "@/ui/infra/temp-lines";
import { LoadFailed } from "@/ui/states/LoadFailed";

const PRESET_HOURS = { "15m": 1, "1h": 1, "24h": 24, "7d": 168 } as const;

/** 顶栏的时间范围 → 历史接口的小时数（自定义范围按跨度取整，最多 7 天） */
function rangeHours(range: UiRange): number {
  if (range.kind === "preset") return PRESET_HOURS[range.preset];
  const hours = Math.ceil((Date.parse(range.to) - Date.parse(range.from)) / 3_600_000);
  return Math.min(Math.max(hours, 1), 168);
}

export function useRangeHours(): number {
  const [range] = useUiRange();
  return rangeHours(range);
}

/** 一段历史：各条曲线、主磁盘的读写为什么取不到、网卡断开过的时刻 */
export interface NodeHistory {
  series: Record<string, Point[]>;
  diskIOUnavailable: "lvm_volume" | "root_device" | null;
  nicDrops: NicDropMark[];
}

const pct = (v: number) => `${Math.round(v)}%`;
const bytesRate = (v: number) => `${formatBytes(Math.round(v), v >= 1024 * 1024 ? 1 : 0)}/s`;
/** 网络按位：b / Kb / Mb / Gb 每秒 */
function bitsRate(bytesPerSec: number): string {
  const bits = bytesPerSec * 8;
  for (const [unit, size] of [["Gb", 1e9], ["Mb", 1e6], ["Kb", 1e3]] as const) {
    if (bits >= size) return `${(bits / size).toFixed(bits >= size * 10 ? 0 : 1)} ${unit}/s`;
  }
  return `${Math.round(bits)} b/s`;
}
const celsius = (v: number) => `${Math.round(v)} °C`;

export function NodeCharts({ history, size, baselines, nic }: { history: UseQueryResult<NodeHistory>; size?: { cpuCores: number; memoryBytes: number }; baselines?: NodeChartBaseline[]; nic?: NodeNic }) {
  const { t } = useI18n();
  const s = t.ui.infra.node.charts;
  const span = useUiRangeSpan();
  const data = history.data?.series;
  const series = (key: string): TimePoint[] => (data?.[key] ?? []).map((p) => ({ t: Date.parse(p.timestamp), v: p.value }));
  const last = (key: string) => {
    const pts = data?.[key] ?? [];
    return pts.length > 0 ? pts[pts.length - 1].value : undefined;
  };
  // 还在取、没取到、真的没有数据是三回事
  const empty = history.isError ? <LoadFailed query={history} line /> : history.isPending ? t.ui.states.loading : s.empty;
  // 引擎的基线还在学的图：说明后面接上学了几个点（点数与门槛由后端给）
  const learning = (key: string) => {
    const b = baselines?.find((x) => x.chart === key);
    return b?.learning ? fill(s.learning, { n: b.samples, of: b.learnAfter }) : "";
  };
  const card = (key: string, title: string, sub: string, format: (v: number) => string, unit: string, yMax?: number, className?: string) => {
    const v = last(key);
    const note = learning(key);
    return (
      <ChartCard key={key} className={className} signal="metrics" title={title} sub={sub && note ? `${sub} · ${note}` : sub || note} value={v === undefined ? undefined : format(v)} unit={unit}>
        <TimeChart span={span} points={series(key)} yMax={yMax} format={format} label={title} empty={empty} />
      </ChartCard>
    );
  };
  const cores = size?.cpuCores ?? 0;
  // 温度：每格的平均画主线，每格里的最高值另画一条细线（短时冲高不被平均抹平）；1 小时以内每格一个读数，只有一条
  const temp = tempLines(data ?? {});
  // 系统盘是 LVM 卷、或认不出是哪块盘时读写取不到（后端写明原因）：写一句，不留一张空图让人以为没有读写
  const diskIOCard =
    history.data?.diskIOUnavailable ? (
      <ChartCard key="diskIO" signal="metrics" title={s.diskIO} sub={s.diskIOSub}>
        <div className="chart">
          <div className="empty">{history.data.diskIOUnavailable === "root_device" ? s.diskIORoot : s.diskIOLvm}</div>
        </div>
      </ChartCard>
    ) : (
      card("diskIO", s.diskIO, s.diskIOSub, bytesRate, "")
    );
  const tempCard = (
    <ChartCard key="temp" signal="metrics" title={s.temp} sub={temp.peak ? `${s.tempSub} · ${s.tempAvgPeak}` : s.tempSub} value={last("temp") === undefined ? undefined : celsius(last("temp") ?? 0)}>
      <TimeChart span={span} points={temp.avg} format={celsius} label={temp.peak ? s.tempAvg : s.temp} empty={empty} extra={temp.peak ? [{ label: s.tempPeak, points: temp.peak }] : []} />
      {temp.peak && (
        <div className="legend">
          <span><i className="s1" />{s.tempAvg}</span>
          <span><i className="s2" />{s.tempPeak}</span>
        </div>
      )}
    </ChartCard>
  );
  // 网络：下面写各网卡最近断过没有，曲线上标出断开的时刻
  const drops = history.data?.nicDrops ?? [];
  const networkCard = (
    <ChartCard key="network" signal="metrics" title={s.network} sub={drops.length > 0 ? `${s.networkSub} · ${s.networkMarks}` : s.networkSub} value={last("network") === undefined ? undefined : bitsRate(last("network") ?? 0)}>
      <TimeChart span={span} points={series("network")} format={bitsRate} label={s.network} empty={empty} marks={drops.map((d) => ({ t: Date.parse(d.at), label: fill(t.ui.infra.nic.mark, { nic: d.nic, n: d.times }) }))} />
      {nic && <NodeNics nic={nic} />}
    </ChartCard>
  );
  return (
    <>
      {card("cpu", s.cpu, cores > 0 ? fill(s.cpuSub, { cores }) : "", pct, "", 100)}
      {card("memory", s.memory, size && size.memoryBytes > 0 ? fill(s.memorySub, { memory: formatBytes(size.memoryBytes, 0) }) : "", pct, "", 100)}
      {card("memPressure", s.pressure, s.pressureSub, pct, "", 100)}
      {diskIOCard}
      {networkCard}
      {tempCard}
      {card("disk", s.disk, s.diskSub, pct, "", 100, "c12")}
    </>
  );
}
