"use client";

/**
 * 一步工具结果交给 AI 之前做了什么：出口兜底遮挡了几处疑似凭据、按共用名单去掉了什么。
 * 计数都由后端给，这里只按非零的项各出一句（提问页与事件的调查过程共用；两样都没有的步不放它）。
 */
import type { ToolNarrowed } from "@/types/ai-chat";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";

export function EgressNote({ redacted, narrowed, lead }: { redacted: number; narrowed: ToolNarrowed | null; lead?: string }) {
  const { t } = useI18n();
  const s = t.ui.ask.egress;
  const parts: string[] = [];
  if (redacted > 0) parts.push(fill(s.redacted, { n: redacted }));
  if (narrowed && narrowed.attributes > 0) parts.push(fill(s.attributes, { n: narrowed.attributes }));
  if (narrowed && narrowed.fields > 0) parts.push(fill(s.fields, { n: narrowed.fields }));
  if (narrowed && narrowed.rows > 0) parts.push(fill(s.rows, { n: narrowed.rows }));
  return (
    <span className="xs mut2">
      {lead}
      {parts.join(" · ")}
    </span>
  );
}
