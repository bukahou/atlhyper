/** 一行里的小柱子：每个时段几次。没有的那一格空着，看得出是断断续续还是一直有 */
import type { Tone } from "@/ui/primitives/basic";

/** 最多画几根：再多时挨着的几格加在一起 */
const MAX_BARS = 30;

export function mergeBars(values: number[], limit = MAX_BARS): number[] {
  const size = Math.ceil(values.length / limit);
  if (size <= 1) return values;
  return Array.from({ length: Math.ceil(values.length / size) }, (_, i) => values.slice(i * size, (i + 1) * size).reduce((a, b) => a + b, 0));
}

export function SparkBars({ values, tone = "" }: { values: number[]; tone?: Tone }) {
  const bars = mergeBars(values);
  const top = Math.max(1, ...bars);
  return (
    <svg className={`spark-bars${tone ? ` ${tone}` : ""}`} viewBox={`0 0 ${bars.length * 4} 24`} preserveAspectRatio="none" aria-hidden="true">
      {bars.map((v, i) => v > 0 && <rect key={i} x={i * 4 + 0.5} width={3} y={24 - Math.max(2, (v / top) * 24)} height={Math.max(2, (v / top) * 24)} />)}
    </svg>
  );
}
