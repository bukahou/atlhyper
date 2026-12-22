import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import type { IncidentDetailView } from "@/types/incident-view";
import { fill } from "@/ui/format/template";
import { shortDateTime } from "@/ui/format/time";

/**
 * 页头「服务恢复」那一行：拿到了写时刻；拿不到时不写「未知」，改说风险回落的时刻（与「持续了多久」同一个终点）并说明为什么；
 * 失联关闭的两个时刻都没有，照实写不知道。为什么拿不到由后端给（unknownReason）
 */
export function recoveryText(r: NonNullable<IncidentDetailView["actualRecovery"]>, kind: string, d: IncidentDetailTranslations, now: Date): string {
  if (r.at) return fill(d.actualRecovery, { time: shortDateTime(r.at, now) });
  if (r.unknownReason === "lost" || !r.riskFellAt) return d.actualRecoveryLost;
  return fill(d.riskFell[r.unknownReason === "no_ready_state" ? "no_ready_state" : "not_observed"], { time: shortDateTime(r.riskFellAt, now), kind });
}
