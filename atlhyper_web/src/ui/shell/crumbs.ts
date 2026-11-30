"use client";

/**
 * 顶栏的面包屑由页面自己声明（useCrumbs），布局里的顶栏读出来显示。
 */
import { useEffect } from "react";
import { create } from "zustand";

export interface Crumb {
  label: string;
  href?: string;
}

const useCrumbStore = create<{ crumbs: Crumb[]; set: (c: Crumb[]) => void }>((set) => ({
  crumbs: [],
  set: (crumbs) => set({ crumbs }),
}));

export function useCrumbs(crumbs: Crumb[]) {
  const set = useCrumbStore((s) => s.set);
  const key = JSON.stringify(crumbs);
  useEffect(() => {
    set(JSON.parse(key) as Crumb[]);
  }, [key, set]);
}

export const useCurrentCrumbs = () => useCrumbStore((s) => s.crumbs);
