/**
 * 服务指标的值与「平时的范围」怎么写（只做显示）。后端给单位与两端的数（服务详情的 ranges），这里按语言写成一句话。
 */
import { formatBytes } from "@/lib/format";
import { MS_STEP, RPS_STEP, msText, msTiny, rpsText, rpsTiny } from "@/ui/format/number";
import { fill } from "@/ui/format/template";

/** 单位文字（服务语言文件的 units） */
export interface MetricUnits {
  ms: string;
  s: string;
  perSec: string;
}

/** 「平时的范围」的两种句子：两端都写，或两端都小到显示不出来时整句写「平时不到 …」 */
export interface UsualRangeTexts {
  range: string;
  rangeBelow: string;
}

/** 服务指标的一个值：pct 为百分比，ms 毫秒，rps 每秒请求，bytes 字节，其余为个数 */
export function metricValueText(unit: string, v: number, units: MetricUnits): string {
  switch (unit) {
    case "pct":
      return `${Number(v.toFixed(2))}%`;
    case "ms":
      return msText(v, units);
    case "rps":
      return rpsText(v, units.perSec);
    case "bytes":
      return formatBytes(v, 0);
  }
  return String(Math.round(v));
}

/** 两端都显示成「<1 毫秒」「<0.1/秒」（下沿可以是 0）时，最小一格写成的「1 毫秒」「0.1/秒」；不是这种情形时 null */
function belowStep(unit: string, low: number, high: number, units: MetricUnits): string | null {
  if (unit === "ms" && msTiny(high) && (low === 0 || msTiny(low))) return units.ms.replace("{n}", String(MS_STEP));
  if (unit === "rps" && rpsTiny(high) && (low === 0 || rpsTiny(low))) return units.perSec.replace("{n}", String(RPS_STEP));
  return null;
}

/** 「平时在 低 – 高」；两端都不到最小一格时整句写「平时不到 1 毫秒」「平时不到 0.1/秒」 */
export function usualRangeText(r: { unit: string; low: number; high: number }, texts: UsualRangeTexts, units: MetricUnits): string {
  const below = belowStep(r.unit, r.low, r.high, units);
  if (below) return fill(texts.rangeBelow, { v: below });
  return fill(texts.range, { low: metricValueText(r.unit, r.low, units), high: metricValueText(r.unit, r.high, units) });
}
