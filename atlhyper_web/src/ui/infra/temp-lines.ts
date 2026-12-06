/**
 * 节点温度曲线的两条线：每格的平均（主线）与每格里的最高值（细线，短时冲高在平均里会被抹平）。
 * 两条都由后端按格算好；1 小时以内每格只有一个读数，后端不给最高值，这里也就只有一条。
 */
import type { TimePoint } from "@/ui/charts/timechart";

type Point = { timestamp: string; value: number };

const toTime = (pts: Point[] | undefined): TimePoint[] => (pts ?? []).map((p) => ({ t: Date.parse(p.timestamp), v: p.value }));

export function tempLines(data: Record<string, Point[] | undefined>): { avg: TimePoint[]; peak: TimePoint[] | null } {
  const peak = toTime(data.tempMax);
  return { avg: toTime(data.temp), peak: peak.length > 0 ? peak : null };
}
