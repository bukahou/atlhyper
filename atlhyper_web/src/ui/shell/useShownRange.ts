"use client";

/** 外壳写的时间范围：这一页看得了 90 天、1 年才有这两档，否则按着看得了的最长一档（选的不动，到看得了的页还是它） */
import { shownRange, useUiRangeValue } from "@/ui/hooks/useUiRange";
import { useLongestRangeInUse } from "./range-use";

export function useShownRange() {
  const [chosen, setRange] = useUiRangeValue();
  const longest = useLongestRangeInUse();
  return { ...shownRange(chosen, longest), longest, setRange };
}
