"use client";

/**
 * 从别的页带着一段时间跳过来时，页面顶上的一行：这一页看的是哪一段（不跟顶栏）、回到顶栏的时间范围。
 */
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { rangeText } from "@/lib/format/time";
import { UiLink } from "@/ui/primitives/basic";
import { Icon } from "@/ui/primitives/icons";

export function FixedRangeBar({ from, to, backHref }: { from: string; to: string; backHref: string }) {
  const { t } = useI18n();
  return (
    <div className="owner-bar c12">
      <Icon name="clock" />
      <span className="grow">{fill(t.ui.time.fixedRange, { range: rangeText(from, to) })}</span>
      <UiLink href={backHref}>{t.ui.time.fixedRangeBack}</UiLink>
    </div>
  );
}
