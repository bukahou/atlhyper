/**
 * AI 应用页的文字：用途、出错原因、时长都按后端给的代码与数出文字（不在前端判断）。
 */
import type { GenAIUse } from "@/api/genai";
import { useI18n } from "@/i18n/context";
import { msText } from "@/ui/format/number";

export function useGenAIText() {
  const { t } = useI18n();
  const a = t.ui.aiApps;
  const labelOf = (u: GenAIUse) => {
    if (u.key === "_other") return a.otherUse;
    return u.agent ? (a.kinds[u.agent] ?? u.agent) : u.entry;
  };
  return {
    a,
    labelOf,
    /** 服务 · 用途 */
    fullLabelOf: (u: GenAIUse) => (u.key === "_other" ? a.otherUse : `${u.service} · ${labelOf(u)}`),
    /** 用途下面那行小字 */
    noteOf: (u: GenAIUse) => (u.agent ? (a.kindNotes[u.agent] ?? "") : a.entryNote),
    reason: (code: string) => a.reasons[code] ?? code,
    duration: (ms: number) => msText(ms, t.ui.services.units),
  };
}
