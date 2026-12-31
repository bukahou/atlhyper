"use client";

/**
 * 页面的时间范围：地址里带了一段时间（?from=&to=，从别的页带着时间段跳过来）时按它，不跟顶栏，
 * 顶栏那一项随之不显示（页面顶上写着是哪一段）；没带时就是顶栏的范围。只在这一页起作用，不改用户在顶栏选的范围。
 */
import { useSearchParams } from "next/navigation";
import { fixedRangeOf, useRangeSpan, useUiRange, type UiRange } from "./useUiRange";

export function usePageRange(): { range: UiRange; fixed: Extract<UiRange, { kind: "custom" }> | null } {
  const sp = useSearchParams();
  const fixed = fixedRangeOf(sp.get("from") ?? "", sp.get("to") ?? "");
  const [top] = useUiRange(fixed === null);
  return { range: fixed ?? top, fixed };
}

/** 这一页看的那一段，给画图的横轴用 */
export function usePageRangeSpan(): { from: number; to: number } {
  return useRangeSpan(usePageRange().range);
}
