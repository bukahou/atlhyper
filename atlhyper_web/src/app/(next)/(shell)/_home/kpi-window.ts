/**
 * 四个数下面那行小字：数按什么时间算、曲线是哪一段。两个时长都由后端随简报给（BriefKPI.valueWindow、OverviewBrief.window）
 */
import type { BriefKPI, OverviewBrief } from "@/api/insight";
import type { UiTranslations } from "@/types/i18n-ui";
import { fill } from "@/ui/format/template";
import { windowText } from "@/ui/format/window";

type HomeCopy = UiTranslations["home"];

export function kpiWindowText(k: BriefKPI, brief: OverviewBrief, h: HomeCopy): string {
  return fill(h.kpiWindow, { value: windowText(k.valueWindow, h.win), window: windowText(brief.window, h.win) });
}
