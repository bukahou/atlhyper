"use client";

/**
 * 页面的时间范围：地址里带了一段时间（?from=&to=，从别的页带着时间段跳过来）时按它，不跟顶栏，
 * 顶栏那一项随之不显示（页面顶上写着是哪一段）；没带时就是顶栏的范围。只在这一页起作用，不改用户在顶栏选的范围。
 */
import { useSearchParams } from "next/navigation";
import { fixedRangeOf, useLongUiRange, useRangeSpan, useUiRange, type LongUiRange, type UiRange } from "./useUiRange";

type Fixed = Extract<UiRange, { kind: "custom" }> | null;

function useFixedRange(): Fixed {
  const sp = useSearchParams();
  return fixedRangeOf(sp.get("from") ?? "", sp.get("to") ?? "");
}

export function usePageRange(): { range: UiRange; fixed: Fixed } {
  const fixed = useFixedRange();
  const [top] = useUiRange(fixed === null);
  return { range: fixed ?? top, fixed };
}

/** 看得了 90 天、1 年的页用它；同一页上只留 7 天的块照旧用 usePageRange */
export function useLongPageRange(): { range: LongUiRange; fixed: Fixed } {
  const fixed = useFixedRange();
  const top = useLongUiRange(fixed === null);
  return { range: fixed ?? top, fixed };
}

/** 这一页看的那一段，给画图的横轴用 */
export function usePageRangeSpan(): { from: number; to: number } {
  return useRangeSpan(usePageRange().range);
}
