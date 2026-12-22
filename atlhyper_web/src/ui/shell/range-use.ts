"use client";

/**
 * 顶栏的时间范围有没有人用：跟着它走的块在页面上时登记（useUiRange 里自动登记），一个都没有时顶栏不显示这一项。
 * 只管显示，不改用户选的范围：到别的页仍按它。
 */
import { useLayoutEffect } from "react";
import { create } from "zustand";

export const rangeUseStore = create<{ users: number; enter: () => void; leave: () => void }>((set) => ({
  users: 0,
  enter: () => set((s) => ({ users: s.users + 1 })),
  leave: () => set((s) => ({ users: s.users - 1 })),
}));

/** active 为假时（如这一页带着自己的一段时间）不登记 */
export function useRangeInUse(active = true) {
  const enter = rangeUseStore((s) => s.enter);
  const leave = rangeUseStore((s) => s.leave);
  // 画出来之前登记：换页时顶栏不闪
  useLayoutEffect(() => {
    if (!active) return;
    enter();
    return leave;
  }, [active, enter, leave]);
}

export const useIsRangeInUse = () => rangeUseStore((s) => s.users > 0);
