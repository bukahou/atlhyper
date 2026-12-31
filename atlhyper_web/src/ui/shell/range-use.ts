"use client";

/**
 * 顶栏的时间范围有没有人用：跟着它走的块在页面上时登记（useUiRange 里自动登记），一个都没有时顶栏不显示这一项。
 * 只管显示，不改用户选的范围：到别的页仍按它。
 * 90 天、1 年只有看得了更早的页才有，登记的是这一页看得了的最长一档（useLongRangeInUse，由 useLongUiRange 登记）。
 */
import { useLayoutEffect } from "react";
import { create } from "zustand";
import type { LongRangePreset } from "@/ui/hooks/useUiRange";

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

/** 页面上有没有看得了 90 天、1 年的块，各按自己最长的一档登记 */
const longRangeUseStores = { "90d": presenceStore(), "1y": presenceStore() } satisfies Record<LongRangePreset, unknown>;

export function useLongRangeInUse(longest: LongRangePreset, active = true) {
  usePresence(longRangeUseStores[longest], active);
}

/** 这一页看得了的最长一档；只看得了 7 天的页为空 */
export function useLongestRangeInUse(): LongRangePreset | null {
  const year = longRangeUseStores["1y"]((s) => s.users > 0);
  const quarter = longRangeUseStores["90d"]((s) => s.users > 0);
  return year ? "1y" : quarter ? "90d" : null;
}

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
