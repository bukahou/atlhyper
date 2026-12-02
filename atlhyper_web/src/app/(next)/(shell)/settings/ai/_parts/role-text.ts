/**
 * 用途的名字与「什么时候运行」一句话（只做显示：按后端的触发字段选模板）。
 */
import type { RoleBudget } from "@/api/ai-provider";
import { roleAutoTrigger } from "@/lib/ai-budget-form";
import type { UiTranslations } from "@/types/i18n-ui";
import { fill } from "@/ui/format/template";

type AiTexts = UiTranslations["ai"];

export function roleName(role: string, a: AiTexts): string {
  return (a.roles as Record<string, string>)[role] ?? role;
}

export function roleWhen(b: RoleBudget, a: AiTexts): string {
  const trigger = roleAutoTrigger(b.role);
  if (!trigger.severity) return a.when.chat;
  if (trigger.mode && b.autoTriggerMode === "manual") return a.when.manual;
  const severity = b.autoTriggerMinSeverity;
  if (severity === "off" || severity === "") return a.when.off;
  const base = severity === "low" ? a.when.everyIncident : fill(a.when.atLeast, { severity: (a.severity as Record<string, string>)[severity] ?? severity });
  if (trigger.mode && b.autoTriggerMode === "schedule") {
    return fill(a.when.window, { start: b.scheduleStartTime ?? "", end: b.scheduleEndTime ?? "" }) + base;
  }
  return base;
}
