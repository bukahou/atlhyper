"use client";

/**
 * 一步工具结果交给 AI 之前出口兜底做了什么（遮挡了几处疑似凭据）；计数由后端给（提问页与事件的调查过程共用，计数为 0 的步不放它）。
 */
import { useI18n } from "@/i18n/context";
import { fill } from "@/ui/format/template";

export function EgressNote({ redacted, lead }: { redacted: number; lead?: string }) {
  const { t } = useI18n();
  const s = t.ui.ask.egress;
  return (
    <span className="xs mut2">
      {lead}
      {fill(s.redacted, { n: redacted })}
    </span>
  );
}
