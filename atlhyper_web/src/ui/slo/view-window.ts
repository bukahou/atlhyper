/**
 * SLO 页看 30 天、90 天（主控存着的）时多出来的几样写法与摆法（纯函数）：
 * 那一段里的读数、存着的不满时有多久、按天的柱怎么照时刻摆。数都由后端给。
 */
import type { SLOErrorBucket } from "@/api/slo";
import type { sloZh } from "@/i18n/locales/ui-slo-zh";
import type { DomainSLOListResponseV2, DomainSLOV2 } from "@/types/slo";
import { grouped, msText } from "@/lib/format/number";
import { fill } from "@/lib/format/template";
import { shortDateTime } from "@/lib/format/time";
import { delayLabel } from "@/lib/incident/format";
import { availabilityText } from "@/ui/slo/budget";

type SloText = typeof sloZh;
type DelayUnits = Parameters<typeof delayLabel>[1];
type Units = { ms: string; s: string; delay: DelayUnits };

const DAY = 86400;

/** 看的是主控存着的那两档（一天一格） */
export const isStoredWindow = (window: string): boolean => window === "30d" || window === "90d";

/** 一段时长：两天以上写整天（零头不算），更短的写小时、分钟 */
export const dataSpanText = (seconds: number, s: Pick<SloText, "targetSpan">, units: DelayUnits): string =>
  seconds >= 2 * DAY ? fill(s.targetSpan.days, { n: Math.floor(seconds / DAY) }) : delayLabel(seconds, units);

type StoredView = Pick<DomainSLOListResponseV2, "window" | "windowNote" | "heldSeconds" | "dataFrom">;

/**
 * 看 30 天、90 天而达标按别的窗口判时，那一段里的成功率、P95 与个数；存着的不满时接着写有多久、从哪一刻起。
 * 上面的读数就是那一段的、7 天以内的为空串
 */
export function viewedText(page: StoredView, d: DomainSLOV2, s: SloText, units: Units, now: Date, joiner: string): string {
  if (!isStoredWindow(page.window) || page.window === `${d.target.windowDays}d`) return "";
  const window = `${s.windows[page.window]}${s.windowNote[page.windowNote] ?? ""}`;
  if (page.heldSeconds === 0) return fill(s.side.heldNone, { window });
  const held = page.heldSeconds !== null && fill(s.side.held, { data: dataSpanText(page.heldSeconds, s, units.delay), from: shortDateTime(page.dataFrom, now) });
  return [readings(d.summary, window, s, units), held].filter(Boolean).join(joiner);
}

function readings(m: DomainSLOV2["summary"], window: string, s: SloText, units: Units): string {
  if (!m || m.totalRequests === 0) return fill(s.side.viewedNone, { window });
  const p95 = msText(m.p95Latency, units);
  return fill(s.side.viewed, {
    window,
    availability: availabilityText(m.availability),
    p95: m.p95Estimated ? fill(s.estimated.value, { ms: p95 }) : p95,
    total: grouped(m.totalRequests),
    bad: grouped(m.badRequests),
  });
}

export interface ErrorSlot {
  from: string;
  /** 这一格没有数时为 null */
  bucket: SLOErrorBucket | null;
}

/** 出错分布的各格按时刻排开：中间没有数的日子也占一格，不把后面的往前挤 */
export function errorSlots(buckets: SLOErrorBucket[], stepSeconds: number): ErrorSlot[] {
  if (buckets.length === 0) return [];
  const first = Date.parse(buckets[0].from);
  const step = stepSeconds * 1000;
  const slots: ErrorSlot[] = [];
  for (const bucket of buckets) {
    const at = Math.round((Date.parse(bucket.from) - first) / step);
    while (slots.length < at) slots.push({ from: new Date(first + slots.length * step).toISOString(), bucket: null });
    slots.push({ from: bucket.from, bucket });
  }
  return slots;
}
