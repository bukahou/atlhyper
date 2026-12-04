/**
 * 失败的调查说清原因：交了报告但每次都被退回（ai_report_rejected）时，写退回了几次、最后一次哪几栏不合格；
 * 其余按错误码的通用说法。次数与栏由后端给，这里只翻成话（按错误码判，不看文案）。
 */
import type { IncidentInvestigation } from "@/api/aiops";
import { fill } from "@/ui/format/template";

interface FailureTexts {
  rejected: string;
  rejectedNoParts: string;
  partsSep: string;
  parts: Record<string, string>;
}

export function investigationFailureReason(
  x: Pick<IncidentInvestigation, "errorCode" | "reportRejections" | "rejectedParts">,
  s: FailureTexts,
  byCode: (code?: string) => string,
): string {
  if (x.errorCode !== "ai_report_rejected" || x.reportRejections <= 0) return byCode(x.errorCode || undefined);
  if (x.rejectedParts.length === 0) return fill(s.rejectedNoParts, { n: x.reportRejections });
  return fill(s.rejected, { n: x.reportRejections, parts: x.rejectedParts.map((p) => s.parts[p] ?? p).join(s.partsSep) });
}
