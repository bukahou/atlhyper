/**
 * 用途的名字与「什么时候运行」一句话（只做显示：按后端的触发字段选模板）。
 */
import type { AIAutonomy } from "@/api/ai-autonomy";
import type { RoleBudget } from "@/api/ai-provider";
import { roleAutoTrigger } from "@/lib/ai/ai-budget-form";
import type { UiTranslations } from "@/types/i18n-ui";
import { fill } from "@/lib/format/template";
import { spanText } from "@/lib/format/time";

type AiTexts = UiTranslations["ai"];

export function roleName(role: string, a: AiTexts): string {
  return (a.roles as Record<string, string>)[role] ?? role;
}

export function roleWhen(b: RoleBudget, a: AiTexts): string {
  const trigger = roleAutoTrigger(b.role);
  if (!trigger.severity) return a.when.chat;
  if (trigger.mode && b.autoTriggerMode === "manual") return a.when.manual;
  const severity = b.autoTriggerMinSeverity;
  if (severity === "off") return a.when.off;
  const card = a.autonomy.title;
  const base = severity === "low"
    ? fill(a.when.everyIncident, { card })
    : fill(a.when.atLeast, { severity: (a.severity as Record<string, string>)[severity] ?? severity, card });
  if (trigger.mode && b.autoTriggerMode === "schedule") {
    return fill(a.when.window, { start: b.scheduleStartTime ?? "", end: b.scheduleEndTime ?? "" }) + base;
  }
  return base;
}

/** 档位卡下自动调查的那一句：复发时多久内不重查、24 小时内最多几次（数由后端随 /api/v2/ai/autonomy 的 limits 下发） */
export function autoInvestigationText(
  limits: Pick<AIAutonomy["limits"], "reinvestigateAfterSeconds" | "autoInvestigationsPerDay">,
  s: AiTexts["autonomy"],
  duration: { minutes: string; hours: string; days: string },
): string {
  return fill(s.recurrence, { after: spanText(limits.reinvestigateAfterSeconds, duration), n: limits.autoInvestigationsPerDay });
}
