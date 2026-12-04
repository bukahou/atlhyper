/**
 * 错误页与错误详情共用的展示映射：状态的颜色、分桶的刻度时刻、带进提问页的那句。只做展示，不做判断。
 */
import type { ErrorGroupState } from "@/api/errors";
import type { Tone } from "@/ui/primitives/basic";
import { fill } from "@/ui/format/template";

/** 新出现、又出现标红，变多标黄，其余不上色 */
export const ERROR_STATE_TONE: Record<ErrorGroupState, Tone> = { new: "crit", back: "crit", rising: "warn", ongoing: "", known: "" };

export const ERROR_STATES: ErrorGroupState[] = ["new", "back", "rising", "ongoing", "known"];

/** 第 i 个桶的起点（后端给起点与桶宽，这里只为刻度写出时刻） */
export function bucketTimes(from: string, stepSeconds: number, n: number): string[] {
  const start = Date.parse(from);
  return Array.from({ length: n }, (_, i) => new Date(start + i * stepSeconds * 1000).toISOString());
}

/** 错误详情「问 AtlHyper」带进提问页的那句（服务、类型、接口；没有类型时用 noType） */
export function errorAskDraft(g: { service: string; type: string; operation: string }, template: string, noType: string): string {
  return fill(template, { service: g.service, type: g.type || noType, operation: g.operation });
}
