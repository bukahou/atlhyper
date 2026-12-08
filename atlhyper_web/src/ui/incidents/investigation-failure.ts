/**
 * 失败的调查说清原因：交了报告但每次都被退回（ai_report_rejected）时，写退回了几次、最后一次哪几栏不合格；
 * 其余按错误码的通用说法。次数与栏由后端给，这里只翻成话（按错误码判，不看文案）。
 */
import type { IncidentInvestigation } from "@/api/aiops";
import type { IncidentTimelineItem } from "@/types/incident-view";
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

interface LastFailureTexts {
  lastFailed: string;
  lastFailedNote: string;
  lastFailedNoteNoWho: string;
}

/**
 * 有结论之后再查没查完（lastFailure 由后端给）：「最近一次重新调查没有完成：<原因>。下面仍是 <时间> 的结论。」
 * 与那一次带的补充说明（没有为 null）；没有失败为 null。原因按错误码翻（不看文案）；shownAt 是显示着的那份结论的时间（已格式化）
 */
export function lastFailureLines(
  f: IncidentInvestigation["lastFailure"],
  shownAt: string,
  s: LastFailureTexts,
  byCode: (code?: string) => string,
): { head: string; note: string | null } | null {
  if (!f) return null;
  const head = fill(s.lastFailed, { reason: byCode(f.errorCode || undefined), time: shownAt });
  if (!f.note) return { head, note: null };
  return { head, note: f.requestedBy ? fill(s.lastFailedNote, { who: f.requestedBy, note: f.note }) : fill(s.lastFailedNoteNoWho, { note: f.note }) };
}

/**
 * 时间线里「调查没有完成」那一条：自动的写「自动调查没有完成：<原因>」，人点的写「<谁> 发起的调查没有完成：<原因>」
 * （看不到操作人时 actor 被后端裁掉，写 someone）。原因按错误码翻（不看文案）；补充说明由时间线照常附在后面
 */
export function failedTimelineText(
  f: NonNullable<IncidentTimelineItem["failure"]>,
  actor: string | null | undefined,
  s: { auto: string; manual: string },
  byCode: (code?: string) => string,
  someone: string,
): string {
  const reason = byCode(f.errorCode || undefined);
  return f.auto ? fill(s.auto, { reason }) : fill(s.manual, { actor: actor || someone, reason });
}
