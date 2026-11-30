"use client";

import { useEffect, useState } from "react";

/** 每隔 intervalMs 刷新一次的「现在」（「N 秒前」这类显示用；挂载后才有值，避免与服务端渲染不一致） */
export function useNow(intervalMs = 10_000): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = setInterval(() => setNow(new Date()), intervalMs);
    return () => clearInterval(id);
  }, [intervalMs]);
  return now;
}
