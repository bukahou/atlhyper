/**
 * 复盘「不需要」那一句（纯函数）：AtlHyper 自己标的按原因码写（门槛由后端给），人标的照原来那一句；不认识的原因码也照原来那一句。
 */
import type { Postmortem } from "@/api/postmortem";
import { fill } from "@/lib/format/template";
import { spanText } from "@/lib/format/time";

export function skippedNoteText(
  p: Pick<Postmortem, "autoSkipped">,
  texts: { skippedNote: string; autoSkipped: Record<string, string> },
  span: { minutes: string; hours: string; days: string },
): string {
  const auto = p.autoSkipped;
  const template = auto ? texts.autoSkipped[auto.reason] : undefined;
  if (!auto || !template) return texts.skippedNote;
  return fill(template, { limit: spanText(auto.limitSeconds, span) });
}
