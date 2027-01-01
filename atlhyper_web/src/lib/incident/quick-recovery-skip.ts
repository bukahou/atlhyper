/**
 * 自动深度分析先等了一小段、到时已很快自己恢复而没做的那一条：等了多久、累计异常多久、门槛多久（都由后端给，这里只填模板）
 */
import type { components } from "@/types/api.gen";
import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import { fill } from "@/lib/format/template";
import { durationLabel, type DurationUnits } from "@/lib/incident/format";

type Skip = Pick<components["schemas"]["InvestigationSkip"], "waitSeconds" | "limitSeconds" | "activeSeconds">;

export function quickRecoverySkipText(skip: Skip, t: Pick<IncidentDetailTranslations, "timelineInvestigationSkipped">, units: DurationUnits): string {
  return fill(t.timelineInvestigationSkipped.quick_recovery ?? "", {
    wait: durationLabel(skip.waitSeconds ?? 0, units),
    active: durationLabel(skip.activeSeconds ?? 0, units),
    limit: durationLabel(skip.limitSeconds ?? 0, units),
  });
}
