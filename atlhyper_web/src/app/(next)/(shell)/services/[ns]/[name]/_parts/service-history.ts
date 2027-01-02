/** 服务 90 天、1 年的历史：接口的点 → 几条线（纯函数），以及什么时候看它、详情的别的几块看哪一段 */
import type { ServiceHistory } from "@/api/observe-apm";
import type { HistoryCell } from "@/ui/charts/history";
import { isLongPreset, withinWeek, type LongUiRange, type UiRange } from "@/ui/hooks/useUiRange";

type Point = ServiceHistory["points"][number];

/** 请求写成每小时多少个：很少有人用的服务写每秒会全是 0.00 */
export function serviceHistoryCells(points: Point[]) {
  const cells = (pick: (p: Point) => Pick<HistoryCell, "v" | "lo" | "hi"> | null): HistoryCell[] =>
    points.flatMap((p) => {
      const got = pick(p);
      return got ? [{ t: Date.parse(p.timestamp), ...got, ...(p.hours !== undefined && { hours: p.hours }) }] : [];
    });
  const ms = (key: "p50Ms" | "p99Ms") => cells((p) => (p[key] === undefined ? null : { v: p[key] }));
  return {
    requests: cells((p) => ({ v: p.rps * 3600, ...(p.requestsPerHour && { lo: p.requestsPerHour.fewest, hi: p.requestsPerHour.most }) })),
    error: cells((p) => (p.successRate === undefined ? null : { v: (1 - p.successRate) * 100 })),
    p95: cells((p) => (p.p95Ms === undefined ? null : { v: p.p95Ms, ...(p.slowestHour && { hi: p.slowestHour.p95Ms }) })),
    p50: ms("p50Ms"),
    p99: ms("p99Ms"),
  };
}

/** 详情接口最长收 30 天（主控的 handler.MaxTimeWindow） */
export const DETAIL_LONGEST_MS = 30 * 86400_000;
const tooLong = (range: LongUiRange) => range.kind === "custom" && Date.parse(range.to) - Date.parse(range.from) > DETAIL_LONGEST_MS;

/** 详情里图以外的几块看哪一段：接口与调用只留 7 天，选得更长时看最近 7 天 */
export const detailRange = (range: LongUiRange): UiRange => (tooLong(range) ? { kind: "preset", preset: "7d" } : withinWeek(range));

/** 图看不看存着的历史：选了 90 天、1 年，或自己选的一段早到接口已经没有数（operationsFrom 由后端给） */
export const showsHistory = (range: LongUiRange, operationsFrom: string | null | undefined): boolean => isLongPreset(range) || tooLong(range) || (range.kind === "custom" && Boolean(operationsFrom));
