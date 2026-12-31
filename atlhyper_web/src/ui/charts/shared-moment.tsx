"use client";

/** 几张图一起看同一刻：鼠标在哪张图上移到哪一刻，同一个范围里的图都显示那一刻。给了 hold 的，点一下就停在那一刻，手指离开、鼠标移开也还在 */
import { createContext, useContext, useMemo, useState, type ReactNode } from "react";

interface Moment {
  /** 毫秒时间戳；没有指着图、也没有停在哪一刻为 null */
  at: number | null;
  setAt: (t: number | null) => void;
  /** 停在哪一刻（null = 不停了）；这个范围不能停的没有 */
  hold?: (t: number | null) => void;
}

const MomentContext = createContext<Moment>({ at: null, setAt: () => {} });

export function SharedMoment({ hold = false, children }: { hold?: boolean; children: ReactNode }) {
  const [pointed, setAt] = useState<number | null>(null);
  const [held, setHeld] = useState<number | null>(null);
  const at = pointed ?? held;
  return <MomentContext.Provider value={useMemo(() => ({ at, setAt, hold: hold ? setHeld : undefined }), [at, hold])}>{children}</MomentContext.Provider>;
}

export const useMoment = () => useContext(MomentContext);
