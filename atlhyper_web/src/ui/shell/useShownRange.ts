"use client";

/** 外壳写的时间范围：这一页看得了 90 天、1 年才有这两档，否则按着 7 天（选的不动，到看得了的页还是它） */
import { shownRange, useUiRangeValue } from "@/ui/hooks/useUiRange";
import { useIsLongRangeInUse } from "./range-use";

export function useShownRange() {
  const [chosen, setRange] = useUiRangeValue();
  const long = useIsLongRangeInUse();
  return { ...shownRange(chosen, long), long, setRange };
}
