import type { DomainSLOV2 } from "@/types/slo";
import { fill } from "@/lib/format/template";
import { grouped } from "@/lib/format/number";
import type { delayLabel } from "@/lib/incident/format";
import { targetSpanText } from "@/ui/slo/budget";
import { dataSpanText } from "@/ui/slo/view-window";

type SpanUnits = Parameters<typeof delayLabel>[1];
type OutlookKey = DomainSLOV2["outlook"]["code"] | "exhaustedExactly";

/** 还能错几次、照现在的速度多久用完的那一句（几次、多久、是哪一种都由后端给，这里只按代码取文案、填数） */
export function outlookText(d: DomainSLOV2, t: { side: { outlook: Record<OutlookKey, string> }; targetSpan: { days: string; mixed: string } }, units: SpanUnits): string {
  const o = d.outlook;
  const key: OutlookKey = o.code === "exhausted" && o.over === 0 ? "exhaustedExactly" : o.code;
  return fill(t.side.outlook[key], {
    left: grouped(o.left),
    over: grouped(o.over),
    when: dataSpanText(o.seconds, t, units),
    target: targetSpanText(d.target.windowDays, t.targetSpan),
    total: grouped(d.targetSummary?.totalRequests ?? 0),
    data: dataSpanText(d.partialData?.spanSeconds ?? 0, t, units),
  });
}
