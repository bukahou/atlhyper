/**
 * 错误页与错误详情共用的展示映射：状态的颜色、分桶的刻度时刻。只做展示，不做判断。
 */
import type { ErrorGroupState } from "@/api/errors";
import type { Tone } from "@/ui/primitives/basic";

/** 新出现、又出现标红，变多标黄，其余不上色 */
export const ERROR_STATE_TONE: Record<ErrorGroupState, Tone> = { new: "crit", back: "crit", rising: "warn", ongoing: "", known: "" };

export const ERROR_STATES: ErrorGroupState[] = ["new", "back", "rising", "ongoing", "known"];

/** 第 i 个桶的起点（后端给起点与桶宽，这里只为刻度写出时刻） */
export function bucketTimes(from: string, stepSeconds: number, n: number): string[] {
  const start = Date.parse(from);
  return Array.from({ length: n }, (_, i) => new Date(start + i * stepSeconds * 1000).toISOString());
}
