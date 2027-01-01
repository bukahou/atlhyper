"use client";

/**
 * 一块内容加载中的骨架。跟着顶栏时间范围走的块（给了 range）等过一秒还没好时，说在查多长的一段：
 * 范围长的要多等几秒，看的人知道是在查、不是卡住了。
 */
import { useEffect, useState } from "react";
import { useI18n } from "@/i18n/context";
import { fill } from "@/lib/format/template";
import { windowText } from "@/lib/format/time";
import { uiRangeWindow, type UiRange } from "@/ui/hooks/useUiRange";
import { Skeleton } from "@/ui/primitives/basic";

/** 等过多久才说在查什么：平时一秒内就好，不闪一下字 */
const EXPLAIN_AFTER_MS = 1000;

/** 时间范围有多长（秒） */
export const rangeSeconds = (range: UiRange): number => {
  const [from, to] = uiRangeWindow(range, 0);
  return Math.round((to - from) / 1000);
};

export function LoadingLines({ lines, range }: { lines: number; range?: UiRange }) {
  const { t } = useI18n();
  const [waited, setWaited] = useState(false);
  useEffect(() => {
    const timer = setTimeout(() => setWaited(true), EXPLAIN_AFTER_MS);
    return () => clearTimeout(timer);
  }, []);
  const s = t.ui.states;
  return (
    <div className="card-bd" aria-busy="true" aria-label={s.loading}>
      {waited && range && <p className="mnote" role="status" style={{ marginBottom: 8 }}><span>{fill(s.loadingRange, { span: windowText(rangeSeconds(range), t.ui.time.span) })}</span></p>}
      {Array.from({ length: lines }, (_, i) => <Skeleton key={i} width={i === 0 ? "40%" : i % 2 ? "100%" : "80%"} />)}
    </div>
  );
}
