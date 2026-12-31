"use client";

/**
 * 几张历史图与「谁在用」：平时两块一起看同一刻。谁在用只留 7 天，看 90 天、1 年时两块各看各的，它照看最近 7 天、旁边写明；
 * 自己选的一段早到要由主控存着的给时，那一段里没有谁在用，收成一行。
 */
import type { ReactNode } from "react";
import { useI18n } from "@/i18n/context";
import { SharedMoment } from "@/ui/charts/shared-moment";
import { isLongPreset, type LongUiRange } from "@/ui/hooks/useUiRange";
import { PlainLine } from "@/ui/primitives/FoldCard";
import { Card } from "@/ui/primitives/layout";

interface Props {
  range: LongUiRange;
  /** 这一段由主控存着的给 */
  stored: boolean;
  charts: ReactNode;
  /** 没有「谁在用」的不给；note 写在它的标题旁边 */
  usage?: (note: string) => ReactNode;
}

export function ChartsWithUsage({ range, stored, charts, usage }: Props) {
  const { t } = useI18n();
  const w = t.ui.history.weekOnly;
  if (!stored && !isLongPreset(range)) return <SharedMoment hold>{charts}{usage?.("")}</SharedMoment>;
  return (
    <>
      <SharedMoment>{charts}</SharedMoment>
      {usage && (range.kind === "custom"
        ? <Card className="c12"><PlainLine title={t.ui.whoUses.title}>{w.programsGone}</PlainLine></Card>
        : <SharedMoment hold>{usage(w.programs)}</SharedMoment>)}
    </>
  );
}
