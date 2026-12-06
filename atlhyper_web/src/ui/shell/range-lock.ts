"use client";

/**
 * 顶栏的时间范围在某一页上不起作用时（如总览：各块用自己的时间窗），由页面声明原因：顶栏据此禁用，悬停写出原因。
 * 只是禁用，不改用户选的范围；离开那一页（页面卸载）即恢复。
 */
import { useEffect } from "react";
import { create } from "zustand";

export const rangeLockStore = create<{ reason: string | null; lock: (reason: string) => void; unlock: (reason: string) => void }>((set) => ({
  reason: null,
  lock: (reason) => set({ reason }),
  // 只解除自己声明的：切页时新页可能先声明了
  unlock: (reason) => set((s) => (s.reason === reason ? { reason: null } : s)),
}));

export function useRangeLock(reason: string) {
  const lock = rangeLockStore((s) => s.lock);
  const unlock = rangeLockStore((s) => s.unlock);
  useEffect(() => {
    lock(reason);
    return () => unlock(reason);
  }, [reason, lock, unlock]);
}

export const useRangeLockReason = () => rangeLockStore((s) => s.reason);
