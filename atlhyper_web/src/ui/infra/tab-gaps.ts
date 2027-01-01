/**
 * 页签合计旁的「数不全」：这个页签里不是这一轮采到的那几类（后端随个数给 groups[].incomplete），悬停时写是哪几类、怎么算的。
 * 只照后端给的清单说，⛔ 不遍历各类去算。
 */
import type { ResourceGroupGap } from "@/api/resources";
import type { UiTranslations } from "@/types/i18n-ui";
import { fill } from "@/lib/format/template";

export type TabGapTexts = UiTranslations["infra"]["tabGaps"];

/** 都是这一轮采到的为 null；kindLabel：类型的显示名；time：RFC 3339 → 设备时区的短格式 */
export function tabGapNote(gaps: ResourceGroupGap[], s: TabGapTexts, kindLabel: (kind: string) => string, time: (iso: string) => string): string | null {
  if (gaps.length === 0) return null;
  const parts = gaps.map(({ kind, collection: c }) => {
    const k = kindLabel(kind);
    if (c.state === "not_collected") return fill(s.missing, { kind: k });
    return c.lastSuccessAt ? fill(s.reused, { kind: k, time: time(c.lastSuccessAt) }) : fill(s.reusedUnknown, { kind: k });
  });
  return fill(s.title, { kinds: parts.join(s.separator) });
}
