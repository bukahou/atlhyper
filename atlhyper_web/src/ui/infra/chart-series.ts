/** 机器的历史曲线 → 每张图画哪几层（纯函数）。拆开的几层合起来就是总的那一条，都由后端给 */
import type { Point } from "@/types/node-metrics";
import type { AreaLayer } from "@/ui/charts/AreaChart";
import type { TimePoint } from "@/ui/charts/timechart";

export type ChartKey = "cpu" | "memory" | "network" | "diskIO" | "temp" | "memPressure" | "disk";

export interface ChartSpec {
  key: ChartKey;
  /** 叠着的几层，第一层在最下面 */
  layers: string[];
  /** 另画的细线 */
  line?: string;
}

/** 按页面上的先后 */
export const CHARTS: ChartSpec[] = [
  { key: "cpu", layers: ["cpuUser", "cpuSystem", "cpuIOWait", "cpuOther"] },
  { key: "memory", layers: [] },
  { key: "network", layers: ["netRx", "netTx"] },
  { key: "diskIO", layers: ["diskRead", "diskWrite"] },
  { key: "temp", layers: [], line: "tempMax" },
  { key: "memPressure", layers: [] },
  { key: "disk", layers: [] },
];

export type HistorySeries = Record<string, Point[] | undefined>;

export const toPoints = (points: Point[] | undefined): TimePoint[] => (points ?? []).map((p) => ({ t: Date.parse(p.timestamp), v: p.value }));

export interface ChartSeries {
  key: ChartKey;
  total: TimePoint[];
  /** 拆不开的（旧版 Station 只给总的）只有一层，键就是图的键 */
  layers: AreaLayer[];
  line: TimePoint[];
}

export function chartSeries(series: HistorySeries): ChartSeries[] {
  return CHARTS.map((c) => {
    const total = toPoints(series[c.key]);
    const split = c.layers.map((key) => ({ key, points: toPoints(series[key]) }));
    const whole = split.length > 0 && split.every((l) => l.points.length === total.length);
    return { key: c.key, total, layers: whole ? split : [{ key: c.key, points: total }], line: c.line ? toPoints(series[c.line]) : [] };
  });
}
