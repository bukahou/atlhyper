import { create } from "zustand";
import { useAuthStore } from "./authStore";

/**
 * 各起事件写了、还没交出去的补充说明。只在内存里。
 * 不放在输入框自己那里：后台一开始查，那一块就换成「正在查」，输入框连同写的字一起没了
 */
interface ReinvestigateNotes {
  notes: Record<string, string>;
  keep: (incidentId: string, note: string) => void;
  /** 交出去了 */
  drop: (incidentId: string) => void;
}

export const useReinvestigateNotes = create<ReinvestigateNotes>((set) => ({
  notes: {},
  keep: (incidentId, note) => set((s) => ({ notes: { ...s.notes, [incidentId]: note } })),
  drop: (incidentId) => set((s) => ({ notes: Object.fromEntries(Object.entries(s.notes).filter(([id]) => id !== incidentId)) })),
}));

// 同一个标签页换了人：上一个人写的不留给下一个
useAuthStore.subscribe((now, before) => {
  if (now.user?.username !== before.user?.username) useReinvestigateNotes.setState({ notes: {} });
});
