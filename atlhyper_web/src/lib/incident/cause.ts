/**
 * 调查的原因分直接原因与根本原因两栏：只放得下一句的地方怎么写。给哪一样由后端定（lead.kind），这里只选说法
 */
import type { components } from "@/types/api.gen";
import type { IncidentPageTranslations } from "@/i18n/locales/ui-incident-page-zh";
import { fillTemplate } from "./view-format";

export type InvestigationLead = components["schemas"]["InvestigationLead"];

/** 那一句与它是哪一样；都没查清又说不出最可能的，写还差什么 */
export function leadText(lead: InvestigationLead, t: IncidentPageTranslations["cause"]["lead"]): string {
  if (lead.kind === "unclear" && !lead.statement) return fillTemplate(t.gap, { s: lead.gap });
  return fillTemplate(t[lead.kind], { s: lead.statement });
}
