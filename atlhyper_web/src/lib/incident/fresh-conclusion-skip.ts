/**
 * 自动深度分析沿用上一份结论、没有再做的那一条：哪一种触发、沿用哪一份、把握多少、那一次用了多少 token（都由后端给，这里只填模板）
 */
import type { components } from "@/types/api.gen";
import type { IncidentDetailTranslations } from "@/types/i18n-incident";
import { compactNumber } from "@/lib/format/number";
import { fill } from "@/lib/format/template";

type Skip = Pick<components["schemas"]["InvestigationSkip"], "trigger" | "confidencePct" | "lastTokens">;

export function freshConclusionSkipText(skip: Skip, time: string, t: Pick<IncidentDetailTranslations, "timelineInvestigationSkipped" | "timelineSkipTriggers">): string {
  const text = fill(t.timelineInvestigationSkipped.fresh_conclusion ?? "", {
    trigger: t.timelineSkipTriggers[skip.trigger ?? ""] ?? "",
    time,
    confidence: skip.confidencePct ?? 0,
  });
  return skip.lastTokens ? fill(t.timelineInvestigationSkipped.fresh_conclusion_tokens ?? "", { text, tokens: compactNumber(skip.lastTokens) }) : text;
}
