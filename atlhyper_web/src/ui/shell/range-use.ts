"use client";

/**
 * 顶栏的时间范围有没有人用：跟着它走的块在页面上时登记（useUiRange 里自动登记），一个都没有时顶栏不显示这一项。
 * 只管显示，不改用户选的范围：到别的页仍按它。
 * 90 天、1 年只有看得了更早的页才有（useLongRangeInUse，由 useLongUiRange 登记）。
 */
import { useLayoutEffect } from "react";
import { create } from "zustand";

type Presence = { users: number; enter: () => void; leave: () => void };

const presenceStore = () =>
  create<Presence>((set) => ({
    users: 0,
    enter: () => set((s) => ({ users: s.users + 1 })),
    leave: () => set((s) => ({ users: s.users - 1 })),
  }));

export const rangeUseStore = presenceStore();
/** 页面上有没有自己的筛选那一行：有时窄屏的时间范围放进它里面，外壳不另出一行 */
const filterBarStore = presenceStore();

function usePresence(store: typeof rangeUseStore, active: boolean) {
  const enter = store((s) => s.enter);
  const leave = store((s) => s.leave);
  // 画出来之前登记：换页时顶栏不闪
  useLayoutEffect(() => {
    if (!active) return;
    enter();
    return leave;
  }, [active, enter, leave]);
}

/** active 为假时（如这一页带着自己的一段时间）不登记 */
export function useRangeInUse(active = true) {
  usePresence(rangeUseStore, active);
}

/** 页面上有没有看得了 90 天、1 年的块 */
const longRangeUseStore = presenceStore();

export function useLongRangeInUse(active = true) {
  usePresence(longRangeUseStore, active);
}

export const useIsLongRangeInUse = () => longRangeUseStore((s) => s.users > 0);

export function useFilterBarPresent(active = true) {
  usePresence(filterBarStore, active);
}

/** 页面上有没有跟着「看哪个环境」走的块：没有时顶栏不出现那一排按钮 */
export const envUseStore = presenceStore();

export function useEnvInUse() {
  usePresence(envUseStore, true);
}

export const useIsEnvInUse = () => envUseStore((s) => s.users > 0);

export const useHasFilterBar = () => filterBarStore((s) => s.users > 0);

export const useIsRangeInUse = () => rangeUseStore((s) => s.users > 0);
