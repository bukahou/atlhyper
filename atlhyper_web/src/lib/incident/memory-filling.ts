/**
 * 「内存快到上限」的曲线怎么画（纯函数：数都由后端给，这里只把等间隔的一串换成各自的时刻）
 */
import type { components } from "@/types/api.gen";
import type { MemoryFillingCopy } from "@/i18n/locales/memory-filling";

type MemoryFilling = components["schemas"]["AIOpsMemoryFilling"];

/** 曲线的点（没有数的那几格不画）、横轴画到最晚到上限的时刻、两条竖标记 */
export function memoryFillingChart(m: MemoryFilling, copy: Pick<MemoryFillingCopy, "earliest" | "latest">) {
  const from = Date.parse(m.curve.from);
  const step = m.curve.stepSeconds * 1000;
  const points = m.curve.bytes.flatMap((v, i) => (v > 0 ? [{ t: from + i * step, v }] : []));
  const [first, last] = [Date.parse(m.fullFrom), Date.parse(m.fullTo)];
  return {
    points,
    span: { from, to: last },
    marks: [
      { t: first, label: copy.earliest },
      { t: last, label: copy.latest },
    ],
  };
}
