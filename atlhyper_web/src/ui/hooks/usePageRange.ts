"use client";

/**
 * 页面的时间范围：地址里带了一段时间（?from=&to=，从别的页带着时间段跳过来）时按它，不跟顶栏，
 * 顶栏随之禁用（悬停写出原因）；没带时就是顶栏的范围。只在这一页起作用，不改用户在顶栏选的范围。
 */
import { useEffect } from "react";
import { useSearchParams } from "next/navigation";
import { rangeLockStore } from "@/ui/shell/range-lock";
import { fixedRangeOf, useUiRange, type UiRange } from "./useUiRange";

export function usePageRange(lockReason: string): { range: UiRange; fixed: Extract<UiRange, { kind: "custom" }> | null } {
  const sp = useSearchParams();
  const [top] = useUiRange();
  const fixed = fixedRangeOf(sp.get("from") ?? "", sp.get("to") ?? "");
  const lock = rangeLockStore((s) => s.lock);
  const unlock = rangeLockStore((s) => s.unlock);
  const locked = fixed !== null;
  useEffect(() => {
    if (!locked) return;
    lock(lockReason);
    return () => unlock(lockReason);
  }, [locked, lockReason, lock, unlock]);
  return { range: fixed ?? top, fixed };
}
