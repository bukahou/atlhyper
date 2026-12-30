"use client";

/** 几张图一起看同一刻：鼠标在哪张图上移到哪一刻，同一个范围里的图都显示那一刻 */
import { createContext, useContext, useMemo, useState, type ReactNode } from "react";

interface Moment {
  /** 毫秒时间戳；没有指着图为 null */
  at: number | null;
  setAt: (t: number | null) => void;
}

const MomentContext = createContext<Moment>({ at: null, setAt: () => {} });

export function SharedMoment({ children }: { children: ReactNode }) {
  const [at, setAt] = useState<number | null>(null);
  return <MomentContext.Provider value={useMemo(() => ({ at, setAt }), [at])}>{children}</MomentContext.Provider>;
}

export const useMoment = () => useContext(MomentContext);
