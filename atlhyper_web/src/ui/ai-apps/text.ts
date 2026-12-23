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
    join: t.ui.join,
    labelOf,
    /** 服务 · 环境 · 用途（与用途表同一个写法） */
    fullLabelOf: (u: GenAIUse) => fullUseLabel(u, labelOf(u), a.otherUse),
    /** 用途下面那行小字 */
    noteOf: (u: GenAIUse) => (u.agent ? (a.kindNotes[u.agent] ?? "") : a.entryNote),
    reason: (code: string) => a.reasons[code] ?? code,
    duration: (ms: number) => msText(ms, t.ui.services.units),
  };
}

/**
 * 一种用途的全名：服务 · 环境 · 用途。环境是用途身份的一部分（同一个服务没报环境与报了 dev 的是两种用途），报了就写出来，
 * 否则图例上两条同名分不出；没报环境的不写
 */
export function fullUseLabel(u: Pick<GenAIUse, "key" | "service" | "environment">, label: string, otherUse: string): string {
  if (u.key === "_other") return otherUse;
  return u.environment ? `${u.service} · ${u.environment} · ${label}` : `${u.service} · ${label}`;
}
