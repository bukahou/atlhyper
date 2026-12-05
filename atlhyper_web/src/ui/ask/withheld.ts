/**
 * 一步工具结果没给出来时写的那句话（提问页与事件的调查过程共用）。
 * 原因与数据的类别都由后端给（reason / label），这里只按它们挑文案。
 */
import type { ToolWithheld } from "@/types/ai-chat";
import type { askZh } from "@/i18n/locales/ui-ask-zh";
import { fill } from "@/ui/format/template";

export function withheldText(s: (typeof askZh)["withheld"], w: ToolWithheld): string {
  const what = s.dataLabel[w.label] || s.dataLabel[""];
  switch (w.reason) {
    case "sensitivity":
      return fill(s.sensitivity, { what });
    case "permission":
      return fill(s.permission, { what });
    case "expired":
      return fill(s.expired, { what, days: w.retentionDays ?? 0 });
  }
}
