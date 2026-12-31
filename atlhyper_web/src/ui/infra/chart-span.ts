/** 节点与机器页的几张图看哪一段：顶栏的时间范围 → 历史接口、「谁在用」接口收的参数 */
import type { ChartSpan } from "@/api/node-metrics";
import type { UiRange } from "@/ui/hooks/useUiRange";

const PRESET_HOURS = { "15m": 1, "1h": 1, "24h": 24, "7d": 168 } as const;

/** 只收小时数的接口：自定义范围按跨度取整，最多 7 天 */
export function rangeHours(range: UiRange): number {
  if (range.kind === "preset") return PRESET_HOURS[range.preset];
  const hours = Math.ceil((Date.parse(range.to) - Date.parse(range.from)) / 3_600_000);
  return Math.min(Math.max(hours, 1), 168);
}

/** 固定的几档是最近几小时，自己选的、地址里带着的一段写明起止 */
export const chartSpan = (range: UiRange): ChartSpan => (range.kind === "custom" ? { start: range.from, end: range.to } : { hours: rangeHours(range) });
